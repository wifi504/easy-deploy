package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

func requirePanelUser(store *auth.Store) gin.HandlerFunc {
	protection := http.NewCrossOriginProtection()
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if err := protection.Check(c.Request); err != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "不允许跨站请求"})
			return
		}
		user, err := sessionUser(c, store)
		if err != nil {
			authError(c, err)
			c.Abort()
			return
		}
		if user == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "请先登录"})
			return
		}
		c.Set("panelUser", user)
	}
}

func registerPanel(api *gin.RouterGroup, store *auth.Store) {
	group := api.Group("/panel", requirePanelUser(store))
	group.GET("/users", func(c *gin.Context) {
		page, pageSize, offset, ok := managementPage(c)
		if !ok {
			return
		}
		users, err := store.PanelUsers(c.Request.Context(), pageSize+1, offset)
		if err != nil {
			authError(c, err)
			return
		}
		total, err := store.PanelUserCount(c.Request.Context())
		if err != nil {
			authError(c, err)
			return
		}
		writeManagementPage(c, page, pageSize, total, users)
	})
	group.POST("/users", func(c *gin.Context) {
		input, ok := readCredentials(c)
		if !ok {
			return
		}
		actor := c.MustGet("panelUser").(*auth.User)
		panelResult(c, store.CreatePanelUser(c.Request.Context(), *actor, input.Username, input.Password), http.StatusCreated)
	})
	group.PATCH("/users/:id", func(c *gin.Context) {
		id, ok := panelUserID(c)
		if !ok {
			return
		}
		var input auth.UserChange
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "请求格式无效"})
			return
		}
		actor := c.MustGet("panelUser").(*auth.User)
		panelResult(c, store.UpdatePanelUser(c.Request.Context(), *actor, id, input), http.StatusNoContent)
	})
	group.DELETE("/users/:id", func(c *gin.Context) {
		id, ok := panelUserID(c)
		if !ok {
			return
		}
		actor := c.MustGet("panelUser").(*auth.User)
		panelResult(c, store.DeletePanelUser(c.Request.Context(), *actor, id), http.StatusNoContent)
	})
	group.GET("/audit", func(c *gin.Context) {
		page, pageSize, offset, ok := managementPage(c)
		if !ok {
			return
		}
		events, err := store.PanelAudit(c.Request.Context(), pageSize+1, offset)
		if err != nil {
			authError(c, err)
			return
		}
		total, err := store.PanelAuditCount(c.Request.Context())
		if err != nil {
			authError(c, err)
			return
		}
		writeManagementPage(c, page, pageSize, total, events)
	})
}

func panelUserID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "用户 ID 无效"})
		return 0, false
	}
	return id, true
}

func panelResult(c *gin.Context, err error, success int) {
	switch {
	case err == nil:
		c.Status(success)
	case errors.Is(err, auth.ErrUsername), errors.Is(err, auth.ErrPassword):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, auth.ErrUserAbsent):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, auth.ErrDuplicate), errors.Is(err, auth.ErrSelfDelete), errors.Is(err, auth.ErrLastUser):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		authError(c, err)
	}
}
