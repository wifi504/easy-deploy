package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var buildID string

type entry struct {
	Name       string      `json:"name"`
	Kind       string      `json:"kind"`
	Size       int64       `json:"size"`
	Modified   time.Time   `json:"modified"`
	Mode       os.FileMode `json:"mode"`
	Revision   string      `json:"revision"`
	UID        uint32      `json:"uid"`
	GID        uint32      `json:"gid"`
	LinkTarget string      `json:"linkTarget,omitempty"`
}

func inspect(location string) (entry, error) {
	info, err := os.Lstat(location)
	if err != nil {
		return entry{}, err
	}
	stat := info.Sys().(*syscall.Stat_t)
	item := entry{
		Name: info.Name(), Kind: "special", Size: info.Size(),
		Modified: info.ModTime(), Mode: info.Mode(), UID: stat.Uid, GID: stat.Gid, Revision: fmt.Sprintf("%d:%d:%d:%d:%d", stat.Dev, stat.Ino, stat.Ctim.Sec, stat.Ctim.Nsec, info.Size()),
	}
	switch {
	case info.IsDir():
		item.Kind = "directory"
		item.Revision = fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
	case info.Mode().IsRegular():
		item.Kind = "file"
	case info.Mode()&os.ModeSymlink != 0:
		item.Kind = "symlink"
		item.LinkTarget, err = os.Readlink(location)
	}
	return item, err
}

func mounts() ([]string, error) {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	decode := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	var paths []string
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 4 && fields[4] != "/" {
			paths = append(paths, decode.Replace(fields[4]))
		}
	}
	return paths, nil
}

func within(location, root string) bool {
	return root == "/" || location == root || strings.HasPrefix(location, root+"/")
}

func unmounted(location string, recursive bool) error {
	resolved := location
	for prefix := location; ; prefix = filepath.Dir(prefix) {
		name, err := filepath.EvalSymlinks(prefix)
		if err == nil {
			relative, err := filepath.Rel(prefix, location)
			if err != nil {
				return err
			}
			resolved = filepath.Join(name, relative)
			break
		}
		if !errors.Is(err, os.ErrNotExist) || prefix == "/" {
			return err
		}
	}
	paths, err := mounts()
	if err != nil {
		return err
	}
	for _, mount := range paths {
		if within(location, mount) || within(resolved, mount) ||
			(recursive && (within(mount, location) || within(mount, resolved))) {
			return errors.New("路径涉及容器挂载，请在宿主机文件管理中操作")
		}
	}
	return nil
}

func removeContainerEntry(location string) error {
	err := os.Remove(location)
	if errors.Is(err, unix.ENOTEMPTY) || errors.Is(err, unix.EEXIST) {
		return errors.New("目录非空，请开启强制删除后重试")
	}
	return err
}

