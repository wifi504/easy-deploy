package app

import (
	"context"
	"os"
	"path/filepath"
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
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return firewall.NewManager(dir, 0).Finish(ctx, id, false, true, func(auditID int64, detail string) error {
		store, err := auth.Open(dir)
		if err != nil {
			return err
		}
		defer store.Close()
		return store.FinishHostAudit(ctx, auditID, detail)
	})
}

func rollbackFirewall(manager *firewall.Manager, store *auth.Store, id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return manager.Finish(ctx, id, false, true, func(auditID int64, detail string) error {
		return store.FinishHostAudit(ctx, auditID, detail)
	})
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
