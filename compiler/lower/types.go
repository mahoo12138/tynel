package lower

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// typeTable 把事实里的结构化类型分配成 NIR 类型 ID。内置标量使用固定 ID；
// 对象按首次使用顺序分配 >= 8 的 ID，结构相同（忽略类型名）的对象复用同一
// 个条目。属性按名字排序，既让去重稳定，也让 bridge 的字段顺序可预测。
//
// 递归类型（KindRef）采用两阶段预分配：先占位并登记到 refCache，再递归降低
// 字段并回填 TypeDef，同时通过 Facts.SameTypeSubst 协归纳去重，确保跨模块
// 合并后的不同 Ref ID 及泛型单态化实例都能映射到同一个 NIR 类型 ID。
type typeTable struct {
	facts           *frontend.Facts
	defs            []nir.TypeDef
	defByID         map[int]int               // NIR 类型 ID → defs 下标
	byKey           map[string]int
	classTypeByName map[string]int            // 继承树类名 → 统一 NIR object 类型 ID
	objLiterals     map[int]map[string]string // NIR object ID → 字段字面量约束（判别标签）
	refCache        []refEntry
	refByID         map[int][]int // frontend Ref ID → refCache 下标列表
	next            int
	subst           map[string]frontend.Type // 单态化实例的类型实参
}

type refEntry struct {
	ref   int
	subst map[string]frontend.Type
	nirID int
}

func newTypeTable(facts *frontend.Facts) *typeTable {
	return &typeTable{
		facts:           facts,
		defByID:         make(map[int]int),
		byKey:           make(map[string]int),
		classTypeByName: make(map[string]int),
		objLiterals:     make(map[int]map[string]string),
		refByID:         make(map[int][]int),
		next:            nir.FirstComposite,
	}
}

// id 返回一个事实类型的 NIR 类型 ID。泛型实例降低期间，类型参数在遇到
// KindTypeParameter 时按当前实例的类型实参延迟替换（包括 KindRef 内部的 T）；
// void 由调用方按位置决定是否允许。
func (t *typeTable) id(typ *frontend.Type) (int, error) {
	return t.idDepth(typ, 0)
}

func (t *typeTable) idDepth(typ *frontend.Type, depth int) (int, error) {
	if typ == nil {
		return 0, fmt.Errorf("缺少类型摘要")
	}
	if depth > maxDepth {
		return 0, fmt.Errorf("类型嵌套超过 %d 层", maxDepth)
	}
	if typ.Kind == frontend.KindTypeParameter {
		if len(t.subst) == 0 {
			return 0, fmt.Errorf("类型参数 %q 没有类型实参", typ.Name)
		}
		bound, ok := t.subst[typ.Name]
		if !ok {
			return 0, fmt.Errorf("类型参数 %q 没有类型实参", typ.Name)
		}
		saved := t.subst
		t.subst = nil
		id, err := t.idDepth(&bound, depth+1)
		t.subst = saved
		return id, err
	}
	if typ.Kind == frontend.KindRef {
		return t.idRef(typ.Ref, depth)
	}
	resolved := t.facts.ResolveType(typ)
	if resolved != typ && resolved != nil {
		if resolved.Kind == frontend.KindTypeParameter || resolved.Kind == frontend.KindRef {
			return t.idDepth(resolved, depth+1)
		}
	}
	switch resolved.Kind {
	case frontend.KindNumber:
		return nir.TypeNumber, nil
	case frontend.KindBoolean:
		return nir.TypeBool, nil
	case frontend.KindString:
		return nir.TypeString, nil
	case frontend.KindVoid:
		return nir.TypeVoid, nil
	case frontend.KindNull:
		return nir.TypeNull, nil
	case frontend.KindUndefined:
		return nir.TypeUndefined, nil
	case frontend.KindObject:
		if len(resolved.ConstructSignatures) > 0 && len(resolved.CallSignatures) == 0 {
			return t.constructor(resolved, depth)
		}
		return t.object(resolved, depth)
	case frontend.KindConstructor:
		return t.constructor(resolved, depth)
	case frontend.KindIntersection:
		flat, err := t.facts.FlattenIntersection(resolved)
		if err != nil {
			return 0, err
		}
		return t.object(flat, depth)
	case frontend.KindArray:
		return t.array(resolved, depth)
	case frontend.KindList:
		return t.list(resolved, depth)
	case frontend.KindMap:
		return t.mapType(resolved, depth)
	case frontend.KindSet:
		return t.setType(resolved, depth)
	case frontend.KindStringBuilder:
		return t.stringBuilderType(), nil
	case frontend.KindBytes:
		return t.bytesType(), nil
	case frontend.KindError:
		return t.errorType(), nil
	case frontend.KindPromise:
		return t.promise(resolved, depth)
	case frontend.KindGenerator:
		return t.generator(resolved, depth)
	case frontend.KindAsyncGenerator:
		return t.asyncGenerator(resolved, depth)
	case frontend.KindTuple:
		return t.tuple(resolved, depth)
	case frontend.KindUnion:
		return t.union(resolved, depth)
	case frontend.KindFunction:
		return t.function(resolved, depth)
	}
	return 0, fmt.Errorf("类型 %s 还没有 NIR 表示", resolved.Kind)
}

