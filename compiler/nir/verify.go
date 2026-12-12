package nir

import (
	"fmt"
	"math"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/natives"
)

// Verify 检查模块的语义合法性，返回第一处错误。
//
// 它先按默认预算重做一次格式检查，再检查入口签名、声明唯一性、参数引用、
// 调用实参、返回要求和表达式类型。验证器不假设模块来自 JSON 解码：内存里
// 直接构造的结构同样要过这一关，因此坏引用和循环引用不能靠解码器兜住。
//
// 它不导入 tsgo 或 Go 内部对象，只看 NIR 自己的数据。
func Verify(module *Module) error {
	return VerifyWithLimits(module, DefaultLimits())
}

// VerifyWithLimits 与 Verify 相同，但使用调用方给出的预算。
func VerifyWithLimits(module *Module, limits Limits) error {
	if module == nil {
		return badf("nir.missing", "模块为空")
	}
	// 格式、字段、预算和「表达式必须是树」先过一遍。循环结构在这里被拒绝，
	// 后面的递归检查才不会卡住。
	if err := module.check(limits); err != nil {
		return err
	}

	c := &checker{
		entry:          module.Entry,
		funcs:          make(map[string]*Function, len(module.Functions)),
		globals:        make(map[string]*Global, len(module.Globals)),
		writtenGlobals: make(map[string]bool, len(module.Globals)),
		types:          typeIndex(module.Types),
	}
	for i := range module.Globals {
		g := &module.Globals[i]
		if prev, exists := c.globals[g.Name]; exists {
			return failAt("nir.duplicate-name", g.Pos,
				"全局槽位 %q 重复声明，另一处在 %s", g.Name, describePos(prev.Pos))
		}
		if !c.valueType(g.Type) {
			return failAt("nir.global-type", g.Pos, "全局槽位 %q 的类型必须是值类型，实际为 %s", g.Name, typeName(g.Type))
		}
		c.globals[g.Name] = g
	}
	for i := range module.Functions {
		f := &module.Functions[i]
		if prev, exists := c.funcs[f.Name]; exists {
			return failAt("nir.duplicate-name", f.Pos,
				"函数 %q 重复声明，另一处在 %s", f.Name, describePos(prev.Pos))
		}
		c.funcs[f.Name] = f
	}

	entry, ok := c.funcs[module.Entry]
	if !ok {
		return badf("nir.entry-missing", "入口函数 %q 不存在", module.Entry)
	}
	if len(entry.Params) != 0 || entry.Result != TypeVoid {
		return failAt("nir.entry-signature", entry.Pos,
			"入口函数 %q 必须没有参数且返回 void，实际有 %d 个参数、返回 %s",
			entry.Name, len(entry.Params), typeName(entry.Result))
	}

	for i := range module.Functions {
		if err := c.function(&module.Functions[i]); err != nil {
			return err
		}
	}
	if err := c.debug(module.Debug); err != nil {
		return err
	}
	return nil
}

// checker 保存一次验证的函数表与全局表，供调用与全局引用解析使用。
type checker struct {
	entry          string
	funcs          map[string]*Function
	globals        map[string]*Global
	writtenGlobals map[string]bool
	types          map[int]*TypeDef
	objProps       map[int]map[string]TypeProperty
	loops          []int
}

func (c *checker) objectProperty(typeID int, name string) (TypeProperty, bool) {
	def, ok := c.types[typeID]
	if !ok || def.Kind != TypeKindObject {
		return TypeProperty{}, false
	}
	if len(def.Properties) <= 8 {
		for _, prop := range def.Properties {
			if prop.Name == name {
				return prop, true
			}
		}
		return TypeProperty{}, false
	}
	if c.objProps == nil {
		c.objProps = make(map[int]map[string]TypeProperty)
	}
	props, exists := c.objProps[typeID]
	if !exists {
		props = make(map[string]TypeProperty, len(def.Properties))
		for _, prop := range def.Properties {
			props[prop.Name] = prop
		}
		c.objProps[typeID] = props
	}
	prop, found := props[name]
	return prop, found
}

// function 检查一个函数体。返回值类型与参数表在这一层确定，表达式只做类型
// 推导，不生成任何东西。
func (c *checker) bodyReturnType(f *Function) (int, error) {
	if !f.Async {
		return f.Result, nil
	}
	pDef, ok := c.types[f.Result]
	if !ok || pDef.Kind != TypeKindPromise {
		return 0, failAt("nir.type-kind", f.Pos, "async 函数 %q 的返回类型必须是 promise，实际为 %s", f.Name, typeName(f.Result))
	}
	return pDef.Element, nil
}

func (c *checker) function(f *Function) error {
	c.loops = c.loops[:0]
	retType, err := c.bodyReturnType(f)
	if err != nil {
		return err
	}
	root := &scope{params: make(map[string]int, len(f.Params)), names: make(map[string]int), mutable: make(map[string]bool)}
	for i := range f.Params {
		p := &f.Params[i]
		if _, exists := root.params[p.Name]; exists {
			return failAt("nir.duplicate-name", p.Pos, "函数 %q 的参数 %q 重复", f.Name, p.Name)
		}
		root.params[p.Name] = p.Type
	}

	// 函数体与参数共用最外层作用域：函数体顶层再 let 一个同名值属于重复声明，
	// 嵌套块里的同名 let 才是遮蔽。
	if err := c.stmts(f.Body, root, f); err != nil {
		return err
	}

	// 有值函数必须覆盖所有返回路径；只有一条 return 不够，if 的两臂都结束
	// 才算完整。完整规则见 returns.go。
	if retType != TypeVoid && !BlockReturns(f.Body) {
		pos := FirstMissingReturn(f.Body)
		if pos == nil {
			pos = f.Pos
		}
		return failAt("nir.missing-return", pos, "函数 %q 返回 %s，但有路径没有 return", f.Name, typeName(retType))
	}
	return nil
}

