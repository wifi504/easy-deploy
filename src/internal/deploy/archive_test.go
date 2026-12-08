package deploy

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestRejectArchiveTraversal(t *testing.T) {
	for _, name := range []string{"../escape", "/absolute", "C:/absolute", "..\\escape"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file, err := os.Create(filepath.Join(dir, "bad.zip"))
			if err != nil {
				t.Fatal(err)
			}
			w := zip.NewWriter(file)
			entry, _ := w.Create(name)
			_, _ = entry.Write([]byte("bad"))
			_ = w.Close()
			_ = file.Close()
			if err = Extract(filepath.Join(dir, "bad.zip"), filepath.Join(dir, "out")); err == nil {
				t.Fatal("unsafe archive accepted")
			}
		})
	}
}
