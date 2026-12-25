package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const maxTaskMemoryMiB = 1048576

// 启动工作负载前确认内核已在当前 scope 上实际应用请求的配额。
const taskScopeGate = `
cpu=$1 memory=$2
shift 2
unified= legacy=
while IFS=: read -r hierarchy controllers group; do
	case "$hierarchy:$controllers" in 0:) unified=$group ;; esac
	case ",$controllers," in *,cpu,*) legacy=$group ;; esac
done </proc/self/cgroup
group=/sys/fs/cgroup$unified
cpu_error() { echo "当前任务的 CPU 配额未生效" >&2; exit 1; }
memory_error() { echo "当前任务的内存上限未生效" >&2; exit 1; }
if [ "$cpu" -gt 0 ]; then
	if [ -n "$unified" ] && [ -r "$group/cpu.max" ]; then
		read -r quota period <"$group/cpu.max" || cpu_error
	else
		[ -n "$legacy" ] || cpu_error
		for mount in /sys/fs/cgroup/cpu /sys/fs/cgroup/cpu,cpuacct; do
			[ -r "$mount$legacy/cpu.cfs_quota_us" ] && break
		done
		read -r quota <"$mount$legacy/cpu.cfs_quota_us" || cpu_error
		read -r period <"$mount$legacy/cpu.cfs_period_us" || cpu_error
	fi
	case "$quota:$period" in *[!0-9:]*) cpu_error ;; esac
	[ "$quota" -gt 0 ] && [ "$period" -gt 0 ] &&
		[ "$((quota * 100))" -le "$((cpu * period))" ] || cpu_error
fi
if [ "$memory" -gt 0 ]; then
	[ -n "$unified" ] && [ -r "$group/memory.max" ] &&
		read -r limit <"$group/memory.max" && read -r swap <"$group/memory.swap.max" || memory_error
	case "$limit" in ''|*[!0-9]*) memory_error ;; esac
	[ "$limit" -le "$memory" ] && [ "$swap" = 0 ] || memory_error
fi
exec "$@"
`

type taskProcessLimits struct {
	CPUQuota  int
	MemoryMiB int
}

func (limits taskProcessLimits) check(tools map[string]string) error {
	if limits.CPUQuota > 0 && !archiveCPUQuotaAvailable(tools) {
		return errors.New("服务器没有可用的 systemd CPU 配额")
	}
	if limits.MemoryMiB > 0 && !taskMemoryLimitAvailable(tools) {
		return errors.New("服务器没有可用的 systemd 内存上限")
	}
	return nil
}

func taskMemoryLimitAvailable(tools map[string]string) bool {
	if tools["systemd-run"] == "" || tools["systemctl"] == "" {
		return false
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return false
	}
	controllers, err := os.ReadFile("/sys/fs/cgroup/cgroup.controllers")
	return err == nil && slices.Contains(strings.Fields(string(controllers)), "memory")
}

type taskProcessMount struct {
	source, target string
	writable       bool
}

type taskProcess struct {
	root           *os.Root
	tools          map[string]string
	limits         taskProcessLimits
	staging        string
	executable     string
	target         string
	directory      string
	args           []string
	mounts         []taskProcessMount
	stdin          io.Reader
	stdout, stderr io.Writer
	onInterrupt    func(error)
}

func (p taskProcess) run(ctx context.Context) error {
	if err := p.limits.check(p.tools); err != nil {
		return err
	}
	info := filepath.Join(p.staging, "process.json")
	bwrap := filepath.Join(p.staging, "bwrap")
	status, err := os.OpenFile(info, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer status.Close()
	executable, err := os.Open(p.executable)
	if err != nil {
		return err
	}
	defer executable.Close()
	files := []*os.File{status, executable}
	command := []string{"--unshare-all", "--die-with-parent", "--new-session", "--as-pid-1", "--info-fd", "3",
		"--cap-drop", "ALL", "--clearenv", "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "LANG", "C.UTF-8",
		"--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp", "--dir", "/input",
		"--ro-bind-fd", "4", p.target,
	}
	for _, mount := range p.mounts {
		expected, err := regularOrDirectory(p.root, mount.source)
		if err != nil {
			return fmt.Errorf("无法核对任务挂载路径 %q：%w", mount.source, err)
		}
		file, err := openManagedRegular(p.root, mount.source, os.O_RDONLY)
		if err != nil {
			return fmt.Errorf("无法打开任务挂载路径 %q：%w", mount.source, err)
		}
		defer file.Close()
		current, err := file.Stat()
		if err != nil || !os.SameFile(expected, current) {
			return fmt.Errorf("任务挂载路径 %q 已发生变化", mount.source)
		}
		flag := "--ro-bind-fd"
		if mount.writable {
			flag = "--bind-fd"
		}
		// 持有已校验对象的文件描述符，避免启动时重新解析工作区路径。
		source := strconv.Itoa(3 + len(files))
		files = append(files, file)
		command = append(command, flag, source, mount.target)
	}
	command = append(command, "--chdir", p.directory, "--", p.target)
	command = append(command, p.args...)
	program := bwrap
	unit := ""
	if p.limits.CPUQuota > 0 || p.limits.MemoryMiB > 0 {
		unit = "easy-deploy-task-" + strings.ToLower(rand.Text()) + ".scope"
		scope := []string{"--scope", "--quiet", "--collect", "--unit=" + unit}
		if p.limits.CPUQuota > 0 {
			scope = append(scope, "--property=CPUQuota="+strconv.Itoa(p.limits.CPUQuota)+"%")
		}
		if p.limits.MemoryMiB > 0 {
			scope = append(scope, "--property=MemoryMax="+strconv.Itoa(p.limits.MemoryMiB)+"M", "--property=MemorySwapMax=0")
		}
		scope = append(scope, "--", "/bin/sh", "-c", taskScopeGate, "easy-deploy-scope",
			strconv.Itoa(p.limits.CPUQuota), strconv.FormatInt(int64(p.limits.MemoryMiB)<<20, 10), program)
		command = append(scope, command...)
		program = p.tools["systemd-run"]
	}
	cmd := exec.CommandContext(ctx, program, command...)
	cmd.ExtraFiles = files
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdin, cmd.Stdout, cmd.Stderr = p.stdin, p.stdout, p.stderr
	cmd.Cancel = func() error {
		if errors.Is(context.Cause(ctx), auth.ErrTaskCancelled) {
			err := interruptTaskProcess(info, p.executable)
			if p.onInterrupt != nil {
				p.onInterrupt(err)
			}
			if err == nil {
				return nil
			}
		}
		return cmd.Process.Kill()
	}
	err = cmd.Run()
	if err != nil && unit != "" {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = exec.CommandContext(stopCtx, p.tools["systemctl"], "stop", unit).Run()
	}
	return err
}

func stageTaskTool(staging, name string) error {
	data, err := bundledArchiveTools.ReadFile("archive-tools/" + name)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(staging, name), data, 0o500)
}
