package platform

import "net"

// An abstract local socket is machine-wide within the host network namespace,
// independent of HOME, and is released by the kernel when the process exits.
func MachineLock() (func(), error) {
	listener, err := net.Listen("unix", "\x00easy-deploy.management.instance")
	if err != nil {
		return nil, err
	}
	return func() {
		_ = listener.Close()
	}, nil
}
