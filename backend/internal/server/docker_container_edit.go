package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/wifi504/easy-deploy/backend/internal/auth"
)

type dockerContainerSnapshot struct {
	Name   string
	State  struct{ Running, Paused bool }
	Config struct {
		Image, Hostname, Domainname, User, WorkingDir string
		Tty, OpenStdin                                bool
		Entrypoint, Cmd, Env                          []string
		Labels                                        map[string]string
	}
	HostConfig struct {
		AutoRemove, PublishAllPorts, Privileged                           bool
		NetworkMode                                                       string
		NanoCpus, CpuShares, CpuQuota, CpuPeriod                          int64
		CpuRealtimePeriod, CpuRealtimeRuntime                             int64
		CpusetCpus, CpusetMems                                            string
		BlkioWeight, Memory, MemoryReservation, MemorySwap, PidsLimit     int64
		Dns, ExtraHosts, Binds, CapAdd, CapDrop, SecurityOpt, VolumesFrom []string
		Devices, Mounts, DeviceRequests, Tmpfs                            json.RawMessage
		PortBindings                                                      map[string][]struct{ HostIP, HostPort string }
		RestartPolicy                                                     struct {
			Name              string
			MaximumRetryCount int
		}
	}
	NetworkSettings struct {
		Networks map[string]struct {
			MacAddress string
			IPAMConfig *struct{ IPv4Address, IPv6Address string }
		}
	}
	Mounts []struct {
		Type, Name, Source, Destination, Mode string
		RW                                    bool
	}
}

func inspectDockerContainerSnapshot(ctx context.Context, id string) (dockerContainerSnapshot, error) {
	var config dockerContainerSnapshot
	raw, err := localDocker(ctx, "container", "inspect", "--format", "{{json .}}", "--", id).Output()
	if err == nil {
		err = json.Unmarshal(raw, &config)
	}
	return config, err
}

func (config dockerContainerSnapshot) rebuildBlocker() string {
	host := config.HostConfig
	switch {
	case config.Config.Labels["com.docker.compose.project"] != "":
		return "此容器由 Compose 管理，请通过编排配置重建"
	case config.State.Paused:
		return "请先恢复暂停的容器再重建"
	case host.AutoRemove && config.State.Running:
		return "运行中的自动删除容器无法保留为回退副本"
	case len(config.NetworkSettings.Networks) > 1 || strings.HasPrefix(host.NetworkMode, "container:"):
		return "此容器的网络拓扑无法通过当前表单完整还原"
	case host.Privileged || len(host.CapAdd)+len(host.CapDrop)+len(host.SecurityOpt)+len(host.VolumesFrom) > 0:
		return "此容器使用了表单未覆盖的权限或挂载配置"
	case len(config.Config.Entrypoint) > 1:
		return "此容器使用了带多个参数的 Entrypoint，当前表单无法完整还原"
	}
	for _, values := range [][]string{config.Config.Cmd, config.Config.Env} {
		for _, value := range values {
			if strings.ContainsAny(value, "\r\n") {
				return "此容器含有多行命令参数或环境变量，当前表单无法完整还原"
			}
		}
	}
	for _, raw := range []json.RawMessage{host.Devices, host.DeviceRequests, host.Mounts, host.Tmpfs} {
		if value := string(raw); value != "" && value != "null" && value != "[]" && value != "{}" {
			return "此容器使用了表单未覆盖的设备或挂载配置"
		}
	}
	for _, mount := range config.Mounts {
		if mount.Type != "bind" && mount.Type != "volume" {
			return "此容器包含表单未覆盖的挂载类型"
		}
	}
	return ""
}

