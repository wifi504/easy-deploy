package firewall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

type Change struct {
	Backend   string    `json:"backend"`
	Operation string    `json:"operation"`
	Direction string    `json:"direction"`
	Policy    string    `json:"policy"`
	Rule      RuleInput `json:"rule"`
	Previous  RuleInput `json:"previous"`
	Ports     []int     `json:"ports"`
}

func (m *Manager) Apply(ctx context.Context, input Change, auditID int64, detail string) (Trial, error) {
	unlock, err := lockTrial(ctx, m.file()+".lock")
	if err != nil {
		return Trial{}, err
	}
	defer unlock()
	if input.Operation == "initialize" {
		if err := m.validateInitializationPorts(ctx, input.Ports); err != nil {
			return Trial{}, err
		}
	}
	var steps []step
	var candidate *NativeProfile
	switch input.Backend {
	case "", "UFW":
		steps, err = m.planUFW(ctx, input)
	case "firewalld":
		switch input.Operation {
		case "enable", "disable":
			steps, err = m.planFirewalldService(ctx, input.Operation == "enable")
		case "policy":
			steps, err = m.planFirewalldPolicy(ctx, input)
		case "initialize":
			steps, err = m.planFirewalldInit(ctx, input.Ports)
		default:
			steps, err = m.planFirewalldRules(ctx, input)
		}
	case "nftables", "iptables-nft", "iptables-legacy":
		steps, candidate, err = m.planNative(ctx, input)
	default:
		err = errors.New("不支持的防火墙管理器")
	}
	if err != nil {
		return Trial{}, err
	}
	return m.begin(ctx, steps, auditID, detail, candidate)
}

func (m *Manager) observe(ctx context.Context, field string) (string, error) {
	if strings.HasPrefix(field, "ufw-position:") {
		return m.observeUFWPosition(ctx, field)
	}
	if selector, ok := strings.CutPrefix(field, "firewalld-target:"); ok {
		return m.firewalldTarget(ctx, selector)
	}
	if rule, ok := strings.CutPrefix(field, "firewalld-rich:"); ok {
		return m.observeRichRule(ctx, rule)
	}
	if strings.HasPrefix(field, "native-") {
		return m.observeNative(ctx, field)
	}
	switch field {
	case "firewalld-boot", "firewalld-runtime":
		return m.firewalldServiceState(ctx, field)
	case "ufw-runtime":
		out, err := m.run(ctx, "ufw", "status")
		if err == nil {
			switch strings.SplitN(out, "\n", 2)[0] {
			case "Status: active":
				return "enable", nil
			case "Status: inactive":
				return "disable", nil
			}
		}
		return "", errors.New("无法确认 UFW 运行状态")
	case "ufw-rules":
		return observeUFWConfiguredRules(ctx, m.run)
	case "incoming", "outgoing":
		data, err := os.ReadFile("/etc/default/ufw")
		if err != nil {
			return "", errors.New("无法读取 UFW 默认策略")
		}
		key := "DEFAULT_INPUT_POLICY="
		if field == "outgoing" {
			key = "DEFAULT_OUTPUT_POLICY="
		}
		for _, line := range strings.Split(string(data), "\n") {
			if value, ok := strings.CutPrefix(strings.TrimSpace(line), key); ok {
				switch strings.Trim(value, " \"'") {
				case "ACCEPT":
					return "allow", nil
				case "DROP":
					return "deny", nil
				case "REJECT":
					return "reject", nil
				}
			}
		}
		return "", errors.New("无法识别 UFW 默认策略")
	}
	return "", errors.New("不支持的防火墙状态")
}

func observeUFWConfiguredRules(ctx context.Context, run probeCommand) (string, error) {
	lines, err := readUFWConfiguredRules(ctx, run)
	if err != nil {
		return "", err
	}
	for i, line := range lines {
		if rule, ok := ufwSimpleRule(line); ok {
			lines[i] = strings.Join(rule.args(), " ")
		}
	}
	return encodeRules(lines), nil
}

