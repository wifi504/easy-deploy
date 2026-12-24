package hostsettings

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func runBundledSMART(ctx context.Context, binary []byte, args ...string) (string, error) {
	if len(binary) == 0 {
		return "", errors.New("未内置 smartctl")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(filepath.Join(home, ".easy-deploy"), "smartctl-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	program := filepath.Join(dir, "smartctl")
	if err := os.WriteFile(program, binary, 0o500); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	output, err := cmd.Output()
	return string(output), err
}

type SmartReport struct {
	Passed       *bool    `json:"passed,omitempty"`
	Temperature  *int     `json:"temperature,omitempty"`
	PowerOnHours *uint64  `json:"powerOnHours,omitempty"`
	PowerCycles  *uint64  `json:"powerCycles,omitempty"`
	Wear         *uint64  `json:"wear,omitempty"`
	MediaErrors  *uint64  `json:"mediaErrors,omitempty"`
	Diagnostic   string   `json:"diagnostic,omitempty"`
	Output       []string `json:"output,omitempty"`
}

func (s *Settings) SMART(ctx context.Context, path, identity string) (SmartReport, error) {
	devices, err := s.blockDevices(ctx)
	if err != nil {
		return SmartReport{}, err
	}
	device, ok := findBlock(devices, path)
	if !ok || device.Kind != "disk" || device.Device != identity || !strings.HasPrefix(device.Path, "/dev/") {
		return SmartReport{}, errors.New("请选择当前存在的物理磁盘")
	}
	raw, runErr := s.run(ctx, "smartctl", "--json=o", "--xall", device.Path)
	var data struct {
		Health      struct{ Passed *bool } `json:"smart_status"`
		Temperature struct{ Current *int }
		PowerTime   struct{ Hours *uint64 } `json:"power_on_time"`
		PowerCycles *uint64                 `json:"power_cycle_count"`
		Smartctl    struct{ Output []string }
		NVME        struct {
			Wear   *uint64 `json:"percentage_used"`
			Errors *uint64 `json:"media_errors"`
		} `json:"nvme_smart_health_information_log"`
	}
	if json.Unmarshal([]byte(raw), &data) != nil {
		if runErr != nil && raw == "" {
			return SmartReport{Diagnostic: "无法获取 SMART 信息。虚拟磁盘通常不会向虚拟机提供底层磁盘的 SMART 数据。"}, nil
		}
		return SmartReport{Diagnostic: "设备没有返回可读取的 SMART 信息"}, nil
	}
	report := SmartReport{Passed: data.Health.Passed, Temperature: data.Temperature.Current, PowerOnHours: data.PowerTime.Hours, PowerCycles: data.PowerCycles, Wear: data.NVME.Wear, MediaErrors: data.NVME.Errors, Output: data.Smartctl.Output}
	if report.Passed == nil {
		report.Diagnostic = "无法获取 SMART 健康状态。虚拟磁盘通常不会向虚拟机提供底层磁盘的 SMART 数据。"
	}
	return report, nil
}
