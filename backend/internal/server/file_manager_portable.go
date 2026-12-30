//go:build !linux

package server

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"time"
)

func applyManagedPermissions(_ context.Context, _ *os.Root, _, _, _ string, _ uint32, _ bool) error {
	return errors.New("当前系统不支持修改 Unix 文件权限")
}

func managedFileOwnership(_ fs.FileInfo) map[string]string {
	return nil
}

func renameManagedNoReplace(root *os.Root, source, target string) error {
	if _, err := root.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		return fs.ErrExist
	}
	return root.Rename(source, target)
}

func openManagedRegular(root *os.Root, name string, flags int) (*os.File, error) {
	return root.OpenFile(name, flags, 0)
}

func prepareManagedReplacement(_ *os.File, replacement *os.File, info fs.FileInfo, data []byte) error {
	if _, err := replacement.Write(data); err != nil {
		return err
	}
	if err := replacement.Chmod(info.Mode()); err != nil {
		return err
	}
	return replacement.Sync()
}

func transferMountID(_ *os.Root, _ string) (uint64, error) {
	return 0, errors.New("当前系统无法读取挂载点")
}

func conflictFileVersion(info fs.FileInfo) string {
	if info.IsDir() {
		return info.Name()
	}
	return transferFileVersion(info)
}

func transferFileVersion(info fs.FileInfo) string {
	return info.ModTime().UTC().Format(time.RFC3339Nano) + "-" + strconv.FormatInt(info.Size(), 10)
}

func transferStageOwned(_ fs.FileInfo) bool { return true }
