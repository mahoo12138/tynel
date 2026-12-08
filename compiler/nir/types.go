package nir

import (
	"strings"

	"github.com/Mahoo12138/tynel/compiler/natives"
)

// 类型表的种类名。intersection 目前只保留名称，不定义执行语义。
const (
	TypeKindObject    = "object"
	TypeKindArray     = "array"
	TypeKindList          = "list"
	TypeKindMap           = "map"
	TypeKindSet           = "set"
	TypeKindStringBuilder = "stringBuilder"
	TypeKindBytes         = "bytes"
	TypeKindError         = "error"
	TypeKindPromise       = "promise"
	TypeKindTuple         = "tuple"
	TypeKindUnion     = "union"
	TypeKindIntersect   = "intersection"
	TypeKindFunction    = "function"
	TypeKindConstructor = "constructor"
)

// ConstructorParam 描述构造签名中的一个形参及其基数属性。
type ConstructorParam struct {
	Type       int  `json:"type"`
	Optional   bool `json:"optional,omitempty"`
	HasDefault bool `json:"hasDefault,omitempty"`
	Rest       bool `json:"rest,omitempty"`
}

// ConstructorSignature 描述构造器类型的一组构造签名（支持多构造重载）。
type ConstructorSignature struct {
	Abstract   bool               `json:"abstract,omitempty"`
	TypeParams []int              `json:"typeParams,omitempty"`
	Params     []ConstructorParam `json:"params,omitempty"`
	Result     int                `json:"result"`
}

// TypeDef 是模块类型表里的一个复合类型。字段按 Kind 取用，其余字段必须为空。
// 类型引用都是类型 ID：内置类型用 1..7，复合类型指向表中的另一个条目。
type TypeDef struct {
	ID         int                    `json:"id"`
	Kind       string                 `json:"kind"`
	Name       string                 `json:"name,omitempty"`
	Properties []TypeProperty         `json:"properties,omitempty"`
	Key        int                    `json:"key,omitempty"`
	Element    int                    `json:"element,omitempty"`
	Elements   []int                  `json:"elements,omitempty"`
	Members    []int                  `json:"members,omitempty"`
	Params     []int                  `json:"params,omitempty"`
	Result     int                    `json:"result,omitempty"`
	Signatures []ConstructorSignature `json:"signatures,omitempty"`
	Statics    int                    `json:"statics,omitempty"`
}

// TypeProperty 是对象类型的一个属性。
type TypeProperty struct {
	Name     string `json:"name"`
	Type     int    `json:"type"`
	Optional bool   `json:"optional,omitempty"`
}

// BuiltinTypeName 返回内置类型 ID 的名字；不是内置类型时返回空串。
func BuiltinTypeName(id int) string {
	switch id {
	case TypeNumber:
		return "number"
	case TypeBool:
		return "bool"
	case TypeVoid:
		return "void"
	case TypeString:
		return "string"
	case TypeNull:
		return "null"
	case TypeUndefined:
		return "undefined"
	case TypeNever:
		return "never"
	}
	return ""
}

// typeName 返回诊断里使用的类型描述。复合类型只写 ID，避免为了报错展开
// 整张类型图。
func typeName(id int) string {
	if name := BuiltinTypeName(id); name != "" {
		return name
	}
	return "type#" + itoa(id)
}

// validTypeKind 报告类型定义种类是否认识。
func validTypeKind(kind string) bool {
	switch kind {
	case TypeKindObject, TypeKindArray, TypeKindList, TypeKindMap, TypeKindSet, TypeKindStringBuilder, TypeKindBytes, TypeKindError, TypeKindPromise, TypeKindTuple, TypeKindUnion, TypeKindIntersect, TypeKindFunction, TypeKindConstructor:
		return true
	}
	return false
}

// isConstructorType 报告类型 ID 是否指向一个 constructor 类型。
func isConstructorType(index map[int]*TypeDef, id int) bool {
	def, ok := index[id]
	return ok && def.Kind == TypeKindConstructor
}

