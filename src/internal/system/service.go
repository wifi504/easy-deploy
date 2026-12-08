package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/internal/platform"
)

const unitPath = "/etc/systemd/system/easy-deploy.service"
const marker = "# Managed by easy-deploy\n"

func serviceUser() (*user.User, error) {
	if sudo := os.Getenv("SUDO_USER"); sudo != "" && sudo != "root" {
		return user.Lookup(sudo)
	}
	return user.Current()
}
func requireSystemd() error {
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return errors.New("未检测到 systemd")
	}
	u, err := user.Current()
	if err != nil {
		return err
	}
	if u.Uid != "0" {
		return errors.New("需要管理员权限，请使用 sudo 执行")
	}
	return nil
}
func ctl(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s: %s: %w", strings.Join(args, " "), out, err)
	}
	return nil
}
func quote(v string) string {
	return strconv.Quote(strings.ReplaceAll(v, "%", "%%"))
}
func Unit(exe string, u *user.User) string {
	return marker + fmt.Sprintf(`[Unit]
Description=Easy Deploy
After=network.target
StartLimitIntervalSec=60
StartLimitBurst=5

[Service]
Type=simple
User=%s
Group=%s
Environment=%s
WorkingDirectory=%s
ExecStart=%s start
Restart=always
RestartSec=3
KillMode=control-group
TimeoutStopSec=30

[Install]
WantedBy=multi-user.target
`, u.Username, u.Gid, quote("HOME="+u.HomeDir), strings.ReplaceAll(u.HomeDir, "%", "%%"), quote(exe))
}
func Install() error {
	if err := requireSystemd(); err != nil {
		return err
	}
	old, err := os.ReadFile(unitPath)
	if err == nil && !strings.HasPrefix(string(old), marker) {
		return errors.New("同名 unit 不属于 easy-deploy，拒绝覆盖")
	}
	u, err := serviceUser()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	if err = platform.AtomicWrite(unitPath, []byte(Unit(exe, u)), 0644); err != nil {
		return err
	}
	if err = ctl("daemon-reload"); err != nil {
		return err
	}
	if err = ctl("enable", "--now", "easy-deploy"); err != nil {
		return err
	}
	if err = waitReady(u.HomeDir, ""); err != nil {
		return err
	}
	fmt.Printf("服务已安装并启动\n用户: %s\n程序: %s\n数据: %s\n", u.Username, exe, filepath.Join(u.HomeDir, ".easy-deploy"))
	return nil
}
func Uninstall() error {
	if err := requireSystemd(); err != nil {
		return err
	}
	old, err := os.ReadFile(unitPath)
	if os.IsNotExist(err) {
		fmt.Println("服务未安装，程序和数据保留")
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(old), marker) {
		return errors.New("同名 unit 不属于 easy-deploy")
	}
	if err = ctl("disable", "--now", "easy-deploy"); err != nil {
		return err
	}
	if err = os.Remove(unitPath); err != nil {
		return err
	}
	if err = ctl("daemon-reload"); err != nil {
		return err
	}
	fmt.Println("管理服务已卸载；程序、数据和已有业务容器保留。")
	return nil
}
func waitReady(home, version string) error {
	for i := 0; i < 40; i++ {
		time.Sleep(500 * time.Millisecond)
		b, err := os.ReadFile(filepath.Join(home, ".easy-deploy", "runtime.json"))
		if err != nil {
			continue
		}
		var v struct {
			PID        int    `json:"pid"`
			Address    string `json:"address"`
			Version    string `json:"version"`
			InstanceID string `json:"instance_id"`
		}
		if json.Unmarshal(b, &v) != nil || version != "" && strings.TrimPrefix(v.Version, "v") != strings.TrimPrefix(version, "v") {
			continue
		}
		pidContext, cancelPID := context.WithTimeout(context.Background(), 2*time.Second)
		pidOutput, pidError := exec.CommandContext(pidContext, "systemctl", "show", "easy-deploy", "--property=MainPID", "--value").Output()
		cancelPID()
		mainPID, parseError := strconv.Atoi(strings.TrimSpace(string(pidOutput)))
		if pidError != nil || parseError != nil || mainPID <= 0 || mainPID != v.PID {
			continue
		}
		client := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
		address, err := localManagementAddress(v.Address)
		if err != nil {
			continue
		}
		resp, err := client.Get(address + "/api/v1/auth/status")
		if err == nil {
			var status struct {
				Version    string `json:"version"`
				InstanceID string `json:"instance_id"`
			}
			decodeErr := json.NewDecoder(resp.Body).Decode(&status)
			resp.Body.Close()
			if resp.StatusCode == 200 && decodeErr == nil && status.InstanceID == v.InstanceID && status.Version == v.Version {
				fmt.Println("访问地址:", v.Address)
				return nil
			}
		}
	}
	return errors.New("服务未就绪，请使用 journalctl -u easy-deploy 查看启动错误")
}
