package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/wifi504/easy-deploy/backend/internal/config"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
	"github.com/wifi504/easy-deploy/backend/internal/server"
	"github.com/wifi504/easy-deploy/backend/internal/version"
	"github.com/wifi504/logo"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		// 恢复被 logo 接管的标准输出，确保命令只输出版本号。
		logo.Close()
		fmt.Fprintln(os.Stdout, version.Current())
		return
	}
	if code := run(); code != 0 {
		os.Exit(code)
	}
}

func run() int {
	home, err := os.UserHomeDir()
	if err != nil {
		logging.AppConfig.Error("无法获取运行用户的主目录：%v", err)
		return 1
	}
	dataDir := filepath.Join(home, ".easy-deploy")
	cfg, err := config.Load(dataDir)
	if err != nil {
		logging.AppConfig.Error("加载配置失败：%v", err)
		return 1
	}
	if err := logging.Init(cfg.Logs); err != nil {
		logging.AppConfig.Error("日志初始化失败：%v", err)
		return 1
	}
	defer logo.Close()

	httpServer := &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.Server.Port),
		Handler:           server.NewRouter(),
		ReadHeaderTimeout: time.Duration(cfg.Server.ReadHeaderTimeoutSeconds) * time.Second,
	}
	logging.AppServer.Info("Easy Deploy %s，HTTP 服务监听 %s", version.Current(), httpServer.Addr)
	if err := httpServer.ListenAndServe(); err != nil {
		logging.AppServer.Error("HTTP 服务退出：%v", err)
		return 1
	}
	return 0
}