// stmts 检查一个语句块。sc 是该块的可见名字；if 的两条分支各自开一个子作用域。
func (c *checker) stmts(stmts []Stmt, sc *scope, f *Function) error {
	retType, err := c.bodyReturnType(f)
	if err != nil {
		return err
	}
	for i := range stmts {
		s := &stmts[i]
		switch s.Op {
		case OpReturn:
			if retType == TypeVoid {
				if s.Value != nil {
					return failAt("nir.result-type", s.Pos, "void 函数 %q 的 return 不能带返回值", f.Name)
				}
				continue
			}
			if s.Value == nil {
				return failAt("nir.result-type", s.Pos, "函数 %q 返回 %s，return 必须带值", f.Name, typeName(retType))
			}
			got, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if got != retType {
				return failAt("nir.result-type", s.Pos, "函数 %q 声明返回 %s，实际返回 %s", f.Name, typeName(retType), typeName(got))
			}
		case OpPrint:
			got, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if got != TypeNumber && got != TypeBool && got != TypeString {
				return failAt("nir.print-type", s.Pos, "print 只接受 number、bool 或 string，实际为 %s", typeName(got))
			}
		case OpDiscard:
			// 结果被丢弃，类型只用来确认表达式本身成立：number、bool 与 void 都行。
			if _, err := c.exprType(s.Value, sc); err != nil {
				return err
			}
		case OpLet:
			got, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if !c.valueType(got) {
				return failAt("nir.local-type", s.Pos, "let %q 的值必须是值类型，实际为 %s", s.Name, typeName(got))
			}
			if _, exists := sc.names[s.Name]; exists {
				return failAt("nir.duplicate-name", s.Pos, "函数 %q 里 %q 重复定义", f.Name, s.Name)
			}
			if _, exists := sc.params[s.Name]; exists {
				return failAt("nir.duplicate-name", s.Pos, "函数 %q 里 %q 与参数重复", f.Name, s.Name)
			}
			sc.names[s.Name] = got
			sc.mutable[s.Name] = s.Mutable
		case OpAlloc:
			def, ok := c.types[s.Type]
			if !ok || def.Kind != TypeKindObject {
				return failAt("nir.type-kind", s.Pos, "alloc 的 type 不是 object 类型：%s", typeName(s.Type))
			}
			if err := c.bindAggregate(s, sc, f); err != nil {
				return err
			}
		case OpObject:
			def, ok := c.types[s.Type]
			if !ok || def.Kind != TypeKindObject {
				return failAt("nir.type-kind", s.Pos, "object 的 type 不是 object 类型：%s", typeName(s.Type))
			}
			if len(s.Fields) != len(def.Properties) {
				return failAt("nir.missing", s.Pos, "对象字面量有 %d 个字段，类型 %s 需要 %d 个", len(s.Fields), typeName(s.Type), len(def.Properties))
			}
			seenField := make(map[string]bool, len(s.Fields))
			for i := range s.Fields {
				field := &s.Fields[i]
				prop, ok := c.objectProperty(s.Type, field.Name)
				if !ok {
					return failAt("nir.unknown-field", s.Pos, "类型 %s 没有属性 %q", typeName(s.Type), field.Name)
				}
				if seenField[field.Name] {
					return failAt("nir.duplicate-name", s.Pos, "对象字面量的字段 %q 重复", field.Name)
				}
				seenField[field.Name] = true
				got, err := c.exprType(&field.Value, sc)
				if err != nil {
					return err
				}
				if got != prop.Type {
					return failAt("nir.object-field", s.Pos, "字段 %q 需要 %s，实际为 %s", field.Name, typeName(prop.Type), typeName(got))
				}
			}
			if _, exists := sc.names[s.Name]; exists {
				return failAt("nir.duplicate-name", s.Pos, "函数 %q 里 %q 重复定义", f.Name, s.Name)
			}
			if _, exists := sc.params[s.Name]; exists {
				return failAt("nir.duplicate-name", s.Pos, "函数 %q 里 %q 与参数重复", f.Name, s.Name)
			}
			sc.names[s.Name] = s.Type
		case OpArray:
			def, ok := c.types[s.Type]
			if !ok || def.Kind != TypeKindArray {
				return failAt("nir.type-kind", s.Pos, "array 的 type 不是 array 类型：%s", typeName(s.Type))
			}
			for i := range s.Items {
				got, err := c.exprType(&s.Items[i], sc)
				if err != nil {
					return err
				}
				if got != def.Element {
					return failAt("nir.array-item", s.Pos, "数组第 %d 个元素需要 %s，实际为 %s", i+1, typeName(def.Element), typeName(got))
				}
			}
			if err := c.bindAggregate(s, sc, f); err != nil {
				return err
			}
		case OpTuple:
			def, ok := c.types[s.Type]
			if !ok || def.Kind != TypeKindTuple {
				return failAt("nir.type-kind", s.Pos, "tuple 的 type 不是 tuple 类型：%s", typeName(s.Type))
			}
			if len(s.Items) != len(def.Elements) {
				return failAt("nir.tuple-item", s.Pos, "元组有 %d 个元素，类型需要 %d 个", len(s.Items), len(def.Elements))
			}
			for i := range s.Items {
				got, err := c.exprType(&s.Items[i], sc)
				if err != nil {
					return err
				}
				if got != def.Elements[i] {
					return failAt("nir.tuple-item", s.Pos, "元组第 %d 个元素需要 %s，实际为 %s", i+1, typeName(def.Elements[i]), typeName(got))
				}
			}
			if err := c.bindAggregate(s, sc, f); err != nil {
				return err
			}
		case OpIndex:
			base, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			def, ok := c.types[base]
			if !ok {
				return failAt("nir.type-kind", s.Pos, "index 的 value 不是复合类型：%s", typeName(base))
			}
			switch def.Kind {
			case TypeKindArray:
				index, err := c.exprType(s.Index, sc)
				if err != nil {
					return err
				}
				if index != TypeNumber {
					return failAt("nir.index-type", s.Pos, "数组索引必须是 number，实际为 %s", typeName(index))
				}
				if s.Type != def.Element {
					return failAt("nir.index-type", s.Pos, "索引结果声明为 %s，数组元素是 %s", typeName(s.Type), typeName(def.Element))
				}
			case TypeKindTuple:
				index, ok := literalIndex(s.Index)
				if !ok {
					return failAt("nir.index-type", s.Pos, "元组索引必须是非负整数数字字面量")
				}
				if index >= len(def.Elements) {
					return failAt("nir.index-bounds", s.Pos, "元组索引 %d 越界；长度是 %d", index, len(def.Elements))
				}
				if s.Type != def.Elements[index] {
					return failAt("nir.index-type", s.Pos, "元组第 %d 个元素是 %s，index 声明为 %s", index, typeName(def.Elements[index]), typeName(s.Type))
				}
			default:
				return failAt("nir.index-type", s.Pos, "index 的 value 必须是 array 或 tuple，实际为 %s", def.Kind)
			}
			if err := c.bindAggregate(s, sc, f); err != nil {
				return err
			}
		case OpWrap:
			def, ok := c.types[s.Type]
			if !ok || def.Kind != TypeKindUnion {
				return failAt("nir.type-kind", s.Pos, "wrap 的 type 不是 union 类型：%s", typeName(s.Type))
			}
			value, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if !containsType(def.Members, value) {
				return failAt("nir.union-member", s.Pos, "wrap 的值类型 %s 不是 union %s 的成员", typeName(value), typeName(s.Type))
			}
			if err := c.bindAggregate(s, sc, f); err != nil {
				return err
			}
		case OpUnwrap:
			value, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			def, ok := c.types[value]
			if !ok || def.Kind != TypeKindUnion {
				return failAt("nir.type-kind", s.Pos, "unwrap 的 value 不是 union 类型：%s", typeName(value))
			}
			if !containsType(def.Members, s.Type) {
				return failAt("nir.union-member", s.Pos, "unwrap 的目标类型 %s 不是 union %s 的成员", typeName(s.Type), typeName(value))
			}
			if err := c.bindAggregate(s, sc, f); err != nil {
				return err
			}
		case OpClosure:
			def, ok := c.types[s.Type]
			if !ok || def.Kind != TypeKindFunction {
				return failAt("nir.type-kind", s.Pos, "closure 的 type 不是 function 类型：%s", typeName(s.Type))
			}
			target, ok := c.funcs[s.Function]
			if !ok {
				return failAt("nir.unknown-function", s.Pos, "closure 引用了不存在的函数 %q", s.Function)
			}
			if len(s.Items)+len(def.Params) != len(target.Params) || def.Result != target.Result {
				return failAt("nir.function-signature", s.Pos, "函数 %q 的签名与 closure 的捕获项和函数类型不一致", s.Function)
			}
			for i := range s.Items {
				got, err := c.exprType(&s.Items[i], sc)
				if err != nil {
					return err
				}
				if want := target.Params[i].Type; got != want {
					return failAt("nir.arg-type", argPos(&s.Items[i], s.Pos),
						"closure %q 的第 %d 个捕获项需要 %s，实际为 %s", s.Function, i+1, typeName(want), typeName(got))
				}
			}
			for i := range def.Params {
				if def.Params[i] != target.Params[len(s.Items)+i].Type {
					return failAt("nir.function-signature", s.Pos,
						"函数 %q 的第 %d 个参数与 closure 的类型不一致", s.Function, i+1)
				}
			}
			if err := c.bindAggregate(s, sc, f); err != nil {
				return err
			}
		case OpClass:
			def, ok := c.types[s.Type]
			if !ok || def.Kind != TypeKindConstructor {
				return failAt("nir.type-kind", s.Pos, "class 的 type 不是 constructor 类型：%s", typeName(s.Type))
			}
			if s.ID < 0 || int64(s.ID) > MaxStaticClassID {
				return failAt("nir.bad-op", s.Pos, "class 的 id %d 超出静态类 ID 范围 [0..%d]", s.ID, MaxStaticClassID)
			}
			if s.Parent != nil {
				parentType, err := c.exprType(s.Parent, sc)
				if err != nil {
					return err
				}
				if !isConstructorType(c.types, parentType) {
					return failAt("nir.type-kind", s.Parent.Pos, "class 的 parent 必须是 constructor 类型，实际为 %s", typeName(parentType))
				}
			}
			itemTypes := make([]int, len(s.Items))
			for i := range s.Items {
				got, err := c.exprType(&s.Items[i], sc)
				if err != nil {
					return err
				}
				itemTypes[i] = got
			}
			hasConcrete := false
			for si := range def.Signatures {
				if !def.Signatures[si].Abstract {
					hasConcrete = true
					break
				}
			}
			if hasConcrete && s.Function == "" {
				return failAt("nir.missing", s.Pos, "非抽象 class 必须指定构造器函数 function")
			}
			if s.Function != "" {
				target, ok := c.funcs[s.Function]
				if !ok {
					return failAt("nir.unknown-function", s.Pos, "class 引用了不存在的构造器函数 %q", s.Function)
				}
				if len(itemTypes) > len(target.Params) {
					return failAt("nir.function-signature", s.Pos, "class 构造器函数 %q 的参数个数少于捕获项数量", s.Function)
				}
				for i, got := range itemTypes {
					if want := target.Params[i].Type; got != want {
						return failAt("nir.arg-type", argPos(&s.Items[i], s.Pos),
							"class %q 的第 %d 个捕获项需要 %s，实际为 %s", s.Function, i+1, typeName(want), typeName(got))
					}
				}
				matchedResult := false
				for si := range def.Signatures {
					if def.Signatures[si].Result == target.Result {
						matchedResult = true
						break
					}
				}
				if !matchedResult {
					return failAt("nir.function-signature", s.Pos, "class 构造器函数 %q 返回 %s，与 constructor 签名结果不匹配", s.Function, typeName(target.Result))
				}
			}
			if s.StaticInit != "" {
				initFn, ok := c.funcs[s.StaticInit]
				if !ok {
					return failAt("nir.unknown-function", s.Pos, "class 引用了不存在的静态初始化函数 %q", s.StaticInit)
				}
				if initFn.Result != TypeVoid {
					return failAt("nir.function-signature", s.Pos, "class 的 staticInit 函数 %q 必须返回 void，实际返回 %s", s.StaticInit, typeName(initFn.Result))
				}
				if len(initFn.Params) != 1+len(itemTypes) {
					return failAt("nir.function-signature", s.Pos, "class 的 staticInit 函数 %q 需要 1+%d 个参数（$self + 捕获项），实际有 %d 个", s.StaticInit, len(itemTypes), len(initFn.Params))
				}
				if initFn.Params[0].Type != s.Type {
					return failAt("nir.function-signature", s.Pos, "class 的 staticInit 函数 %q 第 1 个参数必须是 %s，实际为 %s", s.StaticInit, typeName(s.Type), typeName(initFn.Params[0].Type))
				}
				for i, got := range itemTypes {
					if want := initFn.Params[1+i].Type; got != want {
						return failAt("nir.arg-type", argPos(&s.Items[i], s.Pos),
							"class 的 staticInit 函数 %q 第 %d 个捕获项需要 %s，实际为 %s", s.StaticInit, i+1, typeName(want), typeName(got))
					}
				}
			}
			if err := c.bindAggregate(s, sc, f); err != nil {
				return err
			}
		case OpSet:
			got, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			want, ok := sc.lookupLocal(s.Name)
			if !ok {
				return failAt("nir.unknown-local", s.Pos, "set 的目标 %q 不是已定义的局部值", s.Name)
			}
			if !sc.lookupMutable(s.Name) {
				return failAt("nir.immutable-local", s.Pos, "set 的目标 %q 不是可变的 let", s.Name)
			}
			if got != want {
				return failAt("nir.assign-type", s.Pos, "set 的目标 %q 是 %s，右值是 %s", s.Name, typeName(want), typeName(got))
			}
		case OpSetGlobal:
			g, ok := c.globals[s.Name]
			if !ok {
				return failAt("nir.unknown-global", s.Pos, "setGlobal 的目标 %q 未在 globals 表中声明", s.Name)
			}
			if !g.Mutable {
				if f.Name != c.entry && f.Name != "__init" {
					return failAt("nir.immutable-global", s.Pos, "只读全局槽位 %q 的 setGlobal 只能出现在入口或 __init 初始化函数中，不能出现在函数 %q 内", s.Name, f.Name)
				}
				if c.writtenGlobals[s.Name] {
					return failAt("nir.immutable-global", s.Pos, "只读全局槽位 %q 不能被重复写入", s.Name)
				}
			}
			got, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if got != g.Type {
				return failAt("nir.assign-type", s.Pos, "setGlobal 的目标 %q 是 %s，右值是 %s", s.Name, typeName(g.Type), typeName(got))
			}
			c.writtenGlobals[s.Name] = true
		case OpSetField:
			base, err := c.exprType(s.Object, sc)
			if err != nil {
				return err
			}
			fieldOwner := base
			if cdef, ok := c.types[base]; ok && cdef.Kind == TypeKindConstructor && cdef.Statics != 0 {
				fieldOwner = cdef.Statics
			}
			prop, ok := c.objectProperty(fieldOwner, s.Name)
			if !ok {
				return failAt("nir.unknown-field", s.Pos, "类型 %s 没有属性 %q", typeName(base), s.Name)
			}
			got, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if got != prop.Type {
				return failAt("nir.assign-type", s.Pos, "setField 的字段 %q 需要 %s，右值是 %s", s.Name, typeName(prop.Type), typeName(got))
			}
		case OpSetIndex:
			base, err := c.exprType(s.Object, sc)
			if err != nil {
				return err
			}
			def, ok := c.types[base]
			if !ok || def.Kind != TypeKindArray {
				return failAt("nir.index-type", s.Pos, "setIndex 的目标必须是 array，实际为 %s", typeName(base))
			}
			index, err := c.exprType(s.Index, sc)
			if err != nil {
				return err
			}
			if index != TypeNumber {
				return failAt("nir.index-type", s.Pos, "setIndex 的索引必须是 number，实际为 %s", typeName(index))
			}
			got, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if got != def.Element {
				return failAt("nir.assign-type", s.Pos, "setIndex 的元素类型是 %s，右值是 %s", typeName(def.Element), typeName(got))
			}
		case OpWhile:
			for _, id := range c.loops {
				if id == s.ID {
					return failAt("nir.duplicate-loop", s.Pos, "循环 id %d 在同一函数里重复", s.ID)
				}
			}
			condScope := sc.child()
			if err := c.stmts(s.CondPre, condScope, f); err != nil {
				return err
			}
			cond, err := c.exprType(s.Cond, condScope)
			if err != nil {
				return err
			}
			if cond != TypeBool {
				return failAt("nir.condition-type", s.Pos, "while 的条件必须是 bool，实际为 %s", typeName(cond))
			}
			c.loops = append(c.loops, s.ID)
			err = c.stmts(s.Body, sc.child(), f)
			c.loops = c.loops[:len(c.loops)-1]
			if err != nil {
				return err
			}
		case OpBreak, OpContinue:
			// 目标是任意外层循环：无标签跳转由降低阶段指向最内层，带标签
			// 跳转可以指向更外层的循环，但必须仍在当前循环栈里。
			inLoop := false
			for _, id := range c.loops {
				if id == s.Target {
					inLoop = true
					break
				}
			}
			if !inLoop {
				return failAt("nir.loop-target", s.Pos, "%s 的目标 %d 不是外层循环", s.Op, s.Target)
			}
		case OpThrow:
			got, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if !isErrorType(c.types, got) {
				return failAt("nir.throw-type", s.Pos, "throw 的值必须是 error 类型，实际为 %s", typeName(got))
			}
		case OpErrorAttach:
			obj, err := c.exprType(s.Object, sc)
			if err != nil {
				return err
			}
			if !isErrorType(c.types, obj) {
				return failAt("nir.type-kind", s.Pos, "errorAttach 的 object 必须是 error 类型，实际为 %s", typeName(obj))
			}
			val, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if !isObjectType(c.types, val) {
				return failAt("nir.type-kind", s.Pos, "errorAttach 的 value 必须是 object 类型，实际为 %s", typeName(val))
			}
		case OpErrorSetName:
			obj, err := c.exprType(s.Object, sc)
			if err != nil {
				return err
			}
			if !isErrorType(c.types, obj) {
				return failAt("nir.type-kind", s.Pos, "errorSetName 的 object 必须是 error 类型，实际为 %s", typeName(obj))
			}
			val, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if val != TypeString {
				return failAt("nir.assign-type", s.Pos, "errorSetName 的 value 必须是 string，实际为 %s", typeName(val))
			}
		case OpErrorUnwrap:
			val, err := c.exprType(s.Value, sc)
			if err != nil {
				return err
			}
			if !isErrorType(c.types, val) {
				return failAt("nir.type-kind", s.Pos, "errorUnwrap 的 value 必须是 error 类型，实际为 %s", typeName(val))
			}
			if !isObjectType(c.types, s.Type) {
				return failAt("nir.type-kind", s.Pos, "errorUnwrap 的目标类型必须是 object，实际为 %s", typeName(s.Type))
			}
			if err := c.bindAggregate(s, sc, f); err != nil {
				return err
			}
		case OpTry:
			if err := c.stmts(s.Body, sc.child(), f); err != nil {
				return err
			}
			if s.HasCatch {
				catchScope := sc.child()
				if s.CatchName != "" {
					if !isErrorType(c.types, s.Type) {
						return failAt("nir.type-kind", s.Pos, "try 的 catch 绑定类型必须是 error，实际为 %s", typeName(s.Type))
					}
					catchScope.names[s.CatchName] = s.Type
					catchScope.mutable[s.CatchName] = false
				}
				if err := c.stmts(s.Catch, catchScope, f); err != nil {
					return err
				}
			}
			if s.HasFinally {
				if err := c.stmts(s.Finally, sc.child(), f); err != nil {
					return err
				}
			}
		case OpIf:
			got, err := c.exprType(s.Cond, sc)
			if err != nil {
				return err
			}
			if got != TypeBool {
				return failAt("nir.condition-type", s.Pos, "if 的条件必须是 bool，实际为 %s", typeName(got))
			}
			if err := c.stmts(s.Then, sc.child(), f); err != nil {
				return err
			}
			if len(s.Else) > 0 {
				if err := c.stmts(s.Else, sc.child(), f); err != nil {
					return err
				}
			}
		case OpShort:
			left, err := c.exprType(s.Left, sc)
			if err != nil {
				return err
			}
			if left != TypeBool {
				return failAt("nir.operand-type", s.Pos, "short %q 的左侧必须是 bool，实际为 %s", s.Operator, typeName(left))
			}
			// 右侧的准备工作只在这里执行，局部值也只在这里可见；value 在同一
			// 个子作用域里求值，随后赋给外层的 name。
			right := sc.child()
			if err := c.stmts(s.Right, right, f); err != nil {
				return err
			}
			value, err := c.exprType(s.Value, right)
			if err != nil {
				return err
			}
			if value != TypeBool {
				return failAt("nir.operand-type", s.Pos, "short %q 的右侧必须是 bool，实际为 %s", s.Operator, typeName(value))
			}
			if _, exists := sc.names[s.Name]; exists {
				return failAt("nir.duplicate-name", s.Pos, "函数 %q 里 %q 重复定义", f.Name, s.Name)
			}
			if _, exists := sc.params[s.Name]; exists {
				return failAt("nir.duplicate-name", s.Pos, "函数 %q 里 %q 与参数重复", f.Name, s.Name)
			}
			sc.names[s.Name] = TypeBool
		case OpSelect:
			cond, err := c.exprType(s.Cond, sc)
			if err != nil {
				return err
			}
			if cond != TypeBool {
				return failAt("nir.condition-type", s.Pos, "select 的条件必须是 bool，实际为 %s", typeName(cond))
			}
			thenScope := sc.child()
			if err := c.stmts(s.Then, thenScope, f); err != nil {
				return err
			}
			thenType, err := c.exprType(s.ThenValue, thenScope)
			if err != nil {
				return err
			}
			elseScope := sc.child()
			if err := c.stmts(s.Else, elseScope, f); err != nil {
				return err
			}
			elseType, err := c.exprType(s.ElseValue, elseScope)
			if err != nil {
				return err
			}
			if thenType != elseType {
				return failAt("nir.result-type", s.Pos, "select 的两条分支类型不同：%s 与 %s", typeName(thenType), typeName(elseType))
			}
			if thenType != s.Type {
				return failAt("nir.result-type", s.Pos, "select 声明结果 %s，两条分支是 %s", typeName(s.Type), typeName(thenType))
			}
			if !c.valueType(thenType) {
				return failAt("nir.result-type", s.Pos, "select 的结果不能是 %s", typeName(thenType))
			}
			if _, exists := sc.names[s.Name]; exists {
				return failAt("nir.duplicate-name", s.Pos, "函数 %q 里 %q 重复定义", f.Name, s.Name)
			}
			if _, exists := sc.params[s.Name]; exists {
				return failAt("nir.duplicate-name", s.Pos, "函数 %q 里 %q 与参数重复", f.Name, s.Name)
			}
			sc.names[s.Name] = thenType
		}
	}
	return nil
}

