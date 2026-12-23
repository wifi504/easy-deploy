package server

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type dockerContainerOptions struct {
	Pull              bool     `json:"pull"`
	AutoRemove        bool     `json:"autoRemove"`
	PublishAll        bool     `json:"publishAll"`
	Network           string   `json:"network"`
	Hostname          string   `json:"hostname"`
	Domain            string   `json:"domain"`
	MAC               string   `json:"mac"`
	IPv4              string   `json:"ipv4"`
	IPv6              string   `json:"ipv6"`
	DNS               []string `json:"dns"`
	Hosts             []string `json:"hosts"`
	Mounts            []string `json:"mounts"`
	Entrypoint        string   `json:"entrypoint"`
	Workdir           string   `json:"workdir"`
	User              string   `json:"user"`
	Command           []string `json:"command"`
	TTY               bool     `json:"tty"`
	Interactive       bool     `json:"interactive"`
	Env               []string `json:"env"`
	Labels            []string `json:"labels"`
	CPUs              *float64 `json:"cpus"`
	CPUShares         *int64   `json:"cpuShares"`
	Memory            *float64 `json:"memory"`
	Restart           string   `json:"restart"`
	CPUPeriod         *int64   `json:"cpuPeriod"`
	CPUQuota          *int64   `json:"cpuQuota"`
	CPURTPeriod       *int64   `json:"cpuRTPeriod"`
	CPURTRuntime      *int64   `json:"cpuRTRuntime"`
	CPUSet            *string  `json:"cpuSet"`
	NUMASet           *string  `json:"numaSet"`
	BlockIO           *int64   `json:"blockIO"`
	MemoryReservation *float64 `json:"memoryReservation"`
	MemorySwap        *float64 `json:"memorySwap"`
	PIDs              *int64   `json:"pids"`
}

var dockerRestartPolicy = regexp.MustCompile(`^(no|always|unless-stopped|on-failure(:[1-9][0-9]{0,8})?)$`)

type dockerHostCapacity struct {
	CPUs   int64 `json:"cpus"`
	Memory int64 `json:"memory"`
}

func readDockerHostCapacity(ctx context.Context) (dockerHostCapacity, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	raw, err := localDocker(ctx, "info", "--format", "{{json .}}").Output()
	var info struct{ NCPU, MemTotal int64 }
	if err != nil || json.Unmarshal(raw, &info) != nil || info.NCPU <= 0 || info.MemTotal <= 0 {
		return dockerHostCapacity{}, fmt.Errorf("无法读取 Docker 宿主机资源容量")
	}
	return dockerHostCapacity{CPUs: info.NCPU, Memory: info.MemTotal}, nil
}

func (input dockerContainerOptions) checkHostCapacity(c *gin.Context) bool {
	if input.CPUs == nil && input.Memory == nil {
		return true
	}
	capacity, err := readDockerHostCapacity(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
		return false
	}
	if input.CPUs != nil && *input.CPUs > float64(capacity.CPUs) {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("CPU 核数不能超过宿主机的 %d 核", capacity.CPUs)})
		return false
	}
	if input.Memory != nil && *input.Memory > float64(capacity.Memory)/(1<<20) {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("内存限制不能超过宿主机总内存（%.2f MiB）", float64(capacity.Memory)/(1<<20))})
		return false
	}
	return true
}

var dockerPortParts = regexp.MustCompile(`^(?:(?:(\[[0-9a-fA-F:.]+\]|[0-9.]+):)?([0-9]{1,5}(?:-[0-9]{1,5})?)?:)?([0-9]{1,5}(?:-[0-9]{1,5})?)(?:/(tcp|udp|sctp))?$`)

func validDockerPortRange(value string, minimum int) bool {
	start, end, ranged := strings.Cut(value, "-")
	first, _ := strconv.Atoi(start)
	if first < minimum || first > 65535 {
		return false
	}
	if !ranged {
		return true
	}
	last, _ := strconv.Atoi(end)
	return first > 0 && last >= first && last <= 65535
}

func (input dockerContainerOptions) resourceArgs() ([]string, error) {
	var args []string
	if input.CPUs != nil && (input.CPUPeriod != nil || input.CPUQuota != nil) {
		return nil, fmt.Errorf("CPU 核数不能与 CFS 周期或配额同时设置")
	}
	for _, setting := range []struct {
		flag  string
		value *int64
	}{
		{"cpu-period", input.CPUPeriod}, {"cpu-quota", input.CPUQuota},
		{"cpu-rt-period", input.CPURTPeriod}, {"cpu-rt-runtime", input.CPURTRuntime},
		{"blkio-weight", input.BlockIO}, {"pids-limit", input.PIDs},
	} {
		if setting.value != nil {
			args = append(args, "--"+setting.flag+"="+strconv.FormatInt(*setting.value, 10))
		}
	}
	for _, setting := range []struct {
		flag  string
		value *string
	}{{"cpuset-cpus", input.CPUSet}, {"cpuset-mems", input.NUMASet}} {
		if setting.value != nil {
			args = append(args, "--"+setting.flag+"="+*setting.value)
		}
	}
	for _, setting := range []struct {
		flag  string
		value *float64
	}{{"memory-reservation", input.MemoryReservation}, {"memory-swap", input.MemorySwap}} {
		if setting.value == nil {
			continue
		}
		value := *setting.value
		if value == -1 && setting.flag == "memory-swap" {
			args = append(args, "--memory-swap=-1")
			continue
		}
		if value < 0 || value >= float64(math.MaxInt64)/(1<<20) {
			return nil, fmt.Errorf("内存预留或交换空间限制无效")
		}
		args = append(args, "--"+setting.flag+"="+strconv.FormatInt(int64(value*(1<<20)), 10))
	}
	if input.CPUs != nil {
		if *input.CPUs < 0.01 || *input.CPUs >= float64(math.MaxInt64)/1e9 {
			return nil, fmt.Errorf("CPU 核数无效，最小为 0.01 核")
		}
		args = append(args, "--cpus="+strconv.FormatFloat(*input.CPUs, 'f', -1, 64))
	}
	if input.CPUShares != nil {
		if *input.CPUShares < 2 || *input.CPUShares > 262144 {
			return nil, fmt.Errorf("CPU 权重须在 2 到 262144 之间")
		}
		args = append(args, "--cpu-shares="+strconv.FormatInt(*input.CPUShares, 10))
	}
	if input.Memory != nil {
		if *input.Memory < 6 || *input.Memory >= float64(math.MaxInt64)/(1<<20) {
			return nil, fmt.Errorf("内存限制无效，最小为 6 MiB")
		}
		args = append(args, "--memory="+strconv.FormatInt(int64(*input.Memory*(1<<20)), 10))
	}
	if input.Restart != "" {
		if !dockerRestartPolicy.MatchString(input.Restart) {
			return nil, fmt.Errorf("重启策略无效")
		}
		args = append(args, "--restart="+input.Restart)
	}
	return args, nil
}

