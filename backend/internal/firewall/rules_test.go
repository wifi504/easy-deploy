package firewall

import (
	"context"
	"strings"
	"testing"
)

func TestInspectShowsSavedRulesWhenUFWIsInactive(t *testing.T) {
	snapshot := inspect(t.Context(), func(_ context.Context, tool string, args ...string) (string, error) {
		if tool == "ufw" && len(args) >= 1 {
			switch args[0] {
			case "status":
				return "Status: inactive\n", nil
			case "show":
				return "Added user rules (see 'ufw status' for running firewall):\nufw allow 22/tcp\nufw deny out 443/tcp\nufw allow OpenSSH\n", nil
			}
		}
		return "", errToolUnavailable
	})
	incoming, _ := snapshot.Page("in", 0, 10)
	outgoing, _ := snapshot.Page("out", 0, 10)
	if len(incoming) != 2 || incoming[0].Port != "22" || incoming[0].Scope != "已保存 · 未生效" ||
		incoming[0].Editable != nil || incoming[1].Description != "ufw allow OpenSSH" ||
		len(outgoing) != 1 || outgoing[0].Port != "443" {
		t.Fatalf("未生效的 UFW 规则显示错误：入站 %+v，出站 %+v", incoming, outgoing)
	}
}

func TestRuleReadersKeepInboundAndOutboundSeparate(t *testing.T) {
	ufw := parseUFW("Status: active\n[ 1] 22/tcp    ALLOW IN     10.0.0.0/24\n[ 2] 192.0.2.5 443/tcp    DENY OUT    Anywhere # test")
	if len(ufw) != 2 || ufw[0].Peer != "10.0.0.0/24" || ufw[1].Direction != "out" || ufw[1].Peer != "192.0.2.5" || ufw[1].Port != "443" {
		t.Fatalf("UFW 解析错误：%+v", ufw)
	}
	firewalld := parseFirewalld("to-world (active)\n  target: DROP\n  ingress-zones: HOST\n  egress-zones: public\n  ports: 443/tcp\n  rich rules:\n    rule family=\"ipv4\" drop\nforward-only\n  ingress-zones: internal\n  egress-zones: public\n  ports: 53/udp", true)
	if len(firewalld) != 3 || firewalld[0].Direction != "out" || firewalld[0].Action != "drop" || firewalld[1].Port != "443" {
		t.Fatalf("firewalld 策略解析错误：%+v", firewalld)
	}
	legacy := parseIPTables("*filter\n:INPUT DROP [0:0]\n:OUTPUT ACCEPT [0:0]\n-A INPUT -s 10.0.0.0/24 -p tcp --dport 22 -j ACCEPT\n-A FORWARD -j DROP\nCOMMIT", "iptables-legacy", false)
	if len(legacy) != 2 || legacy[1].Direction != "in" || legacy[1].Protocol != "tcp" || legacy[1].Port != "22" {
		t.Fatalf("iptables 解析错误：%+v", legacy)
	}
	nft, err := parseNFT([]byte(`{"nftables":[
		{"chain":{"family":"inet","table":"filter","name":"egress","type":"filter","hook":"output","policy":"drop"}},
		{"rule":{"family":"inet","table":"filter","chain":"egress","expr":[{"match":{"op":"==","left":{"payload":{"protocol":"tcp","field":"dport"}},"right":443}},{"accept":null}]}},
		{"rule":{"family":"inet","table":"filter","chain":"other","expr":[{"accept":null}]}}
	]}`))
	if err != nil || len(nft) != 2 || nft[0].Direction != "out" || nft[1].Action != "allow" || nft[1].Port != "443" {
		t.Fatalf("nf_tables 解析错误：%+v，%v", nft, err)
	}
}

func TestUFWOutboundPortRange(t *testing.T) {
	rules := parseUFW("Status: active\n[ 1] 8080:8090/tcp    ALLOW OUT    Anywhere\n[ 2] 2001:db8::/64 8080:8090/tcp    ALLOW OUT    Anywhere (v6)")
	if len(rules) != 2 || rules[0].Port != "8080:8090" || rules[1].Port != "8080:8090" || rules[1].Peer != "2001:db8::/64" {
		t.Fatalf("UFW 出站端口范围解析错误：%+v", rules)
	}
}

func TestInspectKeepsManagersAndKernelViewsDistinct(t *testing.T) {
	snapshot := inspect(t.Context(), func(_ context.Context, command string, args ...string) (string, error) {
		switch command + " " + strings.Join(args, " ") {
		case "ufw status numbered":
			return "Status: active\n[ 1] 22/tcp    ALLOW IN    Anywhere", nil
		case "nft -j list ruleset":
			return `{"nftables":[{"chain":{"family":"ip","table":"filter","name":"INPUT","type":"filter","hook":"input","policy":"drop"}}]}`, nil
		case "iptables-nft-save ", "ip6tables-nft-save ":
			return "*filter\n:INPUT DROP [0:0]\nCOMMIT", nil
		default:
			return "", errToolUnavailable
		}
	})
	if len(snapshot.Backends) != 3 || len(snapshot.Rules) != 2 || len(snapshot.Warnings) != 0 {
		t.Fatalf("管理器和内核规则视图错误：%+v", snapshot)
	}
	page, total := snapshot.Page("in", 1, 10)
	if total != 2 || len(page) != 1 || page[0].Source != "nf_tables" {
		t.Fatalf("分页返回了错误的规则：%+v", page)
	}
}

func TestInspectHidesOnlyOwnedUFWDispatch(t *testing.T) {
	for _, state := range []string{"active", "inactive"} {
		snapshot := inspect(t.Context(), func(_ context.Context, cmd string, args ...string) (string, error) {
			switch cmd + " " + strings.Join(args, " ") {
			case "ufw status numbered":
				return "Status: " + state + "\n[ 1] 22/tcp    ALLOW IN    Anywhere", nil
			case "nft -j list ruleset":
				return `{"nftables":[
					{"chain":{"family":"ip","table":"filter","name":"INPUT","type":"filter","hook":"input","policy":"drop"}},
					{"chain":{"family":"ip","table":"filter","name":"ufw-before-input"}},
					{"rule":{"family":"ip","table":"filter","chain":"INPUT","expr":[{"counter":{}},{"jump":{"target":"ufw-before-input"}}]}},
					{"rule":{"family":"ip","table":"filter","chain":"INPUT","expr":[{"match":{}},{"jump":{"target":"ufw-before-input"}}]}},
					{"rule":{"family":"ip","table":"filter","chain":"INPUT","expr":[{"jump":{"target":"external"}}]}}
				]}`, nil
			default:
				return "", errToolUnavailable
			}
		})
		var hooks, allKernel int
		for _, rule := range snapshot.Rules {
			if rule.Source == "nf_tables" {
				allKernel++
			}
			if rule.ufwHook {
				hooks++
			}
		}
		if state == "active" && (hooks != 0 || allKernel != 3) {
			t.Fatalf("启用 UFW 时移除了非 UFW 规则：%+v", snapshot.Rules)
		}
		if state == "inactive" && (hooks != 1 || allKernel != 4) {
			t.Fatalf("未启用 UFW 时隐藏了内核规则：%+v", snapshot.Rules)
		}
	}
}
