package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wifi504/easy-deploy/internal/artifact"
	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/platform"
	"github.com/wifi504/easy-deploy/internal/store"
)

type App struct {
	Store         *store.Store
	Gitea         *artifact.Client
	Runner        platform.Runner
	Version       string
	ActualAddress string
	BootToken     string
	mu            sync.Mutex
	active        map[string]context.CancelFunc
	resources     map[string]bool
	checking      map[string]bool
	maintenance   bool
	updating      bool
	ctx           context.Context
	wg            sync.WaitGroup
	reloadMu      sync.Mutex

	loginMu       sync.Mutex
	loginFailures map[string]time.Time
	background    map[string]bool
}

func New(s *store.Store, version string) (*App, error) {
	a := &App{
		Store:         s,
		Gitea:         artifact.New(),
		Runner:        platform.OSRunner{},
		Version:       version,
		active:        map[string]context.CancelFunc{},
		resources:     map[string]bool{},
		checking:      map[string]bool{},
		background:    map[string]bool{},
		loginFailures: map[string]time.Time{},
		BootToken:     store.ID(),
	}
	var settings model.Settings
	if err := s.Get("settings", "main", &settings); errors.Is(err, store.ErrNotFound) {
		host, _ := os.Hostname()
		settings = model.Settings{ServerName: host, InstanceID: store.ID(), Host: "127.0.0.1", Port: 5200, Concurrency: 1, RetentionDays: 30, Revision: 1}
		if err = s.Put("settings", "main", "", 0, settings); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	runs, err := store.List[model.Run](s, "run")
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		if r.Status == "running" {
			r.Status = "failed"
			r.Error = "进程退出前任务未完成；本次记为失败，不自动重放"
			r.Finished = time.Now().UTC()
			if err = s.Upsert("run", r.ID, r.ServiceID, r); err != nil {
				return nil, err
			}

		}
	}
	s.Cleanup()
	return a, nil
}
func (a *App) Settings() model.Settings {
	var s model.Settings
	_ = a.Store.Get("settings", "main", &s)
	return s
}
func (a *App) Start(ctx context.Context) {
	a.ctx = ctx
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		workflowTick := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				a.schedule(ctx)
				workflowTick++
				a.backgroundJob("workflows", func() {
					a.observeWorkflows(ctx)
				})
				if workflowTick%3600 == 0 {
					a.retain()
				}
			}
		}
	}()
}

