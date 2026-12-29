package auth

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"modernc.org/sqlite"
	sqlitecode "modernc.org/sqlite/lib"
)

var (
	ValidUsername = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)
	ErrUsername   = errors.New("用户名须为 3–32 位字母、数字、点、下划线或短横线")
	ErrPassword   = errors.New("密码至少 12 个字符，最多 72 字节")
	ErrDuplicate  = errors.New("用户名已存在")
	ErrUserAbsent = errors.New("找不到面板用户")
	ErrSelfDelete = errors.New("不能删除当前登录用户")
	ErrLastUser   = errors.New("必须保留至少一名启用的面板用户")
)

type PanelUser struct {
	User
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"createdAt"`
}

type UserChange struct {
	Username *string `json:"username"`
	Password *string `json:"password"`
	Enabled  *bool   `json:"enabled"`
}

type AuditEvent struct {
	ID             int64       `json:"id"`
	Domain         AuditDomain `json:"domain"`
	ActorID        int64       `json:"actorId"`
	ActorUsername  string      `json:"actorUsername"`
	TargetID       int64       `json:"targetId"`
	TargetUsername string      `json:"targetUsername"`
	Action         string      `json:"action"`
	Detail         string      `json:"detail"`
	CreatedAt      string      `json:"createdAt"`
}

type AuditDomain string

const (
	AuditPanelUser     AuditDomain = "panel-user"
	AuditSystemUser    AuditDomain = "system-user"
	AuditSSHConfig     AuditDomain = "ssh-config"
	AuditFirewall      AuditDomain = "firewall"
	AuditSystemService AuditDomain = "system-service"
	AuditHostSettings  AuditDomain = "host-settings"
	AuditDocker        AuditDomain = "docker"
	AuditFiles         AuditDomain = "files"
	AuditTerminal      AuditDomain = "terminal"
)

func migratePanelUsers(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var hasEnabled bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('users') WHERE name = 'enabled')`).Scan(&hasEnabled); err != nil {
		return err
	}
	if !hasEnabled {
		if _, err := tx.Exec(`ALTER TABLE users ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1))`); err != nil {
			return err
		}
	}
	// 审计快照保留用户删除前的身份，因此不引用用户表外键。
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS panel_audit (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		domain TEXT NOT NULL,
		actor_id INTEGER NOT NULL,
		actor_username TEXT NOT NULL,
		target_id INTEGER NOT NULL,
		target_username TEXT NOT NULL,
		action TEXT NOT NULL,
		detail TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return err
	}
	var hasAuditDomain bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('panel_audit') WHERE name = 'domain')`).Scan(&hasAuditDomain); err != nil {
		return err
	}
	if !hasAuditDomain {
		if _, err := tx.Exec(`
			ALTER TABLE panel_audit ADD COLUMN domain TEXT NOT NULL DEFAULT 'unknown';
			UPDATE panel_audit SET domain = CASE
				WHEN action IN ('create', 'update', 'delete', 'recover') THEN 'panel-user'
				WHEN action IN ('system-user-create', 'system-user-delete', 'system-password', 'system-sudo', 'ssh-key-add', 'ssh-key-remove') THEN 'system-user'
				WHEN action IN ('ssh-policy-apply', 'ssh-policy-confirm', 'ssh-policy-rollback') THEN 'ssh-config'
				ELSE 'unknown'
			END;
		`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) PanelUsers(ctx context.Context, limit, offset int) ([]PanelUser, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, username, enabled, created_at FROM users ORDER BY id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []PanelUser{}
	for rows.Next() {
		var user PanelUser
		if err := rows.Scan(&user.ID, &user.Username, &user.Enabled, &user.CreatedAt); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *Store) PanelUserCount(ctx context.Context) (int, error) {
	var total int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&total)
	return total, err
}

func (s *Store) PanelAuditCount(ctx context.Context) (int, error) {
	var total int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM panel_audit`).Scan(&total)
	return total, err
}

func (s *Store) CreatePanelUser(ctx context.Context, actor User, username, password string) error {
	username = strings.TrimSpace(username)
	if !ValidUsername.MatchString(username) {
		return ErrUsername
	}
	hash, err := panelPasswordHash(password)
	if err != nil {
		return err
	}
	return s.panelTransaction(ctx, func(tx *sql.Tx) error {
		target := User{Username: username}
		err := tx.QueryRowContext(ctx, `INSERT INTO users (username, password_hash) VALUES (?, ?) RETURNING id`, username, hash).Scan(&target.ID)
		if err != nil {
			return panelWriteError(err)
		}
		return writePanelAudit(ctx, tx, actor, target, "create", "新增面板用户")
	})
}

