package management

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sshdConfig = "/etc/ssh/sshd_config"
	blockStart = "# BEGIN Easy Deploy SSH"
	blockEnd   = "# END Easy Deploy SSH"
)

type Policy struct {
	PasswordAuth  string
	PublicKeyAuth string
	RootLogin     string `json:"rootLogin"`
	Port          int    `json:"port"`
}

type pendingChange struct {
	Socket   string    `json:"socket,omitempty"`
	Original []byte    `json:"original"`
	Trial    []byte    `json:"trial"`
	Final    []byte    `json:"final"`
	Deadline time.Time `json:"deadline"`
	Unit     string    `json:"unit"`
	Mode     uint32    `json:"mode"`
}

type PolicyManager struct {
	mu   sync.Mutex
	file string
}

func NewPolicyManager(dataDir string) *PolicyManager {
	return &PolicyManager{file: filepath.Join(dataDir, "ssh-pending.json")}
}

func (m *PolicyManager) Pending() (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change, err := m.read()
	return change.Deadline, err
}

func (m *PolicyManager) PendingIfIdle() (time.Time, error) {
	if !m.mu.TryLock() {
		return time.Time{}, nil
	}
	defer m.mu.Unlock()
	change, err := m.read()
	return change.Deadline, err
}

func (m *PolicyManager) Apply(ctx context.Context, policy Policy) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if change, err := m.read(); err != nil || !change.Deadline.IsZero() {
		return time.Time{}, errors.New("请先确认或回退当前 SSH 试用变更")
	}
	if policy.RootLogin != "" && policy.RootLogin != "no" && policy.RootLogin != "prohibit-password" && policy.RootLogin != "yes" {
		return time.Time{}, errors.New("无效的 root SSH 策略")
	}
	if policy.Port < 0 || policy.Port > 65535 {
		return time.Time{}, errors.New("SSH 端口必须为 1–65535")
	}
	for _, value := range []string{policy.PasswordAuth, policy.PublicKeyAuth} {
		if value != "" && value != "yes" && value != "no" {
			return time.Time{}, errors.New("无效的 SSH 认证设置")
		}
	}
	unit, state := sshUnit(ctx)
	if socket := activeSSHSocket(ctx); policy.Port != 0 && socket != "" {
		if policy.RootLogin != "" || policy.PasswordAuth != "" || policy.PublicKeyAuth != "" {
			return time.Time{}, errors.New("请单独修改 Socket 监听端口")
		}
		return m.applySocketPort(ctx, unit, socket, policy.Port)
	}
	if unit == "" || state != "active" {
		return time.Time{}, errors.New("需要正在运行的 systemd SSH 服务")
	}
	sshd, err := findSSHD()
	if err != nil {
		return time.Time{}, err
	}
	// 仅接管直接启动默认配置的 OpenSSH 单元。
	args, err := exec.CommandContext(ctx, "systemctl", "show", "-p", "ExecStart", "--value", unit).Output()
	if err != nil || !strings.Contains(string(args), "argv[]="+sshd+" -D") ||
		strings.Contains(string(args), " -f") || strings.Contains(string(args), " -o") || strings.Contains(string(args), " -p") {
		return time.Time{}, errors.New("SSH 服务使用自定义启动参数，无法安全接管")
	}
	policyArgs := strings.SplitN(string(args), " ; ", 2)[0]
	if strings.Contains(policyArgs, "$SSHD_OPTS") {
		if options, err := os.ReadFile("/etc/default/ssh"); err == nil {
			for _, line := range strings.Split(string(options), "\n") {
				line = strings.TrimSpace(line)
				if option, ok := strings.CutPrefix(line, "SSHD_OPTS="); ok && strings.Trim(option, "\"' ") != "" {
					return time.Time{}, errors.New("SSH 服务使用自定义 SSHD_OPTS，无法安全接管")
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return time.Time{}, err
		}
	}
	info, err := os.Lstat(sshdConfig)
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}, errors.New("SSH 主配置必须为普通文件")
	}
	original, err := os.ReadFile(sshdConfig)
	if err != nil {
		return time.Time{}, err
	}
	current, err := sshConfig(ctx, sshd, "root")
	if err != nil {
		return time.Time{}, err
	}
	currentRoot := first(current["permitrootlogin"])
	currentPassword := first(current["passwordauthentication"])
	currentPublicKey := first(current["pubkeyauthentication"])
	if policy.RootLogin == "yes" && currentPassword != "yes" {
		return time.Time{}, errors.New("当前已禁用密码认证，请先核对认证设置")
	}
	if policy.PasswordAuth == "yes" && currentPassword != "yes" && currentRoot == "yes" {
		return time.Time{}, errors.New("启用密码认证会同时放开 root 密码直接登录，请先将 root 策略改为禁止密码直接登录")
	}
	if policy.RootLogin == "" {
		policy.RootLogin = currentRoot
	}
	if policy.RootLogin == "without-password" {
		policy.RootLogin = "prohibit-password"
	}
	if policy.PasswordAuth == "" {
		policy.PasswordAuth = currentPassword
	}
	if policy.PublicKeyAuth == "" {
		policy.PublicKeyAuth = currentPublicKey
	}
	if policy.PasswordAuth == "no" && policy.PublicKeyAuth == "no" {
		return time.Time{}, errors.New("请至少保留密码或公钥认证中的一种")
	}
	base, err := unmanagedConfig(original)
	if err != nil {
		return time.Time{}, err
	}
	if err := validateConfigTree(base, 0); err != nil {
		return time.Time{}, err
	}
	var originalPorts []string
	for _, port := range current["port"] {
		if _, err := strconv.Atoi(port); err != nil {
			return time.Time{}, errors.New("无法识别现有 SSH 端口")
		}
		originalPorts = append(originalPorts, port)
	}
	if len(originalPorts) == 0 {
		return time.Time{}, errors.New("无法识别现有 SSH 端口")
	}
	finalPorts := append([]string(nil), originalPorts...)
	if policy.Port != 0 {
		selected := strconv.Itoa(policy.Port)
		finalPorts = []string{selected}
		if !slices.Contains(originalPorts, selected) {
			listener, err := net.Listen("tcp", ":"+selected)
			if err != nil {
				return time.Time{}, errors.New("新 SSH 端口已被占用或当前无法绑定")
			}
			listener.Close()
		}
	}
	final := renderPolicy(base, policy, finalPorts)
	if err := checkPolicy(ctx, sshd, final, policy, finalPorts); err != nil {
		return time.Time{}, err
	}
	if bytes.Equal(original, final) {
		return time.Time{}, errors.New("配置已生效，无需修改")
	}
	change := pendingChange{Original: original, Trial: final, Final: final, Unit: unit, Mode: uint32(info.Mode().Perm()),
		Deadline: time.Now().Add(3 * time.Minute)}
	return m.begin(ctx, change)
}

