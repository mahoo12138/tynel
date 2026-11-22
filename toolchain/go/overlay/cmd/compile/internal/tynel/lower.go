//go:build tynelgc

package tynel

import (
	"fmt"
	"math"
	"strings"
)

// localScope 是 NIR 语句块在后端里的名字表。NIR 允许子块遮蔽父块，
// 所以查找要沿父链走；Go 的局部变量名不能重复，重名时由 builder 改名。
type localScope struct {
	parent *localScope
	names  map[string]*irName
}

func (s *localScope) child() *localScope {
	return &localScope{parent: s, names: make(map[string]*irName)}
}

func (s *localScope) lookup(name string) (*irName, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if n, ok := cur.names[name]; ok {
			return n, true
		}
	}
	return nil, false
}

func (s *localScope) define(name string, n *irName) {
	s.names[name] = n
}

// bodyBuilder 把一次函数体的构造状态集中在一起：函数、被调函数表、支持函数、
// 参数表和已经用掉的 Go 局部变量名。
type bodyBuilder struct {
	fn          *irFunc
	funcs       map[string]*irFunc
	support     *supportSymbols
	pos         irPos
	params      map[string]*irName
	used        map[string]bool
	discarded   int
	shadow      int
	jumpTargets map[int]bool // 被 break / continue 指向的循环 id
}

func buildBody(fn *irFunc, f function, funcs map[string]*irFunc, support *supportSymbols, pos irPos) error {
	b := &bodyBuilder{
		fn:          fn,
		funcs:       funcs,
		support:     support,
		pos:         pos,
		params:      make(map[string]*irName, len(f.Params)),
		used:        make(map[string]bool),
		jumpTargets: make(map[int]bool),
	}
	collectJumpTargets(f.Body, b.jumpTargets)
	root := &localScope{names: make(map[string]*irName)}
	for i, p := range f.Params {
		if i >= len(fn.Dcl) {
			return fmt.Errorf("函数 %q 的参数数量与声明不符", f.Name)
		}
		b.params[p.Name] = fn.Dcl[i]
		b.used[p.Name] = true
	}
	body, err := b.stmts(f.Body, root)
	if err != nil {
		return err
	}
	// 编译器把「没有函数体」当成外部声明：gc.compile 里 len(fn.Body)==0 时只
	// 生成声明、不生成代码。void 函数正常结束等价于一条空 return，补上它，
	// 空入口才会成为可执行函数。
	if len(body) == 0 {
		if f.Result != typeVoid {
			return fmt.Errorf("函数 %q 返回类型 id %d，但函数体为空", f.Name, f.Result)
		}
		body = append(body, irNewReturn(pos, nil))
	}
	fn.Body = body
	return nil
}

func (b *bodyBuilder) stmts(stmts []stmt, sc *localScope) ([]irNode, error) {
	body := make([]irNode, 0, len(stmts))
	for _, s := range stmts {
		n, err := b.stmt(s, sc)
		if err != nil {
			return nil, err
		}
		if n != nil {
			body = append(body, n)
		}
		// return 之后的语句不可达。Go 编译器不接受不可达语句，NIR 保留它们
		// 是为了让验证器照样检查类型；生成阶段在这里停住。
		if stmtReturns(s) {
			break
		}
	}
	return body, nil
}

// loopLabel 返回循环 id 对应的 Go 标签符号。循环 id 在同一函数内唯一，
// 标签因此不会重名。
func (b *bodyBuilder) loopLabel(id int) *irSym {
	return irLookupLabelSym(fmt.Sprintf("_tynel_loop%d", id))
}

