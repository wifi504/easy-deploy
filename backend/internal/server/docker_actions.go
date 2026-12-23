package server

import (
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

var dockerObjectName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

func applyDockerAction(c *gin.Context, store *auth.Store) {
	var input struct {
		Action  string                 `json:"action"`
		Target  string                 `json:"target"`
		Name    string                 `json:"name"`
		Targets []string               `json:"targets"`
		Image   string                 `json:"image"`
		Ports   []string               `json:"ports"`
		Config  dockerContainerOptions `json:"config"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
	if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求格式无效"})
		return
	}
	var args []string
	switch c.Param("kind") {
	case "containers":
		if input.Action == "prune" {
			actor := c.MustGet("panelUser").(*auth.User)
			returnDockerTask(c, store, *actor, "docker-container-prune", "清理容器", "所有已停止的容器")
			return
		}
		if input.Action == "create" || (input.Action == "rebuild" && dockerContainerID.MatchString(input.Target)) {
			name := input.Target
			if input.Action == "rebuild" {
				name = input.Name
			}
			options, err := input.Config.createArgs(name, input.Image, input.Ports)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			if !input.Config.checkHostCapacity(c) {
				return
			}
			actor := c.MustGet("panelUser").(*auth.User)
			if input.Action == "rebuild" {
				returnDockerTask(c, store, *actor, "docker-container-rebuild", "重建容器 "+name, input.Target, options...)
				return
			}
			returnDockerTask(c, store, *actor, "docker-container-create", "创建容器 "+input.Target, input.Target, options...)
			return
		}
		if input.Action == "update" && dockerContainerID.MatchString(input.Target) {
			options, err := input.Config.resourceArgs()
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
				return
			}
			if !input.Config.checkHostCapacity(c) {
				return
			}
			if input.Name != "" && !dockerObjectName.MatchString(input.Name) {
				c.JSON(http.StatusBadRequest, gin.H{"error": "容器名称无效"})
				return
			}
			actor := c.MustGet("panelUser").(*auth.User)
			returnDockerTask(c, store, *actor, "docker-container-update", "热更新容器", input.Target, append([]string{input.Name}, options...)...)
			return
		}
		if input.Action == "rename" && dockerContainerID.MatchString(input.Target) && dockerObjectName.MatchString(input.Name) {
			args = []string{"container", "rename", "--", input.Target, input.Name}
			break
		}
		targets := input.Targets
		if len(targets) == 0 {
			targets = []string{input.Target}
		}
		valid := len(targets) <= 50
		for _, id := range targets {
			valid = valid && dockerContainerID.MatchString(id)
		}
		if valid {
			switch input.Action {
			case "start", "stop", "restart", "kill", "pause", "unpause", "rm":
				args = append([]string{"container", input.Action, "--"}, targets...)
				input.Target = strings.Join(targets, ", ")
			}
		}
	case "networks", "volumes":
		if dockerObjectName.MatchString(input.Target) && (input.Action == "create" || input.Action == "rm") {
			command := map[string]string{"networks": "network", "volumes": "volume"}[c.Param("kind")]
			args = []string{command, input.Action, "--", input.Target}
		}
	case "images":
		if dockerImageReference.MatchString(input.Target) {
			switch {
			case input.Action == "tag" && dockerImageReference.MatchString(input.Name):
				args = []string{"image", "tag", "--", input.Target, input.Name}
			case input.Action == "rm":
				args = []string{"image", "rm", "--", input.Target}
			}
		}
	}
	if args == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Docker 操作或资源名称无效"})
		return
	}
	detail := "Docker " + args[0] + " " + input.Action
	if input.Target != "" {
		detail += " " + input.Target
	}
	if input.Name != "" && (input.Action == "tag" || input.Action == "rename") {
		detail += " → " + input.Name
	}
	actor := c.MustGet("panelUser").(*auth.User)
	returnDockerTask(c, store, *actor, "docker-"+args[0]+"-action", detail, input.Target, args[1:]...)
}
