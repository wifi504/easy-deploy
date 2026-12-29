package server

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
)

const terminalSourceHeader = "X-Easy-Deploy-Terminal-Source"
const terminalDataEnv = "EASY_DEPLOY_TERMINAL_DATA_DIR"
const terminalScopePrefix = "easy-deploy-terminal-"

type terminalRegistration struct {
	ID     string
	Name   string `json:",omitempty"`
	Owner  auth.User
	Source string
	Boot   string
	PID    int
}

func newTerminalManager(store *auth.Store) *terminalManager {
	return &terminalManager{store: store, root: terminalRoot(store.DataDir()), sessions: make(map[string]*terminalSession)}
}

func validTerminalID(id string) bool {
	if len(id) != 26 {
		return false
	}
	for _, char := range id {
		if (char < 'A' || char > 'Z') && (char < '2' || char > '7') {
			return false
		}
	}
	return true
}

func terminalRoot(dataDir string) string {
	return filepath.Join(dataDir, "terminal-sessions")
}

func terminalScope(id string) string {
	return terminalScopePrefix + id + ".scope"
}

func terminalSocket(dataDir, id string) string {
	return filepath.Join(terminalRoot(dataDir), id, "control.sock")
}

func terminalBoot() (string, error) {
	data, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(data)), err
}

func loadTerminalRegistration(dataDir, id string) (terminalRegistration, error) {
	var record terminalRegistration
	if !validTerminalID(id) {
		return record, errors.New("终端会话标识无效")
	}
	data, err := os.ReadFile(filepath.Join(terminalRoot(dataDir), id, "worker.json"))
	if err != nil {
		return record, err
	}
	if err := json.Unmarshal(data, &record); err != nil || record.ID != id || record.Owner.ID <= 0 {
		return record, errors.New("终端会话登记无效")
	}
	return record, nil
}

func terminalCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	return command.CombinedOutput()
}

func CheckTerminalSupport() error {
	for _, command := range []string{"systemd-run", "systemctl", "runuser"} {
		if _, err := exec.LookPath(command); err != nil {
			return fmt.Errorf("终端功能需要 %s", command)
		}
	}
	if _, err := processScope(os.Getpid()); err != nil {
		return err
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return fmt.Errorf("终端功能需要正在运行的 systemd：%w", err)
	}
	return nil
}

func RunTerminalWorker(id string) error {
	dataDir := os.Getenv(terminalDataEnv)
	if os.Geteuid() != 0 || !filepath.IsAbs(dataDir) {
		return errors.New("终端进程需要 root 及绝对数据目录")
	}
	record, err := loadTerminalRegistration(dataDir, id)
	if err != nil {
		return err
	}
	boot, err := terminalBoot()
	if err != nil || record.Boot != boot {
		return errors.New("终端会话登记与本次系统启动不符")
	}
	if scope, err := processScope(os.Getpid()); err != nil || scope != "/system.slice/"+terminalScope(id) {
		return errors.New("终端进程必须在独立的 systemd scope 中运行")
	}
	record.PID = os.Getpid()
	registration, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := writeTerminalFile(filepath.Join(terminalRoot(dataDir), id, "worker.json"), registration); err != nil {
		return err
	}
	store, err := auth.Open(dataDir)
	if err != nil {
		return err
	}
	defer store.Close()

	manager := newTerminalManager(store)
	finished := make(chan struct{})
	var stopping sync.Once
	manager.onEnd = func(s *terminalSession) {
		stopping.Do(func() {
			go func() {
				select {
				case <-s.processDone:
				case <-time.After(3 * time.Second):
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if _, err := terminalCommand(ctx, "systemctl", "--no-block", "stop", terminalScope(id)); err != nil {
					logging.AppServer.Error("停止终端 scope 失败：%v", err)
				}
				close(finished)
			}()
		})
	}
	if _, err := manager.startShell(id, record.Name, record.Owner, record.Source); err != nil {
		_ = writeTerminalFile(filepath.Join(terminalRoot(dataDir), id, "startup-error"), []byte(err.Error()))
		return err
	}
	path := terminalSocket(dataDir, id)
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	router := gin.New()
	registerTerminal(router.Group("/api/v1"), manager)
	router.GET("/worker", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"id": id, "owner": record.Owner.ID, "protocol": 1})
	})
	router.DELETE("/worker", func(c *gin.Context) {
		manager.mu.Lock()
		defer manager.mu.Unlock()
		if session := manager.sessions[id]; session != nil {
			manager.endLocked(session, "卸载结束会话")
		}
		c.Status(http.StatusNoContent)
	})
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.TLS = &tls.ConnectionState{}
		r.RemoteAddr = r.Header.Get(terminalSourceHeader)
		router.ServeHTTP(w, r)
	})}
	go func() {
		<-finished
		_ = server.Close()
	}()
	err = server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func terminalTransport(dataDir, id string) *http.Transport {
	dialer := net.Dialer{Timeout: time.Second}
	return &http.Transport{
		IdleConnTimeout: 15 * time.Second,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", terminalSocket(dataDir, id))
		},
	}
}

