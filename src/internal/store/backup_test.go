package store

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/wifi504/easy-deploy/internal/model"
)

func TestBackupCanRestoreEncryptedObjects(t *testing.T) {
	source, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer source.DB.Close()
	connection := model.Connection{ID: "gitea", Token: "encrypted-test-token"}
	if err := source.Put("connection", connection.ID, "", 0, connection); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "backup.zip")
	if err := source.ExportBackup(archivePath); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	restoredDir := t.TempDir()
	for _, entry := range archive.File {
		if entry.Name == "RESTORE.txt" {
			continue
		}
		file, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(restoredDir, entry.Name), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	restored, err := Open(restoredDir)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.DB.Close()
	var actual model.Connection
	if err := restored.Get("connection", "gitea", &actual); err != nil || actual.Token != connection.Token {
		t.Fatalf("backup lost encryption key or WAL writes: %+v %v", actual, err)
	}
}
