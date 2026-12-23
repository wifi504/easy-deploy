package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const composeImportHeader = "# easy-deploy compose source "

var dockerComposeLock sync.Mutex

type dockerComposeProject struct{ Name, ConfigFiles string }

func readRunningComposeProjects(ctx context.Context) ([]dockerComposeProject, error) {
	current, err := localDocker(ctx, "compose", "ls", "--all", "--format", "json").Output()
	if err != nil {
		return nil, err
	}
	var projects []dockerComposeProject
	err = json.Unmarshal(current, &projects)
	return projects, err
}

func queueComposeImport(c *gin.Context, store *auth.Store) {
	name := c.Param("name")
	if c.ContentType() != "application/json" || !composeProjectName.MatchString(name) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "编排项目名称无效"})
		return
	}
	user := c.MustGet("panelUser").(*auth.User)
	returnDockerTask(c, store, *user, "docker-compose-import", "接管编排 "+name, name)
}

func importCompose(ctx context.Context, name string) (string, error) {
	dockerComposeLock.Lock()
	defer dockerComposeLock.Unlock()
	var source string
	projects, err := readRunningComposeProjects(ctx)
	if err != nil {
		return "无法读取 Docker Compose 项目", err
	}
	for _, project := range projects {
		if project.Name == name {
			source = strings.TrimSpace(project.ConfigFiles)
			break
		}
	}
	if !composeProjectName.MatchString(name) || !filepath.IsAbs(source) || strings.Contains(source, ",") {
		return "只能接管使用一个本地 YAML 文件的编排项目", errors.New("不支持此编排项目的配置文件布局")
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return "无法解析编排文件路径", err
	}
	sourceDir := filepath.Dir(source)
	parent, err := composeDirectory()
	if err != nil {
		return "无法打开托管目录", err
	}
	if strings.HasPrefix(source, parent+string(filepath.Separator)) {
		return "该编排已在托管目录中", errors.New("编排已在托管目录中")
	}
	config, err := readImportFile(source)
	if err != nil {
		return "无法读取原编排 YAML", err
	}
	envFile := filepath.Join(sourceDir, ".env")
	env, err := readImportFile(envFile)
	hasEnv := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "无法读取原编排环境文件", err
	}
	if hasEnv {
		for _, project := range projects {
			if project.Name == name {
				continue
			}
			for _, config := range strings.Split(project.ConfigFiles, ",") {
				if filepath.Dir(strings.TrimSpace(config)) == sourceDir {
					return "其他编排可能共用原 .env，接管已停止", errors.New("原环境文件可能由多个项目共享")
				}
			}
		}
	}
	// Compose records custom --env-file values on containers. Leaving unknown
	// environment files behind could silently change variable interpolation.
	envLabels, err := localDocker(ctx, "container", "ls", "--all", "--filter",
		"label=com.docker.compose.project="+name, "--format", `{{.Label "com.docker.compose.project.environment_file"}}`).Output()
	if err != nil {
		return "无法核对编排环境文件", err
	}
	for _, label := range strings.FieldsFunc(strings.TrimSpace(string(envLabels)), func(r rune) bool { return r == '\r' || r == '\n' }) {
		if label != "" && filepath.Clean(label) != envFile {
			return "该项目使用了自定义环境文件，请先整理成项目目录中的 .env", errors.New("不支持此编排项目的环境文件布局")
		}
	}
	before, err := effectiveCompose(ctx, name, source, sourceDir, envFile, hasEnv)
	if err != nil {
		return "无法解析原编排配置，请检查 YAML 和环境变量", err
	}
	root, err := composeManagedRoot()
	if err != nil {
		return "无法打开托管目录", err
	}
	defer root.Close()
	if err := root.Mkdir(name, 0700); err != nil {
		return "托管目录已存在或无法创建", err
	}
	committed := false
	defer func() {
		if !committed {
			_ = root.RemoveAll(name)
		}
	}()
	targetDir := filepath.Join(root.Name(), name)
	targetYaml := filepath.Join(targetDir, "compose.yaml")
	targetEnv := filepath.Join(targetDir, ".env")
	header := composeImportHeader + strconv.Quote(source) + "\n"
	if len(header)+len(config) > composeFileLimit {
		return "编排文件超过可托管大小", errors.New("编排文件过大")
	}
	if err := root.WriteFile(filepath.Join(name, "compose.yaml"), append([]byte(header), config...), 0600); err != nil {
		return "无法迁入 Compose YAML", err
	}
	if err := root.WriteFile(filepath.Join(name, ".env"), env, 0600); err != nil {
		return "无法迁入 Compose 环境文件", err
	}
	after, err := effectiveCompose(ctx, name, targetYaml, sourceDir, targetEnv, true)
	if err != nil || !bytes.Equal(before, after) {
		return "迁移会改变 Compose 的实际配置，原文件已保留", errors.New("迁移前后的 Compose 配置不一致")
	}
	if latest, err := readImportFile(source); err != nil || !bytes.Equal(config, latest) {
		return "原编排 YAML 已变更，请重试", errors.New("原编排文件已变更")
	}
	if latest, err := readImportFile(envFile); (hasEnv && (err != nil || !bytes.Equal(env, latest))) ||
		(!hasEnv && !errors.Is(err, os.ErrNotExist)) {
		return "原 .env 已变更，请重试", errors.New("原环境文件已变更")
	}
	backup, err := os.MkdirTemp(sourceDir, ".easy-deploy-import-*")
	if err != nil {
		return "无法移动原编排文件", err
	}
	defer os.Remove(backup)
	original := filepath.Join(backup, "compose.yaml")
	if err := os.Rename(source, original); err != nil {
		return "无法移动原 YAML", err
	}
	if hasEnv {
		if err := os.Rename(envFile, filepath.Join(backup, ".env")); err != nil {
			if restoreErr := os.Rename(original, source); restoreErr != nil {
				committed = true
				return fmt.Sprintf("环境文件迁移失败，请检查原目录 %s 和托管目录", backup), auth.ErrTaskNeedsReview
			}
			return "无法移动原环境文件，YAML 已恢复", err
		}
	}
	committed = true
	if err := os.RemoveAll(backup); err != nil {
		return fmt.Sprintf("编排已迁入，原配置临时目录需要复核：%s", backup), auth.ErrTaskNeedsReview
	}
	return "编排 YAML 和环境文件已迁入，原项目工作目录及应用数据路径已保留", nil
}

func readImportFile(path string) ([]byte, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if resolved != path || !info.Mode().IsRegular() || info.Size() > composeFileLimit {
		return nil, errors.New("编排配置不是受支持的本地文件")
	}
	return os.ReadFile(path)
}

func effectiveCompose(ctx context.Context, name, yaml, dir, env string, useEnv bool) ([]byte, error) {
	args := []string{"compose", "--project-directory", dir, "-f", yaml, "-p", name}
	if useEnv {
		args = append(args, "--env-file", env)
	}
	cmd := localDocker(ctx, append(args, "config", "--format", "json")...)
	cmd.Dir = dir
	return cmd.Output()
}
