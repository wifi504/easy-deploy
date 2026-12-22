package hostsettings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

type Settings struct {
	mu  sync.Mutex
	run func(context.Context, string, ...string) (string, error)
}

func New() *Settings {
	return &Settings{run: func(ctx context.Context, name string, args ...string) (string, error) {
		for _, dir := range []string{"/usr/sbin", "/usr/bin", "/sbin", "/bin"} {
			path := filepath.Join(dir, name)
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
				cmd := exec.CommandContext(ctx, path, args...)
				cmd.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive")
				raw, err := cmd.Output()
				return string(raw), err
			}
		}
		return "", errors.New("主机没有安装所需工具")
	}}
}

type Action struct {
	Name          string    `json:"name"`
	Source        APTSource `json:"source"`
	Operation     string    `json:"operation"`
	Value         string    `json:"value"`
	ProxyUsername string    `json:"proxyUsername"`
	ProxyPassword string    `json:"proxyPassword"`
	ID            string    `json:"id"`
	Enabled       bool      `json:"enabled"`
	Servers       []string  `json:"servers"`
	Grow          Growth    `json:"grow"`
}

type Outcome struct {
	Partial bool   `json:"partial"`
	Message string `json:"message"`
}

var Labels = map[string]string{
	"host-motd-add": "新增 MOTD 脚本", "host-motd-edit": "编辑 MOTD 脚本", "host-motd-delete": "删除 MOTD 脚本", "host-motd-toggle": "切换 MOTD 脚本",
	"host-motd-static-add": "新增静态 MOTD", "host-motd-static-edit": "编辑静态 MOTD", "host-motd-static-delete": "删除静态 MOTD", "host-motd-static-convert": "静态 MOTD 转为 Shell", "host-name": "修改主机名", "host-dns": "修改 DNS", "host-proxy": "修改系统代理",
	"time-zone": "修改时区", "time-sync": "切换自动同步", "time-servers": "修改 NTP 服务器", "time-clock": "手动校时",
	"package-source-add": "新增第三方软件源", "package-source-delete": "删除第三方软件源",
	"package-mirror": "切换软件源", "package-proxy": "修改包管理代理", "package-refresh": "刷新软件索引",
	"package-clean": "清理下载缓存", "package-updates": "修改自动安全更新",
	"storage-grow": "扩展逻辑卷和文件系统", "storage-filesystem": "继续扩展文件系统",
}

func (s *Settings) Apply(ctx context.Context, a Action) (Outcome, error) {
	if !s.mu.TryLock() {
		return Outcome{}, errors.New("另一项通用设置正在变更")
	}
	defer s.mu.Unlock()
	switch {
	case strings.HasPrefix(a.Operation, "host-"):
		return Outcome{}, s.applyHost(ctx, a)
	case strings.HasPrefix(a.Operation, "time-"):
		return Outcome{}, s.applyTime(ctx, a)
	case strings.HasPrefix(a.Operation, "package-"):
		return Outcome{}, s.applyPackage(ctx, a)
	case a.Operation == "storage-grow" || a.Operation == "storage-filesystem":
		return s.grow(ctx, a.Grow, a.Operation == "storage-filesystem")
	default:
		return Outcome{}, errors.New("未知的通用设置操作")
	}
}

func (s *Settings) command(ctx context.Context, message, name string, args ...string) error {
	if _, err := s.run(ctx, name, args...); err != nil {
		return errors.New(message)
	}
	return nil
}

func regularConfig(path string) ([]byte, os.FileMode, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, 0, errors.New("无法安全读取系统配置文件")
	}
	data, err := os.ReadFile(path)
	return data, info.Mode().Perm(), err
}

func replaceConfig(path string, data []byte, mode os.FileMode) error {
	return writeConfig(path, data, mode, false)
}

func writeConfig(path string, data []byte, mode os.FileMode, createOnly bool) error {
	if mode == 0 {
		mode = 0644
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".easy-deploy-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if createOnly {
		return os.Link(f.Name(), path)
	}
	return os.Rename(f.Name(), path)
}

func rollbackConfig(path string, old []byte, mode os.FileMode) error {
	if mode == 0 {
		return os.Remove(path)
	}
	return replaceConfig(path, old, mode)
}

func configError(rollback error, message string) error {
	if rollback != nil {
		return fmt.Errorf("%s，且无法恢复原配置，请在服务器上检查配置", message)
	}
	return errors.New(message + "，已恢复原配置")
}
