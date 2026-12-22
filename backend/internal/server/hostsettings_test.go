package server

import (
	"strings"
	"testing"

	"github.com/wifi504/easy-deploy/backend/internal/hostsettings"
)

func TestHostSettingsProxyAuditExcludesCredentials(t *testing.T) {
	for _, operation := range []string{"host-proxy", "package-proxy", "package-mirror", "package-source-add", "package-source-delete"} {
		target, detail := hostAuditText(hostsettings.Action{
			Operation:     operation,
			Value:         "https://private-user:private-password@example.invalid/?token=private-token",
			ID:            "private-token",
			ProxyUsername: "private-user",
			ProxyPassword: "private-password",
		}, hostsettings.Labels[operation])
		if strings.Contains(target+detail, "private-") {
			t.Fatalf("secrets copied to audit for %s", operation)
		}
	}
}
func TestMOTDScriptAuditExcludesSource(t *testing.T) {
	a := hostsettings.Action{
		Operation: "host-motd-edit",
		ID:        "script:50-welcome",
		Name:      "60-welcome",
		Value:     "#!/bin/sh\nprintf private-motd\n",
	}
	target, detail := hostAuditText(a, hostsettings.Labels[a.Operation])
	if !strings.Contains(target, "50-welcome") || !strings.Contains(detail, "60-welcome") ||
		strings.Contains(target+detail, "private-motd") {
		t.Fatalf("MOTD 审计目标或正文不符：%q %q", target, detail)
	}
}
