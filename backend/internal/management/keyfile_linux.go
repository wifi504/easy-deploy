package management

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"sync"

	"golang.org/x/sys/unix"
)

var keyFileMu sync.Mutex

const keyFileName = "authorized_keys"

func KeyFile(account Account, change func(string) (string, error)) (string, error) {
	return accountKeyFile(account, keyFileName, change)
}

func accountKeyFile(account Account, filename string, change func(string) (string, error)) (string, error) {
	keyFileMu.Lock()
	defer keyFileMu.Unlock()
	const directoryFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	home, err := unix.Open(account.Home, directoryFlags, 0)
	if err != nil {
		return "", err
	}
	defer unix.Close(home)
	if err := checkKeyOwner(home, account); err != nil {
		return "", err
	}
	dir, err := unix.Openat(home, ".ssh", directoryFlags, 0)
	if errors.Is(err, unix.ENOENT) {
		if change == nil {
			return "", nil
		}
		if err := unix.Mkdirat(home, ".ssh", 0700); err != nil {
			return "", err
		}
		dir, err = unix.Openat(home, ".ssh", directoryFlags, 0)
		if err == nil {
			if err := unix.Fchown(dir, account.UID, account.GID); err != nil {
				unix.Close(dir)
				return "", err
			}
		}
	}
	if err != nil {
		return "", err
	}
	defer unix.Close(dir)
	if err := checkKeyOwner(dir, account); err != nil {
		return "", err
	}
	data, err := readKeys(dir, account, filename)
	if err != nil || change == nil {
		return data, err
	}
	updated, err := change(data)
	if err != nil {
		return "", err
	}
	name := ".easy-deploy-" + rand.Text()
	fd, err := unix.Openat(dir, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return "", err
	}
	defer unix.Unlinkat(dir, name, 0)
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	if err := unix.Fchown(fd, account.UID, account.GID); err != nil {
		return "", err
	}
	if _, err := file.WriteString(updated); err != nil {
		return "", err
	}
	if err := file.Sync(); err != nil {
		return "", err
	}
	if current, err := readKeys(dir, account, filename); err != nil || current != data {
		return "", errors.New("授权公钥已被其他程序修改，请刷新后重试")
	}
	if err := unix.Renameat(dir, name, dir, filename); err != nil {
		return "", err
	}
	return updated, nil
}

func checkKeyOwner(fd int, account Account) error {
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	if (stat.Uid != 0 && stat.Uid != uint32(account.UID)) || stat.Mode&0022 != 0 {
		return errors.New("公钥目录或文件的所有者或写入权限不符合 OpenSSH 要求")
	}
	return nil
}

func readKeys(dir int, account Account, filename string) (string, error) {
	fd, err := unix.Openat(dir, filename, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	file := os.NewFile(uintptr(fd), filename)
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("授权公钥文件必须是普通文件")
	}
	if err := checkKeyOwner(fd, account); err != nil {
		return "", err
	}
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if len(data) > limit {
		return "", errors.New("授权公钥文件太大")
	}
	return string(data), err
}
