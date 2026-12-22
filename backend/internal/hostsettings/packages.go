package hostsettings

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Repository struct {
	ID                     string `json:"id"`
	Name                   string `json:"name"`
	Kind                   string `json:"kind"`
	URL                    string `json:"url"`
	Deletable              bool   `json:"deletable"`
	removeStart, removeEnd int
	Editable               bool `json:"editable"`
	path                   string
	offset                 int
	original               string
}

type Packages struct {
	Engine          string       `json:"engine"`
	Repositories    []Repository `json:"-"`
	CanAddSource    bool         `json:"canAddSource"`
	CanMirror       bool         `json:"canMirror"`
	CanClean        bool         `json:"canClean"`
	CanProxy        bool         `json:"canProxy"`
	ProxyConfigured bool         `json:"proxyConfigured"`
	CanUpdate       bool         `json:"canUpdate"`
	AutoUpdate      bool         `json:"autoUpdate"`
}

type packageBackend struct {
	name           string
	refresh, clean []string
	sourceDir      string
	proxyPath      string
	configPath     string
	timer          string
	globs          []string
}

func (s *Settings) packageBackend(ctx context.Context) packageBackend {
	raw, _, _ := regularConfig("/etc/os-release")
	if len(raw) == 0 {
		raw, _, _ = regularConfig("/usr/lib/os-release")
	}
	p := properties(string(raw))
	id := strings.Trim(p["ID"], "'\"")
	like := strings.Fields(strings.Trim(p["ID_LIKE"], "'\""))
	switch {
	case id == "debian" || id == "ubuntu" || slices.Contains(like, "debian"):
		return packageBackend{name: "APT", refresh: []string{"apt-get", "-o", "APT::Update::Error-Mode=any", "update"}, clean: []string{"apt-get", "clean"},
			sourceDir: "/etc/apt/sources.list.d", proxyPath: "/etc/apt/apt.conf.d/90easy-deploy-proxy", configPath: "/etc/apt/apt.conf.d/99easy-deploy-security-updates", timer: "apt-daily-upgrade.timer",
			globs: []string{"/etc/apt/sources.list", "/etc/apt/sources.list.d/*.list", "/etc/apt/sources.list.d/*.sources"}}
	case strings.HasPrefix(id, "opensuse") || id == "sles" || slices.Contains(like, "suse"):
		return packageBackend{name: "Zypper", refresh: []string{"zypper", "--non-interactive", "refresh"}, clean: []string{"zypper", "--non-interactive", "clean", "--packages"}, globs: []string{"/etc/zypp/repos.d/*.repo"}}
	case id == "arch" || slices.Contains(like, "arch"):
		return packageBackend{name: "Pacman", clean: []string{"paccache", "--remove"}, globs: []string{"/etc/pacman.d/mirrorlist"}}
	case id == "alpine":
		return packageBackend{name: "APK", refresh: []string{"apk", "update"}, clean: []string{"apk", "cache", "clean"}, globs: []string{"/etc/apk/repositories"}}
	case id == "fedora" || id == "rhel" || id == "rocky" || id == "almalinux" || id == "centos" || id == "ol" || id == "amzn" || slices.Contains(like, "fedora") || slices.Contains(like, "rhel"):
		b := packageBackend{name: "DNF", refresh: []string{"dnf", "--refresh", "--setopt=*.skip_if_unavailable=False", "makecache"}, clean: []string{"dnf", "clean", "packages"},
			proxyPath: "/etc/dnf/dnf.conf", configPath: "/etc/dnf/automatic.conf", timer: "dnf-automatic-install.timer", globs: []string{"/etc/yum.repos.d/*.repo"}}
		if raw, err := s.run(ctx, "dnf", "--version"); err == nil && strings.Contains(strings.ToLower(raw), "dnf5") {
			b.timer = "dnf5-automatic.timer"
		}
		return b
	}
	return packageBackend{}
}

