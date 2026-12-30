package server

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

type extractContainerMount struct {
	Type, Source, Destination string
}

func extractContainerPlan(ctx context.Context, id string) (string, map[string]string, error) {
	data, err := localDocker(ctx, "inspect", "--type", "container", id).Output()
	if err != nil {
		return "", nil, err
	}
	var containers []struct {
		Name       string
		State      struct{ Running, Restarting, Dead bool }
		HostConfig struct{ Memory int64 }
		Mounts     []extractContainerMount
	}
	if err = json.Unmarshal(data, &containers); err != nil {
		return "", nil, err
	}
	if len(containers) != 1 {
		return "", nil, os.ErrNotExist
	}
	container := containers[0]
	if container.State.Restarting || container.State.Dead {
		return "", nil, errors.New("当前容器状态不支持提取")
	}
	if container.State.Running && !containerToolMemoryTooLow(container.HostConfig.Memory) {
		if _, err := containerFileStat(ctx, id, containerToolPath); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return "", nil, err
			}
			return "", nil, errors.New("运行中的容器已安装管理工具，请使用文件传输")
		}
	}
	name := strings.TrimPrefix(container.Name, "/")
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		return "", nil, errors.New("容器名称无效")
	}
	mounts := make(map[string]string)
	for _, mount := range container.Mounts {
		if mount.Type != "bind" && mount.Type != "volume" {
			continue
		}
		destination, err := dockerPath(mount.Destination)
		if err != nil || destination == "/" || !filepath.IsAbs(mount.Source) {
			return "", nil, errors.New("无法解析挂载来源：" + mount.Destination)
		}
		if _, err := os.Stat(mount.Source); err != nil {
			return "", nil, fmt.Errorf("无法读取挂载来源 %s：%w", mount.Source, err)
		}
		mounts[strings.TrimPrefix(destination, "/")] = mount.Source
	}
	for dest, source := range mounts {
		for parent := path.Dir(dest); parent != "."; parent = path.Dir(parent) {
			if outer, ok := mounts[parent]; ok {
				relative := strings.TrimPrefix(dest, parent+"/")
				if filepath.Join(outer, relative) != filepath.Clean(source) {
					return "", nil, fmt.Errorf("嵌套挂载 /%s 无法在保留外层符号链接时独立提取", dest)
				}
				delete(mounts, dest)
				break
			}
		}
	}
	return name, mounts, nil
}

func mountCovers(mounts map[string]string, name string) bool {
	for ; name != "."; name = path.Dir(name) {
		if _, ok := mounts[name]; ok {
			return true
		}
	}
	return false
}

func containerArchiveName(name string) (string, error) {
	name = path.Clean(strings.TrimLeft(name, "/"))
	if name == ".." || strings.HasPrefix(name, "../") {
		return "", errors.New("归档路径越界")
	}
	return name, nil
}

func extractContainerArchive(root *os.Root, stream io.Reader, mounts map[string]string) error {
	reader := tar.NewReader(stream)
	symlinks := make(map[string]string)
	hardlinks := make(map[string]string)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name, err := containerArchiveName(header.Name)
		if err != nil {
			return err
		}
		if name == "." || mountCovers(mounts, name) {
			continue
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := root.MkdirAll(path.Dir(name), 0755); err != nil {
				return err
			}
			file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, os.FileMode(header.Mode)&0777)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(file, reader)
			if err := errors.Join(copyErr, file.Close()); err != nil {
				return err
			}
		case tar.TypeSymlink:
			target := header.Linkname
			if !path.IsAbs(target) {
				target = path.Join("/", path.Dir(name), target)
			}
			relative, err := filepath.Rel(path.Join("/", path.Dir(name)), path.Clean(target))
			if err != nil {
				return err
			}
			symlinks[name] = relative
		case tar.TypeLink:
			target, err := containerArchiveName(header.Linkname)
			if err != nil {
				return err
			}
			if !mountCovers(mounts, target) {
				hardlinks[name] = target
			}
		}
	}
	for len(hardlinks) > 0 {
		before := len(hardlinks)
		for name, target := range hardlinks {
			if _, pending := hardlinks[target]; pending {
				continue
			}
			if err := root.MkdirAll(path.Dir(name), 0755); err != nil {
				return err
			}
			if err := root.Link(target, name); err != nil {
				return err
			}
			delete(hardlinks, name)
		}
		if len(hardlinks) == before {
			return errors.New("归档包含循环硬链接")
		}
	}
	// 最后才创建链接，确保提取期间的写入不会穿过链接。
	for name, source := range mounts {
		symlinks[name] = source
	}
	for name := range symlinks {
		if err := root.MkdirAll(path.Dir(name), 0755); err != nil {
			return err
		}
	}
	for name, source := range symlinks {
		if err := root.Symlink(source, name); err != nil {
			return err
		}
	}
	return nil
}

func extractContainerTarget(ctx context.Context, id, destination string) (string, string, map[string]string, error) {
	directory, err := dockerPath(destination)
	if err != nil {
		return "", "", nil, err
	}
	info, err := os.Stat(directory)
	if err != nil {
		return "", "", nil, err
	}
	if !info.IsDir() {
		return "", "", nil, errors.New("目标必须是宿主机目录")
	}
	name, mounts, err := extractContainerPlan(ctx, id)
	if err != nil {
		return "", "", nil, err
	}
	if _, err := os.Lstat(filepath.Join(directory, name)); err == nil {
		return "", "", nil, errDockerFileChanged
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", nil, err
	}
	return directory, name, mounts, nil
}

func queueContainerExtraction(c *gin.Context, ctx context.Context, store *auth.Store, id string) {
	var input struct {
		Destination string `json:"destination"`
	}
	if c.ShouldBindJSON(&input) != nil {
		fileDockerError(c, errors.New("请选择提取目录"))
		return
	}
	directory, name, _, err := extractContainerTarget(ctx, id, input.Destination)
	if err != nil {
		fileDockerError(c, err)
		return
	}
	actor := c.MustGet("panelUser").(*auth.User)
	returnDockerTask(c, store, *actor, "docker-container-file-extract", "提取容器文件 "+name, id, directory)
}

func runContainerExtraction(ctx context.Context, input dockerTaskInput) (string, error) {
	if len(input.Args) != 1 || !dockerFileID.MatchString(input.Reference) {
		return "", errors.New("提取任务参数无效")
	}
	directory, name, mounts, err := extractContainerTarget(ctx, input.Reference, input.Args[0])
	if err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(directory, ".easy-deploy-extract-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	root, err := os.OpenRoot(stage)
	if err != nil {
		return "", err
	}
	defer root.Close()
	auth.ReportTaskOutput(ctx, "正在提取容器文件")
	readCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := localDocker(readCtx, "export", input.Reference)
	stream, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	if err := extractContainerArchive(root, stream, mounts); err != nil {
		cancel()
		_ = cmd.Wait()
		return "", err
	}
	// 读完 tar 的结尾填充，避免提前关闭 Docker 的输出管道。
	if _, err := io.Copy(io.Discard, stream); err != nil {
		cancel()
		_ = cmd.Wait()
		return "", err
	}
	if err := cmd.Wait(); err != nil {
		return "", fmt.Errorf("Docker 导出失败：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	parent, err := os.OpenRoot(directory)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	if err := renameManagedNoReplace(parent, filepath.Base(stage), name); err != nil {
		return "", err
	}
	return "已提取至 " + filepath.Join(directory, name), nil
}
