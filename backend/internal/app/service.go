package app

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/config"
	"github.com/wifi504/easy-deploy/backend/internal/firewall"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
	"github.com/wifi504/easy-deploy/backend/internal/management"
	"github.com/wifi504/easy-deploy/backend/internal/server"
	"github.com/wifi504/easy-deploy/backend/internal/version"
	"github.com/wifi504/easy-deploy/backend/internal/webembed"
	"github.com/wifi504/logo"
)

func Serve() int {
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

	web, closeWeb, err := webembed.Prepare(dataDir)
	if err != nil {
		logging.AppServer.Error("无法准备前端资源：%v", err)
		return 1
	}
	defer closeWeb()

	store, err := auth.Open(dataDir)
	if err != nil {
		logging.AppAuth.Error("初始化 SQLite 失败：%v", err)
		return 1
	}
	defer store.Close()

	tlsConfig, err := management.LoadTLS(dataDir)
	if err != nil {
		logging.AppServer.Error("读取管理入口证书失败：%v", err)
		return 1
	}
	if tlsConfig == nil {
		logging.AppServer.Error("缺少 HTTPS 证书，请通过安装向导初始化")
		return 1
	}
	policy := management.NewPolicyManager(dataDir)
	firewallManager := firewall.NewManager(dataDir, cfg.Server.Port)
	taskContext, stopTasks := context.WithCancel(context.Background())
	defer stopTasks()
	taskHandlers := server.DockerTaskHandlers(store)
	server.RegisterFileTaskHandlers(taskHandlers, store, dataDir)
	server.RegisterTrialTaskHandlers(taskHandlers, store, policy, firewallManager)
	go func() {
		if err := store.RunTasks(taskContext, taskHandlers); err != nil && taskContext.Err() == nil {
			logging.AppServer.Error("后台任务执行器退出：%v", err)
		}
	}()
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			pending, err := firewallManager.Pending()
			if err == nil && pending.ID != "" && !time.Now().Before(pending.Deadline) {
				if err := rollbackFirewall(firewallManager, store, pending.ID); err != nil {
					logging.AppServer.Error("恢复防火墙试用失败：%v", err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			deadline, err := policy.RecoverTrial(ctx)
			if err != nil {
				logging.AppSSH.Error("检查待回退 SSH 配置失败：%v", err)
			} else if !deadline.IsZero() {
				if err := store.ResolveTrialTask(ctx, auth.SSHTrialTaskID(deadline), "cancelled", "已超时回退 SSH 配置"); err != nil {
					logging.AppSSH.Error("更新 SSH 试用任务失败：%v", err)
				}
			}
			cancel()
		}
	}()
	httpServer := &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.Server.Port),
		Handler:           server.NewRouter(store, policy, firewallManager, web),
		TLSConfig:         tlsConfig,
		ReadHeaderTimeout: time.Duration(cfg.Server.ReadHeaderTimeoutSeconds) * time.Second,
	}
	logging.AppServer.Info("Easy Deploy %s，HTTPS 服务监听 %s", version.Current(), httpServer.Addr)
	if err := httpServer.ListenAndServeTLS("", ""); err != nil {
		logging.AppServer.Error("Web 服务退出：%v", err)
		return 1
	}
	return 0
}