func (s *Settings) Packages(ctx context.Context) Packages {
	b := s.packageBackend(ctx)
	out := Packages{Engine: b.name, CanAddSource: b.sourceDir != "", Repositories: readRepositories(b), CanMirror: len(b.refresh) > 0, CanClean: len(b.clean) > 0, CanProxy: b.proxyPath != ""}
	if b.proxyPath != "" {
		data, _, _ := regularConfig(b.proxyPath)
		if b.name == "APT" {
			raw, _ := s.run(ctx, "apt-config", "dump")
			for _, line := range strings.Split(raw, "\n") {
				key, value, found := strings.Cut(line, " ")
				if found && (key == "Acquire::http::Proxy" || key == "Acquire::https::Proxy") {
					proxy := strings.Trim(value, " ;\"")
					out.ProxyConfigured = out.ProxyConfigured || (proxy != "" && !strings.EqualFold(proxy, "DIRECT"))
				}
			}
		} else {
			out.ProxyConfigured = sectionValue(string(data), "main", "proxy") != ""
		}
	}
	if b.timer != "" {
		raw, err := s.run(ctx, "systemctl", "show", b.timer, "--property=LoadState,UnitFileState")
		p := properties(raw)
		if err == nil && p["LoadState"] == "loaded" && (b.name != "APT" || unattendedAvailable()) {
			out.CanUpdate = true
			if b.name == "APT" {
				config, _ := s.run(ctx, "apt-config", "dump")
				out.AutoUpdate = strings.Contains(config, "APT::Periodic::Unattended-Upgrade \"1\";") && (p["UnitFileState"] == "enabled" || p["UnitFileState"] == "enabled-runtime")
			} else {
				config, _, _ := regularConfig(b.configPath)
				out.AutoUpdate = sectionValue(string(config), "commands", "upgrade_type") == "security" && (p["UnitFileState"] == "enabled" || p["UnitFileState"] == "enabled-runtime")
			}
		}
	}
	return out
}

var aptLine = regexp.MustCompile(`^\s*deb(?:-src)?\s+(?:\[[^\]]*\]\s+)?(\S+)`)
var deb822URI = regexp.MustCompile(`(?i)^URIs:[ \t]*([^\r\n]*)`)
var repoINIURL = regexp.MustCompile(`(?i)^\s*(baseurl|mirrorlist|metalink|Server)\s*=\s*(\S+)`)
var urlWord = regexp.MustCompile(`\S+`)

func readRepositories(b packageBackend) []Repository {
	items := []Repository{}
	for _, glob := range b.globs {
		paths, _ := filepath.Glob(glob)
		for _, path := range paths {
			data, _, err := regularConfig(path)
			if err != nil || len(data) == 0 {
				continue
			}
			items = append(items, parseRepositories(path, string(data), b.name)...)
		}
	}
	return items
}

func parseRepositories(path, content, engine string) []Repository {
	var rows []Repository
	offset, uriBlock := 0, false
	section := filepath.Base(path)
	appendURL := func(line string, start, end int, kind string) {
		value := line[start:end]
		u, err := url.Parse(value)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return
		}
		editable := u.User == nil && u.RawQuery == "" && u.Fragment == ""
		u.User = nil
		u.RawQuery, u.Fragment = "", ""
		id := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%s", path, offset+start, content))))
		rows = append(rows, Repository{ID: id, Name: section, Kind: kind, URL: u.String(), Editable: editable, path: path, offset: offset + start, original: value})
	}
	for _, line := range strings.SplitAfter(content, "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case engine == "APT" && strings.HasSuffix(path, ".sources"):
			m := deb822URI.FindStringSubmatchIndex(line)
			if m != nil {
				uriBlock = true
				for _, i := range urlWord.FindAllStringIndex(line[m[2]:m[3]], -1) {
					appendURL(line, m[2]+i[0], m[2]+i[1], "URI")
				}
			} else if uriBlock && trimmed != "" && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) && !strings.HasPrefix(trimmed, "#") {
				for _, i := range urlWord.FindAllStringIndex(line, -1) {
					appendURL(line, i[0], i[1], "URI")
				}
			} else {
				uriBlock = false
			}
		case engine == "APT":
			if m := aptLine.FindStringSubmatchIndex(line); m != nil {
				appendURL(line, m[2], m[3], "URI")
			}
		case engine == "APK":
			words := urlWord.FindAllStringIndex(line, 2)
			if len(words) > 0 && !strings.HasPrefix(trimmed, "#") {
				i := words[0]
				if strings.HasPrefix(trimmed, "@") && len(words) == 2 {
					i = words[1]
				}
				appendURL(line, i[0], i[1], "URI")
			}
		default:
			if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
				section = strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
			} else if m := repoINIURL.FindStringSubmatchIndex(line); m != nil {
				appendURL(line, m[4], m[5], line[m[2]:m[3]])
			}
		}
		offset += len(line)
	}
	if engine == "APT" {
		addAPTRemovalRanges(content, rows, strings.HasSuffix(path, ".sources"))
	}
	return rows
}