func (s *Store) UpdatePanelUser(ctx context.Context, actor User, id int64, change UserChange) error {
	var hash *string
	if change.Password != nil {
		value, err := panelPasswordHash(*change.Password)
		if err != nil {
			return err
		}
		hash = &value
	}
	return s.panelTransaction(ctx, func(tx *sql.Tx) error {
		var target PanelUser
		err := tx.QueryRowContext(ctx, `SELECT id, username, enabled FROM users WHERE id = ?`, id).Scan(&target.ID, &target.Username, &target.Enabled)
		if err != nil {
			return panelReadError(err)
		}
		username, enabled := target.Username, target.Enabled
		details := []string{}
		if change.Username != nil {
			username = strings.TrimSpace(*change.Username)
			if !ValidUsername.MatchString(username) {
				return ErrUsername
			}
			if username != target.Username {
				details = append(details, "用户名 "+target.Username+" → "+username)
			}
		}
		if hash != nil {
			details = append(details, "重置密码")
		}
		if change.Enabled != nil && *change.Enabled != enabled {
			enabled = *change.Enabled
			if enabled {
				details = append(details, "启用用户")
			} else {
				if err := requireAnotherEnabledUser(ctx, tx, id); err != nil {
					return err
				}
				details = append(details, "停用用户")
			}
		}
		if len(details) == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET username = ?, enabled = ?, password_hash = COALESCE(?, password_hash) WHERE id = ?`, username, enabled, hash, id); err != nil {
			return panelWriteError(err)
		}
		if hash != nil || !enabled {
			if err := revokePanelSessions(ctx, tx, id); err != nil {
				return err
			}
		}
		return writePanelAudit(ctx, tx, actor, target.User, "update", strings.Join(details, "、"))
	})
}

func (s *Store) DeletePanelUser(ctx context.Context, actor User, id int64) error {
	if actor.ID == id {
		return ErrSelfDelete
	}
	return s.panelTransaction(ctx, func(tx *sql.Tx) error {
		target := User{ID: id}
		if err := tx.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, id).Scan(&target.Username); err != nil {
			return panelReadError(err)
		}
		if err := requireAnotherEnabledUser(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id); err != nil {
			return err
		}
		return writePanelAudit(ctx, tx, actor, target, "delete", "删除面板用户")
	})
}

func (s *Store) RecoverPanelUser(ctx context.Context, username, password string) error {
	hash, err := panelPasswordHash(password)
	if err != nil {
		return err
	}
	return s.panelTransaction(ctx, func(tx *sql.Tx) error {
		var target User
		err := tx.QueryRowContext(ctx, `
			UPDATE users SET enabled = 1, password_hash = ? WHERE username = ? RETURNING id, username
		`, hash, username).Scan(&target.ID, &target.Username)
		if err != nil {
			return panelReadError(err)
		}
		if err := revokePanelSessions(ctx, tx, target.ID); err != nil {
			return err
		}
		return writePanelAudit(ctx, tx, User{Username: "Linux root"}, target, "recover", "终端重置密码并启用用户")
	})
}

func (s *Store) PanelAudit(ctx context.Context, limit, offset int) ([]AuditEvent, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, domain, actor_id, actor_username, target_id, target_username, action, detail, created_at
		FROM panel_audit ORDER BY id DESC LIMIT ? OFFSET ?
	`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []AuditEvent{}
	for rows.Next() {
		var event AuditEvent
		if err := rows.Scan(&event.ID, &event.Domain, &event.ActorID, &event.ActorUsername, &event.TargetID, &event.TargetUsername, &event.Action, &event.Detail, &event.CreatedAt); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *Store) panelTransaction(ctx context.Context, change func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := change(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func writePanelAudit(ctx context.Context, tx *sql.Tx, actor, target User, action, detail string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO panel_audit (domain, actor_id, actor_username, target_id, target_username, action, detail)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, AuditPanelUser, actor.ID, actor.Username, target.ID, target.Username, action, detail)
	return err
}

// 主机写操作不能和 SQLite 同事务，先持久化审计，再执行主机操作。
func (s *Store) BeginHostAudit(ctx context.Context, actor User, domain AuditDomain, target, action, detail string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO panel_audit (domain, actor_id, actor_username, target_id, target_username, action, detail)
		VALUES (?, ?, ?, 0, ?, ?, ?) RETURNING id
	`, domain, actor.ID, actor.Username, target, action, detail+"（结果未确认）").Scan(&id)
	return id, err
}

func (s *Store) RecordHostAudit(ctx context.Context, actor User, domain AuditDomain, target, action, detail string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO panel_audit (domain, actor_id, actor_username, target_id, target_username, action, detail)
		VALUES (?, ?, ?, 0, ?, ?, ?)
	`, domain, actor.ID, actor.Username, target, action, detail)
	return err
}

func (s *Store) FinishHostAudit(ctx context.Context, id int64, detail string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE panel_audit SET detail = ? WHERE id = ?`, detail, id)
	return err
}

func requireAnotherEnabledUser(ctx context.Context, tx *sql.Tx, id int64) error {
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE enabled = 1 AND id <> ?)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrLastUser
	}
	return nil
}

func revokePanelSessions(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id)
	return err
}

func panelPasswordHash(password string) (string, error) {
	if utf8.RuneCountInString(password) < 12 || len(password) > 72 {
		return "", ErrPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func panelWriteError(err error) error {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlitecode.SQLITE_CONSTRAINT_UNIQUE {
		return ErrDuplicate
	}
	return err
}

func panelReadError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserAbsent
	}
	return err
}
