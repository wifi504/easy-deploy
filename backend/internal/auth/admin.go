package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var ErrActivation = errors.New("管理员初始化码无效或已过期")

func (s *Store) IssueAdminCode(ctx context.Context) (string, error) {
	code := rand.Text()
	hash := sha256.Sum256([]byte(code))
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO admin_activation (id, code_hash, expires_at)
		SELECT 1, ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)
		ON CONFLICT(id) DO UPDATE SET code_hash = excluded.code_hash,
			expires_at = excluded.expires_at
	`, hash[:], time.Now().Add(15*time.Minute).Unix())
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return "", ErrInitialized
	}
	return code, nil
}

func (s *Store) Setup(ctx context.Context, code, username, password string) error {
	digest := sha256.Sum256([]byte(code))
	var activationID int
	err := s.db.QueryRowContext(ctx, `SELECT id FROM admin_activation WHERE code_hash = ? AND expires_at > ?`, digest[:], time.Now().Unix()).Scan(&activationID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrActivation
	}
	if err != nil {
		return err
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `DELETE FROM admin_activation WHERE code_hash = ? AND expires_at > ? RETURNING id`, digest[:], time.Now().Unix()).Scan(&activationID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrActivation
	}
	if err != nil {
		return err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `
			INSERT INTO users (username, password_hash)
			SELECT ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)
			RETURNING id
	`, username, string(passwordHash)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInitialized
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO host_admins (user_id) VALUES (?)`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) IsHostAdmin(ctx context.Context, id int64) (bool, error) {
	var admin bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM host_admins WHERE user_id = ?)`, id).Scan(&admin)
	return admin, err
}