func (t *typeTable) idRef(ref int, depth int) (int, error) {
	if ref <= 0 {
		return 0, fmt.Errorf("无效的类型表引用 #%d", ref)
	}
	for _, idx := range t.refByID[ref] {
		entry := &t.refCache[idx]
		if sameSubstMap(t.facts, entry.subst, t.subst) {
			return entry.nirID, nil
		}
	}
	curType := &frontend.Type{Kind: frontend.KindRef, Ref: ref}
	for i := range t.refCache {
		entry := &t.refCache[i]
		if entry.ref == ref {
			continue
		}
		entryType := &frontend.Type{Kind: frontend.KindRef, Ref: entry.ref}
		if t.facts.SameTypeSubst(curType, t.subst, entryType, entry.subst) {
			return entry.nirID, nil
		}
	}
	target, ok := t.facts.TypeByRef(ref)
	if !ok {
		return 0, fmt.Errorf("类型表引用 #%d 不存在", ref)
	}
	resolved := t.facts.ResolveType(target)
	if resolved == nil {
		return 0, fmt.Errorf("类型表引用 #%d 缺少定义", ref)
	}
	switch resolved.Kind {
	case frontend.KindNumber, frontend.KindBoolean, frontend.KindString,
		frontend.KindVoid, frontend.KindNull, frontend.KindUndefined,
		frontend.KindTypeParameter:
		return t.idDepth(resolved, depth+1)
	case frontend.KindObject:
		if resolved.Name != "" {
			if id, ok := t.classTypeByName[resolved.Name]; ok {
				return id, nil
			}
		}
	}

	nirID := t.next
	t.next++
	slot := len(t.defs)
	t.defs = append(t.defs, nir.TypeDef{ID: nirID})
	t.defByID[nirID] = slot
	refIdx := len(t.refCache)
	t.refCache = append(t.refCache, refEntry{
		ref:   ref,
		subst: cloneSubstMap(t.subst),
		nirID: nirID,
	})
	t.refByID[ref] = append(t.refByID[ref], refIdx)

	var (
		def nir.TypeDef
		key string
		err error
	)
	switch resolved.Kind {
	case frontend.KindObject:
		if len(resolved.ConstructSignatures) > 0 && len(resolved.CallSignatures) == 0 {
			def, key, err = t.buildConstructor(resolved, depth)
		} else {
			def, key, err = t.buildObject(resolved, depth)
		}
	case frontend.KindConstructor:
		def, key, err = t.buildConstructor(resolved, depth)
	case frontend.KindIntersection:
		flat, ferr := t.facts.FlattenIntersection(resolved)
		if ferr != nil {
			err = ferr
		} else {
			def, key, err = t.buildObject(flat, depth)
		}
	case frontend.KindArray:
		def, key, err = t.buildElementContainer(resolved, nir.TypeKindArray, "数组", depth)
	case frontend.KindList:
		def, key, err = t.buildElementContainer(resolved, nir.TypeKindList, "列表", depth)
	case frontend.KindMap:
		def, key, err = t.buildMap(resolved, depth)
	case frontend.KindSet:
		def, key, err = t.buildSet(resolved, depth)
	case frontend.KindStringBuilder:
		def, key = nir.TypeDef{Kind: nir.TypeKindStringBuilder}, "stringBuilder"
	case frontend.KindBytes:
		def, key = nir.TypeDef{Kind: nir.TypeKindBytes}, "bytes"
	case frontend.KindError:
		def, key = nir.TypeDef{Kind: nir.TypeKindError}, "error"
	case frontend.KindPromise:
		def, key, err = t.buildPromise(resolved, depth)
	case frontend.KindGenerator:
		def, key, err = t.buildGenerator(resolved, depth)
	case frontend.KindAsyncGenerator:
		def, key, err = t.buildAsyncGenerator(resolved, depth)
	case frontend.KindTuple:
		def, key, err = t.buildTuple(resolved, depth)
	case frontend.KindUnion:
		def, key, err = t.buildUnion(resolved, depth)
		if err == nil && len(def.Members) == 1 {
			targetID := def.Members[0]
			if targetID != nirID {
				t.collapseRef(nirID, targetID)
				return targetID, nil
			}
		}
	case frontend.KindFunction:
		def, key, err = t.buildFunction(resolved, depth)
	default:
		err = fmt.Errorf("类型 %s 还没有 NIR 表示", resolved.Kind)
	}
	if err != nil {
		return 0, err
	}
	def.ID = nirID
	t.defs[slot] = def
	if key != "" {
		if existing, exists := t.byKey[key]; exists && existing != nirID {
			t.collapseRef(nirID, existing)
			if resolved.Kind == frontend.KindObject {
				t.recordObjectLiterals(existing, resolved)
			}
			return existing, nil
		}
		t.byKey[key] = nirID
	}
	if resolved.Kind == frontend.KindObject {
		t.recordObjectLiterals(nirID, resolved)
	}
	return nirID, nil
}

func cloneSubstMap(m map[string]frontend.Type) map[string]frontend.Type {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]frontend.Type, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func sameSubstMap(facts *frontend.Facts, a, b map[string]frontend.Type) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || !facts.SameType(&va, &vb) {
			return false
		}
	}
	return true
}

// comparable 报告严格相等是否支持这个类型：标量、对象引用、集合引用与构造器引用都支持。
func (t *typeTable) comparable(id int) bool {
	switch id {
	case nir.TypeNumber, nir.TypeBool, nir.TypeString:
		return true
	}
	return t.isObject(id) || t.isList(id) || t.isMap(id) || t.isSet(id) || t.isStringBuilder(id) || t.isBytes(id) || t.isError(id) || t.isPromise(id) || t.isConstructor(id)
}

func (t *typeTable) isObject(id int) bool {
	def := t.objectDef(id)
	return def != nil
}

