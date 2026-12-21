package systemservice

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var (
	ErrInvalidUnit = errors.New("无效的系统服务名称")
	ErrNotFound    = errors.New("系统服务不存在")
	ErrReadOnly    = errors.New("此系统服务仅供查看")
	unitName       = regexp.MustCompile(`^[a-zA-Z0-9_.:@\\-]+\.service$`)
)

type Unit struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Load        string   `json:"load"`
	Active      string   `json:"active"`
	Sub         string   `json:"sub"`
	Boot        string   `json:"boot"`
	Protected   bool     `json:"protected"`
	Aliases     []string `json:"aliases,omitempty"`
	Fragment    string   `json:"fragment,omitempty"`
	CanStart    bool     `json:"canStart,omitempty"`
	CanStop     bool     `json:"canStop,omitempty"`
}

func ValidName(name string) bool {
	return len(name) <= 255 && unitName.MatchString(name) && name[0] != '-' && !strings.HasSuffix(name, "@.service")
}

func command(ctx context.Context, binary string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "/usr/bin/"+binary, args...)
	cmd.Env = append(cmd.Environ(), "LC_ALL=C", "SYSTEMD_COLORS=0", "SYSTEMD_PAGER=cat")
	return cmd
}

func systemctl(ctx context.Context, args ...string) ([]byte, error) {
	return command(ctx, "systemctl", append([]string{"--system", "--no-pager", "--no-ask-password"}, args...)...).Output()
}

func List(ctx context.Context, query, active, boot string, offset, size int) ([]Unit, int, error) {
	files, err := systemctl(ctx, "list-unit-files", "--no-legend", "*.service")
	if err != nil {
		return nil, 0, fmt.Errorf("无法读取已安装的系统服务：%w", err)
	}
	loaded, err := systemctl(ctx, "list-units", "--type=service", "--all", "--plain", "--no-legend", "--full")
	if err != nil {
		return nil, 0, fmt.Errorf("无法读取系统服务运行状态：%w", err)
	}
	units := combineUnits(files, loaded)
	query = strings.ToLower(strings.TrimSpace(query))
	filtered := units[:0]
	for _, u := range units {
		if (query != "" && !strings.Contains(strings.ToLower(u.Name+" "+u.Description), query)) ||
			(active != "" && active != u.Active) || (boot != "" && boot != u.Boot) {
			continue
		}
		filtered = append(filtered, u)
	}
	total := len(filtered)
	offset = min(offset, total)
	return filtered[offset:min(offset+size+1, total)], total, nil
}

func combineUnits(files, loaded []byte) []Unit {
	m := map[string]Unit{}
	aliases := map[string]bool{}
	for _, line := range bytes.Split(files, []byte{'\n'}) {
		fields := strings.Fields(string(line))
		if len(fields) < 2 || !ValidName(fields[0]) {
			continue
		}
		name, boot := fields[0], fields[1]
		if boot == "alias" {
			aliases[name] = true
			continue
		}
		m[name] = Unit{Name: name, Active: "inactive", Boot: boot, Protected: isProtected(name)}
	}
	for _, line := range bytes.Split(loaded, []byte{'\n'}) {
		lineText := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(line)), "●"))
		fields := strings.Fields(lineText)
		if len(fields) < 4 || !ValidName(fields[0]) || aliases[fields[0]] {
			continue
		}
		name := fields[0]
		u := m[name]
		u.Name, u.Load, u.Active, u.Sub = name, fields[1], fields[2], fields[3]
		u.Description = strings.Join(fields[4:], " ")
		u.Protected = isProtected(name)
		if u.Boot == "" {
			u.Boot = "unknown"
		}
		m[name] = u
	}
	result := make([]Unit, 0, len(m))
	for _, u := range m {
		result = append(result, u)
	}
	slices.SortFunc(result, func(a, b Unit) int { return strings.Compare(a.Name, b.Name) })
	return result
}

func isProtected(name string) bool {
	base := strings.ToLower(strings.TrimSuffix(name, ".service"))
	if unit, _, ok := strings.Cut(base, "@"); ok {
		base = unit
	}
	switch base {
	case "ssh", "sshd", "dropbear", "systemd-networkd", "systemd-resolved", "network", "networking", "networkmanager",
		"networkmanager-dispatcher", "networkmanager-wait-online", "systemd-networkd-wait-online",
		"connman", "wicked", "wickedd", "wpa_supplicant", "iwd", "dhcpcd", "ufw", "firewalld", "nftables",
		"iptables", "ip6tables", "netfilter-persistent", "ebtables", "shorewall", "ferm", "csf", "tailscaled", "wg-quick", "openvpn", "openvpn-client", "openvpn-server":
		return true
	}
	return base == "easy-deploy" || strings.HasPrefix(base, "easy-deploy-") || strings.HasPrefix(base, "netplan-") || strings.HasPrefix(base, "wickedd-")
}