func save(location, version string, input io.Reader) error {
	info, err := os.Lstat(location)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return errors.New("只能保存不超过 8 MiB 的普通文件")
	}
	current, err := os.ReadFile(location)
	if err != nil {
		return err
	}
	if version != "*" && fmt.Sprintf("%x", sha256.Sum256(current)) != version {
		return errors.New("文件已被修改")
	}
	data, err := io.ReadAll(io.LimitReader(input, (8<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 8<<20 {
		return errors.New("文件超过 8 MiB")
	}
	file, err := os.CreateTemp(filepath.Dir(location), ".easy-deploy-save-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	stat := info.Sys().(*syscall.Stat_t)
	if err := file.Chown(int(stat.Uid), int(stat.Gid)); err != nil {
		return err
	}
	if err := file.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	check, err := os.Lstat(location)
	if err != nil {
		return err
	}
	if !os.SameFile(info, check) || info.Size() != check.Size() || !info.ModTime().Equal(check.ModTime()) {
		return errors.New("文件已被修改")
	}
	return os.Rename(file.Name(), location)
}

func publish(stage, location, revision string) error {
	for _, name := range []string{stage, location} {
		if err := unmounted(name, false); err != nil {
			return err
		}
	}
	item, err := inspect(stage)
	if err != nil || item.Kind != "file" {
		return errors.New("暂存文件无效")
	}
	if revision == "" {
		if err := unix.Renameat2(unix.AT_FDCWD, stage, unix.AT_FDCWD, location, unix.RENAME_NOREPLACE); errors.Is(err, os.ErrExist) {
			return os.ErrExist
		} else {
			return err
		}
	}
	target, err := inspect(location)
	if err != nil || target.Kind != "file" || target.Revision != revision {
		return os.ErrExist
	}
	return os.Rename(stage, location)
}

func copyFile(source, target, revision string) error {
	for _, location := range []string{source, target} {
		if err := unmounted(location, false); err != nil {
			return err
		}
	}
	item, err := inspect(source)
	if err != nil {
		return err
	}
	switch item.Kind {
	case "symlink":
		if revision != "" {
			return os.ErrExist
		}
		return os.Symlink(item.LinkTarget, target)
	case "file":
	default:
		return errors.New("来源不是普通文件或符号链接")
	}
	file, err := openCopySource(source)
	if err != nil {
		return err
	}
	defer file.Close()
	return writeCopy(file, target, revision, item.Mode.Perm(), item.Size)
}

func openCopySource(location string) (*os.File, error) {
	fd, err := unix.Open(location, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), location)
	stat, err := file.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		file.Close()
		return nil, errors.New("来源不是普通文件")
	}
	return file, nil
}

func writeCopy(source io.Reader, target, revision string, mode os.FileMode, expected int64) error {
	stage, err := os.CreateTemp(filepath.Dir(target), ".easy-deploy-copy-*")
	if err != nil {
		return err
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	size, err := io.Copy(stage, io.LimitReader(source, expected))
	if err != nil {
		return err
	}
	if size != expected {
		return io.ErrUnexpectedEOF
	}
	var extra [1]byte
	if n, err := source.Read(extra[:]); n != 0 || err != io.EOF {
		return errors.New("来源文件大小已变化")
	}
	if err := stage.Sync(); err != nil {
		return err
	}
	if err := stage.Chmod(mode); err != nil {
		return err
	}
	if err := stage.Close(); err != nil {
		return err
	}
	return publish(stage.Name(), target, revision)
}

func run(args []string, input io.Reader, output io.Writer) error {
	if len(args) == 1 && args[0] == "remove-tool" {
		return os.Remove("/opt/easy-deploy-container-tool")
	}
	if len(args) == 1 && args[0] == "version" {
		_, err := fmt.Fprintln(output, buildID)
		return err
	}
	if len(args) < 2 || !filepath.IsAbs(args[1]) {
		return errors.New("需要子命令和绝对路径")
	}
	location := filepath.Clean(args[1])
	encoder := json.NewEncoder(output)
	switch args[0] {
	case "export-file":
		if err := unmounted(location, false); err != nil {
			return err
		}
		file, err := openCopySource(location)
		if err != nil {
			return err
		}
		defer file.Close()
		_, err = io.Copy(output, file)
		return err
	case "link":
		if len(args) != 3 || location == "/" {
			return errors.New("缺少符号链接参数")
		}
		if err := unmounted(location, false); err != nil {
			return err
		}
		return os.Symlink(args[2], location)
	case "import-file":
		if len(args) != 5 {
			return errors.New("缺少传输参数")
		}
		if err := unmounted(location, false); err != nil {
			return err
		}
		size, err := strconv.ParseInt(args[3], 10, 64)
		if err != nil || size < 0 {
			return errors.New("传输长度无效")
		}
		bits, err := strconv.ParseUint(args[4], 8, 9)
		if err != nil {
			return errors.New("文件权限无效")
		}
		return writeCopy(input, location, args[2], os.FileMode(bits), size)
	case "copy-file":
		if len(args) != 4 || !filepath.IsAbs(args[2]) {
			return errors.New("缺少复制参数")
		}
		return copyFile(filepath.Clean(args[2]), location, args[3])
	case "check-tree":
		return unmounted(location, true)
	case "check-path":
		return unmounted(location, false)
	case "save", "create", "mkdir", "delete", "rename":
		if location == "/" {
			return errors.New("不能修改容器根目录")
		}
		if err := unmounted(location, args[0] == "rename" || args[0] == "delete"); err != nil {
			return err
		}
		switch args[0] {
		case "save":
			if len(args) != 3 {
				return errors.New("缺少文件版本")
			}
			return save(location, args[2], input)
		case "create":
			f, err := os.OpenFile(location, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
			if err != nil {
				return err
			}
			return f.Close()
		case "mkdir":
			return os.Mkdir(location, 0755)
		case "delete":
			return removeContainerEntry(location)
		case "rename":
			if len(args) != 3 || !filepath.IsAbs(args[2]) {
				return errors.New("需要绝对目标路径")
			}
			target := filepath.Clean(args[2])
			if within(target, location) {
				return errors.New("目标路径无效")
			}
			if err := unmounted(target, true); err != nil {
				return err
			}
			return unix.Renameat2(unix.AT_FDCWD, location, unix.AT_FDCWD, target, unix.RENAME_NOREPLACE)
		}
		return nil
	case "batch-delete":
		return batchDelete(input)
	case "batch-check", "batch-apply":
		return batchConflicts(location, args[0] == "batch-check", input, output)
	case "resolve-stat":
		resolved, err := filepath.EvalSymlinks(location)
		if err != nil {
			return err
		}
		item, err := inspect(resolved)
		if err != nil {
			return err
		}
		return encoder.Encode(struct {
			Path      string `json:"path"`
			Directory bool   `json:"directory"`
		}{Path: resolved, Directory: item.Kind == "directory"})
	case "stat":
		item, err := inspect(location)
		if err != nil {
			return err
		}
		return encoder.Encode(item)
	case "list":
		children, err := os.ReadDir(location)
		if err != nil {
			return err
		}
		items := make([]entry, 0, len(children))
		for _, child := range children {
			item, err := inspect(filepath.Join(location, child.Name()))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			items = append(items, item)
		}
		return encoder.Encode(items)
	case "resolve":
		resolved, err := filepath.EvalSymlinks(location)
		if err != nil {
			return err
		}
		return encoder.Encode(resolved)
	case "read":
		info, err := os.Stat(location)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > 8<<20 {
			return errors.New("只能读取不超过 8 MiB 的普通文件")
		}
		f, err := os.Open(location)
		if err != nil {
			return err
		}
		defer f.Close()
		stat, err := f.Stat()
		if err != nil {
			return err
		}
		if !stat.Mode().IsRegular() {
			return errors.New("路径不是普通文件")
		}
		_, err = io.Copy(output, io.LimitReader(f, (8<<20)+1))
		return err
	case "size":
		root, err := os.Stat(location)
		if err != nil {
			return err
		}
		mountPoints, err := mounts()
		if err != nil {
			return err
		}
		skip := make(map[string]bool)
		for _, name := range mountPoints {
			skip[name] = true
		}
		var result struct {
			Size    int64 `json:"size"`
			Skipped int   `json:"skipped"`
		}
		err = filepath.WalkDir(location, func(name string, child fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := child.Info()
			if err != nil {
				return err
			}
			if name != location && (skip[name] || info.Mode()&os.ModeSymlink != 0 || info.Sys().(*syscall.Stat_t).Dev != root.Sys().(*syscall.Stat_t).Dev) {
				result.Skipped++
				if child.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if info.Mode().IsRegular() {
				result.Size += info.Size()
			}
			return nil
		})
		if err != nil {
			return err
		}
		return encoder.Encode(result)
	default:
		return errors.New("未知的子命令")
	}
}

func main() {
	var err error
	if len(os.Args) == 2 && os.Args[1] == "session" {
		err = runSession(os.Stdin, os.Stdout)
	} else {
		err = run(os.Args[1:], os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, os.ErrNotExist) {
			os.Exit(3)
		}
		if errors.Is(err, os.ErrExist) {
			os.Exit(4)
		}
		os.Exit(1)
	}
}