func (t *typeTable) isList(id int) bool {
	return t.listDef(id) != nil
}

func (t *typeTable) isMap(id int) bool {
	return t.mapDef(id) != nil
}

func (t *typeTable) isSet(id int) bool {
	return t.setDef(id) != nil
}

func (t *typeTable) isStringBuilder(id int) bool {
	return t.stringBuilderDef(id) != nil
}

func (t *typeTable) isBytes(id int) bool {
	return t.bytesDef(id) != nil
}

func (t *typeTable) objectDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindObject)
}

func (t *typeTable) arrayDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindArray)
}

func (t *typeTable) listDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindList)
}

func (t *typeTable) mapDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindMap)
}

func (t *typeTable) setDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindSet)
}

func (t *typeTable) stringBuilderDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindStringBuilder)
}

func (t *typeTable) stringBuilderType() int {
	return t.intern(nir.TypeDef{Kind: nir.TypeKindStringBuilder}, "stringBuilder")
}

func (t *typeTable) bytesDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindBytes)
}

func (t *typeTable) bytesType() int {
	return t.intern(nir.TypeDef{Kind: nir.TypeKindBytes}, "bytes")
}

func (t *typeTable) isError(id int) bool {
	return t.defOf(id, nir.TypeKindError) != nil
}

func (t *typeTable) errorType() int {
	return t.intern(nir.TypeDef{Kind: nir.TypeKindError}, "error")
}

func (t *typeTable) promiseDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindPromise)
}

func (t *typeTable) isPromise(id int) bool {
	return t.promiseDef(id) != nil
}

func (t *typeTable) promise(typ *frontend.Type, depth int) (int, error) {
	def, key, err := t.buildPromise(typ, depth)
	if err != nil {
		return 0, err
	}
	return t.intern(def, key), nil
}

func (t *typeTable) buildPromise(typ *frontend.Type, depth int) (nir.TypeDef, string, error) {
	if typ.Element == nil {
		return nir.TypeDef{}, "", fmt.Errorf("Promise 缺少元素类型")
	}
	elemResolved := t.facts.ResolveType(typ.Element)
	var element int
	if elemResolved != nil && elemResolved.Kind == frontend.KindNever {
		element = nir.TypeVoid
	} else {
		var err error
		element, err = t.idDepth(typ.Element, depth+1)
		if err != nil {
			return nir.TypeDef{}, "", fmt.Errorf("Promise 元素：%w", err)
		}
	}
	key := fmt.Sprintf("promise{%d}", element)
	return nir.TypeDef{Kind: nir.TypeKindPromise, Element: element}, key, nil
}

func (t *typeTable) arrayOf(elemID int) int {
	return t.intern(nir.TypeDef{Kind: nir.TypeKindArray, Element: elemID}, fmt.Sprintf("array{%d}", elemID))
}

func (t *typeTable) listOf(elemID int) int {
	return t.intern(nir.TypeDef{Kind: nir.TypeKindList, Element: elemID}, fmt.Sprintf("list{%d}", elemID))
}

func (t *typeTable) generator(typ *frontend.Type, depth int) (int, error) {
	def, key, err := t.buildGenerator(typ, depth)
	if err != nil {
		return 0, err
	}
	return t.intern(def, key), nil
}

func (t *typeTable) buildGenerator(typ *frontend.Type, depth int) (nir.TypeDef, string, error) {
	if typ.Element == nil {
		return nir.TypeDef{}, "", fmt.Errorf("Generator 缺少元素类型")
	}
	elemID, err := t.idDepth(typ.Element, depth+1)
	if err != nil {
		return nir.TypeDef{}, "", fmt.Errorf("Generator 元素：%w", err)
	}
	arrID := t.arrayOf(elemID)
	key := fmt.Sprintf("generator{%d}", elemID)
	return nir.TypeDef{
		Kind: nir.TypeKindObject,
		Properties: []nir.TypeProperty{
			{Name: "$items", Type: arrID},
			{Name: "$index", Type: nir.TypeNumber},
		},
	}, key, nil
}

func (t *typeTable) generatorElemID(id int) (int, bool) {
	def := t.objectDef(id)
	if def == nil || len(def.Properties) != 2 {
		return 0, false
	}
	if def.Properties[0].Name != "$items" || def.Properties[1].Name != "$index" || def.Properties[1].Type != nir.TypeNumber {
		return 0, false
	}
	arrDef := t.arrayDef(def.Properties[0].Type)
	if arrDef == nil {
		return 0, false
	}
	return arrDef.Element, true
}

func (t *typeTable) asyncGenerator(typ *frontend.Type, depth int) (int, error) {
	def, key, err := t.buildAsyncGenerator(typ, depth)
	if err != nil {
		return 0, err
	}
	return t.intern(def, key), nil
}

func (t *typeTable) buildAsyncGenerator(typ *frontend.Type, depth int) (nir.TypeDef, string, error) {
	if typ.Element == nil {
		return nir.TypeDef{}, "", fmt.Errorf("AsyncGenerator 缺少元素类型")
	}
	genDef, genKey, err := t.buildGenerator(typ, depth)
	if err != nil {
		return nir.TypeDef{}, "", err
	}
	genObjID := t.intern(genDef, genKey)
	key := fmt.Sprintf("promise{%d}", genObjID)
	return nir.TypeDef{Kind: nir.TypeKindPromise, Element: genObjID}, key, nil
}

