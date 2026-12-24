package firewall

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestUFWPreflightDistinguishesEmptyNFTTablesFromRules(t *testing.T) {
	const base = `{"nftables":[{"metainfo":{}},{"table":{"family":"ip","name":"filter"}},{"chain":{"family":"ip","table":"filter","name":"INPUT","hook":"input","policy":"accept"}}`
	rules := base + `]}`
	manager := &Manager{run: func(_ context.Context, tool string, _ ...string) (string, error) {
		if tool == "nft" {
			return rules, nil
		}
		return "", errToolUnavailable
	}}
	if err := manager.ensureNoConflictingFirewall(t.Context(), true); err != nil {
		t.Fatalf("空的 iptables-nft 兼容表不应拦截 UFW：%v", err)
	}
	if err := manager.ensureUnconfiguredHost(t.Context()); err == nil {
		t.Fatal("其他后端的空主机检查应继续拒绝已有表")
	}
	rules = base + `,{"rule":{"family":"ip","table":"filter","chain":"INPUT","expr":[{"drop":null}]}}]}`
	if err := manager.ensureNoConflictingFirewall(t.Context(), true); err == nil || !strings.Contains(err.Error(), "ip / filter / INPUT") {
		t.Fatalf("已有运行规则必须拦截并指出所在链：%v", err)
	}
}

func TestPlanUFWAddPreflight(t *testing.T) {
	rule, err := (RuleInput{Direction: "out", Protocol: "udp", Port: "0053-54", Peer: "192.0.2.42/24"}).Validate()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"allow", "out", "proto", "udp", "from", "any", "to", "192.0.2.0/24", "port", "53:54"}
	for _, failPreview := range []bool{false, true} {
		manager := &Manager{run: func(_ context.Context, tool string, actual ...string) (string, error) {
			if tool != "ufw" || !reflect.DeepEqual(actual, append([]string{"--dry-run"}, args...)) {
				t.Fatalf("unexpected probe: %s %v", tool, actual)
			}
			if failPreview {
				return "", errors.New("invalid rule")
			}
			return "", nil
		}}
		step, err := manager.planUFWAdd(t.Context(), []string{}, rule)
		if (err != nil) != failPreview {
			t.Fatalf("preview failure %t: unexpected error %v", failPreview, err)
		}
		if !failPreview && !reflect.DeepEqual(step.Forward.Args, args) {
			t.Fatalf("arguments = %v, want %v", step.Forward.Args, args)
		}
	}
}

func TestRuleInputRejectsUnsupportedArguments(t *testing.T) {
	for _, rule := range []RuleInput{
		{Direction: "in", Protocol: "tcp", Port: "65536"},
		{Direction: "out", Protocol: "tcp", Port: "100-10"},
		{Direction: "in", Protocol: "tcp", Port: "22", Peer: "--force"},
		{Direction: "in", Protocol: "tcp", Port: "22", Peer: "fe80::1%eth0"},
	} {
		if _, err := rule.Validate(); err == nil {
			t.Fatalf("accepted invalid rule: %+v", rule)
		}
	}
}
