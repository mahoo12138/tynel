package lower

import (
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func (l *lowerer) findClassAccessor(classID int, name, accessor string, isStatic bool) *frontend.Declaration {
	for _, m := range l.classMembers[classID] {
		if m.Kind == frontend.DeclMethod && m.Accessor == accessor && m.Static == isStatic && m.Name == name {
			return m
		}
	}
	return nil
}

func (l *lowerer) findClassAccessorChain(classID int, name, accessor string, isStatic bool) (*frontend.Declaration, *frontend.Declaration) {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		cls := l.classesByID[cur]
		if cls == nil {
			return nil, nil
		}
		if m := l.findClassAccessor(cur, name, accessor, isStatic); m != nil {
			return cls, m
		}
		cur = cls.BaseClass
	}
	return nil, nil
}

func (l *lowerer) resolveReceiverClass(base *frontend.Node, resolvedBase *frontend.Type) *frontend.Declaration {
	if base != nil && base.Kind == "ThisKeyword" && l.currentClass != 0 && !l.inStaticMethod {
		return l.classesByID[l.currentClass]
	}
	if resolvedBase != nil && resolvedBase.Kind == frontend.KindObject {
		if resolvedBase.Name != "" {
			if cands := l.classByName[resolvedBase.Name]; len(cands) > 0 {
				return cands[0]
			}
		}
		for i := range resolvedBase.Properties {
			pName := resolvedBase.Properties[i].Name
			if !strings.HasPrefix(pName, "$priv$") {
				continue
			}
			for cid := range l.classExprIDs {
				for _, m := range l.classMembers[cid] {
					if m.Kind == frontend.DeclField && m.Name == pName {
						return l.classesByID[cid]
					}
				}
			}
		}
	}
	return nil
}

func (l *lowerer) resolvedBaseTypeForNode(base *frontend.Node) *frontend.Type {
	if base == nil || base.Type == nil {
		return nil
	}
	resolved := l.facts.ResolveType(base.Type)
	if len(l.types.subst) > 0 && l.facts.ContainsTypeParameter(resolved) {
		if sub, err := l.substituteCurrent(resolved); err == nil && sub != nil {
			resolved = l.facts.ResolveType(sub)
		}
	}
	return resolved
}

func (l *lowerer) findInstanceAccessor(base *frontend.Node, resolvedBase *frontend.Type, name, accessor string) (*frontend.Declaration, *frontend.Declaration, *frontend.Declaration) {
	recvCls := l.resolveReceiverClass(base, resolvedBase)
	if recvCls == nil {
		return nil, nil, nil
	}
	ownerCls, acc := l.findClassAccessorChain(recvCls.ID, name, accessor, false)
	if ownerCls == nil || acc == nil {
		return nil, nil, nil
	}
	return recvCls, ownerCls, acc
}

// ancestorClassSubst 沿继承链从 startCls 走到 targetClassID，组合每一层的 BaseTypeArgs 替换表。
func (l *lowerer) ancestorClassSubst(startCls *frontend.Declaration, targetClassID int, initialSubst map[string]frontend.Type) map[string]frontend.Type {
	cur := startCls
	curSubst := initialSubst
	visited := make(map[int]bool)
	for cur != nil && !visited[cur.ID] {
		visited[cur.ID] = true
		if cur.ID == targetClassID {
			return curSubst
		}
		if cur.BaseClass == 0 {
			break
		}
		parent := l.classesByID[cur.BaseClass]
		if parent == nil {
			break
		}
		var nextSubst map[string]frontend.Type
		if len(parent.TypeParams) > 0 && len(cur.BaseTypeArgs) == len(parent.TypeParams) {
			nextSubst = make(map[string]frontend.Type, len(parent.TypeParams))
			for i, tp := range parent.TypeParams {
				arg := cur.BaseTypeArgs[i]
				if len(curSubst) > 0 {
					if sub := substitutePartialLower(&arg, curSubst); sub != nil {
						arg = *sub
					}
				}
				nextSubst[tp] = arg
			}
		}
		cur = parent
		curSubst = nextSubst
	}
	return curSubst
}