func safeURL(value string, proxy bool) bool {
	if len(value) > 2048 || strings.ContainsAny(value, "\r\n\t \"\\;") {
		return false
	}
	u, err := url.Parse(value)
	return err == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") && u.Fragment == "" &&
		((proxy && u.RawQuery == "") || (!proxy && u.User == nil))
}

func (s *Settings) packageCommand(ctx context.Context, args []string, message string) error {
	if len(args) == 0 {
		return errors.New("当前包管理器不提供此操作")
	}
	return s.command(ctx, message, args[0], args[1:]...)
}

func (s *Settings) applyPackage(ctx context.Context, a Action) error {
	b := s.packageBackend(ctx)
	switch a.Operation {
	case "package-refresh":
		return s.packageCommand(ctx, b.refresh, "软件索引刷新失败")
	case "package-clean":
		return s.packageCommand(ctx, b.clean, "软件包缓存清理失败")
	case "package-source-add":
		if b.sourceDir != "" {
			return s.addAPTSource(ctx, b, a.Value, a.Source)
		}
		return errors.New("当前包管理器不支持新增软件源")
	case "package-source-delete":
		if b.sourceDir != "" {
			return s.deleteAPTSource(ctx, b, a.ID)
		}
		return errors.New("当前包管理器不支持删除软件源")
	case "package-mirror":
		if !safeURL(a.Value, false) || len(b.refresh) == 0 {
			return errors.New("请输入可验证的 HTTP 或 HTTPS 软件源地址")
		}
		return s.changeMirror(ctx, b, a)
	case "package-proxy":
		if b.proxyPath == "" {
			return errors.New("当前包管理器不支持配置代理")
		}
		value, err := packageProxyURL(a.Value, a.ProxyUsername, a.ProxyPassword)
		if err != nil {
			return err
		}
		return setProxy(b, value)
	case "package-updates":
		return s.setUpdates(ctx, b, a.Enabled)
	default:
		return errors.New("未知的软件包设置操作")
	}
}

func (s *Settings) changeMirror(ctx context.Context, b packageBackend, a Action) error {
	for _, r := range readRepositories(b) {
		if r.ID != a.ID || !r.Editable {
			continue
		}
		data, mode, err := regularConfig(r.path)
		if err != nil || mode == 0 {
			return errors.New("无法读取软件源配置")
		}
		// 用整份文件生成的 ID 避免覆盖列表读取后发生的修改。
		var current Repository
		for _, candidate := range parseRepositories(r.path, string(data), b.name) {
			if candidate.ID == a.ID {
				current = candidate
				break
			}
		}
		if current.ID == "" {
			break
		}
		last := current.offset + len(current.original)
		next := []byte(string(data[:current.offset]) + a.Value + string(data[last:]))
		if err := s.verifyMirror(ctx, b, r, next); err != nil {
			return err
		}
		latest, _, err := regularConfig(r.path)
		if err != nil || string(latest) != string(data) {
			break
		}
		if replaceConfig(r.path, next, mode) != nil {
			return errors.New("无法保存软件源")
		}
		if err := s.packageCommand(ctx, b.refresh, "新软件源未通过索引刷新"); err != nil {
			latest, _, readErr := regularConfig(r.path)
			if readErr != nil || string(latest) != string(next) {
				return errors.New("索引刷新失败，软件源同时被其他程序修改，请检查当前配置")
			}
			return configError(rollbackConfig(r.path, data, mode), err.Error())
		}
		return nil
	}
	return errors.New("软件源配置已变化，请刷新后重试")
}