func (t *typeTable) asyncGeneratorElemID(id int) (genObjID int, elemID int, ok bool) {
	pDef := t.promiseDef(id)
	if pDef == nil {
		return 0, 0, false
	}
	elemID, ok = t.generatorElemID(pDef.Element)
	if !ok {
		return 0, 0, false
	}
	return pDef.Element, elemID, true
}

// findOrCreateJsonValueID 查找已注册的 @tynel/json JsonValue 6 成员联合类型 ID；
// 若当前模块尚未注册过，则按标准布局构造并登记该递归判别联合。
func (t *typeTable) findOrCreateJsonValueID() int {
	idx := make(map[int]*nir.TypeDef, len(t.defs))
	for i := range t.defs {
		idx[t.defs[i].ID] = &t.defs[i]
	}
	for i := range t.defs {
		if t.defs[i].Kind == nir.TypeKindUnion && len(t.defs[i].Members) == 6 {
			if nir.MatchNativePattern(idx, t.defs[i].ID, natives.TypePattern{Kind: natives.PatternJsonValue}, nil, nil) {
				return t.defs[i].ID
			}
		}
	}
	unionID := t.next
	t.next++
	slot := len(t.defs)
	t.defs = append(t.defs, nir.TypeDef{ID: unionID, Kind: nir.TypeKindUnion})
	t.defByID[unionID] = slot

	nullID := t.intern(nir.TypeDef{
		Kind:       nir.TypeKindObject,
		Name:       "JsonNull",
		Properties: []nir.TypeProperty{{Name: "kind", Type: nir.TypeString}},
	}, "object{kind:4;}")
	boolID := t.intern(nir.TypeDef{
		Kind:       nir.TypeKindObject,
		Name:       "JsonBool",
		Properties: []nir.TypeProperty{{Name: "kind", Type: nir.TypeString}, {Name: "value", Type: nir.TypeBool}},
	}, "object{kind:4;value:2;}")
	numID := t.intern(nir.TypeDef{
		Kind:       nir.TypeKindObject,
		Name:       "JsonNumber",
		Properties: []nir.TypeProperty{{Name: "kind", Type: nir.TypeString}, {Name: "value", Type: nir.TypeNumber}},
	}, "object{kind:4;value:1;}")
	strID := t.intern(nir.TypeDef{
		Kind:       nir.TypeKindObject,
		Name:       "JsonString",
		Properties: []nir.TypeProperty{{Name: "kind", Type: nir.TypeString}, {Name: "value", Type: nir.TypeString}},
	}, "object{kind:4;value:4;}")
	listID := t.intern(nir.TypeDef{Kind: nir.TypeKindList, Element: unionID}, fmt.Sprintf("list{%d}", unionID))
	arrID := t.intern(nir.TypeDef{
		Kind:       nir.TypeKindObject,
		Name:       "JsonArray",
		Properties: []nir.TypeProperty{{Name: "items", Type: listID}, {Name: "kind", Type: nir.TypeString}},
	}, fmt.Sprintf("object{items:%d;kind:4;}", listID))
	mapID := t.intern(nir.TypeDef{Kind: nir.TypeKindMap, Key: nir.TypeString, Element: unionID}, fmt.Sprintf("map{4,%d}", unionID))
	objID := t.intern(nir.TypeDef{
		Kind:       nir.TypeKindObject,
		Name:       "JsonObject",
		Properties: []nir.TypeProperty{{Name: "entries", Type: mapID}, {Name: "kind", Type: nir.TypeString}},
	}, fmt.Sprintf("object{entries:%d;kind:4;}", mapID))

	members := dedupSortedInts([]int{nullID, boolID, numID, strID, arrID, objID})
	t.defs[slot] = nir.TypeDef{ID: unionID, Kind: nir.TypeKindUnion, Members: members}
	t.objLiterals[nullID] = map[string]string{"kind": "null"}
	t.objLiterals[boolID] = map[string]string{"kind": "boolean"}
	t.objLiterals[numID] = map[string]string{"kind": "number"}
	t.objLiterals[strID] = map[string]string{"kind": "string"}
	t.objLiterals[arrID] = map[string]string{"kind": "array"}
	t.objLiterals[objID] = map[string]string{"kind": "object"}
	return unionID
}

func (t *typeTable) tupleDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindTuple)
}

func (t *typeTable) unionDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindUnion)
}

func (t *typeTable) functionDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindFunction)
}

func (t *typeTable) constructorDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindConstructor)
}

func (t *typeTable) isConstructor(id int) bool {
	return t.constructorDef(id) != nil
}

// isUnionMember 报告 member 是否是 union 的成员。
func (t *typeTable) isUnionMember(union, member int) bool {
	def := t.unionDef(union)
	if def == nil {
		return false
	}
	for _, id := range def.Members {
		if id == member {
			return true
		}
	}
	return false
}

// unionMember 返回 union 里与 target 相同的成员类型；不是成员时 ok=false。
func (t *typeTable) unionMember(union, target int) (int, bool) {
	if !t.isUnionMember(union, target) {
		return 0, false
	}
	return target, true
}

// isSubUnion 报告 sub 和 super 是否都是联合类型，且 sub 的所有成员都属于 super。
func (t *typeTable) isSubUnion(sub, super int) bool {
	if sub == super {
		return false
	}
	subDef := t.unionDef(sub)
	superDef := t.unionDef(super)
	if subDef == nil || superDef == nil {
		return false
	}
	for _, m := range subDef.Members {
		if !t.isUnionMember(super, m) {
			return false
		}
	}
	return true
}

