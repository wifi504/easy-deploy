package system

import (
	"fmt"
	"net"
	"net/url"
)

func localManagementAddress(raw string) (string, error) {
	address, err := url.Parse(raw)
	if err != nil || address.Scheme != "http" || address.User != nil || address.RawQuery != "" || address.Fragment != "" || address.Path != "" {
		return "", fmt.Errorf("本机管理地址无效")
	}
	ip := net.ParseIP(address.Hostname())
	if ip == nil || address.Port() == "" {
		return "", fmt.Errorf("本机管理地址需要 IP 和端口")
	}
	if ip.IsUnspecified() {
		loopback := "127.0.0.1"
		if ip.To4() == nil {
			loopback = "::1"
		}
		address.Host = net.JoinHostPort(loopback, address.Port())
	}
	return address.String(), nil
}
