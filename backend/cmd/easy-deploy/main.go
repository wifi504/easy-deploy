package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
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
	if len(os.Args) > 1 && (os.Args[1] == "inspect-config" || os.Args[1] == "render-config-port") {
		logo.Close()
		if err := installerConfig(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if code := run(); code != 0 {
		os.Exit(code)
	}
}

func installerConfig(args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dataDir := filepath.Join(home, ".easy-deploy")
	if len(args) == 1 && args[0] == "inspect-config" {
		port, count, err := config.Inspect(dataDir)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(os.Stdout, "%d %d\n", port, count)
		return err
	}
	if len(args) != 2 || args[0] != "render-config-port" {
		return fmt.Errorf("无效的安装向导配置参数")
	}
	port, err := strconv.Atoi(args[1])
	if err != nil {
		return err
	}
	data, err := config.WithPort(dataDir, port)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(data)
	return err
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

	store, err := auth.Open(dataDir)
	if err != nil {
		logging.AppAuth.Error("初始化 SQLite 失败：%v", err)
		return 1
	}
	defer store.Close()

	httpServer := &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.Server.Port),
		Handler:           server.NewRouter(store),
		ReadHeaderTimeout: time.Duration(cfg.Server.ReadHeaderTimeoutSeconds) * time.Second,
	}
	logging.AppServer.Info("Easy Deploy %s，HTTP 服务监听 %s", version.Current(), httpServer.Addr)
	if err := httpServer.ListenAndServe(); err != nil {
		logging.AppServer.Error("HTTP 服务退出：%v", err)
		return 1
	}
	return 0
}