func (b *bodyBuilder) stmt(s stmt, sc *localScope) (irNode, error) {
	switch s.Op {
	case "return":
		if s.Value == nil {
			return irNewReturn(b.pos, nil), nil
		}
		v, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		return irNewReturn(b.pos, []irNode{v}), nil
	case "let":
		if s.Value == nil {
			return nil, fmt.Errorf("let %q 缺少值", s.Name)
		}
		if _, exists := sc.names[s.Name]; exists {
			return nil, fmt.Errorf("局部值 %q 重复定义", s.Name)
		}
		v, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		// 局部值就是一个 Go 自动变量：声明在函数里，赋值一次，之后按名字读。
		// 类型跟着值走，bool 局部值不会被塞进 float64 槽位。
		typ, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, err
		}
		local := b.newLocal(s.Name, typ)
		sc.define(s.Name, local)
		return irNewAssign(b.pos, local, v), nil
	case "object":
		if s.Name == "" {
			return nil, fmt.Errorf("object 缺少 name")
		}
		info, err := b.support.object(s.Type)
		if err != nil {
			return nil, err
		}
		local := b.newLocal(s.Name, info.ptrType)
		sc.define(s.Name, local)
		alloc := irNewAlloc(b.pos, info.structType)
		body := []irNode{irNewAssign(b.pos, local, alloc)}
		for _, field := range s.Fields {
			sym, ok := info.fields[field.Name]
			if !ok {
				return nil, fmt.Errorf("对象类型 id %d 没有字段 %q", s.Type, field.Name)
			}
			value, err := b.expr(&field.Value, sc)
			if err != nil {
				return nil, err
			}
			selector := irNewSelector(b.pos, local, sym)
			body = append(body, irNewAssign(b.pos, selector, value))
		}
		return irNewBlock(b.pos, body), nil
	case "array", "tuple":
		if s.Name == "" {
			return nil, fmt.Errorf("%s 缺少 name", s.Op)
		}
		def, ok := b.support.defs[int(s.Type)]
		if !ok || def.Kind != s.Op {
			return nil, fmt.Errorf("%s 的类型 id %d 不是 %s", s.Op, s.Type, s.Op)
		}
		if s.Op == "array" {
			element, err := b.support.typeFor(def.Element)
			if err != nil {
				return nil, fmt.Errorf("数组类型 id %d：%w", s.Type, err)
			}
			sliceType := irNewSlice(element)
			items := make([]irNode, 0, len(s.Items))
			for i := range s.Items {
				value, err := b.expr(&s.Items[i], sc)
				if err != nil {
					return nil, err
				}
				items = append(items, value)
			}
			literal := irNewCompLit(b.pos, sliceType, items)
			local := b.newLocal(s.Name, sliceType)
			sc.define(s.Name, local)
			return irNewBlock(b.pos, []irNode{irNewAssign(b.pos, local, literal)}), nil
		}
		info, err := b.support.tuple(s.Type)
		if err != nil {
			return nil, err
		}
		if len(s.Items) != len(info.fields) {
			return nil, fmt.Errorf("元组类型 id %d 需要 %d 个元素，实际 %d 个", s.Type, len(info.fields), len(s.Items))
		}
		local := b.newLocal(s.Name, info.ptrType)
		sc.define(s.Name, local)
		alloc := irNewAlloc(b.pos, info.structType)
		body := []irNode{irNewAssign(b.pos, local, alloc)}
		for i := range s.Items {
			value, err := b.expr(&s.Items[i], sc)
			if err != nil {
				return nil, err
			}
			selector := irNewSelector(b.pos, local, info.fields[i])
			body = append(body, irNewAssign(b.pos, selector, value))
		}
		return irNewBlock(b.pos, body), nil
	case "index":
		if s.Name == "" || s.Value == nil || s.Index == nil {
			return nil, fmt.Errorf("index 缺少 name、value 或 index")
		}
		baseType, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, err
		}
		resultType, err := b.support.typeFor(s.Type)
		if err != nil {
			return nil, fmt.Errorf("index 的结果类型：%w", err)
		}
		if irIsSliceType(baseType) {
			if baseType.Elem() != resultType {
				return nil, fmt.Errorf("index 的结果类型 %v 与数组元素 %v 不同", resultType, baseType.Elem())
			}
			return b.arrayIndex(s, sc, baseType)
		}
		info, ok := b.support.tupleByPtr[baseType]
		if !ok {
			return nil, fmt.Errorf("index 的对象既不是数组也不是元组")
		}
		slot, ok := bridgeIndex(s.Index)
		if !ok {
			return nil, fmt.Errorf("元组索引必须是编译期整数")
		}
		if slot >= len(info.fields) {
			return nil, fmt.Errorf("元组索引 %d 越界；长度是 %d", slot, len(info.fields))
		}
		if info.fieldTypes[slot] != resultType {
			return nil, fmt.Errorf("元组第 %d 个元素类型 %v 与 index 结果 %v 不同", slot, info.fieldTypes[slot], resultType)
		}
		base, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		local := b.newLocal(s.Name, resultType)
		sc.define(s.Name, local)
		selector := irNewSelector(b.pos, base, info.fields[slot])
		return irNewBlock(b.pos, []irNode{irNewAssign(b.pos, local, selector)}), nil
	case "wrap":
		if s.Name == "" || s.Value == nil {
			return nil, fmt.Errorf("wrap 缺少 name 或 value")
		}
		info, err := b.support.union(s.Type)
		if err != nil {
			return nil, err
		}
		member := typeID(0)
		var payload irNode
		switch s.Value.Op {
		case "null":
			member = typeNull
		case "undefined":
			member = typeUndefined
		default:
			valueType, err := b.exprType(s.Value, sc)
			if err != nil {
				return nil, err
			}
			for _, candidate := range info.members {
				if info.payloadType[candidate] == valueType {
					member = candidate
					break
				}
			}
			if member == 0 {
				return nil, fmt.Errorf("wrap 的值类型 %v 不是联合 %d 的成员", valueType, s.Type)
			}
			payload, err = b.expr(s.Value, sc)
			if err != nil {
				return nil, err
			}
		}
		tag, ok := info.tags[member]
		if !ok {
			return nil, fmt.Errorf("wrap 的成员类型 %d 不在联合 %d 里", member, s.Type)
		}
		local := b.newLocal(s.Name, info.ptrType)
		sc.define(s.Name, local)
		alloc := irNewAlloc(b.pos, info.structType)
		body := []irNode{irNewAssign(b.pos, local, alloc)}
		body = append(body, irNewAssign(b.pos,
			irNewSelector(b.pos, local, info.tagField),
			irLitInt32(b.pos, tag),
		))
		if payload != nil {
			sym, ok := info.payloadField[member]
			if !ok {
				return nil, fmt.Errorf("联合 %d 的成员 %d 没有 payload 字段", s.Type, member)
			}
			body = append(body, irNewAssign(b.pos,
				irNewSelector(b.pos, local, sym), payload))
		}
		return irNewBlock(b.pos, body), nil
	case "unwrap":
		if s.Name == "" || s.Value == nil {
			return nil, fmt.Errorf("unwrap 缺少 name 或 value")
		}
		baseType, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, err
		}
		info, ok := b.support.unionByPtr[baseType]
		if !ok {
			return nil, fmt.Errorf("unwrap 的 value 不是联合类型")
		}
		member := typeID(s.Type)
		expected, ok := info.tags[member]
		if !ok {
			return nil, fmt.Errorf("unwrap 的目标类型 %d 不在联合 %d 里", member, info.id)
		}
		sym, ok := info.payloadField[member]
		if !ok {
			return nil, fmt.Errorf("unwrap 的目标类型 %d 没有 payload 字段", member)
		}
		fieldType := info.payloadType[member]
		base, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		unionLocal := b.newLocal("_tmp_union", info.ptrType)
		tagLocal := b.newLocal("_tmp_union_tag", irTypeInt32())
		local := b.newLocal(s.Name, fieldType)
		sc.define(s.Name, local)
		body := []irNode{
			irNewAssign(b.pos, unionLocal, base),
			irNewAssign(b.pos, tagLocal,
				irNewSelector(b.pos, unionLocal, info.tagField)),
			irNewCall(b.pos, b.support.checkTag, []irNode{
				tagLocal, irLitInt32(b.pos, expected),
			}),
			irNewAssign(b.pos, local,
				irNewSelector(b.pos, unionLocal, sym)),
		}
		return irNewBlock(b.pos, body), nil
	case "discard":
		v, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		if b.isVoidCall(s.Value) {
			// void 调用本身就是语句形状，直接放进函数体。
			return v, nil
		}
		// 数值或布尔表达式不能裸着当语句：一个光秃秃的变量名会让编译器报
		// "unexpected stmt"。赋给一个从不读取的临时变量，求值照做，
		// 结果丢掉；死存储由 SSA 清掉。
		typ, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, err
		}
		b.discarded++
		sym := irNewLocalSym(fmt.Sprintf("_tynel_discard_%d", b.discarded))
		tmp := irNewLocal(b.fn, b.pos, sym, typ)
		return irNewAssign(b.pos, tmp, v), nil
	case "print":
		v, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		// print 不生成 Go 源码，而是调用固定支持函数；number 与 bool 各有
		// 一个目标，选择依据是值的类型，不是运行时的判断。
		typ, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, err
		}
		target := b.support.printFloat
		switch typ {
		case irTypeFloat64():
		case irTypeBool():
			target = b.support.printBool
		case b.support.stringType:
			target = b.support.printString
		default:
			return nil, fmt.Errorf("print 不支持类型 %v", typ)
		}
		return irNewCall(b.pos, target, []irNode{v}), nil
	case "if":
		if s.Cond == nil {
			return nil, fmt.Errorf("if 缺少条件")
		}
		cond, err := b.expr(s.Cond, sc)
		if err != nil {
			return nil, err
		}
		then, err := b.stmts(s.Then, sc.child())
		if err != nil {
			return nil, err
		}
		var els []irNode
		if len(s.Else) > 0 {
			els, err = b.stmts(s.Else, sc.child())
			if err != nil {
				return nil, err
			}
		}
		return irNewIf(b.pos, cond, then, els), nil
	case "short":
		if s.Name == "" || s.Left == nil || s.Value == nil {
			return nil, fmt.Errorf("short 缺少 name、left 或 value")
		}
		if s.Operator != "&&" && s.Operator != "||" {
			return nil, fmt.Errorf("short 的运算符 %q 不支持", s.Operator)
		}
		left, err := b.expr(s.Left, sc)
		if err != nil {
			return nil, err
		}
		// 结果先落在 bool 局部值里；右侧的准备工作与右值只在需要时执行，
		// 执行完再把结果写回同一个局部值。
		local := b.newLocal(s.Name, irTypeBool())
		sc.define(s.Name, local)
		rightScope := sc.child()
		right, err := b.stmts(s.Right, rightScope)
		if err != nil {
			return nil, err
		}
		value, err := b.expr(s.Value, rightScope)
		if err != nil {
			return nil, err
		}
		var cond irNode = local
		if s.Operator == "||" {
			cond = irNewNot(b.pos, local)
		}
		rightBody := append(right, irNewAssign(b.pos, local, value))
		return irNewBlock(b.pos, []irNode{
			irNewAssign(b.pos, local, left),
			irNewIf(b.pos, cond, rightBody, nil),
		}), nil
	case "select":
		if s.Name == "" || s.Cond == nil || s.ThenValue == nil || s.ElseValue == nil {
			return nil, fmt.Errorf("select 缺少 name、cond、thenValue 或 elseValue")
		}
		cond, err := b.expr(s.Cond, sc)
		if err != nil {
			return nil, err
		}
		thenScope := sc.child()
		thenPre, err := b.stmts(s.Then, thenScope)
		if err != nil {
			return nil, err
		}
		thenValue, err := b.expr(s.ThenValue, thenScope)
		if err != nil {
			return nil, err
		}
		elseScope := sc.child()
		elsePre, err := b.stmts(s.Else, elseScope)
		if err != nil {
			return nil, err
		}
		elseValue, err := b.expr(s.ElseValue, elseScope)
		if err != nil {
			return nil, err
		}
		// 表达式节点的 Go 类型要等 typecheck 才补齐，这里以 NIR 的 result
		// 声明为准；验证器已经保证两条分支与它一致。
		typ, err := goType(s.Type, b.support)
		if err != nil {
			return nil, fmt.Errorf("select 的结果类型：%w", err)
		}
		local := b.newLocal(s.Name, typ)
		sc.define(s.Name, local)
		thenBody := append(thenPre, irNewAssign(b.pos, local, thenValue))
		elseBody := append(elsePre, irNewAssign(b.pos, local, elseValue))
		return irNewBlock(b.pos, []irNode{
			irNewIf(b.pos, cond, thenBody, elseBody),
		}), nil
	case "set":
		if s.Name == "" || s.Value == nil {
			return nil, fmt.Errorf("set 缺少 name 或 value")
		}
		local, ok := sc.lookup(s.Name)
		if !ok {
			return nil, fmt.Errorf("set 的目标 %q 不在作用域里", s.Name)
		}
		value, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		return irNewAssign(b.pos, local, value), nil
	case "while":
		if s.Cond == nil {
			return nil, fmt.Errorf("while 缺少 cond")
		}
		// Go 的 for 条件不能带准备语句。条件准备放进循环体开头，每轮重新
		// 执行；条件为假时用 break 退出。这样 side effect 与 NIR 的 CondPre
		// 一致，而不是只算一次。
		condScope := sc.child()
		condPre, err := b.stmts(s.CondPre, condScope)
		if err != nil {
			return nil, err
		}
		cond, err := b.expr(s.Cond, condScope)
		if err != nil {
			return nil, err
		}
		body, err := b.stmts(s.Body, sc.child())
		if err != nil {
			return nil, err
		}
		loopBody := append(condPre, irNewIf(b.pos,
			irNewNot(b.pos, cond),
			[]irNode{irNewBreak(b.pos, nil)},
			nil,
		))
		loopBody = append(loopBody, body...)
		var label *irSym
		if b.jumpTargets[s.ID] {
			label = b.loopLabel(s.ID)
		}
		return irNewFor(b.pos, loopBody, label), nil
	case "break", "continue":
		var label *irSym
		if b.jumpTargets[s.Target] {
			label = b.loopLabel(s.Target)
		}
		if s.Op == "continue" {
			return irNewContinue(b.pos, label), nil
		}
		return irNewBreak(b.pos, label), nil
	default:
		return nil, fmt.Errorf("不支持的语句 op %q", s.Op)
	}
}

