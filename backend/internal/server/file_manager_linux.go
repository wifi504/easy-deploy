//go:build linux

package server

import (
	"errors"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func transferMountID(root *os.Root, name string) (uint64, error) {
	file, err := root.Open(name)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	var stat unix.Statx_t
	if err := unix.Statx(int(file.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &stat); err != nil {
		return 0, err
	}
	if stat.Mask&unix.STATX_MNT_ID == 0 {
		return 0, unix.ENOSYS
	}
	return stat.Mnt_id, nil
}

func managedFileOwnership(info fs.FileInfo) map[string]string {
	stat := info.Sys().(*syscall.Stat_t)
	uid, gid := strconv.FormatUint(uint64(stat.Uid), 10), strconv.FormatUint(uint64(stat.Gid), 10)
	result := map[string]string{"uid": uid, "gid": gid}
	if owner, err := user.LookupId(uid); err == nil {
		result["user"] = owner.Username
	}
	if group, err := user.LookupGroupId(gid); err == nil {
		result["group"] = group.Name
	}
	return result
}

func renameManagedNoReplace(root *os.Root, source, target string) error {
	from, err := root.Open(filepath.Dir(source))
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := root.Open(filepath.Dir(target))
	if err != nil {
		return err
	}
	defer to.Close()
	return unix.Renameat2(int(from.Fd()), filepath.Base(source), int(to.Fd()), filepath.Base(target), unix.RENAME_NOREPLACE)
}

func openManagedRegular(root *os.Root, name string, flags int) (*os.File, error) {
	file, err := root.OpenFile(name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	var filesystem unix.Statfs_t
	if err := unix.Fstatfs(int(file.Fd()), &filesystem); err != nil {
		file.Close()
		return nil, err
	}
	switch filesystem.Type {
	case unix.PROC_SUPER_MAGIC, unix.SYSFS_MAGIC, unix.DEVPTS_SUPER_MAGIC, unix.DEBUGFS_MAGIC, unix.TRACEFS_MAGIC:
		file.Close()
		return nil, fs.ErrPermission
	}
	return file, nil
}

func prepareManagedReplacement(original, replacement *os.File, info fs.FileInfo, data []byte) error {
	if _, err := replacement.Write(data); err != nil {
		return err
	}
	stat := info.Sys().(*syscall.Stat_t)
	if err := replacement.Chown(int(stat.Uid), int(stat.Gid)); err != nil {
		return err
	}
	if err := replacement.Chmod(info.Mode()); err != nil {
		return err
	}
	src, dst := int(original.Fd()), int(replacement.Fd())
	size, err := unix.Flistxattr(src, nil)
	if errors.Is(err, unix.ENOTSUP) {
		return replacement.Sync()
	}
	if err != nil {
		return err
	}
	names := make([]byte, size)
	if size > 0 {
		n, err := unix.Flistxattr(src, names)
		if err != nil {
			return err
		}
		for name := range strings.SplitSeq(string(names[:n]), "\x00") {
			if name == "" {
				continue
			}
			length, err := unix.Fgetxattr(src, name, nil)
			if err != nil {
				return err
			}
			value := make([]byte, length)
			length, err = unix.Fgetxattr(src, name, value)
			if err != nil || length > len(value) {
				if err != nil {
					return err
				}
				return errFileConflict
			}
			if err := unix.Fsetxattr(dst, name, value[:length], 0); err != nil {
				return err
			}
		}
	}
	return replacement.Sync()
}

func conflictFileVersion(info fs.FileInfo) string {
	if info.IsDir() {
		stat := info.Sys().(*syscall.Stat_t)
		return strconv.FormatUint(uint64(stat.Dev), 16) + "-" + strconv.FormatUint(stat.Ino, 16)
	}
	return transferFileVersion(info)
}

func transferFileVersion(info fs.FileInfo) string {
	stat := info.Sys().(*syscall.Stat_t)
	return strconv.FormatUint(uint64(stat.Dev), 16) + "-" + strconv.FormatUint(stat.Ino, 16) + "-" + strconv.FormatInt(stat.Ctim.Sec, 16) + "-" + strconv.FormatInt(stat.Ctim.Nsec, 16) + "-" + strconv.FormatInt(info.Size(), 16)
}

func transferStageOwned(info fs.FileInfo) bool {
	stat := info.Sys().(*syscall.Stat_t)
	return stat.Uid == uint32(os.Geteuid()) && info.Mode().Perm()&0o022 == 0
}
