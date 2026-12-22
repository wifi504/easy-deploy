package hostsettings

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const motdScripts = "/etc/update-motd.d"
const motdCache = "/run/motd.dynamic"
const motdDisabledSuffix = ".easy-deploy-disabled"
const motdStaticPrefix = "easy-deploy-"
const motdMarker = "# Managed by Easy Deploy"
const maxMOTDScript = 32 * 1024
const maxMOTDOutput = 64 * 1024

var motdStaticName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,59}$`)
var motdName = regexp.MustCompile(`^[0-9]{2}-[A-Za-z0-9][A-Za-z0-9-]{0,59}$`)

type MOTDEntry struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Script     bool   `json:"script"`
	Enabled    bool   `json:"enabled"`
	Managed    bool   `json:"managed"`
	Editable   bool   `json:"editable"`
	Toggleable bool   `json:"toggleable"`
	path       string
}

type MOTDState struct {
	Dynamic bool        `json:"dynamic"`
	Items   []MOTDEntry `json:"items"`
}

type MOTDPreview struct {
	Stderr    string `json:"stderr,omitempty"`
	Text      string `json:"text"`
	Failed    bool   `json:"failed,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

func (s *Settings) MOTD(ctx context.Context) MOTDState {
	state := MOTDState{Items: []MOTDEntry{}}
	pam, _, _ := regularConfig("/etc/pam.d/sshd")
	for _, line := range strings.Split(string(pam), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "session") && strings.Contains(line, "pam_motd.so") && strings.Contains(line, "motd="+motdCache) {
			state.Dynamic = true
			break
		}
	}
	if state.Dynamic {
		dir, err := os.Lstat(motdScripts)
		state.Dynamic = err == nil && dir.IsDir() && dir.Mode().Perm()&0022 == 0
	}
	if state.Dynamic {
		list, err := s.run(ctx, "run-parts", "--lsbsysinit", "--list", motdScripts)
		active, activeErr := s.run(ctx, "run-parts", "--lsbsysinit", "--test", motdScripts)
		state.Dynamic = err == nil && activeErr == nil
		enabled := make(map[string]bool)
		for _, path := range strings.Fields(active) {
			enabled[path] = true
		}
		if state.Dynamic {
			paths := strings.Fields(list)
			files, _ := os.ReadDir(motdScripts)
			for _, file := range files {
				name, disabled := strings.CutSuffix(file.Name(), motdDisabledSuffix)
				if disabled && motdName.MatchString(name) && file.Type()&os.ModeSymlink != 0 {
					if _, err := os.Lstat(filepath.Join(motdScripts, name)); errors.Is(err, os.ErrNotExist) {
						paths = append(paths, filepath.Join(motdScripts, file.Name()))
					}
				}
			}
			slices.Sort(paths)
			for _, path := range paths {
				if filepath.Dir(path) != motdScripts {
					continue
				}
				name := strings.TrimSuffix(filepath.Base(path), motdDisabledSuffix)
				raw, mode, err := regularConfig(path)
				_, linkErr := readLinkedMOTDScript(path, "/usr/share", "/usr/lib")
				writable := (err == nil && mode != 0) || linkErr == nil
				state.Items = append(state.Items, MOTDEntry{ID: "script:" + name, Name: name, Script: true,
					Enabled: enabled[path], Toggleable: writable, Editable: writable, Managed: err == nil && mode != 0 && isManagedMOTD(string(raw)), path: path})
			}
		}
	}
	for _, path := range []string{"/etc/motd", "/run/motd", "/usr/lib/motd"} {
		if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved == motdCache {
			break
		}
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() {
			state.Items = append(state.Items, MOTDEntry{ID: path, Name: filepath.Base(path), path: path})
			break
		}
	}
	seen := make(map[string]bool)
	var fragments []MOTDEntry
	for _, dir := range []string{"/etc/motd.d", "/run/motd.d", "/usr/lib/motd.d"} {
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			continue
		}
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			name := f.Name()
			if seen[name] {
				continue
			}
			seen[name] = true
			if f.Type().IsRegular() && !strings.HasPrefix(name, ".") {
				path := filepath.Join(dir, name)
				tracked := dir == filepath.Dir(motdPath) && hasStaticMOTDMarker(path)
				legacy := !tracked && dir == filepath.Dir(motdPath) && strings.HasPrefix(name, motdStaticPrefix)
				managed := tracked || legacy || path == motdPath
				displayName := name
				if legacy {
					displayName = strings.TrimPrefix(name, motdStaticPrefix)
				}
				fragments = append(fragments, MOTDEntry{ID: path, Name: displayName, Editable: managed, Managed: managed, path: path})
			}
		}
	}
	slices.SortFunc(fragments, func(a, b MOTDEntry) int {
		return strings.Compare(filepath.Base(a.path), filepath.Base(b.path))
	})
	state.Items = append(state.Items, fragments...)
	return state
}

