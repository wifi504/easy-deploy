package management

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Account struct {
	Name            string `json:"name"`
	UID             int    `json:"uid"`
	GID             int    `json:"-"`
	Home            string `json:"home"`
	PasswordStatus  string `json:"passwordStatus"`
	PublicKeyStatus string `json:"publicKeyStatus"`
	SudoEnabled     bool   `json:"sudoEnabled"`
	SudoEditable    bool   `json:"sudoEditable"`
}

type SSHStatus struct {
	Available     bool     `json:"available"`
	Unit          string   `json:"unit"`
	ServiceState  string   `json:"serviceState"`
	SocketState   string   `json:"socketState"`
	Ports         []string `json:"ports"`
	RootLogin     string   `json:"rootLogin"`
	PasswordAuth  string   `json:"passwordAuth"`
	PublicKeyAuth string   `json:"publicKeyAuth"`
	ConfigError   string   `json:"configError"`
	ConfigNotice  string   `json:"configNotice"`
}

func localAccounts() ([]Account, error) {
	data, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return nil, err
	}
	shellList, err := os.ReadFile("/etc/shells")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	loginDefs, err := os.ReadFile("/etc/login.defs")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return filterAccounts(string(data), string(shellList), string(loginDefs)), nil
}

func filterAccounts(passwd, shellList, loginDefs string) []Account {
	minUID, maxUID := 1000, 60000
	for _, line := range strings.Split(loginDefs, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		value, err := strconv.Atoi(fields[1])
		if err != nil || value <= 0 {
			continue
		}
		switch fields[0] {
		case "UID_MIN":
			minUID = value
		case "UID_MAX":
			maxUID = value
		}
	}
	shells := make(map[string]bool)
	for _, line := range strings.Split(shellList, "\n") {
		line, _, _ = strings.Cut(line, "#")
		shell := strings.TrimSpace(line)
		switch filepath.Base(shell) {
		case "nologin", "false", "true", "sync", "halt", "shutdown":
			continue
		}
		if strings.HasPrefix(shell, "/") {
			shells[shell] = true
		}
	}
	accounts := make([]Account, 0)
	for _, line := range strings.Split(passwd, "\n") {
		row := strings.Split(line, ":")
		if len(row) != 7 {
			continue
		}
		uid, uidErr := strconv.Atoi(row[2])
		gid, gidErr := strconv.Atoi(row[3])
		if uidErr != nil || gidErr != nil || uid < 0 || gid < 0 || row[0] == "" || strings.HasPrefix(row[0], "-") ||
			!strings.HasPrefix(row[5], "/") {
			continue
		}
		shell := row[6]
		if shell == "" {
			shell = "/bin/sh"
		}
		if !(uid == 0 && row[0] == "root") && (uid < minUID || uid > maxUID || !shells[shell]) {
			continue
		}
		accounts = append(accounts, Account{Name: row[0], UID: uid, GID: gid, Home: row[5]})
	}
	return accounts
}

func lookupAccount(name string) (Account, error) {
	accounts, err := localAccounts()
	if err != nil {
		return Account{}, err
	}
	for _, account := range accounts {
		if account.Name == name {
			return account, nil
		}
	}
	return Account{}, errors.New("该用户不是受支持的本地登录账号")
}

func ListSSHAccounts(ctx context.Context, pageSize, offset int) ([]Account, int, error) {
	if runtime.GOOS != "linux" {
		return []Account{}, 0, nil
	}
	sshd, err := findSSHD()
	if err != nil {
		return []Account{}, 0, nil
	}
	accounts, err := localAccounts()
	if err != nil {
		return nil, 0, err
	}
	slices.SortFunc(accounts, func(a, b Account) int {
		return cmp.Or(cmp.Compare(a.UID, b.UID), cmp.Compare(a.Name, b.Name))
	})
	total := len(accounts)
	if offset >= total {
		return []Account{}, total, nil
	}
	accounts = accounts[offset:]
	count := min(len(accounts), pageSize+1)
	// 多取的一项仅用于判断是否还有下一页。
	visible := accounts[:min(count, pageSize)]
	inspectAccountCredentials(ctx, sshd, visible)
	inspectSudo(visible)
	return accounts[:count], total, nil
}

