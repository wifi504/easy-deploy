package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func TestFileBatchTasks(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"source", "target"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"copy", "cut"} {
		if err := os.WriteFile(filepath.Join(dir, "source", name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	handler := fileBatchTaskHandler(dir)
	for _, step := range []struct {
		input string
		want  string
	}{
		{`{"action":"paste","destination":"/target","entries":[{"path":"/source/copy","mode":"copy"},{"path":"/source/cut","mode":"cut"}]}`, "粘贴成功"},
		{`{"action":"move","destination":"/source","entries":[{"path":"/target/cut"}]}`, "移动成功"},
	} {
		output, err := handler(context.Background(), auth.BackgroundTask{Input: step.input})
		if err != nil || !strings.Contains(output, step.want) {
			t.Fatalf("%s：%s, %v", step.want, output, err)
		}
	}
	output, err := handler(context.Background(), auth.BackgroundTask{Input: `{"action":"delete","entries":[{"path":"/source"},{"path":"/source/cut"}]}`})
	if err == nil || !strings.Contains(output, "目录不为空") || !strings.Contains(output, "删除成功") {
		t.Fatalf("部分失败：%s, %v", output, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "target", "copy")); err != nil || string(data) != "copy" {
		t.Fatalf("副本：%q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "source", "cut")); !os.IsNotExist(err) {
		t.Fatalf("已移动的文件应被删除：%v", err)
	}
}
