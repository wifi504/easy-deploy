package auth

import (
	"context"
	"database/sql"
	"io/fs"
	"slices"
)

type FileShortcut struct {
	Path  string `json:"path"`
	Alias string `json:"alias,omitempty"`
}

func migrateFileShortcuts(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS file_shortcuts (
		path TEXT PRIMARY KEY NOT NULL,
		alias TEXT NOT NULL DEFAULT '',
		position INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		return err
	}
	var hasPosition bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('file_shortcuts') WHERE name = 'position')`).Scan(&hasPosition); err != nil {
		return err
	}
	if !hasPosition {
		if _, err := tx.Exec(`ALTER TABLE file_shortcuts ADD COLUMN position INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) FileShortcuts(ctx context.Context) ([]FileShortcut, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, alias FROM file_shortcuts ORDER BY position, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	shortcuts := []FileShortcut{}
	for rows.Next() {
		var shortcut FileShortcut
		if err := rows.Scan(&shortcut.Path, &shortcut.Alias); err != nil {
			return nil, err
		}
		shortcuts = append(shortcuts, shortcut)
	}
	return shortcuts, rows.Err()
}

func (s *Store) SaveFileShortcut(ctx context.Context, shortcut FileShortcut) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO file_shortcuts(path, alias, position)
		VALUES (?, ?, (SELECT COALESCE(MAX(position), 0) + 1 FROM file_shortcuts))
		ON CONFLICT(path) DO UPDATE SET alias = excluded.alias`, shortcut.Path, shortcut.Alias)
	return err
}

func (s *Store) MoveFileShortcut(ctx context.Context, source, target string, after bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT path FROM file_shortcuts ORDER BY position, rowid`)
	if err != nil {
		return err
	}
	var paths []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			rows.Close()
			return err
		}
		paths = append(paths, path)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	from := slices.Index(paths, source)
	if from < 0 || !slices.Contains(paths, target) {
		return fs.ErrNotExist
	}
	if source == target {
		return nil
	}
	paths = slices.Delete(paths, from, from+1)
	to := slices.Index(paths, target)
	if after {
		to++
	}
	paths = slices.Insert(paths, to, source)
	for index, path := range paths {
		if _, err := tx.ExecContext(ctx, `UPDATE file_shortcuts SET position = ? WHERE path = ?`, index+1, path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) RemoveFileShortcut(ctx context.Context, path string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM file_shortcuts WHERE path = ?`, path)
	return err
}