// resolveInheritedMethodSubst 计算派生类接收者（recvCls）上调用祖先类（ownerCls）方法/访问器时的替换表与类型 ID。
func (l *lowerer) resolveInheritedMethodSubst(recvCls, ownerCls, meth *frontend.Declaration, resolvedBase *frontend.Type, args []frontend.Node, callRes *frontend.Type, offset int) (map[string]frontend.Type, []int, error) {
	var recvSubst map[string]frontend.Type
	if recvCls != nil && len(recvCls.TypeParams) > 0 {
		if resolvedBase != nil && len(resolvedBase.TypeArgs) == len(recvCls.TypeParams) {
			recvSubst = make(map[string]frontend.Type, len(recvCls.TypeParams))
			for i, tp := range recvCls.TypeParams {
				recvSubst[tp] = resolvedBase.TypeArgs[i]
			}
		} else if len(l.types.subst) > 0 {
			recvSubst = make(map[string]frontend.Type, len(recvCls.TypeParams))
			for _, tp := range recvCls.TypeParams {
				if v, ok := l.types.subst[tp]; ok {
					recvSubst[tp] = v
				}
			}
		}
	}
	subst := l.ancestorClassSubst(recvCls, ownerCls.ID, recvSubst)
	if subst == nil {
		subst = make(map[string]frontend.Type)
	}
	// 若方法本身也带泛型参数，再从实参和返回类型推导。
	if len(meth.TypeParams) > 0 {
		params := make([]frontend.Type, 0, len(meth.Parameters))
		actuals := make([]frontend.Type, 0, len(args))
		for i, pid := range meth.Parameters {
			if i >= len(args) {
				break
			}
			p, ok := l.facts.Declaration(pid)
			if !ok || p.Type == nil || args[i].Type == nil {
				continue
			}
			pt := substitutePartialLower(p.Type, subst)
			at := args[i].Type
			if len(l.types.subst) > 0 && l.facts.ContainsTypeParameter(at) {
				if sub, err := l.substituteCurrent(at); err == nil && sub != nil {
					at = sub
				}
			}
			params = append(params, *pt)
			actuals = append(actuals, *at)
		}
		if len(params) > 0 {
			if inferred, ok := l.facts.InferTypeParams(params, actuals); ok {
				for k, v := range inferred {
					if _, exists := subst[k]; !exists {
						subst[k] = v
					}
				}
			}
		}
		if callRes != nil && meth.Result != nil {
			resActual := callRes
			if len(l.types.subst) > 0 && l.facts.ContainsTypeParameter(resActual) {
				if sub, err := l.substituteCurrent(resActual); err == nil && sub != nil {
					resActual = sub
				}
			}
			rt := substitutePartialLower(meth.Result, subst)
			if inferred, ok := l.facts.InferTypeParams([]frontend.Type{*rt}, []frontend.Type{*resActual}); ok {
				for k, v := range inferred {
					if _, exists := subst[k]; !exists {
						subst[k] = v
					}
				}
			}
		}
	}
	allParams := make([]string, 0, len(ownerCls.TypeParams)+len(meth.TypeParams))
	allParams = append(allParams, ownerCls.TypeParams...)
	allParams = append(allParams, meth.TypeParams...)
	typeIDs := make([]int, len(allParams))
	for i, tp := range allParams {
		actual, ok := subst[tp]
		if !ok {
			return nil, nil, l.fail(offset, "lower.bad-type", "无法确定泛型基类方法 %s.%s 的类型参数 %q", ownerCls.Name, meth.Name, tp)
		}
		id, err := l.types.id(&actual)
		if err != nil {
			return nil, nil, l.fail(offset, "lower.bad-type", "泛型基类方法 %s.%s 类型实参 %q：%v", ownerCls.Name, meth.Name, tp, err)
		}
		typeIDs[i] = id
	}
	return subst, typeIDs, nil
}

// instantiateClassMethodOnRecv 以指定的接收者类型 recvTypeID 单态化基类（或泛型类）的方法/访问器。
func (l *lowerer) instantiateClassMethodOnRecv(recvCls, ownerCls, meth *frontend.Declaration, subst map[string]frontend.Type, recvTypeID int, typeIDs []int, offset int) (*genericInstance, error) {
	key := fmt.Sprintf("cls-meth-recv:%d:%d:%d", ownerCls.ID, meth.ID, recvTypeID)
	for _, id := range typeIDs {
		key += fmt.Sprintf(":%d", id)
	}
	if inst, ok := l.genericInstances[key]; ok {
		return inst, nil
	}
	if l.genericDepth >= maxGenericInstantiationDepth {
		return nil, l.failSource(offset, "lower.generic-recursion-limit", "泛型方法 %s.%s 递归单态化深度超过上限 %d", ownerCls.Name, meth.Name, maxGenericInstantiationDepth)
	}
	if len(l.genericInstances) >= maxGenericInstances {
		return nil, l.failSource(offset, "lower.generic-recursion-limit", "单态化泛型实例总数超过上限 %d（触发点：方法 %s.%s）", maxGenericInstances, ownerCls.Name, meth.Name)
	}
	nameIDs := append([]int{recvTypeID}, typeIDs...)
	name := l.instanceName(l.classMethodName(ownerCls, meth), nameIDs)
	inst := &genericInstance{name: name}
	l.genericInstances[key] = inst

	savedSubst := l.types.subst
	savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels := l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels
	savedSnapshot, savedModule, savedInit := l.snapshot, l.currentModule, l.inInit
	savedArrows, savedArrowLocals, savedArrowBindings := l.arrowParams, l.arrowParamLocals, l.arrowParamBindings
	l.genericDepth++
	defer func() {
		l.genericDepth--
		l.types.subst = savedSubst
		l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels = savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels
		l.snapshot, l.currentModule, l.inInit = savedSnapshot, savedModule, savedInit
		l.arrowParams, l.arrowParamLocals, l.arrowParamBindings = savedArrows, savedArrowLocals, savedArrowBindings
	}()

	l.types.subst = subst
	l.inInit = false
	l.arrowParams = nil
	l.arrowParamLocals = nil
	l.arrowParamBindings = nil

	fn, err := l.lowerClassMethodNamedWithThis(ownerCls, meth, name, recvTypeID)
	if err != nil {
		return nil, err
	}
	inst.fn = fn
	l.lifted = append(l.lifted, *fn)
	return inst, nil
}