// valueType 报告类型 ID 是否是当前可执行的局部值类型：标量、对象引用、数组
// 或元组。数组和元组在 bridge 里分别映射为切片和指针，但 NIR 只记录类型 ID。
func (c *checker) valueType(id int) bool {
	switch id {
	case TypeNumber, TypeBool, TypeString:
		return true
	}
	def, ok := c.types[id]
	if !ok {
		return false
	}
	switch def.Kind {
	case TypeKindObject, TypeKindArray, TypeKindList, TypeKindMap, TypeKindSet, TypeKindStringBuilder, TypeKindBytes, TypeKindError, TypeKindPromise, TypeKindTuple, TypeKindUnion, TypeKindFunction, TypeKindConstructor:
		return true
	}
	return false
}

// containsType 报告类型 ID 是否在成员列表里。
func containsType(members []int, id int) bool {
	for _, member := range members {
		if member == id {
			return true
		}
	}
	return false
}

// bindAggregate 为一个新绑定检查重名并登记结果类型。array、tuple 与 index 都
// 把结果写进局部值，规则和 let 一致。
func (c *checker) bindAggregate(s *Stmt, sc *scope, f *Function) error {
	if _, exists := sc.names[s.Name]; exists {
		return failAt("nir.duplicate-name", s.Pos, "函数 %q 里 %q 重复定义", f.Name, s.Name)
	}
	if _, exists := sc.params[s.Name]; exists {
		return failAt("nir.duplicate-name", s.Pos, "函数 %q 里 %q 与参数重复", f.Name, s.Name)
	}
	sc.names[s.Name] = s.Type
	return nil
}

