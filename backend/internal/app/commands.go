package app

import (
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"

	"github.com/wifi504/easy-deploy/backend/internal/auth"
	"github.com/wifi504/easy-deploy/backend/internal/config"
	"github.com/wifi504/easy-deploy/backend/internal/management"
)

const rootDataDir = "/root/.easy-deploy"

func WriteAdminCertificate(output io.Writer) error {
	tlsConfig, err := management.LoadTLS(rootDataDir)
	if err != nil || tlsConfig == nil {
		return errors.New("无法读取面板的公开自签名证书")
	}
	return pem.Encode(output, &pem.Block{Type: "CERTIFICATE", Bytes: tlsConfig.Certificates[0].Certificate[0]})
}

func PrepareInstall(address string, output io.Writer) error {
	if os.Geteuid() != 0 {
		return errors.New("请以 root 运行 easy-deploy installer prepare-install <面板 IP>")
	}
	cfg, err := config.Load(rootDataDir)
	if err != nil {
		return err
	}
	store, err := auth.Open(rootDataDir)
	if err != nil {
		return err
	}
	defer store.Close()
	code, err := store.IssueAdminCode(context.Background())
	if err != nil {
		return err
	}
	fingerprint, err := management.PrepareTLS(rootDataDir, address)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "面板地址：https://%s/\n公开自签名证书 SHA-256 指纹：%s\n一次性管理员初始化码（15 分钟内有效）：%s\n",
		net.JoinHostPort(address, strconv.Itoa(cfg.Server.Port)), fingerprint, code)
	return err
}

func InspectConfig(output io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	port, count, err := config.Inspect(filepath.Join(home, ".easy-deploy"))
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "%d %d\n", port, count)
	return err
}

func RenderConfigPort(port int, output io.Writer) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	data, err := config.WithPort(filepath.Join(home, ".easy-deploy"), port)
	if err != nil {
		return err
	}
	_, err = output.Write(data)
	return err
}
