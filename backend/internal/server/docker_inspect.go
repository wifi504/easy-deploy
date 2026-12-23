package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func dockerContainerStats(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	raw, err := localDocker(ctx, "container", "stats", "--no-stream", "--no-trunc", "--format", "{{json .}}").Output()
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "无法读取容器资源用量"})
		return
	}
	stats := make(map[string]map[string]string)
	var ids []string
	for _, line := range bytes.Split(raw, []byte("\n")) {
		var item struct{ ID, CPUPerc, MemPerc, MemUsage string }
		if json.Unmarshal(line, &item) == nil && dockerContainerID.MatchString(item.ID) {
			stats[item.ID] = map[string]string{"cpu": item.CPUPerc, "memory": item.MemPerc, "memoryUsage": item.MemUsage}
			ids = append(ids, item.ID)
		}
	}
	if len(ids) > 0 {
		format := "{{.Id}}\t{{.HostConfig.NanoCpus}}\t{{.HostConfig.CpuQuota}}\t{{.HostConfig.CpuPeriod}}\t{{.HostConfig.CpusetCpus}}\t{{.HostConfig.Memory}}"
		config, err := localDocker(ctx, append([]string{"container", "inspect", "--format", format, "--"}, ids...)...).Output()
		if err == nil {
			for line := range strings.SplitSeq(string(config), "\n") {
				fields := strings.Split(line, "\t")
				if len(fields) != 6 || stats[fields[0]] == nil {
					continue
				}
				nano, _ := strconv.ParseInt(fields[1], 10, 64)
				quota, _ := strconv.ParseInt(fields[2], 10, 64)
				period, _ := strconv.ParseInt(fields[3], 10, 64)
				limit := dockerCPULimit(nano, quota, period, fields[4])
				stats[fields[0]]["cpuLimit"] = strconv.FormatFloat(limit, 'f', -1, 64)
				stats[fields[0]]["memoryLimit"] = fields[5]
			}
		}
	}
	c.JSON(http.StatusOK, stats)
}

func dockerNetworkAddressing(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	ids, err := localDocker(ctx, "network", "ls", "--quiet").Output()
	if err != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	type subnet struct {
		Subnet string `json:"subnet"`
	}
	type endpoint struct {
		IPv4Address string
		IPv6Address string
	}
	type addressing struct {
		Subnets    []subnet            `json:"subnets"`
		Containers map[string][]string `json:"containers"`
	}
	result := make(map[string]addressing)
	if networks := strings.Fields(string(ids)); len(networks) > 0 {
		raw, _ := localDocker(ctx, append([]string{"network", "inspect", "--format", "{{json .}}", "--"}, networks...)...).Output()
		for line := range strings.SplitSeq(string(raw), "\n") {
			var network struct {
				Name       string
				IPAM       struct{ Config []subnet }
				Containers map[string]endpoint
			}
			if json.Unmarshal([]byte(line), &network) != nil || network.Name == "" {
				continue
			}
			containers := make(map[string][]string)
			for id, entry := range network.Containers {
				for _, address := range []string{entry.IPv4Address, entry.IPv6Address} {
					if ip, _, _ := strings.Cut(address, "/"); ip != "" {
						containers[id] = append(containers[id], ip)
					}
				}
			}
			result[network.Name] = addressing{Subnets: network.IPAM.Config, Containers: containers}
		}
	}
	c.JSON(http.StatusOK, result)
}

func dockerCPULimit(nano, quota, period int64, cpuset string) float64 {
	limit := float64(nano) / 1e9
	if quota > 0 {
		if period <= 0 {
			period = 100000
		}
		quotaLimit := float64(quota) / float64(period)
		if limit <= 0 || quotaLimit < limit {
			limit = quotaLimit
		}
	}
	var count int
	for item := range strings.SplitSeq(cpuset, ",") {
		start, end, isRange := strings.Cut(item, "-")
		first, err := strconv.Atoi(start)
		if err != nil || first < 0 {
			continue
		}
		last := first
		if isRange {
			last, err = strconv.Atoi(end)
			if err != nil || last < first {
				continue
			}
		}
		count += last - first + 1
	}
	if count > 0 && (limit <= 0 || float64(count) < limit) {
		return float64(count)
	}
	return max(limit, 0)
}

func inspectDockerResource(c *gin.Context) {
	kind, id := c.Param("kind"), c.Param("id")
	command := map[string]string{"containers": "container", "images": "image", "networks": "network", "volumes": "volume"}[kind]
	if command == "" || (kind == "images" && !dockerImageReference.MatchString(id)) ||
		(kind == "containers" && !dockerContainerID.MatchString(id)) ||
		((kind == "networks" || kind == "volumes") && !dockerObjectName.MatchString(id)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Docker 资源类型或 ID 无效"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	raw, err := localDocker(ctx, command, "inspect", "--format", "{{json .}}", "--", id).Output()
	if err != nil {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "无法读取 Docker 资源详情"})
		return
	}
	var item map[string]json.RawMessage
	if err := json.Unmarshal(raw, &item); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Docker 返回了无法读取的资源详情"})
		return
	}
	fields := map[string][]string{
		"containers": {"Id", "Name", "Image", "Created", "State", "Mounts"},
		"images":     {"Id", "RepoTags", "RepoDigests", "Created", "Size", "Architecture", "Os"},
		"networks":   {"Id", "Name", "Created", "Driver", "Scope", "IPAM", "Internal", "Containers"},
		"volumes":    {"Name", "Driver", "Mountpoint", "Scope", "CreatedAt"},
	}
	result := make(map[string]json.RawMessage)
	for _, name := range fields[kind] {
		if value, ok := item[name]; ok {
			result[name] = value
		}
	}
	if kind == "containers" {
		var state struct{ Running bool }
		_ = json.Unmarshal(item["State"], &state)
		if state.Running {
			statsCtx, stopStats := context.WithTimeout(ctx, 4*time.Second)
			defer stopStats()
			stats, err := localDocker(statsCtx, "container", "stats", "--no-stream", "--format", "{{json .}}", "--", id).Output()
			if err == nil && json.Valid(stats) {
				result["Stats"] = stats
			}
		}
	}
	c.JSON(http.StatusOK, result)
}
