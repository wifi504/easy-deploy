package platform

import (
	"errors"
	"syscall"
)

func AddressInUse(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE)
}