func packageProxyURL(address, username, password string) (string, error) {
	hasAuth := username != "" || password != ""
	if address == "" && !hasAuth {
		return "", nil
	}
	parsed, err := url.Parse(address)
	if err != nil || !safeURL(address, true) || parsed.User != nil {
		return "", errors.New("请输入不含认证信息的 HTTP 或 HTTPS 代理地址")
	}
	if hasAuth {
		if strings.TrimSpace(username) == "" || password == "" || len(username) > 256 || len(password) > 1024 ||
			strings.ContainsAny(username+password, "\r\n\x00") {
			return "", errors.New("代理认证需要有效的用户名和密码")
		}
		parsed.User = url.UserPassword(username, password)
	}
	return parsed.String(), nil
}

func setProxy(b packageBackend, value string) error {
	data, mode, err := regularConfig(b.proxyPath)
	if err != nil {
		return errors.New("无法读取代理配置")
	}
	var next string
	if b.name == "APT" {
		if value == "" {
			next = "Acquire::http::Proxy \"DIRECT\";\nAcquire::https::Proxy \"DIRECT\";\n"
		} else {
			next = fmt.Sprintf("Acquire::http::Proxy %q;\nAcquire::https::Proxy %q;\n", value, value)
			mode = 0600
		}
	} else {
		next = setSectionValue(string(data), "main", "proxy", value)
		if value != "" {
			mode = 0600
		}
	}
	if replaceConfig(b.proxyPath, []byte(next), mode) != nil {
		return errors.New("无法保存代理设置")
	}
	return nil
}

func sectionValue(raw, section, key string) string {
	inside := false
	value := ""
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			inside = line == "["+section+"]"
		}
		if k, v, ok := strings.Cut(line, "="); inside && ok && strings.EqualFold(strings.TrimSpace(k), key) {
			value = strings.TrimSpace(v)
		}
	}
	return value
}

func setSectionValue(raw, section, key, value string) string {
	lines := strings.Split(raw, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) != "["+section+"]" {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(strings.TrimSpace(lines[j]), "[") {
				break
			}
			if k, _, ok := strings.Cut(lines[j], "="); ok && strings.EqualFold(strings.TrimSpace(k), key) {
				lines[j] = key + "=" + value
				return strings.Join(lines, "\n")
			}
		}
		return strings.Join(slices.Insert(lines, i+1, key+"="+value), "\n")
	}
	return strings.TrimRight(raw, "\n") + "\n[" + section + "]\n" + key + "=" + value + "\n"
}

func unattendedAvailable() bool {
	info, err := os.Stat("/usr/bin/unattended-upgrade")
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}

func (s *Settings) setUpdates(ctx context.Context, b packageBackend, enable bool) error {
	status := s.Packages(ctx)
	if !status.CanUpdate {
		return errors.New("主机没有可用的自动安全更新服务")
	}
	old, mode, err := regularConfig(b.configPath)
	if err != nil {
		return errors.New("无法读取自动更新配置")
	}
	var next string
	if b.name == "APT" {
		next = "APT::Periodic::Unattended-Upgrade \"0\";\n"
		if enable {
			next = "APT::Periodic::Update-Package-Lists \"1\";\nAPT::Periodic::Unattended-Upgrade \"1\";\n" +
				"#clear Unattended-Upgrade::Allowed-Origins;\n#clear Unattended-Upgrade::Origins-Pattern;\n" +
				"Unattended-Upgrade::Origins-Pattern {\n \"origin=Ubuntu,archive=${distro_codename}-security\";\n \"origin=Debian,codename=${distro_codename}-security\";\n};\n"
		}
	} else {
		next = setSectionValue(string(old), "commands", "upgrade_type", "security")
		value := "no"
		if enable {
			value = "yes"
		}
		next = setSectionValue(next, "commands", "apply_updates", value)
	}
	if replaceConfig(b.configPath, []byte(next), mode) != nil {
		return errors.New("无法保存自动更新策略")
	}
	verb := "disable"
	if enable {
		verb = "enable"
	}
	if err := s.command(ctx, "自动更新计时器未能应用变更", "systemctl", verb, "--now", b.timer); err != nil {
		restoreErr := rollbackConfig(b.configPath, old, mode)
		if restoreErr == nil {
			recoverCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			revert := "disable"
			if status.AutoUpdate {
				revert = "enable"
			}
			restoreErr = s.command(recoverCtx, "无法恢复自动更新计时器", "systemctl", revert, "--now", b.timer)
		}
		return configError(restoreErr, err.Error())
	}
	return nil
}