// isScalarKeyType 报告类型 ID 是否允许作为 Map/Set 键（number、string 或 bool）。
func isScalarKeyType(id int) bool {
	return id == TypeNumber || id == TypeString || id == TypeBool
}

// isObjectType 报告类型 ID 是否指向一个 object 类型。
func isObjectType(index map[int]*TypeDef, id int) bool {
	def, ok := index[id]
	return ok && def.Kind == TypeKindObject
}

// isListType 报告类型 ID 是否指向一个 list 类型。
func isListType(index map[int]*TypeDef, id int) bool {
	def, ok := index[id]
	return ok && def.Kind == TypeKindList
}

// isMapType 报告类型 ID 是否指向一个 map 类型。
func isMapType(index map[int]*TypeDef, id int) bool {
	def, ok := index[id]
	return ok && def.Kind == TypeKindMap
}

// isSetType 报告类型 ID 是否指向一个 set 类型。
func isSetType(index map[int]*TypeDef, id int) bool {
	def, ok := index[id]
	return ok && def.Kind == TypeKindSet
}

// isStringBuilderType 报告类型 ID 是否指向一个 stringBuilder 类型。
func isStringBuilderType(index map[int]*TypeDef, id int) bool {
	def, ok := index[id]
	return ok && def.Kind == TypeKindStringBuilder
}

// isBytesType 报告类型 ID 是否指向一个 bytes 类型。
func isBytesType(index map[int]*TypeDef, id int) bool {
	def, ok := index[id]
	return ok && def.Kind == TypeKindBytes
}

// isErrorType 报告类型 ID 是否指向一个内置 error 类型。
func isErrorType(index map[int]*TypeDef, id int) bool {
	def, ok := index[id]
	return ok && def.Kind == TypeKindError
}

// isPromiseType 报告类型 ID 是否指向一个 promise 类型。
func isPromiseType(index map[int]*TypeDef, id int) bool {
	def, ok := index[id]
	return ok && def.Kind == TypeKindPromise
}

