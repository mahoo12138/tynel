//go:build tynelgc

package tynel

import "fmt"

// ctorInfo 是一个 NIR constructor 类型在 Go 类型系统里的静态布局：
//   - meta    *tynelClassMeta（不可变类身份与单继承链节点）
//   - ctor0.. func(...) Result（每组构造签名一个强类型 Go 闭包槽位，零反射/零 any）
//   - statics *TynelObj_<Statics>（若声明了静态成员对象类型）
type ctorInfo struct {
	id           int
	structType   *irType
	ptrType      *irType
	metaField    *irSym
	ctorFields   []*irSym
	ctorTypes    []*irType
	sigs         []constructorSignature
	staticsID    typeID
	staticsField *irSym
	staticsType  *irType
}

// constructor 为 NIR constructor 类型采用两阶段具名类型构造 Go 结构体与指针，
// 允许实例对象的 $classDesc 字段与构造器返回类型互递归引用。
func (s *supportSymbols) constructor(id typeID) (*ctorInfo, error) {
	if info, ok := s.ctors[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "constructor" {
		return nil, fmt.Errorf("类型 id %d 不是 constructor 类型", id)
	}
	named := irNewNamedType(irDefaultPos(), irLookupLocalSym(fmt.Sprintf("_tynel_ctor_%d", def.ID)))
	ptrType := irNewPtr(named)
	metaSym := irLookupLocalSym("meta")
	info := &ctorInfo{
		id:         def.ID,
		structType: named,
		ptrType:    ptrType,
		metaField:  metaSym,
		sigs:       def.Signatures,
		staticsID:  def.Statics,
	}
	s.ctors[int(id)] = info
	s.ctorByPtr[ptrType] = info

	fields := []*irField{irNewField(irDefaultPos(), metaSym, s.classMetaPtrType)}
	for i, sig := range def.Signatures {
		params := make([]*irField, 0, len(sig.Params))
		for pi, p := range sig.Params {
			pt, err := goType(p.Type, s)
			if err != nil {
				return nil, fmt.Errorf("构造器类型 id %d 签名 %d 第 %d 个参数：%w", id, i, pi+1, err)
			}
			params = append(params, irNewField(irDefaultPos(), nil, pt))
		}
		rt, err := goType(sig.Result, s)
		if err != nil {
			return nil, fmt.Errorf("构造器类型 id %d 签名 %d 返回值：%w", id, i, err)
		}
		fnType := irNewSignature(params, []*irField{irNewField(irDefaultPos(), nil, rt)})
		sym := irLookupLocalSym(fmt.Sprintf("ctor%d", i))
		fields = append(fields, irNewField(irDefaultPos(), sym, fnType))
		info.ctorFields = append(info.ctorFields, sym)
		info.ctorTypes = append(info.ctorTypes, fnType)
	}
	if def.Statics != 0 {
		stInfo, err := s.object(def.Statics)
		if err != nil {
			return nil, fmt.Errorf("构造器类型 id %d 的 statics：%w", id, err)
		}
		stSym := irLookupLocalSym("statics")
		fields = append(fields, irNewField(irDefaultPos(), stSym, stInfo.ptrType))
		info.staticsField = stSym
		info.staticsType = stInfo.ptrType
	}
	irSetUnderlying(named, irNewStruct(fields))
	return info, nil
}

// classStmt 降级 NIR OpClass：分配不可变 ClassMeta、物化闭包捕获、构造强类型
// 构造器描述符并同步执行 StaticInit（若存在）。
func (b *bodyBuilder) classStmt(s stmt, sc *localScope, spos irPos) (irNode, error) {
	if s.Name == "" {
		return nil, errAtf(spos, "class 缺少 name")
	}
	info, err := b.support.constructor(s.Type)
	if err != nil {
		return nil, errAt(spos, err)
	}

	body := make([]irNode, 0, 8+len(s.Items))

	var parentMeta irNode = irNewNil(spos, b.support.classMetaPtrType)
	if s.Parent != nil {
		pType, err := b.exprType(s.Parent, sc)
		if err != nil {
			return nil, errAt(spos, err)
		}
		pInfo, ok := b.support.ctorByPtr[pType]
		if !ok {
			return nil, errAtf(spos, "class 的 parent 不是 constructor 类型")
		}
		pExpr, err := b.expr(s.Parent, sc, spos)
		if err != nil {
			return nil, errAt(spos, err)
		}
		parentMeta = irNewSelector(spos, pExpr, pInfo.metaField)
	}

	flags := uint32(0)
	if s.Function == "" {
		flags |= 1 // ClassFlagAbstract
	}
	metaLocal := b.newLocal("_cls_meta", b.support.classMetaPtrType, spos)
	body = append(body,
		irNewDecl(spos, metaLocal),
		irNewAssign(spos, metaLocal, irNewCall(spos, b.support.classNewMeta, []irNode{
			irLitUint64(spos, uint64(s.ID)),
			parentMeta,
			irLitUint32(spos, flags),
		})),
	)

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
		capLocal := b.newLocal(fmt.Sprintf("_clscap_%d", i), typ, ipos)
		body = append(body, irNewDecl(ipos, capLocal), irNewAssign(ipos, capLocal, val))
		capLocals = append(capLocals, capLocal)
	}

	local := b.newLocal(s.Name, info.ptrType, spos)
	sc.define(s.Name, local)
	body = append(body,
		irNewAssign(spos, local, irNewAlloc(spos, info.structType)),
		irNewAssign(spos, irNewSelector(spos, local, info.metaField), metaLocal),
	)

	if s.Function != "" {
		callee, ok := b.funcs[s.Function]
		if !ok {
			return nil, errAtf(spos, "class 引用了不存在的构造器函数 %q", s.Function)
		}
		for sigIdx, sig := range info.sigs {
			if sig.Abstract {
				continue
			}
			params := make([]*irField, 0, len(sig.Params))
			for pi, p := range sig.Params {
				pt, err := b.support.typeFor(p.Type)
				if err != nil {
					return nil, errAtf(spos, "class 构造签名 %d 参数 %d：%w", sigIdx, pi+1, err)
				}
				params = append(params, irNewField(spos, irNewLocalSym(fmt.Sprintf("p%d", pi)), pt))
			}
			rt, err := b.support.typeFor(sig.Result)
			if err != nil {
				return nil, errAtf(spos, "class 构造签名 %d 返回值：%w", sigIdx, err)
			}
			cloSig := irNewSignature(params, []*irField{irNewField(spos, nil, rt)})
			clo := irNewClosureFunc(spos, cloSig, b.fn, b.target)
			callArgs := make([]irNode, 0, len(capLocals)+len(sig.Params))
			for _, capLocal := range capLocals {
				callArgs = append(callArgs, irNewClosureVar(spos, clo, capLocal))
			}
			for pi := 0; pi < len(sig.Params); pi++ {
				callArgs = append(callArgs, clo.Dcl[pi])
			}
			call := irNewCall(spos, callee.Nname, callArgs)
			clo.Body = []irNode{irNewReturn(spos, []irNode{call})}
			cloExpr := irTypecheckClosure(clo)
			body = append(body, irNewAssign(spos, irNewSelector(spos, local, info.ctorFields[sigIdx]), cloExpr))
		}
	}

	if info.staticsID != 0 {
		if s.Value != nil {
			sv, err := b.expr(s.Value, sc, spos)
			if err != nil {
				return nil, errAt(spos, err)
			}
			body = append(body, irNewAssign(spos, irNewSelector(spos, local, info.staticsField), sv))
		} else {
			stObj, err := b.support.object(info.staticsID)
			if err != nil {
				return nil, errAt(spos, err)
			}
			body = append(body, irNewAssign(spos, irNewSelector(spos, local, info.staticsField), irNewAlloc(spos, stObj.structType)))
		}
	}

	if s.StaticInit != "" {
		initFn, ok := b.funcs[s.StaticInit]
		if !ok {
			return nil, errAtf(spos, "class 引用了不存在的 staticInit 函数 %q", s.StaticInit)
		}
		initArgs := make([]irNode, 0, 1+len(capLocals))
		initArgs = append(initArgs, local)
		for _, capLocal := range capLocals {
			initArgs = append(initArgs, capLocal)
		}
		body = append(body, irNewCall(spos, initFn.Nname, initArgs))
	}

	return irNewBlock(spos, body), nil
}

