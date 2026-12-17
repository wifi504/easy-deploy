package config

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/parser"
)

// Inspect 返回生效的端口和用户文件中显式配置的叶子项数量。
func Inspect(dataDir string) (int, int, error) {
	data, cfg, err := readUserConfig(dataDir)
	if err != nil {
		return 0, 0, err
	}
	var fields map[string]any
	if err := yaml.Unmarshal(data, &fields); err != nil {
		return 0, 0, err
	}
	return cfg.Server.Port, countFields(fields), nil
}

func countFields(fields map[string]any) int {
	count := 0
	for _, value := range fields {
		if children, ok := value.(map[string]any); ok {
			count += countFields(children)
		} else {
			count++
		}
	}
	return count
}

// WithPort 生成仅修改 server.port 的用户配置，由安装事务写入磁盘。
func WithPort(dataDir string, port int) ([]byte, error) {
	if port < 1 || port > 65535 {
		return nil, errors.New("端口必须在 1 到 65535 之间")
	}
	data, cfg, err := readUserConfig(dataDir)
	if err != nil || cfg.Server.Port == port {
		return data, err
	}
	var fields map[string]any
	if err := yaml.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	section := fmt.Sprintf("server:\n  port: %d\n", port)
	if fields == nil {
		if len(bytes.TrimSpace(data)) == 0 {
			return []byte(section), nil
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasPrefix(line, "#") {
				return nil, errors.New("用户配置必须是 YAML 映射才能修改端口")
			}
		}
		return append(data, []byte("\n"+section)...), nil
	}
	doc, err := parser.ParseBytes(data, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	root, _ := yaml.PathString("$")
	server, _ := yaml.PathString("$.server")
	portField, _ := yaml.PathString("$.server.port")
	switch serverFields, exists := fields["server"]; {
	case !exists:
		err = root.MergeFromReader(doc, strings.NewReader(section))
	case serverFields == nil:
		err = server.ReplaceWithReader(doc, strings.NewReader(fmt.Sprintf("port: %d\n", port)))
	default:
		mapping, ok := serverFields.(map[string]any)
		if !ok {
			return nil, errors.New("server 必须是 YAML 映射")
		}
		if _, exists := mapping["port"]; exists {
			err = portField.ReplaceWithReader(doc, strings.NewReader(strconv.Itoa(port)))
		} else {
			err = server.MergeFromReader(doc, strings.NewReader(fmt.Sprintf("port: %d\n", port)))
		}
	}
	if err != nil {
		return nil, err
	}
	result := []byte(doc.String())
	resolved, err := decode(bytes.NewReader(result))
	if err != nil {
		return nil, err
	}
	if resolved.Server.Port != port {
		return nil, errors.New("未能更新 server.port")
	}
	return result, nil
}
