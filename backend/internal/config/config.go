package config

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/goccy/go-yaml"
	"github.com/wifi504/logo"
)

//go:embed default.yaml
var defaults []byte

type Config struct {
	Server Server `yaml:"server"`
	Logs   Logs   `yaml:"logs"`
}

type Server struct {
	Port                     int   `yaml:"port"`
	ReadHeaderTimeoutSeconds int64 `yaml:"read_header_timeout_seconds"`
}

type Logs struct {
	Level      string                      `yaml:"level"`
	Dir        string                      `yaml:"dir"`
	MaxSizeMB  int                         `yaml:"max_size_mb"`
	Compress   bool                        `yaml:"compress"`
	MaxBackups int                         `yaml:"max_backups"`
	MaxAgeDays int                         `yaml:"max_age_days"`
	Stdout     bool                        `yaml:"stdout"`
	Scopes     map[string]logo.ScopeConfig `yaml:"scopes"`
}

func Load(dataDir string) (Config, error) {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return Config{}, fmt.Errorf("创建运行时目录：%w", err)
	}
	path := filepath.Join(dataDir, "config.yaml")
	file, err := os.OpenFile(path, os.O_RDONLY|os.O_CREATE, 0600)
	if err != nil {
		return Config{}, fmt.Errorf("打开或创建配置文件 %s：%w", path, err)
	}
	defer file.Close()
	cfg, err := decode(file)
	if err != nil {
		return Config{}, fmt.Errorf("读取配置文件 %s：%w", path, err)
	}
	cfg.Logs.Dir = filepath.Join(dataDir, cfg.Logs.Dir)
	return cfg, nil
}

func decode(user io.Reader) (Config, error) {
	var cfg Config
	if err := yaml.UnmarshalWithOptions(defaults, &cfg, yaml.Strict()); err != nil {
		return Config{}, fmt.Errorf("解析内置默认配置：%w", err)
	}
	decoder := yaml.NewDecoder(user, yaml.Strict())
	merged := cfg
	if err := decoder.Decode(&merged); err == nil {
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			return Config{}, errors.New("配置文件必须只包含一个 YAML 文档")
		}
		cfg = merged
	} else if !errors.Is(err, io.EOF) {
		return Config{}, err
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func readUserConfig(dataDir string) ([]byte, Config, error) {
	path := filepath.Join(dataDir, "config.yaml")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, Config{}, err
	}
	cfg, err := decode(bytes.NewReader(data))
	if err != nil {
		return nil, Config{}, fmt.Errorf("读取配置文件 %s：%w", path, err)
	}
	return data, cfg, nil
}

func (c Config) validate() error {
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return errors.New("server.port 必须是 1 到 65535 之间的整数")
	}
	if c.Server.ReadHeaderTimeoutSeconds < 1 || c.Server.ReadHeaderTimeoutSeconds > (1<<63-1)/int64(time.Second) {
		return errors.New("server.read_header_timeout_seconds 必须是 Go 时长可表示的正整数秒数")
	}
	if !filepath.IsLocal(c.Logs.Dir) || filepath.Clean(c.Logs.Dir) == "." {
		return errors.New("logs.dir 必须是运行时目录下的相对子目录")
	}
	if c.Logs.MaxSizeMB < 1 || c.Logs.MaxBackups < 1 || c.Logs.MaxAgeDays < 0 {
		return errors.New("logs.max_size_mb 和 logs.max_backups 必须为正整数，logs.max_age_days 必须为非负整数")
	}
	return nil
}