// instantiateBaseClassInit 为派生类构造器中的 super(...) 生成泛型基类初始化函数：
// `$base_init$...($this: recvTypeID, baseParams...): void`。
func (l *lowerer) instantiateBaseClassInit(subCls, baseCls *frontend.Declaration, baseSubst map[string]frontend.Type, recvTypeID int, offset int) (*genericInstance, error) {
	typeIDs := make([]int, len(baseCls.TypeParams))
	for i, tp := range baseCls.TypeParams {
		actual, ok := baseSubst[tp]
		if !ok {
			return nil, l.fail(offset, "lower.bad-type", "无法确定泛型基类 %q 的类型参数 %q", baseCls.Name, tp)
		}
		id, err := l.types.id(&actual)
		if err != nil {
			return nil, l.fail(offset, "lower.bad-type", "泛型基类 %q 类型实参 %q：%v", baseCls.Name, tp, err)
		}
		typeIDs[i] = id
	}
	key := fmt.Sprintf("base-init:%d:%d", baseCls.ID, recvTypeID)
	for _, id := range typeIDs {
		key += fmt.Sprintf(":%d", id)
	}
	if inst, ok := l.genericInstances[key]; ok {
		return inst, nil
	}
	if l.genericDepth >= maxGenericInstantiationDepth {
		return nil, l.failSource(offset, "lower.generic-recursion-limit", "泛型基类 %q 递归单态化深度超过上限 %d", baseCls.Name, maxGenericInstantiationDepth)
	}
	if len(l.genericInstances) >= maxGenericInstances {
		return nil, l.failSource(offset, "lower.generic-recursion-limit", "单态化泛型实例总数超过上限 %d（触发点：基类 %q）", maxGenericInstances, baseCls.Name)
	}
	nameIDs := append([]int{recvTypeID}, typeIDs...)
	name := l.instanceName(l.classInitName(baseCls), nameIDs)
	inst := &genericInstance{name: name}
	l.genericInstances[key] = inst

	savedSubst := l.types.subst
	savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels := l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels
	savedSnapshot, savedModule, savedInit := l.snapshot, l.currentModule, l.inInit
	savedArrows, savedArrowLocals, savedArrowBindings := l.arrowParams, l.arrowParamLocals, l.arrowParamBindings
	savedClass, savedStatic, savedCtor := l.currentClass, l.inStaticMethod, l.inConstructor
	savedThisName, savedThisParam, savedThisType := l.thisName, l.thisIsParam, l.thisType
	l.genericDepth++
	defer func() {
		l.genericDepth--
		l.types.subst = savedSubst
		l.result, l.inAsync, l.debugFn, l.nextScope, l.loops, l.nextLoopLabels = savedResult, savedAsync, savedDebug, savedScope, savedLoops, savedLabels
		l.snapshot, l.currentModule, l.inInit = savedSnapshot, savedModule, savedInit
		l.arrowParams, l.arrowParamLocals, l.arrowParamBindings = savedArrows, savedArrowLocals, savedArrowBindings
		l.currentClass, l.inStaticMethod, l.inConstructor = savedClass, savedStatic, savedCtor
		l.thisName, l.thisIsParam, l.thisType = savedThisName, savedThisParam, savedThisType
	}()

	l.types.subst = baseSubst
	l.inInit = false
	l.arrowParams = nil
	l.arrowParamLocals = nil
	l.arrowParamBindings = nil
	l.loops = nil
	l.nextLoopLabels = nil
	l.currentModule = baseCls.Module
	if snapshot := l.snapshots[baseCls.Module]; snapshot != nil {
		l.snapshot = snapshot
	}

	ctor := l.findClassConstructor(baseCls.ID)
	start, length := baseCls.Start, baseCls.Length
	if ctor != nil {
		start, length = ctor.Start, ctor.Length
	}
	l.reserved[name] = true
	fn := &nir.Function{
		Name:   name,
		Result: nir.TypeVoid,
		Pos:    l.pos(start),
	}
	l.beginDebugFunction(name)
	sc := l.rootScope(start, length)
	sc.params = make(map[int]string)

	thisName := "$this"
	l.reserved[thisName] = true
	fn.Params = append(fn.Params, nir.Param{Name: thisName, Type: recvTypeID, Pos: l.pos(start)})
	l.addDebugLocal(sc, thisName, "this", nir.DebugLocalParameter, recvTypeID, l.pos(start), false)

	if ctor != nil && ctor.Body != nil {
		l.collectBoxedDecls(ctor.Body)
	}
	for _, m := range l.classMembers[baseCls.ID] {
		if m.Kind == frontend.DeclField && m.Body != nil {
			l.collectBoxedDecls(m.Body)
		}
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
				return nil, l.fail(ctor.Start, "lower.unknown-param", "基类 %q 构造器参数 ID %d 不存在", baseCls.Name, id)
			}
			paramID, err := l.types.id(param.Type)
			if err != nil {
				return nil, l.fail(param.Start, "lower.bad-type", "基类构造器参数 %q：%v", param.Name, err)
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

	l.currentClass = baseCls.ID
	l.inStaticMethod = false
	l.inConstructor = true
	l.thisName = thisName
	l.thisIsParam = true
	l.thisType = recvTypeID
	l.result = nir.TypeVoid

	var body []nir.Stmt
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
				return nil, err
			}
			body = append(body, bindStmts...)
		}
		if param.ParamProperty {
			body = append(body, nir.Stmt{
				Op:     nir.OpSetField,
				Object: l.thisExpr(param.Start),
				Name:   param.Name,
				Value:  valExpr,
				Pos:    l.pos(param.Start),
			})
		}
	}

	if baseCls.BaseClass != 0 && ctor != nil && ctor.Body != nil {
		superIdx := -1
		for i := range ctor.Body.Children {
			if isSuperCallStmt(&ctor.Body.Children[i]) {
				superIdx = i
				break
			}
		}
		if superIdx >= 0 {
			for i := 0; i < superIdx; i++ {
				stmts, err := l.statement(&ctor.Body.Children[i], sc)
				if err != nil {
					return nil, err
				}
				body = append(body, stmts...)
			}
			superStmts, err := l.lowerGenericBaseSuperInit(baseCls, &ctor.Body.Children[superIdx].Children[0], sc)
			if err != nil {
				return nil, err
			}
			body = append(body, superStmts...)
			fieldStmts, err := l.lowerInstanceFieldInits(baseCls, sc)
			if err != nil {
				return nil, err
			}
			body = append(body, fieldStmts...)
			for i := superIdx + 1; i < len(ctor.Body.Children); i++ {
				stmts, err := l.statement(&ctor.Body.Children[i], sc)
				if err != nil {
					return nil, err
				}
				body = append(body, stmts...)
			}
		} else {
			fieldStmts, err := l.lowerInstanceFieldInits(baseCls, sc)
			if err != nil {
				return nil, err
			}
			body = append(body, fieldStmts...)
			ctorBody, err := l.blockStmts(ctor.Body, sc)
			if err != nil {
				return nil, err
			}
			body = append(body, ctorBody...)
		}
	} else {
		fieldStmts, err := l.lowerInstanceFieldInits(baseCls, sc)
		if err != nil {
			return nil, err
		}
		body = append(body, fieldStmts...)
		if ctor != nil && ctor.Body != nil {
			ctorBody, err := l.blockStmts(ctor.Body, sc)
			if err != nil {
				return nil, err
			}
			body = append(body, ctorBody...)
		}
	}

	if !nir.BlockReturns(body) {
		body = append(body, nir.Stmt{Op: nir.OpReturn, Pos: l.pos(start)})
	}
	fn.Body = body
	l.finishDebugFunction()
	inst.fn = fn
	l.lifted = append(l.lifted, *fn)
	return inst, nil
}

