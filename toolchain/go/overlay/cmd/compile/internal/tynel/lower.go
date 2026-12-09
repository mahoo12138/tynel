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
// 位置映射器、参数表和已经用掉的 Go 局部变量名。
type bodyBuilder struct {
	target      *irPkg
	rootFn      *irFunc
	resultType  *irType
	fn          *irFunc
	funcs       map[string]*irFunc
	globals     map[string]*irName
	support     *supportSymbols
	pm          *posMapper
	pos         irPos
	endPos      irPos
	params      map[string]*irName
	used        map[string]bool
	discarded   int
	shadow      int
	jumpTargets map[int]bool // 被 break / continue 指向的循环 id
	closures    []*closureFrame
	tryStack    []*tryContext
	asyncFunc   bool
}

func buildBody(target *irPkg, fn *irFunc, f function, funcs map[string]*irFunc, globals map[string]*irName, support *supportSymbols, pm *posMapper, pos, endPos irPos) error {
	var resType *irType
	if f.Async {
		pDef, ok := support.defs[int(f.Result)]
		if !ok || pDef.Kind != "promise" {
			return errAtf(pos, "async 函数 %q 的返回类型 id %d 不是 promise", f.Name, f.Result)
		}
		if pDef.Element != typeVoid {
			var err error
			resType, err = goType(pDef.Element, support)
			if err != nil {
				return errAtf(pos, "async 函数 %q 的 Promise 元素类型：%w", f.Name, err)
			}
		}
	} else if results := fn.Type().Results(); len(results) == 1 {
		resType = results[0].Type
	}
	b := &bodyBuilder{
		target:      target,
		rootFn:      fn,
		resultType:  resType,
		fn:          fn,
		funcs:       funcs,
		globals:     globals,
		support:     support,
		pm:          pm,
		pos:         pos,
		endPos:      endPos,
		params:      make(map[string]*irName, len(f.Params)),
		used:        make(map[string]bool),
		jumpTargets: make(map[int]bool),
		asyncFunc:   f.Async,
	}
	collectJumpTargets(f.Body, b.jumpTargets)
	root := &localScope{names: make(map[string]*irName)}
	for i, p := range f.Params {
		if i >= len(fn.Dcl) {
			return errAtf(pos, "函数 %q 的参数数量与声明不符", f.Name)
		}
		b.params[p.Name] = fn.Dcl[i]
		b.used[p.Name] = true
	}
	if f.Async {
		cloSig := irNewSignature(nil, []*irField{irNewField(pos, nil, irTypeAny())})
		clo := irNewClosureFunc(pos, cloSig, fn, target)
		frame := &closureFrame{
			fn:       clo,
			used:     make(map[string]bool),
			captured: make(map[*irName]*irName),
		}
		b.fn = clo
		b.used = frame.used
		b.closures = append(b.closures, frame)
		cloBody, err := b.stmts(f.Body, root)
		b.closures = b.closures[:len(b.closures)-1]
		b.fn = fn
		if err != nil {
			return err
		}
		cloBody = append(cloBody, irNewReturn(endPos, []irNode{irNewNil(endPos, irTypeAny())}))
		clo.Body = cloBody
		cloExpr := irTypecheckClosure(clo)
		fn.Body = []irNode{irNewReturn(pos, []irNode{irNewCall(pos, support.promiseGo, []irNode{cloExpr})})}
		return nil
	}
	body, err := b.stmts(f.Body, root)
	if err != nil {
		return err
	}
	// 编译器把「没有函数体」当成外部声明：gc.compile 里 len(fn.Body)==0 时只
	// 生成声明、不生成代码。void 函数正常结束等价于一条空 return，补上它，
	// 空入口才会成为可执行函数；非 void 函数若以 throw/try 结尾，补一条不可达零值 return 以满足 Go SSA。
	if len(body) == 0 {
		if f.Result != typeVoid {
			return errAtf(pos, "函数 %q 返回类型 id %d，但函数体为空", f.Name, f.Result)
		}
		body = append(body, irNewReturn(endPos, nil))
	} else if resType != nil {
		zero := b.newLocal("_tynel_unreachable_ret", resType, endPos)
		body = append(body, irNewDecl(endPos, zero), irNewAssign(endPos, zero, nil), irNewReturn(endPos, []irNode{zero}))
	}
	fn.Body = body
	return nil
}

