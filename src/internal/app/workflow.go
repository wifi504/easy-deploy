package app

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/store"
)

func (a *App) workflows(w http.ResponseWriter, r *http.Request, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Method == "GET" {
		list, err := store.List[model.Workflow](a.Store, "workflow")
		if err != nil {
			return err
		}
		send(w, 200, list)
		return nil
	}
	if r.Method == "DELETE" {
		if a.background["workflows"] {
			return fail(409, "正在同步工作流，请稍后重试删除")
		}
		tx, err := a.Store.DB.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.Exec("DELETE FROM objects WHERE (kind='workflow' AND id=?) OR (kind IN ('workflow_run','workflow_step','workflow_job','workflow_diagnostic') AND parent=?)", id, id); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM logs WHERE owner=?", id); err != nil {
			return err
		}
		err = tx.Commit()
		send(w, 200, map[string]bool{"ok": true})
		return err
	}
	if r.Method != "POST" && r.Method != "PUT" {
		return fail(405, "保存工作流订阅需要 POST 或 PUT")
	}
	var v model.Workflow
	if err := body(r, &v); err != nil {
		return err
	}
	if v.Name == "" || !validName.MatchString(v.Repository) || !validName.MatchString(v.Owner) {
		return fail(400, "工作流订阅字段不完整")
	}
	var connection model.Connection
	if a.Store.Get("connection", v.ConnectionID, &connection) != nil {
		return fail(400, "请选择有效的 Gitea 连接")
	}
	rev := v.Revision
	if id == "" {
		id = store.ID()
		rev = 0
	} else {
		var old model.Workflow
		if a.Store.Get("workflow", id, &old) == nil {
			v.Baseline = old.Baseline
			v.NextCheck = old.NextCheck
		}
	}
	v.ID = id
	v.Revision = rev + 1
	if v.Interval < 5 {
		v.Interval = 10
	}
	if v.Interval > 86400 {
		return fail(400, "工作流检查周期不能超过 86400 秒")
	}
	if err := a.Store.Put("workflow", id, "", rev, v); err != nil {
		return err
	}
	send(w, 200, v)
	return nil
}
func terminal(status string) bool {
	switch status {
	case "success", "failure", "cancelled", "skipped", "completed", "neutral", "timed_out", "action_required":
		return true
	}
	return false
}
func (a *App) observeWorkflows(ctx context.Context) {
	list, _ := store.List[model.Workflow](a.Store, "workflow")
	for _, w := range list {
		if !w.Enabled || time.Now().Before(w.NextCheck) {
			continue
		}
		var conn model.Connection
		if a.Store.Get("connection", w.ConnectionID, &conn) != nil {
			continue
		}
		runs, err := a.workflowRuns(ctx, conn, w)
		if err != nil {
			a.saveWorkflowObservation(w, false, err)
			continue
		}
		for _, run := range runs {
			branch, _ := run["head_branch"].(string)
			if w.Branch != "" && branch != w.Branch {
				continue
			}
			workflow := fmt.Sprint(run["workflow_id"])
			if w.Workflow != "" && w.Workflow != workflow && w.Workflow != fmt.Sprint(run["name"]) {
				continue
			}
			runID := fmt.Sprint(run["id"])
			attempt := fmt.Sprint(run["run_attempt"])
			if attempt == "<nil>" {
				attempt = "1"
			}
			key := w.ID + ":" + runID + ":" + attempt
			var old map[string]any
			exists := a.Store.Get("workflow_run", key, &old) == nil
			serverName := a.Settings().ServerName
			if exists {
				if original, ok := old["server_name"].(string); ok && original != "" {
					serverName = original
				}
			}
			status := fmt.Sprint(run["status"])
			conclusion := fmt.Sprint(run["conclusion"])
			if conclusion != "<nil>" && conclusion != "" {
				status = conclusion
			}
			if !w.Baseline && terminal(status) {
				run["state"] = status
				_ = a.Store.Upsert("workflow_run", key, w.ID, run)
				continue
			}
			changed := !exists || old["state"] != status
			if changed {
				run["state"] = status
				run["subscription_id"] = w.ID
				run["connection_name"] = conn.Name
				run["repository"] = w.Owner + "/" + w.Repository
				run["server_name"] = serverName
				run["instance_id"] = a.Settings().InstanceID
				_ = a.Store.Upsert("workflow_run", key, w.ID, run)
				a.Store.Log("workflow", w.ID, "", "info", "run", fmt.Sprintf("%s/%s · %s #%s：%s", w.Owner, w.Repository, run["name"], runID, status))
			}
			if !terminal(status) || changed {
				a.observeJobs(ctx, w, conn, key, runID)
			}
		}
		a.saveWorkflowObservation(w, true, nil)
	}
}

func (a *App) workflowRuns(ctx context.Context, connection model.Connection, workflow model.Workflow) ([]map[string]any, error) {
	var runs []map[string]any
	for page := 1; page <= 100; page++ {
		path := fmt.Sprintf("/api/v1/repos/%s/%s/actions/runs?limit=50&page=%d", artifactSeg(workflow.Owner), artifactSeg(workflow.Repository), page)
		var data struct {
			Runs []map[string]any `json:"workflow_runs"`
		}
		if err := a.Gitea.Get(ctx, connection, path, &data); err != nil {
			return nil, err
		}
		runs = append(runs, data.Runs...)
		if len(data.Runs) < 50 {
			return runs, nil
		}
		// Existing terminal history cannot acquire new steps. Subsequent polls only
		// need pages down to the oldest run that has not finished yet.
		if workflow.Baseline && a.workflowPageSettled(workflow.ID, data.Runs) && a.workflowActiveRunsIncluded(workflow.ID, runs) {
			return runs, nil
		}
	}
	return nil, fmt.Errorf("工作流历史超过单次 5000 条检查上限，请缩小订阅范围")
}

