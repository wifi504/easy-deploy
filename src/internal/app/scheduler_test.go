package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/platform"
)

type waitingRunner struct{}

func (waitingRunner) Run(ctx context.Context, _, _ []string, _ string, _ io.Reader) (platform.Result, error) {
	<-ctx.Done()
	return platform.Result{ExitCode: -1}, ctx.Err()
}

func TestSchedulerLimitsConcurrencyAndRefreshesPreviousSnapshot(t *testing.T) {
	a := testApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	a.Runner = waitingRunner{}
	settings := a.Settings()
	settings.Concurrency = 2
	settings.NginxReload = []string{"reload"}
	if err := a.Store.Upsert("settings", "main", "", settings); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"one", "two", "three"} {
		service := model.Service{
			ID: id, PackageType: "generic", Target: filepath.Join(t.TempDir(), "site"), File: "site.zip",
			Current: &model.Snapshot{Version: "latest-" + id},
		}
		if err := a.Store.Put("service", id, "project", 0, service); err != nil {
			t.Fatal(err)
		}
		run := model.Run{
			ID: id, ServiceID: id, Status: "queued", Trigger: "manual", Config: service,
			Digest: "sha256:fixed", Connection: model.Connection{URL: server.URL},
			Reload: settings.NginxReload, Previous: &model.Snapshot{Version: "stale-" + id},
		}
		if err := a.Store.Put("run", id, id, 0, run); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		a.Close()
	})
	a.schedule(ctx)
	a.mu.Lock()
	active := len(a.active)
	a.mu.Unlock()
	if active != 2 {
		t.Fatalf("expected two active deployments, got %d", active)
	}
	var first, last model.Run
	_ = a.Store.Get("run", "one", &first)
	_ = a.Store.Get("run", "three", &last)
	if first.Previous.Version != "latest-one" || last.Status != "queued" {
		t.Fatalf("queue used an obsolete snapshot or ignored concurrency: %+v %+v", first, last)
	}
	settings.Concurrency = 1
	_ = a.Store.Upsert("settings", "main", "", settings)
	a.schedule(ctx)
	a.mu.Lock()
	active = len(a.active)
	a.mu.Unlock()
	if active != 2 {
		t.Fatal("reducing concurrency interrupted active deployments")
	}
}