// arrayIndex 生成带运行时边界检查的数组读取。索引先由支持函数转成 int，
// 越界或非整数时以运行时数据错误退出；正常路径再用 Go 的索引表达式取值。
func (b *bodyBuilder) arrayIndex(s stmt, sc *localScope, sliceType *irType) (irNode, error) {
	base, err := b.expr(s.Value, sc)
	if err != nil {
		return nil, err
	}
	index, err := b.expr(s.Index, sc)
	if err != nil {
		return nil, err
	}
	baseLocal := b.newLocal("_tmp_index_base", sliceType)
	indexFloat := b.newLocal("_tmp_index_number", irTypeFloat64())
	indexInt := b.newLocal("_tmp_index_int", irTypeInt())
	length := b.newLocal("_tmp_index_len", irTypeInt())

	toInt := irNewCall(b.pos, b.support.indexToInt, []irNode{indexFloat})
	lenExpr := irNewLen(b.pos, baseLocal)
	zero := irLitInt(b.pos, 0)
	negative := irNewBinary(b.pos, irOpLT, indexInt, zero)
	tooLarge := irNewBinary(b.pos, irOpGE, indexInt, length)
	report := func() irNode {
		return irNewCall(b.pos, b.support.bounds, []irNode{indexInt, length})
	}
	elem := irNewIndex(b.pos, baseLocal, indexInt)

	local := b.newLocal(s.Name, sliceType.Elem())
	sc.define(s.Name, local)
	return irNewBlock(b.pos, []irNode{
		irNewAssign(b.pos, baseLocal, base),
		irNewAssign(b.pos, indexFloat, index),
		irNewAssign(b.pos, indexInt, toInt),
		irNewAssign(b.pos, length, lenExpr),
		irNewIf(b.pos, negative, []irNode{report()}, nil),
		irNewIf(b.pos, tooLarge, []irNode{report()}, nil),
		irNewAssign(b.pos, local, elem),
	}), nil
}

