package hostsettings

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"time"
)

type Host struct {
	MOTD            string   `json:"motd"`
	MOTDError       string   `json:"motdError,omitempty"`
	Hostname        string   `json:"hostname"`
	CanHostname     bool     `json:"canHostname"`
	DNS             []string `json:"dns"`
	DNSConfigured   []string `json:"dnsConfigured"`
	CanDNS          bool     `json:"canDNS"`
	DNSProvider     string   `json:"dnsProvider"`
	CanProxy        bool     `json:"canProxy"`
	ProxyConfigured bool     `json:"proxyConfigured"`
	NoProxy         string   `json:"noProxy"`
}

const dnsPath = "/etc/systemd/resolved.conf.d/90-easy-deploy.conf"
const nmDNSPath = "/etc/NetworkManager/conf.d/90-easy-deploy-dns.conf"
const environmentPath = "/etc/environment"
const proxyBegin = "# Easy Deploy proxy begin"
const proxyEnd = "# Easy Deploy proxy end"

func (s *Settings) Host(ctx context.Context) Host {
	var h Host
	raw, err := s.run(ctx, "hostnamectl", "--static")
	h.Hostname = strings.TrimSpace(raw)
	h.CanHostname = err == nil
	if raw, err := s.run(ctx, "resolvectl", "dns"); err == nil {
		h.CanDNS = true
		h.DNSProvider = "systemd-resolved"
		for _, line := range strings.Split(raw, "\n") {
			if _, values, ok := strings.Cut(line, ":"); ok {
				h.DNS = append(h.DNS, strings.Fields(values)...)
			}
		}
		settings, _, _ := regularConfig(dnsPath)
		h.DNSConfigured = strings.Fields(sectionValue(string(settings), "Resolve", "DNS"))
	} else {
		h.DNSProvider = "resolv.conf"
		if raw, err := os.ReadFile("/etc/resolv.conf"); err == nil {
			for _, line := range strings.Split(string(raw), "\n") {
				parts := strings.Fields(line)
				if len(parts) >= 2 && parts[0] == "nameserver" {
					h.DNS = append(h.DNS, parts[1])
				}
			}
		}
		if target, err := os.Readlink("/etc/resolv.conf"); err == nil &&
			(target == "/run/NetworkManager/resolv.conf" || target == "../run/NetworkManager/resolv.conf") {
			if raw, err := s.run(ctx, "nmcli", "-t", "-f", "RUNNING", "general"); err == nil && strings.TrimSpace(raw) == "running" {
				h.CanDNS, h.DNSProvider = true, "NetworkManager"
				config, _, _ := regularConfig(nmDNSPath)
				value := sectionValue(string(config), "global-dns-domain-*", "servers")
				h.DNSConfigured = strings.FieldsFunc(value, func(r rune) bool { return r == ',' })
			}
		}
	}
	data, _, err := regularConfig(environmentPath)
	h.CanProxy = err == nil
	for _, line := range strings.Split(string(data), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "http_proxy", "https_proxy":
			h.ProxyConfigured = h.ProxyConfigured || strings.Trim(value, " \"'") != ""
		case "no_proxy":
			value = strings.Trim(value, " \"'")
			if noProxyPattern.MatchString(value) {
				h.NoProxy = value
			}
		}
	}
	h.MOTD, err = readMOTD(motdPath)
	if err != nil {
		h.MOTDError = err.Error()
	}
	return h
}

var noProxyPattern = regexp.MustCompile(`^[a-zA-Z0-9._*,[:space:]%:/\[\]-]*$`)