// unionWithUndefined 返回 id | undefined 的 NIR 类型 ID；若 id 已包含 undefined 则直接返回 id。
func (t *typeTable) unionWithUndefined(id int) int {
	if id == nir.TypeUndefined || t.isUnionMember(id, nir.TypeUndefined) {
		return id
	}
	var members []int
	if def := t.unionDef(id); def != nil {
		members = append(members, def.Members...)
	} else {
		members = append(members, id)
	}
	members = append(members, nir.TypeUndefined)
	members = dedupSortedInts(members)
	var key strings.Builder
	key.WriteString("union{")
	for _, m := range members {
		fmt.Fprintf(&key, "%d;", m)
	}
	key.WriteString("}")
	return t.intern(nir.TypeDef{Kind: nir.TypeKindUnion, Members: members}, key.String())
}

// cellType 返回用于装箱可变捕获 let 的单字段堆单元对象类型 `{ v: elemID }`。
func (t *typeTable) cellType(elemID int) int {
	key := fmt.Sprintf("cell{%d}", elemID)
	return t.intern(nir.TypeDef{
		Kind:       nir.TypeKindObject,
		Name:       fmt.Sprintf("$cell_%d", elemID),
		Properties: []nir.TypeProperty{{Name: "v", Type: elemID}},
	}, key)
}

// collapseRef 在递归联合去重后坍缩为单一成员时，把已生成的占位 ID 统一重写为
// 目标类型 ID，并移除空占位定义，避免 NIR 出现单成员或空 TypeDef。
func (t *typeTable) collapseRef(oldID, newID int) {
	rewrite := func(id int) int {
		if id == oldID {
			return newID
		}
		return id
	}
	filtered := t.defs[:0]
	for i := range t.defs {
		d := t.defs[i]
		if d.ID == oldID {
			continue
		}
		d.Key = rewrite(d.Key)
		d.Element = rewrite(d.Element)
		d.Result = rewrite(d.Result)
		d.Statics = rewrite(d.Statics)
		for j := range d.Properties {
			d.Properties[j].Type = rewrite(d.Properties[j].Type)
		}
		for j := range d.Elements {
			d.Elements[j] = rewrite(d.Elements[j])
		}
		for j := range d.Params {
			d.Params[j] = rewrite(d.Params[j])
		}
		for j := range d.Signatures {
			d.Signatures[j].Result = rewrite(d.Signatures[j].Result)
			for k := range d.Signatures[j].Params {
				d.Signatures[j].Params[k].Type = rewrite(d.Signatures[j].Params[k].Type)
			}
		}
		if len(d.Members) > 0 {
			for j := range d.Members {
				d.Members[j] = rewrite(d.Members[j])
			}
			d.Members = dedupSortedInts(d.Members)
		}
		filtered = append(filtered, d)
	}
	t.defs = filtered
	clear(t.defByID)
	for i := range t.defs {
		t.defByID[t.defs[i].ID] = i
	}
	for i := range t.refCache {
		if t.refCache[i].nirID == oldID {
			t.refCache[i].nirID = newID
		}
	}
	for k, v := range t.byKey {
		if v == oldID {
			t.byKey[k] = newID
		}
	}
}

func dedupSortedInts(xs []int) []int {
	if len(xs) <= 1 {
		return xs
	}
	sort.Ints(xs)
	out := xs[:1]
	for _, v := range xs[1:] {
		if v != out[len(out)-1] {
			out = append(out, v)
		}
	}
	return out
}

func (t *typeTable) hasUndefinedMember(typ *frontend.Type) bool {
	resolved := t.facts.ResolveType(typ)
	if resolved == nil || resolved.Kind != frontend.KindUnion {
		return false
	}
	for i := range resolved.Members {
		if t.facts.ResolveType(&resolved.Members[i]).Kind == frontend.KindUndefined {
			return true
		}
	}
	return false
}

func (t *typeTable) defOf(id int, kind string) *nir.TypeDef {
	if idx, ok := t.defByID[id]; ok && idx >= 0 && idx < len(t.defs) {
		if t.defs[idx].ID == id && t.defs[idx].Kind == kind {
			return &t.defs[idx]
		}
		return nil
	}
	return nil
}

func (t *typeTable) intern(def nir.TypeDef, key string) int {
	if id, ok := t.byKey[key]; ok {
		return id
	}
	def.ID = t.next
	t.next++
	t.byKey[key] = def.ID
	slot := len(t.defs)
	t.defs = append(t.defs, def)
	t.defByID[def.ID] = slot
	return def.ID
}

func (t *typeTable) recordObjectLiterals(id int, typ *frontend.Type) {
	if typ == nil {
		return
	}
	var lits map[string]string
	for i := range typ.Properties {
		p := &typ.Properties[i]
		if p.Type.Literal != "" {
			if lits == nil {
				lits = make(map[string]string)
			}
			lits[p.Name] = p.Type.Literal
		}
	}
	if len(lits) == 0 {
		return
	}
	if prev, exists := t.objLiterals[id]; exists {
		for k, v := range prev {
			if lits[k] != v {
				delete(prev, k)
			}
		}
		return
	}
	t.objLiterals[id] = lits
}

func (t *typeTable) object(typ *frontend.Type, depth int) (int, error) {
	if typ != nil && typ.Name != "" {
		if id, ok := t.classTypeByName[typ.Name]; ok {
			return id, nil
		}
	}
	def, key, err := t.buildObject(typ, depth)
	if err != nil {
		return 0, err
	}
	id := t.intern(def, key)
	t.recordObjectLiterals(id, typ)
	return id, nil
}

