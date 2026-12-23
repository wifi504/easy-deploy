package auth

import (
	"context"
	"errors"
	"time"
)

var (
	ErrTaskNeedsReview = errors.New("任务结果待确认")
	ErrTaskCancelled   = errors.New("用户已取消任务")
)

// TaskHandler executes a registered task kind. Persisted input should contain
// only the parameters necessary to resume a queued task, without credentials.
type TaskHandler func(context.Context, BackgroundTask) (output string, err error)

type taskOutputKey struct{}

func ReportTaskOutput(ctx context.Context, output string) {
	if report, ok := ctx.Value(taskOutputKey{}).(func(string)); ok {
		report(output)
	}
}

// RunTasks keeps connectivity changes independent of long Docker operations.
func (s *Store) RunTasks(ctx context.Context, handlers map[string]TaskHandler) error {
	if err := s.RecoverTasks(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan error, 1)
	go func() {
		results <- s.runTaskLane(ctx, handlers, true)
		cancel()
	}()
	err := s.runTaskLane(ctx, handlers, false)
	cancel()
	return errors.Join(err, <-results)
}

func (s *Store) runTaskLane(ctx context.Context, handlers map[string]TaskHandler, configuration bool) error {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		task, err := s.ClaimTask(ctx, configuration)
		if err != nil {
			return err
		}
		if task == nil {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
			}
			continue
		}
		taskCtx, stopTask := context.WithCancelCause(ctx)
		var cancelWatch chan struct{}
		if task.Kind == "docker-image-pull" {
			cancelWatch = make(chan struct{})
			go func() {
				defer close(cancelWatch)
				s.watchTaskCancellation(taskCtx, stopTask, task.ID)
			}()
		}
		lastReport := time.Time{}
		reportingCtx := context.WithValue(taskCtx, taskOutputKey{}, func(output string) {
			if time.Since(lastReport) < 500*time.Millisecond {
				return
			}
			lastReport = time.Now()
			writeContext, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			_ = s.updateTaskOutput(writeContext, task.ID, output)
		})
		output, state := runTask(reportingCtx, task, handlers[task.Kind])
		stopTask(nil)
		if cancelWatch != nil {
			<-cancelWatch
		}
		writeContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err = s.FinishTask(writeContext, task.ID, state, output)
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) watchTaskCancellation(ctx context.Context, cancel context.CancelCauseFunc, id string) {
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	for {
		if s.taskCancellationRequested(ctx, id) {
			cancel(ErrTaskCancelled)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func runTask(ctx context.Context, task *BackgroundTask, handler TaskHandler) (string, string) {
	if handler == nil {
		return "当前版本不支持此任务类型", "failed"
	}
	output, err := handler(ctx, *task)
	switch {
	case err == nil:
		return output, "succeeded"
	case errors.Is(err, ErrTaskCancelled):
		return output, "cancelled"
	case ctx.Err() != nil || errors.Is(err, ErrTaskNeedsReview):
		return output, "interrupted"
	default:
		return output, "failed"
	}
}
