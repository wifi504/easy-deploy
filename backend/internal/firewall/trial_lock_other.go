//go:build !linux

package firewall

import (
	"context"
	"errors"
)

func lockTrial(_ context.Context, _ string) (func(), error) {
	return nil, errors.New("防火墙写入仅支持 Linux")
}
