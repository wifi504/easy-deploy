package auth

import (
	"context"
	"database/sql"
)

func migrateFileTransfers(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS file_transfers (
 id TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, data BLOB NOT NULL
 )`)
	return err
}

func (s *Store) DataDir() string { return s.dataDir }

func (s *Store) SaveFileTransfer(ctx context.Context, userID int64, id string, data []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO file_transfers(id, user_id, data) VALUES (?, ?, ?)
 ON CONFLICT(id) DO UPDATE SET data = excluded.data WHERE user_id = excluded.user_id`, id, userID, data)
	return err
}

func (s *Store) FileTransfer(ctx context.Context, userID int64, id string) ([]byte, error) {
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT data FROM file_transfers WHERE user_id = ? AND id = ?`, userID, id).Scan(&data)
	return data, err
}

func (s *Store) RemoveFileTransfer(ctx context.Context, userID int64, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM file_transfers WHERE user_id = ? AND id = ?`, userID, id)
	return err
}
