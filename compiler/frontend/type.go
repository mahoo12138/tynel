package frontend

import (
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// Kind 是类型摘要的类别。标量直接对应值类型；object、array、tuple、function、
// named、ref 等结构化类别描述类型之间的关系，不代表后端已经能表示它们。尚未归类
// 的类型统一为 other。
type Kind string

const (
	KindNumber        Kind = "number"
	KindBoolean       Kind = "boolean"
	KindString        Kind = "string"
	KindVoid          Kind = "void"
	KindAny           Kind = "any"
	KindUnknown       Kind = "unknown"
	KindObject        Kind = "object"
	KindArray         Kind = "array"
	KindList          Kind = "list"
	KindMap           Kind = "map"
	KindSet           Kind = "set"
	KindStringBuilder Kind = "stringBuilder"
	KindBytes         Kind = "bytes"
	KindError         Kind = "error"
	KindPromise       Kind = "promise"
	KindGenerator      Kind = "generator"
	KindAsyncGenerator Kind = "async-generator"
	KindTuple         Kind = "tuple"
	KindFunction      Kind = "function"
	KindConstructor   Kind = "constructor"
	KindNamed         Kind = "named"
	KindRef           Kind = "ref"
	KindUnion         Kind = "union"
	KindIntersection  Kind = "intersection"
	KindNull          Kind = "null"
	KindUndefined     Kind = "undefined"
	KindNever         Kind = "never"
	KindBigInt          Kind = "bigint"
	KindSymbol          Kind = "symbol"
	KindTypeParameter   Kind = "type-parameter"
	KindInterface       Kind = "interface"
	KindConditional     Kind = "conditional"
	KindInfer           Kind = "infer"
	KindMapped          Kind = "mapped"
	KindKeyOf           Kind = "keyof"
	KindIndexedAccess   Kind = "indexed-access"
	KindTemplateLiteral Kind = "template-literal"
	KindNonPrimitive    Kind = "non-primitive"
	KindRest            Kind = "rest"
	KindOther           Kind = "other"
)

// valid 报告类别是否在允许集合内。校验按枚举比较，不做字符串规整。
func (k Kind) valid() bool {
	switch k {
	case KindNumber, KindBoolean, KindString, KindVoid, KindAny, KindUnknown,
		KindObject, KindArray, KindList, KindMap, KindSet, KindStringBuilder, KindBytes, KindError, KindPromise, KindGenerator, KindAsyncGenerator, KindTuple, KindFunction, KindConstructor, KindNamed, KindRef,
		KindUnion, KindIntersection, KindNull, KindUndefined, KindNever,
		KindBigInt, KindSymbol, KindTypeParameter, KindInterface,
		KindConditional, KindInfer, KindMapped, KindKeyOf, KindIndexedAccess, KindTemplateLiteral, KindNonPrimitive, KindRest,
		KindOther:
		return true
	}
	return false
}

// Type 是类型摘要。字段按 Kind 取用，未使用的字段保持零值。
//
// 它不是 TypeScript 类型系统的完整复刻：只保存能力检查、诊断和后续语义设计
// 需要的结构。例如 object 保存属性名与可选性，array 保存元素类型，function
// 保存参数与返回值，named 保存类型名与类型实参，ref 指向 Facts.TypeTable 中的
// 递归类型条目。上游 *checker.Type 不会出现在这里，所以事实在会话关闭后仍然可读。
type Type struct {
	Kind          Kind       `json:"kind"`
	Name          string     `json:"name,omitempty"`
	Literal       string     `json:"literal,omitempty"`
	HasLiteral    bool       `json:"hasLiteral,omitempty"`
	LiteralValues []string   `json:"literalValues,omitempty"`
	Ref           int        `json:"ref,omitempty"`
	Constraint    *Type      `json:"constraint,omitempty"`
	TypeArgs      []Type     `json:"typeArgs,omitempty"`
	Members       []Type     `json:"members,omitempty"`
	Key           *Type      `json:"key,omitempty"`
	Element       *Type      `json:"element,omitempty"`
	Elements      []Type     `json:"elements,omitempty"`
	Properties          []Property  `json:"properties,omitempty"`
	Methods             []Property  `json:"methods,omitempty"`
	Params              []Field     `json:"params,omitempty"`
	Result              *Type       `json:"result,omitempty"`
	ConstructSignatures []Signature `json:"constructSignatures,omitempty"`
	CallSignatures      []Signature `json:"callSignatures,omitempty"`
	CheckType     *Type      `json:"checkType,omitempty"`
	ExtendsType   *Type      `json:"extendsType,omitempty"`
	TrueType      *Type      `json:"trueType,omitempty"`
	FalseType     *Type      `json:"falseType,omitempty"`
	TypeParam     string     `json:"typeParam,omitempty"`
	NameType      *Type      `json:"nameType,omitempty"`
	ReadonlyMod   string     `json:"readonlyMod,omitempty"`
	OptionalMod   string     `json:"optionalMod,omitempty"`
	TemplateTexts []string   `json:"templateTexts,omitempty"`
	TemplateTypes []Type     `json:"templateTypes,omitempty"`
}

// IsLiteral 报告该类型是否携带显式字面量值（空字符串字面量 "" 依赖 HasLiteral 区分普通 string）。
func (t *Type) IsLiteral() bool {
	return t != nil && (t.HasLiteral || t.Literal != "")
}

// StringLiteral 构造带显式字面量标记的字符串字面量类型（支持空字符串 ""）。
func StringLiteral(v string) Type {
	return Type{Kind: KindString, Literal: v, HasLiteral: true}
}

// NumberLiteral 构造带显式字面量标记的数字字面量类型。
func NumberLiteral(v string) Type {
	return Type{Kind: KindNumber, Literal: v, HasLiteral: true}
}

// BooleanLiteral 构造带显式字面量标记的布尔字面量类型。
func BooleanLiteral(v bool) Type {
	lit := "false"
	if v {
		lit = "true"
	}
	return Type{Kind: KindBoolean, Literal: lit, HasLiteral: true}
}

// Property 是对象类型的一个属性。Optional 保留源码里的 `?` 或联合了
// undefined 的可选性；Readonly 保留 `readonly` 修饰符与 `Readonly<T>` 映射语义。
type Property struct {
	Name     string `json:"name"`
	Optional bool   `json:"optional,omitempty"`
	Readonly bool   `json:"readonly,omitempty"`
	Type     Type   `json:"type"`
}

// Field 是函数类型的一个参数。Name 可能为空，例如 `(number) => string`。
type Field struct {
	Name       string `json:"name,omitempty"`
	Optional   bool   `json:"optional,omitempty"`
	HasDefault bool   `json:"hasDefault,omitempty"`
	Rest       bool   `json:"rest,omitempty"`
	Type       Type   `json:"type"`
}

// Signature 描述构造签名或调用签名（支持多构造重载、abstract 与泛型签名）。
type Signature struct {
	Abstract   bool     `json:"abstract,omitempty"`
	TypeParams []string `json:"typeParams,omitempty"`
	Params     []Field  `json:"params,omitempty"`
	Result     *Type    `json:"result,omitempty"`
}

// String 返回用于诊断的紧凑类型描述。它只用于人类可读输出，不参与类型判定。
func (t Type) String() string { return typeString(&t, 0) }

func typeString(t *Type, depth int) string {
	if t == nil {
		return "missing"
	}
	if depth > 4 {
		return string(t.Kind)
	}
	switch t.Kind {
	case KindRef:
		if t.Name != "" {
			return t.Name
		}
		return fmt.Sprintf("#%d", t.Ref)
	case KindNamed:
		if len(t.TypeArgs) == 0 {
			if t.Name == "" {
				return "named"
			}
			return t.Name
		}
		return t.Name + "<" + joinTypes(t.TypeArgs, depth+1, ", ") + ">"
	case KindArray:
		if t.Element == nil {
			return "array"
		}
		return typeString(t.Element, depth+1) + "[]"
	case KindList:
		if t.Element == nil {
			return "List"
		}
		return "List<" + typeString(t.Element, depth+1) + ">"
	case KindMap:
		if t.Key == nil || t.Element == nil {
			return "Map"
		}
		return "Map<" + typeString(t.Key, depth+1) + ", " + typeString(t.Element, depth+1) + ">"
	case KindSet:
		if t.Element == nil {
			return "Set"
		}
		return "Set<" + typeString(t.Element, depth+1) + ">"
	case KindStringBuilder:
		return "StringBuilder"
	case KindBytes:
		return "Bytes"
	case KindError:
		return "Error"
	case KindPromise:
		if t.Element == nil {
			return "Promise"
		}
		return "Promise<" + typeString(t.Element, depth+1) + ">"
	case KindGenerator:
		if t.Element == nil {
			return "Generator"
		}
		return "Generator<" + typeString(t.Element, depth+1) + ">"
	case KindAsyncGenerator:
		if t.Element == nil {
			return "AsyncGenerator"
		}
		return "AsyncGenerator<" + typeString(t.Element, depth+1) + ">"
	case KindTuple:
		return "[" + joinTypes(t.Elements, depth+1, ", ") + "]"
	case KindUnion:
		return joinTypes(t.Members, depth+1, " | ")
	case KindIntersection:
		return joinTypes(t.Members, depth+1, " & ")
	case KindFunction:
		return "(" + joinFields(t.Params, depth+1) + ") => " + typeString(t.Result, depth+1)
	case KindConstructor:
		if len(t.ConstructSignatures) > 0 {
			s := &t.ConstructSignatures[0]
			prefix := "new "
			if s.Abstract {
				prefix = "abstract new "
			}
			return prefix + "(" + joinFields(s.Params, depth+1) + ") => " + typeString(s.Result, depth+1)
		}
		return "new (" + joinFields(t.Params, depth+1) + ") => " + typeString(t.Result, depth+1)
	case KindObject:
		if t.Name != "" {
			return t.Name
		}
		return "{...}"
	case KindTypeParameter:
		if t.Name != "" {
			return t.Name
		}
		return "type-parameter"
	case KindConditional:
		return typeString(t.CheckType, depth+1) + " extends " + typeString(t.ExtendsType, depth+1) + " ? " + typeString(t.TrueType, depth+1) + " : " + typeString(t.FalseType, depth+1)
	case KindInfer:
		if t.Constraint != nil {
			return "infer " + t.Name + " extends " + typeString(t.Constraint, depth+1)
		}
		return "infer " + t.Name
	case KindMapped:
		prefix := ""
		if t.ReadonlyMod == "+" {
			prefix = "readonly "
		} else if t.ReadonlyMod == "-" {
			prefix = "-readonly "
		}
		opt := ""
		if t.OptionalMod == "+" {
			opt = "?"
		} else if t.OptionalMod == "-" {
			opt = "-?"
		}
		asPart := ""
		if t.NameType != nil {
			asPart = " as " + typeString(t.NameType, depth+1)
		}
		return "{ " + prefix + "[" + t.TypeParam + " in " + typeString(t.Constraint, depth+1) + asPart + "]" + opt + ": " + typeString(t.Element, depth+1) + " }"
	case KindKeyOf:
		return "keyof " + typeString(t.Element, depth+1)
	case KindIndexedAccess:
		return typeString(t.Element, depth+1) + "[" + typeString(t.Key, depth+1) + "]"
	case KindTemplateLiteral:
		var sb strings.Builder
		sb.WriteByte('`')
		for i, txt := range t.TemplateTexts {
			sb.WriteString(txt)
			if i < len(t.TemplateTypes) {
				sb.WriteString("${")
				sb.WriteString(typeString(&t.TemplateTypes[i], depth+1))
				sb.WriteByte('}')
			}
		}
		sb.WriteByte('`')
		return sb.String()
	case KindNonPrimitive:
		return "object"
	case KindRest:
		return "..." + typeString(t.Element, depth+1)
	default:
		return string(t.Kind)
	}
}

func joinTypes(items []Type, depth int, sep string) string {
	parts := make([]string, 0, len(items))
	for i := range items {
		parts = append(parts, typeString(&items[i], depth))
	}
	return strings.Join(parts, sep)
}

func joinFields(items []Field, depth int) string {
	parts := make([]string, 0, len(items))
	for i := range items {
		field := &items[i]
		prefix := ""
		if field.Name != "" {
			prefix = field.Name + ": "
		}
		suffix := ""
		if field.Optional {
			suffix = "?"
		}
		parts = append(parts, prefix+typeString(&field.Type, depth)+suffix)
	}
	return strings.Join(parts, ", ")
}

// ResolveType 沿 KindRef（类型表引用）和 KindNamed（别名/接口）找到结构化摘要。
// 接口和类型别名只活在类型空间，属性访问、结构比较和 NIR 类型表都需要看到它们
// 背后的对象、数组或函数形状。解析有环与深度保护；退化环或缺失条目时返回原类型。
func (f *Facts) ResolveType(t *Type) *Type {
	return f.resolveType(t, 0, nil)
}

func (f *Facts) resolveType(t *Type, depth int, seenRef map[int]bool) *Type {
	if t == nil || depth >= maxTypeDepth {
		return t
	}
	if t.Kind == KindRef {
		if f == nil || t.Ref <= 0 || seenRef[t.Ref] {
			return t
		}
		if seenRef == nil {
			seenRef = make(map[int]bool)
		}
		seenRef[t.Ref] = true
		if entry, ok := f.TypeByRef(t.Ref); ok {
			return f.resolveType(entry, depth+1, seenRef)
		}
		return t
	}
	if t.Kind != KindNamed || t.Name == "" || f == nil {
		return t
	}
	if aliasType, ok := f.AliasType(t.Name); ok {
		return f.resolveType(aliasType, depth+1, seenRef)
	}
	return t
}

// FlattenIntersection 将对象交叉类型（如 A & B）展平为单一规范化的 KindObject。
// 同名属性要求类型等价（或一侧可选一侧必填时取必填），存在非对象成员或属性冲突时返回错误。
func (f *Facts) FlattenIntersection(t *Type) (*Type, error) {
	return f.flattenIntersection(t, 0)
}

func (f *Facts) flattenIntersection(t *Type, depth int) (*Type, error) {
	if t == nil {
		return nil, fmt.Errorf("缺少类型摘要")
	}
	if depth > maxTypeDepth {
		return nil, fmt.Errorf("交叉类型嵌套超过 %d 层", maxTypeDepth)
	}
	r := f.ResolveType(t)
	if r == nil {
		return nil, fmt.Errorf("缺少类型摘要")
	}
	if r.Kind != KindIntersection {
		return r, nil
	}
	merged := make(map[string]Property)
	var order []string
	for i := range r.Members {
		m, err := f.flattenIntersection(&r.Members[i], depth+1)
		if err != nil {
			return nil, err
		}
		if m == nil || m.Kind != KindObject {
			return nil, fmt.Errorf("交叉类型成员 %s 不是对象类型，无法展平", m.String())
		}
		for _, p := range m.Properties {
			existing, ok := merged[p.Name]
			if !ok {
				merged[p.Name] = p
				order = append(order, p.Name)
				continue
			}
			if !f.SameType(&existing.Type, &p.Type) {
				return nil, fmt.Errorf("交叉类型属性 %q 类型冲突：%s 与 %s", p.Name, existing.Type.String(), p.Type.String())
			}
			existing.Optional = existing.Optional && p.Optional
			merged[p.Name] = existing
		}
	}
	props := make([]Property, 0, len(order))
	for _, name := range order {
		props = append(props, merged[name])
	}
	return &Type{Kind: KindObject, Properties: props}, nil
}

// SameType 按结构比较两个类型摘要，忽略命名类型的名字。不含 TypeTable 上下文，
// 仅适用于无 KindRef 的非递归类型；带递归类型时请使用 Facts.SameType。
func SameType(a, b *Type) bool {
	return (*Facts)(nil).SameTypeSubst(a, nil, b, nil)
}

// SameType 在 Facts.TypeTable 上下文中以协归纳方式比较两个类型摘要是否结构等价。
// 支持跨模块合并后不同 Ref ID 的同构递归类型。
func (f *Facts) SameType(a, b *Type) bool {
	return f.SameTypeSubst(a, nil, b, nil)
}

type samePair struct {
	ptrA   *Type
	ptrB   *Type
	substA bool
	substB bool
}

// SameTypeSubst 在可选类型参数替换下以协归纳方式比较两个类型摘要是否结构等价。
// 用于泛型函数内递归泛型类型（如 TreeNode<T>[T=number]）与具体递归类型（TreeNode<number>）的等价判定。
func (f *Facts) SameTypeSubst(a *Type, substA map[string]Type, b *Type, substB map[string]Type) bool {
	return f.sameTypeSubst(a, substA, b, substB, make(map[samePair]bool), 0)
}

func (f *Facts) unwrapForSame(t *Type, subst map[string]Type) (*Type, map[string]Type, int) {
	ref := 0
	var seenRef map[int]bool
	for steps := 0; steps < maxTypeDepth && t != nil; steps++ {
		if t.Kind == KindTypeParameter && len(subst) > 0 {
			if bound, ok := subst[t.Name]; ok {
				cp := bound
				t = &cp
				subst = nil
				continue
			}
			break
		}
		if t.Kind == KindRef {
			if f == nil || t.Ref <= 0 || seenRef[t.Ref] {
				break
			}
			if ref == 0 {
				ref = t.Ref
			}
			if seenRef == nil {
				seenRef = make(map[int]bool)
			}
			seenRef[t.Ref] = true
			if entry, ok := f.TypeByRef(t.Ref); ok {
				t = entry
				continue
			}
			break
		}
		if t.Kind == KindNamed && t.Name != "" && f != nil {
			resolved := f.resolveType(t, 0, seenRef)
			if resolved != t {
				t = resolved
				continue
			}
		}
		break
	}
	return t, subst, ref
}

func (f *Facts) sameTypeSubst(a *Type, substA map[string]Type, b *Type, substB map[string]Type, seen map[samePair]bool, depth int) bool {
	if a == nil || b == nil {
		return a == b
	}
	if depth > maxTypeDepth*2 {
		return false
	}
	ua, sa, _ := f.unwrapForSame(a, substA)
	ub, sb, _ := f.unwrapForSame(b, substB)
	if ua == nil || ub == nil {
		return ua == ub
	}
	if ua.Kind == KindIntersection {
		if flat, err := f.FlattenIntersection(ua); err == nil && flat != nil {
			ua = flat
		}
	}
	if ub.Kind == KindIntersection {
		if flat, err := f.FlattenIntersection(ub); err == nil && flat != nil {
			ub = flat
		}
	}
	if ua.Kind != ub.Kind {
		return false
	}
	switch ua.Kind {
	case KindObject, KindArray, KindList, KindMap, KindSet, KindPromise, KindGenerator, KindAsyncGenerator, KindTuple, KindUnion, KindIntersection, KindFunction, KindConstructor:
		key := samePair{ptrA: ua, ptrB: ub, substA: len(sa) > 0, substB: len(sb) > 0}
		if seen[key] {
			return true
		}
		seen[key] = true
	}
	if ua.Kind != ub.Kind {
		return false
	}
	switch ua.Kind {
	case KindObject:
		if len(ua.Properties) != len(ub.Properties) {
			return false
		}
		var ubProps map[string]*Property
		if len(ub.Properties) > 8 {
			ubProps = make(map[string]*Property, len(ub.Properties))
			for i := range ub.Properties {
				ubProps[ub.Properties[i].Name] = &ub.Properties[i]
			}
		}
		for i := range ua.Properties {
			prop := &ua.Properties[i]
			var other *Property
			var ok bool
			if ubProps != nil {
				other, ok = ubProps[prop.Name]
			} else {
				other, ok = propertyOf(ub, prop.Name)
			}
			if !ok || prop.Optional != other.Optional || !f.sameTypeSubst(&prop.Type, sa, &other.Type, sb, seen, depth+1) {
				return false
			}
		}
		return true
	case KindArray, KindList, KindSet, KindPromise, KindGenerator, KindAsyncGenerator:
		return f.sameTypeSubst(ua.Element, sa, ub.Element, sb, seen, depth+1)
	case KindMap:
		return f.sameTypeSubst(ua.Key, sa, ub.Key, sb, seen, depth+1) && f.sameTypeSubst(ua.Element, sa, ub.Element, sb, seen, depth+1)
	case KindTuple:
		return f.sameTypeListSubst(ua.Elements, sa, ub.Elements, sb, seen, depth)
	case KindUnion:
		if len(ua.Members) != len(ub.Members) {
			return false
		}
		if f.sameTypeListSubst(ua.Members, sa, ub.Members, sb, seen, depth) {
			return true
		}
		// 多成员联合在成员顺序不同时也视为结构等价（双射匹配）。
		used := make([]bool, len(ub.Members))
		for i := range ua.Members {
			matched := false
			for j := range ub.Members {
				if !used[j] && f.sameTypeSubst(&ua.Members[i], sa, &ub.Members[j], sb, seen, depth+1) {
					used[j] = true
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
		return true
	case KindIntersection:
		return f.sameTypeListSubst(ua.Members, sa, ub.Members, sb, seen, depth)
	case KindFunction:
		if !f.sameTypeSubst(ua.Result, sa, ub.Result, sb, seen, depth+1) || len(ua.Params) != len(ub.Params) {
			return false
		}
		for i := range ua.Params {
			if ua.Params[i].Optional != ub.Params[i].Optional || ua.Params[i].Rest != ub.Params[i].Rest || !f.sameTypeSubst(&ua.Params[i].Type, sa, &ub.Params[i].Type, sb, seen, depth+1) {
				return false
			}
		}
		return true
	case KindConstructor:
		if len(ua.ConstructSignatures) != len(ub.ConstructSignatures) {
			return false
		}
		for si := range ua.ConstructSignatures {
			saSig, sbSig := &ua.ConstructSignatures[si], &ub.ConstructSignatures[si]
			if saSig.Abstract != sbSig.Abstract || len(saSig.Params) != len(sbSig.Params) || !f.sameTypeSubst(saSig.Result, sa, sbSig.Result, sb, seen, depth+1) {
				return false
			}
			for i := range saSig.Params {
				if saSig.Params[i].Optional != sbSig.Params[i].Optional || saSig.Params[i].Rest != sbSig.Params[i].Rest || !f.sameTypeSubst(&saSig.Params[i].Type, sa, &sbSig.Params[i].Type, sb, seen, depth+1) {
					return false
				}
			}
		}
		return true
	case KindNamed, KindTypeParameter:
		return ua.Name == ub.Name
	case KindRef:
		return ua.Ref == ub.Ref
	case KindConditional:
		return f.sameTypeSubst(ua.CheckType, sa, ub.CheckType, sb, seen, depth+1) &&
			f.sameTypeSubst(ua.ExtendsType, sa, ub.ExtendsType, sb, seen, depth+1) &&
			f.sameTypeSubst(ua.TrueType, sa, ub.TrueType, sb, seen, depth+1) &&
			f.sameTypeSubst(ua.FalseType, sa, ub.FalseType, sb, seen, depth+1)
	case KindInfer:
		return ua.Name == ub.Name && f.sameTypeSubst(ua.Constraint, sa, ub.Constraint, sb, seen, depth+1)
	case KindMapped:
		return ua.TypeParam == ub.TypeParam &&
			ua.ReadonlyMod == ub.ReadonlyMod &&
			ua.OptionalMod == ub.OptionalMod &&
			f.sameTypeSubst(ua.Constraint, sa, ub.Constraint, sb, seen, depth+1) &&
			f.sameTypeSubst(ua.NameType, sa, ub.NameType, sb, seen, depth+1) &&
			f.sameTypeSubst(ua.Element, sa, ub.Element, sb, seen, depth+1)
	case KindKeyOf, KindRest:
		return f.sameTypeSubst(ua.Element, sa, ub.Element, sb, seen, depth+1)
	case KindIndexedAccess:
		return f.sameTypeSubst(ua.Element, sa, ub.Element, sb, seen, depth+1) &&
			f.sameTypeSubst(ua.Key, sa, ub.Key, sb, seen, depth+1)
	case KindTemplateLiteral:
		if len(ua.TemplateTexts) != len(ub.TemplateTexts) {
			return false
		}
		for i := range ua.TemplateTexts {
			if ua.TemplateTexts[i] != ub.TemplateTexts[i] {
				return false
			}
		}
		return f.sameTypeListSubst(ua.TemplateTypes, sa, ub.TemplateTypes, sb, seen, depth)
	}
	return true
}

func (f *Facts) sameTypeListSubst(a []Type, substA map[string]Type, b []Type, substB map[string]Type, seen map[samePair]bool, depth int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !f.sameTypeSubst(&a[i], substA, &b[i], substB, seen, depth+1) {
			return false
		}
	}
	return true
}

func propertyOf(t *Type, name string) (*Property, bool) {
	for i := range t.Properties {
		if t.Properties[i].Name == name {
			return &t.Properties[i], true
		}
	}
	return nil, false
}

// RemapTypeRefs 将类型摘要中所有 KindRef 的 Ref ID 平移 offset，返回新副本。
func RemapTypeRefs(t Type, offset int) Type {
	if offset == 0 {
		return t
	}
	out := t
	if out.Kind == KindRef && out.Ref > 0 {
		out.Ref += offset
	}
	if t.Constraint != nil {
		c := RemapTypeRefs(*t.Constraint, offset)
		out.Constraint = &c
	}
	if t.Key != nil {
		k := RemapTypeRefs(*t.Key, offset)
		out.Key = &k
	}
	if t.Element != nil {
		el := RemapTypeRefs(*t.Element, offset)
		out.Element = &el
	}
	if len(t.TypeArgs) > 0 {
		out.TypeArgs = make([]Type, len(t.TypeArgs))
		for i := range t.TypeArgs {
			out.TypeArgs[i] = RemapTypeRefs(t.TypeArgs[i], offset)
		}
	}
	if len(t.Members) > 0 {
		out.Members = make([]Type, len(t.Members))
		for i := range t.Members {
			out.Members[i] = RemapTypeRefs(t.Members[i], offset)
		}
	}
	if len(t.Elements) > 0 {
		out.Elements = make([]Type, len(t.Elements))
		for i := range t.Elements {
			out.Elements[i] = RemapTypeRefs(t.Elements[i], offset)
		}
	}
	if len(t.Properties) > 0 {
		out.Properties = make([]Property, len(t.Properties))
		for i := range t.Properties {
			out.Properties[i] = t.Properties[i]
			out.Properties[i].Type = RemapTypeRefs(t.Properties[i].Type, offset)
		}
	}
	if len(t.Methods) > 0 {
		out.Methods = make([]Property, len(t.Methods))
		for i := range t.Methods {
			out.Methods[i] = t.Methods[i]
			out.Methods[i].Type = RemapTypeRefs(t.Methods[i].Type, offset)
		}
	}
	if len(t.Params) > 0 {
		out.Params = make([]Field, len(t.Params))
		for i := range t.Params {
			out.Params[i] = t.Params[i]
			out.Params[i].Type = RemapTypeRefs(t.Params[i].Type, offset)
		}
	}
	if t.Result != nil {
		res := RemapTypeRefs(*t.Result, offset)
		out.Result = &res
	}
	if len(t.ConstructSignatures) > 0 {
		out.ConstructSignatures = remapSignatures(t.ConstructSignatures, offset)
	}
	if len(t.CallSignatures) > 0 {
		out.CallSignatures = remapSignatures(t.CallSignatures, offset)
	}
	if t.CheckType != nil {
		v := RemapTypeRefs(*t.CheckType, offset)
		out.CheckType = &v
	}
	if t.ExtendsType != nil {
		v := RemapTypeRefs(*t.ExtendsType, offset)
		out.ExtendsType = &v
	}
	if t.TrueType != nil {
		v := RemapTypeRefs(*t.TrueType, offset)
		out.TrueType = &v
	}
	if t.FalseType != nil {
		v := RemapTypeRefs(*t.FalseType, offset)
		out.FalseType = &v
	}
	if t.NameType != nil {
		v := RemapTypeRefs(*t.NameType, offset)
		out.NameType = &v
	}
	if len(t.TemplateTypes) > 0 {
		out.TemplateTypes = make([]Type, len(t.TemplateTypes))
		for i := range t.TemplateTypes {
			out.TemplateTypes[i] = RemapTypeRefs(t.TemplateTypes[i], offset)
		}
	}
	return out
}

func remapSignatures(sigs []Signature, offset int) []Signature {
	out := make([]Signature, len(sigs))
	for i := range sigs {
		out[i] = sigs[i]
		if len(sigs[i].Params) > 0 {
			out[i].Params = make([]Field, len(sigs[i].Params))
			for j := range sigs[i].Params {
				out[i].Params[j] = sigs[i].Params[j]
				out[i].Params[j].Type = RemapTypeRefs(sigs[i].Params[j].Type, offset)
			}
		}
		if sigs[i].Result != nil {
			res := RemapTypeRefs(*sigs[i].Result, offset)
			out[i].Result = &res
		}
	}
	return out
}

// RemapTypePtrRefs 是 RemapTypeRefs 的指针便捷版本。
func RemapTypePtrRefs(t *Type, offset int) *Type {
	if t == nil || offset == 0 {
		return t
	}
	cp := RemapTypeRefs(*t, offset)
	return &cp
}

// 类型摘要的递归预算。事实来自前端，深度和节点数必须由调用方兜底，避免一段
// 异常深的类型让校验或诊断爆栈。
const (
	maxTypeDepth = 32
	maxTypeNodes = 4096
)

// validateType 检查类型摘要的结构完整性。它不做类型检查，只回答「这份摘要
// 自己讲得通吗」：类别是否认识、结构化类别要求的关键字段是否存在、KindRef 是否
// 指向合法的类型表条目、子类型是否也在预算内。
func (f *Facts) validateType(t *Type, path string, depth int, nodes *int, typeTableIDs map[int]bool) error {
	if t == nil {
		return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 缺少类型摘要", path)
	}
	if depth > maxTypeDepth {
		return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的类型摘要超过 %d 层", path, maxTypeDepth)
	}
	*nodes++
	if *nodes > maxTypeNodes {
		return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的类型摘要超过 %d 个节点", path, maxTypeNodes)
	}
	if !t.Kind.valid() {
		return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的类型类别 %q 不认识", path, t.Kind)
	}

	switch t.Kind {
	case KindRef:
		if t.Ref <= 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的 ref 类型缺少有效编号 %d", path, t.Ref)
		}
		if !typeTableIDs[t.Ref] {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的 ref 类型指向不存在的类型表条目 %d", path, t.Ref)
		}
		return nil
	case KindNamed, KindTypeParameter:
		if t.Name == "" {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的 %s 类型缺少名字", path, t.Kind)
		}
	case KindArray:
		if t.Element == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的数组类型缺少元素类型", path)
		}
	case KindList:
		if t.Element == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的列表类型缺少元素类型", path)
		}
	case KindMap:
		if t.Key == nil || t.Element == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的映射类型缺少键或值类型", path)
		}
	case KindSet:
		if t.Element == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的集合类型缺少元素类型", path)
		}
	case KindPromise:
		if t.Element == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的 Promise 类型缺少元素类型", path)
		}
	case KindGenerator:
		if t.Element == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的 Generator 类型缺少元素类型", path)
		}
	case KindAsyncGenerator:
		if t.Element == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的 AsyncGenerator 类型缺少元素类型", path)
		}
	case KindTuple:
		if len(t.Elements) == 0 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的元组类型缺少元素", path)
		}
	case KindUnion, KindIntersection:
		if len(t.Members) < 2 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的 %s 类型至少需要两个成员", path, t.Kind)
		}
	case KindFunction:
		if t.Result == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的函数类型缺少返回类型", path)
		}
	case KindConstructor:
		if len(t.ConstructSignatures) == 0 && t.Result == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的构造器类型缺少构造签名或返回类型", path)
		}
	case KindConditional:
		if t.CheckType == nil || t.ExtendsType == nil || t.TrueType == nil || t.FalseType == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的条件类型缺少必要分支", path)
		}
	case KindInfer:
		if t.Name == "" {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的 infer 类型缺少类型变量名", path)
		}
	case KindMapped:
		if t.TypeParam == "" || t.Constraint == nil || t.Element == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的映射类型缺少键参数、约束或值类型", path)
		}
	case KindKeyOf, KindRest:
		if t.Element == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的 %s 类型缺少目标类型", path, t.Kind)
		}
	case KindIndexedAccess:
		if t.Element == nil || t.Key == nil {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的索引访问类型缺少对象或键类型", path)
		}
	case KindTemplateLiteral:
		if len(t.TemplateTexts) != len(t.TemplateTypes)+1 {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s 的模板字面量类型文本段与插值数量不匹配", path)
		}
	}

	if t.Constraint != nil {
		if err := f.validateType(t.Constraint, path+".constraint", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	if t.Key != nil {
		if err := f.validateType(t.Key, path+".key", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	if t.Element != nil {
		if err := f.validateType(t.Element, path+".element", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	for i := range t.TypeArgs {
		if err := f.validateType(&t.TypeArgs[i], path+".typeArgs[]", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	for i := range t.Members {
		if err := f.validateType(&t.Members[i], path+".members[]", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	for i := range t.Elements {
		if err := f.validateType(&t.Elements[i], path+".elements[]", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	for i := range t.Properties {
		prop := &t.Properties[i]
		if prop.Name == "" {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s.properties[] 缺少属性名", path)
		}
		if err := f.validateType(&prop.Type, path+".properties."+prop.Name, depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	for i := range t.Methods {
		m := &t.Methods[i]
		if m.Name == "" {
			return diagnostic.New(diagnostic.Internal, "facts.bad-type", "%s.methods[] 缺少方法名", path)
		}
		if err := f.validateType(&m.Type, path+".methods."+m.Name, depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	for i := range t.Params {
		if err := f.validateType(&t.Params[i].Type, path+".params[]", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	if t.Result != nil {
		if err := f.validateType(t.Result, path+".result", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	for i := range t.ConstructSignatures {
		sig := &t.ConstructSignatures[i]
		for j := range sig.Params {
			if err := f.validateType(&sig.Params[j].Type, path+".constructSignatures[].params[]", depth+1, nodes, typeTableIDs); err != nil {
				return err
			}
		}
		if sig.Result != nil {
			if err := f.validateType(sig.Result, path+".constructSignatures[].result", depth+1, nodes, typeTableIDs); err != nil {
				return err
			}
		}
	}
	for i := range t.CallSignatures {
		sig := &t.CallSignatures[i]
		for j := range sig.Params {
			if err := f.validateType(&sig.Params[j].Type, path+".callSignatures[].params[]", depth+1, nodes, typeTableIDs); err != nil {
				return err
			}
		}
		if sig.Result != nil {
			if err := f.validateType(sig.Result, path+".callSignatures[].result", depth+1, nodes, typeTableIDs); err != nil {
				return err
			}
		}
	}
	if t.CheckType != nil {
		if err := f.validateType(t.CheckType, path+".checkType", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	if t.ExtendsType != nil {
		if err := f.validateType(t.ExtendsType, path+".extendsType", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	if t.TrueType != nil {
		if err := f.validateType(t.TrueType, path+".trueType", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	if t.FalseType != nil {
		if err := f.validateType(t.FalseType, path+".falseType", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	if t.NameType != nil {
		if err := f.validateType(t.NameType, path+".nameType", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	for i := range t.TemplateTypes {
		if err := f.validateType(&t.TemplateTypes[i], path+".templateTypes[]", depth+1, nodes, typeTableIDs); err != nil {
			return err
		}
	}
	return nil
}