func (l *lowerer) lowerGenericBaseSuperInit(cls *frontend.Declaration, call *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	baseCls := l.classesByID[cls.BaseClass]
	if baseCls == nil {
		return nil, l.fail(call.Start, "lower.unknown-callee", "派生类 %q 找不到基类声明", cls.Name)
	}
	baseSubst := l.ancestorClassSubst(cls, baseCls.ID, l.types.subst)
	initInst, err := l.instantiateBaseClassInit(cls, baseCls, baseSubst, l.thisType, call.Start)
	if err != nil {
		return nil, err
	}
	args := call.Children[1:]
	paramIDs := make([]int, len(initInst.fn.Params)-1)
	for i := 1; i < len(initInst.fn.Params); i++ {
		paramIDs[i-1] = initInst.fn.Params[i].Type
	}
	argExprs, pre, err := l.callArguments(args, paramIDs, sc, 1)
	if err != nil {
		return nil, err
	}
	allArgs := make([]nir.Expr, 0, len(argExprs)+1)
	allArgs = append(allArgs, *l.thisExpr(call.Start))
	allArgs = append(allArgs, argExprs...)
	pre = append(pre, nir.Stmt{
		Op: nir.OpDiscard,
		Value: &nir.Expr{
			Op:       nir.OpCall,
			Function: initInst.name,
			Args:     allArgs,
			Pos:      l.pos(call.Start),
		},
		Pos: l.pos(call.Start),
	})
	return pre, nil
}

func (l *lowerer) resolveAccessorFnName(recvCls, ownerCls, acc *frontend.Declaration, resolvedBase *frontend.Type, recvTypeID int, offset int) (string, int, int, error) {
	if len(ownerCls.TypeParams) > 0 {
		subst, typeIDs, err := l.resolveInheritedMethodSubst(recvCls, ownerCls, acc, resolvedBase, nil, nil, offset)
		if err != nil {
			return "", 0, 0, err
		}
		var inst *genericInstance
		if acc.Static {
			inst, err = l.instantiateClassMethod(ownerCls, acc, subst, typeIDs, offset)
		} else {
			inst, err = l.instantiateClassMethodOnRecv(recvCls, ownerCls, acc, subst, recvTypeID, typeIDs, offset)
		}
		if err != nil {
			return "", 0, 0, err
		}
		paramType := 0
		if acc.Accessor == "set" {
			idx := 1
			if acc.Static {
				idx = 0
			}
			if idx < len(inst.fn.Params) {
				paramType = inst.fn.Params[idx].Type
			}
		}
		return inst.name, inst.fn.Result, paramType, nil
	}
	fnName := l.classMethodName(ownerCls, acc)
	if !acc.Static {
		if rootID := l.classRoot[ownerCls.ID]; rootID != 0 {
			if vName, isVirt := l.virtualMethods[rootID][virtualMethodKey(acc)]; isVirt {
				fnName = vName
			}
		}
	}
	resType := nir.TypeVoid
	if acc.Result != nil {
		if id, err := l.types.id(acc.Result); err == nil {
			resType = id
		}
	}
	paramType := 0
	if acc.Accessor == "set" && len(acc.Parameters) > 0 {
		if p, ok := l.facts.Declaration(acc.Parameters[0]); ok && p.Type != nil {
			if id, err := l.types.id(p.Type); err == nil {
				paramType = id
			}
		}
	}
	return fnName, resType, paramType, nil
}

