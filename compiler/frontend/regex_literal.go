package frontend

import (
	"fmt"
	"regexp/syntax"
	"strings"
)

// ParseRegexLiteral 解析 JavaScript/TypeScript 正则字面量（如 `/foo\d+/im`），
// 校验线性时间 RE2 语法与受支持的标志集（仅支持 i/m/s 且不允许重复）。
// 返回规范拆分后的 pattern 与 flags；若非法则返回稳定诊断码与中文说明。
func ParseRegexLiteral(raw string) (pattern, flags, errCode, errMsg string) {
	if len(raw) < 2 || raw[0] != '/' {
		return "", "", "cap.invalid-regex", fmt.Sprintf("正则字面量 %q 格式无效", raw)
	}
	lastSlash := strings.LastIndexByte(raw, '/')
	if lastSlash <= 0 {
		return "", "", "cap.invalid-regex", fmt.Sprintf("正则字面量 %q 缺少结束斜杠", raw)
	}
	pattern = raw[1:lastSlash]
	flags = raw[lastSlash+1:]

	seen := make(map[rune]bool, len(flags))
	for _, r := range flags {
		switch r {
		case 'i', 'm', 's':
			if seen[r] {
				return "", "", "cap.unsupported-regex-flag", fmt.Sprintf("正则字面量 %q 包含重复标志 %q", raw, string(r))
			}
			seen[r] = true
		default:
			return "", "", "cap.unsupported-regex-flag", fmt.Sprintf("正则字面量 %q 包含当前 RE2 引擎不支持的标志 %q（仅支持 i、m、s）", raw, string(r))
		}
	}

	re2Pattern := pattern
	if flags != "" {
		re2Pattern = "(?" + flags + ")" + pattern
	}
	if _, err := syntax.Parse(re2Pattern, syntax.Perl); err != nil {
		return "", "", "cap.invalid-regex", fmt.Sprintf("正则字面量 %q 不符合线性时间 RE2 语法：%v", raw, err)
	}
	return pattern, flags, "", ""
}

// IsRegExpObjectType 报告类型是否为桥接至 @tynel/regex 的内置 RegExp 对象类型。
func IsRegExpObjectType(t *Type) bool {
	if t == nil || t.Kind != KindObject {
		return false
	}
	if t.Name == "RegExp" {
		return true
	}
	hasPattern := false
	hasBrand := false
	for i := range t.Properties {
		switch t.Properties[i].Name {
		case "_pattern":
			hasPattern = t.Properties[i].Type.Kind == KindString
		case "_regexBrand":
			hasBrand = t.Properties[i].Type.Kind == KindString
		}
	}
	return hasPattern && hasBrand
}
