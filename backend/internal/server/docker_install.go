package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/hostsettings"
)

var dockerPackages = []string{"docker-ce", "docker-ce-cli", "docker-buildx-plugin", "docker-compose-plugin"}

const dockerAPTSourceName = "easy-deploy-docker.sources"
const dockerAPTKeyPath = "/etc/apt/keyrings/easy-deploy-docker.asc"

func queueDockerPackage(c *gin.Context, store *auth.Store) {
	action := c.Param("action")
	title := map[string]string{"install": "安装 Docker", "uninstall": "卸载 Docker（保留数据）"}[action]
	if title == "" || c.ContentType() != "application/json" {
		c.Status(http.StatusBadRequest)
		return
	}
	user := c.MustGet("panelUser").(*auth.User)
	returnDockerTask(c, store, *user, "docker-package-"+action, title, "Docker")
}

func dockerDistribution() (family, distro, suite string, err error) {
	content, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "", "", "", err
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(content), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			values[key] = strings.Trim(value, "\"'")
		}
	}
	distro = values["ID"]
	suite = values["VERSION_CODENAME"]
	switch distro {
	case "ubuntu":
		if value := values["UBUNTU_CODENAME"]; value != "" {
			suite = value
		}
		fallthrough
	case "debian":
		if !composeProjectName.MatchString(suite) {
			return "", "", "", errors.New("无法识别发行版的软件源代号")
		}
		return "apt", distro, suite, nil
	case "fedora", "centos", "rhel":
		return "rpm", distro, "", nil
	case "rocky", "almalinux", "ol":
		return "rpm", "rhel", "", nil
	default:
		return "", "", "", errors.New("当前发行版不在 Docker 安装与卸载支持范围内")
	}
}

func runDockerPackage(ctx context.Context, action string) (string, error) {
	family, distro, suite, err := dockerDistribution()
	if err != nil {
		return err.Error(), err
	}
	var output strings.Builder
	run := func(name string, args ...string) error {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		buffer := &dockerOutput{ctx: ctx}
		cmd.Stdout, cmd.Stderr = buffer, buffer
		err := cmd.Run()
		output.Write(buffer.data)
		return err
	}
	if action == "install" {
		if _, err := exec.LookPath("docker"); err == nil {
			return "已存在 Docker 安装，请维护现有软件源", errors.New("Docker 已安装")
		}
		source := "https://download.docker.com/linux/" + distro
		sourceExists := false
		for _, repo := range hostsettings.New().Packages(ctx).Repositories {
			address := strings.TrimRight(repo.URL, "/")
			if family == "apt" && repo.Name == dockerAPTSourceName {
				continue
			}
			if address == source || (family == "rpm" && strings.HasPrefix(address, source+"/")) {
				sourceExists = true
				break
			}
		}
		if family == "apt" {
			sourcePath := filepath.Join("/etc/apt/sources.list.d", dockerAPTSourceName)
			repo := fmt.Sprintf("Types: deb\nURIs: %s\nSuites: %s\nComponents: stable\nSigned-By: %s\n", source, suite, dockerAPTKeyPath)
			if sourceExists {
				disabled, err := disableDuplicateDockerAPTSource(sourcePath, repo)
				if err != nil {
					return err.Error(), err
				}
				if disabled {
					output.WriteString("已停用旧版 Easy Deploy 创建的重复 Docker 软件源，保留主机原有配置。\n")
				}
			}
			if !sourceExists {
				const keyPath = dockerAPTKeyPath
				if err := os.MkdirAll(filepath.Dir(keyPath), 0755); err != nil {
					return "无法建立 APT 密钥目录", err
				}
				if err := fetchDockerRepoFile(ctx, source+"/gpg", keyPath); err != nil {
					return "无法读取官方 Docker 签名密钥", err
				}
				if err := writeDockerSource(sourcePath, []byte(repo)); err != nil {
					return "无法设置 Docker APT 软件源", err
				}
			}
			if err := run("apt-get", "-o", "APT::Update::Error-Mode=any", "update"); err != nil {
				return output.String(), err
			}
			packages, err := officialAPTPackages(ctx, source, suite, append([]string{"containerd.io"}, dockerPackages...))
			if err != nil {
				return output.String() + "\n" + err.Error(), err
			}
			err = run("apt-get", append([]string{"install", "-y", "--no-remove"}, packages...)...)
			if err != nil {
				return output.String(), err
			}
		} else {
			if !sourceExists {
				if err := fetchDockerRepoFile(ctx, source+"/docker-ce.repo", "/etc/yum.repos.d/easy-deploy-docker.repo"); err != nil {
					return "无法设置 Docker RPM 软件源", err
				}
			}
			err = run("dnf", append([]string{"install", "-y", "containerd.io"}, dockerPackages...)...)
		}
		if err == nil {
			err = run("systemctl", "start", "docker.service")
		}
		return output.String(), err
	}
	if action != "uninstall" {
		return "不支持的 Docker 软件包操作", errors.New("不支持的 Docker 软件包操作")
	}
	// Keep containerd and do not purge settings or remove dependency packages.
	if family == "apt" {
		packages := installedDockerPackages(ctx, "dpkg-query", append(append([]string{}, dockerPackages...), "docker.io", "docker-compose-v2"))
		if len(packages) != 0 {
			err = run("apt-get", append([]string{"remove", "-y"}, packages...)...)
		}
	} else {
		packages := installedDockerPackages(ctx, "rpm", append(append([]string{}, dockerPackages...), "moby-engine", "docker-cli", "docker-compose"))
		if len(packages) != 0 {
			err = run("dnf", append([]string{"remove", "-y", "--setopt=clean_requirements_on_remove=False"}, packages...)...)
		}
	}
	if output.Len() == 0 {
		output.WriteString("没有找到可由当前软件包管理器卸载的 Docker 软件包")
		if _, lookupErr := exec.LookPath("docker"); lookupErr == nil {
			err = errors.New("当前 Docker 并非受支持的软件包安装")
		}
	}
	return output.String(), err
}

