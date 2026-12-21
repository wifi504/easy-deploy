package firewall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const nativeUnit = "/etc/systemd/system/easy-deploy-firewall.service"

func (m *Manager) installNativeBoot(ctx context.Context) error {
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	home := filepath.Dir(m.dir)
	if strings.ContainsAny(binary+home, "%$\r\n") {
		return errors.New("无法生成防火墙启动服务的可执行路径")
	}
	data := []byte(fmt.Sprintf(`[Unit]
Description=Easy Deploy firewall
DefaultDependencies=no
After=local-fs.target
Before=network-pre.target shutdown.target
Wants=network-pre.target
Conflicts=shutdown.target

[Service]
Type=oneshot
Environment=%s
ExecStart=%s firewall-restore
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
`, strconv.Quote("HOME="+home), strconv.Quote(binary)))
	info, err := os.Lstat(nativeUnit)
	switch {
	case errors.Is(err, os.ErrNotExist):
		file, err := os.OpenFile(nativeUnit, os.O_EXCL|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		_, err = file.Write(data)
		if err := errors.Join(err, file.Close()); err != nil {
			_ = os.Remove(nativeUnit)
			return err
		}
	case err != nil || !info.Mode().IsRegular():
		return errors.New("无法确认防火墙启动服务文件归属")
	default:
		if existing, err := os.ReadFile(nativeUnit); err != nil || !bytes.Equal(existing, data) {
			return errors.New("防火墙启动服务文件已被修改")
		}
	}
	if _, err := m.run(ctx, "systemctl", "daemon-reload"); err != nil {
		return err
	}
	_, err = m.run(ctx, "systemctl", "enable", "easy-deploy-firewall.service")
	return err
}

func (m *Manager) saveProfile(ctx context.Context, profile NativeProfile) error {
	if err := m.installNativeBoot(ctx); err != nil {
		return err
	}
	return writeJSON(m.dir, m.profileFile(), profile)
}

func (m *Manager) RestoreProfile(ctx context.Context) error {
	unlock, err := lockTrial(ctx, m.file()+".lock")
	if err != nil {
		return err
	}
	defer unlock()
	profile, err := m.Profile()
	if err != nil || profile == nil || !profile.Enabled {
		return err
	}
	fields := profile.fields()
	var missing []string
	for _, field := range fields {
		current, err := m.observeNative(ctx, field)
		if err != nil {
			return err
		}
		if current == profile.marker() {
			continue
		}
		if current != "" {
			return errors.New("内核规则与已确认的防火墙配置冲突")
		}
		missing = append(missing, field)
	}
	for i, field := range missing {
		if err := m.applyNative(ctx, field, "", *profile); err != nil {
			fallback, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			disabled := *profile
			disabled.Enabled = false
			for _, applied := range slices.Backward(missing[:i]) {
				err = errors.Join(err, m.applyNative(fallback, applied, profile.marker(), disabled))
			}
			return err
		}
	}
	return nil
}

func profilesEqual(a, b *NativeProfile) bool {
	if a == nil || b == nil {
		return a == b
	}
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return bytes.Equal(left, right)
}
