package lower

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// lowerStmtSlice 按源码顺序降低语句切片；遇到 `using` / `await using` 声明时，
// 将同块内的后续语句包进确定性 `OpTry { HasFinally: true }`，从而在正常退出、
// return、break、continue 与异常展开路径上均保证严格 LIFO 资源释放（零 NIR Schema 变更）。
func (l *lowerer) lowerStmtSlice(stmts []frontend.Node, sc *scope) ([]nir.Stmt, error) {
	body, hoisted, err := l.prebindNestedFunctions(stmts, sc)
	if err != nil {
		return nil, err
	}
	for i := range stmts {
		if hoisted[i] {
			continue
		}
		st := &stmts[i]
		if st.Kind == "VariableStatement" {
			if list := variableList(st); list != nil && (list.Op == "using" || list.Op == "await-using") {
				wrapped, err := l.lowerUsingDecls(st, list.Op == "await-using", list.Children, stmts[i+1:], sc)
				if err != nil {
					return nil, err
				}
				return append(body, wrapped...), nil
			}
		}
		lowered, err := l.statement(st, sc)
		if err != nil {
			return nil, err
		}
		body = append(body, lowered...)
	}
	return body, nil
}

// lowerUsingDecls 递归嵌套降低同一条 `using` / `await using` 语句中的每个声明及其后的块内语句，
// 确保同一语句内 `using a = ..., b = ...` 同样严格按 LIFO（先 b 后 a）顺序释放。
func (l *lowerer) lowerUsingDecls(stmt *frontend.Node, isAwait bool, decls []frontend.Node, restStmts []frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if len(decls) == 0 {
		return l.lowerStmtSlice(restStmts, sc)
	}
	declNode := &decls[0]
	if declNode.Kind != "VariableDeclaration" || declNode.Decl == 0 {
		return nil, l.fail(declNode.Start, "lower.bad-declaration", "using 声明缺少局部声明身份")
	}
	decl, ok := l.facts.Declaration(declNode.Decl)
	if !ok || decl.Kind != frontend.DeclLocal {
		return nil, l.fail(declNode.Start, "lower.bad-declaration", "using 变量的声明身份 %d 不合法", declNode.Decl)
	}
	wantID, err := l.valueTypeID(decl.Type)
	if err != nil {
		return nil, l.fail(decl.Start, "lower.bad-type", "using 绑定 %q：%v", decl.Name, err)
	}
	if len(declNode.Children) != 1 {
		return nil, l.fail(declNode.Start, "lower.missing-value", "using 绑定 %q 缺少初始值", decl.Name)
	}
	value, pre, err := l.valueAs(&declNode.Children[0], wantID, "using 绑定 "+decl.Name, sc, 1)
	if err != nil {
		return nil, err
	}
	nirName := l.uniqueLocalName(decl.Name)
	if !sc.define(decl.ID, nirName, false) {
		return nil, l.fail(decl.Start, "lower.duplicate-name", "using 绑定 %q 在同一个块里重复定义", decl.Name)
	}
	out := append(pre, l.emitLet(sc, nirName, value, l.pos(declNode.Start), decl.Name, nir.DebugLocalLocal, wantID, false))

	tryBody, err := l.lowerUsingDecls(stmt, isAwait, decls[1:], restStmts, sc)
	if err != nil {
		return nil, err
	}
	finallyScope := l.childScope(sc, nir.DebugScopeBranch, declNode)
	finallyBody, err := l.emitDisposeStmts(decl, wantID, isAwait, declNode.Start, finallyScope)
	if err != nil {
		return nil, err
	}
	out = append(out, nir.Stmt{
		Op:         nir.OpTry,
		Body:       tryBody,
		HasFinally: true,
		Finally:    finallyBody,
		Pos:        l.pos(stmt.Start),
	})
	return out, nil
}

