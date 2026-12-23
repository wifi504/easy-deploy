package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const dockerDaemonPath = "/etc/docker/daemon.json"

var (
	dockerSettingsLock sync.Mutex
	dockerLogSize      = regexp.MustCompile(`^[1-9][0-9]{0,7}[kmg]$`)
)

type daemonOptions struct {
	Mirrors  []string `json:"mirrors"`
	LogSize  string   `json:"logSize"`
	LogFiles int      `json:"logFiles"`
}

func registerDockerSettings(group *gin.RouterGroup, store *auth.Store) {
	group.GET("/settings/config", func(c *gin.Context) {
		config, err := readDockerDaemon()
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "无法读取 Docker 配置"})
			return
		}
		var options daemonOptions
		_ = json.Unmarshal(config["registry-mirrors"], &options.Mirrors)
		var logOpts map[string]string
		_ = json.Unmarshal(config["log-opts"], &logOpts)
		options.LogSize = logOpts["max-size"]
		options.LogFiles, _ = strconv.Atoi(logOpts["max-file"])
		c.JSON(http.StatusOK, options)
	})
	group.PUT("/settings/config", func(c *gin.Context) {
		var input daemonOptions
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32*1024)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil || validateDaemonOptions(input) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请输入有效的 HTTPS 镜像地址和日志轮转参数"})
			return
		}
		audit, ok := beginHostAudit(c, store, auth.AuditDocker, dockerDaemonPath, "docker-config-save", "修改 Docker 镜像加速和日志轮转")
		if !ok {
			return
		}
		defer audit()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 20*time.Second)
		defer cancel()
		if err := saveDockerDaemon(ctx, input); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.Status(http.StatusNoContent)
	})
	group.POST("/settings/service/:action", func(c *gin.Context) {
		action := c.Param("action")
		label := map[string]string{"start": "启动", "stop": "停止", "restart": "重启"}[action]
		if label == "" || c.ContentType() != "application/json" {
			c.Status(http.StatusBadRequest)
			return
		}
		user := c.MustGet("panelUser").(*auth.User)
		returnDockerTask(c, store, *user, "docker-service-"+action, label+" Docker 服务", "docker.service")
	})
}

func validateDaemonOptions(input daemonOptions) error {
	if len(input.Mirrors) > 30 || (input.LogSize != "" && !dockerLogSize.MatchString(input.LogSize)) ||
		input.LogFiles < 0 || input.LogFiles > 1000 || (input.LogFiles > 0 && input.LogSize == "") {
		return errors.New("Docker 配置无效")
	}
	for _, value := range input.Mirrors {
		u, err := url.Parse(value)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("Docker 镜像加速地址无效")
		}
	}
	return nil
}

func readDockerDaemon() (map[string]json.RawMessage, error) {
	config := make(map[string]json.RawMessage)
	info, err := os.Lstat(dockerDaemonPath)
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256*1024 {
		return nil, errors.New("Docker daemon.json 无法读取")
	}
	raw, err := os.ReadFile(dockerDaemonPath)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &config); err != nil || config == nil {
		return nil, errors.New("Docker daemon.json 格式无效")
	}
	return config, nil
}

func saveDockerDaemon(ctx context.Context, input daemonOptions) error {
	dockerSettingsLock.Lock()
	defer dockerSettingsLock.Unlock()
	config, err := readDockerDaemon()
	if err != nil {
		return err
	}
	if len(input.Mirrors) == 0 {
		delete(config, "registry-mirrors")
	} else {
		config["registry-mirrors"], _ = json.Marshal(input.Mirrors)
	}
	var logOpts map[string]string
	if raw, ok := config["log-opts"]; ok {
		if err := json.Unmarshal(raw, &logOpts); err != nil {
			return errors.New("现有 Docker 日志配置无法读取")
		}
	}
	if logOpts == nil {
		logOpts = make(map[string]string)
	}
	delete(logOpts, "max-size")
	delete(logOpts, "max-file")
	if input.LogSize != "" {
		logOpts["max-size"] = input.LogSize
	}
	if input.LogFiles > 0 {
		logOpts["max-file"] = strconv.Itoa(input.LogFiles)
	}
	if len(logOpts) == 0 {
		delete(config, "log-opts")
	} else {
		config["log-opts"], _ = json.Marshal(logOpts)
	}
	raw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(dockerDaemonPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return errors.New("Docker 配置目录无法安全写入")
	}
	file, err := os.CreateTemp(dir, ".easy-deploy-daemon-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(append(raw, '\n'))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err := exec.CommandContext(ctx, "dockerd", "--validate", "--config-file", file.Name()).Run(); err != nil {
		return errors.New("Docker 拒绝此配置，请检查当前日志驱动及已有配置")
	}
	return os.Rename(file.Name(), dockerDaemonPath)
}

func runDockerService(ctx context.Context, action string) (string, error) {
	buffer := &dockerOutput{ctx: ctx}
	cmd := exec.CommandContext(ctx, "systemctl", action, "docker.service")
	cmd.Stdout, cmd.Stderr = buffer, buffer
	if err := cmd.Run(); err != nil {
		return string(buffer.data), err
	}
	return fmt.Sprintf("Docker 服务操作完成：%s", action), nil
}
