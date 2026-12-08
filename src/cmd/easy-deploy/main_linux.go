package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/gofrs/flock"
	"github.com/wifi504/easy-deploy/internal/app"
	"github.com/wifi504/easy-deploy/internal/platform"
	"github.com/wifi504/easy-deploy/internal/store"
	"github.com/wifi504/easy-deploy/internal/system"
	"github.com/wifi504/easy-deploy/internal/webembed"
)

var version = "0.1.0-beta.local"
var commit = "development"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Printf(`Easy Deploy %s (%s)

用法: easy-deploy <命令>
  start           前台启动 HTTP 服务
  install         安装并启动 systemd 服务
  uninstall       停止并移除服务，保留程序和数据
  update          更新到最新 beta Release
  reset-identity  克隆数据首次启动前重置实例身份
  version         查看版本

运行数据: ~/.easy-deploy/
`, version, commit)
		return nil
	}
	switch args[0] {
	case "compatibility":
		return json.NewEncoder(os.Stdout).Encode(system.CurrentCompatibility())
	case "version", "--version":
		fmt.Printf("%s\n", version)
		return nil
	case "install":
		return system.Install()
	case "uninstall":
		return system.Uninstall()
	case "update":
		return system.Update(version)
	case "reset-identity":
		if len(args) != 1 {
			return errors.New("reset-identity 不接受额外参数")
		}
		return resetIdentity()
	case "start":
		if len(args) != 1 {
			return errors.New("start 不接受额外参数")
		}
		return start()
	default:
		return fmt.Errorf("未知命令 %q；使用 easy-deploy --help", args[0])
	}
}

func resetIdentity() error {
	releaseLock, err := platform.MachineLock()
	if err != nil {
		return fmt.Errorf("请先停止管理服务再重置克隆身份: %w", err)
	}
	defer releaseLock()
	dir, err := platform.HomeDir()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "easy-deploy.db")); err != nil {
		return fmt.Errorf("未找到待重置的数据库: %w", err)
	}
	dataLock := flock.New(filepath.Join(dir, "server.lock"))
	locked, err := dataLock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("数据目录仍被占用")
	}
	defer dataLock.Unlock()
	database, err := store.Open(dir)
	if err != nil {
		return err
	}
	defer database.DB.Close()
	application, err := app.New(database, version)
	if err != nil {
		return err
	}
	if err := application.ResetIdentity(context.Background()); err != nil {
		return err
	}
	fmt.Println("克隆身份已重置：", application.Settings().InstanceID)
	fmt.Println("自动部署和工作流订阅已关闭；启动后请核对服务器名称及服务配置。")
	return nil
}
func start() error {
	releaseMachineLock, err := platform.MachineLock()
	if err != nil {
		return fmt.Errorf("无法取得服务端单实例锁: %w", err)
	}
	defer releaseMachineLock()
	dir, err := platform.HomeDir()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(dir, "server.lock"))
	ok, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("easy-deploy 服务端已在运行")
	}
	defer lock.Unlock()
	s, err := store.Open(dir)
	if err != nil {
		return err
	}
	defer s.DB.Close()
	a, err := app.New(s, version)
	if err != nil {
		return err
	}
	if err = platform.AtomicWrite(filepath.Join(dir, "update-token"), []byte(store.ID()+store.ID()), 0600); err != nil {
		return err
	}
	settings := a.Settings()
	var listener net.Listener
	for port := settings.Port; port <= 65535; port++ {
		listener, err = net.Listen("tcp", net.JoinHostPort(settings.Host, strconv.Itoa(port)))
		if err == nil {
			break
		}
		if !platform.AddressInUse(err) {
			return err
		}
	}
	if err != nil {
		return err
	}
	a.ActualAddress = "http://" + listener.Addr().String()
	runtime := map[string]any{"pid": os.Getpid(), "address": a.ActualAddress, "instance_id": settings.InstanceID, "version": version}
	b, _ := json.Marshal(runtime)
	if err = platform.AtomicWrite(filepath.Join(dir, "runtime.json"), b, 0600); err != nil {
		listener.Close()
		return err
	}
	defer os.Remove(filepath.Join(dir, "runtime.json"))
	s.Log("system", "system", "", "info", "startup", "服务端已启动："+version+"，访问地址 "+a.ActualAddress)
	fmt.Printf("Easy Deploy %s\n服务器: %s\n地址: %s\n数据: %s\n", version, settings.ServerName, a.ActualAddress, dir)
	var admin string
	if s.Get("auth", "admin", &admin) != nil {
		fmt.Println("首次初始化令牌:", a.BootToken)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	a.Start(ctx)
	server := &http.Server{Handler: a.Handler(webembed.Handler()), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second}
	errCh := make(chan error, 1)
	go func() {
		errCh <- server.Serve(listener)
	}()
	select {
	case <-ctx.Done():
	case err = <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			cancel()
		}
	}
	cancel()
	stopCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	_ = server.Shutdown(stopCtx)
	a.Close()
	return nil
}
