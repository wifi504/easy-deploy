package firewall

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var richRulePattern = regexp.MustCompile(`^rule(?: family="(ipv4|ipv6)" (source|destination) address="([0-9A-Fa-f.:/]+)")? port port="([0-9:-]+)" protocol="(tcp|udp)" (accept|drop|reject)$`)

var firewalldObject = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")

type richRuleRef struct {
	Selector  string
	Rule      string
	Permanent bool
}

func (r richRuleRef) args(action string) []string {
	args := []string{r.Selector, "--" + action + "-rich-rule=" + r.Rule}
	if r.Permanent {
		args = append([]string{"--permanent"}, args...)
	}
	return args
}

func (r richRuleRef) field() string {
	raw, _ := json.Marshal(r)
	return "firewalld-rich:" + base64.RawURLEncoding.EncodeToString(raw)
}

func (m *Manager) observeRichRule(ctx context.Context, field string) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(field)
	if err != nil {
		return "", err
	}
	var rule richRuleRef
	if err := json.Unmarshal(raw, &rule); err != nil {
		return "", err
	}
	result, err := m.run(ctx, "firewall-cmd", rule.args("query")...)
	if rule.Permanent && strings.TrimSpace(result) != "yes" && strings.TrimSpace(result) != "no" {
		if state, stateErr := m.firewalldServiceState(ctx, "firewalld-runtime"); stateErr == nil && state == "inactive" {
			result, err = m.run(ctx, "firewall-offline-cmd", rule.args("query")[1:]...)
		}
	}
	switch strings.TrimSpace(result) {
	case "yes":
		if err == nil {
			return "present", nil
		}
	case "no":
		return "absent", nil
	}
	return "", errors.New("无法读取 firewalld 规则")
}

func (m *Manager) firewalldSelector(ctx context.Context, direction string) (string, error) {
	state, err := m.run(ctx, "firewall-cmd", "--state")
	if err != nil || strings.TrimSpace(state) != "running" {
		return "", errors.New("firewalld 未运行")
	}
	if direction == "in" {
		defaultZone, err := m.run(ctx, "firewall-cmd", "--get-default-zone")
		zone := strings.TrimSpace(defaultZone)
		if err != nil || !firewalldObject.MatchString(zone) {
			return "", errors.New("无法确认 firewalld 默认区域")
		}
		zones, err := m.run(ctx, "firewall-cmd", "--get-active-zones")
		if err != nil {
			return "", errors.New("无法确认 firewalld 区域归属")
		}
		for _, line := range strings.Split(zones, "\n") {
			if line != "" && line[0] != ' ' && line[0] != '\t' && strings.TrimSuffix(strings.TrimSpace(line), " (default)") != zone {
				return "", errors.New("存在多个生效区域，无法自动选定规则归属")
			}
		}
		return "--zone=" + zone, nil
	}
	policies, err := m.run(ctx, "firewall-cmd", "--get-active-policies")
	if err != nil {
		return "", errors.New("无法读取 firewalld 出站策略")
	}
	var outbound string
	for _, name := range strings.Fields(policies) {
		if !firewalldObject.MatchString(name) {
			continue
		}
		selector := "--policy=" + name
		ingress, err := m.run(ctx, "firewall-cmd", selector, "--list-ingress-zones")
		if err != nil {
			return "", errors.New("无法确认 firewalld 出站策略归属")
		}
		egress, err := m.run(ctx, "firewall-cmd", selector, "--list-egress-zones")
		if err != nil {
			return "", errors.New("无法确认 firewalld 出站策略归属")
		}
		if strings.TrimSpace(ingress) == "HOST" && strings.TrimSpace(egress) == "ANY" {
			if outbound != "" {
				return "", errors.New("存在多个适用的 firewalld 出站策略")
			}
			outbound = selector
		}
	}
	if outbound == "" {
		return "", errors.New("未找到明确归属的 firewalld 出站策略")
	}
	return outbound, nil
}