func (m *PolicyManager) begin(ctx context.Context, change pendingChange) (time.Time, error) {
	data, err := json.Marshal(change)
	if err != nil {
		return time.Time{}, err
	}
	if err := replaceFile(m.file, data, 0600); err != nil {
		return time.Time{}, err
	}
	if err := putConfig(ctx, change, change.Original, change.Trial); err != nil {
		fallback, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if restoreErr := m.rollback(fallback, change); restoreErr != nil {
			return time.Time{}, errors.Join(err, restoreErr)
		}
		return time.Time{}, err
	}
	return change.Deadline, nil
}

func (m *PolicyManager) Finish(ctx context.Context, keep bool) error {
	_, _, err := m.FinishTrial(ctx, keep, time.Time{})
	return err
}

func (m *PolicyManager) FinishTrial(ctx context.Context, keep bool, expected time.Time) (time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change, err := m.read()
	if err != nil || change.Deadline.IsZero() {
		return time.Time{}, false, errors.New("没有待确认的 SSH 试用变更")
	}
	if !expected.IsZero() && !change.Deadline.Equal(expected) {
		return time.Time{}, false, errors.New("SSH 试用变更已更新，请刷新后重试")
	}
	if !keep || !time.Now().Before(change.Deadline) {
		return change.Deadline, false, m.rollback(ctx, change)
	}
	if !bytes.Equal(change.Final, change.Trial) {
		if err := putConfig(ctx, change, change.Trial, change.Final); err != nil {
			fallback, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			return change.Deadline, false, errors.Join(err, m.rollback(fallback, change))
		}
	}
	if err := os.Remove(m.file); err != nil {
		return change.Deadline, false, err
	}
	return change.Deadline, true, nil
}

func (m *PolicyManager) Recover(ctx context.Context) error {
	_, err := m.RecoverTrial(ctx)
	return err
}

func (m *PolicyManager) RecoverTrial(ctx context.Context) (time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change, err := m.read()
	if err != nil || change.Deadline.IsZero() || time.Now().Before(change.Deadline) {
		return time.Time{}, err
	}
	return change.Deadline, m.rollback(ctx, change)
}

func (m *PolicyManager) rollback(ctx context.Context, change pendingChange) error {
	current, err := readChangeConfig(change)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, change.Original) && !bytes.Equal(current, change.Trial) && !bytes.Equal(current, change.Final) {
		return errors.New("SSH 配置已被外部修改，请通过主机控制台处理待回退操作")
	}
	if err := putConfig(ctx, change, current, change.Original); err != nil {
		return err
	}
	return os.Remove(m.file)
}

func (m *PolicyManager) read() (pendingChange, error) {
	var change pendingChange
	data, err := os.ReadFile(m.file)
	if errors.Is(err, os.ErrNotExist) {
		return change, nil
	}
	if err != nil {
		return change, err
	}
	err = json.Unmarshal(data, &change)
	return change, err
}

