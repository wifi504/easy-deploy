package auth

import (
	"database/sql"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestPanelUserMigrationPreservesExistingLogin(t *testing.T) {
	dir := t.TempDir()
	old, err := sql.Open("sqlite", filepath.Join(dir, "easy-deploy.db"))
	if err != nil {
		t.Fatal(err)
	}
	const password = "existing-test-password"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		old.Close()
		t.Fatal(err)
	}
	_, err = old.Exec(`
		CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL COLLATE NOCASE UNIQUE,
			password_hash TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO users (username, password_hash) VALUES ('existing-user', ?);
	`, string(hash))
	closeErr := old.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("建立旧版数据库失败：%v %v", err, closeErr)
	}
	for range 2 {
		store, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { store.Close() })
		users, err := store.PanelUsers(t.Context())
		if err != nil || len(users) != 1 || !users[0].Enabled {
			t.Fatalf("旧版用户应保持启用：%+v %v", users, err)
		}
		if _, _, err := store.Login(t.Context(), "existing-user", password); err != nil {
			t.Fatal(err)
		}
	}
}
