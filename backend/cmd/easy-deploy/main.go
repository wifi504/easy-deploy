package main

import (
	"context"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/config"
	"github.com/wifi504/easy-deploy/backend/internal/logging"
	"github.com/wifi504/easy-deploy/backend/internal/management"
	"github.com/wifi504/easy-deploy/backend/internal/server"
	"github.com/wifi504/easy-deploy/backend/internal/version"
	"github.com/wifi504/logo"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "admin-cert" {
		logo.Close()
		tlsConfig, err := management.LoadTLS("/root/.easy-deploy")
		if err != nil || tlsConfig == nil {
			fmt.Fprintln(os.Stderr, "无法读取已配置的面板证书")
			os.Exit(1)
		}
		if err := pem.Encode(os.Stdout, &pem.Block{Type: "CERTIFICATE", Bytes: tlsConfig.Certificates[0].Certificate[0]}); err != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "prepare-install" {
		logo.Close()
		if err := prepareInstall(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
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

func prepareInstall(args []string) error {
	if os.Geteuid() != 0 || len(args) != 1 {
		return fmt.Errorf("请以 root 运行 easy-deploy prepare-install <面板 IP>")
	}
	dataDir := "/root/.easy-deploy"
	cfg, err := config.Load(dataDir)
	if err != nil {
		return err
	}
	store, err := auth.Open(dataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	code, err := store.IssueAdminCode(context.Background())
	if err != nil {
		return err
	}
	fingerprint, err := management.PrepareTLS(dataDir, args[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "面板地址：https://%s/\n证书 SHA-256 指纹：%s\n一次性管理员初始化码（15 分钟内有效）：%s\n",
		net.JoinHostPort(args[0], strconv.Itoa(cfg.Server.Port)), fingerprint, code)
	return nil
}

func installerConfig(args []string) error {
	if len(args) == 2 && args[0] == "inspect-config" && args[1] == "--https-install" {
		return nil
	}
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
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			err := policy.Recover(ctx)
			cancel()
			if err != nil {
				logging.AppSSH.Error("检查待回退 SSH 配置失败：%v", err)
			}
		}
	}()
	httpServer := &http.Server{
		Addr:              ":" + strconv.Itoa(cfg.Server.Port),
		Handler:           server.NewRouter(store, policy),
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