func InspectSSH(ctx context.Context) (SSHStatus, error) {
	var status SSHStatus
	if runtime.GOOS != "linux" {
		return status, nil
	}
	sshd, err := findSSHD()
	if err != nil {
		return status, nil
	}
	status.Available = true
	status.Unit, status.ServiceState = sshUnit(ctx)
	status.SocketState = unitState(ctx, "ssh.socket")
	if socket := activeSSHSocket(ctx); socket != "" {
		status.SocketState = "active"
		_, status.Ports, _ = socketEndpoints(socketProperty(ctx, socket, "Listen"))
	}
	effective, err := sshConfig(ctx, sshd, "root")
	if err != nil {
		if errors.Is(err, errSSHDDirectoryMissing) && status.SocketState == "active" && status.ServiceState == "inactive" {
			status.ConfigNotice = "SSH 正在等待连接。发起一次新连接后刷新，即可查看登录策略。"
			return status, nil
		}
		status.ConfigError = err.Error()
		return status, nil
	}
	if status.Ports == nil && status.SocketState != "active" {
		status.Ports = effective["port"]
	}
	status.RootLogin = first(effective["permitrootlogin"])
	status.PasswordAuth = first(effective["passwordauthentication"])
	status.PublicKeyAuth = first(effective["pubkeyauthentication"])
	return status, nil
}

func findSSHD() (string, error) {
	for _, path := range []string{"/usr/sbin/sshd", "/usr/bin/sshd"} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
	}
	return "", errors.New("未找到 OpenSSH 服务端")
}

var errSSHDDirectoryMissing = errors.New("读取 OpenSSH 生效配置失败：Missing privilege separation directory: /run/sshd")

func sshConfig(ctx context.Context, sshd, user string) (map[string][]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	connection := "user=" + user + ",host=localhost,addr=127.0.0.1,laddr=127.0.0.1,lport=22"
	out, err := exec.CommandContext(ctx, sshd, "-T", "-C", connection).CombinedOutput()
	if err != nil && string(bytes.TrimSpace(out)) == "Missing privilege separation directory: /run/sshd" {
		// Socket 待命时可读取生效配置，无需创建服务的运行目录。
		config, readErr := exec.CommandContext(ctx, sshd, "-G", "-C", connection).CombinedOutput()
		if readErr != nil {
			return nil, errSSHDDirectoryMissing
		}
		out, err = config, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取 OpenSSH 生效配置失败：%.512s", bytes.TrimSpace(out))
	}
	config := make(map[string][]string)
	for _, line := range strings.Split(string(out), "\n") {
		key, value, ok := strings.Cut(line, " ")
		if ok {
			config[key] = append(config[key], value)
		}
	}
	return config, nil
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func sshUnit(ctx context.Context) (string, string) {
	var found, state string
	for _, name := range []string{"ssh.service", "sshd.service"} {
		current := unitState(ctx, name)
		if current == "active" {
			return name, current
		}
		if found == "" && current != "" {
			found, state = name, current
		}
	}
	return found, state
}

func unitState(ctx context.Context, name string) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "show", "--property=LoadState,ActiveState", name).Output()
	if err != nil || !bytes.Contains(out, []byte("LoadState=loaded")) {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if state, ok := strings.CutPrefix(line, "ActiveState="); ok {
			return state
		}
	}
	return ""
}

func SetSystemPassword(ctx context.Context, name, password string) error {
	if _, err := lookupAccount(name); err != nil {
		return err
	}
	if err := validateSystemPassword(password); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/sbin/chpasswd")
	cmd.Stdin = strings.NewReader(name + ":" + password + "\n")
	if err := cmd.Run(); err != nil {
		return errors.New("系统拒绝修改密码，请检查本机账号及密码策略")
	}
	return nil
}

func validateSystemPassword(password string) error {
	if len(password) < 12 || len(password) > 256 || strings.ContainsAny(password, "\x00\r\n:") {
		return errors.New("系统密码需为 12–256 字节，且不能包含冒号、换行或空字符")
	}
	return nil
}