func renderRichRule(rule RuleInput) string {
	action := map[string]string{"allow": "accept", "deny": "drop", "reject": "reject"}[rule.Action]
	match := ""
	if rule.Peer != "any" {
		family := "ipv4"
		if strings.Contains(rule.Peer, ":") {
			family = "ipv6"
		}
		endpoint := "source"
		if rule.Direction == "out" {
			endpoint = "destination"
		}
		match = fmt.Sprintf(" family=%q %s address=%q", family, endpoint, rule.Peer)
	}
	return fmt.Sprintf("rule%s port port=%q protocol=%q %s", match, strings.ReplaceAll(rule.Port, ":", "-"), rule.Protocol, action)
}

func (m *Manager) planFirewalldRules(ctx context.Context, input Change) ([]step, error) {
	if input.Operation != "add" && input.Operation != "delete" && input.Operation != "edit" {
		return nil, errors.New("所选 firewalld 操作不可用")
	}
	var steps []step
	for _, add := range []bool{false, true} {
		if (add && input.Operation == "delete") || (!add && input.Operation == "add") {
			continue
		}
		rule := input.Previous
		if add {
			rule = input.Rule
		}
		rule, err := rule.Validate()
		if err != nil {
			return nil, err
		}
		if rule.Local != "" {
			return nil, errors.New("此 firewalld 入口不支持指定本机地址")
		}
		if rule.Remark != "" {
			return nil, errors.New("firewalld 规则不支持此备注")
		}
		selector, err := m.firewalldSelector(ctx, rule.Direction)
		if err != nil {
			return nil, err
		}
		for _, permanent := range []bool{false, true} {
			ref := richRuleRef{Selector: selector, Rule: renderRichRule(rule), Permanent: permanent}
			before, after, forward, reverse := "present", "absent", "remove", "add"
			if add {
				before, after, forward, reverse = after, before, reverse, forward
			}
			current, err := m.observeRichRule(ctx, strings.TrimPrefix(ref.field(), "firewalld-rich:"))
			if err != nil {
				return nil, err
			}
			if current != before {
				return nil, errors.New("规则已存在，或运行时规则与持久配置不一致")
			}
			steps = append(steps, step{Field: ref.field(), Before: before, After: after,
				Forward: command{"firewall-cmd", ref.args(forward)}, Reverse: command{"firewall-cmd", ref.args(reverse)}})
		}
	}
	return steps, nil
}

func parseRichRule(value, direction string) (RuleInput, bool) {
	match := richRulePattern.FindStringSubmatch(value)
	if match == nil {
		return RuleInput{}, false
	}
	peer := match[3]
	if peer == "" {
		peer = "any"
	}
	action := map[string]string{"accept": "allow", "drop": "deny", "reject": "reject"}[match[6]]
	rule, err := (RuleInput{Direction: direction, Action: action, Protocol: match[5], Port: match[4], Peer: peer}).Validate()
	return rule, err == nil && renderRichRule(rule) == value
}

func (m *Manager) MarkEditableFirewalld(ctx context.Context, items []Rule, direction string) {
	selector, err := m.firewalldSelector(ctx, direction)
	if err != nil {
		return
	}
	_, scope, _ := strings.Cut(selector, "=")
	for i := range items {
		row := &items[i]
		fields := strings.Fields(row.Scope)
		if row.Source != "firewalld" || len(fields) == 0 || fields[0] != scope {
			continue
		}
		rule, ok := parseRichRule(row.Description, direction)
		if ok {
			row.Editable = &rule
		}
	}
}

func (m *Manager) firewalldServiceState(ctx context.Context, field string) (string, error) {
	query := "is-active"
	if field == "firewalld-boot" {
		query = "is-enabled"
	}
	out, _ := m.run(ctx, "systemctl", query, "firewalld.service")
	value := strings.TrimSpace(out)
	if (field == "firewalld-runtime" && (value == "active" || value == "inactive")) ||
		(field == "firewalld-boot" && (value == "enabled" || value == "disabled")) {
		return value, nil
	}
	return "", errors.New("无法确认 firewalld 服务状态")
}

