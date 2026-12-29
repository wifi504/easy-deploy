package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
)

const (
	terminalCloseUnavailable = 4004
	terminalCloseOccupied    = 4009
	terminalUserLimit        = 16
	terminalInstanceLimit    = 64
)

type terminalManager struct {
	store    *auth.Store
	mu       sync.Mutex
	sessions map[string]*terminalSession
	root     string
	onEnd    func(*terminalSession)
}

type terminalSession struct {
	id          string
	actor       auth.User
	source      string
	file        *os.File
	cmd         *exec.Cmd
	link        *terminalLink
	createdAt   time.Time
	entered     bool
	history     *terminalHistory
	processDone chan struct{}
	name        string
}

type terminalLink struct {
	conn       *websocket.Conn
	output     chan terminalOutput
	exitReason string
	token      string
}

type terminalOutput struct {
	data []byte
	end  terminalHistoryPosition
}

func registerTerminal(api *gin.RouterGroup, manager *terminalManager) {
	group := api.Group("/terminal", requirePanelUser(manager.store))
	group.GET("/socket", manager.connect)
	group.GET("/sessions/:id/history", func(c *gin.Context) {
		actor := c.MustGet("panelUser").(*auth.User)
		manager.mu.Lock()
		session := manager.sessions[c.Param("id")]
		manager.mu.Unlock()
		if session == nil || session.actor.ID != actor.ID {
			c.Status(http.StatusNotFound)
			return
		}
		status, response := terminalHistoryResponse(session.history, c.Request.URL.Query())
		if response == nil {
			c.Status(status)
			return
		}
		c.JSON(status, response)
	})
	group.PATCH("/sessions/:id", func(c *gin.Context) {
		actor := c.MustGet("panelUser").(*auth.User)
		name, err := readTerminalName(c.Writer, c.Request)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		manager.mu.Lock()
		defer manager.mu.Unlock()
		session := manager.sessions[c.Param("id")]
		if session == nil || session.actor.ID != actor.ID {
			c.Status(http.StatusNotFound)
			return
		}
		old := session.name
		session.name = name
		if err := session.save(); err != nil {
			session.name = old
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "无法保存会话名称"})
			return
		}
		c.JSON(http.StatusOK, session.summary())
	})
	group.DELETE("/sessions/:id", func(c *gin.Context) {
		actor := c.MustGet("panelUser").(*auth.User)
		manager.mu.Lock()
		defer manager.mu.Unlock()
		session := manager.sessions[c.Param("id")]
		if session == nil || session.actor.ID != actor.ID {
			c.Status(http.StatusNotFound)
			return
		}
		manager.endLocked(session, "用户关闭")
		c.Status(http.StatusNoContent)
	})
}

type terminalSummary struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	Name      string    `json:"name"`
	Running   bool      `json:"running"`
	Owner     int64     `json:"owner"`
}

func readTerminalName(w http.ResponseWriter, r *http.Request) (string, error) {
	var input struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil {
		return "", errors.New("会话名称无效")
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || utf8.RuneCountInString(name) > 32 {
		return "", errors.New("会话名称需为 1 到 32 个字符")
	}
	return name, nil
}

func (s *terminalSession) summary() terminalSummary {
	return terminalSummary{ID: s.id, CreatedAt: s.createdAt, Name: s.name, Running: s.cmd != nil, Owner: s.actor.ID}
}

func terminalOriginAllowed(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) != 1 {
		return false
	}
	origin, err := url.Parse(origins[0])
	return err == nil && origin.Scheme == "https" && strings.EqualFold(origin.Host, r.Host) &&
		origin.User == nil && origin.Path == "" && origin.RawQuery == "" && origin.Fragment == ""
}

func terminalSource(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

var errTerminalOccupied = errors.New("终端已在另一个页面接入")

func (m *terminalManager) connect(c *gin.Context) {
	if !terminalOriginAllowed(c.Request) {
		c.JSON(http.StatusForbidden, gin.H{"error": "终端仅允许同源连接"})
		return
	}
	if os.Geteuid() != 0 {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "终端需要以 root 运行面板服务"})
		return
	}
	upgrader := websocket.Upgrader{CheckOrigin: terminalOriginAllowed, HandshakeTimeout: 5 * time.Second}
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	token, _ := c.Cookie(sessionCookie)
	link := &terminalLink{
		conn: conn, output: make(chan terminalOutput, 32), token: token,
	}
	session, history, err := m.attach(c.Query("id"), terminalSource(c.Request), link, c.Query("takeover") == "1")
	if err != nil {
		code := terminalCloseUnavailable
		if errors.Is(err, errTerminalOccupied) {
			code = terminalCloseOccupied
		}
		link.close(code, err.Error())
		return
	}
	defer m.detach(session, link)
	done := make(chan struct{})
	defer close(done)
	go m.watchLogin(session, link, done)
	go link.writeOutput(history)

	conn.SetReadLimit(64 << 10)
	_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(30 * time.Second)) })
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil || !m.attached(session, link) {
			return
		}
		switch kind {
		case websocket.BinaryMessage:
			if _, err := session.file.Write(data); err != nil {
				return
			}
		case websocket.TextMessage:
			var size struct {
				Cols uint16 `json:"cols"`
				Rows uint16 `json:"rows"`
			}
			if json.Unmarshal(data, &size) != nil || size.Cols < 2 || size.Cols > 1000 || size.Rows < 2 || size.Rows > 500 {
				link.close(websocket.ClosePolicyViolation, "终端尺寸无效")
				return
			}
			if err := pty.Setsize(session.file, &pty.Winsize{Cols: size.Cols, Rows: size.Rows}); err != nil {
				return
			}
		}
	}
}

