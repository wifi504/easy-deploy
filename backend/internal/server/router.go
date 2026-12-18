package server

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
	"github.com/wifi504/easy-deploy/backend/internal/webembed"
)

func NewRouter() *gin.Engine {
	router := gin.New()
	router.Use(func(c *gin.Context) {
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
	router.GET("/healthz", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	router.NoRoute(gin.WrapH(webembed.Handler()))
	return router
}
