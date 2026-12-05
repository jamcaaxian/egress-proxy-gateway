// Package rules compiles administrator routing rules without mutating kernel state.
package rules

import (
	"fmt"
	"strings"

	C "github.com/metacubex/mihomo/constant"
	mrules "github.com/metacubex/mihomo/rules"
	"github.com/metacubex/mihomo/rules/common"
)

// Compile accepts one Clash-style rule per line.
func Compile(text string, targets map[string]bool) ([]C.Rule, error) {
	var compiled []C.Rule
	for index, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		tp, payload, target, params := common.ParseRulePayload(line, true)
		if !targets[target] {
			return nil, fmt.Errorf("第 %d 行引用了不存在的节点或策略", index+1)
		}
		if tp == "RULE-SET" || tp == "SUB-RULE" {
			return nil, fmt.Errorf("第 %d 行引用了网关未配置的规则集", index+1)
		}
		rule, err := mrules.ParseRule(tp, payload, target, params, nil)
		if err != nil {
			return nil, fmt.Errorf("第 %d 行规则无效: %w", index+1, err)
		}
		compiled = append(compiled, rule)
	}
	return compiled, nil
}