// MatchNativePattern 核对具体 NIR 类型 ID 是否匹配已用 typeArgs 实例化后的
// 原生类型模式。它为 nir 验证器与降低阶段复用，避免两套模式解释发生漂移。
func MatchNativePattern(index map[int]*TypeDef, got int, pat natives.TypePattern, typeArgs []int, typeParams []string) bool {
	switch pat.Kind {
	case natives.PatternBuiltin:
		return got == pat.Builtin
	case natives.PatternTypeParam:
		for i, name := range typeParams {
			if name == pat.Name && i < len(typeArgs) {
				return got == typeArgs[i]
			}
		}
		return false
	case natives.PatternArray:
		def, ok := index[got]
		return ok && def.Kind == TypeKindArray && pat.Element != nil && MatchNativePattern(index, def.Element, *pat.Element, typeArgs, typeParams)
	case natives.PatternList:
		def, ok := index[got]
		return ok && def.Kind == TypeKindList && pat.Element != nil && MatchNativePattern(index, def.Element, *pat.Element, typeArgs, typeParams)
	case natives.PatternSet:
		def, ok := index[got]
		return ok && def.Kind == TypeKindSet && pat.Element != nil && MatchNativePattern(index, def.Element, *pat.Element, typeArgs, typeParams)
	case natives.PatternStringBuilder:
		def, ok := index[got]
		return ok && def.Kind == TypeKindStringBuilder
	case natives.PatternBytes:
		def, ok := index[got]
		return ok && def.Kind == TypeKindBytes
	case natives.PatternJsonValue:
		return isJsonValueType(index, got)
	case natives.PatternError:
		return isErrorType(index, got)
	case natives.PatternPromise:
		def, ok := index[got]
		return ok && def.Kind == TypeKindPromise && pat.Element != nil && MatchNativePattern(index, def.Element, *pat.Element, typeArgs, typeParams)
	case natives.PatternMap:
		def, ok := index[got]
		return ok && def.Kind == TypeKindMap && pat.Key != nil && pat.Element != nil &&
			MatchNativePattern(index, def.Key, *pat.Key, typeArgs, typeParams) &&
			MatchNativePattern(index, def.Element, *pat.Element, typeArgs, typeParams)
	case natives.PatternOptional:
		if pat.Element == nil {
			return false
		}
		def, ok := index[got]
		if !ok || def.Kind != TypeKindUnion {
			return false
		}
		hasUndef := false
		var nonUndef []int
		for _, m := range def.Members {
			if m == TypeUndefined {
				hasUndef = true
			} else {
				nonUndef = append(nonUndef, m)
			}
		}
		if !hasUndef {
			return false
		}
		// 若 V 本身已是包含 undefined 的联合，则 optional<V> 等于 V 本身。
		if MatchNativePattern(index, got, *pat.Element, typeArgs, typeParams) {
			return true
		}
		if len(nonUndef) == 1 && MatchNativePattern(index, nonUndef[0], *pat.Element, typeArgs, typeParams) {
			return true
		}
		// 若 V 是多成员联合（不含 undefined），检查 V 的成员集合是否等于 nonUndef。
		if pat.Element.Kind == natives.PatternTypeParam {
			for i, name := range typeParams {
				if name == pat.Element.Name && i < len(typeArgs) {
					if vDef, ok := index[typeArgs[i]]; ok && vDef.Kind == TypeKindUnion && len(vDef.Members) == len(nonUndef) {
						allMatch := true
						for j := range nonUndef {
							if vDef.Members[j] != nonUndef[j] {
								allMatch = false
								break
							}
						}
						if allMatch {
							return true
						}
					}
				}
			}
		}
		return false
	case natives.PatternFunc:
		def, ok := index[got]
		if !ok || def.Kind != TypeKindFunction || pat.Result == nil || len(def.Params) != len(pat.Params) {
			return false
		}
		for i := range pat.Params {
			if !MatchNativePattern(index, def.Params[i], pat.Params[i], typeArgs, typeParams) {
				return false
			}
		}
		return MatchNativePattern(index, def.Result, *pat.Result, typeArgs, typeParams)
	case natives.PatternObject:
		def, ok := index[got]
		if !ok || def.Kind != TypeKindObject || len(def.Properties) != len(pat.Fields) {
			return false
		}
		for _, pf := range pat.Fields {
			prop, ok := objectProperty(index, got, pf.Name)
			if !ok || prop.Optional || !MatchNativePattern(index, prop.Type, pf.Type, typeArgs, typeParams) {
				return false
			}
		}
		return true
	}
	return false
}

// describeNativePattern 返回用于 NIR 报错的实例化模式名称。
func describeNativePattern(pat natives.TypePattern, typeArgs []int, typeParams []string) string {
	switch pat.Kind {
	case natives.PatternBuiltin:
		return typeName(pat.Builtin)
	case natives.PatternTypeParam:
		for i, name := range typeParams {
			if name == pat.Name && i < len(typeArgs) {
				return typeName(typeArgs[i])
			}
		}
		return pat.Name
	case natives.PatternArray:
		if pat.Element != nil {
			return "array<" + describeNativePattern(*pat.Element, typeArgs, typeParams) + ">"
		}
		return "array"
	case natives.PatternList:
		if pat.Element != nil {
			return "list<" + describeNativePattern(*pat.Element, typeArgs, typeParams) + ">"
		}
		return "list"
	case natives.PatternSet:
		if pat.Element != nil {
			return "set<" + describeNativePattern(*pat.Element, typeArgs, typeParams) + ">"
		}
		return "set"
	case natives.PatternStringBuilder:
		return "stringBuilder"
	case natives.PatternBytes:
		return "bytes"
	case natives.PatternJsonValue:
		return "JsonValue"
	case natives.PatternError:
		return "error"
	case natives.PatternPromise:
		if pat.Element != nil {
			return "promise<" + describeNativePattern(*pat.Element, typeArgs, typeParams) + ">"
		}
		return "promise"
	case natives.PatternMap:
		if pat.Key != nil && pat.Element != nil {
			return "map<" + describeNativePattern(*pat.Key, typeArgs, typeParams) + "," + describeNativePattern(*pat.Element, typeArgs, typeParams) + ">"
		}
		return "map"
	case natives.PatternOptional:
		if pat.Element != nil {
			return "optional<" + describeNativePattern(*pat.Element, typeArgs, typeParams) + ">"
		}
		return "optional"
	case natives.PatternFunc:
		parts := make([]string, len(pat.Params))
		for i, pp := range pat.Params {
			parts[i] = describeNativePattern(pp, typeArgs, typeParams)
		}
		res := "void"
		if pat.Result != nil {
			res = describeNativePattern(*pat.Result, typeArgs, typeParams)
		}
		return "fn(" + strings.Join(parts, ",") + ")=>" + res
	case natives.PatternObject:
		parts := make([]string, 0, len(pat.Fields))
		for _, pf := range pat.Fields {
			parts = append(parts, pf.Name+":"+describeNativePattern(pf.Type, typeArgs, typeParams))
		}
		return "object{" + strings.Join(parts, ",") + "}"
	}
	return "unknown"
}

