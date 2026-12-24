package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

//go:embed archive-tools/.gitkeep archive-tools/*
var bundledArchiveTools embed.FS

type archiveRuntime struct {
	root     *os.Root
	dataDir  string
	tools    map[string]string
	cpuQuota int
	cpuLabel string
	output   string
	password string
	log      strings.Builder
}

func parseArchiveCPUs(list string) []string {
	var cpus []string
	for _, part := range strings.Split(strings.TrimSpace(list), ",") {
		first, last, rangeSet := strings.Cut(part, "-")
		from, err := strconv.Atoi(first)
		if err != nil || from < 0 || from > 65535 {
			return nil
		}
		to := from
		if rangeSet {
			to, err = strconv.Atoi(last)
			if err != nil || to < from || to > 65535 {
				return nil
			}
		}
		for cpu := from; cpu <= to; cpu++ {
			cpus = append(cpus, strconv.Itoa(cpu))
		}
	}
	return cpus
}

func archiveCPUCount() int {
	if online, err := os.ReadFile("/sys/devices/system/cpu/online"); err == nil {
		if total := len(parseArchiveCPUs(string(online))); total != 0 {
			return total
		}
	}
	return runtime.NumCPU()
}

func archiveTools() map[string]string {
	tools := make(map[string]string)
	if runtime.GOOS != "linux" {
		return tools
	}
	for _, name := range []string{"systemd-run", "systemctl"} {
		if path, err := exec.LookPath(name); err == nil && filepath.IsAbs(path) {
			tools[name] = path
		}
	}
	return tools
}

func serveArchiveCapabilities(c *gin.Context) {
	tools := archiveTools()
	compress := make(map[string]string)
	extract := make(map[string]string)
	reason := archiveAvailability()
	for _, format := range []string{"tar.gz", "zip", "7z"} {
		compress[format] = reason
	}
	for _, format := range []string{"tar", "tar.gz", "tar.bz2", "tar.xz", "zip", "rar", "7z", "gz", "bz2", "xz"} {
		extract[format] = reason
	}
	c.JSON(200, gin.H{"totalCores": archiveCPUCount(), "canLimitCPU": archiveCPUQuotaAvailable(tools), "compress": compress, "extract": extract})
}

func archiveCPUQuotaAvailable(tools map[string]string) bool {
	if tools["systemd-run"] == "" || tools["systemctl"] == "" {
		return false
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return false
	}
	if controllers, err := os.ReadFile("/sys/fs/cgroup/cgroup.controllers"); err == nil {
		for _, controller := range strings.Fields(string(controllers)) {
			if controller == "cpu" {
				return true
			}
		}
		return false
	}
	for _, filename := range []string{"/sys/fs/cgroup/cpu/cpu.cfs_quota_us", "/sys/fs/cgroup/cpu,cpuacct/cpu.cfs_quota_us"} {
		if _, err := os.Stat(filename); err == nil {
			return true
		}
	}
	return false
}

func archiveAvailability() string {
	if runtime.GOOS != "linux" {
		return "归档功能仅支持 Linux"
	}
	for _, name := range []string{"7zz", "bwrap"} {
		if _, err := fs.Stat(bundledArchiveTools, "archive-tools/"+name); err != nil {
			return "当前 Easy Deploy 构建未包含归档工具，请使用 Linux 发布制品"
		}
	}
	return ""
}

func archiveCPUQuota(percent, legacyCores, total int) int {
	if percent == 100 {
		return 0
	}
	if legacyCores != 0 {
		return min(legacyCores, total) * 100
	}
	return percent * total
}