type terminalReady struct {
	Type          string                   `json:"type"`
	HistoryBefore int64                    `json:"historyBefore"`
	HistoryGaps   bool                     `json:"historyGaps"`
	HistoryEnd    *terminalHistoryPosition `json:"historyEnd,omitempty"`
}

func (l *terminalLink) writeOutput(history terminalHistoryPage) {
	defer l.conn.Close()
	write := func(kind int, data []byte) error {
		if err := l.conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
			return err
		}
		return l.conn.WriteMessage(kind, data)
	}
	// 回放期间前端禁止发送输入，避免把历史查询的应答交给当前 Shell。
	if len(history.Data) > 0 && write(websocket.BinaryMessage, append(history.Prefix, history.Data...)) != nil {
		return
	}
	readyMessage := terminalReady{Type: "ready", HistoryBefore: history.Before, HistoryGaps: history.Gaps, HistoryEnd: history.End}
	ready, err := json.Marshal(readyMessage)
	if err != nil || write(websocket.TextMessage, ready) != nil {
		return
	}
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case data, ok := <-l.output:
			if !ok {
				if l.exitReason != "" {
					l.close(websocket.CloseNormalClosure, l.exitReason)
				}
				return
			}
			marker, err := json.Marshal(struct {
				Type string                  `json:"type"`
				End  terminalHistoryPosition `json:"end"`
			}{Type: "output-position", End: data.end})
			if err != nil || write(websocket.TextMessage, marker) != nil {
				return
			}
			if write(websocket.BinaryMessage, data.data) != nil {
				return
			}
		case <-tick.C:
			if write(websocket.PingMessage, nil) != nil {
				return
			}
		}
	}
}

func (l *terminalLink) close(code int, reason string) {
	_ = l.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason), time.Now().Add(time.Second))
	_ = l.conn.Close()
}

func (m *terminalManager) attach(id, source string, link *terminalLink, takeover bool) (*terminalSession, terminalHistoryPage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	actor, err := m.store.CurrentUser(ctx, link.token)
	s := m.sessions[id]
	if err != nil || actor == nil || s == nil || s.cmd == nil || s.actor.ID != actor.ID {
		return nil, terminalHistoryPage{}, errors.New("终端会话不可用")
	}
	history := s.history.page(0)
	if s.link != nil && !takeover {
		return nil, terminalHistoryPage{}, errTerminalOccupied
	}
	if s.entered {
		if err := m.audit(ctx, s, source, "terminal-reconnect", "接回终端"); err != nil {
			return nil, terminalHistoryPage{}, errors.New("无法记录终端审计")
		}
	} else {
		s.entered = true
	}
	if s.link != nil {
		old := s.link
		// 先发送关闭原因，再让旧连接退出，避免客户端误判为网络中断。
		old.close(terminalCloseOccupied, errTerminalOccupied.Error())
		close(old.output)
	}
	s.link = link
	s.source = source
	return s, history, nil
}

func checkTerminalSessionLimits(active, owned int) error {
	if owned >= terminalUserLimit {
		return fmt.Errorf("当前用户的终端会话已达到 %d 个上限", terminalUserLimit)
	}
	if active >= terminalInstanceLimit {
		return fmt.Errorf("面板的终端会话已达到全局 %d 个上限", terminalInstanceLimit)
	}
	return nil
}

func nextTerminalName(names map[string]bool) string {
	for number := 1; ; number++ {
		name := fmt.Sprintf("终端 %d", number)
		if !names[name] {
			return name
		}
	}
}