func isManagedMOTD(source string) bool {
	_, body, ok := strings.Cut(source, "\n")
	return ok && strings.HasPrefix(body, motdMarker+"\n")
}

func (s *Settings) MOTDContent(ctx context.Context, id string) (string, error) {
	for _, item := range s.MOTD(ctx).Items {
		if item.ID != id {
			continue
		}
		raw, err := readMOTD(item.path)
		if item.Script && err != nil {
			raw, err = readLinkedMOTDScript(item.path, "/usr/share", "/usr/lib")
		}
		if err != nil || len(raw) > maxMOTDOutput {
			return "", errors.New("无法读取该 MOTD 条目，或内容过长")
		}
		if item.Script && item.Managed {
			raw = strings.Replace(raw, "\n"+motdMarker+"\n", "\n", 1)
		}
		return raw, nil
	}
	return "", errors.New("MOTD 条目不存在")
}

func readLinkedMOTDScript(path string, roots ...string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return "", errors.New("不是 MOTD 符号链接")
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", errors.New("无法解析 MOTD 符号链接")
	}
	for _, root := range roots {
		rel, err := filepath.Rel(root, target)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		raw, mode, err := regularConfig(target)
		if err != nil || mode&0111 == 0 || len(raw) > maxMOTDOutput ||
			!utf8.Valid(raw) || !bytes.HasPrefix(raw, []byte("#!")) {
			break
		}
		return string(raw), nil
	}
	return "", errors.New("此链接未指向受支持的系统脚本")
}

func (s *Settings) applyMOTDScript(ctx context.Context, a Action) error {
	state := s.MOTD(ctx)
	if !state.Dynamic {
		return errors.New("服务器未提供兼容的动态 MOTD")
	}
	return changeMOTDScript(motdScripts, state.Items, a)
}

func changeMOTDScript(dir string, items []MOTDEntry, a Action) error {
	if a.Operation == "host-motd-add" {
		if !motdName.MatchString(a.Name) {
			return errors.New("请输入类似 50-custom 的脚本名称")
		}
		source, err := motdScriptSource(a.Value)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, a.Name)
		if _, err := os.Lstat(path + motdDisabledSuffix); !errors.Is(err, os.ErrNotExist) {
			return errors.New("已存在同名的停用脚本")
		}
		if err := writeConfig(path, []byte(source), 0644, true); err != nil {
			return errors.New("无法新增脚本，请检查是否存在同名文件")
		}
		return nil
	}
	for _, item := range items {
		if !item.Script || item.ID != a.ID {
			continue
		}
		raw, mode, err := regularConfig(item.path)
		if err != nil || mode == 0 {
			linked, linkErr := readLinkedMOTDScript(item.path, "/usr/share", "/usr/lib")
			if linkErr != nil {
				return errors.New("该脚本不是可管理的文件")
			}
			if a.Operation == "host-motd-toggle" {
				return toggleLinkedMOTD(dir, item, a.Enabled)
			}
			raw, mode = []byte(linked), 0644
			if item.Enabled {
				mode = 0755
			}
		}
		if a.Operation == "host-motd-toggle" {
			next := mode &^ 0111
			if a.Enabled {
				next = mode | 0100
			}
			if err := os.Chmod(item.path, next); err != nil {
				return errors.New("无法切换脚本状态")
			}
			return nil
		}
		if a.Operation == "host-motd-delete" && !isManagedMOTD(string(raw)) {
			return errors.New("此操作仅适用于面板创建的脚本")
		}
		switch a.Operation {
		case "host-motd-delete":
			if err := os.Remove(item.path); err != nil {
				return errors.New("无法删除 MOTD 脚本")
			}
			return nil
		case "host-motd-edit":
			if !motdName.MatchString(a.Name) {
				return errors.New("请输入类似 50-custom 的脚本名称")
			}
			source, err := motdScriptSource(a.Value)
			if !isManagedMOTD(string(raw)) {
				source, err = systemMOTDSource(a.Value, string(raw))
			}
			if err != nil {
				return err
			}
			if a.Name == item.Name && !strings.HasSuffix(item.path, motdDisabledSuffix) {
				if err := replaceConfig(item.path, []byte(source), mode); err != nil {
					return errors.New("无法保存 MOTD 脚本")
				}
				return nil
			}
			next := filepath.Join(dir, a.Name)
			if a.Name != item.Name {
				if _, err := os.Lstat(next + motdDisabledSuffix); !errors.Is(err, os.ErrNotExist) {
					return errors.New("已存在同名的停用脚本")
				}
			}
			if err := writeConfig(next, []byte(source), mode, true); err != nil {
				return errors.New("无法改名，请检查是否存在同名文件")
			}
			if err := os.Remove(item.path); err != nil {
				return configError(os.Remove(next), "无法移除旧脚本")
			}
			return nil
		}
	}
	return errors.New("MOTD 脚本已变化，请刷新后重试")
}

