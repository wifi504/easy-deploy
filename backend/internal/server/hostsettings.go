package server

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/hostsettings"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
)

func registerHostSettings(api *gin.RouterGroup, store *auth.Store) {
	settings := hostsettings.New()
	group := api.Group("/host-settings", requirePanelUser(store))
	group.GET("/host", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, settings.Host(ctx))
	})
	group.GET("/clock", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		c.JSON(http.StatusOK, settings.Clock(ctx))
	})
	group.GET("/packages", func(c *gin.Context) {
		page, size, offset, ok := managementPage(c)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		state := settings.Packages(ctx)
		total := len(state.Repositories)
		offset = min(offset, total)
		result := managementPageResult(page, size, total, state.Repositories[offset:min(offset+size+1, total)])
		state.Repositories = nil
		result["settings"] = state
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, result)
	})
	group.GET("/storage", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		c.JSON(http.StatusOK, settings.Storage(ctx))
	})
	group.GET("/storage/preview", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		add, _ := strconv.ParseUint(c.Query("addMiB"), 10, 64)
		p, err := settings.Preview(ctx, hostsettings.Growth{ID: c.Query("id"), AddMiB: add}, c.Query("filesystem") == "true")
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, p)
	})
	group.GET("/motd", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		c.JSON(http.StatusOK, settings.MOTD(ctx))
	})
	group.GET("/motd/content", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		value, err := settings.MOTDContent(ctx, c.Query("id"))
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"text": value})
	})
	group.POST("/motd/preview", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
		defer cancel()
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256*1024)
		var request struct {
			Regenerate bool                `json:"regenerate"`
			Action     hostsettings.Action `json:"script"`
		}
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&request) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的 MOTD 预览请求"})
			return
		}
		var result hostsettings.MOTDPreview
		var err error
		if request.Regenerate {
			result, err = settings.PreviewMOTD(ctx)
		} else {
			result, err = settings.TrialMOTD(ctx, request.Action)
		}
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, result)
	})
	group.POST("/actions", func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256*1024)
		var a hostsettings.Action
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&a) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "无效的通用设置请求"})
			return
		}
		label, ok := hostsettings.Labels[a.Operation]
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "不支持的通用设置操作"})
			return
		}
		target, detail := hostAuditText(a, label)
		actor := c.MustGet("panelUser").(*auth.User)
		begin, cancelBegin := context.WithTimeout(c.Request.Context(), 5*time.Second)
		id, err := store.BeginHostAudit(begin, *actor, auth.AuditHostSettings, target, a.Operation, detail)
		cancelBegin()
		if err != nil {
			authError(c, err)
			return
		}
		apply, cancelApply := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 4*time.Minute)
		out, err := settings.Apply(apply, a)
		cancelApply()
		state := "（成功）"
		if out.Partial {
			state = "（部分成功，需检查容量）"
		} else if err != nil {
			state = "（失败）"
		}
		finish, cancelFinish := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Second)
		defer cancelFinish()
		if finishErr := store.FinishHostAudit(finish, id, detail+state); finishErr != nil {
			logging.AppServer.Error("更新通用设置审计事件 %d 失败：%v", id, finishErr)
		}
		if err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "partial": out.Partial, "message": out.Message})
			return
		}
		c.JSON(http.StatusOK, out)
	})
}

var auditSettingValue = regexp.MustCompile(`^[A-Za-z0-9_./:+ -]{1,128}$`)
var auditSettingsID = regexp.MustCompile(`^[a-f0-9]{64}$`)
var auditVolumeID = regexp.MustCompile(`^[A-Za-z0-9]{6}(?:-[A-Za-z0-9]{4}){5}-[A-Za-z0-9]{6}$`)

func hostAuditText(a hostsettings.Action, label string) (target, detail string) {
	detail = label
	target = "软件包管理"
	switch {
	case strings.HasPrefix(a.Operation, "host-motd-"):
		target = "MOTD"
		if name, ok := strings.CutPrefix(a.ID, "script:"); ok && auditSettingValue.MatchString(name) {
			target += " " + name
		}
		if strings.HasPrefix(a.Operation, "host-motd-static-") && auditSettingValue.MatchString(a.ID) {
			target += " " + a.ID
		}
		if auditSettingValue.MatchString(a.Name) {
			detail += "：" + a.Name
		}
		if a.Operation == "host-motd-toggle" {
			if a.Enabled {
				detail += "：开启"
			} else {
				detail += "：关闭"
			}
		}
	case strings.HasPrefix(a.Operation, "host-"):
		target = "基本主机设置"
		if a.Operation == "host-name" && auditSettingValue.MatchString(a.Value) {
			detail += "：" + a.Value
		}
	case strings.HasPrefix(a.Operation, "time-"):
		target = "系统时间"
		if (a.Operation == "time-zone" || a.Operation == "time-clock") && auditSettingValue.MatchString(a.Value) {
			detail += "：" + a.Value
		}
		if a.Operation == "time-sync" {
			if a.Enabled {
				detail += "：开启"
			} else {
				detail += "：关闭"
			}
		}
	case strings.HasPrefix(a.Operation, "storage-"):
		target = "逻辑卷"
		if auditVolumeID.MatchString(a.Grow.ID) {
			target += " " + a.Grow.ID
		}
		if a.Operation == "storage-grow" {
			detail += "：增加 " + strconv.FormatUint(a.Grow.AddMiB, 10) + " MiB"
		}
	case a.Operation == "package-source-add":
		if auditSettingValue.MatchString(a.Source.Name) {
			target = "软件源 " + a.Source.Name
		}
	case a.Operation == "package-mirror" || a.Operation == "package-source-delete":
		if auditSettingsID.MatchString(a.ID) {
			target = "软件源 " + a.ID[:12]
		}
	case a.Operation == "package-proxy":
		if a.Value == "" {
			detail += "：关闭"
		} else {
			detail += "：设置"
		}
	case a.Operation == "package-updates":
		if a.Enabled {
			detail += "：开启"
		} else {
			detail += "：关闭"
		}
	}
	return target, detail
}
