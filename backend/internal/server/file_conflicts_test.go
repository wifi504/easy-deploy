package server

import (
	"context"
	"github.com/wifi504/easy-deploy/backend/internal/fileops"
	"os"
	"path/filepath"
	"testing"
)

func TestManagedConflictMergeSkipsNewCollision(t *testing.T) {
	base := t.TempDir()
	for _, dir := range []string{"from/tree", "to/tree"} {
		if err := os.MkdirAll(filepath.Join(base, dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(base, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("from/tree/replace.txt", "new")
	write("from/tree/late.txt", "source")
	write("to/tree/replace.txt", "old")
	write("to/tree/keep.txt", "keep")
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	files := managedConflictFiles(root)
	var conflicts []fileops.Conflict
	ctx := context.Background()
	if err := fileops.Preflight(ctx, files, "/from/tree", "/to/tree", &conflicts); err != nil {
		t.Fatal(err)
	}
	write("to/tree/late.txt", "late")
	// 这里只授权预检已经发现的同名文件。
	var skipped []string
	_, err = fileops.Apply(ctx, files, "/from/tree", "/to/tree", fileops.Overwrite, fileops.Approvals(conflicts), true, &skipped)
	if err != nil || len(skipped) != 1 || skipped[0] != "/to/tree/late.txt" {
		t.Fatalf("跳过结果 %v，错误 %v", skipped, err)
	}
	for name, expected := range map[string]string{
		"to/tree/replace.txt": "new",
		"to/tree/late.txt":    "late",
		"to/tree/keep.txt":    "keep",
		"from/tree/late.txt":  "source",
	} {
		got, err := os.ReadFile(filepath.Join(base, name))
		if err != nil || string(got) != expected {
			t.Fatalf("%s = %q，错误 %v", name, got, err)
		}
	}
}

func TestNumberedFilePath(t *testing.T) {
	for _, tc := range []struct {
		input     string
		directory bool
		want      string
	}{
		{"/root/report.txt", false, "/root/report_2.txt"},
		{"/root/.env", false, "/root/.env_2"},
		{"/root/assets.v1", true, "/root/assets.v1_2"},
	} {
		if got := fileops.NumberedPath(tc.input, tc.directory, 2); got != tc.want {
			t.Errorf("得到 %q，预期 %q", got, tc.want)
		}
	}
}
