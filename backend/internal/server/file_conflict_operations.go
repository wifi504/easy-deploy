package server

import (
	"context"
	"crypto/rand"
	"errors"
	"github.com/wifi504/easy-deploy/backend/internal/fileops"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

func managedConflictFiles(root *os.Root) fileops.Files {
	stat := func(location string) (fileops.Entry, error) {
		name, err := managedPath(location)
		if err != nil {
			return fileops.Entry{}, err
		}
		if err := checkManagedParent(root, name); err != nil {
			return fileops.Entry{}, err
		}
		info, err := root.Lstat(name)
		if err != nil {
			return fileops.Entry{}, err
		}
		revision := conflictFileVersion(info)
		return fileops.Entry{Mode: info.Mode(), Revision: revision}, nil
	}
	return fileops.Files{
		Stat: stat,
		List: func(location string) ([]string, error) {
			name, err := managedPath(location)
			if err != nil {
				return nil, err
			}
			if item, err := regularOrDirectory(root, name); err != nil {
				return nil, err
			} else if !item.IsDir() {
				return nil, errFileType
			}
			entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(name))
			if err != nil {
				return nil, err
			}
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			return names, nil
		},
		Mkdir: func(location string) error {
			name, err := managedPath(location)
			if err != nil {
				return err
			}
			if err := checkManagedParent(root, name); err != nil {
				return err
			}
			return root.Mkdir(name, 0755)
		},
		Publish: func(source, target string, approved *fileops.Conflict) error {
			src, err := managedPath(source)
			if err != nil {
				return err
			}
			dst, err := managedPath(target)
			if err != nil {
				return err
			}
			if err := checkManagedParent(root, dst); err != nil {
				return err
			}
			item, err := root.Lstat(src)
			if err != nil {
				return err
			}
			if item.Mode()&os.ModeSymlink != 0 && approved == nil {
				link, err := root.Readlink(src)
				if err != nil {
					return err
				}
				return root.Symlink(link, dst)
			}
			file, info, err := openRegularFile(root, src)
			if err != nil {
				return err
			}
			defer file.Close()
			stage := path.Join(path.Dir(target), ".easy-deploy-copy-"+rand.Text())
			return publishManagedConflict(root, stat, target, stage, approved, file, info.Mode().Perm())
		},
		Remove: func(location string) error {
			name, err := managedPath(location)
			if err != nil {
				return err
			}
			return root.Remove(name)
		},
	}
}

func publishManagedConflict(root *os.Root, stat func(string) (fileops.Entry, error), target, stage string, approved *fileops.Conflict, data io.Reader, mode fs.FileMode) error {
	dst, err := managedPath(target)
	if err != nil {
		return err
	}
	temporary, err := managedPath(stage)
	if err != nil {
		return err
	}
	if err := createManagedFile(root, temporary, data); err != nil {
		return err
	}
	defer root.Remove(temporary)
	if err := root.Chmod(temporary, mode); err != nil {
		return err
	}
	if approved == nil {
		return renameManagedNoReplace(root, temporary, dst)
	}
	current, err := stat(target)
	if err != nil || !current.Mode.IsRegular() || current.Revision != approved.Revision {
		return fs.ErrExist
	}
	return root.Rename(temporary, dst)
}

func containerConflictFiles(ctx context.Context, id string) fileops.Files {
	return fileops.Files{
		Stat: func(location string) (fileops.Entry, error) {
			if name, err := dockerPath(location); err != nil || name != location {
				return fileops.Entry{}, fs.ErrInvalid
			}
			var item struct {
				Mode     fs.FileMode
				Revision string
			}
			err := containerToolJSON(ctx, id, &item, "stat", location)
			return fileops.Entry{Mode: item.Mode, Revision: item.Revision}, err
		},
		List: func(location string) ([]string, error) {
			var entries []dockerBrowserEntry
			if err := containerToolJSON(ctx, id, &entries, "list", location); err != nil {
				return nil, err
			}
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				if entry.Name == "" || entry.Name == "." || entry.Name == ".." || path.Base(entry.Name) != entry.Name {
					return nil, fs.ErrInvalid
				}
				names = append(names, entry.Name)
			}
			return names, nil
		},
		Mkdir: func(location string) error {
			_, err := containerToolExec(ctx, id, "mkdir", location)
			return err
		},
		Remove: func(location string) error {
			_, err := containerToolExec(ctx, id, "delete", location)
			return err
		},
		Publish: func(source, target string, allowed *fileops.Conflict) error {
			// 先通过容器用户打开源，再通用发布接口接收数据。
			if _, err := containerToolExec(ctx, id, "check-tree", source); err != nil {
				return err
			}
			for _, name := range []string{source, target} {
				if _, err := dockerPath(name); err != nil {
					return err
				}
			}
			revision := ""
			if allowed != nil {
				revision = allowed.Revision
			}
			_, err := containerToolExec(ctx, id, "copy-file", target, source, revision)
			return err
		},
	}
}

func checkBatchTarget(ctx context.Context, files fileops.Files, input fileBatchInput) ([]fileops.Conflict, error) {
	destination, err := files.Stat(input.Destination)
	if err != nil {
		return nil, err
	}
	if !destination.Mode.IsDir() {
		return nil, errFileType
	}
	conflicts := make([]fileops.Conflict, 0)
	for _, item := range input.Entries {
		source := path.Clean(item.Path)
		target := path.Join(input.Destination, path.Base(source))
		if source != target && withinFileTree(input.Destination, source) {
			return nil, fs.ErrInvalid
		}
		if err := fileops.Preflight(ctx, files, source, target, &conflicts); err != nil {
			return nil, err
		}
	}
	return conflicts, nil
}

func withinFileTree(candidate, root string) bool {
	return candidate == root || (len(candidate) > len(root) && candidate[:len(root)] == root && candidate[len(root)] == '/')
}

func checkConflictStrategy(strategy fileops.Strategy) error {
	switch strategy {
	case "", fileops.Overwrite, fileops.Skip, fileops.Rename:
		return nil
	default:
		return errors.New("同名处理策略无效")
	}
}