func dockerEditableContainerConfig(c *gin.Context) {
	id := c.Param("id")
	if !dockerContainerID.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "容器 ID 无效"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	config, err := inspectDockerContainerSnapshot(ctx, id)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "无法读取容器配置"})
		return
	}
	host := config.HostConfig
	restart := host.RestartPolicy.Name
	if restart == "" {
		restart = "no"
	}
	result := gin.H{
		"name": strings.TrimPrefix(config.Name, "/"), "image": config.Config.Image,
		"autoRemove": host.AutoRemove, "restart": restart, "retries": host.RestartPolicy.MaximumRetryCount,
		"rebuildBlocked": config.rebuildBlocker(),
		"publishAll":     host.PublishAllPorts, "hostname": config.Config.Hostname, "domain": config.Config.Domainname,
		"workdir": config.Config.WorkingDir, "user": config.Config.User, "tty": config.Config.Tty,
		"interactive": config.Config.OpenStdin, "command": strings.Join(config.Config.Cmd, "\n"),
		"env": strings.Join(config.Config.Env, "\n"), "dns": strings.Join(host.Dns, "\n"), "hosts": strings.Join(host.ExtraHosts, "\n"),
	}
	if len(config.Config.Entrypoint) == 1 {
		result["entrypoint"] = config.Config.Entrypoint[0]
	}
	var labels, ports, mounts []string
	for name, value := range config.Config.Labels {
		labels = append(labels, name+"="+value)
	}
	for port, bindings := range host.PortBindings {
		for _, binding := range bindings {
			address := binding.HostPort
			if binding.HostIP != "" {
				address = net.JoinHostPort(binding.HostIP, binding.HostPort)
			}
			ports = append(ports, address+":"+port)
		}
	}
	for _, mount := range config.Mounts {
		source := mount.Source
		if mount.Type == "volume" {
			source = mount.Name
		}
		value := source + ":" + mount.Destination
		if mount.Mode != "" {
			value += ":" + mount.Mode
		} else if !mount.RW {
			value += ":ro"
		}
		mounts = append(mounts, value)
	}
	sort.Strings(labels)
	sort.Strings(ports)
	result["labels"], result["ports"], result["mounts"] = strings.Join(labels, "\n"), strings.Join(ports, "\n"), strings.Join(mounts, "\n")
	result["network"] = host.NetworkMode
	if host.NetworkMode == "default" {
		result["network"] = "bridge"
	}
	for name, network := range config.NetworkSettings.Networks {
		if len(config.NetworkSettings.Networks) == 1 {
			result["network"] = name
		}
		if network.IPAMConfig != nil {
			result["ipv4"], result["ipv6"] = network.IPAMConfig.IPv4Address, network.IPAMConfig.IPv6Address
			result["mac"] = network.MacAddress
		}
	}
	for key, value := range map[string]int64{
		"cpuShares": host.CpuShares, "cpuPeriod": host.CpuPeriod, "cpuQuota": host.CpuQuota,
		"cpuRTPeriod": host.CpuRealtimePeriod, "cpuRTRuntime": host.CpuRealtimeRuntime,
		"blockIO": host.BlkioWeight, "pids": host.PidsLimit,
	} {
		if value != 0 {
			result[key] = value
		}
	}
	for key, value := range map[string]int64{"memory": host.Memory, "memoryReservation": host.MemoryReservation, "memorySwap": host.MemorySwap} {
		if value == -1 {
			result[key] = -1
		} else if value > 0 {
			result[key] = float64(value) / (1 << 20)
		}
	}
	if host.NanoCpus > 0 {
		result["cpus"] = float64(host.NanoCpus) / 1e9
	}
	result["cpuSet"], result["numaSet"] = host.CpusetCpus, host.CpusetMems
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, result)
}

func updateDockerContainer(ctx context.Context, input dockerTaskInput) (string, error) {
	if len(input.Args) == 0 {
		return "容器更新参数无效", errors.New("missing container update arguments")
	}
	name, options := input.Args[0], input.Args[1:]
	var output string
	if len(options) > 0 {
		args := append(append([]string{"container", "update"}, options...), "--", input.Reference)
		result, err := runDockerTaskCommand(ctx, args...)
		output = "更新容器资源配置\n" + result
		if err != nil {
			return output, err
		}
	}
	if name != "" {
		result, err := runDockerTaskCommand(ctx, "container", "rename", "--", input.Reference, name)
		output += "\n重命名容器为 " + name + "\n" + result
		if err != nil && len(options) > 0 {
			err = errors.Join(err, auth.ErrTaskNeedsReview)
		}
		return strings.TrimSpace(output), err
	}
	return strings.TrimSpace(output), nil
}