func Detail(ctx context.Context, name string) (Unit, error) {
	if !ValidName(name) {
		return Unit{}, ErrInvalidUnit
	}
	args := []string{"show", "--property=Id,Names,Description,LoadState,ActiveState,SubState,UnitFileState,FragmentPath,CanStart,CanStop", "--", name}
	raw, err := systemctl(ctx, args...)
	if err != nil && len(raw) == 0 {
		return Unit{}, fmt.Errorf("无法读取系统服务：%w", err)
	}
	data := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			data[key] = value
		}
	}
	actual := data["Id"]
	if !ValidName(actual) || data["LoadState"] == "" || data["LoadState"] == "not-found" {
		return Unit{}, ErrNotFound
	}
	if err != nil {
		return Unit{}, fmt.Errorf("无法读取系统服务：%w", err)
	}
	names := strings.Fields(data["Names"])
	names = slices.DeleteFunc(names, func(alias string) bool { return alias == actual })
	protected := isProtected(actual) || isProtected(name) || slices.ContainsFunc(names, isProtected)
	return Unit{
		Name: actual, Description: data["Description"], Load: data["LoadState"], Active: data["ActiveState"], Sub: data["SubState"],
		Boot: data["UnitFileState"], Protected: protected, Aliases: names, Fragment: data["FragmentPath"],
		CanStart: data["CanStart"] == "yes", CanStop: data["CanStop"] == "yes",
	}, nil
}

var Actions = map[string]string{
	"start": "启动服务", "stop": "停止服务", "restart": "重启服务", "enable": "开启开机自启", "disable": "关闭开机自启",
}

func Mutate(ctx context.Context, unit Unit, operation string) error {
	if unit.Protected {
		return ErrReadOnly
	}
	allowed := false
	switch operation {
	case "start":
		allowed = unit.CanStart && unit.Load == "loaded"
	case "stop":
		allowed = unit.CanStop
	case "restart":
		allowed = unit.CanStart && unit.CanStop && unit.Load == "loaded"
	case "enable":
		allowed = unit.Boot == "disabled" || unit.Boot == "enabled-runtime"
	case "disable":
		allowed = unit.Boot == "enabled" || unit.Boot == "enabled-runtime"
	}
	if !allowed || !ValidName(unit.Name) {
		return errors.New("当前服务状态不支持此操作")
	}
	_, err := systemctl(ctx, operation, "--", unit.Name)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return errors.New("系统服务操作超时，请刷新查看实际状态")
	}
	if failure, ok := err.(*exec.ExitError); ok {
		msg := strings.Join(strings.FieldsFunc(string(failure.Stderr), func(r rune) bool {
			return unicode.IsControl(r) || unicode.IsSpace(r)
		}), " ")
		if text := []rune(msg); len(text) > 240 {
			msg = string(text[:240]) + "…"
		}
		if msg != "" {
			return fmt.Errorf("systemd 操作失败：%s", msg)
		}
	}
	return errors.New("systemd 操作失败")
}

func ReadUnitFiles(ctx context.Context, unit Unit) (string, error) {
	if !ValidName(unit.Name) || unit.Fragment == "" {
		return "", ErrNotFound
	}
	const limit = 256 * 1024
	cmd := command(ctx, "systemctl", "--system", "--no-pager", "--no-ask-password", "cat", "--", unit.Name)
	output, err := cmd.StdoutPipe()
	if err != nil {
		return "", errors.New("无法读取单元文件")
	}
	if err := cmd.Start(); err != nil {
		return "", errors.New("无法读取单元文件")
	}
	content, err := io.ReadAll(io.LimitReader(output, limit+1))
	if err != nil || len(content) > limit {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if len(content) > limit {
			return "", errors.New("单元文件内容超过 256 KiB，无法在面板中显示")
		}
		return "", errors.New("无法读取单元文件")
	}
	if err := cmd.Wait(); err != nil {
		return "", errors.New("无法读取单元文件")
	}
	return string(content), nil
}