// tryAccessorRead 尝试将属性读取降级为静态或实例 getter 调用。
func (l *lowerer) tryAccessorRead(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if n.Kind != "PropertyAccessExpression" || n.Op == "?." || n.Name == "" || len(n.Children) != 1 {
		return nil, nil, false, nil
	}
	base := &n.Children[0]

	unwrapAccessor := func(callExpr *nir.Expr, valType int, pre []nir.Stmt) (*nir.Expr, []nir.Stmt, bool, error) {
		if n.Type != nil {
			if got, err := l.types.id(n.Type); err == nil && valType != got && got != nir.TypeNull && got != nir.TypeUndefined {
				if l.types.isUnionMember(valType, got) {
					name := l.tempName()
					l.addTempBinding(sc, name, got, l.pos(n.Start))
					pre = append(pre, nir.Stmt{
						Op:    nir.OpUnwrap,
						Name:  name,
						Type:  got,
						Value: callExpr,
						Pos:   l.pos(n.Start),
					})
					return localExpr(name, l.pos(n.Start)), pre, true, nil
				}
			}
		}
		return callExpr, pre, true, nil
	}

	// 1. 静态 getter
	if cls, ok := l.resolveClassRef(base); ok {
		if ownerCls, getter := l.findClassAccessorChain(cls.ID, n.Name, "get", true); ownerCls != nil && getter != nil {
			fnName, valType, _, err := l.resolveAccessorFnName(cls, ownerCls, getter, nil, 0, n.Start)
			if err != nil {
				return nil, nil, true, err
			}
			return unwrapAccessor(&nir.Expr{Op: nir.OpCall, Function: fnName, Pos: l.pos(n.Start)}, valType, nil)
		}
		return nil, nil, false, nil
	}

	// 2. 实例 getter
	resolvedBase := l.resolvedBaseTypeForNode(base)
	recvCls, ownerCls, getter := l.findInstanceAccessor(base, resolvedBase, n.Name, "get")
	if ownerCls == nil || getter == nil {
		return l.tryObjectLiteralGetter(n, base, resolvedBase, sc, depth)
	}
	recvTypeID := 0
	if base.Kind == "ThisKeyword" && l.thisType != 0 {
		recvTypeID = l.thisType
	} else if resolvedBase != nil {
		var err error
		recvTypeID, err = l.types.id(resolvedBase)
		if err != nil {
			return nil, nil, true, err
		}
	}
	fnName, valType, _, err := l.resolveAccessorFnName(recvCls, ownerCls, getter, resolvedBase, recvTypeID, n.Start)
	if err != nil {
		return nil, nil, true, err
	}
	recvVal, recvPre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	return unwrapAccessor(&nir.Expr{
		Op:       nir.OpCall,
		Function: fnName,
		Args:     []nir.Expr{*recvVal},
		Pos:      l.pos(n.Start),
	}, valType, recvPre)
}

// tryAccessorWrite 尝试将属性赋值 `obj.prop = rhs` 或 `Cls.prop = rhs` 降级为 setter 调用。
func (l *lowerer) tryAccessorWrite(n, target, rhs *frontend.Node, sc *scope) ([]nir.Stmt, bool, error) {
	if target.Kind != "PropertyAccessExpression" || target.Op == "?." || target.Name == "" || len(target.Children) != 1 {
		return nil, false, nil
	}
	base := &target.Children[0]

	// 1. 静态 setter
	if cls, ok := l.resolveClassRef(base); ok {
		if ownerCls, setter := l.findClassAccessorChain(cls.ID, target.Name, "set", true); ownerCls != nil && setter != nil {
			fnName, _, paramType, err := l.resolveAccessorFnName(cls, ownerCls, setter, nil, 0, target.Start)
			if err != nil {
				return nil, true, err
			}
			valExpr, pre, err := l.valueAs(rhs, paramType, "setter 实参", sc, 1)
			if err != nil {
				return nil, true, err
			}
			pre = append(pre, nir.Stmt{
				Op: nir.OpDiscard,
				Value: &nir.Expr{
					Op:       nir.OpCall,
					Function: fnName,
					Args:     []nir.Expr{*valExpr},
					Pos:      l.pos(n.Start),
				},
				Pos: l.pos(n.Start),
			})
			return pre, true, nil
		}
		return nil, false, nil
	}

	// 2. 实例 setter
	resolvedBase := l.resolvedBaseTypeForNode(base)
	recvCls, ownerCls, setter := l.findInstanceAccessor(base, resolvedBase, target.Name, "set")
	if ownerCls == nil || setter == nil {
		return l.tryObjectLiteralSetter(n, target, base, rhs, resolvedBase, sc)
	}
	recvTypeID := 0
	if base.Kind == "ThisKeyword" && l.thisType != 0 {
		recvTypeID = l.thisType
	} else if resolvedBase != nil {
		var err error
		recvTypeID, err = l.types.id(resolvedBase)
		if err != nil {
			return nil, true, err
		}
	}
	fnName, _, paramType, err := l.resolveAccessorFnName(recvCls, ownerCls, setter, resolvedBase, recvTypeID, target.Start)
	if err != nil {
		return nil, true, err
	}
	recvVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return nil, true, err
	}
	recvName := l.tempName()
	pre = append(pre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), recvTypeID))
	valExpr, valPre, err := l.valueAs(rhs, paramType, "setter 实参", sc, 1)
	if err != nil {
		return nil, true, err
	}
	pre = append(pre, valPre...)
	pre = append(pre, nir.Stmt{
		Op: nir.OpDiscard,
		Value: &nir.Expr{
			Op:       nir.OpCall,
			Function: fnName,
			Args:     []nir.Expr{*localExpr(recvName, l.pos(base.Start)), *valExpr},
			Pos:      l.pos(n.Start),
		},
		Pos: l.pos(n.Start),
	})
	return pre, true, nil
}

