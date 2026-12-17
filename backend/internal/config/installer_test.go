package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallerConfig(t *testing.T) {
	cases := []struct {
		name, source string
		port, count  int
	}{
		{name: "空白", port: 5200},
		{name: "只有注释", source: "# 保留这行注释\n", port: 5200},
		{name: "新增服务段", source: "logs:\n  stdout: false\n", port: 5200, count: 1},
		{name: "新增端口", source: "server:\n  read_header_timeout_seconds: 10\n", port: 5200, count: 1},
		{name: "替换端口", source: "server:\n  port: 5300\nlogs:\n  stdout: false\n", port: 5300, count: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
				t.Fatal(err)
			}
			port, count, err := Inspect(dir)
			if err != nil || port != tc.port || count != tc.count {
				t.Fatalf("Inspect = %d, %d, %v", port, count, err)
			}
			updated, err := WithPort(dir, 5400)
			if err != nil {
				t.Fatal(err)
			}
			original, err := decode(bytes.NewReader([]byte(tc.source)))
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := decode(bytes.NewReader(updated))
			if err != nil || cfg.Server.Port != 5400 || cfg.Logs.Stdout != original.Logs.Stdout ||
				cfg.Server.ReadHeaderTimeoutSeconds != original.Server.ReadHeaderTimeoutSeconds {
				t.Fatalf("配置结果 %q：%+v, %v", updated, cfg, err)
			}
			if tc.name == "只有注释" && !bytes.Contains(updated, []byte("# 保留这行注释")) {
				t.Fatalf("结果丢失注释：%s", updated)
			}
		})
	}
}

func TestInspectMissingConfig(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".easy-deploy")
	port, count, err := Inspect(dir)
	if err != nil || port != 5200 || count != 0 {
		t.Fatalf("Inspect = %d, %d, %v", port, count, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("读取配置不应创建数据目录：%v", err)
	}
}