func (m *terminalManager) startShell(id, name string, actor auth.User, source string) (*terminalSession, error) {
	if name == "" {
		name = "终端 " + id[:6]
	}
	runuser, err := exec.LookPath("runuser")
	if err != nil {
		return nil, errors.New("终端需要 util-linux 提供的 runuser")
	}
	// 在专用 PTY 中启动本机登录会话，runuser 负责打开和关闭 PAM 会话。
	cmd := exec.Command(runuser, "--login", "root")
	cmd.Env = append(cmd.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor", "XDG_SESSION_CLASS=none")
	file, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: 80, Rows: 24})
	if err != nil {
		logging.AppServer.Error("启动终端失败：%v", err)
		return nil, errors.New("无法启动系统终端")
	}
	if err := verifyTerminalShellScope(cmd, id); err != nil {
		stopTerminalProcess(cmd, file)
		_ = cmd.Wait()
		return nil, err
	}
	path := filepath.Join(m.root, id)
	err = os.MkdirAll(path, 0700)
	s := &terminalSession{id: id, actor: actor, source: source, file: file, cmd: cmd, createdAt: time.Now(), name: name, processDone: make(chan struct{})}
	s.history = &terminalHistory{dir: path, next: 1, oldest: 1, limit: terminalHistoryLimit}
	if err == nil {
		err = s.save()
	}
	if err != nil {
		stopTerminalProcess(cmd, file)
		go func() { _ = cmd.Wait() }()
		_ = os.RemoveAll(path)
		return nil, errors.New("无法创建终端输出目录")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := m.audit(ctx, s, source, "terminal-open", "开启终端"); err != nil {
		stopTerminalProcess(cmd, file)
		go func() { _ = cmd.Wait() }()
		_ = os.RemoveAll(path)
		return nil, errors.New("无法记录终端审计")
	}
	m.sessions[s.id] = s
	s.history.append(terminalMOTD())
	go m.readOutput(s)
	go func() {
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for range tick.C {
			m.mu.Lock()
			active := m.sessions[s.id] == s && s.cmd != nil
			m.mu.Unlock()
			if !active {
				return
			}
			s.history.flush()
		}
	}()
	go func() {
		err := cmd.Wait()
		close(s.processDone)
		// Shell 退出时，后台进程可能仍持有从端，给输出读取留出短暂的收尾时间。
		time.Sleep(250 * time.Millisecond)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.sessions[s.id] != s {
			return
		}
		_ = file.Close()
		if err == nil || (cmd.ProcessState != nil && cmd.ProcessState.ExitCode() > 0 && cmd.ProcessState.ExitCode() < 126) {
			m.endLocked(s, "Shell 已退出")
			return
		}
		s.history.flush()
		s.cmd = nil
		if s.link != nil {
			s.link.exitReason = "终端进程异常退出"
			m.detachLocked(s)
		}
		_ = s.save()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = m.audit(ctx, s, s.source, "terminal-close", "终端进程异常退出")
		if m.onEnd != nil {
			m.onEnd(s)
		}
	}()
	return s, nil
}

func terminalMOTD() []byte {
	for _, path := range []string{"/run/motd.dynamic", "/etc/motd"} {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(file, 16<<10))
		_ = file.Close()
		if err == nil && len(data) != 0 {
			// 欢迎信息直接写入终端，未经过 PTY 的换行转换。
			data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
			data = bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
			return append(data, '\r', '\n')
		}
	}
	return nil
}

func (m *terminalManager) readOutput(s *terminalSession) {
	buffer := make([]byte, 8192)
	for {
		n, err := s.file.Read(buffer)
		if n > 0 {
			m.mu.Lock()
			if m.sessions[s.id] != s {
				m.mu.Unlock()
				break
			}
			end := s.history.append(buffer[:n])
			if link := s.link; link != nil {
				select {
				case link.output <- terminalOutput{data: bytes.Clone(buffer[:n]), end: end}:
				default:
					m.detachLocked(s)
					_ = link.conn.Close()
				}
			}
			m.mu.Unlock()
		}
		if err != nil {
			break
		}
	}

}

func (m *terminalManager) attached(s *terminalSession, link *terminalLink) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[s.id] == s && s.link == link
}

func (m *terminalManager) detach(s *terminalSession, link *terminalLink) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.link == link {
		m.detachLocked(s)
	}
}

func (m *terminalManager) detachLocked(s *terminalSession) {
	close(s.link.output)
	s.link = nil
}

func (m *terminalManager) watchLogin(s *terminalSession, link *terminalLink, done <-chan struct{}) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			user, err := m.store.CurrentUser(ctx, link.token)
			cancel()
			if err != nil || user == nil {
				m.detach(s, link)
				link.close(websocket.CloseNormalClosure, "面板登录失效")
				return
			}
		}
	}
}

func (m *terminalManager) endLocked(s *terminalSession, reason string) {
	delete(m.sessions, s.id)
	if s.cmd != nil && reason != "Shell 已退出" {
		stopTerminalProcess(s.cmd, s.file)
	}
	s.history.mu.Lock()
	if err := os.RemoveAll(s.history.dir); err != nil {
		logging.AppServer.Error("删除终端历史失败：%v", err)
	}
	s.history.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = m.audit(ctx, s, s.source, "terminal-close", reason)
	if link := s.link; link != nil {
		link.exitReason = reason
		m.detachLocked(s)
	}
	if m.onEnd != nil {
		m.onEnd(s)
	}
}

func (m *terminalManager) audit(ctx context.Context, s *terminalSession, source, action, reason string) error {
	err := m.store.RecordHostAudit(ctx, s.actor, auth.AuditTerminal, s.id, action, fmt.Sprintf("来源 IP %s，%s", source, reason))
	if err != nil {
		logging.AppServer.Error("记录终端审计失败：%v", err)
	}
	return err
}
