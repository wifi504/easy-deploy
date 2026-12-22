package hostsettings

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var aptSourceName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)
var aptSourceWord = regexp.MustCompile(`^[a-zA-Z0-9_./+-]{1,128}$`)
var aptKeyring = regexp.MustCompile(`^(/etc/apt/keyrings/|/usr/share/keyrings/)[a-zA-Z0-9_-][a-zA-Z0-9_.-]*\.(asc|gpg)$`)
var deb822SignedBy = regexp.MustCompile(`(?im)^Signed-By:[ \t]*([^ \t\r\n]+)[ \t]*\r?$`)
var listSignedBy = regexp.MustCompile(`(?i)(?:^|[ \t])signed-by=([^ \t]+)(?:[ \t]|$)`)
var aptOptions = regexp.MustCompile(`^[ \t]*deb(?:-src)?[ \t]+\[([^\]]*)\]`)
var aptURIField = regexp.MustCompile(`(?i)^URIs:[ \t]*(.*)`)
var aptSecuritySuite = regexp.MustCompile(`(?i)\b[a-z0-9]+-security\b`)

type APTSource struct {
	Name       string `json:"name"`
	Suite      string `json:"suite"`
	Components string `json:"components"`
	Keyring    string `json:"keyring"`
}

func thirdPartyAPTSource(address, keyring string) bool {
	u, err := url.Parse(address)
	if err != nil || !aptKeyring.MatchString(keyring) {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	for _, domain := range []string{"ubuntu.com", "debian.org", "canonical.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return false
		}
	}
	name := strings.ToLower(filepath.Base(keyring))
	for _, prefix := range []string{"ubuntu", "debian", "linuxmint", "kali", "raspbian", "raspberrypi", "pop-os"} {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	return !strings.Contains(name, "archive-keyring")
}

func addAPTRemovalRanges(content string, rows []Repository, deb822 bool) {
	start := 0
	end, rowIndex := 0, 0
	for _, line := range strings.SplitAfter(content, "\n") {
		end += len(line)
		if deb822 && strings.TrimRight(line, "\r\n") != "" && end < len(content) {
			continue
		}
		unit := content[start:end]
		firstRow := rowIndex
		for rowIndex < len(rows) && rows[rowIndex].offset < end {
			rowIndex++
		}
		keyrings := deb822SignedBy.FindAllStringSubmatch(unit, -1)
		uriCount := 1
		if deb822 {
			uriCount = countAPTURIs(unit)
		} else if options := aptOptions.FindStringSubmatch(unit); options != nil {
			keyrings = listSignedBy.FindAllStringSubmatch(options[1], -1)
		}
		if len(keyrings) != 1 || uriCount == 0 || aptSecuritySuite.MatchString(unit) {
			start = end
			continue
		}
		for i := firstRow; i < rowIndex; i++ {
			row := &rows[i]
			if !row.Editable || !thirdPartyAPTSource(row.original, keyrings[0][1]) {
				continue
			}
			row.Deletable = true
			row.removeStart, row.removeEnd = start, end
			if deb822 && uriCount > 1 {
				row.removeStart, row.removeEnd = row.offset, row.offset+len(row.original)
				lineStart := strings.LastIndex(content[:row.offset], "\n") + 1
				lineEnd := row.removeEnd
				if n := strings.IndexByte(content[lineEnd:], '\n'); n >= 0 {
					lineEnd += n + 1
				} else {
					lineEnd = len(content)
				}
				if strings.TrimSpace(content[lineStart:row.offset]+content[row.removeEnd:lineEnd]) == "" {
					row.removeStart, row.removeEnd = lineStart, lineEnd
				}
			}
		}
		start = end
	}
}

func countAPTURIs(unit string) int {
	count := 0
	reading := false
	for _, line := range strings.Split(unit, "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		if m := aptURIField.FindStringSubmatch(line); m != nil {
			reading = true
			count += len(strings.Fields(m[1]))
		} else if reading && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) {
			count += len(strings.Fields(line))
		} else {
			reading = false
		}
	}
	return count
}

func (s *Settings) addAPTSource(ctx context.Context, b packageBackend, address string, source APTSource) error {
	components := strings.Fields(source.Components)
	flat := strings.HasSuffix(source.Suite, "/")
	if !aptSourceName.MatchString(source.Name) || !aptSourceWord.MatchString(source.Suite) ||
		strings.HasPrefix(source.Suite, "/") || strings.Contains(source.Suite, "..") || flat != (len(components) == 0) {
		return errors.New("请输入有效的软件源名称、发行套件和组件，目录型套件须以 / 结尾并留空组件")
	}
	for _, component := range components {
		if !aptSourceWord.MatchString(component) || strings.Contains(component, "/") {
			return errors.New("请输入有效的软件源组件")
		}
	}
	u, _ := url.Parse(address)
	if !safeURL(address, false) || u == nil || u.RawQuery != "" || u.ForceQuery ||
		aptSecuritySuite.MatchString(source.Suite) || !thirdPartyAPTSource(address, source.Keyring) {
		return errors.New("请输入第三方软件源地址和专用的签名公钥文件路径")
	}
	if info, err := os.Lstat(source.Keyring); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0004 == 0 {
		return errors.New("签名公钥文件必须已存在且可供 APT 读取")
	}
	data := fmt.Sprintf("Types: deb\nURIs: %s\nSuites: %s\nSigned-By: %s\n", address, source.Suite, source.Keyring)
	if len(components) != 0 {
		data += "Components: " + strings.Join(components, " ") + "\n"
	}
	path := filepath.Join(b.sourceDir, "easy-deploy-"+source.Name+".sources")
	old, mode, err := regularConfig(path)
	if err != nil || len(strings.TrimSpace(string(old))) != 0 {
		return errors.New("同名软件源配置已存在")
	}
	next := []byte(data)
	if err := s.verifyMirror(ctx, b, Repository{path: path}, next); err != nil {
		return err
	}
	return s.saveAPTSource(ctx, b, path, old, next, mode)
}

func (s *Settings) deleteAPTSource(ctx context.Context, b packageBackend, id string) error {
	for _, r := range readRepositories(b) {
		if r.ID != id || !r.Deletable {
			continue
		}
		data, mode, err := regularConfig(r.path)
		if err != nil || mode == 0 {
			break
		}
		for _, current := range parseRepositories(r.path, string(data), b.name) {
			if current.ID == id && current.Deletable {
				next := []byte(string(data[:current.removeStart]) + string(data[current.removeEnd:]))
				return s.saveAPTSource(ctx, b, r.path, data, next, mode)
			}
		}
	}
	return errors.New("该软件源受保护或已变化，请刷新后重试")
}

func (s *Settings) saveAPTSource(ctx context.Context, b packageBackend, path string, old, next []byte, mode os.FileMode) error {
	latest, latestMode, err := regularConfig(path)
	if err != nil || latestMode != mode || string(latest) != string(old) {
		return errors.New("软件源文件已存在或发生变化，请刷新后重试")
	}
	if err := writeConfig(path, next, mode, mode == 0); err != nil {
		return errors.New("无法保存软件源配置")
	}
	if err := s.packageCommand(ctx, b.refresh, "软件索引刷新失败"); err != nil {
		latest, savedMode, readErr := regularConfig(path)
		if readErr != nil || savedMode == 0 || string(latest) != string(next) {
			return errors.New("索引刷新失败，软件源同时被其他程序修改，请检查当前配置")
		}
		return configError(rollbackConfig(path, old, mode), err.Error())
	}
	return nil
}