func (t *typeTable) buildObject(typ *frontend.Type, depth int) (nir.TypeDef, string, error) {
	props := append([]frontend.Property(nil), typ.Properties...)
	sort.SliceStable(props, func(i, j int) bool { return props[i].Name < props[j].Name })
	var key strings.Builder
	key.WriteString("object{")
	def := nir.TypeDef{Kind: nir.TypeKindObject, Name: typ.Name}
	for i := range props {
		prop := &props[i]
		if prop.Name == "" {
			return nir.TypeDef{}, "", fmt.Errorf("对象属性缺少名字")
		}
		fieldID, err := t.idDepth(&prop.Type, depth+1)
		if err != nil {
			return nir.TypeDef{}, "", err
		}
		if fieldID == nir.TypeVoid {
			return nir.TypeDef{}, "", fmt.Errorf("对象属性 %q 不能是 void", prop.Name)
		}
		if prop.Optional {
			// 可选属性用联合里的 undefined 表示缺失；布局仍是固定字段，
			// 对象字面量省略字段时由降低器显式装箱 undefined。
			// 若 fieldID 正在两阶段递归构造中（尚未回填 Members），回退检查前端联合定义。
			if !t.isUnionMember(fieldID, nir.TypeUndefined) && !t.hasUndefinedMember(&prop.Type) {
				return nir.TypeDef{}, "", fmt.Errorf("可选属性 %q 需要包含 undefined 的联合类型", prop.Name)
			}
		}
		// 可选与必填即使字段类型相同也是不同形状：可选允许省略字段，
		// 是否允许省略不能只由类型 ID 推出来。
		marker := ""
		if prop.Optional {
			marker = "?"
		}
		fmt.Fprintf(&key, "%s%s:%d;", prop.Name, marker, fieldID)
		def.Properties = append(def.Properties, nir.TypeProperty{Name: prop.Name, Type: fieldID, Optional: prop.Optional})
	}
	key.WriteString("}")
	return def, key.String(), nil
}

// array 为一个同质数组分配类型 ID。元素类型递归进入类型表，结构相同的数组
// 复用同一条目。
func (t *typeTable) array(typ *frontend.Type, depth int) (int, error) {
	return t.elementContainer(typ, nir.TypeKindArray, "数组", depth)
}

// list 为动态引用列表 List<T> 分配类型 ID，与 array 共享单元素去重规则。
func (t *typeTable) list(typ *frontend.Type, depth int) (int, error) {
	return t.elementContainer(typ, nir.TypeKindList, "列表", depth)
}

// mapType 为键值映射 Map<K, V> 分配类型 ID，键限制为标量类型。
func (t *typeTable) mapType(typ *frontend.Type, depth int) (int, error) {
	def, key, err := t.buildMap(typ, depth)
	if err != nil {
		return 0, err
	}
	return t.intern(def, key), nil
}

func (t *typeTable) buildMap(typ *frontend.Type, depth int) (nir.TypeDef, string, error) {
	if typ.Key == nil || typ.Element == nil {
		return nir.TypeDef{}, "", fmt.Errorf("映射缺少键或值类型")
	}
	kID, err := t.idDepth(typ.Key, depth+1)
	if err != nil {
		return nir.TypeDef{}, "", fmt.Errorf("映射键：%w", err)
	}
	if kID != nir.TypeNumber && kID != nir.TypeString && kID != nir.TypeBool {
		return nir.TypeDef{}, "", fmt.Errorf("Map 键类型只支持 number、string 或 boolean")
	}
	vID, err := t.idDepth(typ.Element, depth+1)
	if err != nil {
		return nir.TypeDef{}, "", fmt.Errorf("映射值：%w", err)
	}
	if vID == nir.TypeVoid {
		return nir.TypeDef{}, "", fmt.Errorf("映射值不能是 void")
	}
	key := fmt.Sprintf("map{%d,%d}", kID, vID)
	return nir.TypeDef{Kind: nir.TypeKindMap, Key: kID, Element: vID}, key, nil
}

// setType 为去重集合 Set<T> 分配类型 ID，元素限制为标量类型。
func (t *typeTable) setType(typ *frontend.Type, depth int) (int, error) {
	def, key, err := t.buildSet(typ, depth)
	if err != nil {
		return 0, err
	}
	return t.intern(def, key), nil
}

func (t *typeTable) buildSet(typ *frontend.Type, depth int) (nir.TypeDef, string, error) {
	if typ.Element == nil {
		return nir.TypeDef{}, "", fmt.Errorf("集合缺少元素类型")
	}
	eID, err := t.idDepth(typ.Element, depth+1)
	if err != nil {
		return nir.TypeDef{}, "", fmt.Errorf("集合元素：%w", err)
	}
	if eID != nir.TypeNumber && eID != nir.TypeString && eID != nir.TypeBool {
		return nir.TypeDef{}, "", fmt.Errorf("Set 元素类型只支持 number、string 或 boolean")
	}
	key := fmt.Sprintf("set{%d}", eID)
	return nir.TypeDef{Kind: nir.TypeKindSet, Element: eID}, key, nil
}

func (t *typeTable) elementContainer(typ *frontend.Type, kind, label string, depth int) (int, error) {
	def, key, err := t.buildElementContainer(typ, kind, label, depth)
	if err != nil {
		return 0, err
	}
	return t.intern(def, key), nil
}