func (b *bodyBuilder) resolvePos(p *nirPos, fallback irPos) irPos {
	if b.pm == nil {
		return fallback
	}
	return b.pm.resolve(p, fallback)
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
	spos := b.resolvePos(s.Pos, b.pos)
	switch s.Op {
	case "return":
		return b.emitReturn(s, sc, spos)
	case "throw":
		if s.Value == nil {
			return nil, errAtf(spos, "throw 缺少 value")
		}
		v, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		return irNewCall(spos, b.support.errorThrow, []irNode{v}), nil
	case "try":
		return b.tryStmt(s, sc, spos)
	case "errorAttach":
		if s.Object == nil || s.Value == nil || s.ID <= 0 {
			return nil, errAtf(spos, "errorAttach 缺少 object、value 或 id")
		}
		obj, err := b.expr(s.Object, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		val, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		return irNewCall(spos, b.support.errorAttach, []irNode{obj, irLitFloat64(spos, float64(s.ID)), val}), nil
	case "errorSetName":
		if s.Object == nil || s.Value == nil {
			return nil, errAtf(spos, "errorSetName 缺少 object 或 value")
		}
		obj, err := b.expr(s.Object, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		val, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		return irNewCall(spos, b.support.errorSetName, []irNode{obj, val}), nil
	case "errorUnwrap":
		if s.Name == "" || s.Value == nil {
			return nil, errAtf(spos, "errorUnwrap 缺少 name 或 value")
		}
		info, err := b.support.object(s.Type)
		if err != nil {
			return nil, errAt(spos, err)
		}
		val, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		payload := irNewCall(spos, b.support.errorPayload, []irNode{val})
		local := b.newLocal(s.Name, info.ptrType, spos)
		sc.define(s.Name, local)
		return irNewAssign(spos, local, irNewTypeAssert(spos, payload, info.ptrType)), nil
	case "let":
		if s.Value == nil {
			return nil, errAtf(spos, "let %q 缺少值", s.Name)
		}
		if _, exists := sc.names[s.Name]; exists {
			return nil, errAtf(spos, "局部值 %q 重复定义", s.Name)
		}
		v, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		// 局部值就是一个 Go 自动变量：声明在函数里，赋值一次，之后按名字读。
		// 类型跟着值走，bool 局部值不会被塞进 float64 槽位。
		typ, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, errAt(spos, err)
		}
		local := b.newLocal(s.Name, typ, spos)
		sc.define(s.Name, local)
		return irNewAssign(spos, local, v), nil
	case "alloc":
		if s.Name == "" {
			return nil, errAtf(spos, "alloc 缺少 name")
		}
		info, err := b.support.object(s.Type)
		if err != nil {
			return nil, errAt(spos, err)
		}
		local := b.newLocal(s.Name, info.ptrType, spos)
		sc.define(s.Name, local)
		return irNewAssign(spos, local, irNewAlloc(spos, info.structType)), nil
	case "object":
		if s.Name == "" {
			return nil, errAtf(spos, "object 缺少 name")
		}
		info, err := b.support.object(s.Type)
		if err != nil {
			return nil, errAt(spos, err)
		}
		local := b.newLocal(s.Name, info.ptrType, spos)
		sc.define(s.Name, local)
		alloc := irNewAlloc(spos, info.structType)
		body := []irNode{irNewAssign(spos, local, alloc)}
		for _, field := range s.Fields {
			fpos := b.resolvePos(field.Value.Pos, spos)
			sym, ok := info.fields[field.Name]
			if !ok {
				return nil, errAtf(fpos, "对象类型 id %d 没有字段 %q", s.Type, field.Name)
			}
			value, err := b.expr(&field.Value, sc, spos)
			if err != nil {
				return nil, errAt(fpos, err)
			}
			selector := irNewSelector(fpos, local, sym)
			body = append(body, irNewAssign(fpos, selector, value))
		}
		return irNewBlock(spos, body), nil
	case "array", "tuple":
		if s.Name == "" {
			return nil, errAtf(spos, "%s 缺少 name", s.Op)
		}
		def, ok := b.support.defs[int(s.Type)]
		if !ok || def.Kind != s.Op {
			return nil, errAtf(spos, "%s 的类型 id %d 不是 %s", s.Op, s.Type, s.Op)
		}
		if s.Op == "array" {
			element, err := b.support.typeFor(def.Element)
			if err != nil {
				return nil, errAtf(spos, "数组类型 id %d：%w", s.Type, err)
			}
			sliceType := irNewSlice(element)
			items := make([]irNode, 0, len(s.Items))
			for i := range s.Items {
				value, err := b.expr(&s.Items[i], sc, spos)
				if err != nil {
					return nil, errAt(spos, err)
				}
				items = append(items, value)
			}
			literal := irNewCompLit(spos, sliceType, items)
			local := b.newLocal(s.Name, sliceType, spos)
			sc.define(s.Name, local)
			return irNewBlock(spos, []irNode{irNewAssign(spos, local, literal)}), nil
		}
		info, err := b.support.tuple(s.Type)
		if err != nil {
			return nil, errAt(spos, err)
		}
		if len(s.Items) != len(info.fields) {
			return nil, errAtf(spos, "元组类型 id %d 需要 %d 个元素，实际 %d 个", s.Type, len(info.fields), len(s.Items))
		}
		local := b.newLocal(s.Name, info.ptrType, spos)
		sc.define(s.Name, local)
		alloc := irNewAlloc(spos, info.structType)
		body := []irNode{irNewAssign(spos, local, alloc)}
		for i := range s.Items {
			ipos := b.resolvePos(s.Items[i].Pos, spos)
			value, err := b.expr(&s.Items[i], sc, spos)
			if err != nil {
				return nil, errAt(ipos, err)
			}
			selector := irNewSelector(ipos, local, info.fields[i])
			body = append(body, irNewAssign(ipos, selector, value))
		}
		return irNewBlock(spos, body), nil
	case "index":
		if s.Name == "" || s.Value == nil || s.Index == nil {
			return nil, errAtf(spos, "index 缺少 name、value 或 index")
		}
		baseType, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, errAt(spos, err)
		}
		resultType, err := b.support.typeFor(s.Type)
		if err != nil {
			return nil, errAtf(spos, "index 的结果类型：%w", err)
		}
		if irIsSliceType(baseType) {
			if baseType.Elem() != resultType {
				return nil, errAtf(spos, "index 的结果类型 %v 与数组元素 %v 不同", resultType, baseType.Elem())
			}
			return b.arrayIndex(s, sc, baseType, spos)
		}
		info, ok := b.support.tupleByPtr[baseType]
		if !ok {
			return nil, errAtf(spos, "index 的对象既不是数组也不是元组")
		}
		slot, ok := bridgeIndex(s.Index)
		if !ok {
			return nil, errAtf(spos, "元组索引必须是编译期整数")
		}
		if slot >= len(info.fields) {
			return nil, errAtf(spos, "元组索引 %d 越界；长度是 %d", slot, len(info.fields))
		}
		if info.fieldTypes[slot] != resultType {
			return nil, errAtf(spos, "元组第 %d 个元素类型 %v 与 index 结果 %v 不同", slot, info.fieldTypes[slot], resultType)
		}
		base, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		local := b.newLocal(s.Name, resultType, spos)
		sc.define(s.Name, local)
		selector := irNewSelector(spos, base, info.fields[slot])
		return irNewBlock(spos, []irNode{irNewAssign(spos, local, selector)}), nil
	case "wrap":
		if s.Name == "" || s.Value == nil {
			return nil, errAtf(spos, "wrap 缺少 name 或 value")
		}
		info, err := b.support.union(s.Type)
		if err != nil {
			return nil, errAt(spos, err)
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
				return nil, errAt(spos, err)
			}
			for _, candidate := range info.members {
				if info.payloadType[candidate] == valueType {
					member = candidate
					break
				}
			}
			if member == 0 {
				return nil, errAtf(spos, "wrap 的值类型 %v 不是联合 %d 的成员", valueType, s.Type)
			}
			payload, err = b.expr(s.Value, sc, spos)
			if err != nil {
				return nil, errAt(spos, err)
			}
		}
		tag, ok := info.tags[member]
		if !ok {
			return nil, errAtf(spos, "wrap 的成员类型 %d 不在联合 %d 里", member, s.Type)
		}
		local := b.newLocal(s.Name, info.ptrType, spos)
		sc.define(s.Name, local)
		alloc := irNewAlloc(spos, info.structType)
		body := []irNode{irNewAssign(spos, local, alloc)}
		body = append(body, irNewAssign(spos,
			irNewSelector(spos, local, info.tagField),
			irLitInt32(spos, tag),
		))
		if payload != nil {
			sym, ok := info.payloadField[member]
			if !ok {
				return nil, errAtf(spos, "联合 %d 的成员 %d 没有 payload 字段", s.Type, member)
			}
			body = append(body, irNewAssign(spos,
				irNewSelector(spos, local, sym), payload))
		}
		return irNewBlock(spos, body), nil
	case "unwrap":
		if s.Name == "" || s.Value == nil {
			return nil, errAtf(spos, "unwrap 缺少 name 或 value")
		}
		baseType, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, errAt(spos, err)
		}
		info, ok := b.support.unionByPtr[baseType]
		if !ok {
			return nil, errAtf(spos, "unwrap 的 value 不是联合类型")
		}
		member := typeID(s.Type)
		expected, ok := info.tags[member]
		if !ok {
			return nil, errAtf(spos, "unwrap 的目标类型 %d 不在联合 %d 里", member, info.id)
		}
		sym, ok := info.payloadField[member]
		if !ok {
			return nil, errAtf(spos, "unwrap 的目标类型 %d 没有 payload 字段", member)
		}
		fieldType := info.payloadType[member]
		base, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		unionLocal := b.newLocal("_tmp_union", info.ptrType, spos)
		tagLocal := b.newLocal("_tmp_union_tag", irTypeInt32(), spos)
		local := b.newLocal(s.Name, fieldType, spos)
		sc.define(s.Name, local)
		body := []irNode{
			irNewAssign(spos, unionLocal, base),
			irNewAssign(spos, tagLocal,
				irNewSelector(spos, unionLocal, info.tagField)),
			irNewCall(spos, b.support.checkTag, []irNode{
				tagLocal, irLitInt32(spos, expected),
			}),
			irNewAssign(spos, local,
				irNewSelector(spos, unionLocal, sym)),
		}
		return irNewBlock(spos, body), nil
	case "closure":
		return b.closureStmt(s, sc, spos)
	case "class":
		return b.classStmt(s, sc, spos)
	case "discard":
		v, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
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
			return nil, errAt(spos, err)
		}
		b.discarded++
		sym := irNewLocalSym(fmt.Sprintf("_tynel_discard_%d", b.discarded))
		tmp := irNewLocal(b.fn, spos, sym, typ)
		return irNewAssign(spos, tmp, v), nil
	case "print":
		v, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		// print 不生成 Go 源码，而是调用固定支持函数；number 与 bool 各有
		// 一个目标，选择依据是值的类型，不是运行时的判断。
		typ, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, errAt(spos, err)
		}
		target := b.support.printFloat
		switch typ {
		case irTypeFloat64():
		case irTypeBool():
			target = b.support.printBool
		case b.support.stringType:
			target = b.support.printString
		default:
			return nil, errAtf(spos, "print 不支持类型 %v", typ)
		}
		return irNewCall(spos, target, []irNode{v}), nil
	case "if":
		if s.Cond == nil {
			return nil, errAtf(spos, "if 缺少条件")
		}
		cond, err := b.expr(s.Cond, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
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
		return irNewIf(spos, cond, then, els), nil
	case "short":
		if s.Name == "" || s.Left == nil || s.Value == nil {
			return nil, errAtf(spos, "short 缺少 name、left 或 value")
		}
		if s.Operator != "&&" && s.Operator != "||" {
			return nil, errAtf(spos, "short 的运算符 %q 不支持", s.Operator)
		}
		left, err := b.expr(s.Left, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		// 结果先落在 bool 局部值里；右侧的准备工作与右值只在需要时执行，
		// 执行完再把结果写回同一个局部值。
		local := b.newLocal(s.Name, irTypeBool(), spos)
		sc.define(s.Name, local)
		rightScope := sc.child()
		right, err := b.stmts(s.Right, rightScope)
		if err != nil {
			return nil, err
		}
		value, err := b.expr(s.Value, rightScope, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		var cond irNode = local
		if s.Operator == "||" {
			cond = irNewNot(spos, local)
		}
		rightBody := append(right, irNewAssign(spos, local, value))
		return irNewBlock(spos, []irNode{
			irNewAssign(spos, local, left),
			irNewIf(spos, cond, rightBody, nil),
		}), nil
	case "select":
		if s.Name == "" || s.Cond == nil || s.ThenValue == nil || s.ElseValue == nil {
			return nil, errAtf(spos, "select 缺少 name、cond、thenValue 或 elseValue")
		}
		cond, err := b.expr(s.Cond, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		thenScope := sc.child()
		thenPre, err := b.stmts(s.Then, thenScope)
		if err != nil {
			return nil, err
		}
		thenValue, err := b.expr(s.ThenValue, thenScope, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		elseScope := sc.child()
		elsePre, err := b.stmts(s.Else, elseScope)
		if err != nil {
			return nil, err
		}
		elseValue, err := b.expr(s.ElseValue, elseScope, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		// 表达式节点的 Go 类型要等 typecheck 才补齐，这里以 NIR 的 result
		// 声明为准；验证器已经保证两条分支与它一致。
		typ, err := goType(s.Type, b.support)
		if err != nil {
			return nil, errAtf(spos, "select 的结果类型：%w", err)
		}
		local := b.newLocal(s.Name, typ, spos)
		sc.define(s.Name, local)
		thenPos := b.resolvePos(s.ThenValue.Pos, spos)
		elsePos := b.resolvePos(s.ElseValue.Pos, spos)
		thenBody := append(thenPre, irNewAssign(thenPos, local, thenValue))
		elseBody := append(elsePre, irNewAssign(elsePos, local, elseValue))
		return irNewBlock(spos, []irNode{
			irNewIf(spos, cond, thenBody, elseBody),
		}), nil
	case "set":
		if s.Name == "" || s.Value == nil {
			return nil, errAtf(spos, "set 缺少 name 或 value")
		}
		local, ok := sc.lookup(s.Name)
		if !ok {
			return nil, errAtf(spos, "set 的目标 %q 不在作用域里", s.Name)
		}
		value, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		return irNewAssign(spos, b.capture(local, spos), value), nil
	case "setGlobal":
		if s.Name == "" || s.Value == nil {
			return nil, errAtf(spos, "setGlobal 缺少 name 或 value")
		}
		g, ok := b.globals[s.Name]
		if !ok {
			return nil, errAtf(spos, "setGlobal 引用未声明的全局槽位 %q", s.Name)
		}
		value, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		return irNewAssign(spos, g, value), nil
	case "setField":
		if s.Object == nil || s.Name == "" || s.Value == nil {
			return nil, errAtf(spos, "setField 缺少 object、name 或 value")
		}
		baseType, err := b.exprType(s.Object, sc)
		if err != nil {
			return nil, errAt(spos, err)
		}
		if cinfo, ok := b.support.ctorByPtr[baseType]; ok && cinfo.staticsID != 0 {
			sinfo, err := b.support.object(cinfo.staticsID)
			if err != nil {
				return nil, errAt(spos, err)
			}
			sym, ok := sinfo.fields[s.Name]
			if !ok {
				return nil, errAtf(spos, "构造器类型 id %d 没有静态字段 %q", cinfo.id, s.Name)
			}
			base, err := b.expr(s.Object, sc, spos)
			if err != nil {
				return nil, errAt(spos, err)
			}
			value, err := b.expr(s.Value, sc, spos)
			if err != nil {
				return nil, errAt(spos, err)
			}
			staticsSel := irNewSelector(spos, base, cinfo.staticsField)
			return irNewAssign(spos, irNewSelector(spos, staticsSel, sym), value), nil
		}
		info, ok := b.support.byPointer[baseType]
		if !ok {
			return nil, errAtf(spos, "setField 的对象不是已知对象类型")
		}
		sym, ok := info.fields[s.Name]
		if !ok {
			return nil, errAtf(spos, "对象类型 id %d 没有字段 %q", info.id, s.Name)
		}
		base, err := b.expr(s.Object, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		value, err := b.expr(s.Value, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		return irNewAssign(spos, irNewSelector(spos, base, sym), value), nil
	case "setIndex":
		if s.Object == nil || s.Index == nil || s.Value == nil {
			return nil, errAtf(spos, "setIndex 缺少 object、index 或 value")
		}
		baseType, err := b.exprType(s.Object, sc)
		if err != nil {
			return nil, errAt(spos, err)
		}
		if !irIsSliceType(baseType) {
			return nil, errAtf(spos, "setIndex 的对象不是数组")
		}
		return b.arraySetIndex(s, sc, baseType, spos)
	case "while":
		if s.Cond == nil {
			return nil, errAtf(spos, "while 缺少 cond")
		}
		if len(b.tryStack) > 0 {
			b.tryStack[len(b.tryStack)-1].innerLoops[s.ID] = true
		}
		// Go 的 for 条件不能带准备语句。条件准备放进循环体开头，每轮重新
		// 执行；条件为假时用 break 退出。这样 side effect 与 NIR 的 CondPre
		// 一致，而不是只算一次。
		condScope := sc.child()
		condPre, err := b.stmts(s.CondPre, condScope)
		if err != nil {
			return nil, err
		}
		condPos := b.resolvePos(s.Cond.Pos, spos)
		cond, err := b.expr(s.Cond, condScope, spos)
		if err != nil {
			return nil, errAt(condPos, err)
		}
		body, err := b.stmts(s.Body, sc.child())
		if err != nil {
			return nil, err
		}
		loopBody := append(condPre, irNewIf(condPos,
			irNewNot(condPos, cond),
			[]irNode{irNewBreak(condPos, nil)},
			nil,
		))
		loopBody = append(loopBody, body...)
		var label *irSym
		if b.jumpTargets[s.ID] {
			label = b.loopLabel(s.ID)
		}
		return irNewFor(spos, loopBody, label), nil
	case "break", "continue":
		return b.emitBranch(s.Op, s.Target, spos), nil
	default:
		return nil, errAtf(spos, "不支持的语句 op %q", s.Op)
	}
}

// arrayIndex 生成带运行时边界检查的数组读取。索引先由支持函数转成 int，
// 越界或非整数时以运行时数据错误退出；正常路径再用 Go 的索引表达式取值。
func (b *bodyBuilder) arrayIndex(s stmt, sc *localScope, sliceType *irType, spos irPos) (irNode, error) {
	base, err := b.expr(s.Value, sc, spos)
	if err != nil {
		return nil, errAt(spos, err)
	}
	index, err := b.expr(s.Index, sc, spos)
	if err != nil {
		return nil, errAt(spos, err)
	}
	baseLocal := b.newLocal("_tmp_index_base", sliceType, spos)
	indexFloat := b.newLocal("_tmp_index_number", irTypeFloat64(), spos)
	indexInt := b.newLocal("_tmp_index_int", irTypeInt(), spos)
	length := b.newLocal("_tmp_index_len", irTypeInt(), spos)

	toInt := irNewCall(spos, b.support.indexToInt, []irNode{indexFloat})
	lenExpr := irNewLen(spos, baseLocal)
	zero := irLitInt(spos, 0)
	negative := irNewBinary(spos, irOpLT, indexInt, zero)
	tooLarge := irNewBinary(spos, irOpGE, indexInt, length)
	report := func() irNode {
		return irNewCall(spos, b.support.bounds, []irNode{indexInt, length})
	}
	elem := irNewIndex(spos, baseLocal, indexInt)

	local := b.newLocal(s.Name, sliceType.Elem(), spos)
	sc.define(s.Name, local)
	return irNewBlock(spos, []irNode{
		irNewAssign(spos, baseLocal, base),
		irNewAssign(spos, indexFloat, index),
		irNewAssign(spos, indexInt, toInt),
		irNewAssign(spos, length, lenExpr),
		irNewIf(spos, negative, []irNode{report()}, nil),
		irNewIf(spos, tooLarge, []irNode{report()}, nil),
		irNewAssign(spos, local, elem),
	}), nil
}

// arraySetIndex 生成带运行时边界检查的数组元素写入。先求值基址、下标与右值，
// 再通过支持函数把下标转成 int 并做边界检查（越界或非整数以退出状态 6 终止，
// 不发生部分写入），最后就地写入切片元素。
func (b *bodyBuilder) arraySetIndex(s stmt, sc *localScope, sliceType *irType, spos irPos) (irNode, error) {
	base, err := b.expr(s.Object, sc, spos)
	if err != nil {
		return nil, errAt(spos, err)
	}
	index, err := b.expr(s.Index, sc, spos)
	if err != nil {
		return nil, errAt(spos, err)
	}
	value, err := b.expr(s.Value, sc, spos)
	if err != nil {
		return nil, errAt(spos, err)
	}
	baseLocal := b.newLocal("_tmp_setidx_base", sliceType, spos)
	indexFloat := b.newLocal("_tmp_setidx_number", irTypeFloat64(), spos)
	valueLocal := b.newLocal("_tmp_setidx_value", sliceType.Elem(), spos)
	indexInt := b.newLocal("_tmp_setidx_int", irTypeInt(), spos)
	length := b.newLocal("_tmp_setidx_len", irTypeInt(), spos)

	toInt := irNewCall(spos, b.support.indexToInt, []irNode{indexFloat})
	lenExpr := irNewLen(spos, baseLocal)
	zero := irLitInt(spos, 0)
	negative := irNewBinary(spos, irOpLT, indexInt, zero)
	tooLarge := irNewBinary(spos, irOpGE, indexInt, length)
	report := func() irNode {
		return irNewCall(spos, b.support.bounds, []irNode{indexInt, length})
	}
	elem := irNewIndex(spos, baseLocal, indexInt)

	return irNewBlock(spos, []irNode{
		irNewAssign(spos, baseLocal, base),
		irNewAssign(spos, indexFloat, index),
		irNewAssign(spos, valueLocal, value),
		irNewAssign(spos, indexInt, toInt),
		irNewAssign(spos, length, lenExpr),
		irNewIf(spos, negative, []irNode{report()}, nil),
		irNewIf(spos, tooLarge, []irNode{report()}, nil),
		irNewAssign(spos, elem, valueLocal),
	}), nil
}

// newLocal 造一个 Go 自动变量。同名的局部值可能出现在不同的 NIR 块里，Go
// 的符号名不能重复，所以后出现的加后缀；NIR 里的名字仍按作用域解析。
func (b *bodyBuilder) newLocal(name string, typ *irType, pos irPos) *irName {
	symName := name
	for b.used[symName] {
		b.shadow++
		symName = fmt.Sprintf("%s$%d", name, b.shadow)
	}
	b.used[symName] = true
	sym := irNewLocalSym(symName)
	return irNewLocal(b.fn, pos, sym, typ)
}

func (b *bodyBuilder) expr(e *expr, sc *localScope, fallback irPos) (irNode, error) {
	if e == nil {
		return nil, errAtf(fallback, "表达式为空")
	}
	epos := b.resolvePos(e.Pos, fallback)
	switch e.Op {
	case "number":
		bits, err := parseBits(e.Bits)
		if err != nil {
			return nil, errAt(epos, err)
		}
		v := math.Float64frombits(bits)
		if needsBits(v) {
			// NaN、无穷和负零没有字面量形式：go/constant 会把负零归一成
			// 正零，也没有 NaN 和无穷的表示。改成调用按位构造的支持函数。
			lit := irLitUint64(epos, bits)
			return irNewCall(epos, b.support.bits, []irNode{lit}), nil
		}
		return irLitFloat64(epos, v), nil
	case "bool":
		value, ok := e.BoolValue()
		if !ok {
			return nil, errAtf(epos, "bool 缺少布尔 value")
		}
		return irLitBool(epos, value), nil
	case "string":
		value, ok := e.StringValue()
		if !ok {
			return nil, errAtf(epos, "string 缺少字符串 value")
		}
		lit := irLitString(epos, value)
		return irNewCall(epos, b.support.fromUTF8, []irNode{lit}), nil
	case "null", "undefined":
		return nil, errAtf(epos, "%s 只能作为联合构造的成员", e.Op)
	case "concat":
		x, err := b.expr(e.Left, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		y, err := b.expr(e.Right, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewCall(epos, b.support.concat, []irNode{x, y}), nil
	case "strlen":
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewCall(epos, b.support.length, []irNode{x}), nil
	case "toString":
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewCall(epos, b.support.numberToString, []irNode{x}), nil
	case "len":
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		length := irNewLen(epos, x)
		return irNewConv(epos, irTypeFloat64(), length), nil
	case "newError":
		var msg irNode
		if e.Operand != nil {
			var err error
			msg, err = b.expr(e.Operand, sc, epos)
			if err != nil {
				return nil, errAt(epos, err)
			}
		} else {
			msg = irNewCall(epos, b.support.fromUTF8, []irNode{irLitString(epos, "")})
		}
		if e.Name != "" && e.Name != "Error" {
			nameArg := irNewCall(epos, b.support.fromUTF8, []irNode{irLitString(epos, e.Name)})
			return irNewCall(epos, b.support.errorNewNamed, []irNode{nameArg, msg}), nil
		}
		return irNewCall(epos, b.support.errorNew, []irNode{msg}), nil
	case "errorClassId":
		if e.Operand == nil {
			return nil, errAtf(epos, "errorClassId 缺少 operand")
		}
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewCall(epos, b.support.errorClassID, []irNode{x}), nil
	case "await":
		if e.Operand == nil || e.Type == 0 {
			return nil, errAtf(epos, "await 缺少 operand 或 type")
		}
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		call := irNewCall(epos, b.support.promiseAwait, []irNode{x})
		if e.Type == typeVoid {
			return call, nil
		}
		resType, err := goType(e.Type, b.support)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewTypeAssert(epos, call, resType), nil
	case "promiseResolve":
		if e.Operand == nil {
			return irNewCall(epos, b.support.promiseResolved, []irNode{irNewNil(epos, irTypeAny())}), nil
		}
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewCall(epos, b.support.promiseResolved, []irNode{x}), nil
	case "promiseReject":
		if e.Operand == nil {
			return nil, errAtf(epos, "promiseReject 缺少 operand")
		}
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewCall(epos, b.support.promiseRejected, []irNode{x}), nil
	case "promiseAll":
		if e.Operand == nil || e.Type == 0 {
			return nil, errAtf(epos, "promiseAll 缺少 operand 或 type")
		}
		helper, err := b.support.promiseAllHelper(b.target, e.Type, irDefaultPos())
		if err != nil {
			return nil, errAt(epos, err)
		}
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewCall(epos, helper.Nname, []irNode{x}), nil
	case "promiseRace":
		if e.Operand == nil {
			return nil, errAtf(epos, "promiseRace 缺少 operand")
		}
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewCall(epos, b.support.promiseRaceRaw, []irNode{x}), nil
	case "promiseAllSettled":
		if e.Operand == nil || e.Type == 0 {
			return nil, errAtf(epos, "promiseAllSettled 缺少 operand 或 type")
		}
		helper, err := b.support.promiseAllSettledHelper(b.target, e.Type, irDefaultPos())
		if err != nil {
			return nil, errAt(epos, err)
		}
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewCall(epos, helper.Nname, []irNode{x}), nil
	case "field":
		baseType, err := b.exprType(e.Operand, sc)
		if err != nil {
			return nil, errAt(epos, err)
		}
		if baseType == b.support.errorPtrType {
			base, err := b.expr(e.Operand, sc, epos)
			if err != nil {
				return nil, errAt(epos, err)
			}
			return b.errorFieldExpr(base, e.Name, epos)
		}
		if cinfo, ok := b.support.ctorByPtr[baseType]; ok && cinfo.staticsID != 0 {
			sinfo, err := b.support.object(cinfo.staticsID)
			if err != nil {
				return nil, errAt(epos, err)
			}
			sym, ok := sinfo.fields[e.Name]
			if !ok {
				return nil, errAtf(epos, "构造器类型 id %d 没有静态字段 %q", cinfo.id, e.Name)
			}
			base, err := b.expr(e.Operand, sc, epos)
			if err != nil {
				return nil, errAt(epos, err)
			}
			return irNewSelector(epos, irNewSelector(epos, base, cinfo.staticsField), sym), nil
		}
		info, ok := b.support.byPointer[baseType]
		if !ok {
			return nil, errAtf(epos, "field 的对象不是已知对象类型")
		}
		sym, ok := info.fields[e.Name]
		if !ok {
			return nil, errAtf(epos, "对象类型 id %d 没有字段 %q", info.id, e.Name)
		}
		base, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewSelector(epos, base, sym), nil
	case "is":
		if e.Operand == nil {
			return nil, errAtf(epos, "is 缺少操作数")
		}
		baseType, err := b.exprType(e.Operand, sc)
		if err != nil {
			return nil, errAt(epos, err)
		}
		info, ok := b.support.unionByPtr[baseType]
		if !ok {
			return nil, errAtf(epos, "is 的操作数不是联合类型")
		}
		member := typeID(e.Type)
		expected, ok := info.tags[member]
		if !ok {
			return nil, errAtf(epos, "is 的目标类型 %d 不在联合 %d 里", member, info.id)
		}
		base, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		tag := irNewSelector(epos, base, info.tagField)
		return irNewBinary(epos, irOpEQ, tag, irLitInt32(epos, expected)), nil
	case "not":
		if e.Operand == nil {
			return nil, errAtf(epos, "not 缺少操作数")
		}
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		return irNewNot(epos, x), nil
	case "unary":
		if e.Operand == nil {
			return nil, errAtf(epos, "unary 缺少操作数")
		}
		x, err := b.expr(e.Operand, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		switch e.Operator {
		case "-":
			return irNewNeg(epos, x), nil
		case "~":
			return irNewCall(epos, b.support.bitNot, []irNode{x}), nil
		default:
			return nil, errAtf(epos, "不支持的一元运算符 %q", e.Operator)
		}
	case "param":
		n, ok := b.params[e.Name]
		if !ok {
			return nil, errAtf(epos, "引用不存在的参数 %q", e.Name)
		}
		return b.capture(n, epos), nil
	case "local":
		n, ok := sc.lookup(e.Name)
		if !ok {
			return nil, errAtf(epos, "引用未定义的局部值 %q", e.Name)
		}
		return b.capture(n, epos), nil
	case "global":
		g, ok := b.globals[e.Name]
		if !ok {
			return nil, errAtf(epos, "引用未声明的全局槽位 %q", e.Name)
		}
		return g, nil
	case "call":
		callee, ok := b.funcs[e.Function]
		if !ok {
			return nil, errAtf(epos, "调用不存在的函数 %q", e.Function)
		}
		args := make([]irNode, 0, len(e.Args))
		for i := range e.Args {
			a, err := b.expr(&e.Args[i], sc, epos)
			if err != nil {
				return nil, errAt(epos, err)
			}
			args = append(args, a)
		}
		return irNewCall(epos, callee.Nname, args), nil
	case "func":
		callee, ok := b.funcs[e.Function]
		if !ok {
			return nil, errAtf(epos, "func 引用了不存在的函数 %q", e.Function)
		}
		return callee.Nname, nil
	case "invoke":
		if e.Callee == nil {
			return nil, errAtf(epos, "invoke 缺少被调用者")
		}
		base, err := b.expr(e.Callee, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		args := make([]irNode, 0, len(e.Args))
		for i := range e.Args {
			a, err := b.expr(&e.Args[i], sc, epos)
			if err != nil {
				return nil, errAt(epos, err)
			}
			args = append(args, a)
		}
		return irNewCall(epos, base, args), nil
	case "native":
		if strings.HasPrefix(e.Function, "tynel.async.") {
			if _, isDirect := b.support.natives[e.Function]; !isDirect {
				var paramObjID, extraObjID typeID
				switch e.Function {
				case "tynel.async.sleep_cancellable", "tynel.async.task_group_with_token":
					if len(e.Args) > 1 {
						argType, err := b.exprType(&e.Args[1], sc)
						if err != nil {
							return nil, errAt(epos, err)
						}
						if info, ok := b.support.byPointer[argType]; ok {
							paramObjID = typeID(info.id)
						}
					}
				case "tynel.async.task_spawn":
					if len(e.Args) > 0 {
						fnType, err := b.exprType(&e.Args[0], sc)
						if err != nil {
							return nil, errAt(epos, err)
						}
						if params := fnType.Params(); len(params) > 0 {
							if info, ok := b.support.byPointer[params[0].Type]; ok {
								extraObjID = typeID(info.id)
							}
						}
					}
				case "tynel.async.task_group_spawn":
					if len(e.Args) > 0 {
						argType, err := b.exprType(&e.Args[0], sc)
						if err != nil {
							return nil, errAt(epos, err)
						}
						if info, ok := b.support.byPointer[argType]; ok {
							paramObjID = typeID(info.id)
						}
					}
					if len(e.Args) > 1 {
						fnType, err := b.exprType(&e.Args[1], sc)
						if err != nil {
							return nil, errAt(epos, err)
						}
						if params := fnType.Params(); len(params) > 0 {
							if info, ok := b.support.byPointer[params[0].Type]; ok {
								extraObjID = typeID(info.id)
							}
						}
					}
				case "tynel.async.map_concurrent", "tynel.async.task_group_new",
					"tynel.async.timer_new", "tynel.async.ticker_new", "tynel.async.runtime_stats":
				default:
					if len(e.Args) > 0 {
						argType, err := b.exprType(&e.Args[0], sc)
						if err != nil {
							return nil, errAt(epos, err)
						}
						if info, ok := b.support.byPointer[argType]; ok {
							paramObjID = typeID(info.id)
						}
					}
				}
				target, err := b.support.asyncNativeHelper(b.target, e.Function, e.TypeArgs, paramObjID, extraObjID, e.Type, irDefaultPos())
				if err != nil {
					return nil, errAt(epos, err)
				}
				args := make([]irNode, 0, len(e.Args))
				for i := range e.Args {
					a, err := b.expr(&e.Args[i], sc, epos)
					if err != nil {
						return nil, errAt(epos, err)
					}
					args = append(args, a)
				}
				return irNewCall(epos, target.Nname, args), nil
			}
		}
		if strings.HasPrefix(e.Function, "tynel.sync.") {
			var paramObjID, extraObjID typeID
			switch e.Function {
			case "tynel.sync.channel_new", "tynel.sync.select_timeout",
				"tynel.sync.mutex_new", "tynel.sync.rw_mutex_new",
				"tynel.sync.wait_group_new", "tynel.sync.once_new",
				"tynel.sync.semaphore_new", "tynel.sync.atomic_int_new",
				"tynel.sync.atomic_bool_new":
			case "tynel.sync.select_recv":
				if len(e.Args) > 0 {
					argType, err := b.exprType(&e.Args[0], sc)
					if err != nil {
						return nil, errAt(epos, err)
					}
					if info, ok := b.support.byPointer[argType]; ok {
						paramObjID = typeID(info.id)
					}
				}
				if len(e.Args) > 1 {
					fnType, err := b.exprType(&e.Args[1], sc)
					if err != nil {
						return nil, errAt(epos, err)
					}
					if params := fnType.Params(); len(params) > 0 {
						if info, ok := b.support.byPointer[params[0].Type]; ok {
							extraObjID = typeID(info.id)
						}
					}
				}
			case "tynel.sync.select_wait", "tynel.sync.select_try":
				if len(e.Args) > 0 {
					argType, err := b.exprType(&e.Args[0], sc)
					if err != nil {
						return nil, errAt(epos, err)
					}
					if irIsSliceType(argType) {
						if info, ok := b.support.byPointer[argType.Elem()]; ok {
							paramObjID = typeID(info.id)
						}
					}
				}
			default:
				if len(e.Args) > 0 {
					argType, err := b.exprType(&e.Args[0], sc)
					if err != nil {
						return nil, errAt(epos, err)
					}
					if info, ok := b.support.byPointer[argType]; ok {
						paramObjID = typeID(info.id)
					}
				}
			}
			target, err := b.support.syncNativeHelper(b.target, e.Function, e.TypeArgs, paramObjID, extraObjID, e.Type, irDefaultPos())
			if err != nil {
				return nil, errAt(epos, err)
			}
			args := make([]irNode, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc, epos)
				if err != nil {
					return nil, errAt(epos, err)
				}
				args = append(args, a)
			}
			return irNewCall(epos, target.Nname, args), nil
		}
		if _, isNetWrap := netAsyncSupportMap[e.Function]; isNetWrap {
			var paramObjID typeID
			if e.Function == "tynel.net.tcp_accept" || e.Function == "tynel.net.tcp_listener_close" ||
				e.Function == "tynel.net.tcp_read" || e.Function == "tynel.net.tcp_write" ||
				e.Function == "tynel.net.tcp_close" || e.Function == "tynel.net.http_fetch" ||
				e.Function == "tynel.net.http_server_close" {
				if len(e.Args) < 1 {
					return nil, errAtf(epos, "%s 缺少参数", e.Function)
				}
				argType, err := b.exprType(&e.Args[0], sc)
				if err != nil {
					return nil, errAt(epos, err)
				}
				info, ok := b.support.byPointer[argType]
				if !ok {
					return nil, errAtf(epos, "%s 参数不是已知对象类型", e.Function)
				}
				paramObjID = typeID(info.id)
			} else if e.Function == "tynel.net.http_serve" {
				if len(e.Args) < 2 {
					return nil, errAtf(epos, "%s 缺少处理器参数", e.Function)
				}
				argType, err := b.exprType(&e.Args[1], sc)
				if err != nil {
					return nil, errAt(epos, err)
				}
				for fid, ft := range b.support.funcTypes {
					if ft == argType {
						paramObjID = typeID(fid)
						break
					}
				}
				if paramObjID == 0 {
					return nil, errAtf(epos, "%s 处理器参数不是已知函数类型", e.Function)
				}
			}
			target, err := b.support.netAsyncHelper(b.target, e.Function, paramObjID, e.Type, irDefaultPos())
			if err != nil {
				return nil, errAt(epos, err)
			}
			args := make([]irNode, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc, epos)
				if err != nil {
					return nil, errAt(epos, err)
				}
				args = append(args, a)
			}
			return irNewCall(epos, target.Nname, args), nil
		}
		if len(e.TypeArgs) > 0 && strings.HasPrefix(e.Function, "tynel.collections.") {
			// 共享集合助手保持合成位置，避免因首次调用点次序引入位置漂移；
			// 调用点本身（下方 irNewCall）携带真实 TypeScript 位置。
			target, err := b.support.collectionHelper(b.target, e.Function, e.TypeArgs, e.Type, irDefaultPos())
			if err != nil {
				return nil, errAt(epos, err)
			}
			args := make([]irNode, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc, epos)
				if err != nil {
					return nil, errAt(epos, err)
				}
				args = append(args, a)
			}
			return irNewCall(epos, target.Nname, args), nil
		}
		if isJsonFactoryNative(e.Function) {
			target, err := b.support.jsonFactoryHelper(e.Function, e.Type, irDefaultPos())
			if err != nil {
				return nil, errAt(epos, err)
			}
			args := make([]irNode, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc, epos)
				if err != nil {
					return nil, errAt(epos, err)
				}
				args = append(args, a)
			}
			return irNewCall(epos, target.Nname, args), nil
		}
		if e.Function == "tynel.json.parse" || e.Function == "tynel.json.stringify" || e.Function == "tynel.json.stringify_pretty" {
			var paramUnionID typeID
			if e.Function != "tynel.json.parse" {
				if len(e.Args) < 1 {
					return nil, errAtf(epos, "%s 缺少参数", e.Function)
				}
				argType, err := b.exprType(&e.Args[0], sc)
				if err != nil {
					return nil, errAt(epos, err)
				}
				uInfo, ok := b.support.unionByPtr[argType]
				if !ok {
					return nil, errAtf(epos, "%s 参数不是已知 JsonValue 联合类型", e.Function)
				}
				paramUnionID = typeID(uInfo.id)
			}
			target, err := b.support.jsonObjectNativeHelper(e.Function, paramUnionID, e.Type, irDefaultPos())
			if err != nil {
				return nil, errAt(epos, err)
			}
			args := make([]irNode, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc, epos)
				if err != nil {
					return nil, errAt(epos, err)
				}
				args = append(args, a)
			}
			return irNewCall(epos, target.Nname, args), nil
		}
		if e.Function == "tynel.process.get_env" {
			target, err := b.support.optionalStringNativeHelper(e.Function, e.Type, irDefaultPos())
			if err != nil {
				return nil, errAt(epos, err)
			}
			args := make([]irNode, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc, epos)
				if err != nil {
					return nil, errAt(epos, err)
				}
				args = append(args, a)
			}
			return irNewCall(epos, target.Nname, args), nil
		}
		if _, isObjWrap := objectNativeSupportMap[e.Function]; isObjWrap {
			var paramObjTypeID, resultObjTypeID typeID
			if e.Function == "tynel.path.format" || e.Function == "tynel.time.from_utc_date_time" || e.Function == "tynel.process.exec" ||
				e.Function == "tynel.regex.pattern" || e.Function == "tynel.regex.test" || e.Function == "tynel.regex.find" ||
				e.Function == "tynel.regex.find_all" || e.Function == "tynel.regex.replace" || e.Function == "tynel.regex.replace_all" ||
				e.Function == "tynel.regex.split" {
				if len(e.Args) < 1 {
					return nil, errAtf(epos, "%s 缺少参数", e.Function)
				}
				argType, err := b.exprType(&e.Args[0], sc)
				if err != nil {
					return nil, errAt(epos, err)
				}
				info, ok := b.support.byPointer[argType]
				if !ok {
					return nil, errAtf(epos, "%s 参数不是已知对象类型", e.Function)
				}
				paramObjTypeID = typeID(info.id)
			} else if e.Function == "tynel.encoding.query_stringify" {
				if len(e.Args) != 1 {
					return nil, errAtf(epos, "%s 缺少参数", e.Function)
				}
				argType, err := b.exprType(&e.Args[0], sc)
				if err != nil {
					return nil, errAt(epos, err)
				}
				if !irIsSliceType(argType) {
					return nil, errAtf(epos, "%s 参数不是数组类型", e.Function)
				}
				info, ok := b.support.byPointer[argType.Elem()]
				if !ok {
					return nil, errAtf(epos, "%s 参数元素不是已知对象类型", e.Function)
				}
				paramObjTypeID = typeID(info.id)
			}
			if e.Function == "tynel.regex.find_all" {
				resSliceType, err := b.support.typeFor(e.Type)
				if err != nil {
					return nil, errAt(epos, err)
				}
				if !irIsSliceType(resSliceType) {
					return nil, errAtf(epos, "%s 返回类型不是数组", e.Function)
				}
				info, ok := b.support.byPointer[resSliceType.Elem()]
				if !ok {
					return nil, errAtf(epos, "%s 返回数组元素不是已知对象类型", e.Function)
				}
				resultObjTypeID = typeID(info.id)
			} else if e.Function != "tynel.path.format" && e.Function != "tynel.encoding.query_stringify" &&
				e.Function != "tynel.regex.pattern" && e.Function != "tynel.regex.test" &&
				e.Function != "tynel.regex.replace" && e.Function != "tynel.regex.replace_all" &&
				e.Function != "tynel.regex.split" {
				resultObjTypeID = e.Type
			}
			target, err := b.support.objectNativeHelper(e.Function, paramObjTypeID, resultObjTypeID, irDefaultPos())
			if err != nil {
				return nil, errAt(epos, err)
			}
			args := make([]irNode, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc, epos)
				if err != nil {
					return nil, errAt(epos, err)
				}
				args = append(args, a)
			}
			return irNewCall(epos, target.Nname, args), nil
		}
		target, ok := b.support.natives[e.Function]
		if !ok {
			return nil, errAtf(epos, "未知的原生绑定 %q", e.Function)
		}
		args := make([]irNode, 0, len(e.Args))
		for i := range e.Args {
			a, err := b.expr(&e.Args[i], sc, epos)
			if err != nil {
				return nil, errAt(epos, err)
			}
			args = append(args, a)
		}
		return irNewCall(epos, target, args), nil
	case "binary":
		x, err := b.expr(e.Left, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		y, err := b.expr(e.Right, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		if op, ok := binaryOps[e.Operator]; ok {
			return irNewBinary(epos, op, x, y), nil
		}
		var helper *irName
		switch e.Operator {
		case "%":
			helper = b.support.mod
		case "&":
			helper = b.support.bitAnd
		case "|":
			helper = b.support.bitOr
		case "^":
			helper = b.support.bitXor
		case "<<":
			helper = b.support.shl
		case ">>":
			helper = b.support.shr
		case ">>>":
			helper = b.support.ushr
		default:
			return nil, errAtf(epos, "不支持的运算符 %q", e.Operator)
		}
		return irNewCall(epos, helper, []irNode{x, y}), nil
	case "construct":
		return b.constructExpr(e, sc, epos)
	case "instanceof":
		return b.instanceOfExpr(e, sc, epos)
	case "compare":
		leftType, err := b.exprType(e.Left, sc)
		if err != nil {
			return nil, errAt(epos, err)
		}
		x, err := b.expr(e.Left, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		y, err := b.expr(e.Right, sc, epos)
		if err != nil {
			return nil, errAt(epos, err)
		}
		if leftType == b.support.stringType {
			// 字符串按内容比较，不能直接用 Go 的结构体相等：结构体只比较
			// 指针和长度，内容不同但存储相同的情况必须逐 code unit 判断。
			if e.Operator != "===" && e.Operator != "!==" {
				return nil, errAtf(epos, "字符串不支持比较运算符 %q", e.Operator)
			}
			equal := irNewCall(epos, b.support.equal, []irNode{x, y})
			if e.Operator == "!==" {
				return irNewNot(epos, equal), nil
			}
			return equal, nil
		}
		if cinfo, ok := b.support.ctorByPtr[leftType]; ok {
			op, ok := compareOps[e.Operator]
			if !ok {
				return nil, errAtf(epos, "构造器不支持比较运算符 %q", e.Operator)
			}
			return irNewBinary(epos, op, irNewSelector(epos, x, cinfo.metaField), irNewSelector(epos, y, cinfo.metaField)), nil
		}
		op, ok := compareOps[e.Operator]
		if !ok {
			return nil, errAtf(epos, "不支持的比较运算符 %q", e.Operator)
		}
		return irNewBinary(epos, op, x, y), nil
	default:
		return nil, errAtf(epos, "不支持的表达式 op %q", e.Op)
	}
}

// exprType 返回一个 NIR 表达式在 Go 里的类型。局部值、参数和调用的类型
// 从已建好的声明上取；字面量与运算按操作符判断。它只服务于「分配什么类型的
// 局部变量」「调用哪个打印函数」，不重复验证器的工作。
func (b *bodyBuilder) exprType(e *expr, sc *localScope) (*irType, error) {
	switch e.Op {
	case "number", "binary", "unary", "strlen":
		return irTypeFloat64(), nil
	case "bool", "not", "compare":
		return irTypeBool(), nil
	case "string", "concat", "toString":
		return b.support.stringType, nil
	case "len":
		return irTypeFloat64(), nil
	case "is", "instanceof":
		return irTypeBool(), nil
	case "newError":
		return b.support.errorPtrType, nil
	case "errorClassId":
		return irTypeFloat64(), nil
	case "await":
		if e.Type == typeVoid {
			return nil, fmt.Errorf("void await 没有值类型")
		}
		return goType(e.Type, b.support)
	case "promiseResolve", "promiseReject", "promiseAll", "promiseRace", "promiseAllSettled":
		return b.support.promisePtrType, nil
	case "field":
		baseType, err := b.exprType(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		if baseType == b.support.errorPtrType {
			switch e.Name {
			case "name", "message", "stack":
				return b.support.stringType, nil
			default:
				return nil, fmt.Errorf("Error 不支持字段 %q", e.Name)
			}
		}
		if cinfo, ok := b.support.ctorByPtr[baseType]; ok && cinfo.staticsID != 0 {
			sinfo, err := b.support.object(cinfo.staticsID)
			if err != nil {
				return nil, err
			}
			fieldType, ok := sinfo.fieldTypes[e.Name]
			if !ok {
				return nil, fmt.Errorf("构造器类型 id %d 没有静态字段 %q", cinfo.id, e.Name)
			}
			return fieldType, nil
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
	case "global":
		g, ok := b.globals[e.Name]
		if !ok {
			return nil, fmt.Errorf("引用未声明的全局槽位 %q", e.Name)
		}
		return g.Type(), nil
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
	case "invoke", "native", "construct":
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
	if e.Op == "invoke" || e.Op == "native" || e.Op == "await" {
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

// closureStmt 构造 Go 原生闭包函数值：先将每个捕获项物化为当前函数的独立局部值，
// 再通过 irNewClosureFunc / irNewClosureVar 包装对底层提升函数的调用，保持与
// 普通 Go func 完全一致的调用约定与 GC 指针可见性。
func (b *bodyBuilder) closureStmt(s stmt, sc *localScope, spos irPos) (irNode, error) {
	if s.Name == "" || s.Function == "" || len(s.Items) == 0 {
		return nil, errAtf(spos, "closure 缺少 name、function 或 items")
	}
	callee, ok := b.funcs[s.Function]
	if !ok {
		return nil, errAtf(spos, "closure 引用了不存在的函数 %q", s.Function)
	}
	def, ok := b.support.defs[int(s.Type)]
	if !ok || def.Kind != "function" {
		return nil, errAtf(spos, "closure 的类型 id %d 不是 function", s.Type)
	}
	funcType, err := b.support.typeFor(s.Type)
	if err != nil {
		return nil, errAtf(spos, "closure 的函数类型：%w", err)
	}

	// 为闭包构造独立的签名副本，避免 DeclareParams 写回共享 funcType 的 Field.Nname。
	params := make([]*irField, 0, len(def.Params))
	for i, pid := range def.Params {
		pt, err := b.support.typeFor(pid)
		if err != nil {
			return nil, errAtf(spos, "closure 第 %d 个参数类型：%w", i+1, err)
		}
		params = append(params, irNewField(spos, irNewLocalSym(fmt.Sprintf("p%d", i)), pt))
	}
	var results []*irField
	if def.Result != typeVoid {
		rt, err := b.support.typeFor(def.Result)
		if err != nil {
			return nil, errAtf(spos, "closure 返回类型：%w", err)
		}
		results = []*irField{irNewField(spos, nil, rt)}
	}
	sig := irNewSignature(params, results)

	body := make([]irNode, 0, len(s.Items)+1)
	capLocals := make([]*irName, 0, len(s.Items))
	for i := range s.Items {
		ipos := b.resolvePos(s.Items[i].Pos, spos)
		val, err := b.expr(&s.Items[i], sc, ipos)
		if err != nil {
			return nil, errAt(ipos, err)
		}
		typ, err := b.exprType(&s.Items[i], sc)
		if err != nil {
			return nil, errAt(ipos, err)
		}
		capLocal := b.newLocal(fmt.Sprintf("_cap_%d", i), typ, ipos)
		body = append(body, irNewDecl(ipos, capLocal), irNewAssign(ipos, capLocal, val))
		capLocals = append(capLocals, capLocal)
	}

	clo := irNewClosureFunc(spos, sig, b.fn, b.target)
	callArgs := make([]irNode, 0, len(capLocals)+len(def.Params))
	for _, capLocal := range capLocals {
		callArgs = append(callArgs, irNewClosureVar(spos, clo, capLocal))
	}
	for i := 0; i < len(def.Params); i++ {
		callArgs = append(callArgs, clo.Dcl[i])
	}
	call := irNewCall(spos, callee.Nname, callArgs)
	if def.Result == typeVoid {
		clo.Body = []irNode{call, irNewReturn(spos, nil)}
	} else {
		clo.Body = []irNode{irNewReturn(spos, []irNode{call})}
	}
	cloExpr := irTypecheckClosure(clo)

	local := b.newLocal(s.Name, funcType, spos)
	sc.define(s.Name, local)
	body = append(body, irNewAssign(spos, local, cloExpr))
	return irNewBlock(spos, body), nil
}
