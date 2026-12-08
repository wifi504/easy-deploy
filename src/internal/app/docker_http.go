package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/platform"
	"github.com/wifi504/easy-deploy/internal/store"
)

func (a *App) dockerAPI(w http.ResponseWriter, r *http.Request, kind, action string) error {
	if kind == "settings" {
		return a.daemonSettings(w, r)
	}
	if kind == "" {
		return fail(404, "请选择 Docker 资源")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if r.Method == "GET" {
		var args []string
		switch kind {
		case "containers", "compose":
			args = []string{"docker", "ps", "-a", "--format", "{{json .}}"}
		case "images":
			args = []string{"docker", "image", "ls", "--format", "{{json .}}"}
		case "networks":
			args = []string{"docker", "network", "ls", "--format", "{{json .}}"}
		case "volumes":
			args = []string{"docker", "volume", "ls", "--format", "{{json .}}"}
		case "info":
			args = []string{"docker", "info", "--format", "{{json .}}"}
		default:
			return fail(404, "资源不存在")
		}
		result, err := a.Runner.Run(ctx, args, nil, "", nil)
		if err != nil {
			return fail(503, "Docker 不可用: "+result.Output)
		}
		list := []map[string]any{}
		for _, line := range strings.Split(strings.TrimSpace(result.Output), "\n") {
			var v map[string]any
			if json.Unmarshal([]byte(line), &v) == nil {
				list = append(list, v)
			}
		}
		send(w, 200, list)
		return nil
	}
	if r.Method != "POST" {
		return fail(405, "请使用 POST")
	}
	var input struct {
		ID      string `json:"id"`
		Action  string `json:"action"`
		Confirm bool   `json:"confirm"`
	}
	if err := body(r, &input); err != nil {
		return err
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]*$`).MatchString(input.ID) {
		return fail(400, "资源 ID 格式无效")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.maintenance || len(a.active) > 0 {
		return fail(409, "部署或维护中，暂不允许手工修改 Docker")
	}
	services, _ := store.List[model.Service](a.Store, "service")
	if input.Action == "remove" {
		if !input.Confirm {
			return fail(400, "删除需确认")
		}
	}
	var args []string
	switch kind {
	case "containers":
		switch input.Action {
		case "logs":
			args = []string{"docker", "logs", "--timestamps", "--tail", "2000", input.ID}
		case "inspect":
			args = []string{"docker", "inspect", "--format", "{{json .State}}", input.ID}
		case "start", "stop", "restart", "pause", "unpause":
			args = []string{"docker", input.Action, input.ID}
		case "remove":
			args = []string{"docker", "rm", input.ID}
		default:
			return fail(400, "操作不支持")
		}
	case "images":
		if input.Action == "inspect" {
			args = []string{"docker", "image", "inspect", "--format", `{"Id":{{json .Id}},"RepoTags":{{json .RepoTags}},"RepoDigests":{{json .RepoDigests}},"Size":{{json .Size}}}`, input.ID}
		} else if input.Action == "remove" {
			args = []string{"docker", "image", "rm", input.ID}
		} else {
			return fail(400, "仅支持删除")
		}
	case "networks":
		if input.Action == "inspect" {
			args = []string{"docker", "network", "inspect", input.ID}
		} else if input.Action != "remove" || input.ID == "bridge" || input.ID == "host" || input.ID == "none" {
			return fail(400, "该网络不可删除")
		} else {
			args = []string{"docker", "network", "rm", input.ID}
		}
	case "volumes":
		if input.Action == "inspect" {
			args = []string{"docker", "volume", "inspect", input.ID}
		} else if input.Action == "remove" {
			args = []string{"docker", "volume", "rm", input.ID}
		} else {
			return fail(400, "仅支持删除")
		}
	default:
		return fail(400, "不支持该操作")
	}
	affected, err := a.protectDockerAction(ctx, services, kind, input.ID, input.Action)
	if err != nil {
		return err
	}
	result, err := a.Runner.Run(ctx, args, nil, "", nil)
	if err == nil {
		a.markDockerDrift(affected)
	}
	a.Store.Log("system", "system", "", "info", "docker", strings.Join(args[:min(3, len(args))], " ")+"\n"+result.Output)
	send(w, 200, map[string]any{"result": result, "ok": err == nil})
	return nil
}

type daemonConfig struct {
	Insecure     []string `json:"insecure_registries"`
	Mirrors      []string `json:"registry_mirrors"`
	Apply        bool     `json:"apply"`
	OriginalHash string   `json:"original_hash"`
}

func (a *App) daemonSettings(w http.ResponseWriter, r *http.Request) error {
	if os.Getenv("DOCKER_HOST") != "" || os.Getenv("DOCKER_CONTEXT") != "" {
		return fail(400, "设置了 Docker endpoint/context 覆盖，不能自动修改本机默认 daemon")
	}
	path := "/etc/docker/daemon.json"
	old, err := os.ReadFile(path)
	existed := true
	if os.IsNotExist(err) {
		old = []byte("{}")
		existed = false
	} else if err != nil {
		return err
	}
	var current map[string]any
	if json.Unmarshal(old, &current) != nil {
		return fail(400, "现有 daemon.json 无效，拒绝覆盖")
	}
	if r.Method == "GET" {
		send(w, 200, map[string]any{"insecure_registries": current["insecure-registries"], "registry_mirrors": current["registry-mirrors"], "original_hash": hash(string(old))})
		return nil
	}
	var input daemonConfig
	if err = body(r, &input); err != nil {
		return err
	}
	if !input.Apply {
		return fail(400, "需明确确认应用并重启 Docker")
	}
	if input.OriginalHash != hash(string(old)) {
		return fail(409, "Docker 配置已改变，请刷新")
	}
	for _, m := range input.Mirrors {
		u, parseErr := url.Parse(m)
		if parseErr != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return fail(400, "镜像地址必须使用 HTTP(S)")
		}
	}
	for _, v := range input.Insecure {
		if strings.Contains(v, "://") || strings.ContainsAny(v, " \r\n") {
			return fail(400, "不安全仓库请填 host:port，不加协议头")
		}
	}
	a.mu.Lock()
	if len(a.active) > 0 || a.maintenance {
		a.mu.Unlock()
		return fail(409, "部署/维护中不可重启 Docker")
	}
	a.maintenance = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.maintenance = false
		a.mu.Unlock()
	}()
	current["insecure-registries"] = input.Insecure
	current["registry-mirrors"] = input.Mirrors
	b, _ := json.MarshalIndent(current, "", "  ")
	temp := filepath.Join(a.Store.Dir, "tmp", "daemon-"+store.ID()+".json")
	if err = os.MkdirAll(filepath.Dir(temp), 0700); err != nil {
		return err
	}
	if err = os.WriteFile(temp, b, 0600); err != nil {
		return err
	}
	defer os.Remove(temp)
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	security, securityErr := a.Runner.Run(ctx, []string{"docker", "info", "--format", "{{json .SecurityOptions}}"}, nil, "", nil)
	if securityErr != nil || strings.Contains(security.Output, "rootless") {
		return fail(400, "无法确认常规本机 Docker Engine，拒绝修改配置")
	}
	startCommand, startErr := a.Runner.Run(ctx, []string{"systemctl", "show", "docker", "-p", "ExecStart", "--value"}, nil, "", nil)
	if startErr != nil || strings.Contains(startCommand.Output, "--config-file") || strings.Contains(startCommand.Output, "--insecure-registry") || strings.Contains(startCommand.Output, "--registry-mirror") {
		return fail(400, "Docker 启动参数有自定义配置或无法检测，拒绝覆盖默认 daemon.json")
	}
	check, err := a.Runner.Run(ctx, []string{"dockerd", "--validate", "--config-file", temp}, nil, "", nil)
	if err != nil {
		return fail(400, "Docker 配置验证失败: "+check.Output)
	}
	backup := filepath.Join(a.Store.Dir, "backups", "daemon-"+store.ID()+".json")
	if err = os.MkdirAll(filepath.Dir(backup), 0700); err != nil {
		return err
	}
	if err = os.WriteFile(backup, old, 0600); err != nil {
		return err
	}
	if err = platform.AtomicWrite(path, b, 0644); err != nil {
		return err
	}
	result, err := a.Runner.Run(ctx, []string{"systemctl", "restart", "docker"}, nil, "", nil)
	if err == nil {
		result, err = a.Runner.Run(ctx, []string{"docker", "info", "--format", "{{json .RegistryConfig}}"}, nil, "", nil)
	}
	if err != nil {
		if existed {
			_ = platform.AtomicWrite(path, old, 0644)
		} else {
			_ = os.Remove(path)
		}
		_, restoreErr := a.Runner.Run(ctx, []string{"systemctl", "restart", "docker"}, nil, "", nil)
		a.Store.Log("system", "system", "", "error", "docker-settings", fmt.Sprint(err, "; restore=", restoreErr))
		return errors.New("应用失败，已尝试恢复原配置；请查看系统日志核对 Docker")
	}
	a.Store.Log("system", "system", "", "info", "docker-settings", result.Output)
	send(w, 200, map[string]any{"ok": true, "result": result})
	return nil
}
