package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

const SessionLifetime = 24 * time.Hour

var (
	ErrInitialized = errors.New("已创建首位用户")
	ErrCredentials = errors.New("用户名或密码错误")
)

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

type Store struct {
	dataDir      string
	db           *sql.DB
	taskWatchMu  sync.Mutex
	taskWatchers map[string]map[chan struct{}]struct{}
}

func Open(dataDir string) (*Store, error) {
	path := filepath.Join(dataDir, "easy-deploy.db")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	uriPath := filepath.ToSlash(path)
	if filepath.VolumeName(path) != "" {
		uriPath = "/" + uriPath
	}
	dsn := url.URL{Scheme: "file", Path: uriPath, RawQuery: "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			-- 用户主键，供会话和后续审计记录引用。
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			-- 登录用户名，大小写不敏感且唯一。
			username TEXT NOT NULL COLLATE NOCASE UNIQUE,
			-- 登录密码的 bcrypt 哈希。
			password_hash TEXT NOT NULL,
			-- 账号创建时间，使用 UTC。
			created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		CREATE TABLE IF NOT EXISTS sessions (
			-- 会话令牌的 SHA-256 摘要，作为会话主键。
			token_hash BLOB PRIMARY KEY NOT NULL,
			-- 会话所属用户，删除用户时级联删除其会话。
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			-- 会话过期时间，单位为 Unix 秒。
			expires_at INTEGER NOT NULL
		);
		CREATE TABLE IF NOT EXISTS admin_activation (
			-- 只保留最近一次发行的初始化码。
			id INTEGER PRIMARY KEY CHECK (id = 1),
			-- 初始化码摘要。
			code_hash BLOB NOT NULL,
			-- 有效期截止时间，单位为 Unix 秒。
			expires_at INTEGER NOT NULL
		);
	`)
	if err == nil {
		err = migratePanelUsers(db)
	}
	if err == nil {
		err = migrateBackgroundTasks(db)
	}
	if err == nil {
		err = migrateFileShortcuts(db)
	}
	if err == nil {
		err = migrateFileTransfers(db)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, dataDir: dataDir}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Ready(ctx context.Context) error {
	var users, sessions bool
	var audit bool
	return s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT enabled FROM users), EXISTS(SELECT 1 FROM sessions), EXISTS(SELECT domain FROM panel_audit)`).Scan(&users, &sessions, &audit)
}

func (s *Store) NeedsSetup(ctx context.Context) (bool, error) {
	var empty bool
	err := s.db.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT 1 FROM users)`).Scan(&empty)
	return empty, err
}

func (s *Store) Login(ctx context.Context, username, password string) (User, string, error) {
	var user User
	var hash string
	err := s.db.QueryRowContext(ctx, `SELECT id, username, password_hash FROM users WHERE username = ? AND enabled = 1`, username).Scan(&user.ID, &user.Username, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", ErrCredentials
	}
	if err != nil {
		return User{}, "", err
	}
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return User{}, "", ErrCredentials
	}
	token := rand.Text()
	tokenHash := sha256.Sum256([]byte(token))
	now := time.Now()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
		return User{}, "", err
	}
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, expires_at)
		SELECT ?, id, ? FROM users WHERE id = ? AND enabled = 1 AND password_hash = ?
		RETURNING user_id
	`, tokenHash[:], now.Add(SessionLifetime).Unix(), user.ID, hash).Scan(&user.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, "", ErrCredentials
	}
	return user, token, err
}

func (s *Store) CurrentUser(ctx context.Context, token string) (*User, error) {
	hash := sha256.Sum256([]byte(token))
	var user User
	err := s.db.QueryRowContext(ctx, `
		SELECT users.id, users.username FROM sessions JOIN users ON users.id = sessions.user_id
		WHERE sessions.token_hash = ? AND sessions.expires_at > ? AND users.enabled = 1
	`, hash[:], time.Now().Unix()).Scan(&user.ID, &user.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &user, err
}

func (s *Store) Logout(ctx context.Context, token string) error {
	hash := sha256.Sum256([]byte(token))
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hash[:])
	return err
}
