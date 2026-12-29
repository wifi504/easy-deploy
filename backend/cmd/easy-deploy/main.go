package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/wifi504/easy-deploy/backend/internal/app"
	"github.com/wifi504/easy-deploy/backend/internal/server"
	"github.com/wifi504/easy-deploy/backend/internal/version"
	"github.com/wifi504/logo"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		os.Exit(app.Serve())
	}

	// 子命令的输出供用户和安装向导直接读取。
	logo.Close()
	if err := runCommand(args, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runCommand(args []string, output io.Writer) error {
	switch args[0] {
	case "terminal-worker":
		if len(args) != 2 {
			return errors.New("缺少终端会话标识")
		}
		return server.RunTerminalWorker(args[1])
	case "file-search-worker":
		if len(args) != 1 {
			return errors.New("文件搜索进程不接受额外参数")
		}
		return server.RunFileSearchWorker(os.Stdin, output)
	case "version":
		if len(args) != 1 {
			return errors.New("用法：easy-deploy version")
		}
		_, err := fmt.Fprintln(output, version.Current())
		return err
	case "admin-cert":
		if len(args) != 1 {
			return errors.New("用法：easy-deploy admin-cert")
		}
		return app.WriteAdminCertificate(output)
	case "recover-user":
		if len(args) != 2 {
			return errors.New("用法：easy-deploy recover-user <用户名>")
		}
		return app.RecoverUser(args[1])
	case "firewall-restore":
		if len(args) != 1 {
			return errors.New("防火墙恢复命令不接受额外参数")
		}
		return app.RestoreFirewall()
	case "firewall-rollback":
		if len(args) != 2 {
			return errors.New("缺少防火墙试用标识")
		}
		return app.RollbackFirewall(args[1])
	case "installer":
		return runInstallerCommand(args[1:], output)
	default:
		return fmt.Errorf("未知命令 %q", args[0])
	}
}

func runInstallerCommand(args []string, output io.Writer) error {
	if len(args) == 0 {
		return errors.New("用法：easy-deploy installer <inspect-config|render-config-port|prepare-install>")
	}
	switch args[0] {
	case "terminal-check":
		return server.CheckTerminalSupport()
	case "terminal-list", "terminal-stop-all":
		if len(args) != 2 {
			return errors.New("缺少终端会话数据目录")
		}
		return server.TerminalInstallerCommand(args[0], args[1], output)
	case "inspect-config":
		if len(args) == 2 && args[1] == "--https-install" {
			return nil
		}
		if len(args) != 1 {
			return errors.New("用法：easy-deploy installer inspect-config [--https-install]")
		}
		return app.InspectConfig(output)
	case "render-config-port":
		if len(args) != 2 {
			return errors.New("用法：easy-deploy installer render-config-port <端口>")
		}
		port, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("无效的端口：%w", err)
		}
		return app.RenderConfigPort(port, output)
	case "prepare-install":
		if len(args) != 2 {
			return errors.New("用法：easy-deploy installer prepare-install <面板 IP>")
		}
		return app.PrepareInstall(args[1], output)
	default:
		return fmt.Errorf("未知的安装向导命令 %q", args[0])
	}
}