func setSystemProxy(a Action) error {
	if (a.Value != "" && (!safeURL(a.Value, true) || strings.Contains(a.Value, "'"))) || !noProxyPattern.MatchString(a.ID) || strings.ContainsAny(a.ID, "\r\n\t") || len(a.ID) > 1024 {
		return errors.New("代理地址或排除列表格式无效")
	}
	old, mode, err := regularConfig(environmentPath)
	if err != nil {
		return errors.New("无法读取系统代理配置")
	}
	raw := string(old)
	start, end := strings.Index(raw, proxyBegin), strings.Index(raw, proxyEnd)
	if (start < 0) != (end < 0) || (start >= 0 && end < start) {
		return errors.New("已有代理配置标记不完整")
	}
	if start >= 0 {
		raw = raw[:start] + strings.TrimPrefix(raw[end+len(proxyEnd):], "\n")
	}
	for _, line := range strings.Split(raw, "\n") {
		key, _, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "http_proxy", "https_proxy", "no_proxy":
			return errors.New("系统代理由现有配置管理，请先移除外部设置")
		}
	}
	if a.Value != "" {
		if mode != 0 && mode&0077 != 0 {
			u := strings.SplitN(a.Value, "://", 2)
			if len(u) == 2 && strings.Contains(strings.SplitN(u[1], "/", 2)[0], "@") {
				return errors.New("系统代理文件对本机用户可读，不能保存代理凭据")
			}
		}
		// PAM 环境文件可能向所有用户公开，只接受无凭据的代理。
		if !safeURL(a.Value, false) || strings.Contains(a.Value, "$") {
			return errors.New("系统代理仅支持无凭据的地址")
		}
		raw = strings.TrimRight(raw, "\n") + "\n" + proxyBegin + "\n" +
			"http_proxy=\"" + a.Value + "\"\nhttps_proxy=\"" + a.Value + "\"\n" +
			"HTTP_PROXY=\"" + a.Value + "\"\nHTTPS_PROXY=\"" + a.Value + "\"\n" +
			"no_proxy=\"" + a.ID + "\"\nNO_PROXY=\"" + a.ID + "\"\n" + proxyEnd + "\n"
	}
	if replaceConfig(environmentPath, []byte(raw), mode) != nil {
		return errors.New("无法保存系统代理")
	}
	return nil
}

func (s *Settings) applyHost(ctx context.Context, a Action) error {
	switch a.Operation {
	case "host-name":
		if len(a.Value) > 64 || !hostname.MatchString(a.Value) || strings.Contains(a.Value, "..") {
			return errors.New("请输入有效的主机名")
		}
		return s.command(ctx, "无法修改静态主机名", "hostnamectl", "--static", "set-hostname", "--", a.Value)
	case "host-motd-add", "host-motd-edit", "host-motd-delete", "host-motd-toggle":
		return s.applyMOTDScript(ctx, a)
	case "host-motd-static-add", "host-motd-static-edit", "host-motd-static-delete", "host-motd-static-convert":
		return s.applyStaticMOTD(ctx, a)
	case "host-proxy":
		return setSystemProxy(a)
	case "host-dns":
		if len(a.Servers) > 8 {
			return errors.New("最多可指定 8 个 DNS 服务器")
		}
		for _, value := range a.Servers {
			addr, err := netip.ParseAddr(value)
			if err != nil || addr.Zone() != "" || addr.IsUnspecified() || addr.IsMulticast() {
				return errors.New("请输入有效的 DNS 服务器 IP 地址")
			}
		}
		host := s.Host(ctx)
		if !host.CanDNS {
			return errors.New("无法确认当前系统的全局 DNS 配置归属")
		}
		return s.changeDNS(ctx, host.DNSProvider, a.Servers)
	default:
		return errors.New("未知的主机操作")
	}
}

func (s *Settings) changeDNS(ctx context.Context, provider string, servers []string) error {
	dir, path := "/etc/systemd/resolved.conf.d", dnsPath
	reload := []string{"systemctl", "restart", "systemd-resolved.service"}
	content := "[Resolve]\nDNS=\nDNS=" + strings.Join(servers, " ") + "\n"
	if provider == "NetworkManager" {
		dir, path = "/etc/NetworkManager/conf.d", nmDNSPath
		reload = []string{"nmcli", "general", "reload", "conf", "dns-rc"}
		content = "[global-dns-domain-*]\nservers=" + strings.Join(servers, ",") + "\n"
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return errors.New("无法创建 DNS 配置目录")
	}
	old, mode, err := regularConfig(path)
	if err != nil {
		return errors.New("无法读取 DNS 配置")
	}
	// 只在改动前可解析时才要求公网探测成功，以兼容内网服务器。
	probe, cancelProbe := context.WithTimeout(ctx, 5*time.Second)
	verify := s.command(probe, "DNS 查询失败", "getent", "ahosts", "github.com") == nil
	cancelProbe()
	if len(servers) == 0 {
		if mode == 0 {
			return nil
		}
		err = os.Remove(path)
	} else {
		err = replaceConfig(path, []byte(content), mode)
	}
	if err != nil {
		return errors.New("无法保存 DNS 配置")
	}
	change, cancelChange := context.WithTimeout(ctx, 15*time.Second)
	err = s.packageCommand(change, reload, "无法重载 DNS 服务")
	if err == nil && verify {
		err = s.command(change, "DNS 验证失败", "getent", "ahosts", "github.com")
	}
	cancelChange()
	if err == nil {
		return nil
	}
	restore := rollbackConfig(path, old, mode)
	if restore == nil {
		recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		restore = s.packageCommand(recoverCtx, reload, "无法恢复 DNS 服务")
	}
	return configError(restore, err.Error())
}
