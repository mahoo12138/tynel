package natives

import (
	"fmt"
	"strings"
)

// PatternKind 标识原生绑定签名里的模式节点类别。
type PatternKind string

const (
	PatternBuiltin   PatternKind = "builtin"
	PatternTypeParam PatternKind = "type-param"
	PatternArray     PatternKind = "array"
	PatternList      PatternKind = "list"
)

// TypePattern 表示解析后的原生绑定参数或返回值类型模式，由 compiler/natives
// 统一维护，供标准库检查、能力分析、降低与 NIR 验证共同复用。
type TypePattern struct {
	Kind    PatternKind
	Builtin int
	Name    string
	Element *TypePattern
}

// BuiltinPattern 将内置类型 ID（TypeNumber..TypeString）构造为类型模式。
func BuiltinPattern(id int) TypePattern {
	return TypePattern{Kind: PatternBuiltin, Builtin: id}
}

// ParamPatterns 返回绑定全部参数对应的类型模式列表。
func (b Binding) ParamPatterns() ([]TypePattern, error) {
	if !b.usesSpecs() {
		out := make([]TypePattern, len(b.Params))
		for i, id := range b.Params {
			out[i] = BuiltinPattern(id)
		}
		return out, nil
	}
	out := make([]TypePattern, len(b.ParamSpecs))
	for i, spec := range b.ParamSpecs {
		pat, err := ParsePattern(spec, b.TypeParams, false)
		if err != nil {
			return nil, fmt.Errorf("%s 第 %d 个参数模式 %q：%w", b.ID, i+1, spec, err)
		}
		out[i] = pat
	}
	return out, nil
}

// ResultPattern 返回绑定返回值对应的类型模式。
func (b Binding) ResultPattern() (TypePattern, error) {
	if !b.usesSpecs() {
		return BuiltinPattern(b.Result), nil
	}
	pat, err := ParsePattern(b.ResultSpec, b.TypeParams, true)
	if err != nil {
		return TypePattern{}, fmt.Errorf("%s 返回值模式 %q：%w", b.ID, b.ResultSpec, err)
	}
	return pat, nil
}

// ParsePattern 解析类型模式字符串，支持内置类型、声明的类型参数以及
// array<...> / list<...> 嵌套容器。
func ParsePattern(spec string, typeParams []string, allowVoid bool) (TypePattern, error) {
	s := strings.TrimSpace(spec)
	switch s {
	case "number":
		return BuiltinPattern(TypeNumber), nil
	case "bool":
		return BuiltinPattern(TypeBool), nil
	case "string":
		return BuiltinPattern(TypeString), nil
	case "void":
		if !allowVoid {
			return TypePattern{}, fmt.Errorf("void 不能出现在非返回位置")
		}
		return BuiltinPattern(TypeVoid), nil
	}
	if strings.HasPrefix(s, "array<") && strings.HasSuffix(s, ">") {
		inner := s[len("array<") : len(s)-1]
		elem, err := ParsePattern(inner, typeParams, false)
		if err != nil {
			return TypePattern{}, err
		}
		return TypePattern{Kind: PatternArray, Element: &elem}, nil
	}
	if strings.HasPrefix(s, "list<") && strings.HasSuffix(s, ">") {
		inner := s[len("list<") : len(s)-1]
		elem, err := ParsePattern(inner, typeParams, false)
		if err != nil {
			return TypePattern{}, err
		}
		return TypePattern{Kind: PatternList, Element: &elem}, nil
	}
	for _, name := range typeParams {
		if s == name {
			return TypePattern{Kind: PatternTypeParam, Name: name}, nil
		}
	}
	return TypePattern{}, fmt.Errorf("未识别的类型模式 %q", spec)
}
