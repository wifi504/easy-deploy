package app

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/platform"
)

type resourceRunner struct{}

func (resourceRunner) Run(_ context.Context, args, _ []string, _ string, _ io.Reader) (platform.Result, error) {
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "--type container") {
		return platform.Result{Output: `{"id":"abcdef123456789","name":"/managed","image":"sha256:image","networks":{"app-network":{}},"mounts":[{"Name":"app-volume"}]}`}, nil
	}
	switch args[1] {
	case "image":
		return platform.Result{Output: "sha256:image\n"}, nil
	case "network":
		return platform.Result{Output: "app-network\n"}, nil
	case "volume":
		return platform.Result{Output: "app-volume\n"}, nil
	}
	return platform.Result{}, fmt.Errorf("unexpected command: %v", args)
}

func TestDockerOwnershipCannotBeBypassedWithAliases(t *testing.T) {
	a := testApp(t)
	a.Runner = resourceRunner{}
	services := []model.Service{{ID: "service", Current: &model.Snapshot{ContainerID: "managed"}}}
	for _, kind := range []string{"containers", "images", "networks", "volumes"} {
		t.Run(kind, func(t *testing.T) {
			if _, err := a.protectDockerAction(context.Background(), services, kind, "abcdef123456", "remove"); err == nil {
				t.Fatal("short Docker ID bypassed deployment protection")
			}
		})
	}
	affected, err := a.protectDockerAction(context.Background(), services, "containers", "abcdef123456", "stop")
	if err != nil || len(affected) != 1 {
		t.Fatalf("manual stop did not identify affected service: %v %v", affected, err)
	}
}