// isJsonValueType 报告类型 ID 是否为标准库 @tynel/json 的 6 成员判别联合 JsonValue。
func isJsonValueType(index map[int]*TypeDef, id int) bool {
	def, ok := index[id]
	if !ok || def.Kind != TypeKindUnion || len(def.Members) != 6 {
		return false
	}
	var hasNull, hasBool, hasNum, hasStr, hasArr, hasObj bool
	for _, mid := range def.Members {
		m, ok := index[mid]
		if !ok || m.Kind != TypeKindObject {
			return false
		}
		kindProp, hasKind := objectProperty(index, mid, "kind")
		if !hasKind || kindProp.Optional || kindProp.Type != TypeString {
			return false
		}
		switch len(m.Properties) {
		case 1:
			hasNull = true
		case 2:
			if vp, ok := objectProperty(index, mid, "value"); ok && !vp.Optional {
				switch vp.Type {
				case TypeBool:
					hasBool = true
				case TypeNumber:
					hasNum = true
				case TypeString:
					hasStr = true
				default:
					return false
				}
			} else if ip, ok := objectProperty(index, mid, "items"); ok && !ip.Optional {
				ld, lok := index[ip.Type]
				if !lok || ld.Kind != TypeKindList || ld.Element != id {
					return false
				}
				hasArr = true
			} else if ep, ok := objectProperty(index, mid, "entries"); ok && !ep.Optional {
				md, mok := index[ep.Type]
				if !mok || md.Kind != TypeKindMap || md.Key != TypeString || md.Element != id {
					return false
				}
				hasObj = true
			} else {
				return false
			}
		default:
			return false
		}
	}
	return hasNull && hasBool && hasNum && hasStr && hasArr && hasObj
}

// objectProperty 在 object 类型里按名字找属性。
func objectProperty(index map[int]*TypeDef, id int, name string) (*TypeProperty, bool) {
	def, ok := index[id]
	if !ok || def.Kind != TypeKindObject {
		return nil, false
	}
	for i := range def.Properties {
		if def.Properties[i].Name == name {
			return &def.Properties[i], true
		}
	}
	return nil, false
}

// typeIndex 把类型表收成 ID → 定义的表。调用前应确认 ID 唯一。
func typeIndex(defs []TypeDef) map[int]*TypeDef {
	index := make(map[int]*TypeDef, len(defs))
	for i := range defs {
		index[defs[i].ID] = &defs[i]
	}
	return index
}

// validTypeRef 报告一个类型 ID 是否指向内置类型或表中已定义的类型。allowVoid
// 决定 void 能否出现在这个位置：只有函数结果可以接受 void。
func validTypeRef(index map[int]*TypeDef, id int, allowVoid bool) bool {
	if id >= TypeNumber && id <= TypeNever {
		return id != TypeVoid || allowVoid
	}
	if id < FirstComposite {
		return false
	}
	_, ok := index[id]
	return ok
}