// literalIndex 取出元组索引要求的非负整数数字字面量。
func literalIndex(e *Expr) (int, bool) {
	if e == nil || e.Op != OpNumber || e.Bits == "" {
		return 0, false
	}
	v, err := Float64(e.Bits)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < 0 || v > 1<<31-1 {
		return 0, false
	}
	return int(v), true
}

// scope 是语句块内的可见名字。params 只在函数根作用域非空；names 是当前块
// 的局部值。子块可以遮蔽父块，但同名声明不能出现在同一个块里。
type scope struct {
	parent  *scope
	params  map[string]int
	names   map[string]int
	mutable map[string]bool
}

func (s *scope) child() *scope {
	return &scope{parent: s, names: make(map[string]int), mutable: make(map[string]bool)}
}

func (s *scope) lookupLocal(name string) (int, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if t, ok := cur.names[name]; ok {
			return t, true
		}
	}
	return 0, false
}

func (s *scope) lookupParam(name string) (int, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.params == nil {
			continue
		}
		if t, ok := cur.params[name]; ok {
			return t, true
		}
	}
	return 0, false
}

func (s *scope) lookupMutable(name string) bool {
	for cur := s; cur != nil; cur = cur.parent {
		if _, ok := cur.names[name]; ok {
			return cur.mutable[name]
		}
	}
	return false
}

