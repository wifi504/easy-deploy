package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/firewall"
	"github.com/wifi504/easy-deploy/backend/internal/management"
)

type trialTaskPayload[T any] struct {
	Actor auth.User
	Input T
}

func queueConfigurationTrial[T any](c *gin.Context, store *auth.Store, kind, title string, input T) {
	actor := c.MustGet("panelUser").(*auth.User)
	payload, err := json.Marshal(trialTaskPayload[T]{Actor: *actor, Input: input})
	if err != nil {
		authError(c, err)
		return
	}
	id, err := store.EnqueueTask(c.Request.Context(), actor.ID, kind, title, string(payload))
	if err != nil {
		authError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"id": id})
}

func RegisterTrialTaskHandlers(handlers map[string]auth.TaskHandler, store *auth.Store, policy *management.PolicyManager, manager *firewall.Manager) {
	handlers["apply-trial-firewall"] = func(ctx context.Context, task auth.BackgroundTask) (string, error) {
		var payload trialTaskPayload[firewall.Change]
		if err := json.Unmarshal([]byte(task.Input), &payload); err != nil {
			return "无法读取防火墙变更", err
		}
		target, action, detail, err := firewallAudit(payload.Input)
		if err != nil {
			return err.Error(), err
		}
		id, err := store.BeginHostAudit(ctx, payload.Actor, auth.AuditFirewall, target, action, detail)
		if err != nil {
			return "无法记录防火墙操作审计", err
		}
		opCtx, stopOp := context.WithTimeout(ctx, 45*time.Second)
		defer stopOp()
		trial, applyErr := manager.Apply(opCtx, payload.Input, id, detail)
		final, stopFinal := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stopFinal()
		if applyErr != nil {
			auditErr := store.FinishHostAudit(final, id, detail+"（应用失败）")
			return applyErr.Error(), errors.Join(applyErr, auditErr)
		}
		if err := store.PromoteTrialTask(final, task.ID, "firewall-trial:"+trial.ID, trial.Deadline); err != nil {
			return "防火墙试用已应用，请从防火墙页面确认状态", auth.ErrTaskNeedsReview
		}
		return "", nil
	}
	handlers["apply-trial-ssh"] = func(ctx context.Context, task auth.BackgroundTask) (string, error) {
		var payload trialTaskPayload[management.Policy]
		if err := json.Unmarshal([]byte(task.Input), &payload); err != nil {
			return "无法读取 SSH 变更", err
		}
		detail := sshPolicyDetail(sshChange{RootLogin: payload.Input.RootLogin, Port: payload.Input.Port, PasswordAuth: payload.Input.PasswordAuth, PublicKeyAuth: payload.Input.PublicKeyAuth})
		id, err := store.BeginHostAudit(ctx, payload.Actor, auth.AuditSSHConfig, "OpenSSH", "ssh-policy-apply", detail)
		if err != nil {
			return "无法记录 SSH 操作审计", err
		}
		opCtx, stopOp := context.WithTimeout(ctx, 25*time.Second)
		defer stopOp()
		deadline, applyErr := policy.Apply(opCtx, payload.Input)
		final, stopFinal := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stopFinal()
		if applyErr != nil {
			auditErr := store.FinishHostAudit(final, id, detail+"（应用失败）")
			return applyErr.Error(), errors.Join(applyErr, auditErr)
		}
		if err := store.PromoteTrialTask(final, task.ID, auth.SSHTrialTaskID(deadline), deadline); err != nil {
			return "SSH 试用已应用，请从 SSH 页面确认状态", auth.ErrTaskNeedsReview
		}
		if err := store.FinishHostAudit(final, id, detail+"（试用已应用）"); err != nil {
			return "SSH 试用已应用，审计结果需要复核", auth.ErrTaskNeedsReview
		}
		return "", nil
	}
}
