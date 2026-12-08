package platform

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

type Result struct {
	Output   string `json:"output"`
	ExitCode int    `json:"exit_code"`
}
type Runner interface {
	Run(context.Context, []string, []string, string, io.Reader) (Result, error)
}
type OSRunner struct{}
type bounded struct {
	b         bytes.Buffer
	limit     int
	truncated bool
}

func (b *bounded) Write(p []byte) (int, error) {
	n := len(p)
	if b.b.Len()+n > b.limit {
		b.truncated = true
	}
	if n >= b.limit {
		b.b.Reset()
		b.b.Write(p[n-b.limit:])
	} else {
		if b.b.Len()+n > b.limit {
			old := append([]byte(nil), b.b.Bytes()...)
			b.b.Reset()
			b.b.Write(old[len(old)-(b.limit-n):])
		}
		b.b.Write(p)
	}
	return n, nil
}
func (OSRunner) Run(ctx context.Context, argv, env []string, dir string, in io.Reader) (Result, error) {
	if len(argv) == 0 || argv[0] == "" {
		return Result{}, fmt.Errorf("未配置命令")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = in
	b := &bounded{limit: 2 << 20}
	cmd.Stdout = b
	cmd.Stderr = b
	err := cmd.Run()
	rc := 0
	if err != nil {
		rc = -1
		if e, ok := err.(*exec.ExitError); ok {
			rc = e.ExitCode()
		}
	}
	output := b.b.String()
	if b.truncated {
		output = "[输出过长，仅保留末尾 2 MiB]\n" + output
	}
	return Result{output, rc}, err
}
func HomeDir() (string, error) {
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".easy-deploy"), nil
}
func AtomicWrite(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".write-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(name, path)
}
