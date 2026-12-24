package firewall

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
)

type ufwCoexistState struct {
	Docker   bool
	Foreign  map[string][]string
	Policies map[string]string
	UFW      map[string][]string
}

type ufwCoexistPlan struct {
	State  ufwCoexistState
	Config [32]byte
	Sysctl map[string]string
}

var ufwBaseChains = []string{"INPUT", "OUTPUT", "FORWARD"}

func ufwChainPrefix(family string) string {
	if family == "ip6" {
		return "ufw6-"
	}
	return "ufw-"
}

func ufwPrimaryJump(family, chain, target string) bool {
	if !slices.Contains(ufwBaseChains, chain) {
		return false
	}
	for _, part := range []string{"before-logging-", "before-", "after-", "after-logging-", "reject-", "track-"} {
		if target == ufwChainPrefix(family)+part+strings.ToLower(chain) {
			return true
		}
	}
	return false
}

func dockerFilterChain(name string) bool {
	return slices.Contains([]string{"DOCKER", "DOCKER-USER", "DOCKER-FORWARD", "DOCKER-CT", "DOCKER-BRIDGE",
		"DOCKER-INTERNAL", "DOCKER-ISOLATION-STAGE-1", "DOCKER-ISOLATION-STAGE-2"}, name)
}

func inspectUFWCoexistNFT(raw string, inactive bool) (ufwCoexistState, error) {
	state := ufwCoexistState{Foreign: map[string][]string{}, Policies: map[string]string{}, UFW: map[string][]string{}}
	var result struct {
		Objects []map[string]json.RawMessage `json:"nftables"`
	}
	if json.Unmarshal([]byte(raw), &result) != nil || len(result.Objects) == 0 || len(result.Objects[0]["metainfo"]) == 0 {
		return state, errors.New("无法读取 nftables 试用快照")
	}
	ufwForwardSeen := map[string]bool{}
	for _, object := range result.Objects[1:] {
		if len(object) != 1 {
			return state, errors.New("无法识别 nftables 对象")
		}
		for kind, value := range object {
			var item struct {
				Family, Table, Chain, Name, Policy, Hook string
				Expr                                     []map[string]json.RawMessage
			}
			if json.Unmarshal(value, &item) != nil || (item.Family != "ip" && item.Family != "ip6") {
				return state, errors.New("存在未知来源的 nftables 对象")
			}
			var fields map[string]json.RawMessage
			if json.Unmarshal(value, &fields) != nil {
				return state, errors.New("无法读取 nftables 对象属性")
			}
			delete(fields, "handle")
			key := item.Family + "/" + item.Table + "/" + kind + "/" + item.Chain + item.Name
			switch kind {
			case "table":
				if !emptyIPTablesNFTObject(object) {
					return state, fmt.Errorf("存在非 iptables 兼容表 %s", item.Name)
				}
			case "chain":
				if item.Table == "filter" {
					switch {
					case slices.Contains(ufwBaseChains, item.Name):
						if item.Hook != strings.ToLower(item.Name) || (item.Policy != "accept" && item.Policy != "drop") {
							return state, fmt.Errorf("共享链 %s 的策略无法安全恢复", item.Name)
						}
						state.Policies[item.Family+"/"+item.Name] = item.Policy
						delete(fields, "policy")
					case strings.HasPrefix(item.Name, ufwChainPrefix(item.Family)) && item.Hook == "":
						state.UFW[key] = []string{}
						continue
					case dockerFilterChain(item.Name) && item.Hook == "":
						state.Docker = true
					case item.Name == "1PANEL_FORWARD" && item.Hook == "":
						// 只允许空链，非空规则会在下面的规则检查中拦截。
					default:
						return state, fmt.Errorf("无法确认过滤链 %s 的归属", item.Name)
					}
				} else if !emptyIPTablesNFTObject(object) && !(item.Table == "nat" && item.Name == "DOCKER" && item.Hook == "") &&
					!(item.Table == "nat" && slices.Contains([]string{"1PANEL_PREROUTING", "1PANEL_POSTROUTING"}, item.Name) && item.Hook == "") {
					return state, fmt.Errorf("无法确认 %s / %s 链的归属", item.Table, item.Name)
				}
			case "rule":
				var jump struct{ Target string }
				for _, expr := range item.Expr {
					if data := expr["counter"]; len(data) != 0 {
						expr["counter"] = json.RawMessage("{}")
					}
					if data := expr["jump"]; len(data) != 0 {
						_ = json.Unmarshal(data, &jump)
					}
				}
				if item.Table == "filter" && ufwPrimaryJump(item.Family, item.Chain, jump.Target) {
					for _, expr := range item.Expr {
						if len(expr) != 1 || (expr["jump"] == nil && expr["counter"] == nil) {
							return state, errors.New("UFW 跳转包含自定义条件")
						}
					}
					state.UFW[key] = append(state.UFW[key], jump.Target)
					if item.Chain == "FORWARD" {
						ufwForwardSeen[item.Family] = true
					}
					continue
				}
				if item.Table == "filter" && strings.HasPrefix(item.Chain, ufwChainPrefix(item.Family)) && !inactive {
					continue
				}
				if item.Table == "filter" {
					if !(dockerFilterChain(item.Chain) || (item.Chain == "FORWARD" && dockerFilterChain(jump.Target) && !ufwForwardSeen[item.Family])) {
						return state, fmt.Errorf("无法安全接管 %s / filter / %s 中的运行规则", item.Family, item.Chain)
					}
				} else if !(item.Table == "nat" && slices.Contains([]string{"PREROUTING", "OUTPUT", "POSTROUTING", "DOCKER"}, item.Chain)) &&
					!(item.Table == "raw" && (item.Chain == "PREROUTING" || item.Chain == "OUTPUT")) {
					return state, fmt.Errorf("无法确认 %s / %s 中的规则归属", item.Table, item.Chain)
				}
				fields["expr"], _ = json.Marshal(item.Expr)
			default:
				return state, fmt.Errorf("无法确认 nftables %s 对象的归属", kind)
			}
			normalized, _ := json.Marshal(fields)
			state.Foreign[key] = append(state.Foreign[key], string(normalized))
		}
	}
	if !state.Docker || len(state.Policies) != 6 {
		return state, errors.New("未检测到受支持的 Docker 规则布局和完整的 IPv4、IPv6 共享链")
	}
	return state, nil
}

