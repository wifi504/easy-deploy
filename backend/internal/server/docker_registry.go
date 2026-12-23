package server

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

var registryHost = regexp.MustCompile(`^(?:[a-zA-Z0-9](?:[a-zA-Z0-9.-]{0,251}[a-zA-Z0-9])?|\[[a-fA-F0-9:]+\])(?::[0-9]{1,5})?$`)

func dockerRegistry(c *gin.Context, store *auth.Store) {
	var input struct {
		Registry string `json:"registry"`
		Username string `json:"username"`
		Password string `json:"password"`
		Image    string `json:"image"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil || !registryHost.MatchString(input.Registry) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请输入有效的仓库主机名，可包含端口"})
		return
	}
	action := c.Param("action")
	var args []string
	switch action {
	case "login":
		if input.Username == "" || input.Password == "" || strings.ContainsAny(input.Password, "\r\n") {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请输入用户名和密码"})
			return
		}
		args = []string{"login", "--username=" + input.Username, "--password-stdin", "--", input.Registry}
	case "logout":
		args = []string{"logout", "--", input.Registry}
	case "check":
		reference := input.Registry + "/" + input.Image
		if input.Image == "" || !dockerImageReference.MatchString(reference) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请输入用于连接检查的镜像路径和标签"})
			return
		}
		args = []string{"manifest", "inspect", "--", reference}
	default:
		c.Status(http.StatusNotFound)
		return
	}
	if action != "check" {
		audit, ok := beginHostAudit(c, store, auth.AuditDocker, input.Registry, "docker-registry-"+action, "Docker 仓库 "+action)
		if !ok {
			return
		}
		defer audit()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 30*time.Second)
	defer cancel()
	cmd := localDocker(ctx, args...)
	if action == "login" {
		cmd.Stdin = strings.NewReader(input.Password + "\n")
	}
	if err := cmd.Run(); err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "仓库操作失败，请检查仓库地址、凭据及镜像访问权限"})
		return
	}
	c.Status(http.StatusNoContent)
}
