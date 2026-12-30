package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wifi504/easy-deploy/backend/internal/fileops"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

type dockerTransferInput struct {
	Direction   string             `json:"direction"`
	Source      string             `json:"source"`
	Destination string             `json:"destination"`
	Strategy    fileops.Strategy   `json:"strategy"`
	Conflicts   []fileops.Conflict `json:"conflicts"`
}

func dockerTransferFiles(ctx context.Context, root *os.Root, id string, input dockerTransferInput) (fileops.Files, string, string, error) {
	source, err := dockerPath(input.Source)
	if err != nil || source == "/" {
		return fileops.Files{}, "", "", errors.New("请选择文件或非根目录作为来源")
	}
	dest, err := dockerPath(input.Destination)
	if err != nil {
		return fileops.Files{}, "", "", err
	}
	target := path.Join(dest, path.Base(source))
	host, container := managedConflictFiles(root), containerConflictFiles(ctx, id)
	from, to := host, container
	containerPath := target
	switch input.Direction {
	case "toHost":
		from, to = container, host
		containerPath = source
	case "toContainer":
	default:
		return fileops.Files{}, "", "", errors.New("传输方向无效")
	}
	if _, err := containerToolExec(ctx, id, "check-tree", containerPath); err != nil {
		return fileops.Files{}, "", "", err
	}
	dir, err := to.Stat(dest)
	if err != nil {
		return fileops.Files{}, "", "", err
	}
	if !dir.Mode.IsDir() {
		return fileops.Files{}, "", "", errFileType
	}
	ops := fileops.Files{
		Stat: func(location string) (fileops.Entry, error) {
			if name, ok := strings.CutPrefix(location, "/source"); ok {
				return from.Stat(name)
			}
			return to.Stat(strings.TrimPrefix(location, "/target"))
		},
		List: func(location string) ([]string, error) {
			return from.List(strings.TrimPrefix(location, "/source"))
		},
		Mkdir: func(location string) error {
			return to.Mkdir(strings.TrimPrefix(location, "/target"))
		},
		Publish: func(source, target string, allowed *fileops.Conflict) error {
			source = strings.TrimPrefix(source, "/source")
			target = strings.TrimPrefix(target, "/target")
			if input.Direction == "toContainer" {
				name, err := managedPath(source)
				if err != nil {
					return err
				}
				item, err := root.Lstat(name)
				if err != nil {
					return err
				}
				if item.Mode()&os.ModeSymlink != 0 {
					link, err := root.Readlink(name)
					if err != nil {
						return err
					}
					_, err = containerToolExec(ctx, id, "link", target, link)
					return err
				}
				file, info, err := openRegularFile(root, name)
				if err != nil {
					return err
				}
				defer file.Close()
				revision := ""
				if allowed != nil {
					revision = allowed.Revision
				}
				err = containerToolStream(ctx, file, io.Discard, "import-file", target, revision, strconv.FormatInt(info.Size(), 10), strconv.FormatUint(uint64(info.Mode().Perm()), 8))
				return err
			}
			var item struct {
				dockerBrowserEntry
				Mode os.FileMode
			}
			if _, err := containerToolExec(ctx, id, "check-path", source); err != nil {
				return err
			}
			if err := containerToolJSON(ctx, id, &item, "stat", source); err != nil {
				return err
			}
			targetName, err := managedPath(target)
			if err != nil {
				return err
			}
			if err := checkManagedParent(root, targetName); err != nil {
				return err
			}
			if item.Kind == "symlink" {
				return root.Symlink(item.LinkTarget, targetName)
			}
			if item.Kind != "file" {
				return errFileType
			}
			stage := path.Join(path.Dir(target), ".easy-deploy-copy-"+rand.Text())
			stageName, err := managedPath(stage)
			if err != nil {
				return err
			}
			if err := checkManagedParent(root, stageName); err != nil {
				return err
			}
			file, err := root.OpenFile(stageName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			defer root.Remove(stageName)
			copyErr := containerToolStream(ctx, nil, file, "export-file", source)
			if err := errors.Join(copyErr, file.Close()); err != nil {
				return err
			}
			if err := root.Chmod(stageName, item.Mode.Perm()); err != nil {
				return err
			}
			if allowed == nil {
				return renameManagedNoReplace(root, stageName, targetName)
			}
			existing, err := host.Stat(target)
			if err != nil || !existing.Mode.IsRegular() || existing.Revision != allowed.Revision {
				return fs.ErrExist
			}
			return root.Rename(stageName, targetName)
		},
	}
	return ops, "/source" + source, "/target" + target, nil
}

func dockerTransferRequest(c *gin.Context, ctx context.Context, store *auth.Store, id string, submit bool) {
	var input dockerTransferInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
	if c.ShouldBindJSON(&input) != nil || checkConflictStrategy(input.Strategy) != nil {
		fileDockerError(c, errors.New("传输参数无效"))
		return
	}
	ctx, closeSession, err := withContainerToolSession(ctx, id)
	if err != nil {
		fileDockerError(c, err)
		return
	}
	defer closeSession()
	root, err := os.OpenRoot(string(filepath.Separator))
	if err != nil {
		fileDockerError(c, err)
		return
	}
	defer root.Close()
	files, source, target, err := dockerTransferFiles(ctx, root, id, input)
	if err != nil {
		fileDockerError(c, err)
		return
	}
	conflicts := make([]fileops.Conflict, 0)
	if err := fileops.Preflight(ctx, files, source, target, &conflicts); err != nil {
		fileDockerError(c, err)
		return
	}
	for i := range conflicts {
		conflicts[i].Path = strings.TrimPrefix(conflicts[i].Path, "/target")
	}
	if !submit {
		c.JSON(http.StatusOK, gin.H{"target": strings.TrimPrefix(target, "/target"), "conflicts": conflicts})
		return
	}
	if input.Strategy == "" || (input.Strategy == fileops.Overwrite && !fileops.SameConflicts(input.Conflicts, conflicts)) {
		fileDockerError(c, errDockerFileChanged)
		return
	}
	payload, err := json.Marshal(input)
	if err != nil {
		fileDockerError(c, err)
		return
	}
	actor := c.MustGet("panelUser").(*auth.User)
	returnDockerTask(c, store, *actor, "docker-container-file-transfer", "容器文件传输", id, string(payload))
}

func runDockerFileTransfer(ctx context.Context, task dockerTaskInput) (output string, resultErr error) {
	log := &dockerOutput{ctx: ctx}
	defer func() {
		if resultErr != nil {
			fmt.Fprintf(log, "传输失败：%v\n", resultErr)
		}
		output = log.prefix + string(log.data)
	}()
	var input dockerTransferInput
	switch len(task.Args) {
	case 1:
		if err := json.Unmarshal([]byte(task.Args[0]), &input); err != nil {
			return "", err
		}
	case 4:
		// 旧任务没有保存目标版本，只能传输尚未出现同名项的位置。
		input = dockerTransferInput{Direction: task.Args[0], Source: task.Args[1], Destination: task.Args[2], Strategy: fileops.Skip}
	default:
		return "", os.ErrInvalid
	}
	if !dockerFileID.MatchString(task.Reference) || input.Strategy == "" || checkConflictStrategy(input.Strategy) != nil {
		return "", errors.New("传输任务参数无效")
	}
	direction := "宿主机 → 容器"
	if input.Direction == "toHost" {
		direction = "容器 → 宿主机"
	}
	log.prefix = fmt.Sprintf("传输方向：%s\n来源：%q\n目标目录：%q\n", direction, input.Source, input.Destination)
	fmt.Fprintln(log, "正在检查传输路径和容器管理工具")
	lock := containerFilesLock(task.Reference)
	lock.Lock()
	defer lock.Unlock()
	if err := ensureVerifiedContainerTool(ctx, task.Reference); err != nil {
		return "", err
	}
	ctx, recheck := trackContainerToolFailure(ctx, task.Reference)
	defer recheck()
	ctx, closeSession, err := withContainerToolSession(ctx, task.Reference)
	if err != nil {
		return "", err
	}
	defer closeSession()
	root, err := os.OpenRoot(string(filepath.Separator))
	if err != nil {
		return "", err
	}
	defer root.Close()
	files, source, target, err := dockerTransferFiles(ctx, root, task.Reference, input)
	if err != nil {
		return "", err
	}
	for i := range input.Conflicts {
		input.Conflicts[i].Path = "/target" + input.Conflicts[i].Path
	}
	fmt.Fprintln(log, "开始复制")
	created, copied := 0, 0
	mkdir := files.Mkdir
	files.Mkdir = func(location string) error {
		if err := mkdir(location); err != nil {
			return err
		}
		created++
		fmt.Fprintf(log, "已创建目录 %q\n", strings.TrimPrefix(location, "/target"))
		return nil
	}
	publish := files.Publish
	files.Publish = func(source, target string, allowed *fileops.Conflict) error {
		if err := publish(source, target, allowed); err != nil {
			if !errors.Is(err, os.ErrExist) {
				return fmt.Errorf("写入 %q：%w", strings.TrimPrefix(target, "/target"), err)
			}
			return err
		}
		copied++
		format := "已复制 %q → %q\n"
		if allowed != nil {
			format = "已覆盖 %q → %q\n"
		}
		fmt.Fprintf(log, format, strings.TrimPrefix(source, "/source"), strings.TrimPrefix(target, "/target"))
		return nil
	}
	var skipped []string
	_, err = fileops.Apply(ctx, files, source, target, input.Strategy, fileops.Approvals(input.Conflicts), false, &skipped)
	for _, entry := range skipped {
		fmt.Fprintf(log, "已跳过 %q\n", strings.TrimPrefix(entry, "/target"))
	}
	fmt.Fprintf(log, "已复制 %d 项，创建 %d 个目录，跳过 %d 项\n", copied, created, len(skipped))
	return "", err
}
