package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
)

func beginHostAudit(c *gin.Context, store *auth.Store, domain auth.AuditDomain, target, action, detail string) (func(), bool) {
	actor := c.MustGet("panelUser").(*auth.User)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	id, err := store.BeginHostAudit(ctx, *actor, domain, target, action, detail)
	cancel()
	if err != nil {
		authError(c, err)
		return nil, false
	}
	return func() {
		status := c.Writer.Status()
		result := "（结果未确认）"
		if status >= http.StatusBadRequest {
			result = "（未成功）"
		} else if status >= http.StatusOK && status < http.StatusMultipleChoices &&
			(c.Writer.Written() || status != http.StatusOK) {
			result = "（成功）"
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Second)
		defer cancel()
		if err := store.FinishHostAudit(ctx, id, detail+result); err != nil {
			logging.AppServer.Error("更新主机审计事件 %d 的结果失败：%v", id, err)
		}
	}, true
}

func sshAccountAudit(operation string, input sshChange) (action, detail string) {
	switch operation {
	case "password":
		return "system-password", "设置系统密码"
	case "add-key":
		return "ssh-key-add", "添加 SSH 公钥"
	case "remove-key":
		return "ssh-key-remove", "删除 SSH 公钥"
	case "delete":
		if input.RemoveHome {
			return "system-user-delete", "删除系统用户并清理家目录"
		}
		return "system-user-delete", "删除系统用户并保留家目录"
	case "sudo":
		if input.SudoEnabled != nil {
			if *input.SudoEnabled {
				return "system-sudo", "启用 Sudo"
			}
			return "system-sudo", "关闭 Sudo"
		}
		return "system-sudo", "变更 Sudo"
	default:
		return "", ""
	}
}

func sshPolicyDetail(input sshChange) string {
	fields := []string{}
	if input.Port != 0 {
		fields = append(fields, fmt.Sprintf("端口 %d", input.Port))
	}
	if input.RootLogin != "" {
		label := "root 登录策略"
		switch input.RootLogin {
		case "yes", "no", "prohibit-password", "forced-commands-only":
			label += " " + input.RootLogin
		}
		fields = append(fields, label)
	}
	for _, field := range []struct{ label, value string }{
		{"密码认证", input.PasswordAuth},
		{"公钥认证", input.PublicKeyAuth},
	} {
		switch field.value {
		case "yes":
			fields = append(fields, field.label+"启用")
		case "no":
			fields = append(fields, field.label+"关闭")
		case "":
		default:
			fields = append(fields, field.label)
		}
	}
	if len(fields) == 0 {
		return "试用 SSH 配置"
	}
	return "试用 SSH 配置，涉及 " + strings.Join(fields, "、")
}