func unmanagedConfig(data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte(blockStart+"\n")) {
		if bytes.Contains(data, []byte(blockStart)) || bytes.Contains(data, []byte(blockEnd)) {
			return nil, errors.New("SSH 配置中的受管块位置异常")
		}
		return data, nil
	}
	_, body, ok := bytes.Cut(data, []byte(blockEnd+"\n"))
	if !ok || bytes.Contains(body, []byte(blockStart)) || bytes.Contains(body, []byte(blockEnd)) {
		return nil, errors.New("SSH 配置中的受管块不完整")
	}
	return body, nil
}

func renderPolicy(base []byte, policy Policy, ports []string) []byte {
	var block bytes.Buffer
	fmt.Fprintf(&block, "%s\nPermitRootLogin %s\n", blockStart, policy.RootLogin)
	fmt.Fprintf(&block, "PasswordAuthentication %s\nPubkeyAuthentication %s\n", policy.PasswordAuth, policy.PublicKeyAuth)
	for _, port := range ports {
		fmt.Fprintf(&block, "Port %s\n", port)
	}
	fmt.Fprintln(&block, blockEnd)
	block.Write(base)
	return block.Bytes()
}

func validateConfigTree(data []byte, depth int) error {
	if depth > 8 {
		return errors.New("SSH Include 层级过深")
	}
	for _, line := range strings.Split(string(data), "\n") {
		words := strings.Fields(strings.ReplaceAll(line, "=", " "))
		if len(words) == 0 {
			continue
		}
		switch strings.ToLower(words[0]) {
		case "match", "listenaddress":
			return errors.New("SSH 配置包含 Match 或自定义监听地址，请通过主机控制台修改策略")
		case "include":
			if len(words) != 2 || words[1] != "/etc/ssh/sshd_config.d/*.conf" {
				return errors.New("SSH 配置使用非标准 Include，请通过主机控制台修改策略")
			}
			paths, err := filepath.Glob(words[1])
			if err != nil {
				return err
			}
			for _, name := range paths {
				included, err := os.ReadFile(name)
				if err != nil {
					return err
				}
				if err := validateConfigTree(included, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func checkPolicy(ctx context.Context, sshd string, data []byte, policy Policy, ports []string) error {
	file, err := os.CreateTemp(filepath.Dir(sshdConfig), ".easy-deploy-check-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	err = errors.Join(writeErr, file.Close())
	if err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, sshd, "-T", "-f", file.Name()).CombinedOutput()
	if err != nil {
		return fmt.Errorf("候选 SSH 配置校验失败：%.512s", bytes.TrimSpace(out))
	}
	var effectivePorts []string
	var effectiveRoot, effectivePassword, effectivePublicKey string
	for _, line := range strings.Split(string(out), "\n") {
		if port, ok := strings.CutPrefix(line, "port "); ok && !slices.Contains(effectivePorts, port) {
			effectivePorts = append(effectivePorts, port)
		}
		if value, ok := strings.CutPrefix(line, "permitrootlogin "); ok {
			effectiveRoot = value
		}
		if value, ok := strings.CutPrefix(line, "passwordauthentication "); ok {
			effectivePassword = value
		}
		if value, ok := strings.CutPrefix(line, "pubkeyauthentication "); ok {
			effectivePublicKey = value
		}
	}
	if effectiveRoot != policy.RootLogin && !(policy.RootLogin == "prohibit-password" && effectiveRoot == "without-password") {
		return errors.New("候选配置未得到预期的 root 登录策略")
	}
	if effectivePassword != policy.PasswordAuth || effectivePublicKey != policy.PublicKeyAuth {
		return errors.New("候选配置未得到预期的认证设置")
	}
	wanted := slices.Clone(ports)
	slices.Sort(wanted)
	slices.Sort(effectivePorts)
	if !slices.Equal(effectivePorts, wanted) {
		return errors.New("已有配置显式声明了其他 SSH 端口，请先通过主机控制台清理冲突")
	}
	return nil
}

func putConfig(ctx context.Context, change pendingChange, expected, next []byte) error {
	if change.Socket != "" {
		return putSocketConfig(ctx, change, expected, next)
	}
	current, err := os.ReadFile(sshdConfig)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, expected) {
		return errors.New("SSH 配置已被外部修改")
	}
	if !bytes.Equal(current, next) {
		if err := replaceFile(sshdConfig, next, os.FileMode(change.Mode)); err != nil {
			return err
		}
	}
	sshd, err := findSSHD()
	if err != nil {
		return err
	}
	if out, err := exec.CommandContext(ctx, sshd, "-t").CombinedOutput(); err != nil {
		return fmt.Errorf("SSH 配置校验失败：%.512s", bytes.TrimSpace(out))
	}
	if out, err := exec.CommandContext(ctx, "systemctl", "reload", change.Unit).CombinedOutput(); err != nil {
		return fmt.Errorf("SSH 服务重载失败：%.512s", bytes.TrimSpace(out))
	}
	return nil
}

func replaceFile(name string, data []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(name), ".easy-deploy-write-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(mode); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), name)
}
