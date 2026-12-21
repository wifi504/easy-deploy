package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
	"github.com/wifi504/easy-deploy/backend/internal/systemservice"
)

func registerSystemServices(api *gin.RouterGroup, store *auth.Store) {
	group := api.Group("/system-services", requirePanelUser(store))
	group.GET("", func(c *gin.Context) {
		page, size, offset, ok := managementPage(c)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
		defer cancel()
		items, total, err := systemservice.List(ctx, c.Query("q"), c.Query("active"), c.Query("boot"), offset, size)
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "无法读取系统服务列表"})
			return
		}
		writeManagementPage(c, page, size, total, items)
	})
	group.GET("/:unit", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		unit, err := systemservice.Detail(ctx, c.Param("unit"))
		if err != nil {
			systemServiceError(c, err)
			return
		}
		c.JSON(http.StatusOK, unit)
	})
	group.POST("/:unit/actions", func(c *gin.Context) {
		var input struct {
			Action string `json:"action"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil || !systemservice.ValidName(c.Param("unit")) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的系统服务操作请求"})
			return
		}
		description, ok := systemservice.Actions[input.Action]
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的系统服务操作"})
			return
		}
		readCtx, stopRead := context.WithTimeout(c.Request.Context(), 8*time.Second)
		unit, readErr := systemservice.Detail(readCtx, c.Param("unit"))
		stopRead()
		target := unit.Name
		if target == "" {
			target = c.Param("unit")
		}
		actor := c.MustGet("panelUser").(*auth.User)
		auditCtx, stopAudit := context.WithTimeout(c.Request.Context(), 5*time.Second)
		id, err := store.BeginHostAudit(auditCtx, *actor, auth.AuditSystemService, target, "service-"+input.Action, description)
		stopAudit()
		if err != nil {
			authError(c, err)
			return
		}
		err = readErr
		if err == nil {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 35*time.Second)
			err = systemservice.Mutate(ctx, unit, input.Action)
			cancel()
		}
		result := description + "（成功）"
		if err != nil {
			result = description + "（未成功）"
			// 保留可诊断的结果类别，避免把服务进程的输出复制到审计。
			switch {
			case errors.Is(err, systemservice.ErrReadOnly):
				result += "：关键服务仅供查看"
			case readErr != nil:
				result += "：无法确认目标服务"
			default:
				result += "：systemd 未确认操作成功"
			}
		}
		finishCtx, stopFinish := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Second)
		defer stopFinish()
		if err := store.FinishHostAudit(finishCtx, id, result); err != nil {
			logging.AppServer.Error("更新系统服务审计事件 %d 失败：%v", id, err)
		}
		if err != nil {
			systemServiceError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
	group.GET("/:unit/logs", streamSystemServiceLogs)
	group.GET("/:unit/logs/history", systemServiceLogHistory)
	group.GET("/:unit/unit-files", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		unit, err := systemservice.Detail(ctx, c.Param("unit"))
		if err != nil {
			systemServiceError(c, err)
			return
		}
		content, err := systemservice.ReadUnitFiles(ctx, unit)
		if err != nil {
			systemServiceError(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"content": content})
	})
}

func systemServiceError(c *gin.Context, err error) {
	status := http.StatusUnprocessableEntity
	if errors.Is(err, systemservice.ErrInvalidUnit) {
		status = http.StatusBadRequest
	} else if errors.Is(err, systemservice.ErrNotFound) {
		status = http.StatusNotFound
	} else if errors.Is(err, systemservice.ErrReadOnly) {
		status = http.StatusForbidden
	}
	c.JSON(status, gin.H{"error": err.Error()})
}

func systemServiceLogHistory(c *gin.Context) {
	before := c.Query("before")
	if before == "" || !systemservice.ValidCursor(before) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "日志游标无效"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	unit, err := systemservice.Detail(ctx, c.Param("unit"))
	if err != nil {
		systemServiceError(c, err)
		return
	}
	items, hasMore, err := systemservice.OlderLogs(ctx, unit.Name, before)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "无法读取更早的日志"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"items": items, "hasMore": hasMore})
}

func streamSystemServiceLogs(c *gin.Context) {
	cursor := c.GetHeader("Last-Event-ID")
	if cursor == "" {
		cursor = c.Query("cursor")
	}
	if !systemservice.ValidCursor(cursor) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "日志游标无效"})
		return
	}
	requestCtx := c.Request.Context()
	readCtx, cancelRead := context.WithTimeout(requestCtx, 8*time.Second)
	unit, err := systemservice.Detail(readCtx, c.Param("unit"))
	cancelRead()
	if err != nil {
		systemServiceError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(requestCtx, 5*time.Minute)
	defer cancel()
	entries := make(chan systemservice.LogEntry, 32)
	done := make(chan error, 1)
	go func() {
		done <- systemservice.Follow(ctx, unit.Name, cursor, entries)
		close(entries)
	}()
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-cache, no-transform")
	c.Header("X-Accel-Buffering", "no")
	_, _ = fmt.Fprint(c.Writer, ": connected\n\n")
	c.Writer.Flush()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(c.Writer, ": heartbeat\n\n"); err != nil {
				return
			}
			c.Writer.Flush()
		case item, ok := <-entries:
			if !ok {
				if err := <-done; err != nil && ctx.Err() == nil {
					_, _ = fmt.Fprint(c.Writer, "event: journal-error\ndata: 无法读取服务日志，请重新连接。\n\n")
					c.Writer.Flush()
				}
				return
			}
			data, _ := json.Marshal(item)
			if _, err := fmt.Fprintf(c.Writer, "id: %s\ndata: %s\n\n", item.Cursor, data); err != nil {
				return
			}
			c.Writer.Flush()
		}
	}
}