func readUFWConfiguredRules(ctx context.Context, run probeCommand) ([]string, error) {
	out, err := run(ctx, "ufw", "show", "added")
	if err != nil || !strings.HasPrefix(strings.TrimSpace(out), "Added user rules") {
		return nil, errors.New("无法读取 UFW 已配置规则")
	}
	lines := []string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n")[1:] {
		line = strings.TrimSpace(line)
		if line == "" || line == "(None)" {
			continue
		}
		if !strings.HasPrefix(line, "ufw ") {
			return nil, errors.New("无法识别 UFW 已配置规则的输出")
		}
		lines = append(lines, line)
	}
	return lines, nil
}

func encodeRules(rules []string) string {
	data, _ := json.Marshal(rules)
	return string(data)
}

func ufwSimpleRule(line string) (RuleInput, bool) {
	line, remark, _ := strings.Cut(line, " comment ")
	remark = strings.Trim(strings.TrimSpace(remark), "\"'")
	args := strings.Fields(line)
	if len(args) < 3 || args[0] != "ufw" {
		return RuleInput{}, false
	}
	r := RuleInput{Action: args[1], Direction: "in", Peer: "any", Remark: remark}
	args = args[2:]
	if args[0] == "in" || args[0] == "out" {
		r.Direction = args[0]
		args = args[1:]
	}
	if len(args) == 1 {
		r.Port, r.Protocol, _ = strings.Cut(args[0], "/")
	} else {
		var from, to string
		if len(args) == 8 && args[0] == "from" && args[2] == "to" && args[4] == "port" && args[6] == "proto" {
			from, to, r.Port, r.Protocol = args[1], args[3], args[5], args[7]
		} else if len(args) == 8 && args[0] == "proto" && args[2] == "from" && args[4] == "to" && args[6] == "port" {
			from, to, r.Port, r.Protocol = args[3], args[5], args[7], args[1]
		} else {
			return RuleInput{}, false
		}
		r.Peer, r.Local = from, to
		if r.Direction == "out" {
			r.Peer, r.Local = to, from
		}
	}
	r, err := r.Validate()
	return r, err == nil
}

func ufwStep(field, before, after string, forward, reverse []string) step {
	return step{Field: field, Before: before, After: after, Forward: command{"ufw", forward}, Reverse: command{"ufw", reverse}}
}

func ufwRuntimeStep(before, after string) step {
	return ufwStep("ufw-runtime", before, after, []string{"--force", after}, []string{"--force", before})
}

func ufwPolicyStep(field, before, after string) step {
	return ufwStep(field, before, after, []string{"default", after, field}, []string{"default", before, field})
}

func (m *Manager) planUFW(ctx context.Context, input Change) ([]step, error) {
	state, err := m.observe(ctx, "ufw-runtime")
	if err != nil {
		return nil, err
	}
	switch input.Operation {
	case "enable", "disable":
		if state == input.Operation {
			return nil, nil
		}
		if err := m.ensureUFWBoot(ctx, state); err != nil {
			return nil, err
		}
		if input.Operation == "enable" {
			if conflict := m.ensureNoConflictingFirewall(ctx, true); conflict != nil {
				coexist, err := m.planUFWCoexist(ctx)
				if err != nil {
					return nil, errors.Join(conflict, err)
				}
				return []step{coexist}, nil
			}
		}
		return []step{ufwRuntimeStep(state, input.Operation)}, nil
	case "initialize":
		return m.planUFWInit(ctx, input.Ports, state)
	case "policy":
		if (input.Direction != "incoming" && input.Direction != "outgoing") ||
			!slices.Contains([]string{"allow", "deny", "reject"}, input.Policy) {
			return nil, errors.New("无效的默认策略")
		}
		before, err := m.observe(ctx, input.Direction)
		if err != nil || before == input.Policy {
			return nil, err
		}
		return []step{ufwPolicyStep(input.Direction, before, input.Policy)}, nil
	case "add", "edit", "delete":
		if state != "enable" {
			return nil, errors.New("请先启用 UFW")
		}
		return m.planUFWRules(ctx, input)
	default:
		return nil, errors.New("不支持的防火墙变更")
	}
}