func terminalWorkerRunning(ctx context.Context, dataDir string, record terminalRegistration) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://terminal/worker", nil)
	if err != nil {
		return false
	}
	transport := terminalTransport(dataDir, record.ID)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var state struct {
		ID       string
		Owner    int64
		Protocol int
	}
	return res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&state) == nil &&
		state.ID == record.ID && state.Owner == record.Owner.ID && state.Protocol == 1
}

func terminalRecords(dataDir string) ([]terminalRegistration, error) {
	entries, err := os.ReadDir(terminalRoot(dataDir))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	result := make([]terminalRegistration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && validTerminalID(entry.Name()) {
			if record, err := loadTerminalRegistration(dataDir, entry.Name()); err == nil {
				result = append(result, record)
			}
		}
	}
	return result, nil
}

func readTerminalSummary(dataDir string, record terminalRegistration) (terminalSummary, error) {
	var summary terminalSummary
	data, err := os.ReadFile(filepath.Join(terminalRoot(dataDir), record.ID, "session.json"))
	if err != nil {
		return summary, err
	}
	err = json.Unmarshal(data, &summary)
	if err != nil || summary.ID != record.ID || summary.Owner != record.Owner.ID {
		return terminalSummary{}, errors.New("终端会话元数据无效")
	}
	return summary, nil
}

func terminalActiveScopes(ctx context.Context) (map[string]bool, error) {
	data, err := terminalCommand(ctx, "systemctl", "list-units", "--type=scope", "--state=active,activating,deactivating", "--plain", "--no-legend", "--no-pager", terminalScopePrefix+"*.scope")
	if err != nil {
		return nil, fmt.Errorf("无法读取终端 scope：%w", err)
	}
	result := make(map[string]bool)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 {
			result[fields[0]] = true
		}
	}
	return result, nil
}

