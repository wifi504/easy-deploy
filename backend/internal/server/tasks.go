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
	group.GET("/:id/events", streamTaskEvents(store))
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
		list := store.ListTasks
		if c.Query("summary") == "true" {
			list = store.ListTaskSummaries
		}
		tasks, err := list(c.Request.Context(), user.ID)
		if err != nil {
			authError(c, err)
			return
		}
		tasks = appendExistingTrials(tasks, policy, manager)
		c.JSON(http.StatusOK, tasks)
	})
	group.DELETE("", func(c *gin.Context) {
		user := c.MustGet("panelUser").(*auth.User)
		scope := c.DefaultQuery("scope", "finished")
		if scope != "finished" && scope != "succeeded" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的清除范围"})
			return
		}
		removed, err := store.ClearFinishedTasks(c.Request.Context(), user.ID, scope == "succeeded")
		if err != nil {
			authError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"removed": removed})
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

func streamTaskEvents(store *auth.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		user := c.MustGet("panelUser").(*auth.User)
		id := c.Param("id")
		changes, stop := store.WatchTask(id)
		defer stop()
		task, err := store.TaskForUser(ctx, user.ID, id)
		if err != nil {
			authError(c, err)
			return
		}
		if task == nil || task.State == "trial" {
			c.Status(http.StatusNoContent)
			return
		}
		c.Header("Content-Type", "text/event-stream; charset=utf-8")
		c.Header("Cache-Control", "no-cache, no-transform")
		c.Header("X-Accel-Buffering", "no")
		heartbeat := time.NewTicker(15 * time.Second)
		defer heartbeat.Stop()
		for {
			c.SSEvent("task", task)
			c.Writer.Flush()
			switch task.State {
			case "queued", "running", "cancelling":
			default:
				return
			}

		wait:
			for {
				select {
				case <-ctx.Done():
					return
				case <-heartbeat.C:
					if _, err := c.Writer.WriteString(": keepalive\n\n"); err != nil {
						return
					}
					c.Writer.Flush()
				case <-changes:
					next, err := store.TaskForUser(ctx, user.ID, id)
					if err != nil || next == nil {
						return
					}
					if next.State == "trial" {
						c.SSEvent("task-trial", "")
						c.Writer.Flush()
						return
					}
					if *next == *task {
						continue
					}
					task = next
					break wait
				}
			}
		}
	}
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
			SchedulingClass: "trial",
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
