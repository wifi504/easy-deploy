package app

import (
	"context"
	"net/http"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/store"
)

func (a *App) resetIdentity(w http.ResponseWriter, r *http.Request) error {
	if r.Method != "POST" {
		return fail(405, "请使用 POST")
	}
	var input struct {
		Confirmed bool `json:"confirmed"`
	}
	if err := body(r, &input); err != nil {
		return err
	}
	if !input.Confirmed {
		return fail(400, "需要确认克隆实例的身份重置")
	}
	if err := a.ResetIdentity(r.Context()); err != nil {
		return err
	}
	send(w, 200, a.Settings())
	return nil
}

// ResetIdentity also supports the offline CLI, before a cloned instance starts
// any schedulers or workflow observers.
func (a *App) ResetIdentity(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.active) > 0 || len(a.checking) > 0 || len(a.background) > 0 {
		return fail(409, "仍有后台操作，请稍后重试")
	}
	services, err := store.List[model.Service](a.Store, "service")
	if err != nil {
		return err
	}
	workflows, err := store.List[model.Workflow](a.Store, "workflow")
	if err != nil {
		return err
	}
	runs, err := store.List[model.Run](a.Store, "run")
	if err != nil {
		return err
	}
	settings := a.Settings()
	settings.InstanceID = store.ID()
	settings.Revision++
	tx, err := a.Store.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	update := func(kind, id string, revision int, value any) error {
		sealed, err := a.Store.Seal(value)
		if err != nil {
			return err
		}
		if revision > 0 {
			_, err = tx.Exec("UPDATE objects SET body=?,revision=? WHERE kind=? AND id=?", sealed, revision, kind, id)
		} else {
			_, err = tx.Exec("UPDATE objects SET body=? WHERE kind=? AND id=?", sealed, kind, id)
		}
		return err
	}
	sealedSettings, err := a.Store.Seal(settings)
	if err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE objects SET revision=?,body=? WHERE kind='settings' AND id='main'", settings.Revision, sealedSettings); err != nil {
		return err
	}
	for _, service := range services {
		service.Automatic = false
		service.NeedsAttention = false
		service.Current = nil
		service.Revision++
		if err := update("service", service.ID, service.Revision, service); err != nil {
			return err
		}
	}
	for _, workflow := range workflows {
		workflow.Enabled = false
		workflow.Baseline = false
		workflow.LastError = ""
		workflow.NextCheck = time.Time{}
		workflow.Revision++
		if err := update("workflow", workflow.ID, workflow.Revision, workflow); err != nil {
			return err
		}
	}
	for _, run := range runs {
		if run.Status == "queued" {
			run.Status = "skipped"
			run.Finished = time.Now().UTC()
			run.Error = "实例身份已重置，旧队列不在新实例重放"
			if err := update("run", run.ID, 0, run); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec("DELETE FROM attempts; DELETE FROM objects WHERE kind IN ('workflow_run','workflow_step','workflow_job','workflow_diagnostic')"); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO events(type,entity,at) VALUES('settings','main',?)", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	a.Store.Cleanup()
	a.Store.Log("system", "system", "", "warn", "identity", "新实例身份已生成；自动部署、工作流订阅已关闭，旧队列不会重放，请核对服务后启用")
	return nil
}
