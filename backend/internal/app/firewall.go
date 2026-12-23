package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/firewall"
)

func RollbackFirewall(id string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".easy-deploy")
	store, err := auth.Open(dir)
	if err != nil {
		return err
	}
	defer store.Close()
	return rollbackFirewall(firewall.NewManager(dir, 0), store, id)
}

func rollbackFirewall(manager *firewall.Manager, store *auth.Store, id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var outcome, message string
	err := manager.Finish(ctx, id, false, true, func(auditID int64, detail string) error {
		if strings.HasSuffix(detail, "（已确认）") {
			outcome, message = "succeeded", "已确认保留防火墙配置"
		} else if strings.HasSuffix(detail, "（已超时回退）") {
			outcome, message = "cancelled", "已超时回退防火墙配置"
		}
		return store.FinishHostAudit(ctx, auditID, detail)
	})
	if err != nil || outcome == "" {
		return err
	}
	return store.ResolveTrialTask(ctx, "firewall-trial:"+id, outcome, message)
}

func RestoreFirewall() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return firewall.NewManager(filepath.Join(home, ".easy-deploy"), 0).RestoreProfile(ctx)
}
