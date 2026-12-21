package auth

import (
	"database/sql"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestPanelUsersReadsOnlyRequestedPage(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	_, err = store.db.ExecContext(ctx, `
		WITH RECURSIVE n(id) AS (SELECT 1 UNION ALL SELECT id + 1 FROM n WHERE id < 27)
		INSERT INTO users (username, password_hash) SELECT 'user-' || id, 'fixture' FROM n
	`)
	if err != nil {
		t.Fatal(err)
	}
	users, err := store.PanelUsers(ctx, 26, 25)
	if err != nil || len(users) != 2 || users[0].ID != 26 || users[1].ID != 27 {
		t.Fatalf("第 2 页结果错误：%+v，%v", users, err)
	}
}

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
		CREATE TABLE panel_audit (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			actor_id INTEGER NOT NULL,
			actor_username TEXT NOT NULL,
			target_id INTEGER NOT NULL,
			target_username TEXT NOT NULL,
			action TEXT NOT NULL,
			detail TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO panel_audit (actor_id, actor_username, target_id, target_username, action, detail) VALUES
			(1, 'existing-user', 1, 'existing-user', 'create', '创建用户'),
			(1, 'existing-user', 0, 'ubuntu', 'ssh-key-add', '添加公钥'),
			(1, 'existing-user', 0, 'OpenSSH', 'ssh-policy-apply', '试用 SSH 配置'),
			(1, 'existing-user', 0, 'unknown', 'other-action', '未知动作');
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
		users, err := store.PanelUsers(t.Context(), 25, 0)
		if err != nil || len(users) != 1 || !users[0].Enabled {
			t.Fatalf("旧版用户应保持启用：%+v %v", users, err)
		}
		if _, _, err := store.Login(t.Context(), "existing-user", password); err != nil {
			t.Fatal(err)
		}
		events, err := store.PanelAudit(t.Context(), 10, 0)
		if err != nil || len(events) != 4 {
			t.Fatalf("读取迁移后的审计记录：%+v %v", events, err)
		}
		for i, want := range []AuditDomain{"unknown", AuditSSHConfig, AuditSystemUser, AuditPanelUser} {
			if events[i].Domain != want {
				t.Fatalf("记录 %d 的领域为 %q，预期 %q", events[i].ID, events[i].Domain, want)
			}
		}
	}
}
