package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const fileArchiveTaskKind = "file-archive"

var archivePasswords sync.Map

type fileArchiveInput struct {
	Action      string    `json:"action"`
	Paths       []string  `json:"paths"`
	Destination string    `json:"destination"`
	Name        string    `json:"name"`
	Format      string    `json:"format"`
	VolumeMiB   int       `json:"volumeMiB"`
	CPUPercent  int       `json:"cpuPercent"`
	MemoryMiB   int       `json:"memoryMiB"`
	LegacyCores int       `json:"cores,omitempty"`
	PasswordRef string    `json:"passwordRef,omitempty"`
	Actor       auth.User `json:"actor"`
}

func (input fileArchiveInput) outputName() string {
	name := input.Name
	if input.Action == "compress" {
		if !strings.HasSuffix(strings.ToLower(name), "."+input.Format) {
			name += "." + input.Format
		}
		if input.VolumeMiB > 0 {
			name += ".volumes"
		}
	}
	return name
}

func (input fileArchiveInput) validate() error {
	if len(input.Paths) == 0 || len(input.Paths) > 1000 || input.CPUPercent < 0 || input.CPUPercent > 100 ||
		input.MemoryMiB < 0 || input.MemoryMiB > maxTaskMemoryMiB ||
		input.LegacyCores < 0 || (input.CPUPercent != 0 && input.LegacyCores != 0) || input.VolumeMiB < 0 || input.VolumeMiB > 1048576 {
		return fs.ErrInvalid
	}
	destination, err := managedPath(input.Destination)
	if err != nil {
		return err
	}
	if input.Name == "" || strings.HasPrefix(input.Name, "-") || strings.ContainsAny(input.Name, "/\\\x00") {
		return errors.New("请输入有效的输出名称")
	}
	if _, err := managedPath("/output/" + input.Name); err != nil {
		return fs.ErrInvalid
	}
	switch input.Action {
	case "compress":
		switch input.Format {
		case "tar.gz":
			if input.PasswordRef != "" {
				return errors.New("tar.gz 不支持密码")
			}
		case "zip", "7z":
		case "rar":
			return errors.New("7-Zip 支持解压 RAR，但不能创建 RAR")
		default:
			return fs.ErrInvalid
		}
	case "extract":
		if len(input.Paths) != 1 || input.VolumeMiB != 0 || archiveFormat(filepath.Base(input.Paths[0])) == "" {
			return errors.New("请选择一个支持的压缩包或分卷")
		}
	default:
		return fs.ErrInvalid
	}
	seen := make(map[string]bool, len(input.Paths))
	for _, location := range input.Paths {
		name, err := managedPath(location)
		if err != nil {
			return err
		}
		if name == "." || seen[filepath.Base(name)] {
			return errors.New("归档源不能是根目录，也不能包含同名条目")
		}
		if input.Action == "compress" && (destination == name || strings.HasPrefix(destination, name+string(filepath.Separator))) {
			return errors.New("不能把压缩包写入正在压缩的目录")
		}
		seen[filepath.Base(name)] = true
	}
	return nil
}