func (t *typeTable) buildElementContainer(typ *frontend.Type, kind, label string, depth int) (nir.TypeDef, string, error) {
	if typ.Element == nil {
		return nir.TypeDef{}, "", fmt.Errorf("%s缺少元素类型", label)
	}
	element, err := t.idDepth(typ.Element, depth+1)
	if err != nil {
		return nir.TypeDef{}, "", fmt.Errorf("%s元素：%w", label, err)
	}
	if element == nir.TypeVoid {
		return nir.TypeDef{}, "", fmt.Errorf("%s元素不能是 void", label)
	}
	key := fmt.Sprintf("%s{%d}", kind, element)
	return nir.TypeDef{Kind: kind, Element: element}, key, nil
}

// tuple 为一个固定长度元组分配类型 ID。元素按位置保留类型，空元组没有
// 可执行布局，明确拒绝。
func (t *typeTable) tuple(typ *frontend.Type, depth int) (int, error) {
	def, key, err := t.buildTuple(typ, depth)
	if err != nil {
		return 0, err
	}
	return t.intern(def, key), nil
}

func (t *typeTable) buildTuple(typ *frontend.Type, depth int) (nir.TypeDef, string, error) {
	if len(typ.Elements) == 0 {
		return nir.TypeDef{}, "", fmt.Errorf("空元组还没有 NIR 表示")
	}
	elements := make([]int, 0, len(typ.Elements))
	for i := range typ.Elements {
		id, err := t.idDepth(&typ.Elements[i], depth+1)
		if err != nil {
			return nir.TypeDef{}, "", fmt.Errorf("元组第 %d 个元素：%w", i+1, err)
		}
		if id == nir.TypeVoid {
			return nir.TypeDef{}, "", fmt.Errorf("元组第 %d 个元素不能是 void", i+1)
		}
		elements = append(elements, id)
	}
	var key strings.Builder
	key.WriteString("tuple{")
	for _, id := range elements {
		fmt.Fprintf(&key, "%d;", id)
	}
	key.WriteString("}")
	return nir.TypeDef{Kind: nir.TypeKindTuple, Elements: elements}, key.String(), nil
}

// union 为一个联合类型分配类型 ID。成员排序后再去重，保证 `number | null`
// 与 `null | number` 落到同一个条目；若所有成员在运行时共享同一 NIR 类型
// （例如字段布局相同的判别联合变体），直接返回该成员 ID。
func (t *typeTable) union(typ *frontend.Type, depth int) (int, error) {
	def, key, err := t.buildUnion(typ, depth)
	if err != nil {
		return 0, err
	}
	if len(def.Members) == 1 {
		return def.Members[0], nil
	}
	return t.intern(def, key), nil
}

func (t *typeTable) buildUnion(typ *frontend.Type, depth int) (nir.TypeDef, string, error) {
	if len(typ.Members) < 2 {
		return nir.TypeDef{}, "", fmt.Errorf("联合类型至少需要两个成员")
	}
	members := make([]int, 0, len(typ.Members))
	for i := range typ.Members {
		id, err := t.idDepth(&typ.Members[i], depth+1)
		if err != nil {
			return nir.TypeDef{}, "", fmt.Errorf("联合第 %d 个成员：%w", i+1, err)
		}
		if id == nir.TypeVoid {
			return nir.TypeDef{}, "", fmt.Errorf("联合第 %d 个成员不能是 void", i+1)
		}
		members = append(members, id)
	}
	members = dedupSortedInts(members)
	if len(members) == 1 {
		return nir.TypeDef{Kind: nir.TypeKindUnion, Members: members}, "", nil
	}
	var key strings.Builder
	key.WriteString("union{")
	for _, id := range members {
		fmt.Fprintf(&key, "%d;", id)
	}
	key.WriteString("}")
	return nir.TypeDef{Kind: nir.TypeKindUnion, Members: members}, key.String(), nil
}

// function 为函数类型分配类型 ID。参数不能是 void，返回值可以是 void；
// 参数表和返回值共同构成去重键。
func (t *typeTable) function(typ *frontend.Type, depth int) (int, error) {
	def, key, err := t.buildFunction(typ, depth)
	if err != nil {
		return 0, err
	}
	return t.intern(def, key), nil
}

func (t *typeTable) buildFunction(typ *frontend.Type, depth int) (nir.TypeDef, string, error) {
	if typ.Result == nil {
		return nir.TypeDef{}, "", fmt.Errorf("函数类型缺少返回类型")
	}
	params := make([]int, 0, len(typ.Params))
	for i := range typ.Params {
		id, err := t.idDepth(&typ.Params[i].Type, depth+1)
		if err != nil {
			return nir.TypeDef{}, "", fmt.Errorf("函数类型第 %d 个参数：%w", i+1, err)
		}
		if id == nir.TypeVoid {
			return nir.TypeDef{}, "", fmt.Errorf("函数类型第 %d 个参数不能是 void", i+1)
		}
		if typ.Params[i].HasDefault {
			id = t.unionWithUndefined(id)
		}
		params = append(params, id)
	}
	result, err := t.idDepth(typ.Result, depth+1)
	if err != nil {
		return nir.TypeDef{}, "", fmt.Errorf("函数类型返回值：%w", err)
	}
	var key strings.Builder
	key.WriteString("function{")
	for _, id := range params {
		fmt.Fprintf(&key, "%d;", id)
	}
	fmt.Fprintf(&key, "}->%d", result)
	return nir.TypeDef{Kind: nir.TypeKindFunction, Params: params, Result: result}, key.String(), nil
}