func (a *App) workflowActiveRunsIncluded(subscription string, fetched []map[string]any) bool {
	observed, err := store.List[map[string]any](a.Store, "workflow_run")
	if err != nil {
		return false
	}
	seen := make(map[string]bool, len(fetched))
	for _, run := range fetched {
		seen[fmt.Sprint(run["id"])] = true
	}
	for _, run := range observed {
		if run["subscription_id"] == subscription && !terminal(fmt.Sprint(run["state"])) && !seen[fmt.Sprint(run["id"])] {
			return false
		}
	}
	return true
}

func (a *App) workflowPageSettled(subscription string, runs []map[string]any) bool {
	for _, run := range runs {
		attempt := fmt.Sprint(run["run_attempt"])
		if attempt == "<nil>" {
			attempt = "1"
		}
		key := subscription + ":" + fmt.Sprint(run["id"]) + ":" + attempt
		var previous map[string]any
		if a.Store.Get("workflow_run", key, &previous) != nil || !terminal(fmt.Sprint(previous["state"])) {
			return false
		}
	}
	return true
}

func (a *App) saveWorkflowObservation(observed model.Workflow, baseline bool, observationError error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var current model.Workflow
	if a.Store.Get("workflow", observed.ID, &current) != nil || current.Revision != observed.Revision {
		return
	}
	current.Baseline = current.Baseline || baseline
	current.LastError = ""
	if current.Interval > 0 {
		current.NextCheck = time.Now().Add(time.Duration(current.Interval) * time.Second)
	}
	if observationError != nil {
		current.LastError = observationError.Error()
		current.NextCheck = time.Now().Add(time.Duration(max(30, current.Interval)) * time.Second)
	}
	_ = a.Store.Upsert("workflow", current.ID, "", current)
}
func artifactSeg(v string) string {
	return url.PathEscape(v)
}
func (a *App) observeJobs(ctx context.Context, w model.Workflow, conn model.Connection, key, run string) {
	jobs, err := a.workflowJobs(ctx, w, conn, run)
	if err != nil {
		var previous string
		if a.Store.Get("workflow_diagnostic", w.ID, &previous) != nil || previous != err.Error() {
			a.Store.Log("workflow", w.ID, "", "warn", "jobs", "无法读取 job/step，继续观察运行状态："+err.Error())
			_ = a.Store.Upsert("workflow_diagnostic", w.ID, w.ID, err.Error())
		}
		return
	}
	source := a.Settings().ServerName
	var observation map[string]any
	if a.Store.Get("workflow_run", key, &observation) == nil {
		if original, ok := observation["server_name"].(string); ok && original != "" {
			source = original
		}
	}
	for _, job := range jobs {
		steps, _ := job["steps"].([]any)
		if len(steps) == 0 {
			jobKey := key + ":job:" + fmt.Sprint(job["id"])
			state := fmt.Sprint(job["status"]) + ":" + fmt.Sprint(job["conclusion"])
			var previous string
			if a.Store.Get("workflow_job", jobKey, &previous) != nil || previous != state {
				_ = a.Store.Upsert("workflow_job", jobKey, w.ID, state)
				a.Store.Log("workflow", w.ID, "", "info", "job", "来源："+source+" · Job "+fmt.Sprint(job["name"])+"："+state)
			}
		}
		for _, raw := range steps {
			step, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			state := fmt.Sprint(step["status"]) + ":" + fmt.Sprint(step["conclusion"])
			stepKey := key + ":" + fmt.Sprint(job["id"]) + ":" + fmt.Sprint(step["number"])
			var previous string
			if a.Store.Get("workflow_step", stepKey, &previous) == nil && previous == state {
				continue
			}
			_ = a.Store.Upsert("workflow_step", stepKey, w.ID, state)
			a.Store.Log("workflow", w.ID, "", "info", "step", "来源："+source+" · "+fmt.Sprint(job["name"])+" / "+fmt.Sprint(step["name"])+"："+state)
		}
	}
}

func (a *App) workflowJobs(ctx context.Context, workflow model.Workflow, connection model.Connection, run string) ([]map[string]any, error) {
	var jobs []map[string]any
	for page := 1; page <= 20; page++ {
		path := fmt.Sprintf("/api/v1/repos/%s/%s/actions/runs/%s/jobs?limit=50&page=%d", artifactSeg(workflow.Owner), artifactSeg(workflow.Repository), artifactSeg(run), page)
		var response struct {
			Jobs []map[string]any `json:"jobs"`
		}
		if err := a.Gitea.Get(ctx, connection, path, &response); err != nil {
			return nil, err
		}
		jobs = append(jobs, response.Jobs...)
		if len(response.Jobs) < 50 {
			return jobs, nil
		}
	}
	return nil, fmt.Errorf("单个工作流的 Job 超过 1000 条检查上限")
}
