package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/internal/artifact"
	"github.com/wifi504/easy-deploy/internal/model"
)

func (a *App) execute(ctx context.Context, r model.Run) {
	var err error
	prepared := false
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("执行异常: %v", p)
		}
		if err != nil && (!r.Committed || r.NeedsAttention) {
			if r.Trigger == "automatic" && !prepared && ctx.Err() == nil && artifact.Temporary(err) {
				r.Status = "queued"
				r.Phase = "waiting_network"
				r.Error = "网络暂不可达，稍后静默重试"
				r.RetryAt = time.Now().UTC().Add(30 * time.Second)
				a.log(&r, "warn", r.Error)
				_ = a.Store.Upsert("run", r.ID, r.ServiceID, r)
				return
			}
			if r.Trigger == "automatic" {
				_ = a.Store.Attempt(r.ID)
			}
			r.Status = "failed"
			r.Error = redact(r, err.Error())
			a.log(&r, "error", err.Error())
		}
		if r.Committed && !r.NeedsAttention {
			r.Status = "succeeded"
		}
		r.Finished = time.Now().UTC()
		_ = a.Store.Upsert("run", r.ID, r.ServiceID, r)
	}()
	if err = a.phase(&r, "preflight", "校验部署配置"); err != nil {
		return
	}
	r.Config, err = expandService(r.Config)
	if err != nil {
		return
	}
	if r.Config.PackageType == "generic" && len(r.Reload) == 0 {
		err = errors.New("请先在系统设置配置 Nginx reload 命令")
		return
	}
	if err = a.phase(&r, "preparing", "准备制品"); err != nil {
		return
	}
	if r.Config.PackageType != "generic" {
		err = errors.New("不支持容器部署")
		return
	}
	err = a.static(ctx, &r, &prepared)
}

func redact(r model.Run, message string) string {
	secrets := []string{r.Connection.Token}
	for _, variable := range r.Config.Variables {
		if variable.Secret {
			secrets = append(secrets, variable.Value)
		}
	}
	for _, secret := range secrets {
		if secret != "" {
			message = strings.ReplaceAll(message, secret, "[REDACTED]")
		}
	}
	return message
}
func (a *App) commit(r *model.Run, snap model.Snapshot) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	var live model.Service
	if err := a.Store.Get("service", r.ServiceID, &live); err != nil {
		return err
	}
	live.Current = &snap
	if err := a.Store.Upsert("service", live.ID, live.ProjectID, live); err != nil {
		r.NeedsAttention = true
		live.NeedsAttention = true
		_ = a.Store.Upsert("service", live.ID, live.ProjectID, live)
		return err
	}
	r.Committed = true
	return a.Store.Upsert("run", r.ID, r.ServiceID, *r)
}
func (a *App) block(r *model.Run) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var v model.Service
	if a.Store.Get("service", r.ServiceID, &v) == nil {
		v.NeedsAttention = true
		_ = a.Store.Upsert("service", v.ID, v.ProjectID, v)
	}
}
