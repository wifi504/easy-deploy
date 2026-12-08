package app

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/wifi504/easy-deploy/internal/model"
)

type containerResources struct {
	ID       string                     `json:"id"`
	Name     string                     `json:"name"`
	Image    string                     `json:"image"`
	Networks map[string]json.RawMessage `json:"networks"`
	Mounts   []struct {
		Name string `json:"Name"`
	} `json:"mounts"`
}

func (a *App) inspectContainerResources(ctx context.Context, id string) (containerResources, error) {
	format := `{"id":{{json .Id}},"name":{{json .Name}},"image":{{json .Image}},"networks":{{json .NetworkSettings.Networks}},"mounts":{{json .Mounts}}}`
	result, err := a.Runner.Run(ctx, []string{"docker", "inspect", "--type", "container", "--format", format, id}, nil, "", nil)
	if err != nil {
		return containerResources{}, err
	}
	var resources containerResources
	err = json.Unmarshal([]byte(result.Output), &resources)
	return resources, err
}

// Resolve Docker aliases before comparing ownership. A short ID must not bypass
// the protection applied to the name recorded by a successful deployment.
func (a *App) protectDockerAction(ctx context.Context, services []model.Service, kind, id, action string) ([]model.Service, error) {
	if action == "logs" || action == "inspect" {
		return nil, nil
	}
	resourceID := id
	if kind == "containers" {
		resource, err := a.inspectContainerResources(ctx, id)
		if err != nil {
			return nil, fail(409, "无法核对容器身份，请刷新资源列表")
		}
		resourceID = resource.ID
	} else if action == "remove" {
		resourceKind := map[string]string{"images": "image", "networks": "network", "volumes": "volume"}[kind]
		if resourceKind == "" {
			return nil, fail(400, "资源类型不支持")
		}
		field := ".Name"
		if kind == "images" {
			field = ".Id"
		}
		result, err := a.Runner.Run(ctx, []string{"docker", resourceKind, "inspect", "--format", "{{" + field + "}}", id}, nil, "", nil)
		if err != nil {
			return nil, fail(409, "无法核对资源身份，请刷新资源列表")
		}
		resourceID = strings.TrimSpace(result.Output)
	}
	var affected []model.Service
	for _, service := range services {
		if service.Current == nil || service.Current.ContainerID == "" {
			continue
		}
		resources, err := a.inspectContainerResources(ctx, service.Current.ContainerID)
		if err != nil {
			// Missing containers are drift. Configuration still protects named
			// networks/volumes even when Docker cannot inspect the old container.
			if action == "remove" && kind != "containers" {
				return nil, fail(409, "受管容器现场无法核对，请先处理服务的异常状态")
			}
			continue
		}
		protected := kind == "containers" && resources.ID == resourceID || kind == "images" && resources.Image == resourceID
		if kind == "networks" {
			_, protected = resources.Networks[resourceID]
		}
		if kind == "volumes" {
			for _, mount := range resources.Mounts {
				protected = protected || mount.Name == resourceID
			}
		}
		if protected && action == "remove" {
			return nil, fail(409, "资源由当前成功部署保护")
		}
		if protected && kind == "containers" {
			affected = append(affected, service)
		}
	}
	return affected, nil
}

func (a *App) markDockerDrift(services []model.Service) {
	for _, service := range services {
		service.NeedsAttention = true
		if err := a.Store.Upsert("service", service.ID, service.ProjectID, service); err != nil {
			a.Store.Log("system", "system", "", "error", "docker", err.Error())
			continue
		}
		a.Store.Log("service", service.ID, "", "warn", "docker", "受管容器已通过容器管理手动操作；自动部署暂停，请核对现场后解除阻断")
	}
}
