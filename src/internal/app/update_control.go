package app

import (
	"crypto/subtle"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/store"
)

func (a *App) updateControl(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	token, err := os.ReadFile(filepath.Join(a.Store.Dir, "update-token"))
	if r.Method != "POST" || !localInterfaceIP(ip) || err != nil ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+strings.TrimSpace(string(token)))) != 1 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	command, _ := io.ReadAll(io.LimitReader(r.Body, 64))
	if string(command) == "resume" {
		a.maintenance = false
		a.updating = false
		send(w, 200, map[string]bool{"ok": true})
		return
	}
	if string(command) != "prepare" {
		send(w, 400, map[string]string{"error": "未知更新命令"})
		return
	}
	a.maintenance = true
	a.updating = true
	if len(a.active) != 0 || len(a.checking) != 0 {
		send(w, 409, map[string]string{"error": "仍有部署或检查，请等待结束再更新"})
		return
	}
	path := filepath.Join(a.Store.Dir, "backups", "before-update-"+store.ID()+".sqlite")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		a.maintenance = false
		a.updating = false
		send(w, 500, map[string]string{"error": err.Error()})
		return
	}
	if err := a.Store.Backup(path); err != nil {
		a.maintenance = false
		a.updating = false
		send(w, 500, map[string]string{"error": err.Error()})
		return
	}
	// Both versions must use schema 2. A future schema change must explicitly
	// extend the updater protocol before it may participate in automatic rollback.
	runs, _ := store.List[model.Run](a.Store, "run")
	for _, run := range runs {
		if run.Status == "running" {
			a.maintenance = false
			a.updating = false
			send(w, 409, map[string]string{"error": "运行状态尚未完成"})
			return
		}
	}
	send(w, 200, map[string]string{"backup": path})
}

func localInterfaceIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.Equal(ip) {
			return true
		}
	}
	return false
}
