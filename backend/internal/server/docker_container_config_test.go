package server

import (
	"reflect"
	"slices"
	"testing"
)

func TestDockerHotUpdateOptions(t *testing.T) {
	quota, pids, weight := int64(25000), int64(-1), int64(500)
	swap, reservation := float64(-1), float64(32)
	cpus, nodes := "0-1", "0"
	input := dockerContainerOptions{
		CPUQuota: &quota, PIDs: &pids, BlockIO: &weight,
		MemorySwap: &swap, MemoryReservation: &reservation, CPUSet: &cpus, NUMASet: &nodes,
	}
	args, err := input.resourceArgs()
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--cpu-quota=25000", "--pids-limit=-1", "--blkio-weight=500", "--memory-swap=-1", "--memory-reservation=33554432", "--cpuset-cpus=0-1", "--cpuset-mems=0"} {
		if !slices.Contains(args, flag) {
			t.Errorf("missing %q in %q", flag, args)
		}
	}
}

func TestDockerRebuildGuards(t *testing.T) {
	var config dockerContainerSnapshot
	if reason := config.rebuildBlocker(); reason != "" {
		t.Fatal(reason)
	}
	config.State.Running = true
	config.HostConfig.AutoRemove = true
	if reason := config.rebuildBlocker(); reason == "" {
		t.Fatal("rebuild must retain the original container for recovery")
	}
}

func TestDockerContainerCreateArgs(t *testing.T) {
	cpus := 0.5
	config := dockerContainerOptions{
		CPUs: &cpus, Pull: true, Network: "app-net", IPv4: "172.20.0.5",
		Mounts:  []string{"app-data:/data:ro"},
		Env:     []string{"GREETING=hello world"},
		Command: []string{"--serve", "value with spaces"},
	}
	args, err := config.createArgs("demo", "nginx:alpine", []string{"[::1]:8080:80/tcp"})
	want := []string{
		"--detach", "--name=demo", "--cpus=0.5", "--pull=always",
		"--publish=[::1]:8080:80/tcp", "--network=app-net", "--ip=172.20.0.5",
		"--volume=app-data:/data:ro", "--env=GREETING=hello world",
		"--", "nginx:alpine", "--serve", "value with spaces",
	}
	if err != nil || !reflect.DeepEqual(args, want) {
		t.Fatalf("createArgs() = %q, %v; want %q", args, err, want)
	}
}

func TestDockerContainerCreateValidation(t *testing.T) {
	tests := []struct {
		name   string
		config dockerContainerOptions
		ports  []string
	}{
		{name: "invalid port", ports: []string{"65536:80"}},
		{name: "missing explicit environment value", config: dockerContainerOptions{Env: []string{"HOME"}}},
		{name: "auto removal with restart", config: dockerContainerOptions{AutoRemove: true, Restart: "always"}},
		{name: "host network port publishing", config: dockerContainerOptions{Network: "host"}, ports: []string{"8080:80"}},
		{name: "default bridge static address", config: dockerContainerOptions{Network: "bridge", IPv4: "172.17.0.2"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := test.config.createArgs("demo", "nginx:alpine", test.ports); err == nil {
				t.Fatal("createArgs accepted invalid configuration")
			}
		})
	}
}

func TestDockerContainerPublishFormats(t *testing.T) {
	ports := []string{"8080:80", "80", "5353:53/udp", "127.0.0.1:8080:80", "[::1]:8080:80", "127.0.0.1::80", "8000-8002:80-82"}
	if _, err := (dockerContainerOptions{}).createArgs("demo", "nginx:alpine", ports); err != nil {
		t.Fatal(err)
	}
}