// exprType 推导表达式类型。返回 TypeNumber、TypeBool 或 TypeVoid（void 调用）。
func (c *checker) exprType(e *Expr, sc *scope) (int, error) {
	if e == nil {
		return 0, badf("nir.missing", "表达式为空")
	}
	switch e.Op {
	case OpNumber:
		return TypeNumber, nil
	case OpBool:
		if _, ok := e.BoolValue(); !ok {
			return 0, badf("nir.missing", "bool 缺少布尔 value")
		}
		return TypeBool, nil
	case OpString:
		if _, ok := e.StringValue(); !ok {
			return 0, badf("nir.missing", "string 缺少字符串 value")
		}
		return TypeString, nil
	case OpNull:
		return TypeNull, nil
	case OpUndefined:
		return TypeUndefined, nil
	case OpParam:
		t, ok := sc.lookupParam(e.Name)
		if !ok {
			return 0, failAt("nir.unknown-param", e.Pos, "引用了不存在的参数 %q", e.Name)
		}
		return t, nil
	case OpLocal:
		t, ok := sc.lookupLocal(e.Name)
		if !ok {
			return 0, failAt("nir.unknown-local", e.Pos, "引用了尚未定义的局部值 %q", e.Name)
		}
		return t, nil
	case OpGlobal:
		g, ok := c.globals[e.Name]
		if !ok {
			return 0, failAt("nir.unknown-global", e.Pos, "引用了未声明的全局槽位 %q", e.Name)
		}
		return g.Type, nil
	case OpNot:
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "not 缺少操作数")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		if got != TypeBool {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "not 的操作数必须是 bool，实际为 %s", typeName(got))
		}
		return TypeBool, nil
	case OpUnary:
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "unary 缺少操作数")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		if got != TypeNumber {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "一元运算符 %q 的操作数必须是 number，实际为 %s", e.Operator, typeName(got))
		}
		return TypeNumber, nil
	case OpNewError:
		if e.Type == 0 || e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "newError 缺少 type 或 operand")
		}
		if e.Name != "" && !IsBuiltinErrorName(e.Name) {
			return 0, failAt("nir.bad-op", e.Pos, "newError.name %q 不是受支持的内置错误名", e.Name)
		}
		if !isErrorType(c.types, e.Type) {
			return 0, failAt("nir.type-kind", e.Pos, "newError 的 type 必须是 error 类型，实际为 %s", typeName(e.Type))
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		if got != TypeString {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "newError 的 message 必须是 string，实际为 %s", typeName(got))
		}
		return e.Type, nil
	case OpErrorClassID:
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "errorClassId 缺少 operand")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		if !isErrorType(c.types, got) {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "errorClassId 的 operand 必须是 error 类型，实际为 %s", typeName(got))
		}
		return TypeNumber, nil
	case OpAwait:
		if e.Operand == nil || e.Type == 0 {
			return 0, failAt("nir.missing", e.Pos, "await 缺少 operand 或 type")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		pDef, ok := c.types[got]
		if !ok || pDef.Kind != TypeKindPromise {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "await 的操作数必须是 promise 类型，实际为 %s", typeName(got))
		}
		if e.Type != pDef.Element {
			return 0, failAt("nir.result-type", e.Pos, "await 的结果类型声明为 %s，实际 promise 元素为 %s", typeName(e.Type), typeName(pDef.Element))
		}
		return pDef.Element, nil
	case OpPromiseResolve:
		pDef, ok := c.types[e.Type]
		if !ok || pDef.Kind != TypeKindPromise {
			return 0, failAt("nir.type-kind", e.Pos, "promiseResolve 的 type 必须是 promise 类型，实际为 %s", typeName(e.Type))
		}
		if pDef.Element == TypeVoid {
			if e.Operand != nil {
				return 0, failAt("nir.operand-type", e.Operand.Pos, "Promise<void> 的 promiseResolve 不能带 operand")
			}
			return e.Type, nil
		}
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "promiseResolve 缺少 operand")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		if got != pDef.Element {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "promiseResolve 需要 %s，实际为 %s", typeName(pDef.Element), typeName(got))
		}
		return e.Type, nil
	case OpPromiseReject:
		pDef, ok := c.types[e.Type]
		if !ok || pDef.Kind != TypeKindPromise {
			return 0, failAt("nir.type-kind", e.Pos, "promiseReject 的 type 必须是 promise 类型，实际为 %s", typeName(e.Type))
		}
		_ = pDef
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "promiseReject 缺少 operand")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		if !isErrorType(c.types, got) {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "promiseReject 的操作数必须是 error 类型，实际为 %s", typeName(got))
		}
		return e.Type, nil
	case OpPromiseAll:
		pDef, ok := c.types[e.Type]
		if !ok || pDef.Kind != TypeKindPromise {
			return 0, failAt("nir.type-kind", e.Pos, "promiseAll 的 type 必须是 promise 类型，实际为 %s", typeName(e.Type))
		}
		resArr, ok := c.types[pDef.Element]
		if !ok || resArr.Kind != TypeKindArray {
			return 0, failAt("nir.type-kind", e.Pos, "promiseAll 的结果 promise 元素必须是 array 类型，实际为 %s", typeName(pDef.Element))
		}
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "promiseAll 缺少 operand")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		inArr, ok := c.types[got]
		if !ok || inArr.Kind != TypeKindArray {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "promiseAll 的操作数必须是 array 类型，实际为 %s", typeName(got))
		}
		inProm, ok := c.types[inArr.Element]
		if !ok || inProm.Kind != TypeKindPromise || inProm.Element != resArr.Element {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "promiseAll 的元素类型与结果不匹配")
		}
		return e.Type, nil
	case OpPromiseRace:
		pDef, ok := c.types[e.Type]
		if !ok || pDef.Kind != TypeKindPromise {
			return 0, failAt("nir.type-kind", e.Pos, "promiseRace 的 type 必须是 promise 类型，实际为 %s", typeName(e.Type))
		}
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "promiseRace 缺少 operand")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		inArr, ok := c.types[got]
		if !ok || inArr.Kind != TypeKindArray {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "promiseRace 的操作数必须是 array 类型，实际为 %s", typeName(got))
		}
		inProm, ok := c.types[inArr.Element]
		if !ok || inProm.Kind != TypeKindPromise || inProm.Element != pDef.Element {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "promiseRace 的元素类型与结果不匹配")
		}
		return e.Type, nil
	case OpPromiseAllSettled:
		pDef, ok := c.types[e.Type]
		if !ok || pDef.Kind != TypeKindPromise {
			return 0, failAt("nir.type-kind", e.Pos, "promiseAllSettled 的 type 必须是 promise 类型，实际为 %s", typeName(e.Type))
		}
		resArr, ok := c.types[pDef.Element]
		if !ok || resArr.Kind != TypeKindArray {
			return 0, failAt("nir.type-kind", e.Pos, "promiseAllSettled 的结果 promise 元素必须是 array 类型，实际为 %s", typeName(pDef.Element))
		}
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "promiseAllSettled 缺少 operand")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		inArr, ok := c.types[got]
		if !ok || inArr.Kind != TypeKindArray {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "promiseAllSettled 的操作数必须是 array 类型，实际为 %s", typeName(got))
		}
		inProm, ok := c.types[inArr.Element]
		if !ok || inProm.Kind != TypeKindPromise {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "promiseAllSettled 的数组元素必须是 promise 类型")
		}
		return e.Type, nil
	case OpCall:
		target, ok := c.funcs[e.Function]
		if !ok {
			return 0, failAt("nir.unknown-function", e.Pos, "调用了不存在的函数 %q", e.Function)
		}
		if len(e.Args) != len(target.Params) {
			return 0, failAt("nir.arg-count", e.Pos,
				"调用 %q 需要 %d 个实参，实际 %d 个", e.Function, len(target.Params), len(e.Args))
		}
		for i := range e.Args {
			got, err := c.exprType(&e.Args[i], sc)
			if err != nil {
				return 0, err
			}
			if want := target.Params[i].Type; got != want {
				return 0, failAt("nir.arg-type", argPos(&e.Args[i], e.Pos),
					"调用 %q 的第 %d 个实参需要 %s，实际为 %s", e.Function, i+1, typeName(want), typeName(got))
			}
		}
		return target.Result, nil
	case OpFunc:
		if e.Function == "" || e.Type == 0 {
			return 0, failAt("nir.missing", e.Pos, "func 缺少 function 或 type")
		}
		def, ok := c.types[e.Type]
		if !ok || def.Kind != TypeKindFunction {
			return 0, failAt("nir.type-kind", e.Pos, "func 的 type 不是 function 类型：%s", typeName(e.Type))
		}
		target, ok := c.funcs[e.Function]
		if !ok {
			return 0, failAt("nir.unknown-function", e.Pos, "func 引用了不存在的函数 %q", e.Function)
		}
		if len(def.Params) != len(target.Params) || def.Result != target.Result {
			return 0, failAt("nir.function-signature", e.Pos, "函数 %q 的签名与 func 的类型不一致", e.Function)
		}
		for i := range def.Params {
			if def.Params[i] != target.Params[i].Type {
				return 0, failAt("nir.function-signature", e.Pos,
					"函数 %q 的第 %d 个参数与 func 的类型不一致", e.Function, i+1)
			}
		}
		return e.Type, nil
	case OpInvoke:
		if e.Callee == nil || e.Type == 0 {
			return 0, failAt("nir.missing", e.Pos, "invoke 缺少 callee 或 type")
		}
		callee, err := c.exprType(e.Callee, sc)
		if err != nil {
			return 0, err
		}
		def, ok := c.types[callee]
		if !ok || def.Kind != TypeKindFunction {
			return 0, failAt("nir.type-kind", e.Pos, "invoke 的被调用者不是 function 类型：%s", typeName(callee))
		}
		if len(e.Args) != len(def.Params) {
			return 0, failAt("nir.arg-count", e.Pos, "间接调用需要 %d 个实参，实际 %d 个", len(def.Params), len(e.Args))
		}
		for i := range e.Args {
			got, err := c.exprType(&e.Args[i], sc)
			if err != nil {
				return 0, err
			}
			if want := def.Params[i]; got != want {
				return 0, failAt("nir.arg-type", argPos(&e.Args[i], e.Pos),
					"间接调用的第 %d 个实参需要 %s，实际为 %s", i+1, typeName(want), typeName(got))
			}
		}
		if e.Type != def.Result {
			return 0, failAt("nir.result-type", e.Pos, "invoke 的结果类型是 %s，函数类型返回 %s", typeName(e.Type), typeName(def.Result))
		}
		return e.Type, nil
	case OpConstruct:
		if e.Callee == nil || e.Type == 0 {
			return 0, failAt("nir.missing", e.Pos, "construct 缺少 callee 或 type")
		}
		callee, err := c.exprType(e.Callee, sc)
		if err != nil {
			return 0, err
		}
		def, ok := c.types[callee]
		if !ok || def.Kind != TypeKindConstructor {
			return 0, failAt("nir.type-kind", e.Pos, "construct 的被构造者不是 constructor 类型：%s", typeName(callee))
		}
		if e.Signature < 0 || e.Signature >= len(def.Signatures) {
			return 0, failAt("nir.bad-op", e.Pos, "construct 的签名索引 %d 越界；共有 %d 组构造签名", e.Signature, len(def.Signatures))
		}
		sig := &def.Signatures[e.Signature]
		if sig.Abstract {
			return 0, failAt("nir.abstract-construct", e.Pos, "不能通过 construct 实例化抽象构造签名（signature=%d）", e.Signature)
		}
		minReq := 0
		hasRest := false
		for _, p := range sig.Params {
			if p.Rest {
				hasRest = true
			} else if !p.Optional && !p.HasDefault {
				minReq++
			}
		}
		if len(e.Args) < minReq || (!hasRest && len(e.Args) > len(sig.Params)) {
			return 0, failAt("nir.arg-count", e.Pos, "construct 签名 %d 期望至少 %d 个实参，实际收到 %d 个", e.Signature, minReq, len(e.Args))
		}
		for i := range e.Args {
			got, err := c.exprType(&e.Args[i], sc)
			if err != nil {
				return 0, err
			}
			var p ConstructorParam
			if hasRest && i >= len(sig.Params)-1 {
				p = sig.Params[len(sig.Params)-1]
				arrDef := c.types[p.Type]
				// 允许传入单个 rest 数组或逐个展开的 rest 元素
				if i == len(sig.Params)-1 && len(e.Args) == len(sig.Params) && got == p.Type {
					continue
				}
				if arrDef == nil || got != arrDef.Element {
					return 0, failAt("nir.arg-type", argPos(&e.Args[i], e.Pos),
						"construct 的第 %d 个剩余实参需要 %s，实际为 %s", i+1, typeName(arrDef.Element), typeName(got))
				}
				continue
			}
			p = sig.Params[i]
			if got == p.Type {
				continue
			}
			if (p.Optional || p.HasDefault) && got == TypeUndefined {
				continue
			}
			return 0, failAt("nir.arg-type", argPos(&e.Args[i], e.Pos),
				"construct 的第 %d 个实参需要 %s，实际为 %s", i+1, typeName(p.Type), typeName(got))
		}
		if e.Type != sig.Result {
			return 0, failAt("nir.result-type", e.Pos, "construct 的结果类型是 %s，构造签名返回 %s", typeName(e.Type), typeName(sig.Result))
		}
		return e.Type, nil
	case OpInstanceOf:
		if e.Left == nil || e.Right == nil {
			return 0, failAt("nir.missing", e.Pos, "instanceof 缺少 left 或 right")
		}
		left, err := c.exprType(e.Left, sc)
		if err != nil {
			return 0, err
		}
		if !isObjectType(c.types, left) && !isErrorType(c.types, left) {
			return 0, failAt("nir.operand-type", e.Left.Pos, "instanceof 的左操作数必须是 object 或 error 类型，实际为 %s", typeName(left))
		}
		right, err := c.exprType(e.Right, sc)
		if err != nil {
			return 0, err
		}
		if !isConstructorType(c.types, right) {
			return 0, failAt("nir.operand-type", e.Right.Pos, "instanceof 的右操作数必须是 constructor 类型，实际为 %s", typeName(right))
		}
		return TypeBool, nil
	case OpNative:
		if e.Function == "" || e.Type == 0 {
			return 0, failAt("nir.missing", e.Pos, "native 缺少 function 或 type")
		}
		binding, ok := natives.Lookup(e.Function)
		if !ok {
			return 0, failAt("nir.unknown-native", e.Pos, "未知的原生绑定 %q", e.Function)
		}
		if len(e.TypeArgs) != len(binding.TypeParams) {
			return 0, failAt("nir.arg-count", e.Pos, "原生调用 %q 需要 %d 个类型实参，实际 %d 个", e.Function, len(binding.TypeParams), len(e.TypeArgs))
		}
		for i, ta := range e.TypeArgs {
			if ta == TypeVoid {
				if natives.AllowsVoidTypeArg(e.Function) {
					continue
				}
				return 0, failAt("nir.type-void", e.Pos, "原生调用 %q 的第 %d 个类型实参不能是 void", e.Function, i+1)
			}
			if !c.valueType(ta) {
				return 0, failAt("nir.type-ref", e.Pos, "原生调用 %q 的第 %d 个类型实参 %s 不是值类型", e.Function, i+1, typeName(ta))
			}
		}
		paramPats, err := binding.ParamPatterns()
		if err != nil {
			return 0, failAt("nir.unknown-native", e.Pos, "%v", err)
		}
		resultPat, err := binding.ResultPattern()
		if err != nil {
			return 0, failAt("nir.unknown-native", e.Pos, "%v", err)
		}
		if len(e.Args) != len(paramPats) {
			return 0, failAt("nir.arg-count", e.Pos, "原生调用 %q 需要 %d 个实参，实际 %d 个", e.Function, len(paramPats), len(e.Args))
		}
		for i := range e.Args {
			got, err := c.exprType(&e.Args[i], sc)
			if err != nil {
				return 0, err
			}
			if !MatchNativePattern(c.types, got, paramPats[i], e.TypeArgs, binding.TypeParams) {
				return 0, failAt("nir.arg-type", argPos(&e.Args[i], e.Pos),
					"原生调用 %q 的第 %d 个实参需要 %s，实际为 %s", e.Function, i+1, describeNativePattern(paramPats[i], e.TypeArgs, binding.TypeParams), typeName(got))
			}
		}
		if !MatchNativePattern(c.types, e.Type, resultPat, e.TypeArgs, binding.TypeParams) {
			return 0, failAt("nir.result-type", e.Pos, "原生调用 %q 的结果类型声明为 %s，实际返回 %s", e.Function, typeName(e.Type), describeNativePattern(resultPat, e.TypeArgs, binding.TypeParams))
		}
		return e.Type, nil
	case OpField:
		if e.Name == "" || e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "field 缺少 name 或 operand")
		}
		base, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		if isErrorType(c.types, base) {
			switch e.Name {
			case "name", "message", "stack":
				return TypeString, nil
			default:
				return 0, failAt("nir.unknown-field", e.Pos, "error 类型没有属性 %q", e.Name)
			}
		}
		fieldOwner := base
		if cdef, ok := c.types[base]; ok && cdef.Kind == TypeKindConstructor && cdef.Statics != 0 {
			fieldOwner = cdef.Statics
		}
		prop, ok := c.objectProperty(fieldOwner, e.Name)
		if !ok {
			return 0, failAt("nir.unknown-field", e.Pos, "类型 %s 没有属性 %q", typeName(base), e.Name)
		}
		return prop.Type, nil
	case OpIs:
		if e.Type == 0 || e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "is 缺少 type 或 operand")
		}
		base, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		def, ok := c.types[base]
		if !ok || def.Kind != TypeKindUnion {
			return 0, failAt("nir.type-kind", e.Pos, "is 的 operand 不是 union 类型：%s", typeName(base))
		}
		if !containsType(def.Members, e.Type) {
			return 0, failAt("nir.union-member", e.Pos, "is 的目标类型 %s 不是 union %s 的成员", typeName(e.Type), typeName(base))
		}
		return TypeBool, nil
	case OpConcat:
		if e.Left == nil || e.Right == nil {
			return 0, failAt("nir.missing", e.Pos, "concat 缺少左或右操作数")
		}
		for _, side := range []*Expr{e.Left, e.Right} {
			got, err := c.exprType(side, sc)
			if err != nil {
				return 0, err
			}
			if got != TypeString {
				return 0, failAt("nir.operand-type", side.Pos, "concat 的操作数必须是 string，实际为 %s", typeName(got))
			}
		}
		return TypeString, nil
	case OpStrlen:
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "strlen 缺少操作数")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		if got != TypeString {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "strlen 的操作数必须是 string，实际为 %s", typeName(got))
		}
		return TypeNumber, nil
	case OpToString:
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "toString 缺少操作数")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		if got != TypeNumber {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "toString 的操作数必须是 number，实际为 %s", typeName(got))
		}
		return TypeString, nil
	case OpLen:
		if e.Operand == nil {
			return 0, failAt("nir.missing", e.Pos, "len 缺少操作数")
		}
		got, err := c.exprType(e.Operand, sc)
		if err != nil {
			return 0, err
		}
		def, ok := c.types[got]
		if !ok || def.Kind != TypeKindArray {
			return 0, failAt("nir.operand-type", e.Operand.Pos, "len 的操作数必须是 array，实际为 %s", typeName(got))
		}
		return TypeNumber, nil
	case OpBinary:
		for _, side := range []struct {
			name string
			expr *Expr
		}{{"左", e.Left}, {"右", e.Right}} {
			if side.expr == nil {
				return 0, failAt("nir.missing", e.Pos, "binary 缺少%s操作数", side.name)
			}
			got, err := c.exprType(side.expr, sc)
			if err != nil {
				return 0, err
			}
			if got != TypeNumber {
				return 0, failAt("nir.operand-type", side.expr.Pos,
					"运算符 %q 的%s操作数必须是 number，实际为 %s", e.Operator, side.name, typeName(got))
			}
		}
		return TypeNumber, nil
	case OpCompare:
		if e.Left == nil || e.Right == nil {
			return 0, failAt("nir.missing", e.Pos, "compare 缺少左或右操作数")
		}
		left, err := c.exprType(e.Left, sc)
		if err != nil {
			return 0, err
		}
		right, err := c.exprType(e.Right, sc)
		if err != nil {
			return 0, err
		}
		if IsOrderingOperator(e.Operator) {
			if left != TypeNumber || right != TypeNumber {
				return 0, failAt("nir.operand-type", e.Pos,
					"有序比较 %q 需要两个 number，实际为 %s 与 %s", e.Operator, typeName(left), typeName(right))
			}
			return TypeBool, nil
		}
		if left != right {
			return 0, failAt("nir.operand-type", e.Pos,
				"严格相等 %q 需要两侧同类型，实际为 %s 与 %s", e.Operator, typeName(left), typeName(right))
		}
		if left != TypeNumber && left != TypeBool && left != TypeString && !isObjectType(c.types, left) && !isListType(c.types, left) && !isMapType(c.types, left) && !isSetType(c.types, left) && !isStringBuilderType(c.types, left) && !isBytesType(c.types, left) && !isErrorType(c.types, left) && !isPromiseType(c.types, left) && !isConstructorType(c.types, left) {
			return 0, failAt("nir.operand-type", e.Pos,
				"严格相等 %q 只接受标量、对象引用、集合引用或构造器引用，实际为 %s", e.Operator, typeName(left))
		}
		return TypeBool, nil
	default:
		return 0, failAt("nir.bad-op", e.Pos, "未知表达式 op %q", e.Op)
	}
}

// argPos 优先用实参自己的位置，没有就退回调用节点的位置。
func argPos(arg *Expr, fallback *Pos) *Pos {
	if arg.Pos != nil {
		return arg.Pos
	}
	return fallback
}

func failAt(code string, pos *Pos, format string, args ...any) *diagnostic.Diagnostic {
	d := badf(code, format, args...)
	if pos != nil {
		d = d.At(pos.File, pos.Line, pos.Column)
	}
	return d
}

func describePos(pos *Pos) string {
	if pos == nil {
		return "未记录位置"
	}
	return fmt.Sprintf("%s:%d:%d", pos.File, pos.Line, pos.Column)
}
