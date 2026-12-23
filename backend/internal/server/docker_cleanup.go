package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

type dockerCleanupEntry struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	Files int    `json:"files"`
}

func registerDockerCleanup(group *gin.RouterGroup, store *auth.Store) {
	group.GET("/settings/cleanup", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
		defer cancel()
		items, token, err := inspectDockerCleanup(ctx)
		if err != nil {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": items, "token": token})
	})
	group.POST("/settings/cleanup", func(c *gin.Context) {
		var input struct {
			Token string `json:"token"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
			c.Status(http.StatusBadRequest)
			return
		}
		raw, err := hex.DecodeString(input.Token)
		if err != nil || len(raw) != sha256.Size {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请先预览待清理目录"})
			return
		}
		user := c.MustGet("panelUser").(*auth.User)
		returnDockerTask(c, store, *user, "docker-cleanup", "清理 Docker 数据和配置", input.Token)
	})
}

func inspectDockerCleanup(ctx context.Context) ([]dockerCleanupEntry, string, error) {
	if _, err := exec.LookPath("dockerd"); err == nil {
		return nil, "", errors.New("请先卸载 Docker Engine，再预览清理目录")
	}
	if _, err := os.Stat("/proc/self/mountinfo"); err != nil {
		return nil, "", errors.New("当前主机无法确认挂载状态，已暂停清理")
	}
	processes, err := os.ReadDir("/proc")
	if err != nil {
		return nil, "", err
	}
	for _, process := range processes {
		if !process.IsDir() || process.Name() == "" || process.Name()[0] < '0' || process.Name()[0] > '9' {
			continue
		}
		command, err := os.ReadFile(filepath.Join("/proc", process.Name(), "comm"))
		if err == nil && strings.TrimSpace(string(command)) == "dockerd" {
			return nil, "", errors.New("Docker Engine 仍在运行，已暂停清理")
		}
	}
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, "", err
	}
	dirs := []string{"/var/lib/docker", "/etc/docker"}
	if err := checkDockerCleanupBinds(ctx, dirs); err != nil {
		return nil, "", err
	}
	items := make([]dockerCleanupEntry, 0, len(dirs))
	digest := sha256.New()
	mountEscapes := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\")
	for _, path := range dirs {
		probe, err := filepath.EvalSymlinks(path)
		if errors.Is(err, os.ErrNotExist) {
			if _, lstatErr := os.Lstat(path); errors.Is(lstatErr, os.ErrNotExist) {
				continue
			}
		}
		if err != nil || probe != path {
			return nil, "", fmt.Errorf("清理目录 %s 含有符号链接或无法访问", path)
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 5 {
				continue
			}
			mount := mountEscapes.Replace(fields[4])
			if mount == path || strings.HasPrefix(mount, path+"/") {
				return nil, "", fmt.Errorf("清理目录 %s 包含挂载点 %s", path, mount)
			}
		}
		item := dockerCleanupEntry{Path: path}
		err = filepath.WalkDir(path, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if name == path && !entry.IsDir() {
				return fmt.Errorf("%s 不是目录", path)
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(digest, "%q %d %d %d\n", name, info.Mode(), info.Size(), info.ModTime().UnixNano())
			if !entry.IsDir() {
				item.Files++
				if info.Mode().IsRegular() {
					item.Bytes += info.Size()
				}
			}
			return nil
		})
		if err != nil {
			return nil, "", err
		}
		items = append(items, item)
	}
	return items, hex.EncodeToString(digest.Sum(nil)), nil
}

func checkDockerCleanupBinds(ctx context.Context, roots []string) error {
	const containers = "/var/lib/docker/containers"
	info, err := os.Lstat(containers)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.IsDir() {
		return errors.New("无法核对容器绑定挂载，已暂停清理")
	}
	entries, err := os.ReadDir(containers)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.IsDir() || !dockerContainerID.MatchString(entry.Name()) {
			continue
		}
		config := filepath.Join(containers, entry.Name(), "hostconfig.json")
		info, err := os.Lstat(config)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 2*1024*1024 {
			return errors.New("无法核对容器绑定挂载，已暂停清理")
		}
		raw, err := os.ReadFile(config)
		if err != nil {
			return err
		}
		var item struct {
			Binds  []string
			Mounts []struct{ Type, Source string }
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return errors.New("无法核对容器绑定挂载，已暂停清理")
		}
		binds := make([]string, 0, len(item.Binds)+len(item.Mounts))
		for _, bind := range item.Binds {
			source, _, _ := strings.Cut(bind, ":")
			binds = append(binds, source)
		}
		for _, mount := range item.Mounts {
			if mount.Type == "bind" {
				binds = append(binds, mount.Source)
			}
		}
		for _, bind := range binds {
			if !filepath.IsAbs(bind) {
				continue
			}
			paths := []string{filepath.Clean(bind)}
			if resolved, err := filepath.EvalSymlinks(bind); err == nil {
				paths = append(paths, resolved)
			}
			for _, path := range paths {
				for _, root := range roots {
					if root == path || strings.HasPrefix(path, root+"/") {
						return fmt.Errorf("清理范围含有容器绑定的数据目录 %s，已暂停清理", path)
					}
				}
			}
		}
	}
	return nil
}

func runDockerCleanup(ctx context.Context, expected string) (string, error) {
	items, actual, err := inspectDockerCleanup(ctx)
	if err != nil {
		return err.Error(), err
	}
	if actual != expected {
		err := errors.New("目录内容已变化，请重新预览后再清理")
		return err.Error(), err
	}
	if len(items) == 0 {
		return "没有待清理目录", nil
	}
	var output strings.Builder
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return output.String(), err
		}
		if err := os.RemoveAll(item.Path); err != nil {
			fmt.Fprintf(&output, "清理 %s 失败：%v\n", item.Path, err)
			return output.String(), err
		}
		fmt.Fprintf(&output, "已清理 %s（%d 个文件，%d 字节）\n", item.Path, item.Files, item.Bytes)
	}
	return output.String(), nil
}