// constructExpr 降级 NIR OpConstruct：通过强类型 ctor<sig> 闭包槽位发起构造器调用。
func (b *bodyBuilder) constructExpr(e *expr, sc *localScope, epos irPos) (irNode, error) {
	if e.Callee == nil {
		return nil, errAtf(epos, "construct 缺少 callee")
	}
	calleeType, err := b.exprType(e.Callee, sc)
	if err != nil {
		return nil, errAt(epos, err)
	}
	info, ok := b.support.ctorByPtr[calleeType]
	if !ok {
		return nil, errAtf(epos, "construct 的被构造者不是 constructor 类型")
	}
	if e.Signature < 0 || e.Signature >= len(info.sigs) {
		return nil, errAtf(epos, "construct 的签名索引 %d 越界", e.Signature)
	}
	sig := info.sigs[e.Signature]
	base, err := b.expr(e.Callee, sc, epos)
	if err != nil {
		return nil, errAt(epos, err)
	}
	args := make([]irNode, 0, len(sig.Params))
	for i := range sig.Params {
		if i < len(e.Args) {
			a, err := b.expr(&e.Args[i], sc, epos)
			if err != nil {
				return nil, errAt(epos, err)
			}
			args = append(args, a)
		} else {
			z, err := b.zeroExprForType(sig.Params[i].Type, epos)
			if err != nil {
				return nil, errAt(epos, err)
			}
			args = append(args, z)
		}
	}
	ctorFn := irNewSelector(epos, base, info.ctorFields[e.Signature])
	return irNewCall(epos, ctorFn, args), nil
}

