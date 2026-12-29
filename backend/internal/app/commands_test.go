package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func TestPrepareInstallWithExistingUser(t *testing.T) {
	dataDir := t.TempDir()
	const address = "192.0.2.10"
	const username, password = "existing-admin", "test-password-for-reinstall"
	var output bytes.Buffer
	if err := prepareInstall(dataDir, address, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "一次性管理员初始化码") {
		t.Fatal("首次安装未提供初始化码")
	}
	store, err := auth.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	code, err := store.IssueAdminCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Setup(t.Context(), code, username, password); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(dataDir, "management.pem")
	original, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}

	output.Reset()
	if err := prepareInstall(dataDir, address, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "请使用原账号登录") || strings.Contains(output.String(), "一次性管理员初始化码") {
		t.Fatal("保留数据重装时应提示使用原账号登录")
	}
	current, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, current) {
		t.Fatal("重装替换了已有证书")
	}
	if _, _, err := store.Login(t.Context(), username, password); err != nil {
		t.Fatal(err)
	}
}