func (m *Manager) planFirewalldService(ctx context.Context, enable bool) ([]step, error) {
	runtime, err := m.firewalldServiceState(ctx, "firewalld-runtime")
	if err != nil {
		return nil, err
	}
	boot, err := m.firewalldServiceState(ctx, "firewalld-boot")
	if err != nil {
		return nil, err
	}
	if runtime == "active" && !enable {
		if err := m.checkFirewalldRuntime(ctx, ""); err != nil {
			return nil, err
		}
	}
	if runtime == "inactive" && enable {
		if err := m.ensureUnconfiguredHost(ctx); err != nil {
			return nil, err
		}
	}
	serviceStep := func(field, before, after, forward, reverse string) step {
		return step{Field: field, Before: before, After: after,
			Forward: command{"systemctl", []string{forward, "firewalld.service"}},
			Reverse: command{"systemctl", []string{reverse, "firewalld.service"}},
		}
	}
	var steps []step
	if enable {
		if boot != "enabled" {
			steps = append(steps, serviceStep("firewalld-boot", boot, "enabled", "enable", "disable"))
		}
		if runtime != "active" {
			steps = append(steps, serviceStep("firewalld-runtime", runtime, "active", "start", "stop"))
		}
	} else {
		if runtime != "inactive" {
			steps = append(steps, serviceStep("firewalld-runtime", runtime, "inactive", "stop", "start"))
		}
		if boot != "disabled" {
			steps = append(steps, serviceStep("firewalld-boot", boot, "disabled", "disable", "enable"))
		}
	}
	return steps, nil
}

func (m *Manager) checkFirewalldRuntime(ctx context.Context, ignoreTarget string) error {
	kind, selected, _ := strings.Cut(ignoreTarget, "=")
	normalize := func(value, listing string) string {
		value = strings.ReplaceAll(value, " (active)", "")
		value = strings.ReplaceAll(value, " (default)", "")
		if (kind == "--zone" && listing == "--list-all-zones") ||
			(kind == "--policy" && listing == "--list-all-policies") {
			var lines []string
			var section string
			for _, line := range strings.Split(value, "\n") {
				if fields := strings.Fields(line); len(fields) > 0 && line[0] != ' ' && line[0] != '\t' {
					section = fields[0]
				}
				if section == selected && strings.HasPrefix(strings.TrimSpace(line), "target:") {
					continue
				}
				lines = append(lines, line)
			}
			value = strings.Join(lines, "\n")
		}
		return strings.Join(strings.Fields(value), " ")
	}
	for _, args := range [][]string{
		{"--list-all-zones"}, {"--list-all-policies"}, {"--direct", "--get-all-chains"}, {"--direct", "--get-all-rules"},
	} {
		runtime, err := m.run(ctx, "firewall-cmd", args...)
		if err != nil {
			return errors.New("无法读取 firewalld 运行时配置")
		}
		permanent, err := m.run(ctx, "firewall-cmd", append([]string{"--permanent"}, args...)...)
		if err != nil || normalize(runtime, args[0]) != normalize(permanent, args[0]) {
			return errors.New("firewalld 含有无法通过重启恢复的运行时配置")
		}
	}
	return nil
}

func (m *Manager) planFirewalldPolicy(ctx context.Context, input Change) ([]step, error) {
	direction := "in"
	if input.Direction == "outgoing" {
		direction = "out"
	} else if input.Direction != "incoming" {
		return nil, errors.New("无效的默认策略方向")
	}
	selected := strings.ToUpper(nftAction(input.Policy))
	if selected == "" {
		return nil, errors.New("无效的默认策略")
	}
	selector, err := m.firewalldSelector(ctx, direction)
	if err != nil {
		return nil, err
	}
	if err := m.checkFirewalldRuntime(ctx, ""); err != nil {
		return nil, err
	}
	before, err := m.firewalldTarget(ctx, selector)
	if err != nil || before == selected {
		return nil, err
	}
	return []step{{
		Field: "firewalld-target:" + selector, Before: before, After: selected,
		Forward: command{"@firewalld-target", []string{selector, selected}},
		Reverse: command{"@firewalld-target", []string{selector, before}},
	}}, nil
}

