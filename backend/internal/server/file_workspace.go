package server

import (
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const fileWorkspaceReadme = `Easy Deploy 文件操作暂存目录

transfers 存放上传暂存数据，供暂停或中断后继续上传。
archives 存放压缩、解压和分卷操作的中间文件。

这些文件和目标位置在同一个挂载点。处理结束后，结果移到目标位置，面板清理相应的暂存任务目录。

有运行中的任务或仍需续传的上传时，请保留本目录。若不再需要这些任务，请先在面板取消。确认没有运行中或待续传的任务后，可删除遗留的暂存目录。Easy Deploy 的主数据目录另有用途，请勿删除。
`

var fileWorkspaceMu sync.Mutex

func createFileWorkspace(root *os.Root, dataDir, target, kind, id string, excluded []string) (string, error) {
	fileWorkspaceMu.Lock()
	defer fileWorkspaceMu.Unlock()
	// 必须是同一挂载实例，设备号相同的绑定挂载也可能无法原子移动。
	mountID, mountErr := transferMountID(root, target)
	fallback := filepath.Join(target, ".easy-deploy")
	var candidates []string
	if mountErr == nil {
		if data, err := filepath.Rel(root.Name(), dataDir); err == nil && filepath.IsLocal(data) {
			if id, err := transferMountID(root, data); err == nil && id == mountID {
				candidates = append(candidates, data)
			}
		}
		mount := target
		for mount != "." {
			next := filepath.Dir(mount)
			if id, err := transferMountID(root, next); err != nil || id != mountID {
				break
			}
			mount = next
		}
		candidates = append(candidates, filepath.Join(mount, ".easy-deploy"))
	}
	candidates = append(candidates, fallback)
	seen := map[string]bool{}
	var stageErr error
	for _, base := range candidates {
		if seen[base] {
			continue
		}
		seen[base] = true
		stage := filepath.Join(base, kind, id)
		// 暂存区不能落在正在压缩的目录里，否则归档可能包含自身。
		if slices.ContainsFunc(excluded, func(source string) bool {
			return stage == source || strings.HasPrefix(stage, source+string(filepath.Separator))
		}) {
			continue
		}
		if err := makeFileWorkspace(root, dataDir, base, stage, mountID, mountErr == nil); err != nil {
			stageErr = errors.Join(stageErr, err)
			continue
		}
		return stage, nil
	}
	return "", errors.Join(errors.New("无法在目标挂载点创建暂存目录"), stageErr)
}

func makeFileWorkspace(root *os.Root, dataDir, base, stage string, mountID uint64, checkMount bool) (err error) {
	var created []string
	defer func() {
		if err != nil {
			for i := len(created) - 1; i >= 0; i-- {
				_ = root.Remove(created[i])
			}
		}
	}()
	for _, name := range []string{base, filepath.Dir(stage), stage} {
		if err := root.Mkdir(name, 0o700); err == nil {
			created = append(created, name)
		} else if !errors.Is(err, fs.ErrExist) {
			return err
		}
		info, err := regularOrDirectory(root, name)
		if err != nil {
			return err
		}
		if !info.IsDir() || !transferStageOwned(info) {
			return fs.ErrPermission
		}
		if checkMount {
			if id, err := transferMountID(root, name); err != nil || id != mountID {
				return fs.ErrInvalid
			}
		}
	}
	return writeWorkspaceReadme(root, dataDir, base)
}

func writeWorkspaceReadme(root *os.Root, dataDir, base string) error {
	info, err := root.Stat(base)
	if err != nil {
		return err
	}
	data, err := os.Stat(dataDir)
	if err != nil || os.SameFile(info, data) {
		return err
	}
	name := filepath.Join(base, "README")
	// 只升级面板自己写入的旧上传说明，保留其他 README。
	if info, err := root.Lstat(name); err == nil {
		if workspaceReadmeMatches(root, name, info, fileWorkspaceReadme) {
			return nil
		}
		if !workspaceReadmeMatches(root, name, info, transferStageReadme) {
			return fs.ErrExist
		}
		temporary := filepath.Join(base, ".readme-"+rand.Text())
		if err := createWorkspaceReadme(root, temporary); err != nil {
			return err
		}
		defer root.Remove(temporary)
		return root.Rename(temporary, name)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return createWorkspaceReadme(root, name)
}

func createWorkspaceReadme(root *os.Root, name string) error {
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := io.WriteString(file, fileWorkspaceReadme)
	if err = errors.Join(writeErr, file.Close()); err != nil {
		_ = root.Remove(name)
	}
	return err
}

func workspaceReadmeMatches(root *os.Root, name string, info fs.FileInfo, expected string) bool {
	if !info.Mode().IsRegular() || info.Size() != int64(len(expected)) {
		return false
	}
	file, actual, err := openRegularFile(root, name)
	if err != nil {
		return false
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, int64(len(expected))+1))
	return err == nil && os.SameFile(info, actual) && string(content) == expected
}

func removeFileWorkspace(root *os.Root, dataDir, stage string, discard bool) error {
	fileWorkspaceMu.Lock()
	defer fileWorkspaceMu.Unlock()
	directory := filepath.Dir(stage)
	kind := filepath.Base(directory)
	if !filepath.IsLocal(stage) || (kind != "archives" && kind != "transfers") {
		return fs.ErrInvalid
	}
	remove := root.Remove
	if discard {
		remove = root.RemoveAll
	}
	if err := remove(stage); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	base := filepath.Dir(directory)
	if filepath.Base(base) != ".easy-deploy" {
		return nil
	}
	info, err := root.Lstat(base)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 || !transferStageOwned(info) {
		return nil
	}
	if data, err := os.Stat(dataDir); err != nil || os.SameFile(info, data) {
		return nil
	}
	if info, err := root.Lstat(directory); err == nil && info.IsDir() && transferStageOwned(info) {
		_ = root.Remove(directory)
	}
	dir, err := root.Open(base)
	if err != nil {
		return nil
	}
	names, err := dir.Readdirnames(2)
	_ = dir.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil
	}
	if len(names) == 1 && names[0] == "README" {
		name := filepath.Join(base, "README")
		if info, err := root.Lstat(name); err == nil && (workspaceReadmeMatches(root, name, info, fileWorkspaceReadme) ||
			workspaceReadmeMatches(root, name, info, transferStageReadme)) {
			_ = root.Remove(name)
		}
	}
	_ = root.Remove(base)
	return nil
}
