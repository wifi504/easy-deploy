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
	db *sql.DB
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
	dsn := url.URL{Scheme: "file", Path: uriPath, RawQuery: "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"}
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
	`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Ready(ctx context.Context) error {
	var users, sessions bool
	return s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users), EXISTS(SELECT 1 FROM sessions)`).Scan(&users, &sessions)
}

func (s *Store) NeedsSetup(ctx context.Context) (bool, error) {
	var empty bool
	err := s.db.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT 1 FROM users)`).Scan(&empty)
	return empty, err
}

func (s *Store) Setup(ctx context.Context, username, password string) (User, error) {
	empty, err := s.NeedsSetup(ctx)
	if err != nil {
		return User{}, err
	}
	if !empty {
		return User{}, ErrInitialized
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, err
	}
	// 单条写语句保证并发初始化时只有一次插入成功。
	user := User{Username: username}
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO users (username, password_hash)
		SELECT ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)
		RETURNING id
	`, username, string(hash)).Scan(&user.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrInitialized
	}
	return user, err
}

func (s *Store) Login(ctx context.Context, username, password string) (User, string, error) {
	var user User
	var hash string
	err := s.db.QueryRowContext(ctx, `SELECT id, username, password_hash FROM users WHERE username = ?`, username).Scan(&user.ID, &user.Username, &hash)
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
	_, err = s.db.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`, tokenHash[:], user.ID, now.Add(SessionLifetime).Unix())
	return user, token, err
}

func (s *Store) CurrentUser(ctx context.Context, token string) (*User, error) {
	hash := sha256.Sum256([]byte(token))
	var user User
	err := s.db.QueryRowContext(ctx, `
		SELECT users.id, users.username FROM sessions JOIN users ON users.id = sessions.user_id
		WHERE sessions.token_hash = ? AND sessions.expires_at > ?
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
