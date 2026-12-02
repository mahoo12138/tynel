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
	PatternList          PatternKind = "list"
	PatternMap           PatternKind = "map"
	PatternSet           PatternKind = "set"
	PatternStringBuilder PatternKind = "stringBuilder"
	PatternBytes         PatternKind = "bytes"
	PatternJsonValue     PatternKind = "jsonValue"
	PatternError         PatternKind = "error"
	PatternPromise       PatternKind = "promise"
	PatternOptional      PatternKind = "optional"
	PatternFunc          PatternKind = "func"
	PatternObject        PatternKind = "object"
)

// PatternField 描述对象模式中的单个有序属性字段。
type PatternField struct {
	Name string
	Type TypePattern
}

// TypePattern 表示解析后的原生绑定参数或返回值类型模式，由 compiler/natives
// 统一维护，供标准库检查、能力分析、降低与 NIR 验证共同复用。
type TypePattern struct {
	Kind    PatternKind
	Builtin int
	Name    string
	Key     *TypePattern
	Element *TypePattern
	Params  []TypePattern
	Result  *TypePattern
	Fields  []PatternField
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
// array<...> / list<...> / map<K,V> / set<T> / optional<T> / fn(...) => R / object{...}。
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
	case "stringBuilder":
		return TypePattern{Kind: PatternStringBuilder}, nil
	case "bytes":
		return TypePattern{Kind: PatternBytes}, nil
	case "jsonValue":
		return TypePattern{Kind: PatternJsonValue}, nil
	case "error":
		return TypePattern{Kind: PatternError}, nil
	}
	if strings.HasPrefix(s, "promise<") && strings.HasSuffix(s, ">") {
		inner := s[len("promise<") : len(s)-1]
		elem, err := ParsePattern(inner, typeParams, true)
		if err != nil {
			return TypePattern{}, err
		}
		return TypePattern{Kind: PatternPromise, Element: &elem}, nil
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
	if strings.HasPrefix(s, "set<") && strings.HasSuffix(s, ">") {
		inner := s[len("set<") : len(s)-1]
		elem, err := ParsePattern(inner, typeParams, false)
		if err != nil {
			return TypePattern{}, err
		}
		return TypePattern{Kind: PatternSet, Element: &elem}, nil
	}
	if strings.HasPrefix(s, "map<") && strings.HasSuffix(s, ">") {
		inner := s[len("map<") : len(s)-1]
		parts, err := splitTopLevel(inner, ',')
		if err != nil {
			return TypePattern{}, err
		}
		if len(parts) != 2 {
			return TypePattern{}, fmt.Errorf("map<K,V> 需要两个类型参数，实际 %d 个", len(parts))
		}
		k, err := ParsePattern(parts[0], typeParams, false)
		if err != nil {
			return TypePattern{}, err
		}
		v, err := ParsePattern(parts[1], typeParams, false)
		if err != nil {
			return TypePattern{}, err
		}
		return TypePattern{Kind: PatternMap, Key: &k, Element: &v}, nil
	}
	if strings.HasPrefix(s, "optional<") && strings.HasSuffix(s, ">") {
		inner := s[len("optional<") : len(s)-1]
		elem, err := ParsePattern(inner, typeParams, false)
		if err != nil {
			return TypePattern{}, err
		}
		return TypePattern{Kind: PatternOptional, Element: &elem}, nil
	}
	if strings.HasPrefix(s, "fn(") {
		return parseFuncPattern(s, typeParams)
	}
	if strings.HasPrefix(s, "object{") && strings.HasSuffix(s, "}") {
		return parseObjectPattern(s[len("object{"):len(s)-1], typeParams)
	}
	for _, name := range typeParams {
		if s == name {
			return TypePattern{Kind: PatternTypeParam, Name: name}, nil
		}
	}
	return TypePattern{}, fmt.Errorf("未识别的类型模式 %q", spec)
}

func parseFuncPattern(spec string, typeParams []string) (TypePattern, error) {
	// 格式：fn(T,T)=>number
	depth := 0
	closeIdx := -1
	for i := 2; i < len(spec); i++ {
		switch spec[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				closeIdx = i
			}
		}
		if closeIdx >= 0 {
			break
		}
	}
	if closeIdx < 0 {
		return TypePattern{}, fmt.Errorf("fn 模式 %q 缺少闭合 ')'", spec)
	}
	rest := strings.TrimSpace(spec[closeIdx+1:])
	if !strings.HasPrefix(rest, "=>") {
		return TypePattern{}, fmt.Errorf("fn 模式 %q 缺少 '=>'", spec)
	}
	paramRaw := strings.TrimSpace(spec[3:closeIdx])
	var params []TypePattern
	if paramRaw != "" {
		parts, err := splitTopLevel(paramRaw, ',')
		if err != nil {
			return TypePattern{}, err
		}
		params = make([]TypePattern, 0, len(parts))
		for _, p := range parts {
			pt, err := ParsePattern(p, typeParams, false)
			if err != nil {
				return TypePattern{}, err
			}
			params = append(params, pt)
		}
	}
	res, err := ParsePattern(rest[2:], typeParams, true)
	if err != nil {
		return TypePattern{}, err
	}
	return TypePattern{Kind: PatternFunc, Params: params, Result: &res}, nil
}

func parseObjectPattern(inner string, typeParams []string) (TypePattern, error) {
	parts, err := splitTopLevel(inner, ',')
	if err != nil {
		return TypePattern{}, err
	}
	if len(parts) == 0 {
		return TypePattern{}, fmt.Errorf("object{} 至少需要一个字段")
	}
	fields := make([]PatternField, 0, len(parts))
	prev := ""
	for _, part := range parts {
		idx := strings.IndexByte(part, ':')
		if idx < 0 {
			return TypePattern{}, fmt.Errorf("object 字段 %q 缺少冒号", part)
		}
		name := strings.TrimSpace(part[:idx])
		if name == "" {
			return TypePattern{}, fmt.Errorf("object 字段缺少名字")
		}
		if prev != "" && name <= prev {
			return TypePattern{}, fmt.Errorf("object 字段 %q 必须按严格升序排列且不重复", name)
		}
		prev = name
		ft, err := ParsePattern(part[idx+1:], typeParams, false)
		if err != nil {
			return TypePattern{}, fmt.Errorf("object 字段 %q：%w", name, err)
		}
		fields = append(fields, PatternField{Name: name, Type: ft})
	}
	return TypePattern{Kind: PatternObject, Fields: fields}, nil
}

// SplitTopLevelArgs 按顶层逗号拆分参数或字段列表（保留 <> 与 {} 内部逗号）。
func SplitTopLevelArgs(raw string) ([]string, error) {
	return splitTopLevel(raw, ',')
}

func splitTopLevel(raw string, sep byte) ([]string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	var out []string
	start := 0
	angle := 0
	brace := 0
	paren := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			angle++
		case '>':
			if angle > 0 {
				angle--
			}
		case '{':
			brace++
		case '}':
			if brace == 0 {
				return nil, fmt.Errorf("模式 %q 多余的 '}'", raw)
			}
			brace--
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case sep:
			if angle == 0 && brace == 0 && paren == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if angle != 0 || brace != 0 || paren != 0 {
		return nil, fmt.Errorf("模式 %q 括号未闭合", raw)
	}
	out = append(out, strings.TrimSpace(s[start:]))
	return out, nil
}