func toggleLinkedMOTD(dir string, item MOTDEntry, enabled bool) error {
	if item.Enabled == enabled {
		return nil
	}
	if !motdName.MatchString(item.Name) {
		return errors.New("无法切换该链接的 MOTD 状态")
	}
	next := filepath.Join(dir, item.Name)
	if !enabled {
		next += motdDisabledSuffix
	}
	if _, err := os.Lstat(next); !errors.Is(err, os.ErrNotExist) {
		return errors.New("存在同名 MOTD 条目，请刷新后重试")
	}
	if err := os.Rename(item.path, next); err != nil {
		return errors.New("无法切换 MOTD 链接状态")
	}
	return nil
}

func systemMOTDSource(value, original string) (string, error) {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	first, _, _ := strings.Cut(value, "\n")
	oldFirst, _, _ := strings.Cut(original, "\n")
	if len(value) > maxMOTDScript || !utf8.ValidString(value) || strings.ContainsRune(value, 0) ||
		(first != oldFirst && first != "#!/bin/sh" && first != "#!/bin/bash") || !strings.HasPrefix(first, "#!/") {
		return "", errors.New("请输入不超过 32 KiB 的 UTF-8 脚本，并保留原解释器或使用 sh、bash")
	}
	return strings.TrimSuffix(value, "\n") + "\n", nil
}

func motdScriptSource(value string) (string, error) {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	first, body, _ := strings.Cut(value, "\n")
	if len(value) > maxMOTDScript || !utf8.ValidString(value) || strings.ContainsRune(value, 0) ||
		(first != "#!/bin/sh" && first != "#!/bin/bash") {
		return "", errors.New("脚本须为不超过 32 KiB 的 UTF-8 文本，并以 #!/bin/sh 或 #!/bin/bash 开头")
	}
	return first + "\n" + motdMarker + "\n" + strings.TrimSuffix(body, "\n") + "\n", nil
}

type motdOutput struct {
	bytes.Buffer
	truncated bool
}

func (o *motdOutput) Write(p []byte) (int, error) {
	room := maxMOTDOutput - o.Len()
	if len(p) > room {
		o.truncated = true
	}
	_, _ = o.Buffer.Write(p[:min(len(p), room)])
	return len(p), nil
}

