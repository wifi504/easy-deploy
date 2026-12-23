package server

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/firewall"
	"github.com/wifi504/easy-deploy/backend/internal/management"
)

func registerBackgroundTasks(api *gin.RouterGroup, store *auth.Store, policy *management.PolicyManager, manager *firewall.Manager) {
	group := api.Group("/tasks", requirePanelUser(store))
	group.POST("/:id/cancel", func(c *gin.Context) {
		user := c.MustGet("panelUser").(*auth.User)
		cancelled, err := store.RequestTaskCancellation(c.Request.Context(), user.ID, c.Param("id"))
		if err != nil {
			authError(c, err)
			return
		}
		if !cancelled {
			c.JSON(http.StatusConflict, gin.H{"error": "任务当前无法取消"})
			return
		}
		c.Status(http.StatusNoContent)
	})
	group.GET("", func(c *gin.Context) {
		user := c.MustGet("panelUser").(*auth.User)
		tasks, err := store.ListTasks(c.Request.Context(), user.ID)
		if err != nil {
			authError(c, err)
			return
		}
		tasks = appendExistingTrials(tasks, policy, manager)
		c.JSON(http.StatusOK, tasks)
	})
	group.DELETE("/:id", func(c *gin.Context) {
		user := c.MustGet("panelUser").(*auth.User)
		removed, err := store.AcknowledgeTask(c.Request.Context(), user.ID, c.Param("id"))
		if err != nil {
			authError(c, err)
			return
		}
		if !removed {
			c.JSON(http.StatusNotFound, gin.H{"error": "找不到可标记完成的任务"})
			return
		}
		c.Status(http.StatusNoContent)
	})
}

func appendExistingTrials(tasks []auth.BackgroundTask, policy *management.PolicyManager, manager *firewall.Manager) []auth.BackgroundTask {
	appendTrial := func(reference, kind, title string, deadline time.Time) {
		for _, task := range tasks {
			if task.ID == reference || task.TrialRef == reference {
				return
			}
		}
		tasks = append(tasks, auth.BackgroundTask{
			ID: reference, TrialRef: reference, Kind: kind, Title: title,
			Deadline: deadline.Format(time.RFC3339Nano), State: "trial",
		})
	}
	if policy != nil {
		if deadline, err := policy.PendingIfIdle(); err == nil && !deadline.IsZero() {
			appendTrial(auth.SSHTrialTaskID(deadline), "ssh-trial", "SSH 试用变更", deadline)
		}
	}
	if manager != nil {
		if trial, err := manager.Pending(); err == nil && trial.ID != "" {
			appendTrial("firewall-trial:"+trial.ID, "firewall-trial", "防火墙试用变更", trial.Deadline)
		}
	}
	return tasks
}