// tryAccessorCompoundWrite 尝试将复合赋值 `obj.prop += rhs` 降级为 getter + 运算 + setter 调用。
func (l *lowerer) tryAccessorCompoundWrite(n, target, rhs *frontend.Node, op string, sc *scope) ([]nir.Stmt, bool, error) {
	if target.Kind != "PropertyAccessExpression" || target.Op == "?." || target.Name == "" || len(target.Children) != 1 {
		return nil, false, nil
	}
	base := &target.Children[0]

	// 1. 静态访问器
	if cls, ok := l.resolveClassRef(base); ok {
		gOwner, getter := l.findClassAccessorChain(cls.ID, target.Name, "get", true)
		sOwner, setter := l.findClassAccessorChain(cls.ID, target.Name, "set", true)
		if getter == nil || setter == nil {
			return nil, false, nil
		}
		gFn, valType, _, err := l.resolveAccessorFnName(cls, gOwner, getter, nil, 0, target.Start)
		if err != nil {
			return nil, true, err
		}
		sFn, _, _, err := l.resolveAccessorFnName(cls, sOwner, setter, nil, 0, target.Start)
		if err != nil {
			return nil, true, err
		}
		oldName := l.tempName()
		pre := []nir.Stmt{l.emitTemp(sc, oldName, &nir.Expr{Op: nir.OpCall, Function: gFn, Pos: l.pos(target.Start)}, l.pos(target.Start), valType)}
		newVal, rhsPre, err := l.compoundOpExpr(n, op, valType, localExpr(oldName, l.pos(target.Start)), rhs, sc)
		if err != nil {
			return nil, true, err
		}
		pre = append(pre, rhsPre...)
		pre = append(pre, nir.Stmt{
			Op:    nir.OpDiscard,
			Value: &nir.Expr{Op: nir.OpCall, Function: sFn, Args: []nir.Expr{*newVal}, Pos: l.pos(n.Start)},
			Pos:   l.pos(n.Start),
		})
		return pre, true, nil
	}

	// 2. 实例访问器
	resolvedBase := l.resolvedBaseTypeForNode(base)
	recvCls, gOwner, getter := l.findInstanceAccessor(base, resolvedBase, target.Name, "get")
	_, sOwner, setter := l.findInstanceAccessor(base, resolvedBase, target.Name, "set")
	if getter == nil || setter == nil {
		return l.tryObjectLiteralCompoundWrite(n, target, base, rhs, op, resolvedBase, sc)
	}
	recvTypeID := 0
	if base.Kind == "ThisKeyword" && l.thisType != 0 {
		recvTypeID = l.thisType
	} else if resolvedBase != nil {
		var err error
		recvTypeID, err = l.types.id(resolvedBase)
		if err != nil {
			return nil, true, err
		}
	}
	gFn, valType, _, err := l.resolveAccessorFnName(recvCls, gOwner, getter, resolvedBase, recvTypeID, target.Start)
	if err != nil {
		return nil, true, err
	}
	sFn, _, _, err := l.resolveAccessorFnName(recvCls, sOwner, setter, resolvedBase, recvTypeID, target.Start)
	if err != nil {
		return nil, true, err
	}
	recvVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return nil, true, err
	}
	recvName := l.tempName()
	pre = append(pre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), recvTypeID))
	oldName := l.tempName()
	oldCall := &nir.Expr{Op: nir.OpCall, Function: gFn, Args: []nir.Expr{*localExpr(recvName, l.pos(base.Start))}, Pos: l.pos(target.Start)}
	pre = append(pre, l.emitTemp(sc, oldName, oldCall, l.pos(target.Start), valType))
	newVal, rhsPre, err := l.compoundOpExpr(n, op, valType, localExpr(oldName, l.pos(target.Start)), rhs, sc)
	if err != nil {
		return nil, true, err
	}
	pre = append(pre, rhsPre...)
	pre = append(pre, nir.Stmt{
		Op: nir.OpDiscard,
		Value: &nir.Expr{
			Op:       nir.OpCall,
			Function: sFn,
			Args:     []nir.Expr{*localExpr(recvName, l.pos(base.Start)), *newVal},
			Pos:      l.pos(n.Start),
		},
		Pos: l.pos(n.Start),
	})
	return pre, true, nil
}