func (m *Manager) readUFWCoexistState(ctx context.Context, inactive bool) (ufwCoexistState, error) {
	raw, err := m.run(ctx, "nft", "-j", "list", "ruleset")
	if err != nil {
		return ufwCoexistState{}, err
	}
	return inspectUFWCoexistNFT(raw, inactive)
}

func (m *Manager) checkUFWCoexist(ctx context.Context) error {
	if _, err := m.readUFWCoexistPlan(ctx); err != nil {
		return err
	}
	return m.checkUFWCoexistPorts(ctx)
}

func (m *Manager) planUFWCoexist(ctx context.Context) (step, error) {
	plan, err := m.readUFWCoexistPlan(ctx)
	if err != nil {
		return step{}, err
	}
	if err := m.checkUFWCoexistPorts(ctx); err != nil {
		return step{}, err
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return step{}, err
	}
	return step{
		Field: "ufw-runtime", Before: "disable", After: "enable",
		Forward: command{"ufw-coexist", []string{"enable", string(raw)}},
		Reverse: command{"ufw-coexist", []string{"restore", string(raw)}},
	}, nil
}

func (m *Manager) checkUFWCoexistPorts(ctx context.Context) error {
	ports, err := m.RequiredPorts(ctx)
	if err != nil {
		return err
	}
	rules, err := readUFWConfiguredRules(ctx, m.run)
	if err != nil {
		return err
	}
	for _, port := range ports {
		if !slices.ContainsFunc(rules, func(line string) bool {
			rule, ok := ufwSimpleRule(line)
			if !ok || rule.Action != "allow" || rule.Direction != "in" || rule.Protocol != "tcp" {
				return false
			}
			first, last, ranged := strings.Cut(rule.Port, ":")
			start, _ := strconv.Atoi(first)
			end := start
			if ranged {
				end, _ = strconv.Atoi(last)
			}
			return port >= start && port <= end
		}) {
			return fmt.Errorf("UFW 中没有检测到管理端口 %d/tcp 的明确放行规则", port)
		}
	}
	return nil
}

