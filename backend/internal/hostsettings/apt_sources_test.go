package hostsettings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPTSourceDeletionPreservesNeighbors(t *testing.T) {
	docker := "deb [arch=amd64 signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu noble stable\r\n"
	system := "deb [signed-by=/usr/share/keyrings/ubuntu-archive-keyring.gpg] https://mirror.test/ubuntu noble main\r\n"
	security := "deb [signed-by=/etc/apt/keyrings/vendor.gpg] https://mirror.test/ubuntu noble-security main\r\n"
	legacy := "deb https://mirror.test/ubuntu noble main\r\n"
	vendor := "Types: deb\nURIs: https://vendor.test/apt\nSuites: stable\nComponents: main\nSigned-By: /etc/apt/keyrings/vendor.asc\n\n"
	multiple := strings.Replace(vendor, "URIs: https://vendor.test/apt", "URIs: https://vendor.test/apt\n https://backup.test/apt\n file:/local-repo", 1)
	for _, tc := range []struct {
		name, content, want string
		index               int
		protected           int
	}{
		{"mixed.list", system + docker + security + legacy, system + security + legacy, 1, 3},
		{"mixed.sources", vendor + vendor, vendor, 0, 0},
		{"multiple.sources", multiple + vendor, strings.Replace(multiple, " https://backup.test/apt\n", "", 1) + vendor, 1, 0},
		{"unlisted.sources", strings.Replace(vendor, "URIs: https://vendor.test/apt", "URIs: https://vendor.test/apt file:/local-repo", 1), strings.Replace(vendor, "https://vendor.test/apt", " file:/local-repo", 1), 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name)
			if err := os.WriteFile(path, []byte(tc.content), 0644); err != nil {
				t.Fatal(err)
			}
			b := packageBackend{name: "APT", globs: []string{path}, refresh: []string{"apt-get", "update"}}
			rows := readRepositories(b)
			protected := 0
			for _, row := range rows {
				if !row.Deletable {
					protected++
				}
			}
			if protected != tc.protected || !rows[tc.index].Deletable {
				t.Fatalf("保护状态不符：%+v", rows)
			}
			s := Settings{run: func(context.Context, string, ...string) (string, error) {
				return "", errors.New("模拟索引刷新失败")
			}}
			if err := s.deleteAPTSource(t.Context(), b, rows[tc.index].ID); err == nil {
				t.Fatal("预期刷新失败")
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != tc.content {
				t.Fatalf("未恢复原配置：%q，%v", got, err)
			}
			s.run = func(context.Context, string, ...string) (string, error) { return "", nil }
			if err := s.deleteAPTSource(t.Context(), b, rows[tc.index].ID); err != nil {
				t.Fatal(err)
			}
			got, err = os.ReadFile(path)
			if err != nil || string(got) != tc.want {
				t.Fatalf("期望 %q，得到 %q，%v", tc.want, got, err)
			}
			if err := s.deleteAPTSource(t.Context(), b, rows[tc.index].ID); err == nil {
				t.Fatal("旧软件源 ID 不应再次生效")
			}
		})
	}
}
func TestAPTSourceCreateRollsBackAndDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "easy-deploy-vendor.sources")
	next := []byte("Types: deb\nURIs: https://vendor.test/apt\n")
	b := packageBackend{refresh: []string{"apt-get", "update"}}
	s := Settings{run: func(context.Context, string, ...string) (string, error) {
		return "", errors.New("模拟索引刷新失败")
	}}
	if err := s.saveAPTSource(t.Context(), b, path, nil, next, 0); err == nil {
		t.Fatal("预期刷新失败")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("刷新失败后应移除新增文件：%v", err)
	}
	s.run = func(context.Context, string, ...string) (string, error) { return "", nil }
	if err := s.saveAPTSource(t.Context(), b, path, nil, next, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.saveAPTSource(t.Context(), b, path, nil, []byte("其他配置"), 0); err == nil {
		t.Fatal("新增操作不应覆盖同名文件")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(next) {
		t.Fatalf("同名文件被改动：%q，%v", got, err)
	}
}
