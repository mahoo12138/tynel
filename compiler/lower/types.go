package lower

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// typeTable 把事实里的结构化类型分配成 NIR 类型 ID。内置标量使用固定 ID；
// 对象按首次使用顺序分配 >= 8 的 ID，结构相同（忽略类型名）的对象复用同一
// 个条目。属性按名字排序，既让去重稳定，也让 bridge 的字段顺序可预测。
type typeTable struct {
	facts *frontend.Facts
	defs  []nir.TypeDef
	byKey map[string]int
	next  int
	subst map[string]frontend.Type // 单态化实例的类型实参
}

func newTypeTable(facts *frontend.Facts) *typeTable {
	return &typeTable{facts: facts, byKey: make(map[string]int), next: nir.FirstComposite}
}

// id 返回一个事实类型的 NIR 类型 ID。泛型实例降低期间，类型参数先按当前
// 实例的类型实参替换；void 由调用方按位置决定是否允许。
func (t *typeTable) id(typ *frontend.Type) (int, error) {
	if len(t.subst) > 0 {
		substituted, err := frontend.SubstituteType(typ, t.subst)
		if err != nil {
			return 0, err
		}
		typ = substituted
	}
	return t.idDepth(typ, 0)
}

func (t *typeTable) idDepth(typ *frontend.Type, depth int) (int, error) {
	if typ == nil {
		return 0, fmt.Errorf("缺少类型摘要")
	}
	if depth > maxDepth {
		return 0, fmt.Errorf("类型嵌套超过 %d 层", maxDepth)
	}
	resolved := t.facts.ResolveType(typ)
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
		return t.object(resolved, depth)
	case frontend.KindArray:
		return t.array(resolved, depth)
	case frontend.KindList:
		return t.list(resolved, depth)
	case frontend.KindTuple:
		return t.tuple(resolved, depth)
	case frontend.KindUnion:
		return t.union(resolved, depth)
	case frontend.KindFunction:
		return t.function(resolved, depth)
	}
	return 0, fmt.Errorf("类型 %s 还没有 NIR 表示", resolved.Kind)
}

// comparable 报告严格相等是否支持这个类型：标量、对象引用和列表引用都支持。
func (t *typeTable) comparable(id int) bool {
	switch id {
	case nir.TypeNumber, nir.TypeBool, nir.TypeString:
		return true
	}
	return t.isObject(id) || t.isList(id)
}

func (t *typeTable) isObject(id int) bool {
	def := t.objectDef(id)
	return def != nil
}

func (t *typeTable) isList(id int) bool {
	return t.listDef(id) != nil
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

func (t *typeTable) tupleDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindTuple)
}

func (t *typeTable) unionDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindUnion)
}

