package system

import (
	"os/user"
	"strings"
	"testing"
)

func TestUnitUsesUnquotedAbsoluteWorkingDirectory(t *testing.T) {
	unit := Unit("/opt/easy deploy/easy-deploy", &user.User{Username: "deploy", Gid: "1000", HomeDir: "/home/deploy"})
	if !strings.Contains(unit, "\nWorkingDirectory=/home/deploy\n") {
		t.Fatal("systemd WorkingDirectory must not contain literal quote characters")
	}
	if !strings.Contains(unit, "\nExecStart=\"/opt/easy deploy/easy-deploy\" start\n") {
		t.Fatal("ExecStart must retain executable argument quoting")
	}
	if !strings.Contains(unit, "\nKillMode=control-group\n") {
		t.Fatal("removed forward processes must not keep a special cgroup policy")
	}
}
