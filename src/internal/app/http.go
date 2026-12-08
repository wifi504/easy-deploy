package app

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/store"
	"golang.org/x/crypto/bcrypt"
)

type apiError struct {
	Code    int
	Message string
}

func (e *apiError) Error() string {
	return e.Message
}
func fail(code int, msg string) error {
	return &apiError{code, msg}
}
func body(r *http.Request, v any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return fail(400, "请求格式错误: "+err.Error())
	}
	return nil
}
func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func hash(v string) string {
	b := sha256.Sum256([]byte(v))
	return hex.EncodeToString(b[:])
}
func (a *App) Handler(static http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", static)
	mux.HandleFunc("/api/internal/update", a.updateControl)
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		if err := a.api(w, r); err != nil {
			code := 500
			var e *apiError
			if errors.As(err, &e) {
				code = e.Code
			}
			if errors.Is(err, store.ErrNotFound) {
				code = 404
			}
			if errors.Is(err, store.ErrConflict) {
				code = 409
			}
			if code == 500 {
				a.Store.Log("system", "system", "", "error", "http", err.Error())
			}
			send(w, code, map[string]any{"error": err.Error()})
		}
	})
	return mux
}
func (a *App) api(w http.ResponseWriter, r *http.Request) error {
	p := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	if p == "auth/status" && r.Method == "GET" {
		var admin string
		initialized := a.Store.Get("auth", "admin", &admin) == nil
		send(w, 200, map[string]any{"initialized": initialized, "version": a.Version, "instance_id": a.Settings().InstanceID})
		return nil
	}
	if p == "auth/setup" && r.Method == "POST" {
		a.mu.Lock()
		defer a.mu.Unlock()
		var old string
		if a.Store.Get("auth", "admin", &old) == nil {
			return fail(409, "已经初始化")
		}
		var input struct {
			Password   string `json:"password"`
			ServerName string `json:"server_name"`
			Token      string `json:"token"`
		}
		if err := body(r, &input); err != nil {
			return err
		}
		if subtle.ConstantTimeCompare([]byte(input.Token), []byte(a.BootToken)) != 1 {
			return fail(403, "请输入终端显示的一次性初始化令牌")
		}
		if len(input.Password) < 10 || len(input.Password) > 72 {
			return fail(400, "密码长度需为 10–72 字节")
		}
		h, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if err = a.Store.Put("auth", "admin", "", 0, string(h)); err != nil {
			return err
		}
		s := a.Settings()
		if strings.TrimSpace(input.ServerName) != "" {
			s.ServerName = strings.TrimSpace(input.ServerName)
		}
		s.Revision++
		if err = a.Store.Put("settings", "main", "", s.Revision-1, s); err != nil {
			return err
		}
		return a.login(w, r, input.Password)
	}
	if p == "auth/login" && r.Method == "POST" {
		var input struct {
			Password string `json:"password"`
		}
		if err := body(r, &input); err != nil {
			return err
		}
		return a.login(w, r, input.Password)
	}
	cookie, err := r.Cookie("easy_deploy_session")
	if err != nil {
		return fail(401, "请先登录")
	}
	var csrf string
	var expires int64
	if err = a.Store.DB.QueryRow("SELECT csrf,expires FROM sessions WHERE hash=?", hash(cookie.Value)).Scan(&csrf, &expires); err != nil || expires < time.Now().Unix() {
		return fail(401, "会话已过期")
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		origin := r.Header.Get("Origin")
		if origin != "" {
			u, e := url.Parse(origin)
			if e != nil || u.Host != r.Host {
				return fail(403, "来源不匹配")
			}
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(csrf)) != 1 {
			return fail(403, "CSRF 校验失败")
		}
	}
	if p == "auth/me" {
		send(w, 200, map[string]any{"user": "admin", "csrf": csrf})
		return nil
	}
	if r.Method != "GET" && r.Method != "HEAD" && p != "auth/logout" {
		a.mu.Lock()
		updating := a.updating
		a.mu.Unlock()
		if updating {
			return fail(409, "程序正在更新，暂不接受配置变更")
		}
	}
	if p == "auth/logout" && r.Method == "POST" {
		_, err = a.Store.DB.Exec("DELETE FROM sessions WHERE hash=?", hash(cookie.Value))
		http.SetCookie(w, &http.Cookie{Name: "easy_deploy_session", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
		send(w, 200, map[string]bool{"ok": true})
		return err
	}
	if p == "events" && r.Method == "GET" {
		return a.events(w, r)
	}
	if p == "overview" && r.Method == "GET" {
		a.mu.Lock()
		defer a.mu.Unlock()
		cursor := a.Store.Cursor()
		projects, e := store.List[model.Project](a.Store, "project")
		if e != nil {
			return e
		}
		services, e := store.List[model.Service](a.Store, "service")
		if e != nil {
			return e
		}
		runs, e := store.List[model.Run](a.Store, "run")
		if e != nil {
			return e
		}
		active := []map[string]any{}
		okCount, badCount := 0, 0
		for _, run := range runs {
			if run.Status == "running" || run.Status == "queued" {
				active = append(active, map[string]any{
					"id": run.ID, "service_id": run.ServiceID, "name": run.Name,
					"version": run.Version, "trigger": run.Trigger, "status": run.Status,
					"phase": run.Phase, "created": run.Created, "started": run.Started,
				})
			}
			if run.Finished.After(time.Now().Add(-24 * time.Hour)) {
				if run.Status == "succeeded" {
					okCount++
				}
				if run.Status == "failed" {
					badCount++
				}
			}
		}
		observations, _ := store.List[map[string]any](a.Store, "workflow_run")
		work := []map[string]any{}
		for _, observation := range observations {
			if terminal(fmt.Sprint(observation["state"])) {
				continue
			}
			work = append(work, observation)
		}
		send(w, 200, map[string]any{"cursor": cursor, "projects": len(projects), "services": len(services), "active": active, "succeeded": okCount, "failed": badCount, "workflows": work, "settings": a.Settings(), "address": a.ActualAddress})
		return nil
	}
	if p == "settings" {
		if r.Method == "GET" {
			send(w, 200, a.Settings())
			return nil
		}
		if r.Method == "PUT" {
			var s model.Settings
			if err = body(r, &s); err != nil {
				return err
			}
			if s.Port < 1 || s.Port > 65535 || s.Concurrency < 1 || s.Concurrency > 64 || s.RetentionDays < 1 || s.RetentionDays > 36500 || strings.TrimSpace(s.ServerName) == "" || len(s.ServerName) > 100 || strings.ContainsAny(s.ServerName, "\r\n") {
				return fail(400, "检查服务器名、端口和并发数（1–64）")
			}
			if net.ParseIP(s.Host) == nil {
				return fail(400, "监听地址必须为 IP")
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.maintenance {
				return fail(409, "维护中")
			}
			old := a.Settings()
			s.InstanceID = old.InstanceID
			s.ServerName = strings.TrimSpace(s.ServerName)
			revision := s.Revision
			s.Revision++
			if err = a.Store.Put("settings", "main", "", revision, s); err != nil {
				return err
			}
			send(w, 200, s)
			return nil
		}
	}
	if p == "settings/nginx-test" && r.Method == "POST" {
		var input struct {
			Command []string `json:"command"`
		}
		if err = body(r, &input); err != nil {
			return err
		}
		a.reloadMu.Lock()
		defer a.reloadMu.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		result, e := a.Runner.Run(ctx, input.Command, nil, "", nil)
		a.Store.Log("system", "system", "", "info", "nginx-test", result.Output)
		send(w, 200, map[string]any{"result": result, "ok": e == nil})
		return nil
	}
	if p == "logs" && r.Method == "GET" {
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		owner := r.URL.Query().Get("owner")
		if owner == "" {
			owner = "system"
		}
		logs, e := a.Store.FilteredLogs(owner, r.URL.Query().Get("run"), before, r.URL.Query().Get("level"), r.URL.Query().Get("phase"))
		if e != nil {
			return e
		}
		send(w, 200, logs)
		return nil
	}
	parts := strings.Split(strings.Trim(p, "/"), "/")
	kind := parts[0]
	id := ""
	action := ""
	if len(parts) > 1 {
		id = parts[1]
	}
	if len(parts) > 2 {
		action = parts[2]
	}
	switch kind {
	case "projects":
		return a.projects(w, r, id)
	case "services":
		return a.services(w, r, id, action)
	case "connections":
		return a.connections(w, r, id, action)
	case "deployment-runs":
		runs, e := store.List[model.Run](a.Store, "run")
		if e != nil {
			return e
		}
		if action != "" {
			return fail(404, "操作已移除")
		}
		if r.Method != "GET" {
			return fail(405, "不支持该方法")
		}
		out := []model.Run{}
		for _, run := range runs {
			if id != "" && run.ID != id {
				continue
			}
			if s := r.URL.Query().Get("service_id"); s != "" && run.ServiceID != s {
				continue
			}
			out = append(out, publicRun(run))
		}
		if id != "" {
			if len(out) == 0 {
				return store.ErrNotFound
			}
			send(w, 200, out[0])
		} else {
			send(w, 200, out)
		}
		return nil
	case "workflows":
		return a.workflows(w, r, id)
	case "docker":
		return a.dockerAPI(w, r, id, action)
	case "system":
		return a.systemAPI(w, r, id)
	}
	return fail(404, "接口不存在")
}
func publicService(v model.Service) model.Service {
	v.Variables = append([]model.Variable(nil), v.Variables...)
	for _, variable := range v.Variables {
		if !variable.Secret || variable.Value == "" {
			continue
		}
		mask := func(value string) string {
			return strings.ReplaceAll(value, variable.Value, "[REDACTED]")
		}
		v.Target = mask(v.Target)
		v.StaticHealthURL = mask(v.StaticHealthURL)
	}
	for i := range v.Variables {
		if v.Variables[i].Secret {
			v.Variables[i].HasValue = v.Variables[i].Value != ""
			v.Variables[i].Value = ""
		}
	}
	return v
}
func publicRun(r model.Run) model.Run {
	r.Config = publicService(r.Config)
	if r.OriginalConfig != nil {
		original := publicService(*r.OriginalConfig)
		r.OriginalConfig = &original
	}
	r.Connection.Token = ""
	return r
}