func (m *Manager) planUFWRules(ctx context.Context, input Change) ([]step, error) {
	if input.Operation != "add" {
		return m.planUFWPositionChange(ctx, input)
	}
	before, err := m.observe(ctx, "ufw-rules")
	if err != nil {
		return nil, err
	}
	var rules []string
	if err := json.Unmarshal([]byte(before), &rules); err != nil {
		return nil, err
	}
	rule, err := input.Rule.Validate()
	if err != nil {
		return nil, err
	}
	item, err := m.planUFWAdd(ctx, rules, rule)
	return []step{item}, err
}

func ufwInsertArgs(args []string, position, count int) []string {
	if position == count {
		return args
	}
	return append([]string{"insert", strconv.Itoa(position + 1)}, args...)
}

func (m *Manager) planUFWAdd(ctx context.Context, rules []string, rule RuleInput) (step, error) {
	return m.planUFWInsert(ctx, rules, rule, len(rules))
}

func (m *Manager) planUFWInsert(ctx context.Context, rules []string, rule RuleInput, position int) (step, error) {
	args := rule.args()
	add := ufwInsertArgs(args, position, len(rules))
	if position == len(rules) && ufwFamily(rule) != "v6" {
		for i, existing := range rules {
			if existingRule, ok := ufwSimpleRule("ufw " + existing); ok && ufwFamily(existingRule) == "v6" {
				position = i
				break
			}
		}
	}
	after := strings.Join(args, " ")
	core := func(spec string) string {
		rule, _, _ := strings.Cut(spec, " comment ")
		return rule
	}
	if slices.ContainsFunc(rules, func(existing string) bool { return core(existing) == core(after) }) {
		return step{}, errors.New("该规则已存在")
	}
	if _, err := m.run(ctx, "ufw", append([]string{"--dry-run"}, add...)...); err != nil {
		return step{}, errors.New("UFW 未通过规则预检")
	}
	return ufwStep("ufw-rules", encodeRules(rules), encodeRules(slices.Insert(slices.Clone(rules), position, after)), add,
		append([]string{"--force", "delete"}, args...)), nil
}

func (m *Manager) planUFWInit(ctx context.Context, ports []int, state string) ([]step, error) {
	before, err := m.observe(ctx, "ufw-rules")
	if err != nil {
		return nil, err
	}
	if state != "disable" {
		return nil, errors.New("UFW 已启用，无法初始化")
	}
	if before != "[]" {
		return nil, errors.New("UFW 已有保存的规则，请使用「启用」加载现有配置")
	}
	if err := m.ensureUFWBoot(ctx, state); err != nil {
		return nil, err
	}
	if err := m.ensureNoConflictingFirewall(ctx, true); err != nil {
		return nil, err
	}
	if len(ports) == 0 || len(ports) > 8 {
		return nil, errors.New("请提供面板与 SSH 使用的 TCP 端口")
	}
	steps := []step{}
	rules := []string{}
	for _, port := range ports {
		rule, err := (RuleInput{Action: "allow", Direction: "in", Protocol: "tcp", Port: strconv.Itoa(port), Peer: "any"}).Validate()
		if err != nil {
			return nil, err
		}
		step, err := m.planUFWAdd(ctx, rules, rule)
		if err != nil {
			return nil, fmt.Errorf("端口 %d：%w", port, err)
		}
		steps = append(steps, step)
		rules = append(rules, strings.Join(rule.args(), " "))
	}
	for _, field := range []string{"incoming", "outgoing"} {
		policy, err := m.observe(ctx, field)
		if err != nil {
			return nil, err
		}
		desired := "deny"
		if field == "outgoing" {
			desired = "allow"
		}
		if policy != desired {
			steps = append(steps, ufwPolicyStep(field, policy, desired))
		}
	}
	return append(steps, ufwRuntimeStep(state, "enable")), nil
}

