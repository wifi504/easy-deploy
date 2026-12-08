package app

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"

	"github.com/wifi504/easy-deploy/internal/store"
)

func (a *App) systemAPI(w http.ResponseWriter, r *http.Request, action string) error {
	switch action {
	case "status":
		if r.Method != "GET" {
			return fail(405, "请使用 GET")
		}
		a.mu.Lock()
		maintenance, active := a.maintenance, len(a.active)
		a.mu.Unlock()
		var pendingCleanup int
		_ = a.Store.DB.QueryRow("SELECT COUNT(*) FROM cleanup").Scan(&pendingCleanup)
		var databaseBytes int64
		if info, err := os.Stat(filepath.Join(a.Store.Dir, "easy-deploy.db")); err == nil {
			databaseBytes = info.Size()
		}
		send(w, 200, map[string]any{
			"version": a.Version, "address": a.ActualAddress,
			"maintenance": maintenance, "active": active,
			"pending_cleanup": pendingCleanup,
			"database_bytes":  databaseBytes,
		})
		return nil
	case "reset-identity":
		return a.resetIdentity(w, r)
	case "backup-download":
		if r.Method != "GET" {
			return fail(405, "请使用 GET")
		}
		file := r.URL.Query().Get("file")
		if !regexp.MustCompile(`^backup-[a-f0-9]{32}\.zip$`).MatchString(file) {
			return fail(400, "备份文件名无效")
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, filepath.Join(a.Store.Dir, "backups", file))
		return nil
	case "backup":
		if r.Method != "POST" {
			return fail(405, "请用 POST")
		}
		path := filepath.Join(a.Store.Dir, "backups", "backup-"+store.ID()+".zip")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := a.Store.ExportBackup(path); err != nil {
			return err
		}
		a.Store.Log("system", "system", "", "info", "backup", "一致性备份包已保存，包含 secrets.key，请妥善保管")
		send(w, 200, map[string]string{"file": filepath.Base(path)})
		return nil
	case "maintenance":
		if r.Method != "POST" {
			return fail(405, "请用 POST")
		}
		var input struct {
			Enabled bool `json:"enabled"`
		}
		if err := body(r, &input); err != nil {
			return err
		}
		a.mu.Lock()
		a.maintenance = input.Enabled
		count := len(a.active)
		a.mu.Unlock()
		send(w, 200, map[string]any{"maintenance": input.Enabled, "active": count})
		return nil
	}
	return fail(404, "系统操作不存在")
}