// checkTypes 校验类型表的自洽性，并返回 ID 索引供后续字段检查复用。
//
// 类型图允许通过 ID 表达递归对象，所以这里只核对每一条直接引用是否存在，
// 不要求图无环，也不做深度遍历。类型条目、属性和成员都计入节点预算。
func checkTypes(defs []TypeDef, limits Limits, nodes *int) (map[int]*TypeDef, error) {
	index := make(map[int]*TypeDef, len(defs))
	for i := range defs {
		def := &defs[i]
		path := "types[" + itoa(i) + "]"
		*nodes++
		if def.ID < FirstComposite {
			return nil, badf("nir.type-id", "%s 的 id 为 %d，复合类型必须是 >= %d 的正整数", path, def.ID, FirstComposite)
		}
		if _, exists := index[def.ID]; exists {
			return nil, badf("nir.type-id", "%s 的类型 id %d 重复", path, def.ID)
		}
		if !validTypeKind(def.Kind) {
			return nil, badf("nir.type-kind", "%s 的种类 %q 不认识", path, def.Kind)
		}
		index[def.ID] = def
	}
	for i := range defs {
		def := &defs[i]
		path := "types[" + itoa(i) + "]"
		if err := checkTypeFields(def, path, index, nodes); err != nil {
			return nil, err
		}
	}
	return index, nil
}

