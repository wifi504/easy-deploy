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
	ID              string `json:"id"`
	Kind            string `json:"kind"`
	Title           string `json:"title"`
	State           string `json:"state"`
	Output          string `json:"output"`
	Deadline        string `json:"deadline,omitempty"`
	TrialRef        string `json:"trialRef,omitempty"`
	Actor           string `json:"actor,omitempty"`
	Created         string `json:"createdAt,omitempty"`
	Started         string `json:"startedAt,omitempty"`
	Finished        string `json:"finishedAt,omitempty"`
	SchedulingClass string `json:"schedulingClass,omitempty"`
	Input           string `json:"-"`
	UserID          int64  `json:"-"`
}

func migrateBackgroundTasks(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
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
	`); err != nil {
		return err
	}
	for _, column := range []string{"actor_username", "created_at", "started_at", "finished_at"} {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('background_tasks') WHERE name = ?)`, column).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err := tx.Exec(`ALTER TABLE background_tasks ADD COLUMN ` + column + ` TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
	}
	var hasSchedulingClass bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_xinfo('background_tasks') WHERE name = 'scheduling_class')`).Scan(&hasSchedulingClass); err != nil {
		return err
	}
	if hasSchedulingClass {
		var includesSearch bool
		if err := tx.QueryRow(`SELECT instr(sql, '''file-search''') > 0 FROM sqlite_schema WHERE name = 'background_tasks'`).Scan(&includesSearch); err != nil {
			return err
		}
		if !includesSearch {
			if _, err := tx.Exec(`ALTER TABLE background_tasks DROP COLUMN scheduling_class`); err != nil {
				return err
			}
			hasSchedulingClass = false
		}
	}
	if !hasSchedulingClass {
		if _, err := tx.Exec(`
			ALTER TABLE background_tasks ADD COLUMN scheduling_class TEXT GENERATED ALWAYS AS (
				CASE
					WHEN kind GLOB 'apply-trial-*' OR kind IN ('ssh-trial', 'firewall-trial') THEN 'trial'
					WHEN kind IN (
						'file-search', 'file-archive', 'file-batch', 'file-force-delete',
						'docker-image-pull', 'docker-image-push', 'docker-image-action',
						'docker-container-create', 'docker-container-rebuild', 'docker-container-prune',
						'docker-volume-action', 'docker-compose-up', 'docker-compose-down',
						'docker-compose-import', 'docker-package-install', 'docker-package-uninstall', 'docker-cleanup'
					) THEN 'resource'
					ELSE 'direct'
				END
			) VIRTUAL
		`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func taskTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func (s *Store) EnqueueTask(ctx context.Context, userID int64, kind, title, input string) (string, error) {
	id := rand.Text()
	switch kind {
	case "docker-package-install", "docker-package-uninstall", "docker-cleanup":
		err := s.db.QueryRowContext(ctx, `
			INSERT INTO background_tasks(id, user_id, kind, title, input, created_at, actor_username)
			SELECT ?, ?, ?, ?, ?, ?, COALESCE((SELECT username FROM users WHERE id = ?), '')
			WHERE NOT EXISTS (
				SELECT 1 FROM background_tasks
				WHERE kind IN ('docker-package-install', 'docker-package-uninstall', 'docker-cleanup')
				  AND state IN ('queued', 'running', 'cancelling')
			)
			RETURNING id
		`, id, userID, kind, title, input, taskTimestamp(), userID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrDockerMaintenancePending
		}
		return id, err
	default:
		_, err := s.db.ExecContext(ctx, `INSERT INTO background_tasks(id, user_id, kind, title, input, created_at, actor_username)
			VALUES (?, ?, ?, ?, ?, ?, COALESCE((SELECT username FROM users WHERE id = ?), ''))`, id, userID, kind, title, input, taskTimestamp(), userID)
		return id, err
	}
}

func (s *Store) ClaimTask(ctx context.Context) (*BackgroundTask, error) {
	var task BackgroundTask
	err := s.db.QueryRowContext(ctx, `
		UPDATE background_tasks SET state = 'running', started_at = ?
		WHERE rowid = (
			SELECT queued.rowid FROM background_tasks AS queued
			WHERE queued.state = 'queued' AND NOT EXISTS (
				SELECT 1 FROM background_tasks AS blocker
				WHERE (blocker.state IN ('running', 'cancelling') OR
					(blocker.state = 'queued' AND blocker.rowid < queued.rowid))
				AND (
					(blocker.scheduling_class = queued.scheduling_class AND queued.scheduling_class IN ('resource', 'trial'))
					OR (blocker.kind GLOB 'docker-*' AND queued.kind GLOB 'docker-*' AND (
						blocker.kind IN ('docker-package-install', 'docker-package-uninstall', 'docker-cleanup')
						OR queued.kind IN ('docker-package-install', 'docker-package-uninstall', 'docker-cleanup')
					))
				)
			)
			ORDER BY queued.rowid LIMIT 1
		)
		RETURNING id, user_id, kind, title, input, state, output
	`, taskTimestamp()).Scan(&task.ID, &task.UserID, &task.Kind, &task.Title, &task.Input, &task.State, &task.Output)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.notifyTaskChanged(task.ID)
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
	_, err := s.db.ExecContext(ctx, `UPDATE background_tasks SET state = ?, output = ?, input = '', finished_at = ? WHERE id = ? AND state IN ('running', 'cancelling')`, state, output, taskTimestamp(), id)
	if err == nil {
		s.notifyTaskChanged(id)
	}
	return err
}

func (s *Store) TaskForUser(ctx context.Context, userID int64, id string) (*BackgroundTask, error) {
	var task BackgroundTask
	err := s.db.QueryRowContext(ctx, `SELECT id, kind, title, state, output,
		COALESCE(NULLIF(actor_username, ''), (SELECT username FROM users WHERE id = background_tasks.user_id), ''),
		created_at, started_at, finished_at, scheduling_class
		FROM background_tasks WHERE id = ? AND user_id = ?`, id, userID).
		Scan(&task.ID, &task.Kind, &task.Title, &task.State, &task.Output, &task.Actor, &task.Created, &task.Started, &task.Finished, &task.SchedulingClass)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &task, nil
}

func (s *Store) WatchTask(id string) (<-chan struct{}, func()) {
	changes := make(chan struct{}, 1)
	s.taskWatchMu.Lock()
	if s.taskWatchers == nil {
		s.taskWatchers = make(map[string]map[chan struct{}]struct{})
	}
	if s.taskWatchers[id] == nil {
		s.taskWatchers[id] = make(map[chan struct{}]struct{})
	}
	s.taskWatchers[id][changes] = struct{}{}
	s.taskWatchMu.Unlock()
	return changes, func() {
		s.taskWatchMu.Lock()
		defer s.taskWatchMu.Unlock()
		delete(s.taskWatchers[id], changes)
		if len(s.taskWatchers[id]) == 0 {
			delete(s.taskWatchers, id)
		}
	}
}

func (s *Store) notifyTaskChanged(id string) {
	s.taskWatchMu.Lock()
	defer s.taskWatchMu.Unlock()
	for watcher := range s.taskWatchers[id] {
		select {
		case watcher <- struct{}{}:
		default:
		}
	}
}

func (s *Store) ListTasks(ctx context.Context, userID int64) ([]BackgroundTask, error) {
	return s.listTasks(ctx, userID, true)
}

func (s *Store) ListTaskSummaries(ctx context.Context, userID int64) ([]BackgroundTask, error) {
	return s.listTasks(ctx, userID, false)
}

func (s *Store) listTasks(ctx context.Context, userID int64, includeOutput bool) ([]BackgroundTask, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, title, state,
		CASE WHEN ? THEN output ELSE '' END, CASE WHEN state = 'trial' THEN input ELSE '' END,
		COALESCE(NULLIF(actor_username, ''), (SELECT username FROM users WHERE id = background_tasks.user_id), ''),
		created_at, started_at, finished_at, scheduling_class
		FROM background_tasks WHERE user_id = ? OR state = 'trial' ORDER BY rowid DESC`, includeOutput, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]BackgroundTask, 0)
	for rows.Next() {
		var task BackgroundTask
		var trial string
		if err := rows.Scan(&task.ID, &task.Kind, &task.Title, &task.State, &task.Output, &trial, &task.Actor, &task.Created, &task.Started, &task.Finished, &task.SchedulingClass); err != nil {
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
	if err == nil {
		s.notifyTaskChanged(id)
	}
	return err
}

func (s *Store) RecordTrialTask(ctx context.Context, userID int64, id, kind, title string, deadline time.Time) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO background_tasks (id, user_id, kind, title, input, state, created_at, actor_username)
		VALUES (?, ?, ?, ?, ?, 'trial', ?, COALESCE((SELECT username FROM users WHERE id = ?), '')) ON CONFLICT(id) DO NOTHING
	`, id, userID, kind, title, deadline.Format(time.RFC3339Nano), taskTimestamp(), userID)
	return err
}

func (s *Store) ResolveTrialTask(ctx context.Context, id, state, outcome string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE background_tasks SET state = ?, input = '', output = ?, finished_at = ? WHERE state = 'trial'
		AND (id = ? OR CASE WHEN json_valid(input) THEN json_extract(input, '$.reference') END = ?)
	`, state, outcome, taskTimestamp(), id, id)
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

func (s *Store) ClearFinishedTasks(ctx context.Context, userID int64, successfulOnly bool) (int64, error) {
	result, err := s.db.ExecContext(ctx, `DELETE FROM background_tasks
		WHERE user_id = ? AND (state = 'succeeded' OR (NOT ? AND state IN ('failed', 'cancelled')))`, userID, successfulOnly)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *Store) RequestTaskCancellation(ctx context.Context, userID int64, id string) (bool, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE background_tasks SET
			state = CASE WHEN state = 'queued' THEN 'cancelled' ELSE 'cancelling' END,
			input = CASE WHEN state = 'queued' THEN '' ELSE input END,
			output = CASE WHEN state = 'queued' THEN '任务已取消' ELSE output END,
			finished_at = CASE WHEN state = 'queued' THEN ? ELSE finished_at END
		WHERE id = ? AND user_id = ? AND (state = 'queued' OR (state = 'running' AND kind IN ('docker-image-pull', 'docker-container-directory-size', 'file-archive', 'file-search')))
	`, taskTimestamp(), id, userID)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 1 {
		s.notifyTaskChanged(id)
	}
	return count == 1, err
}

func (s *Store) taskCancellationRequested(ctx context.Context, id string) bool {
	var state string
	err := s.db.QueryRowContext(ctx, `SELECT state FROM background_tasks WHERE id = ?`, id).Scan(&state)
	return err == nil && state == "cancelling"
}

func (s *Store) updateTaskOutput(ctx context.Context, id, output string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE background_tasks SET output = ? WHERE id = ? AND state IN ('running', 'cancelling')`, output, id)
	if err == nil {
		s.notifyTaskChanged(id)
	}
	return err
}
