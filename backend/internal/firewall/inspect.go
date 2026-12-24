package firewall

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type Rule struct {
	ufwLocal    string
	ufwHook     bool
	Editable    *RuleInput `json:"editable,omitempty"`
	ID          int        `json:"id"`
	Direction   string     `json:"direction"`
	Source      string     `json:"source"`
	Scope       string     `json:"scope"`
	Action      string     `json:"action"`
	Protocol    string     `json:"protocol"`
	Port        string     `json:"port"`
	Peer        string     `json:"peer"`
	Description string     `json:"description"`
}

type Backend struct {
	Name    string `json:"name"`
	Runtime string `json:"runtime"`
	Boot    string `json:"boot"`
}

type Snapshot struct {
	Backends                 []Backend
	Rules                    []Rule
	Warnings                 []string
	UFWInitializationBlocker string
}

var errToolUnavailable = errors.New("防火墙命令不可用")

type probeCommand func(context.Context, string, ...string) (string, error)

func Inspect(ctx context.Context) Snapshot {
	if runtime.GOOS != "linux" {
		return Snapshot{Backends: []Backend{}, Warnings: []string{"本机防火墙仅支持 Linux。"}}
	}
	return inspect(ctx, runProbe)
}

func runProbe(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return runCommand(ctx, name, args...)
}

func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	var path string
	for _, dir := range []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"} {
		candidate := filepath.Join(dir, name)
		info, err := os.Stat(candidate)
		if err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			path = candidate
			break
		}
	}
	if path == "" {
		return "", errToolUnavailable
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	output, err := cmd.Output()
	return string(output), err
}

func inspect(ctx context.Context, run probeCommand) Snapshot {
	result := Snapshot{Backends: []Backend{}, Warnings: []string{}}
	ufw, err := run(ctx, "ufw", "status", "numbered")
	ufwActive := false
	if !errors.Is(err, errToolUnavailable) {
		state := "unknown"
		switch {
		case err == nil && strings.HasPrefix(ufw, "Status: active"):
			state = "active"
			ufwActive = true
			result.Rules = append(result.Rules, parseUFW(ufw)...)
		case err == nil && strings.HasPrefix(ufw, "Status: inactive"):
			state = "inactive"
			if rules, err := readUFWConfiguredRules(ctx, run); err != nil {
				result.UFWInitializationBlocker = err.Error()
				result.Warnings = append(result.Warnings, err.Error())
			} else if len(rules) > 0 {
				result.UFWInitializationBlocker = "UFW 已有保存的规则，请使用「启用」加载现有配置"
				result.Rules = append(result.Rules, displaySavedUFWRules(rules)...)
			}
		default:
			result.Warnings = append(result.Warnings, "无法读取 UFW 运行状态。")
		}
		result.Backends = append(result.Backends, Backend{"UFW", state, bootState(ctx, run, "ufw.service")})
	}

	firewalld, err := run(ctx, "firewall-cmd", "--state")
	if !errors.Is(err, errToolUnavailable) {
		state := "unknown"
		switch {
		case err == nil && strings.TrimSpace(firewalld) == "running":
			state = "active"
			if zones, err := run(ctx, "firewall-cmd", "--list-all-zones"); err == nil {
				result.Rules = append(result.Rules, parseFirewalld(zones, false)...)
			} else {
				result.Warnings = append(result.Warnings, "无法读取 firewalld 区域规则。")
			}
			if policies, err := run(ctx, "firewall-cmd", "--list-all-policies"); err == nil {
				result.Rules = append(result.Rules, parseFirewalld(policies, true)...)
			} else {
				result.Warnings = append(result.Warnings, "无法读取 firewalld 策略，出站规则视图可能不完整。")
			}
		case strings.TrimSpace(firewalld) == "not running":
			state = "inactive"
		default:
			result.Warnings = append(result.Warnings, "无法确认 firewalld 运行状态。")
		}
		result.Backends = append(result.Backends, Backend{"firewalld", state, bootState(ctx, run, "firewalld.service")})
	}

	nft, err := run(ctx, "nft", "-j", "list", "ruleset")
	nftRead := false
	if !errors.Is(err, errToolUnavailable) {
		state := "unknown"
		if err == nil {
			var rules []Rule
			rules, err = parseNFT([]byte(nft))
			if err == nil {
				nftRead = true
				state = observedState(rules)
				result.Rules = append(result.Rules, rules...)
			}
		}
		if err != nil {
			result.Warnings = append(result.Warnings, "无法读取 nf_tables 内核规则。")
		}
		result.Backends = append(result.Backends, Backend{"nf_tables", state, bootState(ctx, run, "nftables.service")})
	}

	result.inspectIPTables(ctx, run, "legacy", false)
	result.inspectIPTables(ctx, run, "nft", nftRead)
	if ufwActive {
		result.Rules = slices.DeleteFunc(result.Rules, func(rule Rule) bool { return rule.ufwHook })
	}
	if len(result.Backends) == 0 {
		result.Warnings = append(result.Warnings, "未找到可读取的防火墙工具，无法判断主机是否存在生效规则。")
	}
	for i := range result.Rules {
		result.Rules[i].ID = i + 1
	}
	return result
}

func (s *Snapshot) inspectIPTables(ctx context.Context, run probeCommand, mode string, skipRules bool) {
	var rules []Rule
	var available, complete bool
	complete = true
	source := "iptables-" + mode
	for _, tool := range []string{"iptables", "ip6tables"} {
		output, err := run(ctx, tool+"-"+mode+"-save")
		if errors.Is(err, errToolUnavailable) {
			complete = false
			continue
		}
		available = true
		if err != nil {
			complete = false
			continue
		}
		rules = append(rules, parseIPTables(output, source, tool == "ip6tables")...)
	}
	if !available {
		return
	}
	state := observedState(rules)
	if !complete {
		state = "unknown"
		s.Warnings = append(s.Warnings, "无法完整读取 "+source+" 的 IPv4 和 IPv6 规则。")
	}
	s.Backends = append(s.Backends, Backend{source, state, bootState(ctx, run, "netfilter-persistent.service", "iptables.service", "ip6tables.service")})
	if !skipRules {
		s.Rules = append(s.Rules, rules...)
	}
}

func observedState(rules []Rule) string {
	if len(rules) != 0 {
		return "observed"
	}
	return "empty"
}

func bootState(ctx context.Context, run probeCommand, units ...string) string {
	disabled := false
	for _, unit := range units {
		out, _ := run(ctx, "systemctl", "is-enabled", unit)
		switch strings.TrimSpace(out) {
		case "enabled":
			return "enabled"
		case "disabled", "masked":
			disabled = true
		}
	}
	if disabled {
		return "disabled"
	}
	return "unknown"
}

func (s Snapshot) Page(direction string, offset, size int) ([]Rule, int) {
	items := []Rule{}
	total := 0
	for _, rule := range s.Rules {
		if rule.Direction != direction {
			continue
		}
		total++
		if offset > 0 {
			offset--
			continue
		}
		if len(items) <= size {
			items = append(items, rule)
		}
	}
	return slices.Clip(items), total
}
