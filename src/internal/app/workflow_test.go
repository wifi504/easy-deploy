package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/store"
)

func TestWorkflowObservationIsIndependentAndDeduplicated(t *testing.T) {
	a := testApp(t)
	var completed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/jobs") {
			fmt.Fprint(w, `{"jobs":[{"id":2,"name":"build","steps":[{"number":1,"name":"compile","status":"completed","conclusion":"success"}]}]}`)
			return
		}
		status := "queued"
		if completed.Load() {
			status = "success"
		}
		fmt.Fprintf(w, `{"workflow_runs":[{"id":1,"run_attempt":1,"name":"build","head_branch":"main","status":%q}]}`, status)
	}))
	defer server.Close()
	_ = a.Store.Put("connection", "conn", "", 0, model.Connection{ID: "conn", URL: server.URL, Revision: 1})
	_ = a.Store.Put("workflow", "subscription", "", 0, model.Workflow{ID: "subscription", ConnectionID: "conn", Owner: "team", Repository: "app", Enabled: true, Revision: 1})
	a.observeWorkflows(context.Background())
	a.observeWorkflows(context.Background())
	var before int
	_ = a.Store.DB.QueryRow("SELECT count(*) FROM logs WHERE scope='workflow'").Scan(&before)
	if before != 2 {
		t.Fatalf("run and step should be recorded once, got %d", before)
	}
	completed.Store(true)
	a.observeWorkflows(context.Background())
	a.observeWorkflows(context.Background())
	var after int
	_ = a.Store.DB.QueryRow("SELECT count(*) FROM logs WHERE scope='workflow'").Scan(&after)
	if after != 3 {
		t.Fatalf("terminal event duplicated: %d", after)
	}
	runs, _ := store.List[model.Run](a.Store, "run")
	if len(runs) != 0 {
		t.Fatal("workflow created deployment run")
	}
}
