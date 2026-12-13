package lower

import (
	"fmt"
	"sort"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

type pendingClassVal struct {
	cls          *frontend.Declaration
	globalName   string
	typeID       int
	parentGlobal string
}

// scanFirstClassUsage 扫描模块与声明体，识别：
// 1. 所有 ClassExpression 对应的类 ID（由表达式点按词法作用域降低，不在顶层无捕获批量降低）；
// 2. 哪些具名 DeclClass 被作为一等值引用（供按需生成运行时类描述符全局槽位与 $classDesc）。
func (l *lowerer) scanFirstClassUsage() {
	l.classExprIDs = make(map[int]bool)
	l.classValGlobals = make(map[int]string)
	l.classValTypeID = make(map[int]int)
	l.firstClassDecls = make(map[int]bool)

	var walk func(n *frontend.Node, parent *frontend.Node, childIdx int, inBody bool)
	walk = func(n *frontend.Node, parent *frontend.Node, childIdx int, inBody bool) {
		if n == nil {
			return
		}
		if (n.Kind == "ClassExpression" || (inBody && n.Kind == "ClassDeclaration")) && n.Decl != 0 {
			l.classExprIDs[n.Decl] = true
			l.firstClassDecls[n.Decl] = true
			for _, m := range l.classMembers[n.Decl] {
				if m.Body != nil {
					walk(m.Body, n, 0, true)
				}
			}
		}
		if n.Kind == "Identifier" && n.Target != 0 {
			if cls, ok := l.classesByID[n.Target]; ok {
				isStaticPos := false
				if parent != nil {
					if parent.Kind == "NewExpression" && childIdx == 0 {
						isStaticPos = true
					} else if parent.Kind == "PropertyAccessExpression" && childIdx == 0 {
						isStaticPos = true
					} else if parent.Kind == "BinaryExpression" && parent.Op == "instanceof" && childIdx == 1 {
						isStaticPos = true
					}
				}
				if !isStaticPos {
					l.markFirstClassHierarchy(cls.ID)
				}
			}
		}
		if n.Kind == "MetaProperty" && n.Op == "new.target" && l.currentClass != 0 {
			l.markFirstClassHierarchy(l.currentClass)
		}
		for i := range n.Children {
			walk(&n.Children[i], n, i, inBody)
		}
	}

	walk(l.facts.Module, nil, 0, false)
	for i := range l.facts.Declarations {
		d := &l.facts.Declarations[i]
		if d.Kind == frontend.DeclClass {
			// 检查类构造器内是否使用 new.target
			for _, m := range l.classMembers[d.ID] {
				if m.Body != nil {
					savedCls := l.currentClass
					l.currentClass = d.ID
					walk(m.Body, nil, 0, true)
					l.currentClass = savedCls
				}
			}
			continue
		}
		if d.Body != nil {
			walk(d.Body, nil, 0, true)
		}
	}
}

func (l *lowerer) markFirstClassHierarchy(classID int) {
	if classID == 0 || l.firstClassDecls[classID] {
		return
	}
	rootID := l.classRoot[classID]
	if rootID == 0 {
		rootID = classID
	}
	if sub := l.classSubtree[rootID]; len(sub) > 0 {
		for _, cid := range sub {
			l.firstClassDecls[cid] = true
		}
	} else {
		l.firstClassDecls[classID] = true
	}
}

// classCtorTypeID 为具名类 DeclClass 构造规范的 NIR TypeKindConstructor 类型 ID。
func (l *lowerer) classCtorTypeID(cls *frontend.Declaration) (int, error) {
	if id := l.classValTypeID[cls.ID]; id != 0 {
		return id, nil
	}
	instTypeID, err := l.classObjTypeID(cls)
	if err != nil {
		return 0, err
	}
	ctor := l.findClassConstructorChain(cls.ID)
	var params []nir.ConstructorParam
	if ctor != nil {
		for _, pid := range ctor.Parameters {
			param, ok := l.facts.Declaration(pid)
			if !ok || param.Type == nil {
				return 0, l.fail(cls.Start, "lower.unknown-param", "类 %q 构造器参数 ID %d 缺少类型", cls.Name, pid)
			}
			pID, err := l.types.id(param.Type)
			if err != nil {
				return 0, l.fail(param.Start, "lower.bad-type", "类 %q 构造器参数 %q：%v", cls.Name, param.Name, err)
			}
			if param.HasDefault {
				pID = l.types.unionWithUndefined(pID)
			}
			params = append(params, nir.ConstructorParam{
				Type:       pID,
				Optional:   param.Optional,
				HasDefault: param.HasDefault,
				Rest:       param.Rest,
			})
		}
	} else if l.classIsError[cls.ID] {
		params = append(params, nir.ConstructorParam{
			Type:     l.types.unionWithUndefined(nir.TypeString),
			Optional: true,
		})
	}
	sig := nir.ConstructorSignature{
		Abstract: cls.Abstract,
		Params:   params,
		Result:   instTypeID,
	}
	staticsID := 0
	var staticProps []frontend.Property
	for _, m := range l.classMembers[cls.ID] {
		if m.Kind == frontend.DeclStaticField && m.Type != nil {
			staticProps = append(staticProps, frontend.Property{
				Name:     m.Name,
				Readonly: !m.Mutable,
				Type:     *m.Type,
			})
		}
	}
	if len(staticProps) > 0 {
		sObj := &frontend.Type{Kind: frontend.KindObject, Properties: staticProps}
		sDef, sKey, err := l.types.buildObject(sObj, 0)
		if err != nil {
			return 0, err
		}
		staticsID = l.types.intern(sDef, sKey)
	}
	key := fmt.Sprintf("constructor{%s(", boolPrefix(sig.Abstract, "abs:"))
	for _, p := range sig.Params {
		key += fmt.Sprintf("%d", p.Type)
		if p.Optional {
			key += "?"
		}
		if p.HasDefault {
			key += "="
		}
		if p.Rest {
			key += "..."
		}
		key += ","
	}
	key += fmt.Sprintf(")->%d;", sig.Result)
	if staticsID != 0 {
		key += fmt.Sprintf("statics:%d;", staticsID)
	}
	key += "}"
	id := l.types.intern(nir.TypeDef{
		Kind:       nir.TypeKindConstructor,
		Signatures: []nir.ConstructorSignature{sig},
		Statics:    staticsID,
	}, key)
	l.classValTypeID[cls.ID] = id
	return id, nil
}

func boolPrefix(cond bool, s string) string {
	if cond {
		return s
	}
	return ""
}

// ensureClassValGlobal 为作为一等值使用的具名类按需登记全局构造器槽位 `$cls$<id>$<Name>$val`，
// 并保证基类槽位先于派生类初始化。
func (l *lowerer) ensureClassValGlobal(cls *frontend.Declaration, hintType *frontend.Type) (string, error) {
	if gName, ok := l.classValGlobals[cls.ID]; ok {
		return gName, nil
	}
	var ctorTypeID int
	if hintType != nil {
		if id, err := l.types.id(hintType); err == nil && l.types.isConstructor(id) {
			ctorTypeID = id
		}
	}
	if ctorTypeID == 0 {
		var err error
		ctorTypeID, err = l.classCtorTypeID(cls)
		if err != nil {
			return "", err
		}
	}
	parentGlobal := ""
	if cls.BaseClass != 0 {
		if baseCls := l.classesByID[cls.BaseClass]; baseCls != nil {
			var err error
			parentGlobal, err = l.ensureClassValGlobal(baseCls, nil)
			if err != nil {
				return "", err
			}
		}
	}
	gName := fmt.Sprintf("$cls$%d$%s$val", cls.ID, cls.Name)
	l.classValGlobals[cls.ID] = gName
	l.classValTypeID[cls.ID] = ctorTypeID
	l.reserved[gName] = true
	l.pendingClassVals = append(l.pendingClassVals, pendingClassVal{
		cls:          cls,
		globalName:   gName,
		typeID:       ctorTypeID,
		parentGlobal: parentGlobal,
	})
	return gName, nil
}

// finalizeClassValGlobals 将延迟登记的一等类值全局槽位写入模块 Globals，
// 并在入口/初始化函数最前端按基类优先顺序插入 OpClass + OpSetGlobal 语句。
func (l *lowerer) finalizeClassValGlobals(module *nir.Module, initFn *nir.Function) {
	if len(l.pendingClassVals) == 0 {
		return
	}
	var pre []nir.Stmt
	for _, item := range l.pendingClassVals {
		pos := l.pos(item.cls.Start)
		module.Globals = append(module.Globals, nir.Global{
			Name: item.globalName,
			Type: item.typeID,
			Pos:  pos,
		})
		tmp := l.tempName()
		clsStmt := nir.Stmt{
			Op:   nir.OpClass,
			Name: tmp,
			Type: item.typeID,
			ID:   userErrorClassIDBase + item.cls.ID,
			Pos:  pos,
		}
		if !item.cls.Abstract {
			clsStmt.Function = l.classCtorName(item.cls)
		}
		if item.parentGlobal != "" {
			clsStmt.Parent = &nir.Expr{Op: nir.OpGlobal, Name: item.parentGlobal, Pos: pos}
		}
		pre = append(pre, clsStmt, nir.Stmt{
			Op:    nir.OpSetGlobal,
			Name:  item.globalName,
			Value: localExpr(tmp, pos),
			Pos:   pos,
		})
	}
	initFn.Body = append(pre, initFn.Body...)
}

// lowerDynamicConstruct 降低动态构造器调用 `new Ctor(...args)` 为 nir.OpConstruct。
func (l *lowerer) lowerDynamicConstruct(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	callee := &n.Children[0]
	args := n.Children[1:]
	if callee.Type == nil {
		return nil, nil, l.fail(callee.Start, "lower.bad-type", "动态 new 的目标缺少类型摘要")
	}
	calleeTypeID, err := l.types.id(callee.Type)
	if err != nil {
		return nil, nil, l.fail(callee.Start, "lower.bad-type", "动态 new 的目标：%v", err)
	}
	def := l.types.constructorDef(calleeTypeID)
	if def == nil {
		return nil, nil, l.fail(callee.Start, "lower.unsupported-expr", "new 表达式目标不是构造器类型（实际为 %s）", l.typeLabel(calleeTypeID))
	}

	sigIdx, err := l.selectConstructorSignature(def, args, n.Start)
	if err != nil {
		return nil, nil, err
	}
	sig := &def.Signatures[sigIdx]
	if sig.Abstract {
		return nil, nil, l.fail(n.Start, "lower.abstract-instantiation", "不能实例化抽象构造器类型")
	}

	calleeVal, calleePre, err := l.expr(callee, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	paramIDs := make([]int, len(sig.Params))
	hasDefault := make([]bool, len(sig.Params))
	optional := make([]bool, len(sig.Params))
	restIdx := -1
	for i, p := range sig.Params {
		paramIDs[i] = p.Type
		hasDefault[i] = p.HasDefault
		optional[i] = p.Optional
		if p.Rest {
			restIdx = i
		}
	}
	argExprs, argPre, err := l.lowerCallWithDefaultsAndRest(args, paramIDs, hasDefault, optional, restIdx, sc, depth, n.Start)
	if err != nil {
		return nil, nil, err
	}
	pre := calleePre
	if len(argPre) > 0 {
		calleeTmp := l.tempName()
		pre = append(pre, l.emitTemp(sc, calleeTmp, calleeVal, l.pos(callee.Start), calleeTypeID))
		calleeVal = localExpr(calleeTmp, l.pos(callee.Start))
		pre = append(pre, argPre...)
	}
	return &nir.Expr{
		Op:        nir.OpConstruct,
		Callee:    calleeVal,
		Signature: sigIdx,
		Args:      argExprs,
		Type:      sig.Result,
		Pos:       l.pos(n.Start),
	}, pre, nil
}

// selectConstructorSignature 在多组构造签名中按参数个数与类型选择最匹配的签名索引。
func (l *lowerer) selectConstructorSignature(def *nir.TypeDef, args []frontend.Node, offset int) (int, error) {
	if len(def.Signatures) == 0 {
		return 0, l.fail(offset, "lower.bad-type", "构造器类型没有可用的构造签名")
	}
	bestIdx := -1
	foundAbstract := false
	for i := range def.Signatures {
		sig := &def.Signatures[i]
		minReq := 0
		hasRest := false
		for _, p := range sig.Params {
			if p.Rest {
				hasRest = true
			} else if !p.Optional && !p.HasDefault {
				minReq++
			}
		}
		if len(args) < minReq || (!hasRest && len(args) > len(sig.Params)) {
			continue
		}
		if sig.Abstract {
			foundAbstract = true
			continue
		}
		// 检查所有实参类型是否匹配该签名
		exactMatch := true
		for ai := range args {
			if args[ai].Type == nil {
				exactMatch = false
				break
			}
			gotID, err := l.types.id(args[ai].Type)
			if err != nil {
				exactMatch = false
				break
			}
			var wantID int
			if hasRest && ai >= len(sig.Params)-1 {
				arrDef := l.types.arrayDef(sig.Params[len(sig.Params)-1].Type)
				if arrDef != nil {
					wantID = arrDef.Element
				}
			} else {
				wantID = sig.Params[ai].Type
			}
			if gotID != wantID && !l.types.isUnionMember(wantID, gotID) {
				exactMatch = false
				break
			}
		}
		if exactMatch {
			return i, nil
		}
		if bestIdx < 0 {
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		return bestIdx, nil
	}
	if foundAbstract {
		return 0, l.fail(offset, "lower.abstract-instantiation", "不能实例化抽象构造器类型")
	}
	return 0, l.fail(offset, "lower.bad-arity", "没有匹配 %d 个实参的构造签名", len(args))
}

// lowerDynamicInstanceOf 降低右操作数为动态构造器值的 `lhs instanceof Ctor` 为 nir.OpInstanceOf。
func (l *lowerer) lowerDynamicInstanceOf(n, lhsNode, rhsNode *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if rhsNode.Type == nil {
		return nil, nil, l.fail(rhsNode.Start, "lower.unsupported-expr", "instanceof 右侧缺少类型摘要")
	}
	rhsTypeID, err := l.types.id(rhsNode.Type)
	if err != nil || !l.types.isConstructor(rhsTypeID) {
		return nil, nil, l.fail(rhsNode.Start, "lower.unsupported-expr", "instanceof 右侧不是受支持的类或构造器值")
	}
	lhsReadID, err := l.storageReadType(lhsNode)
	if err != nil {
		return nil, nil, l.fail(lhsNode.Start, "lower.bad-type", "instanceof 左操作数：%v", err)
	}
	lhsVal, pre, err := l.storageValue(lhsNode, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	lhsName := l.tempName()
	pre = append(pre, l.emitTemp(sc, lhsName, lhsVal, l.pos(lhsNode.Start), lhsReadID))
	lhsRef := localExpr(lhsName, l.pos(lhsNode.Start))

	rhsVal, rhsPre, err := l.expr(rhsNode, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	pre = append(pre, rhsPre...)
	rhsName := l.tempName()
	pre = append(pre, l.emitTemp(sc, rhsName, rhsVal, l.pos(rhsNode.Start), rhsTypeID))
	rhsRef := localExpr(rhsName, l.pos(rhsNode.Start))

	pos := l.pos(n.Start)
	if uDef := l.types.unionDef(lhsReadID); uDef != nil {
		var checks []*nir.Expr
		for _, mID := range uDef.Members {
			if !l.types.isObject(mID) && !l.types.isError(mID) {
				continue
			}
			isExpr := &nir.Expr{Op: nir.OpIs, Type: mID, Operand: lhsRef, Pos: pos}
			rightScope := l.childScope(sc, nir.DebugScopePrelude, n)
			unwrappedName := l.tempName()
			l.addTempBinding(rightScope, unwrappedName, mID, pos)
			rightPre := []nir.Stmt{{
				Op:    nir.OpUnwrap,
				Name:  unwrappedName,
				Type:  mID,
				Value: lhsRef,
				Pos:   pos,
			}}
			shortName := l.tempName()
			l.addTempBinding(sc, shortName, nir.TypeBool, pos)
			pre = append(pre, nir.Stmt{
				Op:       nir.OpShort,
				Name:     shortName,
				Operator: "&&",
				Left:     isExpr,
				Right:    rightPre,
				Value: &nir.Expr{
					Op:    nir.OpInstanceOf,
					Left:  localExpr(unwrappedName, pos),
					Right: rhsRef,
					Pos:   pos,
				},
				Pos: pos,
			})
			checks = append(checks, localExpr(shortName, pos))
		}
		if len(checks) == 0 {
			return boolExpr(false, pos), pre, nil
		}
		res, orPre := l.combineOr(checks, sc, n.Start)
		return res, append(pre, orPre...), nil
	}

	if !l.types.isObject(lhsReadID) && !l.types.isError(lhsReadID) {
		return boolExpr(false, pos), pre, nil
	}
	return &nir.Expr{
		Op:    nir.OpInstanceOf,
		Left:  lhsRef,
		Right: rhsRef,
		Pos:   pos,
	}, pre, nil
}

// lowerClassExpression 降低表达式位置的 ClassExpression（含闭包捕获、静态初始化与动态类 ID）：
// 通过前置语句展开（hoisting）生成 OpClass（ID=0），保证条件表达式、数组字面量、
// 函数参数与循环体中的每次求值都严格保持副作用顺序并分配唯一运行时类身份。
func (l *lowerer) lowerClassExpression(n *frontend.Node, outerSc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	cls, ok := l.classesByID[n.Decl]
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.unknown-class", "类表达式引用的类声明 ID %d 不存在", n.Decl)
	}
	var ctorTypeID int
	var err error
	if n.Type != nil {
		if id, terr := l.types.id(n.Type); terr == nil && l.types.isConstructor(id) {
			ctorTypeID = id
		}
	}
	if ctorTypeID == 0 {
		ctorTypeID, err = l.classCtorTypeID(cls)
		if err != nil {
			return nil, nil, err
		}
	}
	ctorDef := l.types.constructorDef(ctorTypeID)
	if ctorDef == nil || len(ctorDef.Signatures) == 0 {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "类表达式 %q 缺少合法的构造器类型", cls.Name)
	}
	instTypeID := ctorDef.Signatures[0].Result
	// 为类表达式实例类型附加隐藏字段 $classDesc，以支持运行时精确 instanceof 身份判定。
	l.types.ensureObjectField(instTypeID, "$classDesc", ctorTypeID)
	cellTypeID := l.types.ctorCellType(ctorTypeID)

	// 收集类表达式体（构造器、实例字段初始化器、静态字段初始化器、static {} 代码块）捕获的自由变量。
	// 类体内部有独立 this，不捕获外层词法 this。
	captures, err := l.analyzeClassExprCaptures(cls, outerSc)
	if err != nil {
		return nil, nil, err
	}

	// 降低类表达式构造器函数（$selfCtorCell 与捕获参数置于形参列表前端）
	ctorFnName := l.allocClassExprFnName(cls.Name, "ctor")
	ctorFn, err := l.lowerClassExprCtor(cls, ctorFnName, instTypeID, cellTypeID, captures)
	if err != nil {
		return nil, nil, err
	}
	l.lifted = append(l.lifted, *ctorFn)

	// 降低类表达式实例方法（无捕获或通过实例字段访问）
	for _, m := range l.classMembers[cls.ID] {
		if m.Kind != frontend.DeclMethod || m.Abstract || len(m.TypeParams) > 0 {
			continue
		}
		mFn, err := l.lowerClassMethod(cls, m)
		if err != nil {
			return nil, nil, err
		}
		l.lifted = append(l.lifted, *mFn)
	}

	// 若类表达式包含静态字段初始化或 static {} 代码块，生成 StaticInit($self, $selfCtorCell, captures...) 函数
	staticInitName := ""
	if l.hasClassStaticInit(cls) {
		staticInitName = l.allocClassExprFnName(cls.Name, "staticInit")
		siFn, err := l.lowerClassExprStaticInit(cls, staticInitName, ctorTypeID, cellTypeID, captures)
		if err != nil {
			return nil, nil, err
		}
		l.lifted = append(l.lifted, *siFn)
	}

	var pre []nir.Stmt
	var parentExpr *nir.Expr
	if cls.BaseClass != 0 {
		if baseCls := l.classesByID[cls.BaseClass]; baseCls != nil {
			baseGlobal, err := l.ensureClassValGlobal(baseCls, nil)
			if err != nil {
				return nil, nil, err
			}
			parentExpr = &nir.Expr{Op: nir.OpGlobal, Name: baseGlobal, Pos: l.pos(n.Start)}
		}
	}

	pos := l.pos(n.Start)
	cellLocal := l.tempName()
	l.addTempBinding(outerSc, cellLocal, cellTypeID, pos)
	pre = append(pre, nir.Stmt{
		Op:   nir.OpAlloc,
		Name: cellLocal,
		Type: cellTypeID,
		Pos:  pos,
	})

	capItems := make([]nir.Expr, 1+len(captures))
	capItems[0] = *localExpr(cellLocal, pos)
	for i, c := range captures {
		capItems[1+i] = *c.valueExpr
	}

	clsLocal := l.tempName()
	l.addTempBinding(outerSc, clsLocal, ctorTypeID, pos)
	pre = append(pre, nir.Stmt{
		Op:         nir.OpClass,
		Name:       clsLocal,
		Type:       ctorTypeID,
		ID:         0, // 动态类表达式：每次求值分配唯一 class_id >= 2^32
		Parent:     parentExpr,
		Function:   ctorFnName,
		StaticInit: staticInitName,
		Items:      capItems,
		Pos:        pos,
	})
	pre = append(pre, nir.Stmt{
		Op:     nir.OpSetField,
		Object: localExpr(cellLocal, pos),
		Name:   "c",
		Value:  localExpr(clsLocal, pos),
		Pos:    pos,
	})
	return localExpr(clsLocal, pos), pre, nil
}

func (l *lowerer) allocClassExprFnName(base, suffix string) string {
	for {
		l.nextArrow++
		name := fmt.Sprintf("$clsexpr_%s_%s_%d", base, suffix, l.nextArrow)
		if !l.reserved[name] {
			l.reserved[name] = true
			return name
		}
	}
}

func (l *lowerer) hasClassStaticInit(cls *frontend.Declaration) bool {
	for _, m := range l.classMembers[cls.ID] {
		if (m.Kind == frontend.DeclStaticField && m.Body != nil) || (m.Kind == frontend.DeclStaticBlock && m.Body != nil) {
			return true
		}
	}
	return false
}

// analyzeClassExprCaptures 收集类表达式所有成员体中引用的外层词法自由变量（不含 this）。
func (l *lowerer) analyzeClassExprCaptures(cls *frontend.Declaration, outerSc *scope) ([]captureItem, error) {
	spanStart, spanEnd := cls.Start, cls.Start+cls.Length
	seenDecl := make(map[int]bool)
	seenArrow := make(map[string]bool)
	usedNames := make(map[string]bool)
	var items []captureItem

	allocCapName := func(base string) string {
		cand := "$cap_" + base
		for i := 2; usedNames[cand] || l.reserved[cand]; i++ {
			cand = fmt.Sprintf("$cap_%s_%d", base, i)
		}
		usedNames[cand] = true
		return cand
	}

	var walk func(x *frontend.Node) error
	walk = func(x *frontend.Node) error {
		if x == nil {
			return nil
		}
		if x.Kind == "Identifier" {
			if x.Target != 0 {
				if decl, ok := l.facts.Declaration(x.Target); ok {
					if decl.Kind == frontend.DeclLocal || decl.Kind == frontend.DeclLet || decl.Kind == frontend.DeclParameter {
						if (decl.Start < spanStart || decl.Start >= spanEnd) && !seenDecl[decl.ID] {
							seenDecl[decl.ID] = true
							item, err := l.captureDecl(decl, allocCapName(decl.Name), outerSc, x.Start)
							if err != nil {
								return err
							}
							items = append(items, item)
						}
					}
				}
			} else if x.Name != "" && !seenArrow[x.Name] {
				if binding, ok := l.lookupEnclosingArrowParam(x.Name); ok {
					seenArrow[x.Name] = true
					items = append(items, captureItem{
						arrowName: x.Name,
						paramName: allocCapName(x.Name),
						typeID:    binding.typeID,
						valueExpr: binding.expr(l.pos(x.Start)),
						pos:       l.pos(x.Start),
					})
				}
			}
		}
		for i := range x.Children {
			if err := walk(&x.Children[i]); err != nil {
				return err
			}
		}
		return nil
	}

	for _, m := range l.classMembers[cls.ID] {
		if m.Body != nil {
			if err := walk(m.Body); err != nil {
				return nil, err
			}
		}
	}
	return items, nil
}

func (l *lowerer) lowerClassExprCtor(cls *frontend.Declaration, fnName string, instTypeID, cellTypeID int, captures []captureItem) (*nir.Function, error) {
	savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels := l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels
	savedClass, savedStatic, savedCtor := l.currentClass, l.inStaticMethod, l.inConstructor
	savedThisName, savedThisParam, savedThisType := l.thisName, l.thisIsParam, l.thisType
	savedArrowBindings := l.arrowParamBindings
	defer func() {
		l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
		l.currentClass, l.inStaticMethod, l.inConstructor = savedClass, savedStatic, savedCtor
		l.thisName, l.thisIsParam, l.thisType = savedThisName, savedThisParam, savedThisType
		l.arrowParamBindings = savedArrowBindings
	}()

	l.loops = nil
	l.nextLoopLabels = nil
	ctor := l.findClassConstructor(cls.ID)
	start, length := cls.Start, cls.Length
	if ctor != nil {
		start, length = ctor.Start, ctor.Length
	}
	fn := &nir.Function{
		Name:   fnName,
		Result: instTypeID,
		Pos:    l.pos(start),
	}
	l.beginDebugFunction(fnName)
	sc := l.rootScope(start, length)
	sc.params = make(map[int]string)

	const selfCtorCellParam = "$selfCtorCell"
	fn.Params = append(fn.Params, nir.Param{Name: selfCtorCellParam, Type: cellTypeID, Pos: l.pos(start)})
	l.addDebugLocal(sc, selfCtorCellParam, selfCtorCellParam, nir.DebugLocalParameter, cellTypeID, l.pos(start), false)

	capArrowBindings := make(map[string]arrowParamBinding)
	for _, capItem := range captures {
		fn.Params = append(fn.Params, nir.Param{Name: capItem.paramName, Type: capItem.typeID, Pos: capItem.pos})
		l.addDebugLocal(sc, capItem.paramName, capItem.paramName, nir.DebugLocalParameter, capItem.typeID, capItem.pos, false)
		if capItem.declID != 0 {
			if capItem.boxed {
				sc.defineBoxed(capItem.declID, boxedBinding{
					name:     capItem.paramName,
					isParam:  true,
					cellType: capItem.typeID,
					elemType: capItem.elemTypeID,
				})
			} else {
				sc.params[capItem.declID] = capItem.paramName
			}
		} else if capItem.arrowName != "" {
			capArrowBindings[capItem.arrowName] = arrowParamBinding{name: capItem.paramName, isLocal: false, typeID: capItem.typeID}
		}
	}
	if len(capArrowBindings) > 0 {
		l.arrowParamBindings = append(l.arrowParamBindings, capArrowBindings)
	}

	type paramEntry struct {
		decl    *frontend.Declaration
		rawName string
		rawType int
		valType int
	}
	var entries []paramEntry
	if ctor != nil {
		for _, id := range ctor.Parameters {
			param, ok := l.facts.Declaration(id)
			if !ok || param.Kind != frontend.DeclParameter {
				l.finishDebugFunction()
				return nil, l.fail(ctor.Start, "lower.unknown-param", "类表达式 %q 构造器参数 ID %d 不存在", cls.Name, id)
			}
			paramID, err := l.types.id(param.Type)
			if err != nil {
				l.finishDebugFunction()
				return nil, l.fail(param.Start, "lower.bad-type", "构造器参数 %q：%v", param.Name, err)
			}
			rawName := param.Name
			rawType := paramID
			if param.HasDefault {
				rawName = l.uniqueRawParamName(param.Name)
				rawType = l.types.unionWithUndefined(paramID)
			}
			fn.Params = append(fn.Params, nir.Param{Name: rawName, Type: rawType, Pos: l.pos(param.Start)})
			if !param.HasDefault && param.Pattern == nil {
				sc.params[id] = rawName
			}
			l.addDebugLocal(sc, rawName, param.Name, nir.DebugLocalParameter, rawType, l.pos(param.Start), false)
			entries = append(entries, paramEntry{decl: param, rawName: rawName, rawType: rawType, valType: paramID})
		}
	}

	thisName := "$this"
	l.reserved[thisName] = true
	l.currentClass = cls.ID
	l.inStaticMethod = false
	l.inConstructor = true
	l.thisName = thisName
	l.thisIsParam = false
	l.thisType = instTypeID
	l.result = instTypeID
	l.inAsync = false

	var body []nir.Stmt
	l.addDebugLocal(sc, thisName, "this", nir.DebugLocalLocal, instTypeID, l.pos(start), false)
	body = append(body, nir.Stmt{
		Op:   nir.OpAlloc,
		Name: thisName,
		Type: instTypeID,
		Pos:  l.pos(start),
	})
	body = append(body, nir.Stmt{
		Op:     nir.OpSetField,
		Object: localExpr(thisName, l.pos(start)),
		Name:   "$classDesc",
		Value: &nir.Expr{
			Op:      nir.OpField,
			Name:    "c",
			Operand: &nir.Expr{Op: nir.OpParam, Name: selfCtorCellParam, Pos: l.pos(start)},
			Pos:     l.pos(start),
		},
		Pos: l.pos(start),
	})

	for _, pe := range entries {
		param := pe.decl
		var valExpr *nir.Expr
		if param.HasDefault {
			targetName := param.Name
			if param.Pattern != nil {
				targetName = l.tempName()
			}
			stmts, err := l.lowerDefaultParamPrologue(pe.rawName, pe.rawType, pe.valType, param.Body, targetName, param.Name, sc, param.Start)
			if err != nil {
				l.finishDebugFunction()
				return nil, err
			}
			body = append(body, stmts...)
			if param.Pattern == nil {
				sc.define(param.ID, targetName, false)
			}
			valExpr = localExpr(targetName, l.pos(param.Start))
		} else {
			valExpr = &nir.Expr{Op: nir.OpParam, Name: pe.rawName, Pos: l.pos(param.Start)}
		}
		if param.Pattern != nil {
			bindStmts, err := l.lowerBindingPattern(param.Pattern, valExpr, pe.valType, sc)
			if err != nil {
				l.finishDebugFunction()
				return nil, err
			}
			body = append(body, bindStmts...)
		}
		if param.ParamProperty {
			body = append(body, nir.Stmt{
				Op:     nir.OpSetField,
				Object: localExpr(thisName, l.pos(param.Start)),
				Name:   param.Name,
				Value:  valExpr,
				Pos:    l.pos(param.Start),
			})
		}
	}

	fieldStmts, err := l.lowerInstanceFieldInits(cls, sc)
	if err != nil {
		l.finishDebugFunction()
		return nil, err
	}
	body = append(body, fieldStmts...)

	if ctor != nil && ctor.Body != nil {
		ctorBody, err := l.blockStmts(ctor.Body, sc)
		if err != nil {
			l.finishDebugFunction()
			return nil, err
		}
		body = append(body, ctorBody...)
	}

	if !nir.BlockReturns(body) {
		body = append(body, nir.Stmt{
			Op:    nir.OpReturn,
			Value: localExpr(thisName, l.pos(start)),
			Pos:   l.pos(start),
		})
	}
	fn.Body = body
	l.finishDebugFunction()
	return fn, nil
}

func (l *lowerer) lowerClassExprStaticInit(cls *frontend.Declaration, fnName string, ctorTypeID, cellTypeID int, captures []captureItem) (*nir.Function, error) {
	savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels := l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels
	savedClass, savedStatic, savedCtor := l.currentClass, l.inStaticMethod, l.inConstructor
	savedThisName, savedThisParam, savedThisType := l.thisName, l.thisIsParam, l.thisType
	savedArrowBindings := l.arrowParamBindings
	defer func() {
		l.restoreFunctionState(savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels)
		l.currentClass, l.inStaticMethod, l.inConstructor = savedClass, savedStatic, savedCtor
		l.thisName, l.thisIsParam, l.thisType = savedThisName, savedThisParam, savedThisType
		l.arrowParamBindings = savedArrowBindings
	}()

	l.loops = nil
	l.nextLoopLabels = nil
	pos := l.pos(cls.Start)
	fn := &nir.Function{
		Name:   fnName,
		Result: nir.TypeVoid,
		Pos:    pos,
	}
	l.beginDebugFunction(fnName)
	sc := l.rootScope(cls.Start, cls.Length)
	sc.params = make(map[int]string)

	selfName := "$self"
	fn.Params = append(fn.Params, nir.Param{Name: selfName, Type: ctorTypeID, Pos: pos})
	l.addDebugLocal(sc, selfName, "this", nir.DebugLocalParameter, ctorTypeID, pos, false)

	const selfCtorCellParam = "$selfCtorCell"
	fn.Params = append(fn.Params, nir.Param{Name: selfCtorCellParam, Type: cellTypeID, Pos: pos})
	l.addDebugLocal(sc, selfCtorCellParam, selfCtorCellParam, nir.DebugLocalParameter, cellTypeID, pos, false)

	capArrowBindings := make(map[string]arrowParamBinding)
	for _, capItem := range captures {
		fn.Params = append(fn.Params, nir.Param{Name: capItem.paramName, Type: capItem.typeID, Pos: capItem.pos})
		l.addDebugLocal(sc, capItem.paramName, capItem.paramName, nir.DebugLocalParameter, capItem.typeID, capItem.pos, false)
		if capItem.declID != 0 {
			if capItem.boxed {
				sc.defineBoxed(capItem.declID, boxedBinding{
					name:     capItem.paramName,
					isParam:  true,
					cellType: capItem.typeID,
					elemType: capItem.elemTypeID,
				})
			} else {
				sc.params[capItem.declID] = capItem.paramName
			}
		} else if capItem.arrowName != "" {
			capArrowBindings[capItem.arrowName] = arrowParamBinding{name: capItem.paramName, isLocal: false, typeID: capItem.typeID}
		}
	}
	if len(capArrowBindings) > 0 {
		l.arrowParamBindings = append(l.arrowParamBindings, capArrowBindings)
	}

	l.currentClass = cls.ID
	l.inStaticMethod = true
	l.inConstructor = false
	l.thisName = selfName
	l.thisIsParam = true
	l.thisType = ctorTypeID
	l.result = nir.TypeVoid
	l.inAsync = false

	var body []nir.Stmt
	for _, m := range l.classMembers[cls.ID] {
		switch m.Kind {
		case frontend.DeclStaticField:
			if m.Body == nil {
				continue
			}
			wantID, err := l.valueTypeID(m.Type)
			if err != nil {
				l.finishDebugFunction()
				return nil, l.fail(m.Start, "lower.bad-type", "静态字段 %s.%s：%v", cls.Name, m.Name, err)
			}
			val, pre, err := l.valueAs(m.Body, wantID, "静态字段 "+cls.Name+"."+m.Name, sc, 1)
			if err != nil {
				l.finishDebugFunction()
				return nil, err
			}
			body = append(body, pre...)
			body = append(body, nir.Stmt{
				Op:     nir.OpSetField,
				Object: &nir.Expr{Op: nir.OpParam, Name: selfName, Pos: l.pos(m.Start)},
				Name:   m.Name,
				Value:  val,
				Pos:    l.pos(m.Start),
			})
		case frontend.DeclStaticBlock:
			if m.Body == nil {
				continue
			}
			stmts, err := l.blockStmts(m.Body, l.childScope(sc, nir.DebugScopeBranch, m.Body))
			if err != nil {
				l.finishDebugFunction()
				return nil, err
			}
			body = append(body, stmts...)
		}
	}
	if !nir.BlockReturns(body) {
		body = append(body, nir.Stmt{Op: nir.OpReturn, Pos: pos})
	}
	fn.Body = body
	l.finishDebugFunction()
	return fn, nil
}

// classUsesClassValStatics 报告具名一等类是否应将静态字段统一存储于其构造器描述符的 .statics 字段中，
// 以确保 Foo.x 与 CtorRef.x 共享同一份运行时存储槽位。
func (l *lowerer) classUsesClassValStatics(cls *frontend.Declaration) bool {
	if cls == nil || !l.firstClassDecls[cls.ID] || l.classExprIDs[cls.ID] {
		return false
	}
	for _, m := range l.classMembers[cls.ID] {
		if m.Kind == frontend.DeclStaticField {
			return true
		}
	}
	return false
}

// lowerMetaProperty 降低 new.target 元属性。
// 在类构造器外部（普通函数/方法内）直接折叠为 undefined；
// 对于存在继承层次的类构造器，按运行时 $this.$classId 精确分发到最派生具体子类的构造器描述符。
func (l *lowerer) lowerMetaProperty(n *frontend.Node, sc *scope) (*nir.Expr, []nir.Stmt, error) {
	if n.Op != "new.target" && n.Name != "new.target" {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "不支持的 MetaProperty %q", n.Name)
	}
	if !l.inConstructor || l.currentClass == 0 {
		undef := &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(n.Start)}
		if n.Type != nil {
			if wantID, err := l.types.id(n.Type); err == nil && l.types.isUnionMember(wantID, nir.TypeUndefined) {
				return l.wrapValue(undef, wantID, n.Start, sc, nil)
			}
		}
		return undef, nil, nil
	}
	cls := l.classesByID[l.currentClass]
	if cls == nil {
		return nil, nil, l.fail(n.Start, "lower.unknown-class", "找不到 new.target 所在的类声明")
	}
	gName, err := l.ensureClassValGlobal(cls, n.Type)
	if err != nil {
		return nil, nil, err
	}
	pos := l.pos(n.Start)
	baseExpr := &nir.Expr{Op: nir.OpGlobal, Name: gName, Pos: pos}
	if !l.isHierarchyClass(cls.ID) || l.thisName == "" {
		return baseExpr, nil, nil
	}
	baseTypeID := l.classValTypeID[cls.ID]
	var subCases []struct {
		classID int
		gName   string
	}
	for _, subID := range l.classSubtree[cls.ID] {
		if subID == cls.ID {
			continue
		}
		subCls := l.classesByID[subID]
		if subCls == nil || subCls.Abstract {
			continue
		}
		subGlobal, err := l.ensureClassValGlobal(subCls, nil)
		if err != nil {
			return nil, nil, err
		}
		if l.classValTypeID[subID] != baseTypeID {
			continue
		}
		subCases = append(subCases, struct {
			classID int
			gName   string
		}{classID: subID, gName: subGlobal})
	}
	if len(subCases) == 0 {
		return baseExpr, nil, nil
	}
	cidTmp := l.tempName()
	cidRead := &nir.Expr{
		Op:      nir.OpField,
		Name:    "$classId",
		Operand: l.thisExpr(n.Start),
		Pos:     pos,
	}
	pre := []nir.Stmt{l.emitTemp(sc, cidTmp, cidRead, pos, nir.TypeNumber)}
	res := baseExpr
	for _, scase := range subCases {
		selTmp := l.tempName()
		l.addTempBinding(sc, selTmp, baseTypeID, pos)
		pre = append(pre, nir.Stmt{
			Op:   nir.OpSelect,
			Name: selTmp,
			Cond: &nir.Expr{
				Op:       nir.OpCompare,
				Operator: "===",
				Left:     localExpr(cidTmp, pos),
				Right:    numberExpr(float64(scase.classID), pos),
				Pos:      pos,
			},
			ThenValue: &nir.Expr{Op: nir.OpGlobal, Name: scase.gName, Pos: pos},
			ElseValue: res,
			Type:      baseTypeID,
			Pos:       pos,
		})
		res = localExpr(selTmp, pos)
	}
	return res, pre, nil
}

// tryConstructorStaticRead 尝试降低构造器值（TypeKindConstructor）上的静态字段读取为 OpField。
func (l *lowerer) tryConstructorStaticRead(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if n.Kind != "PropertyAccessExpression" || n.Op == "?." || len(n.Children) != 1 || n.Name == "" {
		return nil, nil, false, nil
	}
	base := &n.Children[0]
	if base.Type == nil {
		return nil, nil, false, nil
	}
	baseID, err := l.types.id(base.Type)
	if err != nil {
		return nil, nil, false, nil
	}
	cdef := l.types.constructorDef(baseID)
	if cdef == nil || cdef.Statics == 0 {
		return nil, nil, false, nil
	}
	sdef := l.types.objectDef(cdef.Statics)
	if sdef == nil {
		return nil, nil, false, nil
	}
	found := false
	for i := range sdef.Properties {
		if sdef.Properties[i].Name == n.Name {
			found = true
			break
		}
	}
	if !found {
		return nil, nil, false, nil
	}
	baseVal, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	return &nir.Expr{Op: nir.OpField, Name: n.Name, Operand: baseVal, Pos: l.pos(n.Start)}, pre, true, nil
}

// tryConstructorStaticWrite 尝试降低构造器值（TypeKindConstructor）上的静态字段写入为 OpSetField。
func (l *lowerer) tryConstructorStaticWrite(n, target, rhs *frontend.Node, sc *scope) ([]nir.Stmt, bool, error) {
	if target == nil || target.Kind != "PropertyAccessExpression" || target.Op == "?." || len(target.Children) != 1 || target.Name == "" {
		return nil, false, nil
	}
	base := &target.Children[0]
	if base.Type == nil {
		return nil, false, nil
	}
	baseID, err := l.types.id(base.Type)
	if err != nil {
		return nil, false, nil
	}
	cdef := l.types.constructorDef(baseID)
	if cdef == nil || cdef.Statics == 0 {
		return nil, false, nil
	}
	sdef := l.types.objectDef(cdef.Statics)
	if sdef == nil {
		return nil, false, nil
	}
	var prop *nir.TypeProperty
	for i := range sdef.Properties {
		if sdef.Properties[i].Name == target.Name {
			prop = &sdef.Properties[i]
			break
		}
	}
	if prop == nil {
		return nil, false, nil
	}
	baseVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return nil, true, err
	}
	baseName := l.tempName()
	pre = append(pre, l.emitTemp(sc, baseName, baseVal, l.pos(base.Start), baseID))
	val, valPre, err := l.valueAs(rhs, prop.Type, "赋值右侧", sc, 1)
	if err != nil {
		return nil, true, err
	}
	pre = append(pre, valPre...)
	return append(pre, nir.Stmt{
		Op:     nir.OpSetField,
		Object: localExpr(baseName, l.pos(base.Start)),
		Name:   prop.Name,
		Value:  val,
		Pos:    l.pos(n.Start),
	}), true, nil
}

// sortedFirstClassIDs 返回稳定排序的一等类 ID（用于调试或确定性遍历）。
func (l *lowerer) sortedFirstClassIDs() []int {
	ids := make([]int, 0, len(l.firstClassDecls))
	for id := range l.firstClassDecls {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids
}