func (m *Manager) readUFWCoexistPlan(ctx context.Context) (ufwCoexistPlan, error) {
	plan := ufwCoexistPlan{Sysctl: map[string]string{}}
	status, err := m.run(ctx, "firewall-cmd", "--state")
	if !errors.Is(err, errToolUnavailable) && strings.TrimSpace(status) != "not running" {
		return plan, errors.New("无法确认 firewalld 已停止")
	}
	for _, tool := range []string{"iptables", "ip6tables"} {
		version, err := m.run(ctx, tool, "-V")
		if err != nil || !strings.Contains(version, "(nf_tables)") {
			return plan, errors.New("UFW 共存试用要求 IPv4 和 IPv6 使用 iptables-nft")
		}
		out, err := m.run(ctx, tool+"-legacy-save")
		if err != nil && !errors.Is(err, errToolUnavailable) {
			return plan, fmt.Errorf("无法读取 %s 的 legacy 规则", tool)
		}
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "-") || (strings.HasPrefix(line, ":") && !strings.Contains(line, " ACCEPT ")) {
				return plan, errors.New("存在独立的 iptables-legacy 规则")
			}
		}
	}
	plan.State, err = m.readUFWCoexistState(ctx, true)
	if err != nil {
		return plan, err
	}
	config, keys, err := readUFWCoexistConfig()
	if err != nil {
		return plan, err
	}
	plan.Config = config
	for _, key := range keys {
		value, err := m.run(ctx, "sysctl", "-n", key)
		if err != nil {
			return plan, fmt.Errorf("无法记录 %s 以供回退", key)
		}
		if _, err := strconv.Atoi(strings.TrimSpace(value)); err != nil {
			return plan, fmt.Errorf("无法识别 %s 的当前值", key)
		}
		plan.Sysctl[key] = strings.TrimSpace(value)
	}
	return plan, nil
}

func readUFWCoexistConfig() ([32]byte, []string, error) {
	var config strings.Builder
	var hash [32]byte
	settings := map[string]string{}
	defaults, err := os.ReadFile("/etc/default/ufw")
	if err != nil {
		return hash, nil, err
	}
	config.Write(defaults)
	for _, line := range strings.Split(string(defaults), "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			settings[key] = strings.Trim(strings.TrimSpace(value), "\"'")
		}
	}
	if settings["MANAGE_BUILTINS"] != "no" || settings["IPV6"] != "yes" ||
		settings["IPT_SYSCTL"] != "/etc/ufw/sysctl.conf" || settings["IPT_MODULES"] != "" {
		return hash, nil, errors.New("UFW 配置包含无法隔离的全局规则或内核设置")
	}
	for _, script := range []string{"/etc/ufw/before.init", "/etc/ufw/after.init"} {
		info, err := os.Stat(script)
		if (err != nil && !errors.Is(err, os.ErrNotExist)) || (err == nil && info.Mode().Perm()&0o111 != 0) {
			return hash, nil, errors.New("UFW 包含额外的可执行启停脚本")
		}
	}
	for _, family := range []string{"", "6"} {
		prefix := "ufw" + family + "-"
		for _, kind := range []string{"before", "after", "user"} {
			content, err := os.ReadFile("/etc/ufw/" + kind + family + ".rules")
			if err != nil {
				return hash, nil, err
			}
			config.Write(content)
			for _, line := range strings.Split(string(content), "\n") {
				line = strings.TrimSpace(line)
				fields := strings.Fields(line)
				if len(fields) == 0 || strings.HasPrefix(line, "#") || line == "*filter" || line == "COMMIT" ||
					(strings.HasPrefix(fields[0], ":"+prefix) && len(fields) == 3 && fields[1] == "-") ||
					(len(fields) >= 3 && (fields[0] == "-A" || fields[0] == "-I") && strings.HasPrefix(fields[1], prefix)) {
					continue
				}
				return hash, nil, errors.New("UFW 配置会修改其专用过滤链以外的规则")
			}
		}
	}
	sysctl, err := os.ReadFile(settings["IPT_SYSCTL"])
	if err != nil {
		return hash, nil, err
	}
	config.Write(sysctl)
	var keys []string
	for _, line := range strings.Split(string(sysctl), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.ReplaceAll(strings.TrimSpace(key), "/", ".")
		if _, err := strconv.Atoi(strings.TrimSpace(value)); !ok || err != nil || !validUFWCoexistSysctl(key) {
			return hash, nil, errors.New("UFW 配置了试用流程无法安全恢复的内核参数")
		}
		keys = append(keys, key)
	}
	return sha256.Sum256([]byte(config.String())), keys, nil
}

func validUFWCoexistSysctl(key string) bool {
	return slices.Contains([]string{
		"net.ipv4.conf.all.accept_redirects", "net.ipv4.conf.default.accept_redirects",
		"net.ipv6.conf.all.accept_redirects", "net.ipv6.conf.default.accept_redirects",
		"net.ipv4.icmp_echo_ignore_broadcasts", "net.ipv4.icmp_ignore_bogus_error_responses",
		"net.ipv4.icmp_echo_ignore_all", "net.ipv4.conf.all.log_martians", "net.ipv4.conf.default.log_martians",
	}, key)
}

