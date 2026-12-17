package version

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var embedded string

// Current 返回构建时嵌入的 Easy Deploy 版本。
func Current() string {
	return strings.TrimSpace(embedded)
}