func (m *Manager) MarkEditableUFW(ctx context.Context, items []Rule) {
	for _, family := range []string{"v4", "v6"} {
		rules, err := m.ufwPositionRules(ctx, family)
		if err != nil {
			continue
		}
		counts := make(map[RuleInput]int, len(rules))
		for _, rule := range rules {
			counts[rule]++
		}
		for i := range items {
			row := &items[i]
			if row.Source != "UFW" || isUFWIPv6(*row) != (family == "v6") {
				continue
			}
			rule := ufwRowInput(*row)
			if counts[rule] == 1 {
				row.Editable = &rule
			}
		}
	}
}

func isUFWIPv6(row Rule) bool {
	return strings.Contains(row.Protocol, "(v6)") || strings.Contains(row.Peer, "(v6)") || strings.Contains(row.Peer, ":") || strings.Contains(row.Port, "::")
}

func MergeDualStackUFW(items []Rule) []Rule {
	type pair struct{ v4, v6 int }
	pairs := make(map[RuleInput]pair)
	for _, row := range items {
		if row.Source != "UFW" || row.Editable == nil || ufwFamily(*row.Editable) != "both" {
			continue
		}
		key := *row.Editable
		count := pairs[key]
		if isUFWIPv6(row) {
			count.v6++
		} else {
			count.v4++
		}
		pairs[key] = count
	}
	merged := items[:0]
	for _, row := range items {
		if row.Source == "UFW" && row.Editable != nil && pairs[*row.Editable] == (pair{v4: 1, v6: 1}) {
			if isUFWIPv6(row) {
				continue
			}
			row.Scope = "IPv4 + IPv6"
		}
		merged = append(merged, row)
	}
	return merged
}

func ufwFamily(rule RuleInput) string {
	address := rule.Peer
	if address == "" || address == "any" {
		address = rule.Local
	}
	if address == "" || address == "any" {
		return "both"
	}
	if strings.Contains(address, ":") {
		return "v6"
	}
	return "v4"
}

func ufwRowInput(row Rule) RuleInput {
	peer := strings.TrimSpace(strings.TrimSuffix(row.Peer, "(v6)"))
	if peer == "Anywhere" || peer == "任意目标" {
		peer = "any"
	}
	port, local := row.Port, row.ufwLocal
	if address, value, ok := strings.Cut(port, " "); ok && row.Direction == "in" {
		local, port = address, value
	}
	return RuleInput{
		Direction: row.Direction, Action: row.Action, Port: port, Local: ufwTupleAddress(local),
		Protocol: strings.TrimSpace(strings.TrimSuffix(row.Protocol, "(v6)")),
		Peer:     ufwTupleAddress(peer), Remark: row.Description,
	}
}

func (m *Manager) ensureUFWBoot(ctx context.Context, runtime string) error {
	out, err := m.run(ctx, "systemctl", "is-enabled", "ufw.service")
	if err != nil || strings.TrimSpace(out) != "enabled" {
		return errors.New("无法确认 UFW 服务会在开机时加载")
	}
	data, err := os.ReadFile("/etc/ufw/ufw.conf")
	if err != nil {
		return errors.New("无法读取 UFW 启动配置")
	}
	expected := "ENABLED=no"
	if runtime == "enable" {
		expected = "ENABLED=yes"
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == expected {
			return nil
		}
	}
	return errors.New("UFW 运行状态与开机配置不一致")
}

func (m *Manager) ensureUnconfiguredHost(ctx context.Context) error {
	return m.ensureNoConflictingFirewall(ctx, false)
}

func (m *Manager) UFWEnableBlocker(ctx context.Context) string {
	if err := m.ensureUFWBoot(ctx, "disable"); err != nil {
		return err.Error()
	}
	if err := m.ensureNoConflictingFirewall(ctx, true); err != nil {
		if coexistErr := m.checkUFWCoexist(ctx); coexistErr != nil {
			return errors.Join(err, coexistErr).Error()
		}
	}
	return ""
}