// emitDisposeStmts 为单个 using / await using 绑定生成 finally 清理语句：
// - 非空类实例：直接调用 [Symbol.dispose]() 或 [Symbol.asyncDispose]()（支持继承链虚分派 $vcall$）
// - 可空联合 T | null / T | undefined：先检查非空标签，再 OpUnwrap 后调用释放方法
// - 若为 await using 且释放方法返回 Promise<...>，自动追加 OpAwait
func (l *lowerer) emitDisposeStmts(decl *frontend.Declaration, wantID int, isAwait bool, offset int, sc *scope) ([]nir.Stmt, error) {
	pos := l.pos(offset)
	resolved := l.facts.ResolveType(decl.Type)
	if len(l.types.subst) > 0 && l.facts.ContainsTypeParameter(resolved) {
		if sub, err := l.substituteCurrent(resolved); err == nil && sub != nil {
			resolved = l.facts.ResolveType(sub)
		}
	}

	// 可空联合 T | null 或 T | undefined：仅在非空时拆箱并释放。
	if uDef := l.types.unionDef(wantID); uDef != nil {
		payloadID, nullishID, ok := nullishMembers(uDef)
		if !ok {
			return nil, l.fail(offset, "lower.bad-type", "using 绑定 %q 的联合类型必须是可空联合 T | null / T | undefined", decl.Name)
		}
		var payloadFT *frontend.Type
		if resolved.Kind == frontend.KindUnion {
			for i := range resolved.Members {
				m := l.facts.ResolveType(&resolved.Members[i])
				if m.Kind != frontend.KindNull && m.Kind != frontend.KindUndefined {
					payloadFT = m
					break
				}
			}
		}
		if payloadFT == nil {
			return nil, l.fail(offset, "lower.bad-type", "无法确定 using 绑定 %q 的非空资源类型", decl.Name)
		}
		unwrapName := l.tempName()
		l.addTempBinding(sc, unwrapName, payloadID, pos)
		thenBody := []nir.Stmt{{
			Op:    nir.OpUnwrap,
			Name:  unwrapName,
			Type:  payloadID,
			Value: localExpr(decl.Name, pos),
			Pos:   pos,
		}}
		callStmts, err := l.emitDisposeCall(localExpr(unwrapName, pos), payloadFT, payloadID, isAwait, offset, sc)
		if err != nil {
			return nil, err
		}
		thenBody = append(thenBody, callStmts...)
		return []nir.Stmt{{
			Op: nir.OpIf,
			Cond: &nir.Expr{
				Op: nir.OpNot,
				Operand: &nir.Expr{
					Op:      nir.OpIs,
					Type:    nullishID,
					Operand: localExpr(decl.Name, pos),
					Pos:     pos,
				},
				Pos: pos,
			},
			Then: thenBody,
			Pos:  pos,
		}}, nil
	}

	return l.emitDisposeCall(localExpr(decl.Name, pos), resolved, wantID, isAwait, offset, sc)
}

func (l *lowerer) emitDisposeCall(recv *nir.Expr, recvFT *frontend.Type, recvID int, isAwait bool, offset int, sc *scope) ([]nir.Stmt, error) {
	pos := l.pos(offset)
	if recvFT == nil || recvFT.Kind != frontend.KindObject || recvFT.Name == "" {
		return nil, l.fail(offset, "lower.bad-type", "using 资源必须是实现释放协议的类实例")
	}
	var ownerCls, meth *frontend.Declaration
	if isAwait {
		ownerCls, meth = l.findDisposeMethodByName(recvFT.Name, "[Symbol.asyncDispose]")
		if meth == nil {
			ownerCls, meth = l.findDisposeMethodByName(recvFT.Name, "[Symbol.dispose]")
		}
	} else {
		ownerCls, meth = l.findDisposeMethodByName(recvFT.Name, "[Symbol.dispose]")
	}
	if ownerCls == nil || meth == nil {
		return nil, l.fail(offset, "lower.unknown-callee", "类 %q 未实现所需的释放方法", recvFT.Name)
	}

	var targetFn string
	var resultID int
	if len(ownerCls.TypeParams) > 0 {
		subst, typeIDs, err := l.resolveGenericMethodSubst(ownerCls, meth, recvFT, nil, meth.Result, offset)
		if err != nil {
			return nil, err
		}
		inst, err := l.instantiateClassMethod(ownerCls, meth, subst, typeIDs, offset)
		if err != nil {
			return nil, err
		}
		targetFn = inst.name
		resultID = inst.fn.Result
	} else {
		targetFn = l.classMethodName(ownerCls, meth)
		if rootID := l.classRoot[ownerCls.ID]; rootID != 0 {
			if vName, isVirt := l.virtualMethods[rootID][meth.Name]; isVirt {
				targetFn = vName
			}
		}
		var err error
		resultID, err = l.types.id(meth.Result)
		if err != nil {
			return nil, l.fail(offset, "lower.bad-type", "释放方法返回类型：%v", err)
		}
	}

	callExpr := &nir.Expr{
		Op:       nir.OpCall,
		Function: targetFn,
		Args:     []nir.Expr{*recv},
		Pos:      pos,
	}
	if isAwait {
		if pDef := l.types.promiseDef(resultID); pDef != nil {
			callExpr = &nir.Expr{
				Op:      nir.OpAwait,
				Type:    pDef.Element,
				Operand: callExpr,
				Pos:     pos,
			}
		}
	}
	return []nir.Stmt{{
		Op:    nir.OpDiscard,
		Value: callExpr,
		Pos:   pos,
	}}, nil
}

func (l *lowerer) findDisposeMethodByName(className, methodName string) (*frontend.Declaration, *frontend.Declaration) {
	for _, cls := range l.classByName[className] {
		if ownerCls, m := l.findClassMethodChain(cls.ID, methodName, false); ownerCls != nil && m != nil {
			return ownerCls, m
		}
	}
	return nil, nil
}
