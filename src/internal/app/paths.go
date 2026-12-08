package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wifi504/easy-deploy/internal/model"
	"github.com/wifi504/easy-deploy/internal/store"
)

// canonicalPath resolves existing ancestors too, so a target that has not been
// created yet cannot bypass ownership checks through a symlink in its parent.
func canonicalPath(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("目标必须是绝对路径")
	}
	current := filepath.Clean(path)
	var missing []string
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for index := len(missing) - 1; index >= 0; index-- {
				resolved = filepath.Join(resolved, missing[index])
			}
			return resolved, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		missing = append(missing, filepath.Base(current))
		current = parent
	}
}

func (a *App) validateRunResources(config model.Service) error {
	if config.PackageType != "generic" {
		return nil
	}
	effective, err := expandService(config)
	if err != nil {
		return err
	}
	target, err := a.staticTarget(effective.Target)
	if err != nil {
		return err
	}
	services, err := store.List[model.Service](a.Store, "service")
	if err != nil {
		return err
	}
	for _, other := range services {
		if other.ID == config.ID || other.PackageType != "generic" {
			continue
		}
		expanded, err := expandService(other)
		if err != nil {
			return fmt.Errorf("无法核对服务 %s 的目标", other.Name)
		}
		otherTarget, err := canonicalPath(expanded.Target)
		if err != nil || pathsOverlap(target, otherTarget) {
			return fmt.Errorf("部署目标与服务 %s 冲突或无法核对", other.Name)
		}
	}
	runs, err := store.List[model.Run](a.Store, "run")
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.ServiceID == config.ID || run.Config.PackageType != "generic" || (run.Status != "queued" && run.Status != "running") {
			continue
		}
		expanded, err := expandService(run.Config)
		if err != nil {
			return fmt.Errorf("运行 %s 的目标无法核对", run.ID)
		}
		otherTarget, err := canonicalPath(expanded.Target)
		if err != nil || pathsOverlap(target, otherTarget) {
			return fmt.Errorf("目标与正在排队或执行的部署 %s 冲突", run.Name)
		}
	}
	return nil
}

func pathsOverlap(left, right string) bool {
	left, right = filepath.Clean(left), filepath.Clean(right)
	separator := string(os.PathSeparator)
	return left == right || strings.HasPrefix(left, right+separator) || strings.HasPrefix(right, left+separator)
}

func (a *App) staticTarget(path string) (string, error) {
	target, err := canonicalPath(path)
	if err != nil {
		return "", err
	}
	data, err := canonicalPath(a.Store.Dir)
	if err != nil {
		return "", err
	}
	if target == filepath.VolumeName(target)+string(os.PathSeparator) || pathsOverlap(target, data) {
		return "", fmt.Errorf("静态目标不能是根目录、应用数据目录或它们的父子目录")
	}
	return target, nil
}