func prepareArchiveRuntime(input fileArchiveInput) (*archiveRuntime, error) {
	if input.Action == "extract" {
		format := archiveFormat(filepath.Base(input.Paths[0]))
		if input.PasswordRef != "" && format != "zip" && format != "rar" && format != "7z" {
			return nil, errors.New("该格式不支持密码")
		}
	}
	tools := archiveTools()
	if reason := archiveAvailability(); reason != "" {
		return nil, errors.New(reason)
	}
	total := archiveCPUCount()
	quota := archiveCPUQuota(input.CPUPercent, input.LegacyCores, total)
	runner := &archiveRuntime{tools: tools, cpuQuota: quota, cpuLabel: "不限额"}
	if quota > 0 {
		if !archiveCPUQuotaAvailable(tools) {
			return nil, errors.New("服务器没有可用的 systemd CPU 配额")
		}
		equivalent := strconv.FormatFloat(float64(quota)/100, 'f', -1, 64)
		runner.cpuLabel = fmt.Sprintf("%g%%（等效 %s 核）", float64(quota)/float64(total), equivalent)
	}
	return runner, nil
}

func (r *archiveRuntime) report(ctx context.Context, format string, args ...any) {
	fmt.Fprintf(&r.log, format+"\n", args...)
	auth.ReportTaskOutput(ctx, r.log.String())
}

type archiveProgressOutput struct {
	diagnostics dockerOutput
	pending     []byte
	progress    func(string)
	updated     func()
	password    string
	truncated   bool
}

func (o *archiveProgressOutput) Write(data []byte) (int, error) {
	changed := false
	for _, char := range data {
		switch char {
		case '\b', '\r', '\n':
			if o.flush() {
				changed = true
			}
		default:
			if len(o.pending) < 16<<10 {
				o.pending = append(o.pending, char)
				if char == '%' || char == 'M' {
					if progress := o.progressText(); progress != "" {
						o.progress(progress)
					}
				}
			} else {
				o.truncated = true
			}
		}
	}
	if changed && o.updated != nil {
		o.updated()
	}
	return len(data), nil
}

func (o *archiveProgressOutput) progressText() string {
	text := bytes.TrimLeft(o.pending, " \t")
	end := bytes.IndexAny(text, "%M")
	if end <= 0 {
		return ""
	}
	value, err := strconv.ParseUint(string(text[:end]), 10, 64)
	if err != nil || (text[end] == '%' && value > 100) {
		return ""
	}
	if end+1 < len(text) && text[end+1] != ' ' && text[end+1] != '\t' {
		return ""
	}
	if text[end] == 'M' {
		return fmt.Sprintf("已处理 %d MiB", value)
	}
	return fmt.Sprintf("当前处理进度：%d%%", value)
}

func (o *archiveProgressOutput) flush() bool {
	diagnostic := o.progressText() == "" && !o.truncated && len(bytes.TrimSpace(o.pending)) != 0
	if diagnostic {
		line := string(o.pending)
		if o.password != "" {
			line = strings.ReplaceAll(line, o.password, "[密码已隐藏]")
		}
		_, _ = o.diagnostics.Write([]byte(line))
		_, _ = o.diagnostics.Write([]byte("\n"))
	}
	o.pending = o.pending[:0]
	o.truncated = false
	return diagnostic
}

func interruptArchiveTool(infoFile, executable string) error {
	binary, err := os.Stat(executable)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var info struct {
			PID int `json:"child-pid"`
		}
		if raw, err := os.ReadFile(infoFile); err == nil && json.Unmarshal(raw, &info) == nil && info.PID > 1 {
			process, err := os.FindProcess(info.PID)
			if err != nil {
				return err
			}
			current, err := os.Stat(filepath.Join("/proc", strconv.Itoa(info.PID), "exe"))
			if err == nil && os.SameFile(binary, current) {
				err = process.Signal(os.Interrupt)
				_ = process.Release()
				return err
			}
			_ = process.Release()
		}
		time.Sleep(25 * time.Millisecond)
	}
	return errors.New("归档进程尚未就绪或已经退出")
}