// checkTypeFields 按 Kind 核对字段形状和引用。
func checkTypeFields(def *TypeDef, path string, index map[int]*TypeDef, nodes *int) error {
	failField := func(field string) error {
		return badf("nir.type-kind", "%s（kind=%s）不接受字段 %s", path, def.Kind, field)
	}
	failRef := func(field string, id int, allowVoid bool) error {
		if validTypeRef(index, id, allowVoid) {
			return nil
		}
		if id == TypeVoid {
			return badf("nir.type-void", "%s.%s 引用了 void；void 只能作为函数结果", path, field)
		}
		return badf("nir.type-ref", "%s.%s 引用了不存在的类型 id %d", path, field, id)
	}

	if def.Kind != TypeKindObject && def.Name != "" {
		return failField("name")
	}
	if def.Kind != TypeKindObject && len(def.Properties) > 0 {
		return failField("properties")
	}
	if def.Kind != TypeKindMap && def.Key != 0 {
		return failField("key")
	}
	if def.Kind != TypeKindArray && def.Kind != TypeKindList && def.Kind != TypeKindMap && def.Kind != TypeKindSet && def.Kind != TypeKindPromise && def.Element != 0 {
		return failField("element")
	}
	if def.Kind != TypeKindTuple && len(def.Elements) > 0 {
		return failField("elements")
	}
	if def.Kind != TypeKindUnion && def.Kind != TypeKindIntersect && len(def.Members) > 0 {
		return failField("members")
	}
	if def.Kind != TypeKindFunction && (len(def.Params) > 0 || def.Result != 0) {
		return failField("params/result")
	}
	if def.Kind != TypeKindConstructor && (len(def.Signatures) > 0 || def.Statics != 0) {
		return failField("signatures/statics")
	}

	switch def.Kind {
	case TypeKindObject:
		names := make(map[string]bool, len(def.Properties))
		for j := range def.Properties {
			prop := &def.Properties[j]
			ppath := path + ".properties[" + itoa(j) + "]"
			*nodes++
			if prop.Name == "" {
				return badf("nir.type-shape", "%s 缺少属性名", ppath)
			}
			if names[prop.Name] {
				return badf("nir.type-shape", "%s 的属性 %q 重复", path, prop.Name)
			}
			names[prop.Name] = true
			if err := failRef("properties."+prop.Name, prop.Type, false); err != nil {
				return err
			}
		}
	case TypeKindArray, TypeKindList:
		if def.Element == 0 {
			return badf("nir.type-shape", "%s 的 %s 缺少 element", path, def.Kind)
		}
		if err := failRef("element", def.Element, false); err != nil {
			return err
		}
	case TypeKindPromise:
		if def.Element == 0 {
			return badf("nir.type-shape", "%s 的 promise 缺少 element", path)
		}
		if err := failRef("element", def.Element, true); err != nil {
			return err
		}
	case TypeKindSet:
		if def.Element == 0 {
			return badf("nir.type-shape", "%s 的 set 缺少 element", path)
		}
		if !isScalarKeyType(def.Element) {
			return badf("nir.type-shape", "%s 的 set 元素类型只支持 number、string 或 bool，实际为 %s", path, typeName(def.Element))
		}
	case TypeKindMap:
		if def.Key == 0 || def.Element == 0 {
			return badf("nir.type-shape", "%s 的 map 缺少 key 或 element", path)
		}
		if !isScalarKeyType(def.Key) {
			return badf("nir.type-shape", "%s 的 map 键类型只支持 number、string 或 bool，实际为 %s", path, typeName(def.Key))
		}
		if err := failRef("element", def.Element, false); err != nil {
			return err
		}
	case TypeKindTuple:
		if len(def.Elements) == 0 {
			return badf("nir.type-shape", "%s 的 tuple 缺少 elements", path)
		}
		*nodes += len(def.Elements)
		for j, id := range def.Elements {
			if err := failRef("elements["+itoa(j)+"]", id, false); err != nil {
				return err
			}
		}
	case TypeKindUnion, TypeKindIntersect:
		if len(def.Members) < 2 {
			return badf("nir.type-shape", "%s 的 %s 至少需要两个成员", path, def.Kind)
		}
		*nodes += len(def.Members)
		for j, id := range def.Members {
			if err := failRef("members["+itoa(j)+"]", id, false); err != nil {
				return err
			}
		}
	case TypeKindFunction:
		if def.Result == 0 {
			return badf("nir.type-shape", "%s 的 function 缺少 result", path)
		}
		*nodes += len(def.Params)
		for j, id := range def.Params {
			if err := failRef("params["+itoa(j)+"]", id, false); err != nil {
				return err
			}
		}
		if err := failRef("result", def.Result, true); err != nil {
			return err
		}
	case TypeKindConstructor:
		if len(def.Signatures) == 0 {
			return badf("nir.type-shape", "%s 的 constructor 至少需要一组 signature", path)
		}
		if def.Statics != 0 {
			if err := failRef("statics", def.Statics, false); err != nil {
				return err
			}
			if !isObjectType(index, def.Statics) {
				return badf("nir.type-kind", "%s.statics 必须是 object 类型，实际为 %s", path, typeName(def.Statics))
			}
		}
		for si := range def.Signatures {
			sig := &def.Signatures[si]
			spath := path + ".signatures[" + itoa(si) + "]"
			*nodes++
			if len(sig.TypeParams) > 0 {
				return badf("nir.type-shape", "%s 的 typeParams 在 Schema 7 第一阶段必须为空", spath)
			}
			if sig.Result == 0 {
				return badf("nir.type-shape", "%s 缺少 result", spath)
			}
			if err := failRef("signatures["+itoa(si)+"].result", sig.Result, false); err != nil {
				return err
			}
			if !isObjectType(index, sig.Result) && !isErrorType(index, sig.Result) {
				return badf("nir.type-kind", "%s.result 必须是 object 或 error 类型，实际为 %s", spath, typeName(sig.Result))
			}
			seenOptional := false
			for pj := range sig.Params {
				p := &sig.Params[pj]
				*nodes++
				if err := failRef("signatures["+itoa(si)+"].params["+itoa(pj)+"]", p.Type, false); err != nil {
					return err
				}
				if p.Rest {
					if pj != len(sig.Params)-1 {
						return badf("nir.type-shape", "%s 的 rest 参数只能出现在最后一个位置", spath)
					}
					pdef, ok := index[p.Type]
					if !ok || pdef.Kind != TypeKindArray {
						return badf("nir.type-kind", "%s 的 rest 参数类型必须是 array，实际为 %s", spath, typeName(p.Type))
					}
				} else if p.Optional || p.HasDefault {
					seenOptional = true
				} else if seenOptional {
					return badf("nir.type-shape", "%s 的必填参数不能出现在可选或默认参数之后", spath)
				}
			}
		}
	}
	return nil
}

// itoa 只用于格式路径；类型表规模很小，避免为每处路径引入 fmt。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
