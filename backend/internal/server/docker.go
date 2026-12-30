package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

var dockerLists = map[string][]string{
	"containers": {"container", "ls", "--all", "--no-trunc"},
	"images":     {"image", "ls", "--no-trunc"},
	"networks":   {"network", "ls", "--no-trunc"},
	"volumes":    {"volume", "ls"},
	"compose":    {"compose", "ls", "--all"},
}

var dockerImageReference = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9./:_@-]{0,254}$`)

func registerDocker(api *gin.RouterGroup, store *auth.Store) {
	group := api.Group("/docker", requirePanelUser(store))
	group.POST("/settings/tasks/:action", func(c *gin.Context) {
		queueDockerPackage(c, store)
	})
	registerDockerCompose(group, store)
	registerDockerCleanup(group, store)
	registerDockerSettings(group, store)
	dockerFiles(group, store)
	group.GET("/settings", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		if _, err := exec.LookPath("docker"); err != nil {
			c.JSON(http.StatusOK, gin.H{"installed": false, "running": false})
			return
		}
		version, err := localDocker(ctx, "version", "--format", "{{.Server.Version}}").Output()
		c.JSON(http.StatusOK, gin.H{"installed": true, "running": err == nil, "version": string(bytes.TrimSpace(version))})
	})
	group.GET("/containers/:id/logs", streamDockerLogs)
	group.GET("/containers/:id/logs/export", exportDockerLogs)
	group.GET("/containers/:id/editable-config", dockerEditableContainerConfig)
	group.GET("/containers/stats", dockerContainerStats)
	group.GET("/host-capacity", func(c *gin.Context) {
		capacity, err := readDockerHostCapacity(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, capacity)
	})
	group.GET("/networks/addressing", dockerNetworkAddressing)
	group.POST("/registry/:action", func(c *gin.Context) {
		dockerRegistry(c, store)
	})
	group.POST("/resources/:kind/actions", func(c *gin.Context) {
		applyDockerAction(c, store)
	})
	group.GET("/resources/:kind/detail/:id", inspectDockerResource)
	group.GET("/resources/:kind", func(c *gin.Context) {
		kind := c.Param("kind")
		args, ok := dockerLists[kind]
		if !ok {
			c.Status(http.StatusNotFound)
			return
		}
		args = append(append([]string{}, args...), "--format", "{{json .}}")
		if kind == "compose" {
			args[len(args)-1] = "json"
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		output, err := localDocker(ctx, args...).Output()
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "无法读取 Docker 资源，请检查 Docker 服务及访问权限"})
			return
		}
		items := make([]json.RawMessage, 0)
		if kind == "compose" {
			err = json.Unmarshal(output, &items)
		} else {
			decoder := json.NewDecoder(bytes.NewReader(output))
			for {
				var item json.RawMessage
				err = decoder.Decode(&item)
				if errors.Is(err, io.EOF) {
					err = nil
					break
				}
				if err != nil {
					break
				}
				items = append(items, item)
			}
		}
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "Docker 返回了无法读取的资源列表"})
			return
		}
		if kind == "containers" && c.Query("page") != "" {
			writeDockerContainerPage(c, items)
			return
		}
		c.JSON(http.StatusOK, items)
	})
	group.POST("/images/:action", func(c *gin.Context) {
		action := c.Param("action")
		if action != "pull" && action != "push" {
			c.Status(http.StatusNotFound)
			return
		}
		var input struct {
			Reference string `json:"reference"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		if c.ShouldBindJSON(&input) != nil || !dockerImageReference.MatchString(input.Reference) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请输入有效的镜像引用"})
			return
		}
		actor := c.MustGet("panelUser").(*auth.User)
		title := map[string]string{"pull": "拉取镜像", "push": "推送镜像"}[action]
		returnDockerTask(c, store, *actor, "docker-image-"+action, title+" "+input.Reference, input.Reference)
	})
}

type dockerTaskInput struct {
	Reference string    `json:"reference"`
	Actor     auth.User `json:"actor"`
	Args      []string  `json:"args,omitempty"`
}

func returnDockerTask(c *gin.Context, store *auth.Store, actor auth.User, kind, title, reference string, args ...string) {
	payload, _ := json.Marshal(dockerTaskInput{Reference: reference, Actor: actor, Args: args})
	id, err := store.EnqueueTask(c.Request.Context(), actor.ID, kind, title, string(payload))
	if errors.Is(err, auth.ErrDockerMaintenancePending) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		authError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"id": id})
}

type dockerOutput struct {
	data   []byte
	ctx    context.Context
	prefix string
}

func (b *dockerOutput) Write(raw []byte) (int, error) {
	const limit = 64 * 1024
	count := len(raw)
	if count >= limit {
		b.data = append(b.data[:0], raw[count-limit:]...)
	} else {
		if excess := len(b.data) + count - limit; excess > 0 {
			copy(b.data, b.data[excess:])
			b.data = b.data[:len(b.data)-excess]
		}
		b.data = append(b.data, raw...)
	}
	if b.ctx != nil {
		auth.ReportTaskOutput(b.ctx, b.prefix+string(b.data))
	}
	return count, nil
}

