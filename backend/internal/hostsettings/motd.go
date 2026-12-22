package hostsettings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const motdPath = "/etc/motd.d/90-easy-deploy"
const maxMOTDBytes = 3 * 1024

func readMOTD(path string) (string, error) {
	if info, err := os.Lstat(filepath.Dir(path)); err == nil {
		if !info.IsDir() {
			return "", errors.New("MOTD 配置目录不是普通目录")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("无法访问 MOTD 配置目录")
	}
	raw, _, err := regularConfig(path)
	if err != nil {
		return "", errors.New("无法读取 MOTD 配置")
	}
	if !utf8.Valid(raw) {
		return "", errors.New("MOTD 配置不是 UTF-8 文本")
	}
	return string(raw), nil
}

func (s *Settings) applyStaticMOTD(ctx context.Context, a Action) error {
	if a.Operation == "host-motd-static-add" {
		if !motdStaticName.MatchString(a.Name) || strings.TrimSpace(a.Value) == "" {
			return errors.New("请输入有效的名称和非空登录提示")
		}
		return createStaticMOTD(filepath.Dir(motdPath), a.Name, a.Value)
	}
	state := s.MOTD(ctx)
	for _, item := range state.Items {
		if item.ID != a.ID || item.Script || !item.Managed {
			continue
		}
		switch a.Operation {
		case "host-motd-static-convert":
			if !state.Dynamic {
				return errors.New("服务器未提供兼容的动态 MOTD")
			}
			return convertStaticMOTD(item.path, motdScripts, a.Name)
		case "host-motd-static-delete":
			return deleteStaticMOTD(item.path)
		case "host-motd-static-edit":
			if strings.TrimSpace(a.Value) == "" {
				return errors.New("请输入非空登录提示")
			}
			if a.Name == item.Name {
				return saveMOTD(item.path, a.Value, false)
			}
			if !motdStaticName.MatchString(a.Name) {
				return errors.New("请输入有效的提示名称")
			}
			dir := filepath.Dir(item.path)
			if err := createStaticMOTD(dir, a.Name, a.Value); err != nil {
				return err
			}
			if err := os.Remove(item.path); err != nil {
				return configError(deleteStaticMOTD(filepath.Join(dir, a.Name)), "无法移除旧静态提示")
			}
			return clearStaticMOTDMarker(item.path)
		}
	}
	return errors.New("找不到可编辑的自定义静态提示")
}

func convertStaticMOTD(path, scriptDir, name string) error {
	if !motdName.MatchString(name) {
		return errors.New("请输入类似 05-banner 的脚本名称")
	}
	value, err := readMOTD(path)
	if err != nil {
		return err
	}
	if strings.TrimSpace(value) == "" {
		return errors.New("静态提示为空或已被移除")
	}
	source, err := motdScriptSource(staticMOTDShell(value))
	if err != nil {
		return err
	}
	dest := filepath.Join(scriptDir, name)
	if _, err := os.Lstat(dest + motdDisabledSuffix); !errors.Is(err, os.ErrNotExist) {
		return errors.New("已存在同名的停用脚本")
	}
	if err := writeConfig(dest, []byte(source), 0755, true); err != nil {
		return errors.New("无法保存 Shell 脚本，请检查是否存在同名文件")
	}
	if err := os.Remove(path); err != nil {
		return configError(os.Remove(dest), "无法移除原静态提示")
	}
	return clearStaticMOTDMarker(path)
}

func staticMOTDShell(value string) string {
	delimiter := "MOTD_EOF"
	lines := strings.Split(value, "\n")
	for slices.Contains(lines, delimiter) {
		delimiter += "_"
	}
	opener := "cat <<'" + delimiter + "'\n"
	if strings.HasSuffix(value, "\n") {
		return "#!/bin/sh\n" + opener + value + delimiter + "\n"
	}
	// 原文没有结尾换行时，用命令替换去掉 here-document 补上的换行。
	return "#!/bin/sh\nmotd=$(\n" + opener + value + "\n" + delimiter + "\n)\nprintf '%s' \"$motd\"\n"
}

func deleteStaticMOTD(path string) error {
	if err := saveMOTD(path, "", false); err != nil {
		return err
	}
	return clearStaticMOTDMarker(path)
}

func clearStaticMOTDMarker(path string) error {
	if hasStaticMOTDMarker(path) {
		if err := os.Remove(staticMOTDMarker(path)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("原静态提示已移除，但无法清理管理标记")
		}
	}
	return nil
}

func staticMOTDMarker(path string) string {
	return filepath.Join(filepath.Dir(path), ".easy-deploy", filepath.Base(path))
}

func hasStaticMOTDMarker(path string) bool {
	marker := staticMOTDMarker(path)
	if info, err := os.Lstat(filepath.Dir(marker)); err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return false
	}
	raw, _, err := regularConfig(marker)
	return err == nil && string(raw) == motdMarker+"\n"
}

func createStaticMOTD(dir, name, value string) error {
	path := filepath.Join(dir, name)
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("已存在同名静态提示")
	}
	if err := os.Mkdir(dir, 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return errors.New("无法创建 MOTD 配置目录")
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return errors.New("无法访问 MOTD 配置目录")
	}
	marker := staticMOTDMarker(path)
	markerDir := filepath.Dir(marker)
	if err := os.Mkdir(markerDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return errors.New("无法创建 MOTD 管理标记目录")
	}
	if info, err := os.Lstat(markerDir); err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return errors.New("无法安全写入 MOTD 管理标记")
	}
	if err := writeConfig(marker, []byte(motdMarker+"\n"), 0600, true); err != nil {
		return errors.New("无法创建 MOTD 管理标记")
	}
	if err := saveMOTD(path, value, true); err != nil {
		return configError(os.Remove(marker), err.Error())
	}
	return nil
}

func saveMOTD(path, value string, createOnly bool) error {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	if !utf8.ValidString(value) || len(value) > maxMOTDBytes ||
		strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return errors.New("请输入不超过 3 KiB 的 UTF-8 文本，支持换行和制表符")
	}
	old, err := readMOTD(path)
	if err != nil {
		return err
	}
	if strings.TrimSpace(value) == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("无法清除自定义 MOTD")
		}
		return nil
	}
	if !strings.HasSuffix(value, "\n") {
		value += "\n"
	}
	if !createOnly && old == value {
		return nil
	}
	if err := os.Mkdir(filepath.Dir(path), 0755); err != nil && !errors.Is(err, os.ErrExist) {
		return errors.New("无法创建 MOTD 配置目录")
	}
	if err := writeConfig(path, []byte(value), 0644, createOnly); err != nil {
		return errors.New("无法保存 MOTD")
	}
	return nil
}
