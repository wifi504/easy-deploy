package logging

import (
	_ "embed"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/config"
	"github.com/wifi504/easy-deploy/backend/internal/version"
	"github.com/wifi504/logo"
)

//go:embed banner.txt
var defaultBanner string

var (
	app = logo.RegisterScope("app")
	web = logo.RegisterScope("gin")

	AppConfig = app.RegisterModule("config")
	AppServer = app.RegisterModule("server")
	AppAuth   = app.RegisterModule("auth")
	AppSSH    = app.RegisterModule("ssh")
	GinEngine = web.RegisterModule("engine")
	GinAccess = web.RegisterModule("access")
)

func Init(cfg config.Logs) error {
	if err := logo.Init(logo.Config{
		Banner:     strings.ReplaceAll(defaultBanner, "{{EASY_DEPLOY_VERSION}}", version.Current()),
		Level:      cfg.Level,
		Dir:        cfg.Dir,
		MaxSizeMB:  cfg.MaxSizeMB,
		Compress:   cfg.Compress,
		MaxBackups: cfg.MaxBackups,
		MaxAgeDays: cfg.MaxAgeDays,
		Stdout:     cfg.Stdout,
		Scopes:     cfg.Scopes,
	}); err != nil {
		return err
	}
	gin.DefaultWriter = GinEngine.Writer(logo.LevelInfo)
	gin.DefaultErrorWriter = GinEngine.Writer(logo.LevelError)
	gin.DebugPrintRouteFunc = func(method, path, handler string, handlers int) {
		GinEngine.Debug("注册路由 %s %s → %s（%d 个处理器）", method, path, handler, handlers)
	}
	level := cfg.Level
	scope := cfg.Scopes["gin"]
	if scope.Level != "" {
		level = scope.Level
	}
	if module := scope.Modules["engine"]; module.Level != "" {
		level = module.Level
	}
	mode := gin.ReleaseMode
	if strings.EqualFold(strings.TrimSpace(level), "debug") {
		mode = gin.DebugMode
	}
	gin.SetMode(mode)
	return nil
}
