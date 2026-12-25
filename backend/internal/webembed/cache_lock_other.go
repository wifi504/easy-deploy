//go:build !linux

package webembed

import "sync"

var cacheLock sync.Mutex

func lockCache(_ string) (func(), error) {
	cacheLock.Lock()
	return cacheLock.Unlock, nil
}