func (input dockerContainerOptions) createArgs(name, image string, ports []string) ([]string, error) {
	if !dockerObjectName.MatchString(name) || !dockerImageReference.MatchString(image) {
		return nil, fmt.Errorf("容器名称或镜像引用无效")
	}
	if len(ports) > 64 {
		return nil, fmt.Errorf("端口映射最多支持 64 项")
	}
	if (input.Network == "host" || input.Network == "none") && (input.PublishAll || len(ports) > 0 || input.MAC != "") {
		return nil, fmt.Errorf("当前网络模式不支持端口发布或设置 MAC 地址")
	}
	if (input.Network == "" || input.Network == "bridge" || input.Network == "host" || input.Network == "none") && (input.IPv4 != "" || input.IPv6 != "") {
		return nil, fmt.Errorf("静态 IP 需要使用自定义网络")
	}
	resources, err := input.resourceArgs()
	if err != nil {
		return nil, err
	}
	if input.AutoRemove && input.Restart != "" && input.Restart != "no" {
		return nil, fmt.Errorf("自动删除与自动重启不能同时启用")
	}
	args := append([]string{"--detach", "--name=" + name}, resources...)
	if input.Pull {
		args = append(args, "--pull=always")
	}
	if input.AutoRemove {
		args = append(args, "--rm")
	}
	if input.PublishAll {
		args = append(args, "--publish-all")
	}
	if input.TTY {
		args = append(args, "--tty")
	}
	if input.Interactive {
		args = append(args, "--interactive")
	}
	for _, port := range ports {
		parts := dockerPortParts.FindStringSubmatch(port)
		if parts == nil || (parts[1] != "" && net.ParseIP(strings.Trim(parts[1], "[]")) == nil) {
			return nil, fmt.Errorf("端口映射格式无效")
		}
		if (parts[2] != "" && !validDockerPortRange(parts[2], 0)) || !validDockerPortRange(parts[3], 1) {
			return nil, fmt.Errorf("端口号或端口范围无效")
		}
		args = append(args, "--publish="+port)
	}
	if input.Network != "" && !dockerObjectName.MatchString(input.Network) {
		return nil, fmt.Errorf("网络名称无效")
	}
	if input.MAC != "" {
		address, err := net.ParseMAC(input.MAC)
		if err != nil || len(address) != 6 {
			return nil, fmt.Errorf("MAC 地址无效")
		}
	}
	if input.IPv4 != "" && net.ParseIP(input.IPv4).To4() == nil {
		return nil, fmt.Errorf("静态 IPv4 无效")
	}
	if input.IPv6 != "" {
		ip := net.ParseIP(input.IPv6)
		if ip == nil || ip.To4() != nil {
			return nil, fmt.Errorf("静态 IPv6 无效")
		}
	}
	for _, option := range []struct{ flag, value string }{
		{"network", input.Network}, {"hostname", input.Hostname}, {"ip", input.IPv4}, {"ip6", input.IPv6},
		{"domainname", input.Domain}, {"mac-address", input.MAC},
		{"entrypoint", input.Entrypoint}, {"workdir", input.Workdir}, {"user", input.User},
	} {
		if option.value != "" {
			args = append(args, "--"+option.flag+"="+option.value)
		}
	}
	for _, server := range input.DNS {
		if net.ParseIP(server) == nil {
			return nil, fmt.Errorf("DNS 服务器须为 IP 地址")
		}
	}
	for _, env := range input.Env {
		if key, _, ok := strings.Cut(env, "="); !ok || key == "" || strings.TrimSpace(key) != key {
			return nil, fmt.Errorf("环境变量须使用 NAME=value 格式")
		}
	}
	for _, option := range []struct {
		flag   string
		values []string
	}{
		{"dns", input.DNS}, {"add-host", input.Hosts}, {"volume", input.Mounts},
		{"env", input.Env}, {"label", input.Labels},
	} {
		for _, value := range option.values {
			args = append(args, "--"+option.flag+"="+value)
		}
	}
	return append(append(args, "--", image), input.Command...), nil
}
