package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRunTasksSharesResourceQueue(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, err := store.db.ExecContext(ctx, `INSERT INTO users(id, username, password_hash) VALUES (1, 'fixture', 'fixture')`); err != nil {
		t.Fatal(err)
	}
	started := make(chan string, 5)
	releaseFirst := make(chan struct{})
	work := func(ctx context.Context, task BackgroundTask) (string, error) {
		started <- task.Title
		if task.Title == "归档一" {
			select {
			case <-releaseFirst:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return "", nil
	}
	for _, job := range []struct{ kind, title string }{
		{"file-archive", "归档一"},
		{"docker-image-pull", "拉取镜像"},
		{"file-batch", "批量文件操作"},
		{"docker-network-action", "网络设置"},
		{"apply-trial-ssh", "SSH 试用"},
	} {
		if _, err := store.EnqueueTask(ctx, 1, job.kind, job.title, ""); err != nil {
			t.Fatal(err)
		}
	}
	stopped := make(chan error, 1)
	go func() {
		stopped <- store.RunTasks(ctx, map[string]TaskHandler{
			"file-archive": work, "docker-image-pull": work, "file-batch": work,
			"docker-network-action": work, "apply-trial-ssh": work,
		})
	}()
	defer func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	}()
	nextStarted := func() string {
		t.Helper()
		select {
		case title := <-started:
			return title
		case <-ctx.Done():
			t.Fatal("等待任务启动超时")
			return ""
		}
	}
	running := map[string]bool{}
	for range 3 {
		running[nextStarted()] = true
	}
	if !running["归档一"] || !running["网络设置"] || !running["SSH 试用"] {
		t.Fatalf("轻量操作和试用变更不应等待资源队列：%v", running)
	}
	tasks, err := store.ListTasks(ctx, 1)
	if err != nil || len(tasks) != 5 || tasks[2].State != "queued" || tasks[3].State != "queued" {
		t.Fatalf("网络和 I/O 密集任务应继续排队：%+v，%v", tasks, err)
	}
	close(releaseFirst)
	for _, want := range []string{"拉取镜像", "批量文件操作"} {
		if title := nextStarted(); title != want {
			t.Fatalf("资源队列应保持入队顺序：%q，预期 %q", title, want)
		}
	}
}

func TestTaskWatchPublishesPersistedOutput(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	if _, err := store.db.ExecContext(ctx, `INSERT INTO users(id, username, password_hash) VALUES (1, 'fixture', 'fixture'), (2, 'other', 'fixture')`); err != nil {
		t.Fatal(err)
	}
	id, err := store.EnqueueTask(ctx, 1, "file-archive", "归档", "private-input")
	if err != nil {
		t.Fatal(err)
	}
	updates, stop := store.WatchTask(id)
	defer stop()
	assertUpdate := func(state, output string) {
		t.Helper()
		select {
		case <-updates:
		default:
			t.Fatal("任务状态变更没有通知订阅方")
		}
		task, err := store.TaskForUser(ctx, 1, id)
		if err != nil || task == nil || task.State != state || task.Output != output || task.Input != "" {
			t.Fatalf("任务快照：%+v，%v", task, err)
		}
		created, createdErr := time.Parse(time.RFC3339Nano, task.Created)
		started, startedErr := time.Parse(time.RFC3339Nano, task.Started)
		if createdErr != nil || startedErr != nil || started.Before(created) || task.Actor != "fixture" {
			t.Fatalf("任务触发信息：%+v", task)
		}
		if state == "succeeded" {
			finished, err := time.Parse(time.RFC3339Nano, task.Finished)
			if err != nil || finished.Before(started) {
				t.Fatalf("任务结束时间：%+v", task)
			}
		} else if task.Finished != "" {
			t.Fatalf("任务未结束却记录了结束时间：%+v", task)
		}
	}
	if _, err := store.ClaimTask(ctx); err != nil {
		t.Fatal(err)
	}
	assertUpdate("running", "")
	if err := store.updateTaskOutput(ctx, id, "进度 42%"); err != nil {
		t.Fatal(err)
	}
	assertUpdate("running", "进度 42%")
	if task, err := store.TaskForUser(ctx, 2, id); err != nil || task != nil {
		t.Fatalf("其他用户读取了任务：%+v，%v", task, err)
	}
	if summaries, err := store.ListTaskSummaries(ctx, 1); err != nil || len(summaries) != 1 || summaries[0].Output != "" {
		t.Fatalf("任务摘要包含日志：%+v，%v", summaries, err)
	}
	if err := store.FinishTask(ctx, id, "succeeded", "完成"); err != nil {
		t.Fatal(err)
	}
	assertUpdate("succeeded", "完成")
}

func TestDockerMaintenanceTasksAreExclusive(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	if _, err := store.db.ExecContext(ctx, `INSERT INTO users(id, username, password_hash) VALUES (1, 'fixture', 'fixture'), (2, 'other', 'fixture')`); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, user := range []int64{1, 2} {
		go func() {
			_, err := store.EnqueueTask(ctx, user, "docker-package-install", "安装", "")
			results <- err
		}()
	}
	first, second := <-results, <-results
	if !((first == nil && errors.Is(second, ErrDockerMaintenancePending)) ||
		(second == nil && errors.Is(first, ErrDockerMaintenancePending))) {
		t.Fatalf("应只接受一个安装任务：%v, %v", first, second)
	}
	task, err := store.ClaimTask(ctx)
	if err != nil || task == nil {
		t.Fatalf("无法领取安装任务：%v", err)
	}
	for _, kind := range []string{"docker-package-uninstall", "docker-cleanup"} {
		if _, err := store.EnqueueTask(ctx, 2, kind, "维护", ""); !errors.Is(err, ErrDockerMaintenancePending) {
			t.Fatalf("安装期间应拒绝 %s：%v", kind, err)
		}
	}
	if err := store.FinishTask(ctx, task.ID, "failed", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnqueueTask(ctx, 2, "docker-package-install", "重试安装", ""); err != nil {
		t.Fatalf("上次安装失败后应可重试：%v", err)
	}
}

func TestResourceTaskCancellationKeepsOutput(t *testing.T) {
	for _, kind := range []string{"file-archive", "file-search"} {
		t.Run(kind, func(t *testing.T) {
			testResourceTaskCancellation(t, kind)
		})
	}
}

func testResourceTaskCancellation(t *testing.T, kind string) {
	t.Helper()
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	if _, err := store.db.ExecContext(ctx, `INSERT INTO users(id, username, password_hash) VALUES (1, 'fixture', 'fixture'), (2, 'other', 'fixture')`); err != nil {
		t.Fatal(err)
	}
	id, err := store.EnqueueTask(ctx, 1, kind, "文件任务", "")
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.ClaimTask(ctx)
	if err != nil || task == nil || task.ID != id {
		t.Fatalf("领取任务：%+v，%v", task, err)
	}
	if ok, err := store.RequestTaskCancellation(ctx, 2, id); ok || err != nil {
		t.Fatalf("其他用户不应能中断任务：%t，%v", ok, err)
	}
	if ok, err := store.RequestTaskCancellation(ctx, 1, id); !ok || err != nil {
		t.Fatalf("中断文件任务：%t，%v", ok, err)
	}
	const output = "任务输出\n收到中断"
	if err := store.executeTask(ctx, task, func(ctx context.Context, _ BackgroundTask) (string, error) {
		select {
		case <-ctx.Done():
			return output, context.Cause(ctx)
		case <-time.After(3 * time.Second):
			t.Error("未收到中断")
			return "", context.DeadlineExceeded
		}
	}); err != nil {
		t.Fatal(err)
	}
	finished, err := store.TaskForUser(ctx, 1, id)
	if err != nil || finished == nil || finished.State != "cancelled" || finished.Output != output {
		t.Fatalf("任务中断结果：%+v，%v", finished, err)
	}
}

func TestBackgroundTaskRecoveryAndTrialResolution(t *testing.T) {
	directory := t.TempDir()
	store, err := Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	_, err = store.db.ExecContext(ctx, `INSERT INTO users(id, username, password_hash) VALUES (1, 'fixture', 'fixture'), (2, 'other', 'fixture')`)
	if err != nil {
		t.Fatal(err)
	}
	image, err := store.EnqueueTask(ctx, 1, "docker-image-pull", "测试镜像", "ubuntu")
	if err != nil {
		t.Fatal(err)
	}
	trialID, err := store.EnqueueTask(ctx, 1, "apply-trial-ssh", "SSH 试用变更", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	queued, err := store.EnqueueTask(ctx, 1, "docker-image-push", "测试推送", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if task, err := store.ClaimTask(ctx); err != nil || task == nil || task.ID != image {
		t.Fatalf("领取 Docker 任务：%+v，%v", task, err)
	}
	if task, err := store.ClaimTask(ctx); err != nil || task == nil || task.ID != trialID {
		t.Fatalf("领取试用任务：%+v，%v", task, err)
	}
	deadline := time.Now().Add(time.Minute)
	reference := SSHTrialTaskID(deadline)
	if err := store.PromoteTrialTask(ctx, trialID, reference, deadline); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.RecoverTasks(ctx); err != nil {
		t.Fatal(err)
	}
	if other, err := store.ListTasks(ctx, 2); err != nil || len(other) != 1 || other[0].TrialRef != reference {
		t.Fatalf("共享试用状态：%+v，%v", other, err)
	}
	if err := store.ResolveTrialTask(ctx, reference, "cancelled", "自动回退"); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.ListTasks(ctx, 1)
	if err != nil || len(tasks) != 3 {
		t.Fatalf("恢复任务：%+v，%v", tasks, err)
	}
	if tasks[0].ID != queued || tasks[0].State != "queued" || tasks[1].State != "cancelled" || tasks[2].State != "interrupted" {
		t.Fatalf("恢复后的任务状态错误：%+v", tasks)
	}
	if removed, err := store.AcknowledgeTask(ctx, 2, image); err != nil || removed {
		t.Fatalf("另一账号确认了任务：%t，%v", removed, err)
	}
	if removed, err := store.AcknowledgeTask(ctx, 1, image); err != nil || !removed {
		t.Fatalf("无法确认已结束的任务：%t，%v", removed, err)
	}
}

func TestClearFinishedTasksIsScopedToUserAndPreservesPendingTasks(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := t.Context()
	if _, err := store.db.ExecContext(ctx, `INSERT INTO users(id, username, password_hash) VALUES (1, 'fixture1', 'fixture'), (2, 'fixture2', 'fixture')`); err != nil {
		t.Fatal(err)
	}
	for _, user := range []int64{1, 2} {
		for _, state := range []string{"queued", "running", "cancelling", "succeeded", "failed", "cancelled", "interrupted", "trial"} {
			id, err := store.EnqueueTask(ctx, user, "fixture", state, "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := store.db.ExecContext(ctx, `UPDATE background_tasks SET state = ? WHERE id = ?`, state, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	removed, err := store.ClearFinishedTasks(ctx, 1, true)
	if err != nil || removed != 1 {
		t.Fatalf("清除成功任务：%d，错误：%v", removed, err)
	}
	removed, err = store.ClearFinishedTasks(ctx, 1, false)
	if err != nil || removed != 2 {
		t.Fatalf("清空结果：%d，错误：%v", removed, err)
	}
	for user, want := range map[int64]int{1: 5, 2: 8} {
		var count int
		err := store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM background_tasks WHERE user_id = ?`, user).Scan(&count)
		if err != nil || count != want {
			t.Fatalf("用户 %d 的任务数：%d，错误：%v", user, count, err)
		}
	}
}