func (m *Manager) firewalldTarget(ctx context.Context, selector string) (string, error) {
	raw, err := m.run(ctx, "firewall-cmd", "--permanent", selector, "--get-target")
	if err != nil {
		if state, stateErr := m.firewalldServiceState(ctx, "firewalld-runtime"); stateErr == nil && state == "inactive" {
			raw, err = m.run(ctx, "firewall-offline-cmd", selector, "--get-target")
		}
	}
	target := strings.TrimSpace(raw)
	if target == "%%REJECT%%" {
		target = "REJECT"
	}
	switch target {
	case "default", "CONTINUE", "ACCEPT", "DROP", "REJECT":
		if err == nil {
			return target, nil
		}
	}
	return "", errors.New("无法确认 firewalld 默认策略")
}

func (m *Manager) applyFirewalldTarget(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("无效的 firewalld 默认策略计划")
	}
	selector, target := args[0], args[1]
	if err := m.checkFirewalldRuntime(ctx, selector); err != nil {
		return err
	}
	before, err := m.firewalldTarget(ctx, selector)
	if err != nil {
		return err
	}
	if _, err := m.run(ctx, "firewall-cmd", "--permanent", selector, "--set-target="+target); err != nil {
		return err
	}
	if _, err := m.run(ctx, "firewall-cmd", "--reload"); err != nil {
		fallback, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, restoreErr := m.run(fallback, "firewall-cmd", "--permanent", selector, "--set-target="+before)
		if restoreErr == nil {
			_, restoreErr = m.run(fallback, "firewall-cmd", "--reload")
		}
		return errors.Join(errors.New("firewalld 未能加载策略"), restoreErr)
	}
	return nil
}

func (m *Manager) planFirewalldInit(ctx context.Context, ports []int) ([]step, error) {
	service, err := m.planFirewalldService(ctx, true)
	if err != nil {
		return nil, err
	}
	runtime, err := m.firewalldServiceState(ctx, "firewalld-runtime")
	if err != nil || runtime != "inactive" {
		return nil, errors.New("只有尚未运行的 firewalld 可以手动初始化")
	}
	out, err := m.run(ctx, "firewall-offline-cmd", "--get-default-zone")
	zone := strings.TrimSpace(out)
	if err != nil || !firewalldObject.MatchString(zone) {
		return nil, errors.New("无法确认 firewalld 的初始区域")
	}
	zones, err := m.run(ctx, "firewall-offline-cmd", "--list-all-zones")
	if err != nil {
		return nil, errors.New("无法读取 firewalld 已有区域")
	}
	for _, line := range strings.Split(zones, "\n") {
		tag, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		if strings.HasPrefix(strings.TrimSpace(line), "rule ") ||
			((tag == "interfaces" || tag == "sources" || tag == "rich rules") && strings.TrimSpace(value) != "") {
			return nil, errors.New("firewalld 已有自定义区域绑定或规则")
		}
	}
	selector := "--zone=" + zone
	before, err := m.firewalldTarget(ctx, selector)
	if err != nil {
		return nil, err
	}
	var steps []step
	if before != "DROP" {
		steps = append(steps, step{Field: "firewalld-target:" + selector, Before: before, After: "DROP",
			Forward: command{"firewall-offline-cmd", []string{selector, "--set-target=DROP"}},
			Reverse: command{"firewall-offline-cmd", []string{selector, "--set-target=" + before}}})
	}
	seen := map[int]bool{}
	for _, port := range ports {
		if seen[port] {
			continue
		}
		seen[port] = true
		rule, err := (RuleInput{Direction: "in", Action: "allow", Protocol: "tcp", Port: strconv.Itoa(port), Peer: "any"}).Validate()
		if err != nil {
			return nil, err
		}
		ref := richRuleRef{Selector: selector, Rule: renderRichRule(rule), Permanent: true}
		state, err := m.observeRichRule(ctx, strings.TrimPrefix(ref.field(), "firewalld-rich:"))
		if err != nil {
			return nil, err
		}
		if state == "absent" {
			steps = append(steps, step{Field: ref.field(), Before: "absent", After: "present",
				Forward: command{"firewall-offline-cmd", ref.args("add")[1:]},
				Reverse: command{"firewall-offline-cmd", ref.args("remove")[1:]}})
		}
	}
	return append(steps, service...), nil
}