func (m *Manager) ensureNoConflictingFirewall(ctx context.Context, allowEmptyIPTablesTables bool) error {
	unavailable := errors.New("无法确认主机没有现有防火墙规则")
	state, err := m.run(ctx, "firewall-cmd", "--state")
	if !errors.Is(err, errToolUnavailable) && strings.TrimSpace(state) != "not running" {
		return errors.New("firewalld 正在运行或状态无法确认，无法安全变更防火墙")
	}
	readable := false
	data, err := m.run(ctx, "nft", "-j", "list", "ruleset")
	if !errors.Is(err, errToolUnavailable) {
		var result struct {
			Objects []map[string]json.RawMessage `json:"nftables"`
		}
		if err != nil || json.Unmarshal([]byte(data), &result) != nil || len(result.Objects) == 0 || len(result.Objects[0]["metainfo"]) == 0 {
			return errors.New("无法读取 nftables 运行规则，无法安全变更防火墙")
		}
		if err := nftConflict(result.Objects[1:], allowEmptyIPTablesTables); err != nil {
			return err
		}
		readable = true
	}
	for _, name := range []string{"iptables-legacy-save", "ip6tables-legacy-save", "iptables-nft-save", "ip6tables-nft-save"} {
		out, err := m.run(ctx, name)
		if errors.Is(err, errToolUnavailable) {
			continue
		}
		if err != nil {
			return fmt.Errorf("无法读取 %s 的运行规则", name)
		}
		readable = true
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "-") {
				return fmt.Errorf("%s 检测到运行规则，无法安全变更防火墙", name)
			}
			if strings.HasPrefix(line, ":") {
				fields := strings.Fields(line)
				if len(fields) < 2 || fields[1] != "ACCEPT" {
					return fmt.Errorf("%s 检测到自定义链或非 ACCEPT 策略，无法安全变更防火墙", name)
				}
			}
		}
	}
	if !readable {
		return unavailable
	}
	return nil
}

func nftConflict(objects []map[string]json.RawMessage, allowEmptyIPTablesTables bool) error {
	for _, object := range objects {
		// 某些表达式的值是字符串，单独解析跳转，避免影响规则位置的读取。
		var location struct {
			Family, Table, Chain string
			Expr                 []map[string]json.RawMessage
		}
		if json.Unmarshal(object["rule"], &location) != nil || location.Chain == "" {
			continue
		}
		for _, expr := range location.Expr {
			for _, verdict := range []string{"jump", "goto"} {
				var jump struct{ Target string }
				if json.Unmarshal(expr[verdict], &jump) == nil && jump.Target != "" {
					return fmt.Errorf("nftables 仍有运行规则（%s / %s / %s → %s），无法安全变更防火墙",
						location.Family, location.Table, location.Chain, jump.Target)
				}
			}
		}
		return fmt.Errorf("nftables 仍有运行规则（%s / %s / %s），无法安全变更防火墙", location.Family, location.Table, location.Chain)
	}
	for _, object := range objects {
		if allowEmptyIPTablesTables && emptyIPTablesNFTObject(object) {
			continue
		}
		for kind, raw := range object {
			var item struct{ Family, Table, Name string }
			if json.Unmarshal(raw, &item) == nil && item.Name != "" {
				location := item.Family + " / " + item.Name
				if item.Table != "" {
					location = item.Family + " / " + item.Table + " / " + item.Name
				}
				return fmt.Errorf("nftables 仍有活动配置（%s，%s），无法安全变更防火墙", location, kind)
			}
		}
		return errors.New("nftables 仍有活动配置，无法安全变更防火墙")
	}
	return nil
}

func emptyIPTablesNFTObject(object map[string]json.RawMessage) bool {
	if len(object) != 1 {
		return false
	}
	for _, kind := range []string{"table", "chain"} {
		raw := object[kind]
		if len(raw) == 0 {
			continue
		}
		var item struct{ Family, Table, Name, Hook, Policy string }
		if json.Unmarshal(raw, &item) != nil || (item.Family != "ip" && item.Family != "ip6") {
			return false
		}
		table := item.Table
		if kind == "table" {
			table = item.Name
		}
		if !slices.Contains([]string{"filter", "nat", "mangle", "raw", "security"}, table) {
			return false
		}
		return kind == "table" || (item.Policy == "accept" && item.Name == strings.ToUpper(item.Hook) &&
			slices.Contains([]string{"prerouting", "input", "forward", "output", "postrouting"}, item.Hook))
	}
	return false
}
