package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wifi504/easy-deploy/internal/model"
)

func verifyStatic(ctx context.Context, service model.Service) error {
	if service.StaticHealthFile != "" {
		relative := filepath.Clean(service.StaticHealthFile)
		if filepath.IsAbs(relative) || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("验证文件必须是部署目录内的相对路径")
		}
		info, err := os.Stat(filepath.Join(service.Target, relative))
		if err != nil {
			return fmt.Errorf("静态文件验证失败: %w", err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("静态验证目标不是普通文件")
		}
	}
	if service.StaticHealthURL == "" {
		return nil
	}
	request, err := http.NewRequestWithContext(ctx, "GET", service.StaticHealthURL, nil)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("静态 HTTP 验证失败: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("静态 HTTP 验证返回 %d，需要 2xx", response.StatusCode)
	}
	return nil
}
