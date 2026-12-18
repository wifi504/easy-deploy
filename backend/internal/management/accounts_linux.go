package management

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

var accountChangeMu sync.Mutex

func SetAccountSudo(ctx context.Context, name string, request SudoAccountRequest) error {
	if name == "root" {
		return errors.New("禁止修改 root 的 Sudo 状态")
	}
	if request.Enabled == nil || request.UID == nil {
		return errors.New("缺少 Sudo 设置或账号 UID")
	}
	accountChangeMu.Lock()
	defer accountChangeMu.Unlock()
	account, err := lookupAccount(name)
	if err != nil {
		return err
	}
	if account.UID == 0 || account.UID != *request.UID {
		return errors.New("账号无法修改或 UID 已变化，请刷新后重试")
	}
	accounts := []Account{account}
	inspectSudo(accounts)
	if !accounts[0].SudoEditable {
		return errors.New("此主机或账号不支持通过 sudo 组调整权限")
	}
	if accounts[0].SudoEnabled == *request.Enabled {
		return nil
	}
	flag := "-d"
	if *request.Enabled {
		flag = "-a"
	}
	return accountCommand(ctx, "/usr/bin/gpasswd", flag, name, "sudo")
}

func CreateAccount(ctx context.Context, input NewAccount) (Account, error) {
	if err := validateNewAccount(input); err != nil {
		return Account{}, err
	}
	accountChangeMu.Lock()
	defer accountChangeMu.Unlock()

	if _, err := user.Lookup(input.Name); err == nil {
		return Account{}, errors.New("用户名已存在")
	} else {
		var unknown user.UnknownUserError
		if !errors.As(err, &unknown) {
			return Account{}, fmt.Errorf("无法检查用户名冲突：%w", err)
		}
	}
	home := filepath.Join("/home", input.Name)
	if err := checkHomeParent(); err != nil {
		return Account{}, err
	}
	if _, err := os.Lstat(home); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return Account{}, fmt.Errorf("无法检查家目录：%w", err)
		}
		return Account{}, errors.New("家目录已存在，请选择其他用户名")
	}
	shell, err := defaultLoginShell()
	if err != nil {
		return Account{}, err
	}
	// 空模板避免继承 /etc/skel 中可能存在的授权公钥。
	skeleton, err := os.MkdirTemp("/run", "easy-deploy-skel-")
	if err != nil {
		return Account{}, fmt.Errorf("创建空家目录模板失败：%w", err)
	}
	defer os.Remove(skeleton)
	if err := accountCommand(ctx, "/usr/sbin/useradd", "-m", "-k", skeleton, "-p", "!", "-U", "-G", "", "-d", home, "-s", shell, "--", input.Name); err != nil {
		return Account{}, fmt.Errorf("创建用户失败：%w", err)
	}
	account, err := lookupAccount(input.Name)
	if err != nil {
		return Account{}, fmt.Errorf("系统已创建 %s，但无法确认它是可管理的普通账号，请在服务器控制台核对：%w", input.Name, err)
	}
	return account, nil
}

func DeleteAccount(ctx context.Context, name string, request DeleteAccountRequest) error {
	accountChangeMu.Lock()
	defer accountChangeMu.Unlock()
	if name == "root" {
		return errors.New("禁止删除 root 账号")
	}
	account, err := lookupAccount(name)
	if err != nil {
		return err
	}
	if err := validateDeleteTarget(account, request); err != nil {
		return err
	}
	var args []string
	if request.RemoveHome {
		if err := checkRemovableHome(account); err != nil {
			return err
		}
		args = append(args, "-r")
	}
	if err := accountCommand(ctx, "/usr/sbin/userdel", append(args, "--", name)...); err != nil {
		var unknown user.UnknownUserError
		if _, lookupErr := user.Lookup(name); errors.As(lookupErr, &unknown) {
			return fmt.Errorf("账号已移除，但系统报告清理未完成：%w", err)
		}
		return fmt.Errorf("删除用户失败：%w", err)
	}
	return nil
}

func defaultLoginShell() (string, error) {
	data, err := os.ReadFile("/etc/shells")
	if err != nil {
		return "", err
	}
	for _, preferred := range []string{"/bin/bash", "/usr/bin/bash", "/bin/sh", "/usr/bin/sh"} {
		for _, line := range strings.Split(string(data), "\n") {
			text, _, _ := strings.Cut(line, "#")
			if strings.TrimSpace(text) == preferred {
				if info, err := os.Stat(preferred); err == nil && info.Mode().IsRegular() && info.Mode()&0111 != 0 {
					return preferred, nil
				}
			}
		}
	}
	return "", errors.New("未找到可用的交互式登录 Shell")
}

func checkHomeParent() error {
	var parent unix.Stat_t
	if err := unix.Lstat("/home", &parent); err != nil || parent.Mode&unix.S_IFMT != unix.S_IFDIR ||
		parent.Uid != 0 || parent.Mode&0022 != 0 {
		return errors.New("/home 必须由 root 管理且不能是符号链接或允许其他用户写入")
	}
	return nil
}

func checkRemovableHome(account Account) error {
	if err := checkHomeParent(); err != nil {
		return err
	}
	if !filepath.IsLocal(account.Name) || filepath.Base(account.Name) != account.Name || account.Home != filepath.Join("/home", account.Name) {
		return errors.New("家目录不在标准的 /home/<用户名> 路径，请保留目录并通过服务器控制台检查")
	}
	var home unix.Stat_t
	if err := unix.Lstat(account.Home, &home); err != nil || home.Mode&unix.S_IFMT != unix.S_IFDIR ||
		home.Uid != uint32(account.UID) {
		return errors.New("家目录不存在、为符号链接或不属于该用户，无法安全删除")
	}
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return fmt.Errorf("无法核对家目录挂载：%w", err)
	}
	for _, line := range strings.Split(string(mounts), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 5 && (fields[4] == account.Home || strings.HasPrefix(fields[4], account.Home+"/")) {
			return errors.New("家目录包含挂载点，请先卸载或保留目录")
		}
	}
	return nil
}

func accountCommand(ctx context.Context, path string, args ...string) error {
	out, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	if err == nil {
		return nil
	}
	if detail := strings.TrimSpace(string(out)); detail != "" {
		return fmt.Errorf("%.512s", detail)
	}
	return err
}
