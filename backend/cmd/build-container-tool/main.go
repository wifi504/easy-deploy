package main

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func build() error {
	var random [16]byte
	rand.Read(random[:])
	random[6] = random[6]&0x0f | 0x40
	random[8] = random[8]&0x3f | 0x80
	id := fmt.Sprintf("%x-%x-%x-%x-%x", random[:4], random[4:6], random[6:8], random[8:10], random[10:])
	const destination = "internal/containerassets/payload"
	for _, arch := range []string{"amd64", "arm64"} {
		command := exec.Command("go", "build", "-mod=readonly", "-trimpath", "-ldflags", "-s -w -X main.buildID="+id,
			"-o", filepath.Join(destination, arch), "./cmd/easy-deploy-container-tool")
		command.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
		command.Stdout, command.Stderr = os.Stdout, os.Stderr
		if err := command.Run(); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(destination, "version"), []byte(id), 0644)
}

func main() {
	if err := build(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