func (a *App) backgroundJob(name string, fn func()) {
	a.mu.Lock()
	if a.background[name] {
		a.mu.Unlock()
		return
	}
	a.background[name] = true
	a.wg.Add(1)
	a.mu.Unlock()
	go func() {
		defer a.wg.Done()
		defer func() {
			a.mu.Lock()
			delete(a.background, name)
			a.mu.Unlock()
		}()
		fn()
	}()
}
func (a *App) Close() {
	a.mu.Lock()
	for _, cancel := range a.active {
		cancel()
	}
	a.mu.Unlock()
	a.wg.Wait()
}
func (a *App) log(r *model.Run, level, msg string) {
	secrets := []string{r.Connection.Token}
	for _, v := range r.Config.Variables {
		if v.Secret {
			secrets = append(secrets, v.Value)
		}
	}
	for _, s := range secrets {
		if s != "" {
			msg = strings.ReplaceAll(msg, s, "[REDACTED]")
		}
	}
	a.Store.Log("service", r.ServiceID, r.ID, level, r.Phase, msg)
}
func (a *App) phase(r *model.Run, phase, msg string) error {
	r.Phase = phase
	if err := a.Store.Upsert("run", r.ID, r.ServiceID, *r); err != nil {
		return err
	}
	a.log(r, "info", msg)
	return nil
}
func (a *App) enqueue(v model.Service, conn model.Connection, version, digest, trigger string) (model.Run, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.maintenance {
		return model.Run{}, errors.New("系统维护中，暂不接受部署")
	}
	var current model.Service
	if err := a.Store.Get("service", v.ID, &current); err != nil {
		return model.Run{}, err
	}
	if current.NeedsAttention {
		return model.Run{}, errors.New("服务有待核对的现场，暂不能部署")
	}
	if trigger == "automatic" && (!current.Automatic || current.Revision != v.Revision) {
		return model.Run{}, errors.New("自动配置已改变")
	}
	if err := a.validateRunResources(v); err != nil {
		return model.Run{}, err
	}
	if v.PackageType != "generic" {
		return model.Run{}, errors.New("容器部署已移除，仅支持 generic 静态制品部署")
	}
	settings := a.Settings()
	r := model.Run{
		ID: store.ID(), ServiceID: v.ID, ProjectID: v.ProjectID,
		Name: v.Name, Version: version, Digest: digest,
		Trigger: trigger, Status: "queued", Created: time.Now().UTC(),
		ServerName: settings.ServerName, InstanceID: settings.InstanceID,
		Config: v, Connection: conn, Reload: settings.NginxReload,
		Previous: v.Current,
	}
	original := v
	r.OriginalConfig = &original
	if trigger == "automatic" {
		ok, err := a.Store.Reserve(v, version, r.ID)
		if err != nil {
			return r, err
		}
		if !ok {
			return r, errors.New("该版本已自动尝试或正在排队")
		}
	} else {
		runs, _ := store.List[model.Run](a.Store, "run")
		for _, q := range runs {
			if q.ServiceID == v.ID && q.Trigger == "automatic" && q.Status == "queued" {
				q.Status = "skipped"
				q.Finished = time.Now().UTC()
				_ = a.Store.Upsert("run", q.ID, q.ServiceID, q)
				a.Store.ReleaseReservation(q.ID)
			}
		}
	}
	if err := a.Store.Put("run", r.ID, v.ID, 0, r); err != nil {
		a.Store.ReleaseReservation(r.ID)
		return r, err
	}
	return r, nil
}
func resource(v model.Service) string {
	if effective, err := expandService(v); err == nil {
		v = effective
	}
	if target, err := canonicalPath(v.Target); err == nil {
		v.Target = target
	}
	return "path:" + filepath.Clean(v.Target)
}
func (a *App) schedule(ctx context.Context) {
	a.mu.Lock()
	if a.maintenance {
		a.mu.Unlock()
		return
	}
	services, _ := store.List[model.Service](a.Store, "service")
	now := time.Now().UTC()
	for _, v := range services {
		if v.PackageType == "generic" && v.Automatic && !v.NeedsAttention && !a.checking[v.ID] && !a.activeService(v.ID) {
			if v.NextCheck.IsZero() {
				v.NextCheck = now.Add(time.Duration(v.Interval) * time.Second)
				_ = a.Store.Upsert("service", v.ID, v.ProjectID, v)
				continue
			}
			if now.Before(v.NextCheck) {
				continue
			}
			a.checking[v.ID] = true
			a.wg.Add(1)
			go func(v model.Service) {
				defer a.wg.Done()
				a.check(ctx, v)
			}(v)
		}
	}
	runs, _ := store.List[model.Run](a.Store, "run")
	limit := a.Settings().Concurrency
	for _, r := range runs {
		if len(a.active) >= limit {
			break
		}
		if r.Status != "queued" || now.Before(r.RetryAt) || a.activeService(r.ServiceID) || a.resources[resource(r.Config)] {
			continue
		}
		var live model.Service
		if a.Store.Get("service", r.ServiceID, &live) != nil {
			continue
		}
		if r.Config.PackageType != "generic" || r.Trigger == "automatic" && !live.Automatic {
			r.Status = "skipped"
			r.Finished = now
			_ = a.Store.Upsert("run", r.ID, r.ServiceID, r)
			a.Store.ReleaseReservation(r.ID)
			continue
		}
		if live.NeedsAttention {
			continue
		}
		// Another queued deployment may have completed since this run was accepted.
		// Configuration stays frozen, but cleanup must use the actual current backend.
		r.Previous = live.Current
		r.Status = "running"
		r.Started = now
		if a.Store.Upsert("run", r.ID, r.ServiceID, r) != nil {
			continue
		}
		runCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		a.active[r.ID] = cancel
		a.resources[resource(r.Config)] = true
		a.wg.Add(1)
		go func(r model.Run) {
			defer a.wg.Done()
			defer cancel()
			a.execute(runCtx, r)
			a.mu.Lock()
			delete(a.active, r.ID)
			delete(a.resources, resource(r.Config))
			a.mu.Unlock()
		}(r)
	}
	a.mu.Unlock()
}
func (a *App) activeService(id string) bool {
	runs, _ := store.List[model.Run](a.Store, "run")
	for _, r := range runs {
		if r.ServiceID == id && r.Status == "running" {
			return true
		}
	}
	return false
}
func (a *App) check(ctx context.Context, v model.Service) {
	var conn model.Connection
	err := a.Store.Get("connection", v.ConnectionID, &conn)
	version := ""
	if err == nil {
		version, err = a.Gitea.Candidate(ctx, conn, v)
	}
	if err == nil {
		if a.Store.Seen(v, version) {
			err = nil
		} else {
			_, err = a.enqueue(v, conn, version, "", "automatic")
		}
		if err != nil && strings.Contains(err.Error(), "已自动尝试") {
			err = nil
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.checking, v.ID)
	var live model.Service
	if a.Store.Get("service", v.ID, &live) != nil {
		return
	}
	live.LastCheck = time.Now().UTC()
	live.NextCheck = live.LastCheck.Add(time.Duration(live.Interval) * time.Second)
	previousError := live.CheckError
	live.CheckError = ""
	if err != nil {
		live.CheckError = err.Error()
		if artifact.Temporary(err) {
			live.NextCheck = live.LastCheck.Add(time.Duration(max(live.Interval, 30)) * time.Second)
		} else if previousError != err.Error() {
			a.Store.Log("service", v.ID, "", "error", "checking", err.Error())
		}
	}
	_ = a.Store.Upsert("service", live.ID, live.ProjectID, live)
}
func (a *App) retain() {
	settings := a.Settings()
	if settings.RetentionDays > 0 {
		cut := time.Now().Add(-time.Duration(settings.RetentionDays) * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
		runs, err := store.List[model.Run](a.Store, "run")
		if err != nil {
			return
		}
		// Keep active runs intact, regardless of how long they have been running.
		protected := make(map[string]bool)
		for _, run := range runs {
			if run.Status == "queued" || run.Status == "running" || run.Status == "failed" || run.NeedsAttention {
				protected[run.ID] = true
			}
		}
		rows, err := a.Store.DB.Query("SELECT DISTINCT run FROM logs WHERE at<?", cut)
		if err != nil {
			return
		}
		var expired []string
		for rows.Next() {
			var runID string
			if rows.Scan(&runID) == nil && !protected[runID] {
				expired = append(expired, runID)
			}
		}
		rows.Close()
		for _, runID := range expired {
			_, _ = a.Store.DB.Exec("DELETE FROM logs WHERE at<? AND run=?", cut, runID)
		}
		_, _ = a.Store.DB.Exec("DELETE FROM events WHERE at<? AND id < (SELECT COALESCE(MAX(id),0)-5000 FROM events)", cut)
		_, _ = a.Store.DB.Exec("DELETE FROM sessions WHERE expires<?", time.Now().Unix())
	}
	a.Store.Cleanup()
}