func (m *Manager) executeUFWCoexist(ctx context.Context, args []string) error {
	var plan ufwCoexistPlan
	if len(args) != 2 || json.Unmarshal([]byte(args[1]), &plan) != nil || len(plan.State.Policies) != 6 {
		return errors.New("UFW 共存试用记录无效")
	}
	switch args[0] {
	case "enable":
		if _, err := m.run(ctx, "ufw", "--force", "enable"); err != nil {
			return err
		}
		after, err := m.readUFWCoexistState(ctx, false)
		if err != nil {
			return err
		}
		if !sameForeignFirewall(plan.State, after) {
			return errors.New("启用 UFW 后 Docker 或其他保留规则发生变化")
		}
		return nil
	case "restore":
		return m.restoreUFWCoexist(ctx, plan)
	default:
		return errors.New("未知的 UFW 共存试用操作")
	}
}

func (m *Manager) verifyUFWCoexistPlan(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("UFW 共存试用记录无效")
	}
	if err := m.ensureUFWBoot(ctx, "disable"); err != nil {
		return err
	}
	current, err := m.readUFWCoexistPlan(ctx)
	if err != nil {
		return err
	}
	actual, err := json.Marshal(current)
	if err != nil || string(actual) != args[1] {
		return errors.New("UFW 或 Docker 规则已变化，请重新预检")
	}
	return m.checkUFWCoexistPorts(ctx)
}

func sameForeignFirewall(before, after ufwCoexistState) bool {
	a, _ := json.Marshal(before.Foreign)
	b, _ := json.Marshal(after.Foreign)
	return string(a) == string(b)
}

func (m *Manager) restoreUFWCoexist(ctx context.Context, plan ufwCoexistPlan) error {
	config, _, err := readUFWCoexistConfig()
	if err != nil || config != plan.Config {
		return errors.New("UFW 配置在试用期间发生变化，无法安全执行回退")
	}
	before, _ := m.readUFWCoexistState(ctx, false)
	_, rollbackErr := m.run(ctx, "ufw", "--force", "disable")
	for _, family := range []string{"ip", "ip6"} {
		tool := "iptables-nft"
		if family == "ip6" {
			tool = "ip6tables-nft"
		}
		for _, chain := range ufwBaseChains {
			policy := plan.State.Policies[family+"/"+chain]
			if policy != "accept" && policy != "drop" {
				return errors.New("共享链回退策略无效")
			}
			_, err := m.run(ctx, tool, "-w", "5", "-P", chain, strings.ToUpper(policy))
			rollbackErr = errors.Join(rollbackErr, err)
		}
	}
	for key, value := range plan.Sysctl {
		if _, err := strconv.Atoi(value); err != nil || !validUFWCoexistSysctl(key) {
			return errors.New("内核参数回退记录无效")
		}
		if current, err := m.run(ctx, "sysctl", "-n", key); err != nil || strings.TrimSpace(current) != value {
			_, err := m.run(ctx, "sysctl", "-w", key+"="+value)
			rollbackErr = errors.Join(rollbackErr, err)
		}
	}
	after, err := m.readUFWCoexistState(ctx, true)
	if err != nil {
		return errors.Join(rollbackErr, err)
	}
	for key, value := range plan.State.Policies {
		if after.Policies[key] != value {
			rollbackErr = errors.Join(rollbackErr, fmt.Errorf("未恢复共享链 %s 的策略", key))
		}
	}
	if before.Docker && !sameForeignFirewall(before, after) {
		rollbackErr = errors.Join(rollbackErr, errors.New("回退期间检测到 Docker 或其他保留规则发生变化"))
	}
	if rollbackErr == nil {
		return m.removeNewInactiveUFWChains(ctx, plan.State, after)
	}
	return rollbackErr
}

func (m *Manager) removeNewInactiveUFWChains(ctx context.Context, before, after ufwCoexistState) error {
	for _, family := range []string{"ip", "ip6"} {
		tool := "iptables-nft"
		if family == "ip6" {
			tool = "ip6tables-nft"
		}
		for _, chain := range ufwBaseChains {
			key := family + "/filter/rule/" + chain
			for _, target := range after.UFW[key] {
				if !slices.Contains(before.UFW[key], target) {
					if _, err := m.run(ctx, tool, "-w", "5", "-D", chain, "-j", target); err != nil {
						return err
					}
				}
			}
		}
		for key := range after.UFW {
			chain, ok := strings.CutPrefix(key, family+"/filter/chain/")
			if _, existed := before.UFW[key]; ok && !existed {
				if _, err := m.run(ctx, tool, "-w", "5", "-X", chain); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
