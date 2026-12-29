//go:build linux

package server

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func startTerminalPTY(cmd *exec.Cmd) (_ *os.File, err error) {
	master, slave, err := pty.Open()
	if err != nil {
		return nil, err
	}
	defer slave.Close()
	defer func() {
		if err != nil {
			_ = master.Close()
		}
	}()

	fd := int(slave.Fd())
	mode, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, err
	}
	// 将 Ctrl+S 和 Ctrl+Q 交给前台程序，避免内核暂停网页终端输出。
	mode.Iflag &^= unix.IXON | unix.IXOFF
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, mode); err != nil {
		return nil, err
	}
	if err := pty.Setsize(master, &pty.Winsize{Cols: 80, Rows: 24}); err != nil {
		return nil, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return master, nil
}

func processScope(pid int) (string, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cgroup", pid))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if path, ok := strings.CutPrefix(line, "0::"); ok {
			return path, nil
		}
	}
	return "", fmt.Errorf("系统未提供 cgroup v2")
}

func terminalChildren(pid int) []int {
	data, _ := os.ReadFile(fmt.Sprintf("/proc/%d/task/%d/children", pid, pid))
	var children []int
	for _, field := range strings.Fields(string(data)) {
		if child, err := strconv.Atoi(field); err == nil && child > 1 {
			children = append(children, child)
		}
	}
	return children
}

func stopTerminalChildren(pid int) {
	for _, child := range terminalChildren(pid) {
		stopTerminalChildren(child)
		_ = unix.Kill(child, unix.SIGKILL)
	}
}

func verifyTerminalShellScope(cmd *exec.Cmd, id string) error {
	expected := "/system.slice/" + terminalScope(id)
	pid := cmd.Process.Pid
	until := time.Now().Add(4 * time.Second)
	for time.Now().Before(until) {
		if scope, err := processScope(pid); err == nil && scope != expected {
			break
		}
		children := terminalChildren(pid)
		if len(children) != 0 {
			scope, err := processScope(children[0])
			if err == nil && scope == expected {
				return nil
			}
			if err == nil {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	stopTerminalChildren(pid)
	return fmt.Errorf("PAM 登录进程未留在终端 scope，已拒绝启动（需要支持 XDG_SESSION_CLASS=none 的配置）")
}

func stopTerminalProcess(cmd *exec.Cmd, file *os.File) {
	foreground, err := unix.IoctlGetInt(int(file.Fd()), unix.TIOCGPGRP)
	if err == nil && foreground > 0 && foreground != cmd.Process.Pid {
		_ = unix.Kill(-foreground, unix.SIGKILL)
	}
	// 让 runuser 终止登录 Shell 并完成 PAM 会话清理。
	_ = cmd.Process.Signal(unix.SIGTERM)
	_ = file.Close()
}
