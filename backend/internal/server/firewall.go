package server

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/firewall"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
)

func registerFirewall(api *gin.RouterGroup, store *auth.Store, manager *firewall.Manager) {
	group := api.Group("/firewall", requirePanelUser(store))
	group.POST("/trial", func(c *gin.Context) {
		if manager == nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		var input firewall.Change
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请求格式无效"})
			return
		}
		target, action, detail, err := firewallAudit(input)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if c.Query("background") == "true" {
			queueConfigurationTrial(c, store, "apply-trial-firewall", "防火墙试用变更", input)
			return
		}
		actor := c.MustGet("panelUser").(*auth.User)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 45*time.Second)
		defer cancel()
		id, err := store.BeginHostAudit(ctx, *actor, auth.AuditFirewall, target, action, detail)
		if err != nil {
			authError(c, err)
			return
		}
		trial, err := manager.Apply(ctx, input, id, detail)
		if err != nil {
			auditCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if auditErr := store.FinishHostAudit(auditCtx, id, detail+"（应用失败）"); auditErr != nil {
				logging.AppServer.Error("写入防火墙审计结果失败：%v", auditErr)
			}
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		taskCtx, stopTask := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stopTask()
		if err := store.RecordTrialTask(taskCtx, actor.ID, "firewall-trial:"+trial.ID, "firewall-trial", "防火墙试用变更", trial.Deadline); err != nil {
			logging.AppServer.Error("记录防火墙试用任务失败：%v", err)
		}
		c.JSON(http.StatusOK, trial)
	})
	group.POST("/trial/:id/:resolution", func(c *gin.Context) {
		if manager == nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		resolution := c.Param("resolution")
		if resolution != "confirm" && resolution != "rollback" {
			c.Status(http.StatusNotFound)
			return
		}
		if c.ContentType() != "application/json" {
			c.Status(http.StatusUnsupportedMediaType)
			return
		}
		audit, ok := beginHostAudit(c, store, auth.AuditFirewall, "防火墙试用变更", "firewall-"+resolution, map[string]string{
			"confirm": "确认防火墙变更", "rollback": "手动回退防火墙变更",
		}[resolution])
		if !ok {
			return
		}
		defer audit()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 45*time.Second)
		defer cancel()
		outcome := "cancelled"
		message := "已回退防火墙配置"
		err := manager.Finish(ctx, c.Param("id"), resolution == "confirm", false, func(id int64, detail string) error {
			if strings.HasSuffix(detail, "（已确认）") {
				outcome, message = "succeeded", "已确认保留防火墙配置"
			}
			return store.FinishHostAudit(ctx, id, detail)
		})
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		taskCtx, stopTask := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stopTask()
		if err := store.ResolveTrialTask(taskCtx, "firewall-trial:"+c.Param("id"), outcome, message); err != nil {
			logging.AppServer.Error("更新防火墙试用任务失败：%v", err)
		}
		c.Status(http.StatusNoContent)
	})
	group.GET("/rules", func(c *gin.Context) {
		direction := c.DefaultQuery("direction", "in")
		if direction != "in" && direction != "out" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "规则方向必须是 in 或 out"})
			return
		}
		page, pageSize, offset, ok := managementPage(c)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		snapshot := firewall.Inspect(ctx)
		var native firewall.NativeView
		var err error
		if manager != nil {
			native, err = manager.NativeSnapshot(ctx, &snapshot)
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
				return
			}
		}
		if manager != nil && slices.ContainsFunc(snapshot.Backends, func(backend firewall.Backend) bool {
			return backend.Name == "UFW" && backend.Runtime == "active"
		}) {
			manager.MarkEditableUFW(ctx, snapshot.Rules)
			snapshot.Rules = firewall.MergeDualStackUFW(snapshot.Rules)
		}
		items, total := snapshot.Page(direction, offset, pageSize)
		result := managementPageResult(page, pageSize, total, items)
		result["backends"] = snapshot.Backends
		result["native"] = native
		result["warnings"] = snapshot.Warnings
		result["ufwInitializationBlocker"] = snapshot.UFWInitializationBlocker
		if manager != nil {
			trial, err := manager.Pending()
			if err != nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "无法读取防火墙试用变更的状态"})
				return
			}
			if trial.ID != "" {
				result["trial"] = trial
			}
			result["canManageUFW"] = slices.ContainsFunc(snapshot.Backends, func(backend firewall.Backend) bool {
				return backend.Name == "UFW" && (backend.Runtime == "active" || backend.Runtime == "inactive")
			})
			if slices.ContainsFunc(snapshot.Backends, func(backend firewall.Backend) bool {
				return backend.Name == "UFW" && backend.Runtime == "inactive"
			}) {
				result["ufwEnableBlocker"] = manager.UFWEnableBlocker(ctx)
			}
			canManageFirewalld := slices.ContainsFunc(snapshot.Backends, func(backend firewall.Backend) bool {
				return backend.Name == "firewalld" && (backend.Runtime == "active" || backend.Runtime == "inactive")
			})
			result["canManageFirewalld"] = canManageFirewalld
			firewalldActive := slices.ContainsFunc(snapshot.Backends, func(backend firewall.Backend) bool {
				return backend.Name == "firewalld" && backend.Runtime == "active"
			})
			if firewalldActive {
				manager.MarkEditableFirewalld(ctx, items, direction)
			}
			if len(native.Available) > 0 || slices.ContainsFunc(snapshot.Backends, func(backend firewall.Backend) bool {
				return backend.Runtime == "inactive" && (backend.Name == "UFW" || backend.Name == "firewalld")
			}) {
				ports, portErr := manager.RequiredPorts(ctx)
				if portErr == nil {
					result["initialPorts"] = ports
				}
			}
		}
		c.JSON(http.StatusOK, result)
	})
}

