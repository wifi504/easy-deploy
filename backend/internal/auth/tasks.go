package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var ErrDockerMaintenancePending = errors.New("已有 Docker 安装、卸载或清理任务，请等待任务结束")

type BackgroundTask struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Title    string `json:"title"`
	State    string `json:"state"`
	Output   string `json:"output"`
	Deadline string `json:"deadline,omitempty"`
	TrialRef string `json:"trialRef,omitempty"`
	Input    string `json:"-"`
	UserID   int64  `json:"-"`
}

func migrateBackgroundTasks(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS background_tasks (
			id TEXT PRIMARY KEY NOT NULL,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			kind TEXT NOT NULL,
			title TEXT NOT NULL,
			input TEXT NOT NULL,
			state TEXT NOT NULL DEFAULT 'queued',
			output TEXT NOT NULL DEFAULT ''
		);
		CREATE INDEX IF NOT EXISTS background_tasks_state ON background_tasks(state);
	`)
	return err
}

func (s *Store) EnqueueTask(ctx context.Context, userID int64, kind, title, input string) (string, error) {
	id := rand.Text()
	switch kind {
	case "docker-package-install", "docker-package-uninstall", "docker-cleanup":
		err := s.db.QueryRowContext(ctx, `
			INSERT INTO background_tasks(id, user_id, kind, title, input)
			SELECT ?, ?, ?, ?, ?
			WHERE NOT EXISTS (
				SELECT 1 FROM background_tasks
				WHERE kind IN ('docker-package-install', 'docker-package-uninstall', 'docker-cleanup')
				  AND state IN ('queued', 'running', 'cancelling')
			)
			RETURNING id
		`, id, userID, kind, title, input).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrDockerMaintenancePending
		}
		return id, err
	default:
		_, err := s.db.ExecContext(ctx, `INSERT INTO background_tasks(id, user_id, kind, title, input) VALUES (?, ?, ?, ?, ?)`, id, userID, kind, title, input)
		return id, err
	}
}

func (s *Store) ClaimTask(ctx context.Context, configuration bool) (*BackgroundTask, error) {
	var task BackgroundTask
	err := s.db.QueryRowContext(ctx, `
		UPDATE background_tasks SET state = 'running'
		WHERE rowid = (SELECT rowid FROM background_tasks WHERE state = 'queued' AND (kind LIKE 'apply-trial-%') = ? ORDER BY rowid LIMIT 1)
		RETURNING id, user_id, kind, title, input, state, output
	`, configuration).Scan(&task.ID, &task.UserID, &task.Kind, &task.Title, &task.Input, &task.State, &task.Output)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (s *Store) RecoverTasks(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE background_tasks SET state = 'interrupted', input = '' WHERE state IN ('running', 'cancelling')`)
	return err
}

func (s *Store) FinishTask(ctx context.Context, id, state, output string) error {
	switch state {
	case "succeeded", "failed", "cancelled", "interrupted":
	default:
		return errors.New("无效的任务结束状态")
	}
	_, err := s.db.ExecContext(ctx, `UPDATE background_tasks SET state = ?, output = ?, input = '' WHERE id = ? AND state IN ('running', 'cancelling')`, state, output, id)
	return err
}

func (s *Store) ListTasks(ctx context.Context, userID int64) ([]BackgroundTask, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, title, state, output, CASE WHEN state = 'trial' THEN input ELSE '' END FROM background_tasks WHERE user_id = ? OR state = 'trial' ORDER BY rowid DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]BackgroundTask, 0)
	for rows.Next() {
		var task BackgroundTask
		var trial string
		if err := rows.Scan(&task.ID, &task.Kind, &task.Title, &task.State, &task.Output, &trial); err != nil {
			return nil, err
		}
		if task.State == "trial" {
			var info trialTaskInput
			if json.Unmarshal([]byte(trial), &info) == nil {
				task.Deadline, task.TrialRef = info.Deadline, info.Reference
			} else {
				task.Deadline, task.TrialRef = trial, task.ID
			}
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

type trialTaskInput struct {
	Reference string `json:"reference"`
	Deadline  string `json:"deadline"`
}

func (s *Store) PromoteTrialTask(ctx context.Context, id, reference string, deadline time.Time) error {
	payload, _ := json.Marshal(trialTaskInput{Reference: reference, Deadline: deadline.Format(time.RFC3339Nano)})
	_, err := s.db.ExecContext(ctx, `UPDATE background_tasks SET state = 'trial', input = ? WHERE id = ? AND state = 'running'`, string(payload), id)
	return err
}

func (s *Store) RecordTrialTask(ctx context.Context, userID int64, id, kind, title string, deadline time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO background_tasks (id, user_id, kind, title, input, state)
		VALUES (?, ?, ?, ?, ?, 'trial') ON CONFLICT(id) DO NOTHING
	`, id, userID, kind, title, deadline.Format(time.RFC3339Nano))
	return err
}

func (s *Store) ResolveTrialTask(ctx context.Context, id, state, outcome string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE background_tasks SET state = ?, input = '', output = ? WHERE state = 'trial'
		AND (id = ? OR CASE WHEN json_valid(input) THEN json_extract(input, '$.reference') END = ?)
	`, state, outcome, id, id)
	return err
}

func SSHTrialTaskID(deadline time.Time) string {
	return "ssh-trial:" + deadline.Format(time.RFC3339Nano)
}

func (s *Store) AcknowledgeTask(ctx context.Context, userID int64, id string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM background_tasks WHERE id = ? AND user_id = ? AND state IN ('succeeded', 'failed', 'cancelled', 'interrupted')`, id, userID)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func (s *Store) RequestTaskCancellation(ctx context.Context, userID int64, id string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE background_tasks SET
			state = CASE WHEN state = 'queued' THEN 'cancelled' ELSE 'cancelling' END,
			input = CASE WHEN state = 'queued' THEN '' ELSE input END,
			output = CASE WHEN state = 'queued' THEN '任务已取消' ELSE output END
		WHERE id = ? AND user_id = ? AND (state = 'queued' OR (state = 'running' AND kind = 'docker-image-pull'))
	`, id, userID)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func (s *Store) taskCancellationRequested(ctx context.Context, id string) bool {
	var state string
	err := s.db.QueryRowContext(ctx, `SELECT state FROM background_tasks WHERE id = ?`, id).Scan(&state)
	return err == nil && state == "cancelling"
}

func (s *Store) updateTaskOutput(ctx context.Context, id, output string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE background_tasks SET output = ? WHERE id = ? AND state = 'running'`, output, id)
	return err
}