func disableDuplicateDockerAPTSource(path, generated string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return false, fmt.Errorf("无法安全核对重复的 Docker APT 源 %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(strings.ReplaceAll(string(raw), "\r\n", "\n")) != strings.TrimSpace(generated) {
		return false, fmt.Errorf("发现重复的 Docker APT 源，但 %s 已被修改，请检查两份源的 Signed-By 配置", path)
	}
	backup := path + ".disabled"
	if err := os.Link(path, backup); err != nil {
		return false, fmt.Errorf("无法备份重复的 Docker APT 源：%w", err)
	}
	if err := os.Remove(path); err != nil {
		_ = os.Remove(backup)
		return false, fmt.Errorf("无法停用重复的 Docker APT 源：%w", err)
	}
	return true, nil
}

func officialAPTPackages(ctx context.Context, source, suite string, packages []string) ([]string, error) {
	output, err := exec.CommandContext(ctx, "apt-cache", append([]string{"madison"}, packages...)...).Output()
	if err != nil {
		return nil, errors.New("无法读取官方 Docker APT 软件包版本")
	}
	versions := make(map[string]string)
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Split(line, "|")
		if len(fields) != 3 {
			continue
		}
		repo := strings.Fields(fields[2])
		if len(repo) < 2 || strings.TrimRight(repo[0], "/") != source || repo[1] != suite+"/stable" {
			continue
		}
		name, version := strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1])
		if versions[name] == "" && version != "" {
			versions[name] = version
		}
	}
	pinned := make([]string, 0, len(packages))
	for _, name := range packages {
		if versions[name] == "" {
			return nil, fmt.Errorf("官方 Docker 软件源中找不到 %s", name)
		}
		pinned = append(pinned, name+"="+versions[name])
	}
	return pinned, nil
}

func installedDockerPackages(ctx context.Context, tool string, packages []string) []string {
	var installed []string
	for _, name := range packages {
		if tool == "dpkg-query" {
			out, err := exec.CommandContext(ctx, tool, "-W", "-f=${db:Status-Status}", name).Output()
			if err == nil && string(out) == "installed" {
				installed = append(installed, name)
			}
		} else if exec.CommandContext(ctx, tool, "-q", name).Run() == nil {
			installed = append(installed, name)
		}
	}
	return installed
}

func fetchDockerRepoFile(ctx context.Context, url, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Docker 软件源请求状态：%d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 256*1024+1))
	if err != nil {
		return err
	}
	if len(raw) == 0 || len(raw) > 256*1024 {
		return errors.New("Docker 软件源文件大小无效")
	}
	return writeDockerSource(path, raw)
}

func writeDockerSource(path string, content []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".easy-deploy-docker-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(content)
	if err := errors.Join(writeErr, file.Chmod(0644), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
