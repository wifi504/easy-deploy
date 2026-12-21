package firewall

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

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