// newLocal 造一个 Go 自动变量。同名的局部值可能出现在不同的 NIR 块里，Go
// 的符号名不能重复，所以后出现的加后缀；NIR 里的名字仍按作用域解析。
func (b *bodyBuilder) newLocal(name string, typ *irType) *irName {
	symName := name
	for b.used[symName] {
		b.shadow++
		symName = fmt.Sprintf("%s$%d", name, b.shadow)
	}
	b.used[symName] = true
	sym := irNewLocalSym(symName)
	return irNewLocal(b.fn, b.pos, sym, typ)
}

func (b *bodyBuilder) expr(e *expr, sc *localScope) (irNode, error) {
	if e == nil {
		return nil, fmt.Errorf("表达式为空")
	}
	switch e.Op {
	case "number":
		bits, err := parseBits(e.Bits)
		if err != nil {
			return nil, err
		}
		v := math.Float64frombits(bits)
		if needsBits(v) {
			// NaN、无穷和负零没有字面量形式：go/constant 会把负零归一成
			// 正零，也没有 NaN 和无穷的表示。改成调用按位构造的支持函数。
			lit := irLitUint64(b.pos, bits)
			return irNewCall(b.pos, b.support.bits, []irNode{lit}), nil
		}
		return irLitFloat64(b.pos, v), nil
	case "bool":
		value, ok := e.BoolValue()
		if !ok {
			return nil, fmt.Errorf("bool 缺少布尔 value")
		}
		return irLitBool(b.pos, value), nil
	case "string":
		value, ok := e.StringValue()
		if !ok {
			return nil, fmt.Errorf("string 缺少字符串 value")
		}
		lit := irLitString(b.pos, value)
		return irNewCall(b.pos, b.support.fromUTF8, []irNode{lit}), nil
	case "null", "undefined":
		return nil, fmt.Errorf("%s 只能作为联合构造的成员", e.Op)
	case "concat":
		x, err := b.expr(e.Left, sc)
		if err != nil {
			return nil, err
		}
		y, err := b.expr(e.Right, sc)
		if err != nil {
			return nil, err
		}
		return irNewCall(b.pos, b.support.concat, []irNode{x, y}), nil
	case "strlen":
		x, err := b.expr(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		return irNewCall(b.pos, b.support.length, []irNode{x}), nil
	case "len":
		x, err := b.expr(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		length := irNewLen(b.pos, x)
		return irNewConv(b.pos, irTypeFloat64(), length), nil
	case "field":
		baseType, err := b.exprType(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		info, ok := b.support.byPointer[baseType]
		if !ok {
			return nil, fmt.Errorf("field 的对象不是已知对象类型")
		}
		sym, ok := info.fields[e.Name]
		if !ok {
			return nil, fmt.Errorf("对象类型 id %d 没有字段 %q", info.id, e.Name)
		}
		base, err := b.expr(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		return irNewSelector(b.pos, base, sym), nil
	case "is":
		if e.Operand == nil {
			return nil, fmt.Errorf("is 缺少操作数")
		}
		baseType, err := b.exprType(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		info, ok := b.support.unionByPtr[baseType]
		if !ok {
			return nil, fmt.Errorf("is 的操作数不是联合类型")
		}
		member := typeID(e.Type)
		expected, ok := info.tags[member]
		if !ok {
			return nil, fmt.Errorf("is 的目标类型 %d 不在联合 %d 里", member, info.id)
		}
		base, err := b.expr(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		tag := irNewSelector(b.pos, base, info.tagField)
		return irNewBinary(b.pos, irOpEQ, tag, irLitInt32(b.pos, expected)), nil
	case "not":
		if e.Operand == nil {
			return nil, fmt.Errorf("not 缺少操作数")
		}
		x, err := b.expr(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		return irNewNot(b.pos, x), nil
	case "param":
		n, ok := b.params[e.Name]
		if !ok {
			return nil, fmt.Errorf("引用不存在的参数 %q", e.Name)
		}
		return n, nil
	case "local":
		n, ok := sc.lookup(e.Name)
		if !ok {
			return nil, fmt.Errorf("引用未定义的局部值 %q", e.Name)
		}
		return n, nil
	case "call":
		callee, ok := b.funcs[e.Function]
		if !ok {
			return nil, fmt.Errorf("调用不存在的函数 %q", e.Function)
		}
		args := make([]irNode, 0, len(e.Args))
		for i := range e.Args {
			a, err := b.expr(&e.Args[i], sc)
			if err != nil {
				return nil, err
			}
			args = append(args, a)
		}
		return irNewCall(b.pos, callee.Nname, args), nil
	case "func":
		callee, ok := b.funcs[e.Function]
		if !ok {
			return nil, fmt.Errorf("func 引用了不存在的函数 %q", e.Function)
		}
		return callee.Nname, nil
	case "invoke":
		if e.Callee == nil {
			return nil, fmt.Errorf("invoke 缺少被调用者")
		}
		base, err := b.expr(e.Callee, sc)
		if err != nil {
			return nil, err
		}
		args := make([]irNode, 0, len(e.Args))
		for i := range e.Args {
			a, err := b.expr(&e.Args[i], sc)
			if err != nil {
				return nil, err
			}
			args = append(args, a)
		}
		return irNewCall(b.pos, base, args), nil
	case "native":
		if len(e.TypeArgs) > 0 && strings.HasPrefix(e.Function, "tynel.collections.") {
			target, err := b.support.collectionHelper(e.Function, e.TypeArgs[0], b.pos)
			if err != nil {
				return nil, err
			}
			args := make([]irNode, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc)
				if err != nil {
					return nil, err
				}
				args = append(args, a)
			}
			return irNewCall(b.pos, target.Nname, args), nil
		}
		if _, isObjWrap := objectNativeSupportMap[e.Function]; isObjWrap {
			var paramObjTypeID, resultObjTypeID typeID
			if e.Function == "tynel.path.format" || e.Function == "tynel.time.from_utc_date_time" {
				if len(e.Args) != 1 {
					return nil, fmt.Errorf("%s 缺少参数", e.Function)
				}
				argType, err := b.exprType(&e.Args[0], sc)
				if err != nil {
					return nil, err
				}
				info, ok := b.support.byPointer[argType]
				if !ok {
					return nil, fmt.Errorf("%s 参数不是已知对象类型", e.Function)
				}
				paramObjTypeID = typeID(info.id)
			}
			if e.Function != "tynel.path.format" {
				resultObjTypeID = e.Type
			}
			target, err := b.support.objectNativeHelper(e.Function, paramObjTypeID, resultObjTypeID, b.pos)
			if err != nil {
				return nil, err
			}
			args := make([]irNode, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc)
				if err != nil {
					return nil, err
				}
				args = append(args, a)
			}
			return irNewCall(b.pos, target.Nname, args), nil
		}
		target, ok := b.support.natives[e.Function]
		if !ok {
			return nil, fmt.Errorf("未知的原生绑定 %q", e.Function)
		}
		args := make([]irNode, 0, len(e.Args))
		for i := range e.Args {
			a, err := b.expr(&e.Args[i], sc)
			if err != nil {
				return nil, err
			}
			args = append(args, a)
		}
		return irNewCall(b.pos, target, args), nil
	case "binary":
		op, ok := binaryOps[e.Operator]
		if !ok {
			return nil, fmt.Errorf("不支持的运算符 %q", e.Operator)
		}
		x, err := b.expr(e.Left, sc)
		if err != nil {
			return nil, err
		}
		y, err := b.expr(e.Right, sc)
		if err != nil {
			return nil, err
		}
		return irNewBinary(b.pos, op, x, y), nil
	case "compare":
		leftType, err := b.exprType(e.Left, sc)
		if err != nil {
			return nil, err
		}
		x, err := b.expr(e.Left, sc)
		if err != nil {
			return nil, err
		}
		y, err := b.expr(e.Right, sc)
		if err != nil {
			return nil, err
		}
		if leftType == b.support.stringType {
			// 字符串按内容比较，不能直接用 Go 的结构体相等：结构体只比较
			// 指针和长度，内容不同但存储相同的情况必须逐 code unit 判断。
			if e.Operator != "===" && e.Operator != "!==" {
				return nil, fmt.Errorf("字符串不支持比较运算符 %q", e.Operator)
			}
			equal := irNewCall(b.pos, b.support.equal, []irNode{x, y})
			if e.Operator == "!==" {
				return irNewNot(b.pos, equal), nil
			}
			return equal, nil
		}
		op, ok := compareOps[e.Operator]
		if !ok {
			return nil, fmt.Errorf("不支持的比较运算符 %q", e.Operator)
		}
		return irNewBinary(b.pos, op, x, y), nil
	default:
		return nil, fmt.Errorf("不支持的表达式 op %q", e.Op)
	}
}

// exprType 返回一个 NIR 表达式在 Go 里的类型。局部值、参数和调用的类型
// 从已建好的声明上取；字面量与运算按操作符判断。它只服务于「分配什么类型的
// 局部变量」「调用哪个打印函数」，不重复验证器的工作。
func (b *bodyBuilder) exprType(e *expr, sc *localScope) (*irType, error) {
	switch e.Op {
	case "number", "binary", "strlen":
		return irTypeFloat64(), nil
	case "bool", "not", "compare":
		return irTypeBool(), nil
	case "string", "concat":
		return b.support.stringType, nil
	case "len":
		return irTypeFloat64(), nil
	case "is":
		return irTypeBool(), nil
	case "field":
		baseType, err := b.exprType(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		info, ok := b.support.byPointer[baseType]
		if !ok {
			return nil, fmt.Errorf("field 的对象不是已知对象类型")
		}
		fieldType, ok := info.fieldTypes[e.Name]
		if !ok {
			return nil, fmt.Errorf("对象类型 id %d 没有字段 %q", info.id, e.Name)
		}
		return fieldType, nil
	case "param":
		n, ok := b.params[e.Name]
		if !ok {
			return nil, fmt.Errorf("引用不存在的参数 %q", e.Name)
		}
		return n.Type(), nil
	case "local":
		n, ok := sc.lookup(e.Name)
		if !ok {
			return nil, fmt.Errorf("引用未定义的局部值 %q", e.Name)
		}
		return n.Type(), nil
	case "call":
		callee, ok := b.funcs[e.Function]
		if !ok {
			return nil, fmt.Errorf("调用不存在的函数 %q", e.Function)
		}
		results := callee.Type().Results()
		if len(results) != 1 {
			return nil, fmt.Errorf("函数 %q 没有返回值，不能作为值使用", e.Function)
		}
		return results[0].Type, nil
	case "func":
		return b.support.typeFor(typeID(e.Type))
	case "invoke", "native":
		if e.Type == typeVoid {
			return nil, fmt.Errorf("void 调用没有值类型")
		}
		return b.support.typeFor(typeID(e.Type))
	}
	return nil, fmt.Errorf("无法确定表达式 op %q 的类型", e.Op)
}

// isVoidCall 报告一个 NIR 表达式是不是对 void 函数的直接调用。只有它可以直接
// 作为语句；其他表达式需要一个承接结果的位置。
func (b *bodyBuilder) isVoidCall(e *expr) bool {
	if e == nil {
		return false
	}
	if e.Op == "invoke" || e.Op == "native" {
		return e.Type == typeVoid
	}
	if e.Op != "call" {
		return false
	}
	callee, ok := b.funcs[e.Function]
	if !ok {
		return false
	}
	return len(callee.Type().Results()) == 0
}
