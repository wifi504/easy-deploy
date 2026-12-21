package firewall

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/wifi504/easy-deploy/backend/internal/management"
)

func (m *Manager) RequiredPorts(ctx context.Context) ([]int, error) {
	ports := []int{}
	if m.panelPort > 0 {
		ports = append(ports, m.panelPort)
	}
	ssh, err := management.InspectSSH(ctx)
	if err != nil {
		return nil, err
	}
	if ssh.Available && (ssh.ServiceState == "active" || ssh.SocketState == "active") && len(ssh.Ports) == 0 {
		return nil, errors.New("无法识别正在运行的 SSH 端口")
	}
	for _, value := range ssh.Ports {
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return nil, errors.New("无法识别 SSH 端口")
		}
		if !slices.Contains(ports, port) {
			ports = append(ports, port)
		}
	}
	return ports, nil
}

func (m *Manager) validateInitializationPorts(ctx context.Context, ports []int) error {
	if len(ports) < 1 || len(ports) > 8 {
		return errors.New("请填写面板和 SSH 的 TCP 端口")
	}
	for _, port := range ports {
		if port < 1 || port > 65535 {
			return errors.New("端口号必须在 1–65535 之间")
		}
	}
	required, err := m.RequiredPorts(ctx)
	if err != nil {
		return err
	}
	for _, port := range required {
		if !slices.Contains(ports, port) {
			return fmt.Errorf("必须保留管理端口 %d", port)
		}
	}
	return nil
}
