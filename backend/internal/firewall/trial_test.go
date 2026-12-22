package firewall

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestTrialArmsTimerThenRollsBackInReverse(t *testing.T) {
	var calls []string
	enabled := false
	rules := []string{}
	manager := &Manager{dir: t.TempDir()}
	manager.run = func(_ context.Context, tool string, args ...string) (string, error) {
		switch tool {
		case "systemd-run":
			calls = append(calls, "timer")
			return "", nil
		case "ufw":
			switch strings.Join(args, " ") {
			case "status":
				if enabled {
					return "Status: active\n", nil
				}
				return "Status: inactive\n", nil
			case "show added":
				return "Added user rules\n" + strings.Join(rules, "\n"), nil
			case "--force enable":
				enabled = true
				calls = append(calls, "enable")
				return "", nil
			case "--force disable":
				enabled = false
				calls = append(calls, "disable")
				return "", nil
			case "allow 22/tcp":
				rules = append(rules, "ufw allow 22/tcp")
				calls = append(calls, "add")
				return "", nil
			case "--force delete allow 22/tcp":
				rules = nil
				calls = append(calls, "delete")
				return "", nil
			}
		}
		return "", errors.New("unexpected command")
	}
	rule, ok := ufwSimpleRule("ufw allow 22/tcp")
	if !ok {
		t.Fatal("failed to parse UFW rule")
	}
	steps := []step{
		ufwStep("ufw-rules", "[]", encodeRules([]string{strings.Join(rule.args(), " ")}),
			[]string{"allow", "22/tcp"}, []string{"--force", "delete", "allow", "22/tcp"}),
		ufwRuntimeStep("disable", "enable"),
	}
	trial, err := manager.begin(t.Context(), steps, 42, "试用", nil)
	if err != nil || trial.ID == "" {
		t.Fatalf("begin = %+v, %v", trial, err)
	}
	record, err := manager.read()
	if err != nil || record.Started != len(steps) {
		t.Fatalf("journal = %+v, %v", record, err)
	}
	if err := manager.rollback(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(calls, []string{"timer", "add", "enable", "disable", "delete"}) {
		t.Fatalf("unexpected call order: %v", calls)
	}
	record, err = manager.read()
	if err != nil || record.Started != 0 || enabled || len(rules) != 0 {
		t.Fatalf("rollback left changes: %+v, %v", record, err)
	}
}

func TestTrialTimerFailurePreventsWrites(t *testing.T) {
	manager := &Manager{
		dir: t.TempDir(),
		run: func(_ context.Context, tool string, _ ...string) (string, error) {
			if tool != "systemd-run" {
				t.Fatalf("unexpected %s invocation", tool)
			}
			return "", errors.New("timer error")
		},
	}
	if _, err := manager.begin(t.Context(), []step{ufwRuntimeStep("disable", "enable")}, 1, "启用", nil); err == nil {
		t.Fatal("timer failure was ignored")
	}
	if _, err := os.Stat(manager.file()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected journal state: %v", err)
	}
}

func TestNativeRenderTouchesOnlyOwnedTablesAndChains(t *testing.T) {
	before := "123456789abcdef0"
	profile := NativeProfile{Engine: "nftables", Enabled: true, Incoming: "deny", Outgoing: "allow", Rules: []RuleInput{
		{Direction: "in", Action: "allow", Protocol: "tcp", Port: "22:24", Peer: "2001:db8::/64"},
	}}
	nft := renderNFT(before, profile)
	for _, needle := range []string{"delete table inet easy_deploy", "ip6 saddr 2001:db8::/64 tcp dport 22-24 accept", "input drop", "output accept"} {
		if !strings.Contains(nft, needle) {
			t.Fatalf("missing %q in nft batch: %s", needle, nft)
		}
	}
	v4 := renderIPTables("native-ipv4-legacy", before, profile)
	v6 := renderIPTables("native-ipv6-legacy", before, profile)
	if strings.Contains(v4, "2001:db8") || !strings.Contains(v6, "-s 2001:db8::/64 -p tcp --dport 22:24 -j RETURN") {
		t.Fatalf("address family mismatch: %s / %s", v4, v6)
	}
	if strings.Contains(v6, "-F INPUT") || strings.Contains(v6, "-F OUTPUT") || strings.Contains(nft, "flush ruleset") {
		t.Fatal("render removed kernel objects outside the dedicated firewall")
	}
}

func TestIPTablesRejectsUnownedOrIncompleteChains(t *testing.T) {
	hash := "123456789abcdef0"
	head := ":EDIN_" + hash + " - [0:0]\n:EDOUT_" + hash + " - [0:0]\n"
	in := "-A INPUT -m comment --comment \"easy-deploy:" + hash + "\" -j EDIN_" + hash + "\n"
	out := "-A OUTPUT -m comment --comment easy-deploy:" + hash + " -j EDOUT_" + hash + "\n"
	if marker, err := iptablesMarker(head + in + out); err != nil || marker != hash {
		t.Fatalf("managed hooks not recognized: %q, %v", marker, err)
	}
	for _, invalid := range []string{head, head + in, head + in + in + out, head + out + strings.ReplaceAll(in, "easy-deploy:", "external:")} {
		if _, err := iptablesMarker(invalid); err == nil {
			t.Fatalf("accepted unowned chains: %q", invalid)
		}
	}
}

func TestRichRuleRoundTrip(t *testing.T) {
	rule := RuleInput{Direction: "out", Action: "reject", Protocol: "udp", Port: "53:54", Peer: "2001:db8::/64"}
	if actual, ok := parseRichRule(renderRichRule(rule), "out"); !ok || actual != rule {
		t.Fatalf("round trip = %+v, %t", actual, ok)
	}
	if _, ok := parseRichRule("rule priority=\"-1\" "+strings.TrimPrefix(renderRichRule(rule), "rule "), "out"); ok {
		t.Fatal("accepted custom priority")
	}
}

func TestUFWPositionPlanKeepsEachFamilyOrder(t *testing.T) {
	const v4 = "### RULES ###\n### tuple ### allow tcp 22 0.0.0.0/0 any 0.0.0.0/0 in\n" +
		"### tuple ### allow tcp 5200 10.10.10.12 any 10.10.10.1 in\n" +
		"### tuple ### allow tcp 10086 0.0.0.0/0 any 0.0.0.0/0 in\n"
	const v6 = "### RULES ###\n### tuple ### allow tcp 22 ::/0 any ::/0 in\n### tuple ### allow tcp 10086 ::/0 any ::/0 in\n"
	manager := &Manager{run: func(_ context.Context, tool string, args ...string) (string, error) {
		if tool == "cat" && args[0] == "/etc/ufw/user.rules" {
			return v4, nil
		}
		if tool == "cat" && args[0] == "/etc/ufw/user6.rules" {
			return v6, nil
		}
		if tool == "ufw" && args[0] == "--dry-run" {
			return "", nil
		}
		t.Fatalf("unexpected command: %s %v", tool, args)
		return "", nil
	}}
	rows := parseUFW("[ 1] 22/tcp    ALLOW IN    Anywhere\n[ 2] 10.10.10.12 5200/tcp    ALLOW IN    10.10.10.1\n[ 3] 10086/tcp    ALLOW IN    Anywhere\n[ 4] 22/tcp (v6)    ALLOW IN    Anywhere (v6)\n[ 5] 10086/tcp (v6)    ALLOW IN    Anywhere (v6)")
	manager.MarkEditableUFW(t.Context(), rows)
	if len(rows) != 5 {
		t.Fatalf("parsed %d rows", len(rows))
	}
	for _, row := range rows {
		if row.Editable == nil {
			t.Fatalf("ordinary UFW row stayed read-only: %+v", row)
		}
	}
	snapshot := Snapshot{Rules: MergeDualStackUFW(rows)}
	page, total := snapshot.Page("in", 2, 10)
	if total != 3 || len(page) != 1 || page[0].Port != "10086" || page[0].Scope != "IPv4 + IPv6" {
		t.Fatalf("dual-stack rules must be merged before pagination: total=%d, page=%+v", total, page)
	}
	if snapshot.Rules[1].Scope != "" || snapshot.Rules[1].Editable.Local != "10.10.10.12" {
		t.Fatalf("address-scoped rule was changed by merging: %+v", snapshot.Rules[1])
	}
	rule := RuleInput{Direction: "in", Action: "allow", Protocol: "tcp", Port: "10086", Peer: "any"}
	next := rule
	next.Port = "10087"
	steps, err := manager.planUFWPositionChange(t.Context(), Change{Operation: "edit", Previous: rule, Rule: next})
	if err != nil || len(steps) != 4 {
		t.Fatalf("plan = %+v, %v", steps, err)
	}
	if steps[0].Before != "3" || steps[1].Before != "2" || steps[2].After != "3" || steps[3].After != "2" {
		t.Fatalf("different family positions were lost: %+v", steps)
	}
	for i, expected := range []string{"3", "2"} {
		if steps[i].Reverse.Args[1] != expected || steps[i].Reverse.Args[2] != "true" {
			t.Fatalf("incorrect restore command: %+v", steps[i].Reverse)
		}
	}
	scoped := ufwTuples(v4)[1]
	steps, err = manager.planUFWPositionChange(t.Context(), Change{Operation: "delete", Previous: scoped})
	if err != nil || len(steps) != 1 || scoped.Local != "10.10.10.12" || steps[0].Before != "2" {
		t.Fatalf("local address rule not recognized: %+v, %+v, %v", scoped, steps, err)
	}
}
