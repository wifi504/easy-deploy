package app

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/platform"
	"github.com/wifi504/easy-deploy/internal/store"
)

type reloadRunner struct {
	calls     int
	failFirst bool
}

func (f *reloadRunner) Run(_ context.Context, _ []string, _ []string, _ string, _ io.Reader) (platform.Result, error) {
	f.calls++
	if f.failFirst && f.calls == 1 {
		return platform.Result{ExitCode: 1, Output: "reload failed"}, errors.New("reload failed")
	}
	return platform.Result{Output: "reloaded"}, nil
}

func TestStaticPublishAndReloadFailureRestoration(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "reload failure"}[fail], func(t *testing.T) {
			a := testApp(t)
			runner := &reloadRunner{failFirst: fail}
			a.Runner = runner
			var archive bytes.Buffer
			writer := zip.NewWriter(&archive)
			entry, _ := writer.Create("index.html")
			_, _ = entry.Write([]byte("new site"))
			_ = writer.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path[len(r.URL.Path)-6:] == "/files" {
					_, _ = w.Write([]byte(`[{"name":"dist.zip"}]`))
					return
				}
				_, _ = w.Write(archive.Bytes())
			}))
			defer server.Close()
			target := filepath.Join(t.TempDir(), "web")
			_ = os.Mkdir(target, 0755)
			_ = os.WriteFile(filepath.Join(target, "index.html"), []byte("old site"), 0644)
			service := model.Service{ID: store.ID(), ProjectID: "project", Name: "web", PackageType: "generic", Owner: "team", Package: "web", File: "dist.zip", Target: target, Revision: 1}
			_ = a.Store.Put("service", service.ID, service.ProjectID, 0, service)
			run := model.Run{ID: store.ID(), ServiceID: service.ID, Config: service, Connection: model.Connection{URL: server.URL}, Version: "v1", Trigger: "manual", Reload: []string{"nginx", "-s", "reload"}}
			a.execute(context.Background(), run)
			var saved model.Run
			_ = a.Store.Get("run", run.ID, &saved)
			content, _ := os.ReadFile(filepath.Join(target, "index.html"))
			if fail {
				if saved.Status != "failed" || string(content) != "old site" || runner.calls != 2 {
					t.Fatalf("restoration failed: %s %q reloads=%d", saved.Status, content, runner.calls)
				}
			} else if saved.Status != "succeeded" || string(content) != "new site" {
				t.Fatalf("publish failed: %s %q %s", saved.Status, content, saved.Error)
			}
		})
	}
}
