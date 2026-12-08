package system

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

func updateCommand(ctx context.Context, client *http.Client, address, token, command string) (int, string, error) {
	request, err := http.NewRequestWithContext(ctx, "POST", address+"/api/internal/update", strings.NewReader(command))
	if err != nil {
		return 0, "", err
	}
	request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	response, err := client.Do(request)
	if err != nil {
		return 0, "", err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	return response.StatusCode, string(body), err
}

func prepareUpdate(ctx context.Context, client *http.Client, address, token string) error {
	waitContext, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	for {
		status, message, err := updateCommand(waitContext, client, address, token, "prepare")
		if err != nil {
			return err
		}
		if status == http.StatusOK {
			return nil
		}
		if status != http.StatusConflict {
			return fmt.Errorf("无法准备更新: %s", message)
		}
		select {
		case <-waitContext.Done():
			return fmt.Errorf("等待部署结束超时，已取消更新: %w", waitContext.Err())
		case <-time.After(time.Second):
		}
	}
}