// tryAccessorLogicalCompoundWrite 将访问器上的 ||=、&&=、??= 降级为 getter + 短路条件 + setter 调用。
// 短路未触发时不求值右操作数且不调用 setter。
func (l *lowerer) tryAccessorLogicalCompoundWrite(n, target, rhs *frontend.Node, sc *scope) ([]nir.Stmt, bool, error) {
	if target.Kind != "PropertyAccessExpression" || target.Op == "?." || target.Name == "" || len(target.Children) != 1 {
		return nil, false, nil
	}
	base := &target.Children[0]

	// 1. 静态访问器
	if cls, ok := l.resolveClassRef(base); ok {
		gOwner, getter := l.findClassAccessorChain(cls.ID, target.Name, "get", true)
		sOwner, setter := l.findClassAccessorChain(cls.ID, target.Name, "set", true)
		if getter == nil || setter == nil {
			return nil, false, nil
		}
		gFn, valType, _, err := l.resolveAccessorFnName(cls, gOwner, getter, nil, 0, target.Start)
		if err != nil {
			return nil, true, err
		}
		sFn, _, _, err := l.resolveAccessorFnName(cls, sOwner, setter, nil, 0, target.Start)
		if err != nil {
			return nil, true, err
		}
		oldName := l.tempName()
		pre := []nir.Stmt{l.emitTemp(sc, oldName, &nir.Expr{Op: nir.OpCall, Function: gFn, Pos: l.pos(target.Start)}, l.pos(target.Start), valType)}
		cond, condPre, alwaysSkip, err := l.logicalAssignCond(n.Op, localExpr(oldName, l.pos(target.Start)), valType, n.Start, sc)
		if err != nil {
			return nil, true, err
		}
		pre = append(pre, condPre...)
		if alwaysSkip {
			return pre, true, nil
		}
		thenScope := l.childScope(sc, nir.DebugScopePrelude, rhs)
		rhsVal, rhsPre, err := l.valueAs(rhs, valType, "复合赋值 "+n.Op+" 的右侧", thenScope, 1)
		if err != nil {
			return nil, true, err
		}
		thenBody := append(rhsPre, nir.Stmt{
			Op:    nir.OpDiscard,
			Value: &nir.Expr{Op: nir.OpCall, Function: sFn, Args: []nir.Expr{*rhsVal}, Pos: l.pos(n.Start)},
			Pos:   l.pos(n.Start),
		})
		pre = append(pre, nir.Stmt{
			Op:   nir.OpIf,
			Cond: cond,
			Then: thenBody,
			Pos:  l.pos(n.Start),
		})
		return pre, true, nil
	}

	// 2. 实例访问器
	resolvedBase := l.resolvedBaseTypeForNode(base)
	recvCls, gOwner, getter := l.findInstanceAccessor(base, resolvedBase, target.Name, "get")
	_, sOwner, setter := l.findInstanceAccessor(base, resolvedBase, target.Name, "set")
	if getter == nil || setter == nil {
		return l.tryObjectLiteralLogicalCompoundWrite(n, target, base, rhs, resolvedBase, sc)
	}
	recvTypeID := 0
	if base.Kind == "ThisKeyword" && l.thisType != 0 {
		recvTypeID = l.thisType
	} else if resolvedBase != nil {
		var err error
		recvTypeID, err = l.types.id(resolvedBase)
		if err != nil {
			return nil, true, err
		}
	}
	gFn, valType, _, err := l.resolveAccessorFnName(recvCls, gOwner, getter, resolvedBase, recvTypeID, target.Start)
	if err != nil {
		return nil, true, err
	}
	sFn, _, _, err := l.resolveAccessorFnName(recvCls, sOwner, setter, resolvedBase, recvTypeID, target.Start)
	if err != nil {
		return nil, true, err
	}
	recvVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return nil, true, err
	}
	recvName := l.tempName()
	pre = append(pre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), recvTypeID))
	oldName := l.tempName()
	oldCall := &nir.Expr{Op: nir.OpCall, Function: gFn, Args: []nir.Expr{*localExpr(recvName, l.pos(base.Start))}, Pos: l.pos(target.Start)}
	pre = append(pre, l.emitTemp(sc, oldName, oldCall, l.pos(target.Start), valType))
	cond, condPre, alwaysSkip, err := l.logicalAssignCond(n.Op, localExpr(oldName, l.pos(target.Start)), valType, n.Start, sc)
	if err != nil {
		return nil, true, err
	}
	pre = append(pre, condPre...)
	if alwaysSkip {
		return pre, true, nil
	}
	thenScope := l.childScope(sc, nir.DebugScopePrelude, rhs)
	rhsVal, rhsPre, err := l.valueAs(rhs, valType, "复合赋值 "+n.Op+" 的右侧", thenScope, 1)
	if err != nil {
		return nil, true, err
	}
	thenBody := append(rhsPre, nir.Stmt{
		Op: nir.OpDiscard,
		Value: &nir.Expr{
			Op:       nir.OpCall,
			Function: sFn,
			Args:     []nir.Expr{*localExpr(recvName, l.pos(base.Start)), *rhsVal},
			Pos:      l.pos(n.Start),
		},
		Pos: l.pos(n.Start),
	})
	pre = append(pre, nir.Stmt{
		Op:   nir.OpIf,
		Cond: cond,
		Then: thenBody,
		Pos:  l.pos(n.Start),
	})
	return pre, true, nil
}

