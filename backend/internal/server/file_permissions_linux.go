//go:build linux

package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func managedAccountID(value string, lookup func(string) (string, error)) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, errors.New("请输入名称或数字 ID")
	}
	if strings.Trim(value, "0123456789") != "" {
		var err error
		value, err = lookup(value)
		if err != nil {
			return 0, errors.New("找不到指定名称")
		}
	}
	id, err := strconv.ParseUint(value, 10, 32)
	if err != nil || id == 0xffffffff {
		return 0, errors.New("数字 ID 无效")
	}
	return int(id), nil
}

func applyManagedPermissions(ctx context.Context, root *os.Root, name, owner, group string, mode uint32, recursive bool) error {
	uid, err := managedAccountID(owner, func(name string) (string, error) {
		value, err := user.Lookup(name)
		if err != nil {
			return "", err
		}
		return value.Uid, nil
	})
	if err != nil {
		return fmt.Errorf("所有者：%w", err)
	}
	gid, err := managedAccountID(group, func(name string) (string, error) {
		value, err := user.LookupGroup(name)
		if err != nil {
			return "", err
		}
		return value.Gid, nil
	})
	if err != nil {
		return fmt.Errorf("用户组：%w", err)
	}
	info, err := regularOrDirectory(root, name)
	if err != nil {
		return err
	}
	if recursive && !info.IsDir() {
		return errors.New("只能对目录递归应用权限")
	}
	file, err := openManagedRegular(root, name, os.O_RDONLY)
	if err != nil {
		return err
	}
	defer file.Close()
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return errFileConflict
	}
	device := actual.Sys().(*syscall.Stat_t).Dev
	changed := 0
	var apply func(*os.File, string) error
	apply = func(file *os.File, location string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := file.Stat()
		if err != nil {
			return err
		}
		stat := info.Sys().(*syscall.Stat_t)
		if stat.Dev != device || (!info.IsDir() && !info.Mode().IsRegular()) {
			return nil
		}
		fd := int(file.Fd())
		if recursive && info.IsDir() {
			for {
				entries, readErr := file.ReadDir(128)
				for _, entry := range entries {
					if !entry.IsDir() && !entry.Type().IsRegular() {
						continue
					}
					childPath := filepath.Join(location, entry.Name())
					childFD, err := unix.Openat2(fd, entry.Name(), &unix.OpenHow{
						Flags:   unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC,
						Resolve: unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_XDEV,
					})
					if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.EXDEV) {
						continue
					}
					if err != nil {
						return fmt.Errorf("%s：%w", childPath, err)
					}
					child := os.NewFile(uintptr(childFD), childPath)
					err = apply(child, childPath)
					child.Close()
					if err != nil {
						return err
					}
				}
				if errors.Is(readErr, io.EOF) {
					break
				}
				if readErr != nil {
					return fmt.Errorf("%s：%w", location, readErr)
				}
			}
		}
		ownershipChanged := int(stat.Uid) != uid || int(stat.Gid) != gid
		if ownershipChanged {
			if err := file.Chown(uid, gid); err != nil {
				return fmt.Errorf("%s：%w", location, err)
			}
		}
		if err := unix.Fchmod(fd, mode); err != nil {
			if ownershipChanged {
				return fmt.Errorf("%s 的所有者或用户组已修改，但权限设置失败：%w", location, err)
			}
			return fmt.Errorf("%s：%w", location, err)
		}
		changed++
		return nil
	}
	if err := apply(file, name); err != nil {
		return fmt.Errorf("已应用 %d 项，操作未完成：%w", changed, err)
	}
	return nil
}