func firewallAudit(input firewall.Change) (target, action, detail string, err error) {
	backend := input.Backend
	if backend == "" {
		backend = "UFW"
	}
	if !slices.Contains([]string{"UFW", "firewalld", "nftables", "iptables-nft", "iptables-legacy"}, backend) {
		return "", "", "", fmt.Errorf("不支持的防火墙管理器")
	}
	ruleText := func(r firewall.RuleInput) string {
		text := fmt.Sprintf("%s %s %s/%s %s", r.Direction, r.Action, r.Protocol, r.Port, r.Peer)
		if r.Local != "" {
			text += "，本机地址 " + r.Local
		}
		return text
	}
	switch input.Operation {
	case "add", "edit", "delete":
		action = "firewall-rule-" + input.Operation
		var previous, next firewall.RuleInput
		if input.Operation != "add" {
			previous, err = input.Previous.Validate()
			if err != nil {
				return
			}
		}
		if input.Operation != "delete" {
			next, err = input.Rule.Validate()
			if err != nil {
				return
			}
		}
		switch input.Operation {
		case "add":
			detail = "新增规则 " + ruleText(next)
		case "delete":
			detail = "删除规则 " + ruleText(previous)
		case "edit":
			detail = "规则由 " + ruleText(previous) + " 改为 " + ruleText(next)
		}
		return backend, action, detail, nil
	case "enable":
		return backend, "firewall-enable", "启用防火墙", nil
	case "disable":
		return backend, "firewall-disable", "停用防火墙", nil
	case "initialize":
		return backend, "firewall-initialize", fmt.Sprintf("初始化防火墙，允许 TCP 端口 %v", input.Ports), nil
	case "policy":
		if !slices.Contains([]string{"incoming", "outgoing"}, input.Direction) || !slices.Contains([]string{"allow", "deny", "reject"}, input.Policy) {
			return "", "", "", fmt.Errorf("无效的默认策略")
		}
		return backend, "firewall-policy", fmt.Sprintf("将 %s 默认策略设为 %s", input.Direction, input.Policy), nil
	default:
		return "", "", "", fmt.Errorf("不支持的防火墙变更")
	}
}