func (s *Settings) PreviewMOTD(ctx context.Context) (MOTDPreview, error) {
	state := s.MOTD(ctx)
	var out motdOutput
	if state.Dynamic {
		if !s.mu.TryLock() {
			return MOTDPreview{}, errors.New("另一项设置正在变更，请稍后预览")
		}
		defer s.mu.Unlock()
		cmd := exec.CommandContext(ctx, "/usr/bin/systemd-run", "--pipe", "--quiet", "--wait", "--collect",
			"--setenv=PATH=/usr/sbin:/usr/bin:/sbin:/bin", "--setenv=LANG=C.UTF-8",
			"-p", "RuntimeMaxSec=12s", "-p", "TimeoutStopSec=2s",
			"--", "/usr/bin/run-parts", "--lsbsysinit", motdScripts)
		cmd.WaitDelay = 2 * time.Second
		cmd.Stdout = &out
		cmd.Stderr = io.Discard
		if err := cmd.Run(); err != nil {
			return MOTDPreview{}, errors.New("MOTD 生成失败或超时")
		}
	}
	for _, item := range state.Items {
		if !item.Script {
			if data, err := readMOTD(item.path); err == nil {
				_, _ = out.Write([]byte(data))
			}
		}
	}
	return MOTDPreview{Text: out.String(), Truncated: out.truncated}, nil
}

func (s *Settings) TrialMOTD(ctx context.Context, a Action) (MOTDPreview, error) {
	if !s.mu.TryLock() {
		return MOTDPreview{}, errors.New("另一项设置正在变更，请稍后试运行")
	}
	defer s.mu.Unlock()
	state := s.MOTD(ctx)
	if !state.Dynamic {
		return MOTDPreview{}, errors.New("该服务器不支持动态 MOTD")
	}
	raw := strings.ReplaceAll(a.Value, "\r\n", "\n")
	var command []string
	var savedPath string
	if a.ID != "" {
		for _, item := range state.Items {
			if item.Script && item.ID == a.ID {
				savedPath = item.path
				if item.Enabled {
					command = []string{item.path}
				}
				break
			}
		}
		if savedPath == "" {
			return MOTDPreview{}, errors.New("MOTD 脚本不存在")
		}
		if len(command) == 0 {
			var err error
			raw, err = readMOTD(savedPath)
			if err != nil {
				raw, err = readLinkedMOTDScript(savedPath, "/usr/share", "/usr/lib")
				if err != nil {
					return MOTDPreview{}, err
				}
			}
		}
	}
	if len(command) == 0 {
		if len(raw) > maxMOTDScript || !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
			return MOTDPreview{}, errors.New("试运行只接受不超过 32 KiB 的 UTF-8 脚本")
		}
		first, _, _ := strings.Cut(raw, "\n")
		switch first {
		case "#!/bin/sh", "#!/bin/bash":
			command = []string{strings.TrimPrefix(first, "#!")}
		case "#!/bin/sh -e", "#!/bin/bash -e":
			command = []string{strings.TrimSuffix(strings.TrimPrefix(first, "#!"), " -e"), "-e"}
		case "#!/usr/bin/python3", "#!/usr/bin/env python3":
			command = []string{"/usr/bin/python3"}
		default:
			return MOTDPreview{}, errors.New("草稿和未启用脚本的试运行支持 sh、bash 和 Python 3")
		}
		if savedPath == "" {
			dir, err := os.MkdirTemp("/run", "easy-deploy-motd-")
			if err != nil {
				return MOTDPreview{}, errors.New("无法创建试运行目录")
			}
			defer os.RemoveAll(dir)
			savedPath = filepath.Join(dir, "draft")
			if err := os.WriteFile(savedPath, []byte(raw), 0600); err != nil {
				return MOTDPreview{}, errors.New("无法暂存试运行草稿")
			}
		}
		command = append(command, savedPath)
	}
	args := []string{"--pipe", "--quiet", "--wait", "--collect",
		"--setenv=PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"-p", "RuntimeMaxSec=12s", "-p", "TimeoutStopSec=2s", "--"}
	cmd := exec.CommandContext(ctx, "/usr/bin/systemd-run", append(args, command...)...)
	var out, stderr motdOutput
	cmd.Stdout, cmd.Stderr = &out, &stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if err != nil && out.Len() == 0 && stderr.Len() == 0 {
		return MOTDPreview{}, errors.New("试运行失败或超时")
	}
	return MOTDPreview{Text: out.String(), Stderr: stderr.String(), Failed: err != nil, Truncated: out.truncated || stderr.truncated}, nil
}