func stopTerminalScope(ctx context.Context, id string) error {
	if !validTerminalID(id) {
		return errors.New("终端 scope 标识无效")
	}
	unit := terminalScope(id)
	if active, err := terminalActiveScopes(ctx); err != nil {
		return err
	} else if active[unit] {
		if output, err := terminalCommand(ctx, "systemctl", "stop", unit); err != nil {
			return fmt.Errorf("停止 %s 失败：%w %s", unit, err, strings.TrimSpace(string(output)))
		}
	}
	active, err := terminalActiveScopes(ctx)
	if err != nil {
		return err
	}
	if active[unit] {
		return fmt.Errorf("%s 停止后仍有进程", unit)
	}
	if data, err := os.ReadFile(filepath.Join("/sys/fs/cgroup/system.slice", unit, "cgroup.events")); err == nil {
		if strings.Contains(string(data), "populated 1") {
			return fmt.Errorf("%s 的 cgroup 仍有进程", unit)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func terminalWorkerProxy(dataDir, id string) http.Handler {
	transport := terminalTransport(dataDir, id)
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(request *httputil.ProxyRequest) {
			request.Out.URL.Scheme = "http"
			request.Out.URL.Host = "terminal"
			request.Out.Host = request.In.Host
			request.Out.Header.Set(terminalSourceHeader, request.In.RemoteAddr)
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			logging.AppServer.Error("连接终端进程失败：%v", err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"无法连接终端进程"}`))
		},
	}
}

func terminalPanelHandler(dataDir string) http.Handler {
	return terminalPanelHandlerWithExecutable(dataDir, os.Executable)
}

func reconcileTerminalWorkers(dataDir string) {
	boot, err := terminalBoot()
	if err != nil {
		return
	}
	records, err := terminalRecords(dataDir)
	if err != nil {
		return
	}
	for _, record := range records {
		if record.Boot != boot {
			_ = os.RemoveAll(filepath.Join(terminalRoot(dataDir), record.ID))
			continue
		}
		if record.PID <= 1 {
			continue
		}
		scope, err := processScope(record.PID)
		if os.IsNotExist(err) || (err == nil && scope != "/system.slice/"+terminalScope(record.ID)) {
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			if err := stopTerminalScope(ctx, record.ID); err != nil {
				logging.AppServer.Error("清理已退出终端进程的 scope 失败：%v", err)
			}
			cancel()
		}
	}
}

func terminalPanelHandlerWithExecutable(dataDir string, resolveExecutable func() (string, error)) http.Handler {
	reconcileTerminalWorkers(dataDir)
	var launch sync.Mutex
	var connections sync.Mutex
	active := make(map[string]int)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, ok := r.Context().Value(terminalActorKey{}).(*auth.User)
		if !ok {
			http.Error(w, "无法读取面板身份", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		switch {
		case r.URL.Path == "/api/v1/terminal/sessions" && r.Method == http.MethodGet:
			launch.Lock()
			defer launch.Unlock()
			reconcileTerminalWorkers(dataDir)
			records, err := terminalRecords(dataDir)
			if err != nil {
				writeTerminalJSON(w, http.StatusServiceUnavailable, gin.H{"error": err.Error()})
				return
			}
			sessions := make([]terminalSummary, 0)
			for _, record := range records {
				if summary, err := readTerminalSummary(dataDir, record); err == nil && record.Owner.ID == actor.ID {
					summary.Running = terminalWorkerRunning(r.Context(), dataDir, record)
					sessions = append(sessions, summary)
				}
			}
			slices.SortFunc(sessions, func(a, b terminalSummary) int { return a.CreatedAt.Compare(b.CreatedAt) })
			writeTerminalJSON(w, http.StatusOK, sessions)
		case r.URL.Path == "/api/v1/terminal/sessions" && r.Method == http.MethodPost:
			launch.Lock()
			defer launch.Unlock()
			summary, err := launchTerminalWorker(dataDir, *actor, terminalSource(r), resolveExecutable)
			if err != nil {
				writeTerminalJSON(w, http.StatusServiceUnavailable, gin.H{"error": err.Error()})
				return
			}
			writeTerminalJSON(w, http.StatusCreated, summary)
		default:
			if r.Method == http.MethodPatch || r.Method == http.MethodDelete {
				launch.Lock()
				defer launch.Unlock()
			}
			id := r.URL.Query().Get("id")
			if suffix, ok := strings.CutPrefix(r.URL.Path, "/api/v1/terminal/sessions/"); ok {
				id, _, _ = strings.Cut(suffix, "/")
			}
			record, err := loadTerminalRegistration(dataDir, id)
			if err != nil || record.Owner.ID != actor.ID {
				http.NotFound(w, r)
				return
			}
			if r.URL.Path != "/api/v1/terminal/socket" && !terminalWorkerRunning(r.Context(), dataDir, record) {
				serveStoppedTerminal(w, r, dataDir, record)
				return
			}
			if r.URL.Path == "/api/v1/terminal/socket" {
				// 在面板侧拦截占用中的自动接入，保留更新前已经运行的 Worker。
				connections.Lock()
				occupied := active[id] != 0 && r.URL.Query().Get("takeover") != "1"
				if !occupied {
					active[id]++
				}
				connections.Unlock()
				if occupied {
					upgrader := websocket.Upgrader{CheckOrigin: terminalOriginAllowed, HandshakeTimeout: 5 * time.Second}
					conn, err := upgrader.Upgrade(w, r, nil)
					if err == nil {
						(&terminalLink{conn: conn}).close(terminalCloseOccupied, errTerminalOccupied.Error())
					}
					return
				}
				defer func() {
					connections.Lock()
					active[id]--
					if active[id] == 0 {
						delete(active, id)
					}
					connections.Unlock()
				}()
			}
			terminalWorkerProxy(dataDir, record.ID).ServeHTTP(w, r)
		}
	})
}

type terminalActorKey struct{}

func serveStoppedTerminal(w http.ResponseWriter, r *http.Request, dataDir string, record terminalRegistration) {
	dir := filepath.Join(terminalRoot(dataDir), record.ID)
	base := "/api/v1/terminal/sessions/" + record.ID
	switch {
	case r.URL.Path == base+"/history" && r.Method == http.MethodGet:
		history, err := openTerminalHistory(dir)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		status, response := terminalHistoryResponse(history, r.URL.Query())
		if response == nil {
			w.WriteHeader(status)
			return
		}
		writeTerminalJSON(w, status, response)
	case r.URL.Path == base && r.Method == http.MethodDelete:
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if err := stopTerminalScope(ctx, record.ID); err != nil {
			writeTerminalJSON(w, http.StatusServiceUnavailable, gin.H{"error": err.Error()})
			return
		}
		if err := os.RemoveAll(dir); err != nil {
			writeTerminalJSON(w, http.StatusServiceUnavailable, gin.H{"error": "无法删除终端历史"})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case r.URL.Path == base && r.Method == http.MethodPatch:
		summary, err := readTerminalSummary(dataDir, record)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		name, err := readTerminalName(w, r)
		if err != nil {
			writeTerminalJSON(w, http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		summary.Name, summary.Running = name, false
		data, err := json.Marshal(summary)
		if err != nil || writeTerminalFile(filepath.Join(dir, "session.json"), data) != nil {
			writeTerminalJSON(w, http.StatusServiceUnavailable, gin.H{"error": "无法保存会话名称"})
			return
		}
		writeTerminalJSON(w, http.StatusOK, summary)
	default:
		http.NotFound(w, r)
	}
}

func TerminalInstallerCommand(action, dataDir string, output io.Writer) error {
	if os.Geteuid() != 0 || !filepath.IsAbs(dataDir) {
		return errors.New("终端清理需要 root 及绝对数据目录")
	}
	records, err := terminalRecords(dataDir)
	if err != nil {
		return err
	}
	if len(records) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	scopes, err := terminalActiveScopes(ctx)
	if err != nil {
		return err
	}
	for _, record := range records {
		active := scopes[terminalScope(record.ID)]
		if action == "terminal-list" {
			if active {
				summary, _ := readTerminalSummary(dataDir, record)
				name := summary.Name
				if name == "" {
					name = record.ID
				}
				name = strings.Join(strings.Fields(name), " ")
				owner := strings.Join(strings.Fields(record.Owner.Username), " ")
				_, _ = fmt.Fprintf(output, "%s (%s)\n", name, owner)
			}
			continue
		}
		if active {
			transport := terminalTransport(dataDir, record.ID)
			client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
			req, _ := http.NewRequestWithContext(ctx, http.MethodDelete, "http://terminal/worker", nil)
			if response, err := client.Do(req); err == nil {
				_ = response.Body.Close()
				// 让 runuser 完成 PAM 关闭，再处理未退出的子进程。
				if response.StatusCode == http.StatusNoContent {
					until := time.Now().Add(4 * time.Second)
					for time.Now().Before(until) {
						running, err := terminalActiveScopes(ctx)
						if err != nil || !running[terminalScope(record.ID)] {
							break
						}
						time.Sleep(100 * time.Millisecond)
					}
				}
			}
			transport.CloseIdleConnections()
		}
		if err := stopTerminalScope(ctx, record.ID); err != nil {
			return err
		}
		if err := os.RemoveAll(filepath.Join(terminalRoot(dataDir), record.ID)); err != nil {
			return err
		}
	}
	return nil
}

func writeTerminalJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func launchTerminalWorker(dataDir string, actor auth.User, source string, resolveExecutable func() (string, error)) (terminalSummary, error) {
	if err := CheckTerminalSupport(); err != nil {
		return terminalSummary{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	scopes, err := terminalActiveScopes(ctx)
	if err != nil {
		return terminalSummary{}, err
	}
	records, err := terminalRecords(dataDir)
	if err != nil {
		return terminalSummary{}, err
	}
	active, owned := 0, 0
	names := make(map[string]bool)
	for _, record := range records {
		if scopes[terminalScope(record.ID)] {
			active++
			if record.Owner.ID == actor.ID {
				owned++
			}
		}
		if record.Owner.ID == actor.ID {
			if summary, err := readTerminalSummary(dataDir, record); err == nil {
				names[summary.Name] = true
			}
		}
	}
	if err := checkTerminalSessionLimits(active, owned); err != nil {
		return terminalSummary{}, err
	}
	boot, err := terminalBoot()
	if err != nil {
		return terminalSummary{}, err
	}
	binary, err := resolveExecutable()
	if err != nil {
		return terminalSummary{}, err
	}
	record := terminalRegistration{ID: rand.Text(), Name: nextTerminalName(names), Owner: actor, Source: source, Boot: boot}
	root := terminalRoot(dataDir)
	if err := os.MkdirAll(root, 0700); err != nil {
		return terminalSummary{}, err
	}
	if stat, err := os.Lstat(root); err != nil || !stat.IsDir() {
		return terminalSummary{}, errors.New("终端会话目录无效")
	}
	if err := os.Chmod(root, 0700); err != nil {
		return terminalSummary{}, err
	}
	dir := filepath.Join(root, record.ID)
	if err := os.Mkdir(dir, 0700); err != nil {
		return terminalSummary{}, err
	}
	created := false
	defer func() {
		if !created {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cleanupCancel()
			if err := stopTerminalScope(cleanupCtx, record.ID); err == nil {
				_ = os.RemoveAll(dir)
			}
		}
	}()
	data, err := json.Marshal(record)
	if err != nil {
		return terminalSummary{}, err
	}
	if err := writeTerminalFile(filepath.Join(dir, "worker.json"), data); err != nil {
		return terminalSummary{}, err
	}
	command := exec.Command("systemd-run", "--quiet", "--collect", "--scope", "--slice=system.slice", "--unit="+terminalScope(record.ID),
		"--property=TimeoutStopSec=5s", "--", binary, "terminal-worker", record.ID)
	command.Env = append(command.Environ(), terminalDataEnv+"="+dataDir)
	command.Stderr = os.Stderr
	if err := command.Start(); err != nil {
		return terminalSummary{}, err
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	tick := time.NewTicker(70 * time.Millisecond)
	defer tick.Stop()
	for {
		if terminalWorkerRunning(ctx, dataDir, record) {
			summary, err := readTerminalSummary(dataDir, record)
			if err == nil {
				created = true
				return summary, nil
			}
		}
		select {
		case <-ctx.Done():
			_ = command.Process.Kill()
			return terminalSummary{}, errors.New("启动终端进程超时")
		case <-done:
			if detail, err := os.ReadFile(filepath.Join(dir, "startup-error")); err == nil && len(detail) != 0 {
				return terminalSummary{}, errors.New(string(detail))
			}
			return terminalSummary{}, errors.New("终端进程启动失败，请检查 systemd 和 PAM 是否支持终端 scope")
		case <-tick.C:
		}
	}
}
