package lower

import (
	"encoding/json"
	"fmt"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func (l *lowerer) emitGeneratorPrologue(sc *scope, elemID int, offset int) (string, nir.Stmt) {
	bufName := l.tempName()
	listID := l.types.listOf(elemID)
	stmt := l.emitTemp(sc, bufName, &nir.Expr{
		Op:       nir.OpNative,
		Function: "tynel.collections.list_new",
		TypeArgs: []int{elemID},
		Type:     listID,
		Pos:      l.pos(offset),
	}, l.pos(offset), listID)
	return bufName, stmt
}

func (l *lowerer) emitGeneratorReturn(sc *scope, offset int) []nir.Stmt {
	pos := l.pos(offset)
	arrID := l.types.arrayOf(l.genElemType)
	itemsName := l.tempName()
	toArr := l.emitTemp(sc, itemsName, &nir.Expr{
		Op:       nir.OpNative,
		Function: "tynel.collections.list_to_array",
		Args:     []nir.Expr{*localExpr(l.genBufName, pos)},
		TypeArgs: []int{l.genElemType},
		Type:     arrID,
		Pos:      pos,
	}, pos, arrID)
	objName := l.tempName()
	l.addTempBinding(sc, objName, l.genResultType, pos)
	allocObj := nir.Stmt{
		Op:   nir.OpObject,
		Name: objName,
		Type: l.genResultType,
		Fields: []nir.ObjectField{
			{Name: "$items", Value: *localExpr(itemsName, pos)},
			{Name: "$index", Value: *numberExpr(0, pos)},
		},
		Pos: pos,
	}
	ret := nir.Stmt{
		Op:    nir.OpReturn,
		Value: localExpr(objName, pos),
		Pos:   pos,
	}
	return []nir.Stmt{toArr, allocObj, ret}
}

func (l *lowerer) emitGeneratorPush(valExpr *nir.Expr, offset int) nir.Stmt {
	return nir.Stmt{
		Op: nir.OpDiscard,
		Value: &nir.Expr{
			Op:       nir.OpNative,
			Function: "tynel.collections.list_push",
			Args:     []nir.Expr{*localExpr(l.genBufName, l.pos(offset)), *valExpr},
			TypeArgs: []int{l.genElemType},
			Type:     nir.TypeNumber,
			Pos:      l.pos(offset),
		},
		Pos: l.pos(offset),
	}
}

// lowerYieldStmt 降低生成器（含 async function*）体内的 yield expr 与 yield* iterable。
func (l *lowerer) lowerYieldStmt(n *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if !l.inGenerator {
		return nil, l.fail(n.Start, "lower.unsupported-stmt", "yield 只能出现在生成器函数或方法中")
	}
	if len(n.Children) != 1 {
		return nil, l.fail(n.Start, "lower.bad-arity", "yield 需要 1 个表达式子节点")
	}
	valNode := &n.Children[0]
	if n.Op != "*" {
		if l.inAsync && valNode.Type != nil {
			vt := l.facts.ResolveType(valNode.Type)
			if vt.Kind == frontend.KindPromise {
				valExpr, pre, err := l.asyncReturnValue(valNode, l.genElemType, "yield 产出值", sc, 1)
				if err != nil {
					return nil, err
				}
				return append(pre, l.emitGeneratorPush(valExpr, n.Start)), nil
			}
		}
		valExpr, pre, err := l.valueAs(valNode, l.genElemType, "yield 产出值", sc, 1)
		if err != nil {
			return nil, err
		}
		return append(pre, l.emitGeneratorPush(valExpr, n.Start)), nil
	}

	// yield* iterable
	if valNode.Type == nil {
		return nil, l.fail(valNode.Start, "lower.bad-type", "yield* 目标缺少类型摘要")
	}
	iterType := l.facts.ResolveType(valNode.Type)
	if len(l.types.subst) > 0 && l.facts.ContainsTypeParameter(iterType) {
		if sub, err := l.substituteCurrent(iterType); err == nil && sub != nil {
			iterType = l.facts.ResolveType(sub)
		}
	}
	iterID, err := l.types.id(iterType)
	if err != nil {
		return nil, l.fail(valNode.Start, "lower.bad-type", "yield* 目标类型：%v", err)
	}
	pos := l.pos(n.Start)

	// Case 1: array<T> (or array<Promise<T>> in async generator)
	if arrDef := l.types.arrayDef(iterID); arrDef != nil {
		arrVal, pre, err := l.expr(valNode, sc, 1)
		if err != nil {
			return nil, err
		}
		arrName := l.tempName()
		pre = append(pre, l.emitTemp(sc, arrName, arrVal, pos, iterID))
		return l.emitPushArrayLoop(pre, arrName, arrDef.Element, numberExpr(0, pos), "", sc, n.Start), nil
	}

	// Case 2: Generator<T>
	if elemID, ok := l.types.generatorElemID(iterID); ok {
		genVal, pre, err := l.expr(valNode, sc, 1)
		if err != nil {
			return nil, err
		}
		genName := l.tempName()
		pre = append(pre, l.emitTemp(sc, genName, genVal, pos, iterID))
		arrID := l.types.arrayOf(elemID)
		itemsName := l.tempName()
		pre = append(pre, l.emitTemp(sc, itemsName, &nir.Expr{Op: nir.OpField, Name: "$items", Operand: localExpr(genName, pos), Pos: pos}, pos, arrID))
		startIdx := &nir.Expr{Op: nir.OpField, Name: "$index", Operand: localExpr(genName, pos), Pos: pos}
		return l.emitPushArrayLoop(pre, itemsName, elemID, startIdx, genName, sc, n.Start), nil
	}

	// Case 2b: AsyncGenerator<T> inside async generator
	if l.inAsync {
		if genObjID, elemID, ok := l.types.asyncGeneratorElemID(iterID); ok {
			genPromiseVal, pre, err := l.expr(valNode, sc, 1)
			if err != nil {
				return nil, err
			}
			genName := l.tempName()
			pre = append(pre, l.emitTemp(sc, genName, &nir.Expr{Op: nir.OpAwait, Type: genObjID, Operand: genPromiseVal, Pos: pos}, pos, genObjID))
			arrID := l.types.arrayOf(elemID)
			itemsName := l.tempName()
			pre = append(pre, l.emitTemp(sc, itemsName, &nir.Expr{Op: nir.OpField, Name: "$items", Operand: localExpr(genName, pos), Pos: pos}, pos, arrID))
			startIdx := &nir.Expr{Op: nir.OpField, Name: "$index", Operand: localExpr(genName, pos), Pos: pos}
			return l.emitPushArrayLoop(pre, itemsName, elemID, startIdx, genName, sc, n.Start), nil
		}
	}

	// Case 3a: Custom async iterable class with [Symbol.asyncIterator]() inside async generator
	if l.inAsync && iterType.Kind == frontend.KindObject && iterType.Name != "" && l.hasSymbolAsyncIterator(valNode, iterType) {
		iterExpr, pre, iterRetType, iterRetID, err := l.emitCallSymbolAsyncIterator(valNode, iterType, sc, 1)
		if err != nil {
			return nil, err
		}
		if genObjID, elemID, ok := l.types.asyncGeneratorElemID(iterRetID); ok {
			genName := l.tempName()
			pre = append(pre, l.emitTemp(sc, genName, &nir.Expr{Op: nir.OpAwait, Type: genObjID, Operand: iterExpr, Pos: pos}, pos, genObjID))
			arrID := l.types.arrayOf(elemID)
			itemsName := l.tempName()
			pre = append(pre, l.emitTemp(sc, itemsName, &nir.Expr{Op: nir.OpField, Name: "$items", Operand: localExpr(genName, pos), Pos: pos}, pos, arrID))
			startIdx := &nir.Expr{Op: nir.OpField, Name: "$index", Operand: localExpr(genName, pos), Pos: pos}
			return l.emitPushArrayLoop(pre, itemsName, elemID, startIdx, genName, sc, n.Start), nil
		}
		iterVar := l.tempName()
		pre = append(pre, l.emitTemp(sc, iterVar, iterExpr, pos, iterRetID))
		nextFn, stepTypeID, stepIsPromise, valFieldType, err := l.resolveCustomAsyncIteratorNext(iterRetType, iterRetID, valNode.Start)
		if err != nil {
			return nil, err
		}
		loopID := l.nextLoop + 1
		l.nextLoop = loopID
		stepName := l.tempName()
		nextCall := &nir.Expr{
			Op:       nir.OpCall,
			Function: nextFn,
			Args:     []nir.Expr{*localExpr(iterVar, pos)},
			Pos:      pos,
		}
		var stepInit *nir.Expr
		if stepIsPromise {
			stepInit = &nir.Expr{Op: nir.OpAwait, Type: stepTypeID, Operand: nextCall, Pos: pos}
		} else {
			stepInit = nextCall
		}
		stepStmt := l.emitTemp(sc, stepName, stepInit, pos, stepTypeID)
		checkDone := nir.Stmt{
			Op:   nir.OpIf,
			Cond: &nir.Expr{Op: nir.OpField, Name: "done", Operand: localExpr(stepName, pos), Pos: pos},
			Then: []nir.Stmt{{Op: nir.OpBreak, Target: loopID, Pos: pos}},
			Pos:  pos,
		}
		valField := &nir.Expr{Op: nir.OpField, Name: "value", Operand: localExpr(stepName, pos), Pos: pos}
		var body []nir.Stmt
		body = append(body, stepStmt, checkDone)
		if valFieldType != l.genElemType && l.types.isUnionMember(valFieldType, l.genElemType) {
			unwrapped := l.tempName()
			l.addTempBinding(sc, unwrapped, l.genElemType, pos)
			body = append(body, nir.Stmt{Op: nir.OpUnwrap, Name: unwrapped, Type: l.genElemType, Value: valField, Pos: pos})
			body = append(body, l.emitGeneratorPush(localExpr(unwrapped, pos), n.Start))
		} else {
			body = append(body, l.emitGeneratorPush(valField, n.Start))
		}
		pre = append(pre, nir.Stmt{
			Op:   nir.OpWhile,
			ID:   loopID,
			Cond: &nir.Expr{Op: nir.OpBool, Value: json.RawMessage("true"), Pos: pos},
			Body: body,
			Pos:  pos,
		})
		return pre, nil
	}

	// Case 3b: Custom iterable class with [Symbol.iterator]()
	if iterType.Kind == frontend.KindObject && iterType.Name != "" {
		iterExpr, pre, iterRetType, iterRetID, err := l.emitCallSymbolIterator(valNode, iterType, sc, 1)
		if err != nil {
			return nil, err
		}
		if elemID, ok := l.types.generatorElemID(iterRetID); ok {
			genName := l.tempName()
			pre = append(pre, l.emitTemp(sc, genName, iterExpr, pos, iterRetID))
			arrID := l.types.arrayOf(elemID)
			itemsName := l.tempName()
			pre = append(pre, l.emitTemp(sc, itemsName, &nir.Expr{Op: nir.OpField, Name: "$items", Operand: localExpr(genName, pos), Pos: pos}, pos, arrID))
			startIdx := &nir.Expr{Op: nir.OpField, Name: "$index", Operand: localExpr(genName, pos), Pos: pos}
			return l.emitPushArrayLoop(pre, itemsName, elemID, startIdx, genName, sc, n.Start), nil
		}
		iterVar := l.tempName()
		pre = append(pre, l.emitTemp(sc, iterVar, iterExpr, pos, iterRetID))
		nextFn, stepTypeID, valFieldType, err := l.resolveCustomIteratorNext(iterRetType, iterRetID, valNode.Start)
		if err != nil {
			return nil, err
		}
		loopID := l.nextLoop + 1
		l.nextLoop = loopID
		stepName := l.tempName()
		stepCall := l.emitTemp(sc, stepName, &nir.Expr{
			Op:       nir.OpCall,
			Function: nextFn,
			Args:     []nir.Expr{*localExpr(iterVar, pos)},
			Pos:      pos,
		}, pos, stepTypeID)
		checkDone := nir.Stmt{
			Op:   nir.OpIf,
			Cond: &nir.Expr{Op: nir.OpField, Name: "done", Operand: localExpr(stepName, pos), Pos: pos},
			Then: []nir.Stmt{{Op: nir.OpBreak, Target: loopID, Pos: pos}},
			Pos:  pos,
		}
		valField := &nir.Expr{Op: nir.OpField, Name: "value", Operand: localExpr(stepName, pos), Pos: pos}
		var body []nir.Stmt
		body = append(body, stepCall, checkDone)
		if valFieldType != l.genElemType && l.types.isUnionMember(valFieldType, l.genElemType) {
			unwrapped := l.tempName()
			l.addTempBinding(sc, unwrapped, l.genElemType, pos)
			body = append(body, nir.Stmt{Op: nir.OpUnwrap, Name: unwrapped, Type: l.genElemType, Value: valField, Pos: pos})
			body = append(body, l.emitGeneratorPush(localExpr(unwrapped, pos), n.Start))
		} else {
			body = append(body, l.emitGeneratorPush(valField, n.Start))
		}
		pre = append(pre, nir.Stmt{
			Op:   nir.OpWhile,
			ID:   loopID,
			Cond: &nir.Expr{Op: nir.OpBool, Value: json.RawMessage("true"), Pos: pos},
			Body: body,
			Pos:  pos,
		})
		return pre, nil
	}

	return nil, l.fail(valNode.Start, "lower.bad-type", "yield* 不支持类型 %s", iterType.String())
}

func (l *lowerer) emitPushArrayLoop(pre []nir.Stmt, arrName string, elemID int, startIdx *nir.Expr, cursorObjName string, sc *scope, offset int) []nir.Stmt {
	pos := l.pos(offset)
	idxName := l.tempName()
	pre = append(pre, l.emitLet(sc, idxName, startIdx, pos, "", nir.DebugLocalTemporary, nir.TypeNumber, true))
	loopID := l.nextLoop + 1
	l.nextLoop = loopID
	elName := l.tempName()
	l.addTempBinding(sc, elName, elemID, pos)
	body := []nir.Stmt{
		{
			Op:    nir.OpIndex,
			Name:  elName,
			Type:  elemID,
			Value: localExpr(arrName, pos),
			Index: localExpr(idxName, pos),
			Pos:   pos,
		},
	}
	pushExpr := localExpr(elName, pos)
	if l.inAsync && elemID != l.genElemType {
		if pDef := l.types.promiseDef(elemID); pDef != nil && pDef.Element == l.genElemType {
			awaitedName := l.tempName()
			body = append(body, l.emitTemp(sc, awaitedName, &nir.Expr{
				Op:      nir.OpAwait,
				Type:    l.genElemType,
				Operand: pushExpr,
				Pos:     pos,
			}, pos, l.genElemType))
			pushExpr = localExpr(awaitedName, pos)
		}
	}
	body = append(body,
		l.emitGeneratorPush(pushExpr, offset),
		nir.Stmt{
			Op:   nir.OpSet,
			Name: idxName,
			Value: &nir.Expr{
				Op:       nir.OpBinary,
				Operator: "+",
				Left:     localExpr(idxName, pos),
				Right:    numberExpr(1, pos),
				Pos:      pos,
			},
			Pos: pos,
		},
	)
	if cursorObjName != "" {
		body = append(body, nir.Stmt{
			Op:     nir.OpSetField,
			Object: localExpr(cursorObjName, pos),
			Name:   "$index",
			Value:  localExpr(idxName, pos),
			Pos:    pos,
		})
	}
	pre = append(pre, nir.Stmt{
		Op: nir.OpWhile,
		ID: loopID,
		Cond: &nir.Expr{
			Op:       nir.OpCompare,
			Operator: "<",
			Left:     localExpr(idxName, pos),
			Right:    &nir.Expr{Op: nir.OpLen, Operand: localExpr(arrName, pos), Pos: pos},
			Pos:      pos,
		},
		Body: body,
		Pos:  pos,
	})
	return pre
}

// tryGeneratorCall 降低 Generator<T>.next() 与 AsyncGenerator<T>.next() 调用。
func (l *lowerer) tryGeneratorCall(n, callee *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || len(callee.Children) != 1 || callee.Name != "next" {
		return nil, nil, false, nil
	}
	base := &callee.Children[0]
	resolvedBase := l.resolvedBaseTypeForNode(base)
	if resolvedBase == nil || (resolvedBase.Kind != frontend.KindGenerator && resolvedBase.Kind != frontend.KindAsyncGenerator) {
		return nil, nil, false, nil
	}
	isAsyncGen := resolvedBase.Kind == frontend.KindAsyncGenerator
	rawBaseTypeID, err := l.types.id(resolvedBase)
	if err != nil {
		return nil, nil, true, err
	}
	var genObjTypeID, elemID int
	if isAsyncGen {
		var ok bool
		genObjTypeID, elemID, ok = l.types.asyncGeneratorElemID(rawBaseTypeID)
		if !ok {
			return nil, nil, true, l.fail(n.Start, "lower.bad-type", "AsyncGenerator 缺少元素类型")
		}
	} else {
		var ok bool
		genObjTypeID = rawBaseTypeID
		elemID, ok = l.types.generatorElemID(genObjTypeID)
		if !ok {
			return nil, nil, true, l.fail(n.Start, "lower.bad-type", "Generator 缺少元素类型")
		}
	}

	callResTypeID := l.nodeNirType(n)
	if callResTypeID == 0 {
		return nil, nil, true, l.fail(n.Start, "lower.bad-type", "Generator.next() 缺少结果类型")
	}
	resTypeID := callResTypeID
	if isAsyncGen {
		pDef := l.types.promiseDef(callResTypeID)
		if pDef == nil {
			return nil, nil, true, l.fail(n.Start, "lower.bad-type", "AsyncGenerator.next() 返回类型不是 Promise")
		}
		resTypeID = pDef.Element
	}
	resDef := l.types.objectDef(resTypeID)
	if resDef == nil {
		return nil, nil, true, l.fail(n.Start, "lower.bad-type", "Generator.next() 结果不是对象布局")
	}
	valPropType := 0
	for i := range resDef.Properties {
		if resDef.Properties[i].Name == "value" {
			valPropType = resDef.Properties[i].Type
			break
		}
	}
	if valPropType == 0 {
		return nil, nil, true, l.fail(n.Start, "lower.bad-type", "Generator.next() 结果缺少 value 字段")
	}

	pos := l.pos(n.Start)
	genVal, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	if isAsyncGen {
		genVal = &nir.Expr{Op: nir.OpAwait, Type: genObjTypeID, Operand: genVal, Pos: pos}
	}
	genName := l.tempName()
	pre = append(pre, l.emitTemp(sc, genName, genVal, pos, genObjTypeID))

	arrID := l.types.arrayOf(elemID)
	itemsName := l.tempName()
	pre = append(pre, l.emitTemp(sc, itemsName, &nir.Expr{Op: nir.OpField, Name: "$items", Operand: localExpr(genName, pos), Pos: pos}, pos, arrID))

	idxName := l.tempName()
	pre = append(pre, l.emitTemp(sc, idxName, &nir.Expr{Op: nir.OpField, Name: "$index", Operand: localExpr(genName, pos), Pos: pos}, pos, nir.TypeNumber))

	resName := l.tempName()
	pre = append(pre, nir.Stmt{Op: nir.OpAlloc, Name: resName, Type: resTypeID, Pos: pos})
	l.addTempBinding(sc, resName, resTypeID, pos)

	// Then: $index < len($items)
	elName := l.tempName()
	l.addTempBinding(sc, elName, elemID, pos)
	thenStmts := []nir.Stmt{
		{
			Op:    nir.OpIndex,
			Name:  elName,
			Type:  elemID,
			Value: localExpr(itemsName, pos),
			Index: localExpr(idxName, pos),
			Pos:   pos,
		},
		{
			Op:     nir.OpSetField,
			Object: localExpr(genName, pos),
			Name:   "$index",
			Value: &nir.Expr{
				Op:       nir.OpBinary,
				Operator: "+",
				Left:     localExpr(idxName, pos),
				Right:    numberExpr(1, pos),
				Pos:      pos,
			},
			Pos: pos,
		},
		{
			Op:     nir.OpSetField,
			Object: localExpr(resName, pos),
			Name:   "done",
			Value:  &nir.Expr{Op: nir.OpBool, Value: json.RawMessage("false"), Pos: pos},
			Pos:    pos,
		},
	}
	if valPropType != elemID {
		wrapped := l.tempName()
		l.addTempBinding(sc, wrapped, valPropType, pos)
		thenStmts = append(thenStmts,
			nir.Stmt{Op: nir.OpWrap, Name: wrapped, Type: valPropType, Value: localExpr(elName, pos), Pos: pos},
			nir.Stmt{Op: nir.OpSetField, Object: localExpr(resName, pos), Name: "value", Value: localExpr(wrapped, pos), Pos: pos},
		)
	} else {
		thenStmts = append(thenStmts,
			nir.Stmt{Op: nir.OpSetField, Object: localExpr(resName, pos), Name: "value", Value: localExpr(elName, pos), Pos: pos},
		)
	}

	// Else: done = true, value = undefined
	undefWrapped := l.tempName()
	l.addTempBinding(sc, undefWrapped, valPropType, pos)
	elseStmts := []nir.Stmt{
		{
			Op:     nir.OpSetField,
			Object: localExpr(resName, pos),
			Name:   "done",
			Value:  &nir.Expr{Op: nir.OpBool, Value: json.RawMessage("true"), Pos: pos},
			Pos:    pos,
		},
		{
			Op:    nir.OpWrap,
			Name:  undefWrapped,
			Type:  valPropType,
			Value: &nir.Expr{Op: nir.OpUndefined, Pos: pos},
			Pos:   pos,
		},
		{
			Op:     nir.OpSetField,
			Object: localExpr(resName, pos),
			Name:   "value",
			Value:  localExpr(undefWrapped, pos),
			Pos:    pos,
		},
	}

	pre = append(pre, nir.Stmt{
		Op: nir.OpIf,
		Cond: &nir.Expr{
			Op:       nir.OpCompare,
			Operator: "<",
			Left:     localExpr(idxName, pos),
			Right:    &nir.Expr{Op: nir.OpLen, Operand: localExpr(itemsName, pos), Pos: pos},
			Pos:      pos,
		},
		Then: thenStmts,
		Else: elseStmts,
		Pos:  pos,
	})
	if isAsyncGen {
		return &nir.Expr{Op: nir.OpPromiseResolve, Type: callResTypeID, Operand: localExpr(resName, pos), Pos: pos}, pre, true, nil
	}
	return localExpr(resName, pos), pre, true, nil
}

func (l *lowerer) hasSymbolAsyncIterator(iterable *frontend.Node, resolvedIterType *frontend.Type) bool {
	recvCls := l.resolveReceiverClass(iterable, resolvedIterType)
	if recvCls == nil {
		return false
	}
	ownerCls, symMeth := l.findClassMethodChain(recvCls.ID, "[Symbol.asyncIterator]", false)
	return ownerCls != nil && symMeth != nil && symMeth.Result != nil
}

func (l *lowerer) emitCallSymbolMethod(iterable *frontend.Node, resolvedIterType *frontend.Type, methodName string, sc *scope, depth int) (*nir.Expr, []nir.Stmt, *frontend.Type, int, error) {
	recvCls := l.resolveReceiverClass(iterable, resolvedIterType)
	if recvCls == nil {
		return nil, nil, nil, 0, l.fail(iterable.Start, "lower.bad-type", "类型 %s 不是可迭代类", resolvedIterType.String())
	}
	ownerCls, symMeth := l.findClassMethodChain(recvCls.ID, methodName, false)
	if ownerCls == nil || symMeth == nil || symMeth.Result == nil {
		return nil, nil, nil, 0, l.fail(iterable.Start, "lower.bad-type", "类 %q 未实现 %s()", recvCls.Name, methodName)
	}
	recvTypeID, err := l.types.id(resolvedIterType)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	recvVal, pre, err := l.expr(iterable, sc, depth)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	var fnName string
	var iterRetID int
	iterRetType := l.facts.ResolveType(symMeth.Result)
	if len(ownerCls.TypeParams) > 0 || len(symMeth.TypeParams) > 0 {
		subst, typeIDs, err := l.resolveInheritedMethodSubst(recvCls, ownerCls, symMeth, resolvedIterType, nil, nil, iterable.Start)
		if err != nil {
			return nil, nil, nil, 0, err
		}
		inst, err := l.instantiateClassMethodOnRecv(recvCls, ownerCls, symMeth, subst, recvTypeID, typeIDs, iterable.Start)
		if err != nil {
			return nil, nil, nil, 0, err
		}
		fnName = inst.name
		iterRetID = inst.fn.Result
		if sub := substitutePartialLower(iterRetType, subst); sub != nil {
			iterRetType = l.facts.ResolveType(sub)
		}
	} else {
		fnName = l.classMethodName(ownerCls, symMeth)
		iterRetID, err = l.types.id(iterRetType)
		if err != nil {
			return nil, nil, nil, 0, err
		}
	}
	callExpr := &nir.Expr{
		Op:       nir.OpCall,
		Function: fnName,
		Args:     []nir.Expr{*recvVal},
		Pos:      l.pos(iterable.Start),
	}
	return callExpr, pre, iterRetType, iterRetID, nil
}

func (l *lowerer) emitCallSymbolIterator(iterable *frontend.Node, resolvedIterType *frontend.Type, sc *scope, depth int) (*nir.Expr, []nir.Stmt, *frontend.Type, int, error) {
	return l.emitCallSymbolMethod(iterable, resolvedIterType, "[Symbol.iterator]", sc, depth)
}

func (l *lowerer) emitCallSymbolAsyncIterator(iterable *frontend.Node, resolvedIterType *frontend.Type, sc *scope, depth int) (*nir.Expr, []nir.Stmt, *frontend.Type, int, error) {
	return l.emitCallSymbolMethod(iterable, resolvedIterType, "[Symbol.asyncIterator]", sc, depth)
}

func (l *lowerer) resolveCustomIteratorNext(iterRetType *frontend.Type, iterRetID int, offset int) (string, int, int, error) {
	fnName, stepTypeID, _, valFieldType, err := l.resolveCustomAsyncIteratorNext(iterRetType, iterRetID, offset)
	return fnName, stepTypeID, valFieldType, err
}

func (l *lowerer) resolveCustomAsyncIteratorNext(iterRetType *frontend.Type, iterRetID int, offset int) (string, int, bool, int, error) {
	if iterRetType == nil || iterRetType.Kind != frontend.KindObject || iterRetType.Name == "" {
		return "", 0, false, 0, l.fail(offset, "lower.bad-type", "迭代器返回值必须是具名迭代器类")
	}
	cands := l.classByName[iterRetType.Name]
	if len(cands) == 0 {
		return "", 0, false, 0, l.fail(offset, "lower.bad-type", "找不到迭代器类 %q", iterRetType.Name)
	}
	iterCls := cands[0]
	ownerCls, nextMeth := l.findClassMethodChain(iterCls.ID, "next", false)
	if ownerCls == nil || nextMeth == nil || nextMeth.Result == nil {
		return "", 0, false, 0, l.fail(offset, "lower.bad-type", "迭代器类 %q 缺少 next() 方法", iterCls.Name)
	}
	var fnName string
	var rawStepTypeID int
	if len(ownerCls.TypeParams) > 0 || len(nextMeth.TypeParams) > 0 {
		subst, typeIDs, err := l.resolveInheritedMethodSubst(iterCls, ownerCls, nextMeth, iterRetType, nil, nil, offset)
		if err != nil {
			return "", 0, false, 0, err
		}
		inst, err := l.instantiateClassMethodOnRecv(iterCls, ownerCls, nextMeth, subst, iterRetID, typeIDs, offset)
		if err != nil {
			return "", 0, false, 0, err
		}
		fnName = inst.name
		rawStepTypeID = inst.fn.Result
	} else {
		fnName = l.classMethodName(ownerCls, nextMeth)
		var err error
		rawStepTypeID, err = l.types.id(nextMeth.Result)
		if err != nil {
			return "", 0, false, 0, err
		}
	}
	stepTypeID := rawStepTypeID
	stepIsPromise := false
	if pDef := l.types.promiseDef(rawStepTypeID); pDef != nil {
		stepTypeID = pDef.Element
		stepIsPromise = true
	}
	stepDef := l.types.objectDef(stepTypeID)
	if stepDef == nil {
		return "", 0, false, 0, l.fail(offset, "lower.bad-type", "迭代器 next() 返回类型不是对象布局")
	}
	valFieldType := 0
	for i := range stepDef.Properties {
		if stepDef.Properties[i].Name == "value" {
			valFieldType = stepDef.Properties[i].Type
			break
		}
	}
	if valFieldType == 0 {
		return "", 0, false, 0, l.fail(offset, "lower.bad-type", "迭代器 next() 返回对象缺少 value 字段")
	}
	return fnName, stepTypeID, stepIsPromise, valFieldType, nil
}

// forOfGenerator 降低对 Generator<T>（或已 await 解包的 AsyncGenerator<T>）的 for...of / for await...of 循环（同步推进 $index 以支持 break 后继续消费）。
func (l *lowerer) forOfGenerator(stmt, declNode *frontend.Node, decl *frontend.Declaration, iterable, bodyNode *frontend.Node, genVal *nir.Expr, pre []nir.Stmt, genTypeID, elemID, declID int, sc *scope, labels []string) ([]nir.Stmt, error) {
	pos := l.pos(stmt.Start)
	genName := l.tempName()
	pre = append(pre, l.emitTemp(sc, genName, genVal, l.pos(iterable.Start), genTypeID))

	arrID := l.types.arrayOf(elemID)
	itemsName := l.tempName()
	pre = append(pre, l.emitTemp(sc, itemsName, &nir.Expr{Op: nir.OpField, Name: "$items", Operand: localExpr(genName, pos), Pos: pos}, pos, arrID))

	indexName := l.tempName()
	startIdx := &nir.Expr{Op: nir.OpField, Name: "$index", Operand: localExpr(genName, pos), Pos: pos}
	pre = append(pre, l.emitLet(sc, indexName, startIdx, pos, "", nir.DebugLocalTemporary, nir.TypeNumber, true))

	id := l.nextLoop + 1
	l.nextLoop = id
	bodyScope := l.childScope(sc, nir.DebugScopeLoop, bodyNode)
	l.nextFor++
	name := fmt.Sprintf("%s$for%d", decl.Name, l.nextFor)
	elementName := l.tempName()
	l.addTempBinding(bodyScope, elementName, elemID, l.pos(declNode.Start))

	advanceStmts := []nir.Stmt{
		{
			Op:   nir.OpSet,
			Name: indexName,
			Value: &nir.Expr{
				Op:       nir.OpBinary,
				Operator: "+",
				Left:     localExpr(indexName, pos),
				Right:    numberExpr(1, pos),
				Pos:      pos,
			},
			Pos: pos,
		},
		{
			Op:     nir.OpSetField,
			Object: localExpr(genName, pos),
			Name:   "$index",
			Value:  localExpr(indexName, pos),
			Pos:    pos,
		},
	}

	body := []nir.Stmt{{
		Op:    nir.OpIndex,
		Name:  elementName,
		Type:  elemID,
		Value: localExpr(itemsName, pos),
		Index: localExpr(indexName, pos),
		Pos:   l.pos(declNode.Start),
	}}
	// 在进入循环体前就推进 cursor，这样循环体内 break 后 cursor 指向下一个未消费元素。
	body = append(body, advanceStmts...)

	bindExpr := localExpr(elementName, l.pos(declNode.Start))
	if stmt.Op == "await" && elemID != declID {
		if pDef := l.types.promiseDef(elemID); pDef != nil && pDef.Element == declID {
			awaitedName := l.tempName()
			body = append(body, l.emitTemp(bodyScope, awaitedName, &nir.Expr{
				Op:      nir.OpAwait,
				Type:    declID,
				Operand: bindExpr,
				Pos:     l.pos(declNode.Start),
			}, l.pos(declNode.Start), declID))
			bindExpr = localExpr(awaitedName, l.pos(declNode.Start))
		}
	}

	if decl.Kind == frontend.DeclLet && l.boxedDecls[decl.ID] {
		boxStmts, err := l.emitBoxedDecl(bodyScope, decl, name, bindExpr, declID, declNode.Start, false)
		if err != nil {
			return nil, err
		}
		body = append(body, boxStmts...)
	} else {
		l.reserved[name] = true
		bodyScope.define(decl.ID, name, decl.Kind == frontend.DeclLet)
		body = append(body, l.emitLet(bodyScope, name, bindExpr, l.pos(declNode.Start), decl.Name, nir.DebugLocalLocal, declID, decl.Kind == frontend.DeclLet))
	}

	l.loops = append(l.loops, loopFrame{id: id, labels: labels})
	userBody, err := l.branchStmts(bodyNode, bodyScope)
	l.loops = l.loops[:len(l.loops)-1]
	if err != nil {
		return nil, err
	}
	body = append(body, userBody...)

	pre = append(pre, nir.Stmt{
		Op: nir.OpWhile,
		ID: id,
		Cond: &nir.Expr{
			Op:       nir.OpCompare,
			Operator: "<",
			Left:     localExpr(indexName, pos),
			Right:    &nir.Expr{Op: nir.OpLen, Operand: localExpr(itemsName, pos), Pos: pos},
			Pos:      pos,
		},
		Body: body,
		Pos:  pos,
	})
	return pre, nil
}

// forOfCustomIterable 降低对实现 [Symbol.iterator]() 的自定义类的 for...of 循环。
func (l *lowerer) forOfCustomIterable(stmt, declNode *frontend.Node, decl *frontend.Declaration, iterable, bodyNode *frontend.Node, resolvedIterType *frontend.Type, declID int, sc *scope, labels []string) ([]nir.Stmt, error) {
	iterExpr, pre, iterRetType, iterRetID, err := l.emitCallSymbolIterator(iterable, resolvedIterType, sc, 1)
	if err != nil {
		return nil, err
	}
	if elemID, ok := l.types.generatorElemID(iterRetID); ok {
		return l.forOfGenerator(stmt, declNode, decl, iterable, bodyNode, iterExpr, pre, iterRetID, elemID, declID, sc, labels)
	}

	pos := l.pos(stmt.Start)
	iterName := l.tempName()
	pre = append(pre, l.emitTemp(sc, iterName, iterExpr, l.pos(iterable.Start), iterRetID))

	nextFn, stepTypeID, valFieldType, err := l.resolveCustomIteratorNext(iterRetType, iterRetID, iterable.Start)
	if err != nil {
		return nil, err
	}

	id := l.nextLoop + 1
	l.nextLoop = id
	bodyScope := l.childScope(sc, nir.DebugScopeLoop, bodyNode)
	l.nextFor++
	name := fmt.Sprintf("%s$for%d", decl.Name, l.nextFor)

	stepName := l.tempName()
	stepStmt := l.emitTemp(bodyScope, stepName, &nir.Expr{
		Op:       nir.OpCall,
		Function: nextFn,
		Args:     []nir.Expr{*localExpr(iterName, pos)},
		Pos:      pos,
	}, pos, stepTypeID)
	doneBreak := nir.Stmt{
		Op:   nir.OpIf,
		Cond: &nir.Expr{Op: nir.OpField, Name: "done", Operand: localExpr(stepName, pos), Pos: pos},
		Then: []nir.Stmt{{Op: nir.OpBreak, Target: id, Pos: pos}},
		Pos:  pos,
	}

	valField := &nir.Expr{Op: nir.OpField, Name: "value", Operand: localExpr(stepName, pos), Pos: pos}
	body := []nir.Stmt{stepStmt, doneBreak}
	var valExpr *nir.Expr
	if valFieldType != declID && l.types.isUnionMember(valFieldType, declID) {
		unwrapped := l.tempName()
		l.addTempBinding(bodyScope, unwrapped, declID, l.pos(declNode.Start))
		body = append(body, nir.Stmt{Op: nir.OpUnwrap, Name: unwrapped, Type: declID, Value: valField, Pos: l.pos(declNode.Start)})
		valExpr = localExpr(unwrapped, l.pos(declNode.Start))
	} else {
		valExpr = valField
	}

	if decl.Kind == frontend.DeclLet && l.boxedDecls[decl.ID] {
		boxStmts, err := l.emitBoxedDecl(bodyScope, decl, name, valExpr, declID, declNode.Start, false)
		if err != nil {
			return nil, err
		}
		body = append(body, boxStmts...)
	} else {
		l.reserved[name] = true
		bodyScope.define(decl.ID, name, decl.Kind == frontend.DeclLet)
		body = append(body, l.emitLet(bodyScope, name, valExpr, l.pos(declNode.Start), decl.Name, nir.DebugLocalLocal, declID, decl.Kind == frontend.DeclLet))
	}

	l.loops = append(l.loops, loopFrame{id: id, labels: labels})
	userBody, err := l.branchStmts(bodyNode, bodyScope)
	l.loops = l.loops[:len(l.loops)-1]
	if err != nil {
		return nil, err
	}
	body = append(body, userBody...)

	pre = append(pre, nir.Stmt{
		Op:   nir.OpWhile,
		ID:   id,
		Cond: &nir.Expr{Op: nir.OpBool, Value: json.RawMessage("true"), Pos: pos},
		Body: body,
		Pos:  pos,
	})
	return pre, nil
}

// forAwaitCustomAsyncIterable 降低对实现 [Symbol.asyncIterator]() 的自定义类的 for await...of 循环。
func (l *lowerer) forAwaitCustomAsyncIterable(stmt, declNode *frontend.Node, decl *frontend.Declaration, iterable, bodyNode *frontend.Node, resolvedIterType *frontend.Type, declID int, sc *scope, labels []string) ([]nir.Stmt, error) {
	iterExpr, pre, iterRetType, iterRetID, err := l.emitCallSymbolAsyncIterator(iterable, resolvedIterType, sc, 1)
	if err != nil {
		return nil, err
	}
	pos := l.pos(stmt.Start)
	if genObjID, elemID, ok := l.types.asyncGeneratorElemID(iterRetID); ok {
		awaitedGen := &nir.Expr{Op: nir.OpAwait, Type: genObjID, Operand: iterExpr, Pos: pos}
		return l.forOfGenerator(stmt, declNode, decl, iterable, bodyNode, awaitedGen, pre, genObjID, elemID, declID, sc, labels)
	}

	iterName := l.tempName()
	pre = append(pre, l.emitTemp(sc, iterName, iterExpr, l.pos(iterable.Start), iterRetID))

	nextFn, stepTypeID, stepIsPromise, valFieldType, err := l.resolveCustomAsyncIteratorNext(iterRetType, iterRetID, iterable.Start)
	if err != nil {
		return nil, err
	}

	id := l.nextLoop + 1
	l.nextLoop = id
	bodyScope := l.childScope(sc, nir.DebugScopeLoop, bodyNode)
	l.nextFor++
	name := fmt.Sprintf("%s$for%d", decl.Name, l.nextFor)

	stepName := l.tempName()
	nextCall := &nir.Expr{
		Op:       nir.OpCall,
		Function: nextFn,
		Args:     []nir.Expr{*localExpr(iterName, pos)},
		Pos:      pos,
	}
	var stepInit *nir.Expr
	if stepIsPromise {
		stepInit = &nir.Expr{Op: nir.OpAwait, Type: stepTypeID, Operand: nextCall, Pos: pos}
	} else {
		stepInit = nextCall
	}
	stepStmt := l.emitTemp(bodyScope, stepName, stepInit, pos, stepTypeID)
	doneBreak := nir.Stmt{
		Op:   nir.OpIf,
		Cond: &nir.Expr{Op: nir.OpField, Name: "done", Operand: localExpr(stepName, pos), Pos: pos},
		Then: []nir.Stmt{{Op: nir.OpBreak, Target: id, Pos: pos}},
		Pos:  pos,
	}

	valField := &nir.Expr{Op: nir.OpField, Name: "value", Operand: localExpr(stepName, pos), Pos: pos}
	body := []nir.Stmt{stepStmt, doneBreak}
	var valExpr *nir.Expr
	if valFieldType != declID && l.types.isUnionMember(valFieldType, declID) {
		unwrapped := l.tempName()
		l.addTempBinding(bodyScope, unwrapped, declID, l.pos(declNode.Start))
		body = append(body, nir.Stmt{Op: nir.OpUnwrap, Name: unwrapped, Type: declID, Value: valField, Pos: l.pos(declNode.Start)})
		valExpr = localExpr(unwrapped, l.pos(declNode.Start))
	} else {
		valExpr = valField
	}

	if decl.Kind == frontend.DeclLet && l.boxedDecls[decl.ID] {
		boxStmts, err := l.emitBoxedDecl(bodyScope, decl, name, valExpr, declID, declNode.Start, false)
		if err != nil {
			return nil, err
		}
		body = append(body, boxStmts...)
	} else {
		l.reserved[name] = true
		bodyScope.define(decl.ID, name, decl.Kind == frontend.DeclLet)
		body = append(body, l.emitLet(bodyScope, name, valExpr, l.pos(declNode.Start), decl.Name, nir.DebugLocalLocal, declID, decl.Kind == frontend.DeclLet))
	}

	l.loops = append(l.loops, loopFrame{id: id, labels: labels})
	userBody, err := l.branchStmts(bodyNode, bodyScope)
	l.loops = l.loops[:len(l.loops)-1]
	if err != nil {
		return nil, err
	}
	body = append(body, userBody...)

	pre = append(pre, nir.Stmt{
		Op:   nir.OpWhile,
		ID:   id,
		Cond: &nir.Expr{Op: nir.OpBool, Value: json.RawMessage("true"), Pos: pos},
		Body: body,
		Pos:  pos,
	})
	return pre, nil
}
