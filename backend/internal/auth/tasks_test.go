package auth

import (
	"errors"
	"testing"
	"time"
)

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
	task, err := store.ClaimTask(ctx, false)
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
	if task, err := store.ClaimTask(ctx, false); err != nil || task == nil || task.ID != image {
		t.Fatalf("领取 Docker 任务：%+v，%v", task, err)
	}
	if task, err := store.ClaimTask(ctx, true); err != nil || task == nil || task.ID != trialID {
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
