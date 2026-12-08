package app

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/wifi504/easy-deploy/internal/model"
)

var variableReference = regexp.MustCompile(`\$\{env\.([A-Za-z_][A-Za-z0-9_]*)\}`)

// Expansion is a single string substitution pass, never shell evaluation.
func expandService(service model.Service) (model.Service, error) {
	values := make(map[string]string, len(service.Variables))
	for _, variable := range service.Variables {
		if _, duplicate := values[variable.Name]; duplicate {
			return service, fmt.Errorf("变量重复: %s", variable.Name)
		}
		values[variable.Name] = variable.Value
	}
	var missing string
	expand := func(value string) string {
		return variableReference.ReplaceAllStringFunc(value, func(match string) string {
			name := strings.TrimSuffix(strings.TrimPrefix(match, "${env."), "}")
			if replacement, ok := values[name]; ok {
				return replacement
			}
			missing = name
			return match
		})
	}
	service.Target = expand(service.Target)
	if missing != "" {
		return service, fmt.Errorf("未定义变量: %s", missing)
	}
	return service, nil
}
