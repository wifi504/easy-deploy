package server

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

const composeFileLimit = 512 * 1024

var composeProjectName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

func composeDirectory() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".easy-deploy", "compose"), nil
}

func composeManagedRoot() (*os.Root, error) {
	dir, err := composeDirectory()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

func registerDockerCompose(group *gin.RouterGroup, store *auth.Store) {
	group.POST("/compose/projects/:name/import", func(c *gin.Context) {
		queueComposeImport(c, store)
	})
	group.GET("/compose/projects", func(c *gin.Context) {
		root, err := composeManagedRoot()
		if err != nil {
			authError(c, err)
			return
		}
		defer root.Close()
		entries, err := fs.ReadDir(root.FS(), ".")
		if err != nil {
			authError(c, err)
			return
		}
		result := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() && composeProjectName.MatchString(entry.Name()) {
				result = append(result, entry.Name())
			}
		}
		c.JSON(http.StatusOK, result)
	})
	group.GET("/compose/projects/:name/:file", func(c *gin.Context) {
		project, file := c.Param("name"), c.Param("file")
		if !validComposeFile(project, file) {
			c.Status(http.StatusBadRequest)
			return
		}
		root, err := composeManagedRoot()
		if err != nil {
			authError(c, err)
			return
		}
		defer root.Close()
		path := filepath.Join(project, file)
		parent, err := root.Lstat(project)
		if err != nil || !parent.IsDir() {
			c.Status(http.StatusNotFound)
			return
		}
		info, err := root.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			c.JSON(http.StatusOK, gin.H{"content": ""})
			return
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > composeFileLimit {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "无法读取编排配置"})
			return
		}
		source, err := root.Open(path)
		if err != nil {
			authError(c, err)
			return
		}
		defer source.Close()
		content, err := io.ReadAll(io.LimitReader(source, composeFileLimit+1))
		if err != nil || len(content) > composeFileLimit {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "无法读取编排配置"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"content": string(content)})
	})
	group.PUT("/compose/projects/:name/:file", func(c *gin.Context) {
		project, file := c.Param("name"), c.Param("file")
		var input struct {
			Content string `json:"content"`
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 6*composeFileLimit+1024)
		if !validComposeFile(project, file) || c.ContentType() != "application/json" || c.ShouldBindJSON(&input) != nil || len(input.Content) > composeFileLimit {
			c.JSON(http.StatusBadRequest, gin.H{"error": "编排名称、文件类型或内容无效"})
			return
		}
		audit, ok := beginHostAudit(c, store, auth.AuditDocker, project, "docker-compose-save", "保存编排文件 "+file)
		if !ok {
			return
		}
		defer audit()
		if err := saveComposeFile(project, file, input.Content); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "无法保存编排配置"})
			return
		}
		c.Status(http.StatusNoContent)
	})
	group.POST("/compose/projects/:name/tasks/:action", func(c *gin.Context) {
		project, action := c.Param("name"), c.Param("action")
		if !composeProjectName.MatchString(project) || (action != "up" && action != "stop" && action != "down") || c.ContentType() != "application/json" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "编排项目或操作无效"})
			return
		}
		actor := c.MustGet("panelUser").(*auth.User)
		title := map[string]string{"up": "部署编排", "stop": "停止编排", "down": "移除编排容器"}[action]
		returnDockerTask(c, store, *actor, "docker-compose-"+action, title+" "+project, project)
	})
}

func validComposeFile(project, file string) bool {
	return composeProjectName.MatchString(project) && (file == "compose.yaml" || file == ".env")
}

func saveComposeFile(project, file, content string) error {
	dockerComposeLock.Lock()
	defer dockerComposeLock.Unlock()
	root, err := composeManagedRoot()
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.Mkdir(project, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := root.Lstat(project)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("项目路径不是目录")
	}
	projectRoot, err := root.OpenRoot(project)
	if err != nil {
		return err
	}
	defer projectRoot.Close()
	if file == "compose.yaml" {
		if current, err := projectRoot.ReadFile(file); err == nil {
			if source := importedComposeSource(current); source != "" {
				if strings.HasPrefix(content, composeImportHeader) {
					_, content, _ = strings.Cut(content, "\n")
				}
				content = composeImportHeader + strconv.Quote(source) + "\n" + content
			} else if strings.HasPrefix(content, composeImportHeader) {
				return errors.New("项目来源由接管操作设置")
			}
		} else if strings.HasPrefix(content, composeImportHeader) {
			return errors.New("项目来源由接管操作设置")
		}
	}
	temp, err := os.CreateTemp(projectRoot.Name(), ".compose-*")
	if err != nil {
		return err
	}
	name := filepath.Base(temp.Name())
	defer projectRoot.Remove(name)
	_, writeErr := temp.WriteString(content)
	closeErr := temp.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	return projectRoot.Rename(name, file)
}

func composeTask(ctx context.Context, project, action string) (string, error) {
	dockerComposeLock.Lock()
	defer dockerComposeLock.Unlock()
	root, err := composeManagedRoot()
	if err != nil {
		return "无法打开编排目录", err
	}
	defer root.Close()
	if !composeProjectName.MatchString(project) {
		return "编排名称无效", errors.New("编排名称无效")
	}
	path := filepath.Join(project, "compose.yaml")
	parent, err := root.Lstat(project)
	if err != nil || !parent.IsDir() {
		return "找不到已托管的项目目录", errors.New("找不到已托管的项目目录")
	}
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "找不到已托管的 compose.yaml", errors.New("找不到已托管的 compose.yaml")
	}
	dir := filepath.Join(root.Name(), project)
	yaml := filepath.Join(dir, "compose.yaml")
	raw, err := root.ReadFile(path)
	if err != nil {
		return "无法读取托管的 Compose YAML", err
	}
	source := importedComposeSource(raw)
	active, err := readRunningComposeProjects(ctx)
	if err != nil {
		return "无法核对正在使用的 Compose 项目名称", err
	}
	for _, existing := range active {
		config := filepath.Clean(strings.TrimSpace(existing.ConfigFiles))
		if existing.Name == project && config != yaml && config != source {
			return "有同名外部编排，请先接管该项目", errors.New("有同名外部编排")
		}
	}
	workingDir := dir
	if source != "" {
		workingDir = filepath.Dir(source)
	}
	args := []string{"compose", "--project-directory", workingDir, "-f", yaml, "-p", project}
	if info, err := root.Lstat(filepath.Join(project, ".env")); err == nil && info.Mode().IsRegular() {
		args = append(args, "--env-file", filepath.Join(dir, ".env"))
	}
	args = append(args, action)
	if action == "up" {
		args = append(args, "-d")
	}
	cmd := localDocker(ctx, args...)
	cmd.Dir = workingDir
	buffer := &dockerOutput{ctx: ctx}
	cmd.Stdout, cmd.Stderr = buffer, buffer
	err = cmd.Run()
	return string(buffer.data), err
}

func importedComposeSource(raw []byte) string {
	line, _, _ := strings.Cut(string(raw), "\n")
	value, ok := strings.CutPrefix(line, composeImportHeader)
	if !ok {
		return ""
	}
	path, err := strconv.Unquote(value)
	if err != nil || !filepath.IsAbs(path) {
		return ""
	}
	return path
}
