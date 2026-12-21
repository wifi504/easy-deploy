package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"golang.org/x/term"
)

func RecoverUser(username string) error {
	if os.Geteuid() != 0 || !auth.ValidUsername.MatchString(username) {
		return errors.New("请以 root 运行 easy-deploy recover-user <用户名>")
	}
	const dataDir = rootDataDir
	if _, err := os.Stat(filepath.Join(dataDir, "easy-deploy.db")); err != nil {
		return fmt.Errorf("无法读取面板数据库：%w", err)
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("请在交互式终端运行此命令")
	}
	fmt.Fprint(os.Stderr, "新密码：")
	password, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	defer clear(password)
	fmt.Fprint(os.Stderr, "确认新密码：")
	confirmation, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	defer clear(confirmation)
	if !bytes.Equal(password, confirmation) {
		return errors.New("两次输入的密码不一致")
	}
	store, err := auth.Open(dataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := store.RecoverPanelUser(ctx, username, string(password)); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "已重置密码并启用面板用户，旧会话已失效。")
	return nil
}