func (r *archiveRuntime) run(ctx context.Context, inputs []string, destination io.Writer, args ...string) error {
	staging, err := os.MkdirTemp(r.dataDir, "archive-tools-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	for _, name := range []string{"7zz", "bwrap"} {
		data, err := bundledArchiveTools.ReadFile("archive-tools/" + name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(staging, name), data, 0o500); err != nil {
			return err
		}
	}

	command := []string{"--unshare-all", "--die-with-parent", "--new-session", "--as-pid-1", "--info-fd", "3",
		"--cap-drop", "ALL", "--clearenv", "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "LANG", "C.UTF-8",
		"--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp", "--dir", "/input",
		"--bind", filepath.Join(r.root.Name(), r.output), "/output",
		"--ro-bind", filepath.Join(staging, "7zz"), "/archive-tool",
	}
	for _, name := range inputs {
		command = append(command, "--ro-bind", filepath.Join(r.root.Name(), name), "/input/"+filepath.Base(name))
	}
	command = append(command, "--chdir", "/input", "--", "/archive-tool", args[0], "-bsp2")
	if destination == nil {
		command = append(command, "-bso2")
	}
	command = append(command, args[1:]...)
	program := filepath.Join(staging, "bwrap")
	infoFile := filepath.Join(staging, "process.json")
	// 在 systemd scope 内打开描述符，让 bwrap 报告实际归档进程的 PID。
	command = append([]string{"-c", `exec 3>"$1"; shift; exec "$@"`, "easy-deploy-archive", infoFile, program}, command...)
	program = "/bin/sh"
	var unit string
	if r.cpuQuota != 0 {
		unit = "easy-deploy-archive-" + strings.ToLower(rand.Text()) + ".scope"
		quota := "CPUQuota=" + strconv.Itoa(r.cpuQuota) + "%"
		command = append([]string{"--scope", "--quiet", "--collect", "--unit=" + unit, "--property=" + quota, "--", program}, command...)
		program = r.tools["systemd-run"]
	}
	cmd := exec.CommandContext(ctx, program, command...)
	cmd.WaitDelay = 5 * time.Second
	var interruptNotice string
	cmd.Cancel = func() error {
		if !errors.Is(context.Cause(ctx), auth.ErrTaskCancelled) {
			return cmd.Process.Kill()
		}
		if err := interruptArchiveTool(infoFile, filepath.Join(staging, "7zz")); err != nil {
			interruptNotice = fmt.Sprintf("无法发送 Ctrl+C，正在停止归档进程：%v", err)
			return cmd.Process.Kill()
		}
		interruptNotice = "已向 7-Zip 发送 Ctrl+C（SIGINT）"
		return nil
	}
	if r.password != "" {
		cmd.Stdin = strings.NewReader(r.password + "\n" + r.password + "\n")
	}
	output := &dockerOutput{}
	progress := &archiveProgressOutput{password: r.password}
	var status string
	snapshots := make(chan string, 1)
	progress.updated = func() {
		snapshot := r.log.String() + string(progress.diagnostics.data)
		if status != "" {
			snapshot += status + "\n"
		}
		select {
		case <-snapshots:
		default:
		}
		snapshots <- snapshot
	}
	progress.progress = func(value string) {
		status = value
		progress.updated()
	}
	cmd.Stdout, cmd.Stderr = output, progress
	if destination != nil {
		cmd.Stdout = destination
	}
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(750 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				select {
				case snapshot := <-snapshots:
					auth.ReportTaskOutput(ctx, snapshot)
				default:
				}
			}
		}
	}()
	err = cmd.Run()
	close(done)
	<-stopped
	progress.flush()
	if interruptNotice != "" {
		r.report(ctx, "%s", interruptNotice)
	}
	if unit != "" && ctx.Err() != nil {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = exec.CommandContext(stopCtx, r.tools["systemctl"], "stop", unit).Run()
	}
	if text := strings.TrimSpace(string(output.data) + "\n" + string(progress.diagnostics.data)); text != "" {
		if r.password != "" {
			text = strings.ReplaceAll(text, r.password, "[密码已隐藏]")
		}
		r.report(ctx, "%s", text)
	}
	return err
}

func (r *archiveRuntime) validateTree(ctx context.Context, name string, output bool) error {
	return fs.WalkDir(r.root.FS(), filepath.ToSlash(name), func(location string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !entry.IsDir() && !entry.Type().IsRegular() {
			return fmt.Errorf("归档不支持符号链接或特殊文件：%q", location)
		}
		if output {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			return r.root.Chmod(filepath.FromSlash(location), info.Mode().Perm()&^0o022)
		}
		return nil
	})
}
