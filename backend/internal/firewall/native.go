package firewall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type NativeProfile struct {
	Engine   string      `json:"engine"`
	Enabled  bool        `json:"enabled"`
	Incoming string      `json:"incoming"`
	Outgoing string      `json:"outgoing"`
	Rules    []RuleInput `json:"rules"`
}

func (m *Manager) profileFile() string { return filepath.Join(m.dir, "firewall-profile.json") }

func (m *Manager) Profile() (*NativeProfile, error) {
	raw, err := os.ReadFile(m.profileFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p NativeProfile
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return &p, p.validate()
}

func (p NativeProfile) validate() error {
	if p.Engine != "nftables" && p.Engine != "iptables-legacy" && p.Engine != "iptables-nft" {
		return errors.New("无效的本机防火墙后端")
	}
	for _, action := range []string{p.Incoming, p.Outgoing} {
		if action != "allow" && action != "deny" && action != "reject" {
			return errors.New("无效的本机防火墙默认策略")
		}
	}
	for _, item := range p.Rules {
		valid, err := item.Validate()
		if err != nil || valid != item || item.Local != "" {
			return errors.New("本机防火墙规则无效")
		}
	}
	return nil
}

func (p NativeProfile) marker() string {
	if !p.Enabled {
		return ""
	}
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func (p NativeProfile) fields() []string {
	if p.Engine == "nftables" {
		return []string{"native-nft"}
	}
	mode := strings.TrimPrefix(p.Engine, "iptables-")
	return []string{"native-ipv4-" + mode, "native-ipv6-" + mode}
}

func (m *Manager) planNative(ctx context.Context, change Change) ([]step, *NativeProfile, error) {
	old, err := m.Profile()
	if err != nil {
		return nil, nil, err
	}
	if old == nil {
		if change.Operation != "initialize" {
			return nil, nil, errors.New("请先初始化本机防火墙配置")
		}
		if err := m.ensureUnconfiguredHost(ctx); err != nil {
			return nil, nil, err
		}
		old = &NativeProfile{Engine: change.Backend, Incoming: "deny", Outgoing: "allow"}
	}
	if old.Engine != change.Backend {
		return nil, nil, errors.New("已有其他后端的本机防火墙配置")
	}
	next := *old
	next.Rules = slices.Clone(old.Rules)
	switch change.Operation {
	case "initialize":
		existing, err := m.Profile()
		if err != nil || existing != nil || len(change.Ports) == 0 || len(change.Ports) > 8 {
			return nil, nil, errors.New("初始化要求未配置的主机及面板与 SSH 端口")
		}
		next.Enabled = true
		for _, port := range change.Ports {
			r, err := (RuleInput{Action: "allow", Direction: "in", Protocol: "tcp", Port: strconv.Itoa(port), Peer: "any"}).Validate()
			if err != nil {
				return nil, nil, err
			}
			if !slices.Contains(next.Rules, r) {
				next.Rules = append(next.Rules, r)
			}
		}
	case "enable":
		next.Enabled = true
	case "disable":
		next.Enabled = false
	case "policy":
		switch change.Direction {
		case "incoming":
			next.Incoming = change.Policy
		case "outgoing":
			next.Outgoing = change.Policy
		default:
			return nil, nil, errors.New("无效的默认策略方向")
		}
	case "add", "edit", "delete":
		pos := len(next.Rules)
		if change.Operation != "add" {
			previous, err := change.Previous.Validate()
			if err != nil {
				return nil, nil, err
			}
			pos = slices.Index(next.Rules, previous)
			if pos < 0 {
				return nil, nil, errors.New("规则已发生变化")
			}
			next.Rules = slices.Delete(next.Rules, pos, pos+1)
		}
		if change.Operation != "delete" {
			rule, err := change.Rule.Validate()
			if err != nil {
				return nil, nil, err
			}
			if slices.Contains(next.Rules, rule) {
				return nil, nil, errors.New("规则已存在")
			}
			next.Rules = slices.Insert(next.Rules, pos, rule)
		}
	default:
		return nil, nil, errors.New("不支持的规则变更")
	}
	if err := next.validate(); err != nil {
		return nil, nil, err
	}
	if old.Enabled == next.Enabled && old.Incoming == next.Incoming && old.Outgoing == next.Outgoing && slices.Equal(old.Rules, next.Rules) {
		return nil, nil, errors.New("没有需要应用的变更")
	}
	steps := []step{}
	for _, field := range next.fields() {
		if old.marker() == next.marker() {
			continue
		}
		current, err := m.observeNative(ctx, field)
		if err != nil || current != old.marker() {
			return nil, nil, errors.New("内核规则与面板管理的配置不一致")
		}
		steps = append(steps, step{
			Field: field, Before: old.marker(), After: next.marker(),
			Forward: nativeCommand(field, old.marker(), next),
			Reverse: nativeCommand(field, next.marker(), *old),
		})
	}
	return steps, &next, nil
}

func nativeCommand(field, current string, next NativeProfile) command {
	data, _ := json.Marshal(next)
	return command{"@native", []string{field, current, string(data)}}
}

func (m *Manager) execute(ctx context.Context, cmd command) error {
	if cmd.Tool == "ufw-coexist" {
		return m.executeUFWCoexist(ctx, cmd.Args)
	}
	if cmd.Tool == "@ufw-position" {
		return m.applyUFWPosition(ctx, cmd.Args)
	}
	if cmd.Tool == "@firewalld-target" {
		return m.applyFirewalldTarget(ctx, cmd.Args)
	}
	if cmd.Tool != "@native" {
		_, err := m.run(ctx, cmd.Tool, cmd.Args...)
		return err
	}
	if len(cmd.Args) != 3 {
		return errors.New("无效的本机防火墙计划")
	}
	var profile NativeProfile
	if err := json.Unmarshal([]byte(cmd.Args[2]), &profile); err != nil {
		return err
	}
	if err := profile.validate(); err != nil || !slices.Contains(profile.fields(), cmd.Args[0]) {
		return errors.New("无效的本机防火墙计划")
	}
	return m.applyNative(ctx, cmd.Args[0], cmd.Args[1], profile)
}

func (m *Manager) applyNative(ctx context.Context, field, current string, profile NativeProfile) error {
	status, err := m.observeNative(ctx, field)
	if err != nil || status != current {
		return errors.New("本机防火墙规则已发生变化")
	}
	if status == profile.marker() {
		return nil
	}
	tool, script := "nft", renderNFT(current, profile)
	if field != "native-nft" {
		tool = nativeIPTool(field) + "-restore"
		script = renderIPTables(field, current, profile)
	}
	file, err := os.CreateTemp(m.dir, ".firewall-rules-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(script)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	check := []string{"-c", "-f", file.Name()}
	apply := []string{"-f", file.Name()}
	if field != "native-nft" {
		check = []string{"--wait", "5", "--test", "--noflush", file.Name()}
		apply = []string{"--wait", "5", "--noflush", file.Name()}
	}
	if _, err := m.run(ctx, tool, check...); err != nil {
		return errors.New("本机防火墙规则预检失败")
	}
	if _, err := m.run(ctx, tool, apply...); err != nil {
		return errors.New("本机防火墙工具未确认写入")
	}
	return nil
}

func (m *Manager) observeNative(ctx context.Context, field string) (string, error) {
	if field != "native-nft" {
		if !slices.Contains([]string{"native-ipv4-legacy", "native-ipv6-legacy", "native-ipv4-nft", "native-ipv6-nft"}, field) {
			return "", errors.New("无效的内核规则视图")
		}
		out, err := m.run(ctx, nativeIPTool(field)+"-save", "-t", "filter")
		if err != nil {
			return "", errors.New("无法读取 iptables 规则")
		}
		marker, err := iptablesMarker(out)
		if err != nil || marker == "" {
			return marker, err
		}
		profile, err := m.findNativeProfile(field, marker)
		if err != nil {
			return "", err
		}
		expected := renderIPTables(field, "", *profile)
		for _, prefix := range []string{"-A EDIN_" + marker + " ", "-A EDOUT_" + marker + " "} {
			if countLinesWithPrefix(expected, prefix) != countLinesWithPrefix(out, prefix) {
				return "", errors.New("iptables 管理链包含外部改动")
			}
		}
		return marker, nil
	}
	out, err := m.run(ctx, "nft", "-j", "list", "tables")
	if err != nil {
		return "", errors.New("无法读取 nftables")
	}
	var objects struct {
		Items []struct {
			Table struct {
				Family string
				Name   string
			}
		} `json:"nftables"`
	}
	if err := json.Unmarshal([]byte(out), &objects); err != nil {
		return "", err
	}
	for _, item := range objects.Items {
		if item.Table.Family == "inet" && item.Table.Name == "easy_deploy" {
			table, err := m.run(ctx, "nft", "-s", "list", "table", "inet", "easy_deploy")
			if err != nil {
				return "", err
			}
			lines := strings.Split(table, "\n")
			if len(lines) > 1 {
				marker, ok := strings.CutPrefix(strings.TrimSpace(lines[1]), "comment \"easy-deploy:")
				if ok {
					marker, ok = strings.CutSuffix(marker, "\"")
					if ok && validProfileMarker(marker) {
						profile, err := m.findNativeProfile(field, marker)
						if err != nil {
							return "", err
						}
						if err := m.verifyNFTTable(ctx, *profile); err != nil {
							return "", err
						}
						return marker, nil
					}
				}
			}
			return "", errors.New("nftables 同名规则表归属不明")
		}
	}
	return "", nil
}

func countLinesWithPrefix(text, prefix string) int {
	count := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix) {
			count++
		}
	}
	return count
}

func (m *Manager) findNativeProfile(field, marker string) (*NativeProfile, error) {
	current, err := m.Profile()
	if err != nil {
		return nil, err
	}
	record, err := m.read()
	if err != nil {
		return nil, err
	}
	for _, candidate := range []*NativeProfile{current, record.Candidate} {
		if candidate != nil && slices.Contains(candidate.fields(), field) && candidate.marker() == marker {
			return candidate, nil
		}
	}
	return nil, errors.New("找不到与内核管理规则匹配的防火墙配置")
}

func (m *Manager) verifyNFTTable(ctx context.Context, profile NativeProfile) error {
	out, err := m.run(ctx, "nft", "-j", "list", "table", "inet", "easy_deploy")
	if err != nil {
		return err
	}
	var data struct {
		Objects []map[string]json.RawMessage `json:"nftables"`
	}
	if err := json.Unmarshal([]byte(out), &data); err != nil {
		return err
	}
	chains, rules := 0, 0
	for _, object := range data.Objects {
		for kind := range object {
			switch kind {
			case "metainfo", "table":
			case "chain":
				chains++
			case "rule":
				rules++
			default:
				return errors.New("nftables 管理表包含外部对象")
			}
		}
	}
	if chains != 2 || rules != countLinesWithPrefix(renderNFT("", profile), "add rule ") {
		return errors.New("nftables 管理表包含外部改动")
	}
	return nil
}

func validProfileMarker(s string) bool {
	if len(s) != 16 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func renderNFT(current string, p NativeProfile) string {
	var b strings.Builder
	if current != "" {
		b.WriteString("delete table inet easy_deploy\n")
	}
	if !p.Enabled {
		return b.String()
	}
	fmt.Fprintf(&b, "create table inet easy_deploy { comment \"easy-deploy:%s\"; }\n", p.marker())
	for _, direction := range []string{"input", "output"} {
		fmt.Fprintf(&b, "create chain inet easy_deploy %s { type filter hook %s priority 0; policy accept; }\n", direction, direction)
		prefix := "add rule inet easy_deploy " + direction + " "
		fmt.Fprintln(&b, prefix+"ct state established,related accept")
		if direction == "input" {
			fmt.Fprintln(&b, prefix+"iifname \"lo\" accept")
		} else {
			fmt.Fprintln(&b, prefix+"oifname \"lo\" accept")
		}
		fmt.Fprintln(&b, prefix+"meta l4proto ipv6-icmp accept")
		for _, r := range p.Rules {
			if (r.Direction == "in") != (direction == "input") {
				continue
			}
			address := ""
			if r.Peer != "any" {
				family := "ip"
				if strings.Contains(r.Peer, ":") {
					family = "ip6"
				}
				field := "saddr"
				if direction == "output" {
					field = "daddr"
				}
				address = fmt.Sprintf("%s %s %s ", family, field, r.Peer)
			}
			fmt.Fprintf(&b, "%s%s%s dport %s %s\n", prefix, address, r.Protocol, strings.ReplaceAll(r.Port, ":", "-"), nftAction(r.Action))
		}
		action := p.Incoming
		if direction == "output" {
			action = p.Outgoing
		}
		fmt.Fprintln(&b, prefix+nftAction(action))
	}
	return b.String()
}

func nftAction(action string) string {
	return map[string]string{"allow": "accept", "deny": "drop", "reject": "reject"}[action]
}

func nativeIPTool(field string) string {
	if strings.Contains(field, "ipv6") {
		return "ip6tables-" + strings.TrimPrefix(field, "native-ipv6-")
	}
	return "iptables-" + strings.TrimPrefix(field, "native-ipv4-")
}

func iptablesMarker(output string) (string, error) {
	var found string
	input, outputHook := false, false
	ownedChains := map[string]bool{}
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(line, ":EDIN_") || strings.HasPrefix(line, ":EDOUT_") {
			name, _, _ := strings.Cut(strings.TrimPrefix(line, ":"), " ")
			ownedChains[name] = true
		}
		if !strings.HasPrefix(line, "-A INPUT ") && !strings.HasPrefix(line, "-A OUTPUT ") {
			continue
		}
		_, chain, ok := strings.Cut(line, " -j ED")
		if !ok {
			continue
		}
		dir := "IN_"
		if strings.HasPrefix(line, "-A OUTPUT ") {
			dir = "OUT_"
		}
		marker, valid := strings.CutPrefix(chain, dir)
		if !valid || !validProfileMarker(marker) || !(strings.Contains(line, " --comment easy-deploy:"+marker+" ") ||
			strings.Contains(line, " --comment \"easy-deploy:"+marker+"\" ")) ||
			(found != "" && found != marker) {
			return "", errors.New("iptables 同名规则链归属不明")
		}
		found = marker
		if dir == "IN_" {
			if input {
				return "", errors.New("iptables 入站管理链重复")
			}
			input = true
		} else {
			if outputHook {
				return "", errors.New("iptables 出站管理链重复")
			}
			outputHook = true
		}
	}
	if (found != "" || len(ownedChains) > 0) &&
		(!input || !outputHook || len(ownedChains) != 2 || !ownedChains["EDIN_"+found] || !ownedChains["EDOUT_"+found]) {
		return "", errors.New("iptables 管理链状态不一致")
	}
	return found, nil
}

func renderIPTables(field, current string, p NativeProfile) string {
	var b strings.Builder
	b.WriteString("*filter\n")
	marker := p.marker()
	if p.Enabled {
		fmt.Fprintf(&b, ":EDIN_%s - [0:0]\n:EDOUT_%s - [0:0]\n", marker, marker)
	}
	for _, dir := range []string{"INPUT", "OUTPUT"} {
		name := "EDIN_"
		if dir == "OUTPUT" {
			name = "EDOUT_"
		}
		if current != "" {
			old := name + current
			fmt.Fprintf(&b, "-D %s -m comment --comment easy-deploy:%s -j %s\n-F %s\n-X %s\n", dir, current, old, old, old)
		}
		if !p.Enabled {
			continue
		}
		chain := name + marker
		fmt.Fprintf(&b, "-I %s 1 -m comment --comment easy-deploy:%s -j %s\n", dir, marker, chain)
		fmt.Fprintf(&b, "-A %s -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN\n", chain)
		selector := "-i"
		peerFlag := "-s"
		action := p.Incoming
		if dir == "OUTPUT" {
			selector, peerFlag, action = "-o", "-d", p.Outgoing
		}
		fmt.Fprintf(&b, "-A %s %s lo -j RETURN\n", chain, selector)
		ipv6 := strings.Contains(field, "ipv6")
		if ipv6 {
			fmt.Fprintf(&b, "-A %s -p ipv6-icmp -j RETURN\n", chain)
		}
		for _, r := range p.Rules {
			if (r.Direction == "in") != (dir == "INPUT") || (r.Peer != "any" && strings.Contains(r.Peer, ":") != ipv6) {
				continue
			}
			peer := ""
			if r.Peer != "any" {
				peer = " " + peerFlag + " " + r.Peer
			}
			fmt.Fprintf(&b, "-A %s%s -p %s --dport %s -j %s\n", chain, peer, r.Protocol, r.Port, iptablesAction(r.Action))
		}
		fmt.Fprintf(&b, "-A %s -j %s\n", chain, iptablesAction(action))
	}
	b.WriteString("COMMIT\n")
	return b.String()
}

type NativeView struct {
	Engine    string   `json:"engine"`
	Enabled   bool     `json:"enabled"`
	Incoming  string   `json:"incoming"`
	Outgoing  string   `json:"outgoing"`
	Available []string `json:"available"`
}

func (m *Manager) NativeSnapshot(ctx context.Context, snapshot *Snapshot) (NativeView, error) {
	view := NativeView{}
	p, err := m.Profile()
	if err != nil {
		return view, err
	}
	record, err := m.read()
	if err != nil {
		return view, err
	}
	if record.Candidate != nil && record.Started == len(record.Steps) {
		p = record.Candidate
	}
	if p == nil {
		if record.ID == "" && m.ensureUnconfiguredHost(ctx) == nil {
			for _, backend := range snapshot.Backends {
				switch backend.Name {
				case "nf_tables":
					view.Available = append(view.Available, "nftables")
				case "iptables-nft", "iptables-legacy":
					view.Available = append(view.Available, backend.Name)
				}
			}
		}
		return view, nil
	}
	view.Engine, view.Enabled, view.Incoming, view.Outgoing = p.Engine, p.Enabled, p.Incoming, p.Outgoing
	snapshot.Rules = slices.DeleteFunc(snapshot.Rules, func(rule Rule) bool {
		if !p.Enabled {
			return false
		}
		marker := p.marker()
		return (rule.Source == "nf_tables" && p.Engine == "nftables" && strings.HasPrefix(rule.Scope, "inet / easy_deploy / ")) ||
			(rule.Source == p.Engine && (strings.HasSuffix(rule.Scope, " / EDIN_"+marker) || strings.HasSuffix(rule.Scope, " / EDOUT_"+marker))) ||
			(rule.Source == p.Engine && (strings.HasSuffix(rule.Description, "-j EDIN_"+marker) || strings.HasSuffix(rule.Description, "-j EDOUT_"+marker)))
	})
	for i, r := range p.Rules {
		snapshot.Rules = append(snapshot.Rules, Rule{
			ID: -i - 1, Direction: r.Direction, Source: p.Engine, Scope: "面板管理",
			Action: r.Action, Protocol: r.Protocol, Port: r.Port, Peer: r.Peer, Description: r.Remark, Editable: &r,
		})
	}
	return view, nil
}

func iptablesAction(action string) string {
	if action == "allow" {
		return "RETURN"
	}
	return strings.ToUpper(nftAction(action))
}
