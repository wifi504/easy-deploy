package auth

import (
	"context"
	"errors"
	"sync"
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

// RunTasks 并行执行可领取的任务，同一队列内按入队顺序执行。
func (s *Store) RunTasks(ctx context.Context, handlers map[string]TaskHandler) error {
	if err := s.RecoverTasks(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var workers sync.WaitGroup
	completed := make(chan struct{}, 1)
	failures := make(chan error, 1)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	var claimErr error
	for ctx.Err() == nil {
		task, err := s.ClaimTask(ctx)
		if err != nil {
			if ctx.Err() == nil {
				claimErr = err
			}
			break
		}
		if task != nil {
			workers.Go(func() {
				if err := s.executeTask(ctx, task, handlers[task.Kind]); err != nil {
					select {
					case failures <- err:
					default:
					}
					cancel()
				}
				select {
				case completed <- struct{}{}:
				default:
				}
			})
		} else {
			select {
			case <-ctx.Done():
			case <-completed:
			case <-ticker.C:
			}
		}
	}
	cancel()
	workers.Wait()
	select {
	case err := <-failures:
		return errors.Join(claimErr, err)
	default:
		return claimErr
	}
}

func (s *Store) executeTask(ctx context.Context, task *BackgroundTask, handler TaskHandler) error {
	taskCtx, stopTask := context.WithCancelCause(ctx)
	var cancelWatch chan struct{}
	if task.Kind == "docker-image-pull" || task.Kind == "file-archive" || task.Kind == "file-search" {
		cancelWatch = make(chan struct{})
		go func() {
			defer close(cancelWatch)
			s.watchTaskCancellation(taskCtx, stopTask, task.ID)
		}()
	}
	var reportMu sync.Mutex
	lastReport := time.Time{}
	reportingCtx := context.WithValue(taskCtx, taskOutputKey{}, func(output string) {
		reportMu.Lock()
		defer reportMu.Unlock()
		if time.Since(lastReport) < 500*time.Millisecond {
			return
		}
		lastReport = time.Now()
		writeContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = s.updateTaskOutput(writeContext, task.ID, output)
	})
	output, state := runTask(reportingCtx, task, handler)
	stopTask(nil)
	if cancelWatch != nil {
		<-cancelWatch
	}
	writeContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return s.FinishTask(writeContext, task.ID, state, output)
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