// tryAccessorIncDec 尝试将自增自减 `obj.prop++` 降级为 getter + (+/-1) + setter 调用。
func (l *lowerer) tryAccessorIncDec(n, target *frontend.Node, op string, sc *scope) ([]nir.Stmt, bool, error) {
	if target.Kind != "PropertyAccessExpression" || target.Op == "?." || target.Name == "" || len(target.Children) != 1 {
		return nil, false, nil
	}
	base := &target.Children[0]

	// 1. 静态访问器
	if cls, ok := l.resolveClassRef(base); ok {
		gOwner, getter := l.findClassAccessorChain(cls.ID, target.Name, "get", true)
		sOwner, setter := l.findClassAccessorChain(cls.ID, target.Name, "set", true)
		if getter == nil || setter == nil {
			return nil, false, nil
		}
		gFn, valType, _, err := l.resolveAccessorFnName(cls, gOwner, getter, nil, 0, target.Start)
		if err != nil {
			return nil, true, err
		}
		if valType != nir.TypeNumber {
			return nil, true, l.fail(target.Start, "lower.bad-type", "自增自减 %q 只支持 number，实际为 %s", n.Op, l.typeLabel(valType))
		}
		sFn, _, _, err := l.resolveAccessorFnName(cls, sOwner, setter, nil, 0, target.Start)
		if err != nil {
			return nil, true, err
		}
		oldName := l.tempName()
		pre := []nir.Stmt{l.emitTemp(sc, oldName, &nir.Expr{Op: nir.OpCall, Function: gFn, Pos: l.pos(target.Start)}, l.pos(target.Start), valType)}
		newVal := &nir.Expr{
			Op:       nir.OpBinary,
			Operator: op,
			Left:     localExpr(oldName, l.pos(target.Start)),
			Right:    numberExpr(1, l.pos(n.Start)),
			Pos:      l.pos(n.Start),
		}
		pre = append(pre, nir.Stmt{
			Op:    nir.OpDiscard,
			Value: &nir.Expr{Op: nir.OpCall, Function: sFn, Args: []nir.Expr{*newVal}, Pos: l.pos(n.Start)},
			Pos:   l.pos(n.Start),
		})
		return pre, true, nil
	}

	// 2. 实例访问器
	resolvedBase := l.resolvedBaseTypeForNode(base)
	recvCls, gOwner, getter := l.findInstanceAccessor(base, resolvedBase, target.Name, "get")
	_, sOwner, setter := l.findInstanceAccessor(base, resolvedBase, target.Name, "set")
	if getter == nil || setter == nil {
		return l.tryObjectLiteralIncDec(n, target, base, op, resolvedBase, sc)
	}
	recvTypeID := 0
	if base.Kind == "ThisKeyword" && l.thisType != 0 {
		recvTypeID = l.thisType
	} else if resolvedBase != nil {
		var err error
		recvTypeID, err = l.types.id(resolvedBase)
		if err != nil {
			return nil, true, err
		}
	}
	gFn, valType, _, err := l.resolveAccessorFnName(recvCls, gOwner, getter, resolvedBase, recvTypeID, target.Start)
	if err != nil {
		return nil, true, err
	}
	if valType != nir.TypeNumber {
		return nil, true, l.fail(target.Start, "lower.bad-type", "自增自减 %q 只支持 number，实际为 %s", n.Op, l.typeLabel(valType))
	}
	sFn, _, _, err := l.resolveAccessorFnName(recvCls, sOwner, setter, resolvedBase, recvTypeID, target.Start)
	if err != nil {
		return nil, true, err
	}
	recvVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return nil, true, err
	}
	recvName := l.tempName()
	pre = append(pre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), recvTypeID))
	oldName := l.tempName()
	oldCall := &nir.Expr{Op: nir.OpCall, Function: gFn, Args: []nir.Expr{*localExpr(recvName, l.pos(base.Start))}, Pos: l.pos(target.Start)}
	pre = append(pre, l.emitTemp(sc, oldName, oldCall, l.pos(target.Start), valType))
	newVal := &nir.Expr{
		Op:       nir.OpBinary,
		Operator: op,
		Left:     localExpr(oldName, l.pos(target.Start)),
		Right:    numberExpr(1, l.pos(n.Start)),
		Pos:      l.pos(n.Start),
	}
	pre = append(pre, nir.Stmt{
		Op: nir.OpDiscard,
		Value: &nir.Expr{
			Op:       nir.OpCall,
			Function: sFn,
			Args:     []nir.Expr{*localExpr(recvName, l.pos(base.Start)), *newVal},
			Pos:      l.pos(n.Start),
		},
		Pos: l.pos(n.Start),
	})
	return pre, true, nil
}