func DockerTaskHandlers(store *auth.Store) map[string]auth.TaskHandler {
	handlers := make(map[string]auth.TaskHandler)
	registerInput := func(kind string, run func(context.Context, dockerTaskInput) (string, error)) {
		handlers[kind] = func(ctx context.Context, task auth.BackgroundTask) (string, error) {
			var input dockerTaskInput
			if err := json.Unmarshal([]byte(task.Input), &input); err != nil {
				return "无法读取 Docker 任务参数", err
			}
			target := input.Reference
			if task.Kind == "docker-cleanup" {
				target = "Docker 数据和配置"
			}
			id, err := store.BeginHostAudit(ctx, input.Actor, auth.AuditDocker, target, task.Kind, task.Title)
			if err != nil {
				return "无法写入操作审计", err
			}
			cmdCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
			defer cancel()
			output, runErr := run(cmdCtx, input)
			result := "（成功）"
			if runErr != nil {
				result = "（失败）"
			}
			if runErr != nil && errors.Is(context.Cause(cmdCtx), auth.ErrTaskCancelled) {
				result = "（已取消）"
				output += "\n任务已取消"
				runErr = auth.ErrTaskCancelled
			} else if cmdCtx.Err() != nil {
				result = "（结果未确认）"
				runErr = errors.Join(runErr, auth.ErrTaskNeedsReview)
			}
			auditCtx, stopAudit := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer stopAudit()
			if err := store.FinishHostAudit(auditCtx, id, task.Title+result); err != nil {
				return output + "\n无法更新操作审计", errors.Join(runErr, auth.ErrTaskNeedsReview)
			}
			return output, runErr
		}
	}
	register := func(kind string, run func(context.Context, string) (string, error)) {
		registerInput(kind, func(ctx context.Context, input dockerTaskInput) (string, error) {
			return run(ctx, input.Reference)
		})
	}
	registerInput("docker-container-create", func(ctx context.Context, input dockerTaskInput) (string, error) {
		return runDockerTaskCommand(ctx, append([]string{"container", "run"}, input.Args...)...)
	})
	registerInput("docker-container-update", updateDockerContainer)
	registerInput("docker-container-rebuild", rebuildDockerContainer)
	registerInput("docker-container-file-transfer", runDockerFileTransfer)
	registerInput("docker-container-file-extract", runContainerExtraction)
	registerInput("docker-container-directory-size", runContainerDirectorySize)
	for _, resource := range []string{"container", "image", "network", "volume"} {
		registerInput("docker-"+resource+"-action", func(ctx context.Context, input dockerTaskInput) (string, error) {
			return runDockerTaskCommand(ctx, append([]string{resource}, input.Args...)...)
		})
	}
	for _, action := range []string{"pull", "push"} {
		register("docker-image-"+action, func(ctx context.Context, reference string) (string, error) {
			return runDockerTaskCommand(ctx, "image", action, "--", reference)
		})
	}
	register("docker-container-prune", func(ctx context.Context, _ string) (string, error) {
		return runDockerTaskCommand(ctx, "container", "prune", "--force")
	})
	for _, action := range []string{"up", "stop", "down"} {
		register("docker-compose-"+action, func(ctx context.Context, reference string) (string, error) {
			return composeTask(ctx, reference, action)
		})
	}
	for _, action := range []string{"install", "uninstall"} {
		register("docker-package-"+action, func(ctx context.Context, _ string) (string, error) {
			return runDockerPackage(ctx, action)
		})
	}
	register("docker-cleanup", runDockerCleanup)
	register("docker-compose-import", importCompose)
	for _, action := range []string{"start", "stop", "restart"} {
		register("docker-service-"+action, func(ctx context.Context, _ string) (string, error) {
			return runDockerService(ctx, action)
		})
	}
	return handlers
}

func runDockerTaskCommand(ctx context.Context, args ...string) (string, error) {
	cmd := localDocker(ctx, args...)
	buffer := &dockerOutput{ctx: ctx}
	cmd.Stdout, cmd.Stderr = buffer, buffer
	err := cmd.Run()
	if len(buffer.data) == 0 {
		if err != nil {
			return err.Error(), err
		}
		return "Docker 操作完成", nil
	}
	return string(buffer.data), err
}

func localDocker(ctx context.Context, args ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, "docker", append([]string{"--host", "unix:///var/run/docker.sock"}, args...)...)
	for _, value := range os.Environ() {
		name, _, _ := strings.Cut(value, "=")
		switch name {
		case "DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_TLS", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH":
			continue
		}
		command.Env = append(command.Env, value)
	}
	return command
}
