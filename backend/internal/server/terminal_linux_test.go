package server

import (
	"bytes"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"golang.org/x/sys/unix"
)

type scopeTestPanel struct {
	URL    string
	client *http.Client
	stop   func()
}

func (p scopeTestPanel) Client() *http.Client { return p.client }
func (p scopeTestPanel) Close()               { p.stop() }

func TestTerminalScopePanelProcess(t *testing.T) {
	dataDir := os.Getenv("EASY_DEPLOY_TEST_PANEL_DATA")
	if dataDir == "" {
		t.Skip("仅由 systemd 终端验收启动")
	}
	store, err := auth.Open(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	binary := os.Getenv("EASY_DEPLOY_TEST_TERMINAL_BINARY")
	proxy := terminalPanelHandlerWithExecutable(store.DataDir(), func() (string, error) { return binary, nil })
	server := httptest.NewTLSServer(newRouter(store, nil, nil, nil, proxy))
	defer server.Close()
	if err := os.WriteFile(os.Getenv("EASY_DEPLOY_TEST_PANEL_URL"), []byte(server.URL), 0600); err != nil {
		t.Fatal(err)
	}
	select {}
}

func launchScopeTestPanel(t *testing.T, dataDir, binary string) scopeTestPanel {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	unit := "easy-deploy-qa-panel-" + rand.Text()
	urlFile := filepath.Join(t.TempDir(), "url")
	command := exec.Command("systemd-run", "--quiet", "--collect", "--unit="+unit,
		"--setenv=EASY_DEPLOY_TEST_PANEL_DATA="+dataDir,
		"--setenv=EASY_DEPLOY_TEST_PANEL_URL="+urlFile,
		"--setenv=EASY_DEPLOY_TEST_TERMINAL_BINARY="+binary,
		"--", executable, "-test.run=^TestTerminalScopePanelProcess$")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("start panel test service: %v %s", err, output)
	}
	stop := func() { _ = exec.Command("systemctl", "stop", unit).Run() }
	t.Cleanup(stop)
	for range 100 {
		if url, err := os.ReadFile(urlFile); err == nil && len(url) != 0 {
			// 测试服务只监听本机并使用 httptest 提供的证书。
			client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, Timeout: 10 * time.Second}
			return scopeTestPanel{URL: string(url), client: client, stop: stop}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("panel test service did not listen")
	return scopeTestPanel{}
}

func TestTerminalSessionLifecycle(t *testing.T) {
	originalBinary := os.Getenv("EASY_DEPLOY_TEST_TERMINAL_BINARY")
	if originalBinary == "" {
		t.Skip("需要指定 Linux Worker 二进制（EASY_DEPLOY_TEST_TERMINAL_BINARY）")
	}
	if err := CheckTerminalSupport(); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() != 0 {
		t.Skip("运行本机终端需要 root")
	}
	if _, err := exec.LookPath("runuser"); err != nil {
		t.Skip("运行本机终端需要 runuser")
	}
	store, err := auth.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	code, err := store.IssueAdminCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const username, password = "terminal-test", "temporary-terminal-test-password"
	if err := store.Setup(t.Context(), code, username, password); err != nil {
		t.Fatal(err)
	}
	login := func(name string) (auth.User, string) {
		t.Helper()
		user, token, err := store.Login(t.Context(), name, password)
		if err != nil {
			t.Fatal(err)
		}
		return user, token
	}
	actor, token := login(username)
	if err := store.CreatePanelUser(t.Context(), actor, "terminal-other", password); err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: sessionCookie, Value: token}
	binary := filepath.Join(t.TempDir(), "easy-deploy")
	replaceWorkerBinary := func() {
		t.Helper()
		source, err := os.Open(originalBinary)
		if err != nil {
			t.Fatal(err)
		}
		defer source.Close()
		next, err := os.OpenFile(binary+".new", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
		if err != nil {
			t.Fatal(err)
		}
		_, copyErr := io.Copy(next, source)
		closeErr := next.Close()
		if copyErr != nil || closeErr != nil {
			t.Fatalf("stage test upgrade: %v %v", copyErr, closeErr)
		}
		if err := os.Rename(binary+".new", binary); err != nil {
			t.Fatal(err)
		}
	}
	replaceWorkerBinary()
	newServer := func() scopeTestPanel {
		return launchScopeTestPanel(t, store.DataDir(), binary)
	}
	t.Cleanup(func() {
		if err := TerminalInstallerCommand("terminal-stop-all", store.DataDir(), io.Discard); err != nil {
			t.Error(err)
		}
	})
	server := newServer()
	defer func() { server.Close() }()
	request := func(method, path string, status int) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(cookie)
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != status {
			response.Body.Close()
			t.Fatalf("%s %s response: %d", method, path, response.StatusCode)
		}
		return response
	}
	const sessions = "/api/v1/terminal/sessions"
	created := request(http.MethodPost, sessions, http.StatusCreated)
	var session terminalSummary
	err = json.NewDecoder(created.Body).Decode(&session)
	created.Body.Close()
	if err != nil || session.ID == "" {
		t.Fatalf("create terminal: %v", err)
	}
	defer func() {
		req, _ := http.NewRequest(http.MethodDelete, server.URL+sessions+"/"+session.ID, nil)
		req.AddCookie(cookie)
		if response, err := server.Client().Do(req); err == nil {
			response.Body.Close()
		}
	}()

	dialer := websocket.Dialer{
		TLSClientConfig:  server.Client().Transport.(*http.Transport).TLSClientConfig,
		HandshakeTimeout: 5 * time.Second,
	}
	dial := func(token, origin, query string) (*websocket.Conn, *http.Response, error) {
		return dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https")+"/api/v1/terminal/socket"+query, http.Header{
			"Origin": {origin},
			"Cookie": {(&http.Cookie{Name: sessionCookie, Value: token}).String()},
		})
	}
	if conn, response, err := dial(token, "https://other.example", "?id="+session.ID); err == nil {
		conn.Close()
		t.Fatal("cross-origin connection accepted")
	} else if response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin upgrade: %v", err)
	}
	open := func(token, query string) *websocket.Conn {
		t.Helper()
		conn, _, err := dial(token, server.URL, query)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		return conn
	}
	wait := func(conn *websocket.Conn, expected string) string {
		t.Helper()
		var output bytes.Buffer
		hasPosition := false
		for !bytes.Contains(output.Bytes(), []byte(expected)) {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				t.Fatalf("waiting for %q: %v", expected, err)
			}
			if kind == websocket.TextMessage {
				var marker struct {
					Type string                  `json:"type"`
					End  terminalHistoryPosition `json:"end"`
				}
				if err := json.Unmarshal(data, &marker); err != nil || marker.Type != "output-position" || marker.End.Frame < 1 {
					t.Fatalf("invalid output position: %s", data)
				}
				hasPosition = true
				continue
			}
			if kind != websocket.BinaryMessage || !hasPosition {
				t.Fatalf("live output arrived without its history position")
			}
			hasPosition = false
			output.Write(data)
		}
		return output.String()
	}
	input := func(conn *websocket.Conn, command string) {
		t.Helper()
		if err := conn.WriteMessage(websocket.BinaryMessage, []byte(command+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	query := "?id=" + session.ID
	first := open(token, query)
	waitReady := func(conn *websocket.Conn) {
		t.Helper()
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				t.Fatal(err)
			}
			if kind != websocket.TextMessage {
				continue
			}
			var ready terminalReady
			if err := json.Unmarshal(data, &ready); err != nil || ready.Type != "ready" || ready.HistoryBefore < 0 || ready.HistoryEnd == nil {
				t.Fatalf("invalid terminal handshake: %s", data)
			}
			return
		}
	}
	waitReady(first)
	for range 2 {
		passive := open(token, query)
		if _, _, err := passive.ReadMessage(); !websocket.IsCloseError(err, terminalCloseOccupied) {
			t.Fatalf("occupied terminal should reject passive connections: %v", err)
		}
	}
	input(first, "printf 'original-%s\n' owner")
	wait(first, "original-owner")
	takeover := open(token, query+"&takeover=1")
	waitReady(takeover)
	for {
		if _, _, err := first.ReadMessage(); err != nil {
			if !websocket.IsCloseError(err, terminalCloseOccupied) {
				t.Fatalf("takeover must notify the previous connection: %v", err)
			}
			break
		}
	}
	first = takeover
	input(first, `(saved=$(stty -g); trap 'stty "$saved"' EXIT; stty -icanon -echo min 1 time 0; printf '%s-%s\n' flow ready; od -An -tu1 -N1; od -An -tu1 -N1; printf '%s-%s\n' flow done)`)
	wait(first, "flow-ready")
	if err := first.WriteMessage(websocket.BinaryMessage, []byte{0x13}); err != nil {
		t.Fatal(err)
	}
	wait(first, " 19")
	if err := first.WriteMessage(websocket.BinaryMessage, []byte{0x11}); err != nil {
		t.Fatal(err)
	}
	if output := wait(first, "flow-done"); !strings.Contains(output, " 17") {
		t.Fatalf("Ctrl+Q did not reach the foreground program: %q", output)
	}
	if err := first.WriteJSON(map[string]int{"cols": 117, "rows": 37}); err != nil {
		t.Fatal(err)
	}
	input(first, "stty size")
	wait(first, "37 117")
	input(first, "sleep 30")
	time.Sleep(100 * time.Millisecond)
	if err := first.WriteMessage(websocket.BinaryMessage, []byte{3}); err != nil {
		t.Fatal(err)
	}
	input(first, "terminal_test=retained; printf '%s-%s\\n' initial marker")
	wait(first, "initial-marker")
	var shellPID string
	readPID := func(conn *websocket.Conn, marker string) string {
		t.Helper()
		var output bytes.Buffer
		pattern := regexp.MustCompile(marker + "([0-9]+)")
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				t.Fatalf("waiting for %s: %v", marker, err)
			}
			output.Write(data)
			if match := pattern.FindSubmatch(output.Bytes()); match != nil {
				return string(match[1])
			}
		}
	}
	{
		input(first, "cd /tmp; printf 'pid:%s\\n' \"$$\"")
		shellPID = readPID(first, "pid:")
		pid, err := strconv.Atoi(shellPID)
		if err != nil {
			t.Fatal(err)
		}
		if scope, err := processScope(pid); err != nil || scope != "/system.slice/"+terminalScope(session.ID) {
			t.Fatalf("root shell scope: %q, %v", scope, err)
		}
	}
	rename, err := http.NewRequest(http.MethodPatch, server.URL+sessions+"/"+session.ID, strings.NewReader("{\"name\":\"continued terminal\"}"))
	if err != nil {
		t.Fatal(err)
	}
	rename.AddCookie(cookie)
	renamed, err := server.Client().Do(rename)
	if err != nil {
		t.Fatal(err)
	}
	defer renamed.Body.Close()
	if renamed.StatusCode != http.StatusOK {
		t.Fatalf("rename response: %d", renamed.StatusCode)
	}
	input(first, "(sleep 1; printf '%s-%s\\n' detached output) &")
	_ = first.Close()
	{
		server.Close()
		until := time.Now().Add(5 * time.Second)
		for {
			history, err := openTerminalHistory(filepath.Join(terminalRoot(store.DataDir()), session.ID))
			if err == nil && bytes.Contains(history.page(0).Data, []byte("detached-output")) {
				break
			}
			if time.Now().After(until) {
				t.Fatal("terminal output was not flushed while the panel was stopped")
			}
			time.Sleep(100 * time.Millisecond)
		}
		replaceWorkerBinary()
		server = newServer()
		record, err := loadTerminalRegistration(store.DataDir(), session.ID)
		if err != nil || record.PID <= 1 {
			t.Fatalf("missing original worker registration: %v", err)
		}
		path, err := os.Readlink("/proc/" + strconv.Itoa(record.PID) + "/exe")
		if err != nil || !strings.HasSuffix(path, " (deleted)") {
			t.Fatalf("worker did not survive binary replacement: %q %v", path, err)
		}
	}
	if os.Getenv("EASY_DEPLOY_TEST_TERMINAL_PERSISTENCE") == "1" {
		time.Sleep(65 * time.Second)
	}

	_, otherToken := login("terminal-other")
	{
		conn, response, err := dial(otherToken, server.URL, query)
		if conn != nil {
			conn.Close()
		}
		if response != nil {
			response.Body.Close()
		}
		if err == nil || response == nil || response.StatusCode != http.StatusNotFound {
			t.Fatalf("different account must not reach worker: %v", err)
		}
	}
	resumed := open(token, query)
	kind, history, err := resumed.ReadMessage()
	if err != nil || kind != websocket.BinaryMessage || !bytes.Contains(history, []byte("initial-marker")) {
		t.Fatalf("expected replay before ready: message type %d, error %v", kind, err)
	}
	waitReady(resumed)
	if !bytes.Contains(history, []byte("detached-output")) {
		wait(resumed, "detached-output")
	}
	output := request(http.MethodGet, sessions+"/"+session.ID+"/history", http.StatusOK)
	var page terminalHistoryPage
	err = json.NewDecoder(output.Body).Decode(&page)
	_ = output.Body.Close()
	if err != nil || !bytes.Contains(page.Data, []byte("detached-output")) {
		t.Fatalf("missing stored output: %v", err)
	}
	input(resumed, "printf '%s-%s\\n' \"$terminal_test\" marker")
	wait(resumed, "retained-marker")
	{
		input(resumed, "printf 'pid:%s\\n' \"$$\"")
		if got := readPID(resumed, "pid:"); got != shellPID {
			t.Fatalf("shell PID changed after panel stop: %s -> %s", shellPID, got)
		}
		input(resumed, "printf '%s-%s\\n' inherited \"$PWD\"")
		wait(resumed, "inherited-/tmp")
	}
	if _, err := exec.LookPath("vim"); err == nil {
		input(resumed, "vim -Nu NONE -i NONE -n -c 'call setline(1, join([\"terminal\", \"vim\"], \"-\"))'; printf '%s-%s\\n' vim exited")
		wait(resumed, "terminal-vim")
		if err := resumed.WriteMessage(websocket.BinaryMessage, []byte(":q!\r")); err != nil {
			t.Fatal(err)
		}
		wait(resumed, "vim-exited")
	}
	if _, err := exec.LookPath("top"); err == nil {
		input(resumed, "LC_ALL=C top -d 10; printf '%s-%s\\n' top exited")
		wait(resumed, "load average:")
		if err := resumed.WriteMessage(websocket.BinaryMessage, []byte("q")); err != nil {
			t.Fatal(err)
		}
		wait(resumed, "top-exited")
	}
	input(resumed, "printf '%s-%s\\n' shell interactive")
	wait(resumed, "shell-interactive")
	childFD := -1
	{
		input(resumed, "setsid sh -c 'trap \"\" HUP TERM; printf \"job:%s\\n\" \"$$\"; exec sleep 120' </dev/null &")
		pid, err := strconv.Atoi(readPID(resumed, "job:"))
		if err != nil {
			t.Fatal(err)
		}
		childFD, err = unix.PidfdOpen(pid, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer unix.Close(childFD)
	}
	request(http.MethodDelete, sessions+"/"+session.ID, http.StatusNoContent).Body.Close()
	{
		if count, err := unix.Poll([]unix.PollFd{{Fd: int32(childFD), Events: unix.POLLIN}}, 10_000); err != nil || count != 1 {
			t.Fatalf("detached process survived scope cleanup: %d, %v", count, err)
		}
		until := time.Now().Add(3 * time.Second)
		for {
			scope, _ := exec.Command("systemctl", "show", terminalScope(session.ID), "-p", "LoadState", "--value").Output()
			if strings.TrimSpace(string(scope)) == "not-found" {
				break
			}
			if time.Now().After(until) {
				t.Fatalf("terminal scope was not collected: %s", scope)
			}
			time.Sleep(80 * time.Millisecond)
		}
	}
	if _, err := os.Stat(filepath.Join(store.DataDir(), "terminal-sessions", session.ID)); !os.IsNotExist(err) {
		t.Fatalf("history still exists after ending session: %v", err)
	}
	if _, _, err := resumed.ReadMessage(); err == nil {
		for err == nil {
			_, _, err = resumed.ReadMessage()
		}
		if !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
			t.Fatalf("end must close terminal: %v", err)
		}
	} else if !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
		t.Fatalf("end must close terminal: %v", err)
	}
	events, err := store.PanelAudit(t.Context(), 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, event := range events {
		if event.Domain == auth.AuditTerminal {
			actions = append(actions, event.Action)
		}
	}
	if strings.Join(actions, ",") != "terminal-close,terminal-reconnect,terminal-reconnect,terminal-open" {
		t.Fatalf("terminal audit events: %v", actions)
	}

	exitResponse := request(http.MethodPost, sessions, http.StatusCreated)
	var exiting terminalSummary
	err = json.NewDecoder(exitResponse.Body).Decode(&exiting)
	_ = exitResponse.Body.Close()
	if err != nil || exiting.ID == "" {
		t.Fatalf("create exit test terminal: %v", err)
	}
	exitConn := open(token, "?id="+exiting.ID)
	waitReady(exitConn)
	input(exitConn, "exit")
	for {
		if _, _, err := exitConn.ReadMessage(); err != nil {
			if !websocket.IsCloseError(err, websocket.CloseNormalClosure) {
				t.Fatalf("Shell exit must close the terminal: %v", err)
			}
			break
		}
	}
	if _, err := os.Stat(filepath.Join(store.DataDir(), "terminal-sessions", exiting.ID)); !os.IsNotExist(err) {
		t.Fatalf("history still exists after Shell exit: %v", err)
	}
	{
		installSession := request(http.MethodPost, sessions, http.StatusCreated)
		var uninstalling terminalSummary
		err := json.NewDecoder(installSession.Body).Decode(&uninstalling)
		_ = installSession.Body.Close()
		if err != nil || uninstalling.ID == "" {
			t.Fatalf("create uninstall test terminal: %v", err)
		}
		var names bytes.Buffer
		if err := TerminalInstallerCommand("terminal-list", store.DataDir(), &names); err != nil || strings.TrimSpace(names.String()) != uninstalling.Name+" ("+username+")" {
			t.Fatalf("list terminal before uninstall: %s %v", names.String(), err)
		}
		server.Close()
		if err := TerminalInstallerCommand("terminal-stop-all", store.DataDir(), io.Discard); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(store.DataDir(), "terminal-sessions", uninstalling.ID)); !os.IsNotExist(err) {
			t.Fatalf("uninstall left terminal data: %v", err)
		}
	}
}
