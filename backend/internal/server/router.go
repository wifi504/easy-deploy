package server

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/firewall"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
	"github.com/wifi504/easy-deploy/backend/internal/management"
)

func NewRouter(store *auth.Store, policy *management.PolicyManager, firewallManager *firewall.Manager, web http.Handler) *gin.Engine {
	return newRouter(store, policy, firewallManager, web, terminalPanelHandler(store.DataDir()))
}

func newRouter(store *auth.Store, policy *management.PolicyManager, firewallManager *firewall.Manager, web, terminalProxy http.Handler) *gin.Engine {
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.Request.TLS == nil {
			c.AbortWithStatus(http.StatusUpgradeRequired)
			return
		}
	}, func(c *gin.Context) {
		start := time.Now()
		c.Next()
		logging.GinAccess.Info("%s %s %d %s", c.Request.Method, c.Request.URL.Path, c.Writer.Status(), time.Since(start))
	}, gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		logging.GinEngine.Error("处理 HTTP 请求时发生异常：%v", recovered)
		c.AbortWithStatus(http.StatusInternalServerError)
	}))
	api := router.Group("/api/v1")
	api.GET("/", func(c *gin.Context) {
		c.String(http.StatusOK, "hello")
	})
	registerAuth(api, store)
	api.Any("/terminal/*path", requirePanelUser(store), func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), terminalActorKey{}, c.MustGet("panelUser"))
		terminalProxy.ServeHTTP(c.Writer, c.Request.WithContext(ctx))
	})
	registerPanel(api, store)
	registerSSH(api, store, policy)
	registerFirewall(api, store, firewallManager)
	registerSystemServices(api, store)
	registerHostSettings(api, store)
	registerBackgroundTasks(api, store, policy, firewallManager)
	registerDocker(api, store)
	registerFileManager(api, store)
	router.GET("/healthz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
		defer cancel()
		if err := store.Ready(ctx); err != nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}
		c.Status(http.StatusNoContent)
	})
	if web != nil {
		router.NoRoute(gin.WrapH(web))
	}
	return router
}
