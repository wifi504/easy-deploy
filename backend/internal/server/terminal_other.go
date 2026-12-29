//go:build !linux

package server

import (
	"errors"
	"os"
	"os/exec"
)

func startTerminalPTY(_ *exec.Cmd) (*os.File, error) {
	return nil, errors.New("终端 PTY 仅支持 Linux")
}

func processScope(_ int) (string, error) {
	return "", errors.New("终端 scope 仅支持 Linux")
}

func verifyTerminalShellScope(_ *exec.Cmd, _ string) error {
	return errors.New("终端 scope 仅支持 Linux")
}

func stopTerminalProcess(cmd *exec.Cmd, file *os.File) {
	_ = cmd.Process.Kill()
	_ = file.Close()
}
