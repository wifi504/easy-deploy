package system

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/wifi504/easy-deploy/internal/platform"
)

func Update(current string) error {
	if err := requireSystemd(); err != nil {
		return err
	}
	u, err := serviceUser()
	if err != nil {
		return err
	}
	dir := filepath.Join(u.HomeDir, ".easy-deploy")
	lock := flock.New(filepath.Join(dir, "update.lock"))
	ok, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("已有更新正在执行")
	}
	defer lock.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	client := &http.Client{Timeout: 60 * time.Second}
	get := func(url string) ([]byte, error) {
		req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
		if e != nil {
			return nil, e
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		resp, e := client.Do(req)
		if e != nil {
			return nil, e
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("更新下载 HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	}
	b, err := get("https://api.github.com/repos/wifi504/easy-deploy/releases?per_page=30")
	if err != nil {
		return err
	}
	var releases []struct {
		Tag    string `json:"tag_name"`
		Name   string `json:"name"`
		Draft  bool   `json:"draft"`
		Pre    bool   `json:"prerelease"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err = json.Unmarshal(b, &releases); err != nil {
		return err
	}
	name := "easy-deploy_" + runtime.GOOS + "_" + runtime.GOARCH
	var target, asset, checks, compatibility string
	var selectedVersion [4]int
	for _, r := range releases {
		versionTag := r.Tag
		if r.Tag == "beta" {
			versionTag = r.Name
		}
		candidateVersion, validBeta := betaVersion(versionTag)
		if r.Draft || !r.Pre || !validBeta {
			continue
		}
		var candidateAsset, candidateChecks, candidateCompatibility string
		for _, a := range r.Assets {
			if a.Name == name {
				candidateAsset = a.URL
			}
			if a.Name == "checksums.txt" {
				candidateChecks = a.URL
			}
			if a.Name == "compatibility.json" {
				candidateCompatibility = a.URL
			}
		}
		if candidateAsset != "" && candidateChecks != "" && candidateCompatibility != "" && (target == "" || newerBetaVersion(candidateVersion, selectedVersion)) {
			target = versionTag
			asset, checks, compatibility = candidateAsset, candidateChecks, candidateCompatibility
			selectedVersion = candidateVersion
		}
	}
	if target == "" {
		return errors.New("未找到匹配 Linux 架构的 beta Release")
	}
	installedVersion, installedBeta := betaVersion(current)
	if installedBeta && !newerBetaVersion(selectedVersion, installedVersion) {
		fmt.Println("已是最新版本:", target)
		return nil
	}
	compatibilityData, err := get(compatibility)
	if err != nil {
		return err
	}
	if err = validateCompatibility(compatibilityData); err != nil {
		return err
	}
	binary, err := get(asset)
	if err != nil {
		return err
	}
	sums, err := get(checks)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(binary)
	expected := ""
	for _, line := range strings.Split(string(sums), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			expected = fields[0]
		}
	}
	if expected == "" || expected != hex.EncodeToString(sum[:]) {
		return errors.New("更新校验和不匹配")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	unit, err := os.ReadFile(unitPath)
	if err != nil || !strings.HasPrefix(string(unit), marker) || !strings.Contains(string(unit), quote(exe)+" start") {
		return errors.New("更新必须针对已安装且路径匹配的 easy-deploy 服务")
	}
	temp := exe + ".new"
	if err = platform.AtomicWrite(temp, binary, 0755); err != nil {
		return err
	}
	defer os.Remove(temp)
	out, err := exec.CommandContext(ctx, temp, "version").Output()
	if err != nil || strings.TrimPrefix(strings.TrimSpace(string(out)), "v") != strings.TrimPrefix(target, "v") {
		return errors.New("候选程序版本自检失败")
	}
	out, err = exec.CommandContext(ctx, temp, "compatibility").Output()
	if err != nil {
		return fmt.Errorf("候选程序兼容性自检失败: %w", err)
	}
	if err = validateCompatibility(out); err != nil {
		return err
	}
	// Stop accepting work through an authenticated local control channel before restart.
	control, err := os.ReadFile(filepath.Join(dir, "update-token"))
	if err != nil {
		return errors.New("服务端更新控制通道不可用")
	}
	runtimeData, err := os.ReadFile(filepath.Join(dir, "runtime.json"))
	if err != nil {
		return err
	}
	var state struct{ Address string }
	if json.Unmarshal(runtimeData, &state) != nil {
		return errors.New("运行信息无效")
	}
	state.Address, err = localManagementAddress(state.Address)
	if err != nil {
		return err
	}
	controlClient := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer controlClient.CloseIdleConnections()
	// Register cleanup before preparation: a busy server is paused while its
	// in-flight deployment finishes, even when the updater later times out.
	defer func() {
		resumeContext, cancelResume := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelResume()
		_, _, _ = updateCommand(resumeContext, controlClient, state.Address, string(control), "resume")
	}()
	if err := prepareUpdate(ctx, controlClient, state.Address, string(control)); err != nil {
		return err
	}
	backup := exe + ".previous"
	old, err := os.ReadFile(exe)
	if err != nil {
		return err
	}
	if err = platform.AtomicWrite(backup, old, 0755); err != nil {
		return err
	}
	if err = platform.AtomicWrite(exe, binary, 0755); err != nil {
		return err
	}
	if err = ctl("restart", "easy-deploy"); err == nil {
		err = waitReady(u.HomeDir, target)
	}
	if err != nil {
		_ = ctl("stop", "easy-deploy")
		_ = platform.AtomicWrite(exe, old, 0755)
		_ = ctl("start", "easy-deploy")
		return fmt.Errorf("新版未就绪，已尝试恢复旧程序；数据库备份保留，请核对: %w", err)
	}
	fmt.Println("更新完成:", target, "")
	return nil
}
