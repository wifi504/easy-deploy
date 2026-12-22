package hostsettings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

func (s *Settings) verifyMirror(ctx context.Context, b packageBackend, r Repository, next []byte) error {
	dir, err := os.MkdirTemp("", "easy-deploy-repository-*")
	if err != nil {
		return errors.New("无法创建软件源验证目录")
	}
	defer os.RemoveAll(dir)
	if err = os.Chmod(dir, 0755); err != nil {
		return errors.New("无法准备软件源验证目录")
	}
	path := filepath.Join(dir, filepath.Base(r.path))
	if err = os.WriteFile(path, next, 0600); err != nil {
		return errors.New("无法暂存待验证软件源")
	}
	var args []string
	switch b.name {
	case "APT":
		config := filepath.Join(dir, "verify.conf")
		hooks := "#clear APT::Update::Pre-Invoke;\n#clear APT::Update::Post-Invoke;\n#clear APT::Update::Post-Invoke-Success;\n"
		if err := os.WriteFile(config, []byte(hooks), 0600); err != nil {
			return errors.New("无法准备软件索引验证配置")
		}
		args = []string{"apt-get", "-c", config, "-o", "APT::Update::Error-Mode=any", "-o", "Dir::Etc::sourcelist=" + path,
			"-o", "Dir::Etc::sourceparts=-", "-o", "Dir::State::lists=" + filepath.Join(dir, "lists"),
			"-o", "Dir::Cache=" + filepath.Join(dir, "cache"), "update"}
	case "DNF":
		args = []string{"dnf", "--refresh", "--setopt=reposdir=" + dir, "--setopt=cachedir=" + filepath.Join(dir, "cache"),
			"--setopt=persistdir=" + filepath.Join(dir, "state"), "--setopt=*.skip_if_unavailable=False", "makecache"}
	case "Zypper":
		args = []string{"zypper", "--non-interactive", "--reposd-dir", dir, "--cache-dir", filepath.Join(dir, "cache"), "refresh"}
	case "APK":
		args = []string{"apk", "--repositories-file", path, "--cache-dir", filepath.Join(dir, "cache"), "update"}
		if err = os.Mkdir(filepath.Join(dir, "cache"), 0755); err != nil {
			return errors.New("无法准备软件源索引缓存")
		}
	default:
		return errors.New("当前包管理器没有配置软件源验证")
	}
	return s.packageCommand(ctx, args, "新软件源未通过元数据验证")
}
