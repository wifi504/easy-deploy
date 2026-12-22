package hostsettings

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Clock struct {
	Now                 time.Time `json:"now"`
	Available           bool      `json:"available"`
	Zone                string    `json:"zone"`
	ZoneAbbreviation    string    `json:"zoneAbbreviation,omitempty"`
	Zones               []string  `json:"zones"`
	CanSync             bool      `json:"canSync"`
	Sync                bool      `json:"sync"`
	Synchronized        bool      `json:"synchronized"`
	CanConfigureServers bool      `json:"canConfigureServers"`
	Servers             []string  `json:"servers"`
	Provider            string    `json:"provider"`
}

func properties(raw string) map[string]string {
	result := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		if name, value, ok := strings.Cut(line, "="); ok {
			result[name] = value
		}
	}
	return result
}

func (s *Settings) Clock(ctx context.Context) Clock {
	out := Clock{Now: time.Now().UTC()}
	if raw, err := s.run(ctx, "date", "+%Y-%m-%dT%H:%M:%S%:z %Z"); err == nil {
		value, abbreviation, _ := strings.Cut(strings.TrimSpace(raw), " ")
		if sample, err := time.Parse(time.RFC3339, value); err == nil {
			out.Now = sample
			out.ZoneAbbreviation = abbreviation
		}
	}
	if path, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		out.Zone, _ = strings.CutPrefix(filepath.ToSlash(path), "/usr/share/zoneinfo/")
		if out.Zone == filepath.ToSlash(path) {
			out.Zone = ""
		}
	}
	raw, err := s.run(ctx, "timedatectl", "show", "--all")
	if err != nil {
		return out
	}
	p := properties(raw)
	out.Available = len(p) != 0
	if zone := p["Timezone"]; zone != "" {
		out.Zone = zone
	}
	if zone, err := time.LoadLocation(out.Zone); out.Zone != "" && err == nil {
		out.Now = out.Now.In(zone)
		out.ZoneAbbreviation, _ = out.Now.Zone()
	}
	out.CanSync, out.Sync, out.Synchronized = p["CanNTP"] == "yes", p["NTP"] == "yes", p["NTPSynchronized"] == "yes"
	zones, _ := s.run(ctx, "timedatectl", "list-timezones", "--no-pager")
	out.Zones = strings.Fields(zones)
	for _, unit := range []string{"systemd-timesyncd.service", "chronyd.service", "chrony.service", "ntpsec.service", "ntpd.service"} {
		raw, err := s.run(ctx, "systemctl", "is-active", unit)
		if err == nil && strings.TrimSpace(raw) == "active" {
			out.Provider = unit
			break
		}
	}
	if out.Provider == "systemd-timesyncd.service" {
		out.CanConfigureServers = true
		raw, _ := s.run(ctx, "timedatectl", "show-timesync", "--all")
		out.Servers = strings.Fields(properties(raw)["SystemNTPServers"])
	}
	if out.Provider == "chronyd.service" || out.Provider == "chrony.service" {
		_, out.CanConfigureServers = chronySourcePath()
		if out.CanConfigureServers {
			raw, _ := s.run(ctx, "chronyc", "-n", "sources")
			for _, line := range strings.Split(raw, "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 2 && len(fields[0]) == 2 && (fields[0][0] == '^' || fields[0][0] == '=') {
					out.Servers = append(out.Servers, fields[1])
				}
			}
		}
	}
	return out
}

func chronySourcePath() (string, bool) {
	for _, config := range []string{"/etc/chrony/chrony.conf", "/etc/chrony.conf"} {
		raw, _, err := regularConfig(config)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(raw), "\n") {
			parts := strings.Fields(line)
			if len(parts) == 2 && parts[0] == "sourcedir" && (parts[1] == "/etc/chrony/sources.d" || parts[1] == "/etc/chrony.d") {
				if info, err := os.Stat(parts[1]); err == nil && info.IsDir() {
					return parts[1] + "/90-easy-deploy.sources", true
				}
			}
		}
	}
	return "", false
}

var hostname = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)

func validServers(values []string) bool {
	if len(values) == 0 || len(values) > 8 {
		return false
	}
	for _, value := range values {
		if len(value) > 253 {
			return false
		}
		if addr, err := netip.ParseAddr(value); err == nil && addr.Zone() == "" {
			continue
		}
		if !hostname.MatchString(value) || strings.Contains(value, "..") {
			return false
		}
	}
	return true
}

func (s *Settings) applyTime(ctx context.Context, a Action) error {
	switch a.Operation {
	case "time-zone":
		raw, err := s.run(ctx, "timedatectl", "list-timezones", "--no-pager")
		if err != nil || !strings.Contains("\n"+strings.TrimSpace(raw)+"\n", "\n"+a.Value+"\n") || strings.ContainsAny(a.Value, "\r\n\t ") {
			return errors.New("请选择系统支持的时区")
		}
		return s.command(ctx, "无法修改时区", "timedatectl", "set-timezone", "--", a.Value)
	case "time-sync":
		value := "false"
		if a.Enabled {
			value = "true"
		}
		return s.command(ctx, "无法切换时间同步服务", "timedatectl", "set-ntp", value)
	case "time-clock":
		raw, err := s.run(ctx, "timedatectl", "show", "--property=NTP", "--value")
		if err != nil || strings.TrimSpace(raw) != "no" {
			return errors.New("请先关闭自动同步")
		}
		if _, err := time.Parse("2006-01-02T15:04:05", a.Value); err != nil {
			return errors.New("无法识别服务器本地时间")
		}
		return s.command(ctx, "无法修改系统时间", "timedatectl", "set-time", "--", strings.Replace(a.Value, "T", " ", 1))
	case "time-servers":
		if !validServers(a.Servers) {
			return errors.New("请输入有效的 NTP 主机名或 IP 地址")
		}
		state := s.Clock(ctx)
		switch state.Provider {
		case "systemd-timesyncd.service":
			dir := "/etc/systemd/timesyncd.conf.d"
			if err := os.MkdirAll(dir, 0755); err != nil {
				return errors.New("无法创建 NTP 配置目录")
			}
			content := "[Time]\nNTP=\nNTP=" + strings.Join(a.Servers, " ") + "\n"
			return s.changeNTP(ctx, dir+"/90-easy-deploy.conf", content, state.Provider)
		case "chronyd.service", "chrony.service":
			path, ok := chronySourcePath()
			if !ok {
				break
			}
			var content strings.Builder
			for _, server := range a.Servers {
				content.WriteString("server " + server + " iburst\n")
			}
			return s.changeNTP(ctx, path, content.String(), state.Provider)
		}
		return errors.New("当前同步服务没有可安全修改的 NTP 配置入口")
	default:
		return errors.New("未知的时间操作")
	}
}

func (s *Settings) changeNTP(ctx context.Context, path, content, service string) error {
	old, mode, err := regularConfig(path)
	if err != nil || replaceConfig(path, []byte(content), mode) != nil {
		return errors.New("无法保存 NTP 配置")
	}
	if err := s.command(ctx, "无法重新加载 NTP 服务", "systemctl", "restart", service); err != nil {
		restoreErr := rollbackConfig(path, old, mode)
		if restoreErr == nil {
			recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			restoreErr = s.command(recoverCtx, "恢复同步服务失败", "systemctl", "restart", service)
		}
		return configError(restoreErr, "同步服务未接受新配置")
	}
	return nil
}