func (t *typeTable) functionDef(id int) *nir.TypeDef {
	return t.defOf(id, nir.TypeKindFunction)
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

func (t *typeTable) defOf(id int, kind string) *nir.TypeDef {
	for i := range t.defs {
		if t.defs[i].ID == id && t.defs[i].Kind == kind {
			return &t.defs[i]
		}
	}
	return nil
}

func (t *typeTable) object(typ *frontend.Type, depth int) (int, error) {
	props := append([]frontend.Property(nil), typ.Properties...)
	sort.SliceStable(props, func(i, j int) bool { return props[i].Name < props[j].Name })
	var key strings.Builder
	key.WriteString("object{")
	def := nir.TypeDef{Kind: nir.TypeKindObject, Name: typ.Name}
	for i := range props {
		prop := &props[i]
		if prop.Name == "" {
			return 0, fmt.Errorf("对象属性缺少名字")
		}
		fieldID, err := t.idDepth(&prop.Type, depth+1)
		if err != nil {
			return 0, err
		}
		if fieldID == nir.TypeVoid {
			return 0, fmt.Errorf("对象属性 %q 不能是 void", prop.Name)
		}
		if prop.Optional {
			// 可选属性用联合里的 undefined 表示缺失；布局仍是固定字段，
			// 对象字面量省略字段时由降低器显式装箱 undefined。
			if !t.isUnionMember(fieldID, nir.TypeUndefined) {
				return 0, fmt.Errorf("可选属性 %q 需要包含 undefined 的联合类型", prop.Name)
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
	if id, ok := t.byKey[key.String()]; ok {
		return id, nil
	}
	def.ID = t.next
	t.next++
	t.byKey[key.String()] = def.ID
	t.defs = append(t.defs, def)
	return def.ID, nil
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

func (t *typeTable) elementContainer(typ *frontend.Type, kind, label string, depth int) (int, error) {
	if typ.Element == nil {
		return 0, fmt.Errorf("%s缺少元素类型", label)
	}
	element, err := t.idDepth(typ.Element, depth+1)
	if err != nil {
		return 0, fmt.Errorf("%s元素：%w", label, err)
	}
	if element == nir.TypeVoid {
		return 0, fmt.Errorf("%s元素不能是 void", label)
	}
	key := fmt.Sprintf("%s{%d}", kind, element)
	if id, ok := t.byKey[key]; ok {
		return id, nil
	}
	def := nir.TypeDef{ID: t.next, Kind: kind, Element: element}
	t.next++
	t.byKey[key] = def.ID
	t.defs = append(t.defs, def)
	return def.ID, nil
}

// tuple 为一个固定长度元组分配类型 ID。元素按位置保留类型，空元组没有
// 可执行布局，明确拒绝。
func (t *typeTable) tuple(typ *frontend.Type, depth int) (int, error) {
	if len(typ.Elements) == 0 {
		return 0, fmt.Errorf("空元组还没有 NIR 表示")
	}
	elements := make([]int, 0, len(typ.Elements))
	for i := range typ.Elements {
		id, err := t.idDepth(&typ.Elements[i], depth+1)
		if err != nil {
			return 0, fmt.Errorf("元组第 %d 个元素：%w", i+1, err)
		}
		if id == nir.TypeVoid {
			return 0, fmt.Errorf("元组第 %d 个元素不能是 void", i+1)
		}
		elements = append(elements, id)
	}
	var key strings.Builder
	key.WriteString("tuple{")
	for _, id := range elements {
		fmt.Fprintf(&key, "%d;", id)
	}
	key.WriteString("}")
	if id, ok := t.byKey[key.String()]; ok {
		return id, nil
	}
	def := nir.TypeDef{ID: t.next, Kind: nir.TypeKindTuple, Elements: elements}
	t.next++
	t.byKey[key.String()] = def.ID
	t.defs = append(t.defs, def)
	return def.ID, nil
}

// union 为一个联合类型分配类型 ID。成员排序后再去重，保证 `number | null`
// 与 `null | number` 落到同一个条目；标签顺序由排序后的成员表决定。
func (t *typeTable) union(typ *frontend.Type, depth int) (int, error) {
	if len(typ.Members) < 2 {
		return 0, fmt.Errorf("联合类型至少需要两个成员")
	}
	members := make([]int, 0, len(typ.Members))
	for i := range typ.Members {
		id, err := t.idDepth(&typ.Members[i], depth+1)
		if err != nil {
			return 0, fmt.Errorf("联合第 %d 个成员：%w", i+1, err)
		}
		if id == nir.TypeVoid {
			return 0, fmt.Errorf("联合第 %d 个成员不能是 void", i+1)
		}
		members = append(members, id)
	}
	sort.Ints(members)
	var key strings.Builder
	key.WriteString("union{")
	for _, id := range members {
		fmt.Fprintf(&key, "%d;", id)
	}
	key.WriteString("}")
	if id, ok := t.byKey[key.String()]; ok {
		return id, nil
	}
	def := nir.TypeDef{ID: t.next, Kind: nir.TypeKindUnion, Members: members}
	t.next++
	t.byKey[key.String()] = def.ID
	t.defs = append(t.defs, def)
	return def.ID, nil
}

// function 为函数类型分配类型 ID。参数不能是 void，返回值可以是 void；
// 参数表和返回值共同构成去重键。
func (t *typeTable) function(typ *frontend.Type, depth int) (int, error) {
	if typ.Result == nil {
		return 0, fmt.Errorf("函数类型缺少返回类型")
	}
	params := make([]int, 0, len(typ.Params))
	for i := range typ.Params {
		id, err := t.idDepth(&typ.Params[i].Type, depth+1)
		if err != nil {
			return 0, fmt.Errorf("函数类型第 %d 个参数：%w", i+1, err)
		}
		if id == nir.TypeVoid {
			return 0, fmt.Errorf("函数类型第 %d 个参数不能是 void", i+1)
		}
		params = append(params, id)
	}
	result, err := t.idDepth(typ.Result, depth+1)
	if err != nil {
		return 0, fmt.Errorf("函数类型返回值：%w", err)
	}
	var key strings.Builder
	key.WriteString("function{")
	for _, id := range params {
		fmt.Fprintf(&key, "%d;", id)
	}
	fmt.Fprintf(&key, "}->%d", result)
	if id, ok := t.byKey[key.String()]; ok {
		return id, nil
	}
	def := nir.TypeDef{ID: t.next, Kind: nir.TypeKindFunction, Params: params, Result: result}
	t.next++
	t.byKey[key.String()] = def.ID
	t.defs = append(t.defs, def)
	return def.ID, nil
}
