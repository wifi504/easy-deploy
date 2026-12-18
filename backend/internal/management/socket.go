package management

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const socketMarker = "# Easy Deploy SSH 端口\n"

func activeSSHSocket(ctx context.Context) string {
	for _, name := range []string{"ssh.socket", "sshd.socket"} {
		if unitState(ctx, name) == "active" && socketProperty(ctx, name, "Id") == name {
			return name
		}
	}
	return ""
}

func socketProperty(ctx context.Context, unit, property string) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "show", "--value", "-p", property, unit).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func socketEndpoints(value string) ([]string, []string, error) {
	fields := strings.Fields(value)
	if len(fields) == 0 || len(fields)%2 != 0 {
		return nil, nil, errors.New("无法识别 SSH Socket 的监听地址")
	}
	var hosts, ports []string
	for i := 0; i < len(fields); i += 2 {
		host, port, err := net.SplitHostPort(fields[i])
		n, portErr := strconv.Atoi(port)
		if err != nil || portErr != nil || n < 1 || n > 65535 || fields[i+1] != "(Stream)" {
			return nil, nil, errors.New("SSH Socket 包含不支持的监听地址")
		}
		hosts = append(hosts, host)
		if !slices.Contains(ports, port) {
			ports = append(ports, port)
		}
	}
	return hosts, ports, nil
}

func socketDropIn(socket string) (string, error) {
	if socket != "ssh.socket" && socket != "sshd.socket" {
		return "", errors.New("未识别到可管理的 SSH Socket 单元")
	}
	return filepath.Join("/etc/systemd/system", socket+".d", "90-easy-deploy-port.conf"), nil
}

func readChangeConfig(change pendingChange) ([]byte, error) {
	if change.Socket == "" {
		return os.ReadFile(sshdConfig)
	}
	path, err := socketDropIn(change.Socket)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("SSH Socket 受管配置必须是普通文件")
	}
	return os.ReadFile(path)
}

func renderSocketPort(hosts []string, port string) []byte {
	var config strings.Builder
	config.WriteString(socketMarker + "[Socket]\nListenStream=\n")
	for _, host := range hosts {
		endpoint := net.JoinHostPort(host, port)
		if host == "*" || host == "::" {
			endpoint = port
		}
		fmt.Fprintf(&config, "ListenStream=%s\n", endpoint)
	}
	return []byte(config.String())
}

func (m *PolicyManager) applySocketPort(ctx context.Context, unit, socket string, number int) (time.Time, error) {
	triggers := strings.Fields(socketProperty(ctx, socket, "Triggers"))
	if len(triggers) != 1 || triggers[0] != socketProperty(ctx, unit, "Id") || socketProperty(ctx, socket, "Accept") != "no" {
		return time.Time{}, errors.New("当前 SSH Socket 使用自定义服务关联，请通过主机控制台修改端口")
	}
	unit = triggers[0]
	hosts, ports, err := socketEndpoints(socketProperty(ctx, socket, "Listen"))
	if err != nil {
		return time.Time{}, err
	}
	port := strconv.Itoa(number)
	if len(ports) == 1 && ports[0] == port {
		return time.Time{}, errors.New("SSH 已在此端口监听")
	}
	if !slices.Contains(ports, port) {
		for _, host := range hosts {
			if host == "*" {
				host = ""
			}
			listener, err := net.Listen("tcp", net.JoinHostPort(host, port))
			if err != nil {
				return time.Time{}, errors.New("新 SSH 端口已被占用或当前无法绑定")
			}
			listener.Close()
		}
	}
	change := pendingChange{Socket: socket, Unit: unit, Mode: 0644, Deadline: time.Now().Add(3 * time.Minute)}
	change.Original, err = readChangeConfig(change)
	if err != nil {
		return time.Time{}, err
	}
	if change.Original != nil && !bytes.HasPrefix(change.Original, []byte(socketMarker)) {
		return time.Time{}, errors.New("SSH Socket 配置文件由其他程序管理")
	}
	change.Trial = renderSocketPort(hosts, port)
	change.Final = change.Trial
	return m.begin(ctx, change)
}

func putSocketConfig(ctx context.Context, change pendingChange, expected, next []byte) error {
	path, err := socketDropIn(change.Socket)
	if err != nil {
		return err
	}
	if change.Unit != "ssh.service" && change.Unit != "sshd.service" {
		return errors.New("未识别到与 SSH Socket 关联的服务")
	}
	current, err := readChangeConfig(change)
	if err != nil || !bytes.Equal(current, expected) {
		return errors.New("SSH Socket 配置已被外部修改或无法读取")
	}
	if !bytes.Equal(current, next) {
		if next == nil {
			if err := os.Remove(path); err != nil {
				return err
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				return err
			}
			if err := replaceFile(path, next, 0644); err != nil {
				return err
			}
		}
	}
	if err := socketCommand(ctx, "daemon-reload"); err != nil {
		return err
	}
	if next != nil {
		hosts, ports, err := socketEndpoints(socketProperty(ctx, change.Socket, "Listen"))
		if err != nil || len(ports) != 1 || !bytes.Equal(next, renderSocketPort(hosts, ports[0])) {
			return errors.New("systemd 实际监听配置与预期不一致")
		}
	}
	if err := socketCommand(ctx, "stop", change.Socket, change.Unit); err != nil {
		return err
	}
	if err := socketCommand(ctx, "start", change.Socket); err != nil {
		return err
	}
	if unitState(ctx, change.Socket) != "active" {
		return errors.New("SSH Socket 未成功启动")
	}
	return nil
}

func socketCommand(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("应用 SSH Socket 配置失败（%s）：%.512s", args[0], bytes.TrimSpace(out))
	}
	return nil
}
