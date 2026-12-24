package firewall

import (
	"strings"
	"testing"
)

func TestInspectUFWCoexistNFT(t *testing.T) {
	const snapshot = `{"nftables":[
		{"metainfo":{}},
		{"table":{"family":"ip","name":"filter"}},
		{"chain":{"family":"ip","table":"filter","name":"INPUT","hook":"input","policy":"accept"}},
		{"chain":{"family":"ip","table":"filter","name":"OUTPUT","hook":"output","policy":"accept"}},
		{"chain":{"family":"ip","table":"filter","name":"FORWARD","hook":"forward","policy":"accept"}},
		{"chain":{"family":"ip","table":"filter","name":"DOCKER-FORWARD"}},
		{"chain":{"family":"ip","table":"filter","name":"ufw-before-forward"}},
		{"rule":{"family":"ip","table":"filter","chain":"FORWARD","expr":[{"jump":{"target":"DOCKER-FORWARD"}}]}},
		{"rule":{"family":"ip","table":"filter","chain":"FORWARD","expr":[{"jump":{"target":"ufw-before-forward"}}]}},
		{"table":{"family":"ip","name":"nat"}},
		{"chain":{"family":"ip","table":"nat","name":"DOCKER"}},
		{"rule":{"family":"ip","table":"nat","chain":"DOCKER","expr":[{"counter":{"packets":1,"bytes":64}},{"dnat":{"addr":"172.17.0.2","port":80}}]}},
		{"table":{"family":"ip6","name":"filter"}},
		{"chain":{"family":"ip6","table":"filter","name":"INPUT","hook":"input","policy":"accept"}},
		{"chain":{"family":"ip6","table":"filter","name":"OUTPUT","hook":"output","policy":"accept"}},
		{"chain":{"family":"ip6","table":"filter","name":"FORWARD","hook":"forward","policy":"accept"}}
	]}`
	baseline, err := inspectUFWCoexistNFT(snapshot, true)
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		name, old, replacement string
		rejected, preserved    bool
	}{
		{"packet counter", `"packets":1`, `"packets":3`, false, true},
		{"published port", `"port":80`, `"port":81`, false, false},
		{"unknown forward target", `"target":"DOCKER-FORWARD"`, `"target":"LOCAL-FORWARD"`, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := inspectUFWCoexistNFT(strings.Replace(snapshot, tt.old, tt.replacement, 1), true)
			if (err != nil) != tt.rejected {
				t.Fatalf("unexpected validation result: %v", err)
			}
			if err == nil && sameForeignFirewall(baseline, got) != tt.preserved {
				t.Fatal("unexpected result comparing preserved rules")
			}
		})
	}
}