// instanceOfExpr 降级 NIR OpInstanceOf：沿 ClassMeta.Parent 单继承链执行指针身份遍历。
func (b *bodyBuilder) instanceOfExpr(e *expr, sc *localScope, epos irPos) (irNode, error) {
	if e.Left == nil || e.Right == nil {
		return nil, errAtf(epos, "instanceof 缺少 left 或 right")
	}
	leftType, err := b.exprType(e.Left, sc)
	if err != nil {
		return nil, errAt(epos, err)
	}
	rightType, err := b.exprType(e.Right, sc)
	if err != nil {
		return nil, errAt(epos, err)
	}
	rInfo, ok := b.support.ctorByPtr[rightType]
	if !ok {
		return nil, errAtf(epos, "instanceof 的右操作数不是 constructor 类型")
	}
	left, err := b.expr(e.Left, sc, epos)
	if err != nil {
		return nil, errAt(epos, err)
	}
	right, err := b.expr(e.Right, sc, epos)
	if err != nil {
		return nil, errAt(epos, err)
	}
	if lObj, ok := b.support.byPointer[leftType]; ok {
		if descSym, hasDesc := lObj.fields["$classDesc"]; hasDesc {
			descType := lObj.fieldTypes["$classDesc"]
			if descCtor, ok := b.support.ctorByPtr[descType]; ok {
				instMeta := irNewSelector(epos, irNewSelector(epos, left, descSym), descCtor.metaField)
				targetMeta := irNewSelector(epos, right, rInfo.metaField)
				return irNewCall(epos, b.support.classInstanceOf, []irNode{instMeta, targetMeta}), nil
			}
		}
		return irLitBool(epos, false), nil
	}
	return irLitBool(epos, false), nil
}

func (b *bodyBuilder) zeroExprForType(id typeID, pos irPos) (irNode, error) {
	switch int(id) {
	case typeNumber:
		return irLitFloat64(pos, 0), nil
	case typeBool:
		return irLitBool(pos, false), nil
	case typeString:
		return irNewCall(pos, b.support.fromUTF8, []irNode{irLitString(pos, "")}), nil
	}
	t, err := b.support.typeFor(id)
	if err != nil {
		return nil, err
	}
	return irNewNil(pos, t), nil
}