func rebuildDockerContainer(ctx context.Context, input dockerTaskInput) (string, error) {
	if !dockerContainerID.MatchString(input.Reference) || len(input.Args) < 3 {
		return "容器重建参数无效", errors.New("invalid container rebuild arguments")
	}
	old, err := inspectDockerContainerSnapshot(ctx, input.Reference)
	if err != nil {
		return "无法读取原容器配置", err
	}
	if reason := old.rebuildBlocker(); reason != "" {
		return reason, errors.New(reason)
	}
	oldName := strings.TrimPrefix(old.Name, "/")
	backupName := "easy-deploy-backup-" + input.Reference[:12] + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	var log strings.Builder
	step := func(ctx context.Context, label string, args ...string) (string, error) {
		fmt.Fprintln(&log, label)
		auth.ReportTaskOutput(ctx, log.String())
		cmd := localDocker(ctx, args...)
		buffer := &dockerOutput{ctx: ctx, prefix: log.String()}
		cmd.Stdout, cmd.Stderr = buffer, buffer
		err := cmd.Run()
		output := strings.TrimSpace(string(buffer.data))
		if output != "" {
			fmt.Fprintln(&log, output)
		}
		if err != nil {
			fmt.Fprintln(&log, err)
		}
		return output, err
	}
	if _, err := step(ctx, "保留原容器为 "+backupName, "container", "rename", "--", input.Reference, backupName); err != nil {
		return log.String(), err
	}
	var replacement string
	stopped := false
	restartDisabled := false
	oldRestart := old.HostConfig.RestartPolicy.Name
	if oldRestart == "on-failure" && old.HostConfig.RestartPolicy.MaximumRetryCount > 0 {
		oldRestart += ":" + strconv.Itoa(old.HostConfig.RestartPolicy.MaximumRetryCount)
	}
	rollback := func(cause error) (string, error) {
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		var rollbackErr error
		if replacement != "" {
			_, rollbackErr = step(recovery, "移除未完成的替换容器", "container", "rm", "--force", "--", replacement)
		}
		_, renameErr := step(recovery, "恢复原容器名称 "+oldName, "container", "rename", "--", input.Reference, oldName)
		rollbackErr = errors.Join(rollbackErr, renameErr)
		if restartDisabled {
			_, restartErr := step(recovery, "恢复原容器的重启策略", "container", "update", "--restart="+oldRestart, "--", input.Reference)
			rollbackErr = errors.Join(rollbackErr, restartErr)
		}
		if stopped && renameErr == nil {
			_, startErr := step(recovery, "重新启动原容器", "container", "start", "--", input.Reference)
			rollbackErr = errors.Join(rollbackErr, startErr)
		}
		if rollbackErr != nil {
			cause = errors.Join(cause, rollbackErr, auth.ErrTaskNeedsReview)
		}
		return log.String(), cause
	}
	options := input.Args
	if len(options) > 0 && options[0] == "--detach" {
		options = options[1:]
	}
	result, err := step(ctx, "创建替换容器", append([]string{"container", "create"}, options...)...)
	if err != nil {
		return rollback(err)
	}
	fields := strings.Fields(result)
	if len(fields) == 0 || !dockerContainerID.MatchString(fields[len(fields)-1]) {
		return rollback(auth.ErrTaskNeedsReview)
	}
	replacement = fields[len(fields)-1]
	if oldRestart != "" && oldRestart != "no" {
		if _, err := step(ctx, "关闭备份容器的自动重启", "container", "update", "--restart=no", "--", input.Reference); err != nil {
			return rollback(errors.Join(err, auth.ErrTaskNeedsReview))
		}
		restartDisabled = true
	}
	if old.State.Running {
		if _, err := step(ctx, "停止原容器", "container", "stop", "--", input.Reference); err != nil {
			return rollback(errors.Join(err, auth.ErrTaskNeedsReview))
		}
		stopped = true
		if _, err := step(ctx, "启动替换容器", "container", "start", "--", replacement); err != nil {
			return rollback(err)
		}
	}
	fmt.Fprintln(&log, "重建完成。原容器及其可写层保留为 "+backupName)
	return log.String(), nil
}
