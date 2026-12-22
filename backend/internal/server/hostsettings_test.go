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
