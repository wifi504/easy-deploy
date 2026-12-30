package server

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wifi504/easy-deploy/backend/internal/containerassets"
)

const containerToolPath = "/opt/easy-deploy-container-tool"
const containerToolMinMemory = 64 << 20

func containerToolMemoryTooLow(limit int64) bool {
	return limit > 0 && limit < containerToolMinMemory
}

var containerFileLocks [256]sync.Mutex

func containerFilesLock(id string) *sync.Mutex {
	var index byte
	for i := 0; i < min(12, len(id)); i++ {
		index = index*31 + id[i]
	}
	return &containerFileLocks[index]
}

// 工具状态仅在页签检查、显式变更或执行失败后刷新。
var verifiedContainerTools sync.Map

type containerToolFailureKey struct{}

func checkContainerTool(ctx context.Context, id, action string) (string, error) {
	verifiedContainerTools.Delete(id)
	if err := requireRunningDockerContainer(ctx, id); err != nil {
		return "", err
	}
	if action != "remove" {
		var info struct{ HostConfig struct{ Memory int64 } }
		if err := dockerEngineJSON(ctx, "GET", "/containers/"+id+"/json", nil, &info); err != nil {
			return "", err
		}
		if containerToolMemoryTooLow(info.HostConfig.Memory) {
			return "insufficient-memory", nil
		}
	}
	state, err := containerToolState(ctx, id, action)
	if err == nil && state == "ready" {
		verifiedContainerTools.Store(id, struct{}{})
	}
	return state, err
}

func requireVerifiedContainerTool(id string) error {
	if _, ready := verifiedContainerTools.Load(id); !ready {
		return errors.New("容器管理工具需要重新检查，请重新打开文件页签")
	}
	return nil
}

func ensureVerifiedContainerTool(ctx context.Context, id string) error {
	if requireVerifiedContainerTool(id) == nil {
		return nil
	}
	// 面板重启或操作失败后，已打开的页面和排队任务可能没有有效的校验记录。
	state, err := checkContainerTool(ctx, id, "check")
	if err != nil {
		return err
	}
	switch state {
	case "insufficient-memory":
		return fmt.Errorf("容器内存上限低于 %d MiB，无法使用容器管理工具", containerToolMinMemory>>20)
	case "missing":
		return errors.New("容器管理工具已移除，请在文件页签重新注入")
	case "conflict":
		return fmt.Errorf("容器管理工具路径 %s 已被占用", containerToolPath)
	case "outdated":
		return errors.New("容器管理工具版本已过期，请重新打开文件页签更新")
	}
	return requireVerifiedContainerTool(id)
}

func trackContainerToolFailure(ctx context.Context, id string) (context.Context, func()) {
	failed := false
	return context.WithValue(ctx, containerToolFailureKey{}, &failed), func() {
		if !failed {
			return
		}
		checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = checkContainerTool(checkCtx, id, "check")
	}
}

func markContainerToolFailure(ctx context.Context) {
	if failed, ok := ctx.Value(containerToolFailureKey{}).(*bool); ok {
		*failed = true
	}
}

func containerToolExec(ctx context.Context, id string, args ...string) ([]byte, error) {
	return containerToolCommand(ctx, id, nil, args...)
}

func containerToolCommand(ctx context.Context, id string, input []byte, args ...string) ([]byte, error) {
	if session, ok := ctx.Value(containerToolSessionKey{}).(*containerToolSession); ok {
		return bufferedContainerSessionCommand(ctx, session, input, args...)
	}
	var output, stderr bytes.Buffer
	code, err := dockerEngineExec(ctx, id, input, &output, &stderr, args)
	if err == nil {
		switch code {
		case 0:
			return output.Bytes(), nil
		case 3:
			return nil, os.ErrNotExist
		case 4:
			return nil, os.ErrExist
		default:
			message := strings.TrimSpace(stderr.String())
			switch {
			case message != "":
				err = fmt.Errorf("容器工具执行失败（退出码 %d）：%s", code, message)
			case code == 137:
				err = errors.New("容器工具被强制终止（退出码 137），请检查容器的内存限制及 OOM 记录")
			default:
				err = fmt.Errorf("容器工具执行失败（退出码 %d，未返回错误详情）", code)
			}
		}
	}
	if failed, ok := ctx.Value(containerToolFailureKey{}).(*bool); ok {
		*failed = true
	}
	return nil, err
}

func containerToolStream(ctx context.Context, stdin io.Reader, stdout io.Writer, args ...string) error {
	if session, ok := ctx.Value(containerToolSessionKey{}).(*containerToolSession); ok {
		return commandInContainerSession(ctx, session, stdin, stdout, args...)
	}
	return errors.New("容器工具流式会话未启动")
}