func enqueueArchiveTask(store *auth.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request struct {
			fileArchiveInput
			Password string `json:"password"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
		if c.ContentType() != "application/json" || c.ShouldBindJSON(&request) != nil ||
			utf8.RuneCountInString(request.Password) > 127 || strings.ContainsAny(request.Password, "\r\n\x00") {
			writeFileError(c, fs.ErrInvalid)
			return
		}
		input := request.fileArchiveInput
		input.PasswordRef = ""
		actor := c.MustGet("panelUser").(*auth.User)
		input.Actor = *actor
		if request.Password != "" {
			input.PasswordRef = rand.Text()
		}
		if err := input.validate(); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if _, err := prepareArchiveRuntime(input); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}
		if input.PasswordRef != "" {
			archivePasswords.Store(input.PasswordRef, request.Password)
			time.AfterFunc(24*time.Hour, func() { archivePasswords.Delete(input.PasswordRef) })
		}
		payload, _ := json.Marshal(input)
		title := "压缩文件"
		if input.Action == "extract" {
			title = "解压文件"
		}
		id, err := store.EnqueueTask(c.Request.Context(), actor.ID, fileArchiveTaskKind, title+" "+input.Name, string(payload))
		if err != nil {
			archivePasswords.Delete(input.PasswordRef)
			authError(c, err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"id": id})
	}
}

func fileArchiveAuditHandler(store *auth.Store, run auth.TaskHandler) auth.TaskHandler {
	return func(ctx context.Context, task auth.BackgroundTask) (string, error) {
		var input fileArchiveInput
		if err := json.Unmarshal([]byte(task.Input), &input); err != nil {
			return "无法读取归档任务参数", err
		}
		if err := input.validate(); err != nil {
			return err.Error(), err
		}
		input.Actor.ID = task.UserID
		destination := path.Join(input.Destination, input.outputName())
		detail := fmt.Sprintf("源路径 %q，输出路径 %q", input.Paths, destination)
		auditID, err := store.BeginHostAudit(ctx, input.Actor, auth.AuditFiles, destination, "file-archive-"+input.Action, detail)
		if err != nil {
			archivePasswords.Delete(input.PasswordRef)
			return "无法写入归档操作审计", err
		}
		output, runErr := run(ctx, task)
		result := "（成功）"
		switch {
		case errors.Is(runErr, auth.ErrTaskCancelled):
			result = "（已取消）"
		case runErr != nil && (ctx.Err() != nil || errors.Is(runErr, auth.ErrTaskNeedsReview)):
			result = "（结果未确认）"
		case runErr != nil:
			result = "（失败）"
		}
		auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := store.FinishHostAudit(auditCtx, auditID, detail+result); err != nil {
			return output + "\n无法更新归档操作审计", errors.Join(runErr, err, auth.ErrTaskNeedsReview)
		}
		return output, runErr
	}
}

func fileArchiveTaskHandler(base, dataDir string) auth.TaskHandler {
	return func(ctx context.Context, task auth.BackgroundTask) (string, error) {
		var input fileArchiveInput
		if err := json.Unmarshal([]byte(task.Input), &input); err != nil {
			return "无法读取归档任务参数", err
		}
		var password string
		if input.PasswordRef != "" {
			value, ok := archivePasswords.LoadAndDelete(input.PasswordRef)
			if !ok {
				return "归档密码已失效，请重新提交任务", fs.ErrInvalid
			}
			password = value.(string)
		}
		if err := input.validate(); err != nil {
			return err.Error(), err
		}
		runner, err := prepareArchiveRuntime(input)
		if err != nil {
			return err.Error(), err
		}
		root, err := os.OpenRoot(base)
		if err != nil {
			return "无法打开文件管理根目录", err
		}
		defer root.Close()
		target, _ := managedPath(input.Destination)
		info, err := regularOrDirectory(root, target)
		if err != nil || !info.IsDir() {
			return "输出位置必须是可访问的目录", errors.Join(errFileType, err)
		}
		name := input.outputName()
		if _, err := managedPath("/output/" + name); err != nil || len(name) > 255 {
			return "输出名称过长或无效", fs.ErrInvalid
		}
		final := filepath.Join(target, name)
		if _, err := root.Lstat(final); !errors.Is(err, fs.ErrNotExist) {
			if err == nil {
				err = fs.ErrExist
			}
			return "输出已存在或无法访问", err
		}
		var excluded []string
		if input.Action == "compress" {
			for _, location := range input.Paths {
				source, _ := managedPath(location)
				excluded = append(excluded, source)
			}
		}
		stage, err := createFileWorkspace(root, dataDir, target, "archives", rand.Text(), excluded)
		if err != nil {
			return "无法创建归档临时目录", err
		}
		defer removeFileWorkspace(root, dataDir, stage, true)
		runner.output = filepath.Join(stage, "data")
		if err := root.Mkdir(runner.output, 0o700); err != nil {
			return "无法创建归档输出目录", err
		}
		runner.root = root
		runner.dataDir = dataDir
		runner.password = password
		runner.report(ctx, "开始处理归档，CPU 配额：%s", runner.cpuLabel)
		source := runner.output
		if input.Action == "extract" {
			err = runner.extract(ctx, input, stage)
		} else {
			archive := strings.TrimSuffix(name, ".volumes")
			err = runner.compress(ctx, input, archive)
			if input.VolumeMiB == 0 {
				source = filepath.Join(source, archive)
			}
		}
		if err == nil {
			err = runner.validateTree(ctx, source, true)
		}
		if err == nil {
			err = context.Cause(ctx)
			if err == nil {
				err = renameManagedNoReplace(root, source, final)
			}
		}
		if err != nil && errors.Is(context.Cause(ctx), auth.ErrTaskCancelled) {
			runner.report(ctx, "归档任务已中断")
			return runner.log.String(), auth.ErrTaskCancelled
		}
		if err != nil {
			runner.report(ctx, "归档任务失败：%v", err)
			return runner.log.String(), err
		}
		runner.report(ctx, "已保存至 %q", "/"+filepath.ToSlash(final))
		return runner.log.String(), nil
	}
}