// constructor 为一等构造器类型（ConstructorType / ConstructSignature）分配 NIR 类型 ID。
func (t *typeTable) constructor(typ *frontend.Type, depth int) (int, error) {
	def, key, err := t.buildConstructor(typ, depth)
	if err != nil {
		return 0, err
	}
	return t.intern(def, key), nil
}

func (t *typeTable) buildConstructor(typ *frontend.Type, depth int) (nir.TypeDef, string, error) {
	srcSigs := typ.ConstructSignatures
	if len(srcSigs) == 0 && typ.Result != nil {
		srcSigs = []frontend.Signature{{
			Params: typ.Params,
			Result: typ.Result,
		}}
	}
	if len(srcSigs) == 0 {
		return nir.TypeDef{}, "", fmt.Errorf("构造器类型缺少构造签名")
	}
	sigs := make([]nir.ConstructorSignature, 0, len(srcSigs))
	var key strings.Builder
	key.WriteString("constructor{")
	for si := range srcSigs {
		s := &srcSigs[si]
		if s.Result == nil {
			return nir.TypeDef{}, "", fmt.Errorf("构造器第 %d 组签名缺少返回类型", si+1)
		}
		params := make([]nir.ConstructorParam, 0, len(s.Params))
		if s.Abstract {
			key.WriteString("abs:")
		}
		key.WriteByte('(')
		for pi := range s.Params {
			p := &s.Params[pi]
			pid, err := t.idDepth(&p.Type, depth+1)
			if err != nil {
				return nir.TypeDef{}, "", fmt.Errorf("构造器第 %d 组签名第 %d 个参数：%w", si+1, pi+1, err)
			}
			if pid == nir.TypeVoid {
				return nir.TypeDef{}, "", fmt.Errorf("构造器第 %d 组签名第 %d 个参数不能是 void", si+1, pi+1)
			}
			if p.HasDefault {
				pid = t.unionWithUndefined(pid)
			}
			params = append(params, nir.ConstructorParam{
				Type:       pid,
				Optional:   p.Optional,
				HasDefault: p.HasDefault,
				Rest:       p.Rest,
			})
			fmt.Fprintf(&key, "%d", pid)
			if p.Optional {
				key.WriteByte('?')
			}
			if p.HasDefault {
				key.WriteByte('=')
			}
			if p.Rest {
				key.WriteString("...")
			}
			key.WriteByte(',')
		}
		resID, err := t.idDepth(s.Result, depth+1)
		if err != nil {
			return nir.TypeDef{}, "", fmt.Errorf("构造器第 %d 组签名返回类型：%w", si+1, err)
		}
		if resID == nir.TypeVoid {
			return nir.TypeDef{}, "", fmt.Errorf("构造器第 %d 组签名返回类型不能是 void", si+1)
		}
		sigs = append(sigs, nir.ConstructorSignature{
			Abstract: s.Abstract,
			Params:   params,
			Result:   resID,
		})
		fmt.Fprintf(&key, ")->%d;", resID)
	}
	staticsID := 0
	if len(typ.Properties) > 0 {
		var staticProps []frontend.Property
		for i := range typ.Properties {
			if typ.Properties[i].Name != "prototype" {
				staticProps = append(staticProps, typ.Properties[i])
			}
		}
		if len(staticProps) > 0 {
			sObj := &frontend.Type{Kind: frontend.KindObject, Properties: staticProps}
			sDef, sKey, err := t.buildObject(sObj, depth+1)
			if err != nil {
				return nir.TypeDef{}, "", fmt.Errorf("构造器静态属性：%w", err)
			}
			staticsID = t.intern(sDef, sKey)
			fmt.Fprintf(&key, "statics:%d;", staticsID)
		}
	}
	key.WriteByte('}')
	return nir.TypeDef{
		Kind:       nir.TypeKindConstructor,
		Signatures: sigs,
		Statics:    staticsID,
	}, key.String(), nil
}

// ensureObjectField 确保对象类型定义包含指定隐藏字段（例如 ClassExpression 实例的 $classDesc）。
func (t *typeTable) ensureObjectField(objTypeID int, fieldName string, fieldTypeID int) {
	def := t.objectDef(objTypeID)
	if def == nil {
		return
	}
	for _, p := range def.Properties {
		if p.Name == fieldName {
			return
		}
	}
	def.Properties = append(def.Properties, nir.TypeProperty{
		Name: fieldName,
		Type: fieldTypeID,
	})
}

// ensureOptionalObjectField 确保对象类型定义包含指定可选隐藏字段（例如对象字面量访问器的 $get_*/$set_*）。
func (t *typeTable) ensureOptionalObjectField(objTypeID int, fieldName string, fieldTypeID int) {
	def := t.objectDef(objTypeID)
	if def == nil {
		return
	}
	for i := range def.Properties {
		if def.Properties[i].Name == fieldName {
			def.Properties[i].Optional = true
			return
		}
	}
	def.Properties = append(def.Properties, nir.TypeProperty{
		Name:     fieldName,
		Type:     fieldTypeID,
		Optional: true,
	})
}

// ctorCellType 返回用于回填 ClassExpression 自身构造器描述符的单字段 cell 对象类型。
func (t *typeTable) ctorCellType(ctorTypeID int) int {
	key := fmt.Sprintf("ctorcell{%d}", ctorTypeID)
	return t.intern(nir.TypeDef{
		Kind: nir.TypeKindObject,
		Properties: []nir.TypeProperty{
			{Name: "c", Type: ctorTypeID},
		},
	}, key)
}