func containerToolBuild(ctx context.Context, id string) ([]byte, string, error) {
	image, err := localDocker(ctx, "inspect", "--type", "container", "--format", "{{.Image}}", id).Output()
	if err != nil {
		return nil, "", err
	}
	arch, err := localDocker(ctx, "image", "inspect", "--format", "{{.Architecture}}", strings.TrimSpace(string(image))).Output()
	if err != nil {
		return nil, "", err
	}
	switch strings.TrimSpace(string(arch)) {
	case "amd64", "arm64":
	default:
		return nil, "", errors.New("容器架构暂不支持")
	}
	data, err := containerassets.Files.ReadFile("payload/" + strings.TrimSpace(string(arch)))
	if err != nil {
		return nil, "", errors.New("当前面板未内置容器管理工具")
	}
	version, err := containerassets.Files.ReadFile("payload/version")
	return data, string(version), err
}

// 只识别当前产物或此前由面板写入同一容器的产物。
func containerToolState(ctx context.Context, id, action string) (string, error) {
	info, err := containerFileStat(ctx, id, containerToolPath)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return "", err
	}
	if missing && action != "inject" {
		return "missing", nil
	}
	data, version, err := containerToolBuild(ctx, id)
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	record := filepath.Join(home, ".easy-deploy", "container-tools", id)
	current := dockerFileVersion(data)
	var actual string
	if !missing {
		if info.Mode.IsRegular() && info.Size <= dockerFileLimit {
			old, _, err := readDockerFileArchive(ctx, id, containerToolPath)
			if err != nil {
				return "", err
			}
			actual = dockerFileVersion(old)
		}
		known, _ := os.ReadFile(record)
		if actual == "" || (actual != current && actual != string(known)) {
			return "conflict", nil
		}
		if action == "remove" {
			_, err := containerToolExec(ctx, id, "remove-tool")
			if err == nil {
				_ = os.Remove(record)
			}
			return "missing", err
		}
		if actual != current && action == "check" {
			return "outdated", nil
		}
		if actual == current {
			reported, err := containerToolExec(ctx, id, "version")
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(string(reported)) != version {
				return "", errors.New("容器管理工具的版本不匹配")
			}
			return "ready", nil
		}
	}
	var mounts []struct{ Destination string }
	encoded, err := localDocker(ctx, "inspect", "--type", "container", "--format", "{{json .Mounts}}", id).Output()
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(encoded, &mounts); err != nil {
		return "", err
	}
	for _, mount := range mounts {
		if withinFileTree(containerToolPath, mount.Destination) {
			return "", errors.New("管理工具路径位于容器挂载中，请在宿主机文件管理中操作")
		}
	}
	parent, err := containerFileStat(ctx, id, "/opt")
	if errors.Is(err, os.ErrNotExist) {
		if err := writeDockerEntry(ctx, id, "/opt", tar.Header{Mode: 0755, Typeflag: tar.TypeDir}, nil); err != nil {
			return "", err
		}
	} else if err != nil || !parent.Mode.IsDir() {
		return "", errors.New("容器的 /opt 必须是可写目录")
	}
	if err := os.MkdirAll(filepath.Dir(record), 0700); err != nil {
		return "", err
	}
	if err := writeDockerEntry(ctx, id, containerToolPath, tar.Header{Mode: 0755, Typeflag: tar.TypeReg}, data); err != nil {
		return "", err
	}
	if err := os.WriteFile(record, []byte(current), 0600); err != nil {
		return "", err
	}
	reported, err := containerToolExec(ctx, id, "version")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(reported)) != version {
		return "", errors.New("容器管理工具的版本不匹配")
	}
	return "ready", nil
}

func containerToolRead(ctx context.Context, id, location string) ([]byte, error) {
	out, err := containerToolExec(ctx, id, "read", location)
	if len(out) > dockerFileLimit {
		return nil, io.ErrShortBuffer
	}
	return out, err
}

func containerToolJSON(ctx context.Context, id string, result any, args ...string) error {
	data, err := containerToolExec(ctx, id, args...)
	if err != nil {
		return err
	}
	err = json.Unmarshal(data, result)
	if err != nil {
		if failed, ok := ctx.Value(containerToolFailureKey{}).(*bool); ok {
			*failed = true
		}
	}
	return err
}

func runContainerDirectorySize(ctx context.Context, input dockerTaskInput) (string, error) {
	if !dockerFileID.MatchString(input.Reference) || len(input.Args) != 1 {
		return "", os.ErrInvalid
	}
	location, err := dockerPath(input.Args[0])
	if err != nil {
		return "", err
	}
	lock := containerFilesLock(input.Reference)
	lock.Lock()
	defer lock.Unlock()
	if err := ensureVerifiedContainerTool(ctx, input.Reference); err != nil {
		return "", err
	}
	ctx, recheck := trackContainerToolFailure(ctx, input.Reference)
	defer recheck()
	result, err := containerToolExec(ctx, input.Reference, "size", location)
	return string(result), err
}
