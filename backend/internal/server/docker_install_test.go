package server

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDisableDuplicateDockerAPTSource(t *testing.T) {
	const generated = "Types: deb\nURIs: https://download.docker.com/linux/ubuntu\nSuites: resolute\nComponents: stable\nSigned-By: /etc/apt/keyrings/easy-deploy-docker.asc\n"
	path := filepath.Join(t.TempDir(), dockerAPTSourceName)
	custom := generated + "Enabled: no\n"
	if err := os.WriteFile(path, []byte(custom), 0644); err != nil {
		t.Fatal(err)
	}
	if disabled, err := disableDuplicateDockerAPTSource(path, generated); disabled || err == nil {
		t.Fatalf("修改过的源应保留：%v, %v", disabled, err)
	}
	if err := os.WriteFile(path, []byte(generated), 0644); err != nil {
		t.Fatal(err)
	}
	if disabled, err := disableDuplicateDockerAPTSource(path, generated); !disabled || err != nil {
		t.Fatalf("重复源应停用：%v, %v", disabled, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("重复源仍启用：%v", err)
	}
	if raw, err := os.ReadFile(path + ".disabled"); err != nil || string(raw) != generated {
		t.Fatalf("备份有误：%v", err)
	}
	if disabled, err := disableDuplicateDockerAPTSource(path, generated); disabled || err != nil {
		t.Fatalf("重试应直接复用原有源：%v, %v", disabled, err)
	}
}
