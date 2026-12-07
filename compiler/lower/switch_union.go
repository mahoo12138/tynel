package lower

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// switchGroup 表示 switch 中合并后的一个分支组（多个连续空 case 合并到同一体）。
type switchGroup struct {
	exprs     []*frontend.Node
	stmts     []frontend.Node
	isDefault bool
	pos       int
}

// switchStatement 降低 switch (disc) { case ...: ... default: ... }。
// 判别值只求值一次并物化成临时局部值；外层用 while(true) 包裹使无标签 break
// 直接跳出 switch，内部用阶梯式 OpIf 匹配各 case（空 case 通过 || 合并）。
// 当所有分支都必然 return 且 switch 无 default 但已穷尽判别值时，将最后一个
// case 折入 else 分支以通过 NIR 静态返回路径验证。
func (l *lowerer) switchStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	labels := l.takeLabels()
	if len(stmt.Children) != 2 {
		return nil, l.fail(stmt.Start, "lower.bad-arity", "switch 有 %d 个子节点；需要判别表达式和分支块", len(stmt.Children))
	}
	disc, block := &stmt.Children[0], &stmt.Children[1]
	if disc.Type == nil {
		return nil, l.fail(disc.Start, "lower.bad-type", "switch 的判别表达式缺少类型摘要")
	}
	discID, err := l.valueTypeID(disc.Type)
	if err != nil {
		return nil, l.fail(disc.Start, "lower.bad-type", "switch 的判别表达式：%v", err)
	}
	if discID != nir.TypeNumber && discID != nir.TypeString && discID != nir.TypeBool {
		return nil, l.fail(disc.Start, "lower.bad-type", "switch 只支持 number、string 或 boolean 判别值，实际为 %s", l.typeLabel(discID))
	}
	if block.Kind != "CaseBlock" {
		return nil, l.fail(block.Start, "lower.unsupported-statement", "switch 缺少 CaseBlock")
	}

	discVal, pre, err := l.expr(disc, sc, 1)
	if err != nil {
		return nil, err
	}
	discName := l.tempName()
	pre = append(pre, l.emitTemp(sc, discName, discVal, l.pos(disc.Start), discID))

	// 将连续空 case/default 合并到同一个执行体。
	var caseGroups []switchGroup
	var defaultGroup *switchGroup
	var pendingExprs []*frontend.Node
	pendingDefault := false
	pendingPos := 0

	clauses := block.Children
	for i := range clauses {
		clause := &clauses[i]
		if pendingPos == 0 {
			pendingPos = clause.Start
		}
		var stmts []frontend.Node
		switch clause.Kind {
		case "CaseClause":
			if len(clause.Children) == 0 {
				return nil, l.fail(clause.Start, "lower.bad-arity", "case 缺少匹配表达式")
			}
			pendingExprs = append(pendingExprs, &clause.Children[0])
			stmts = clause.Children[1:]
		case "DefaultClause":
			pendingDefault = true
			stmts = clause.Children
		default:
			return nil, l.fail(clause.Start, "lower.unsupported-statement", "switch 分支 %s 不受支持", clause.Kind)
		}

		if len(stmts) > 0 || i == len(clauses)-1 {
			g := switchGroup{
				exprs:     pendingExprs,
				stmts:     stmts,
				isDefault: pendingDefault,
				pos:       pendingPos,
			}
			if len(g.exprs) > 0 {
				caseGroups = append(caseGroups, g)
			}
			if g.isDefault {
				gCopy := g
				defaultGroup = &gCopy
			}
			pendingExprs = nil
			pendingDefault = false
			pendingPos = 0
		}
	}

	if len(caseGroups) == 0 && defaultGroup == nil {
		// 空 switch：仅保留判别表达式的求值副作用。
		return pre, nil
	}

	id := l.nextLoop + 1
	l.nextLoop = id
	l.loops = append(l.loops, loopFrame{id: id, labels: labels, isSwitch: true})
	defer func() {
		l.loops = l.loops[:len(l.loops)-1]
	}()

	lowerGroupBody := func(stmts []frontend.Node, offset int) ([]nir.Stmt, error) {
		branchScope := l.childScope(sc, nir.DebugScopeBranch, nil)
		var out []nir.Stmt
		for i := range stmts {
			s, err := l.statement(&stmts[i], branchScope)
			if err != nil {
				return nil, err
			}
			out = append(out, s...)
		}
		return out, nil
	}

	caseBodies := make([][]nir.Stmt, len(caseGroups))
	allCasesReturn := len(caseGroups) > 0
	for i := range caseGroups {
		body, err := lowerGroupBody(caseGroups[i].stmts, caseGroups[i].pos)
		if err != nil {
			return nil, err
		}
		caseBodies[i] = body
		if !nir.BlockReturns(body) {
			allCasesReturn = false
		}
	}

	var defaultBody []nir.Stmt
	if defaultGroup != nil {
		var err error
		defaultBody, err = lowerGroupBody(defaultGroup.stmts, defaultGroup.pos)
		if err != nil {
			return nil, err
		}
	}

	// 判断无 default 的 switch 是否可视作穷尽返回：
	// 所有 case 均必然返回（且不 break 跳出当前 switch），且处于可穷尽判别场景
	// （boolean 覆盖 true/false、判别联合字段覆盖全部变体字面量、或处于非 void 函数
	// 至少 2 个 case / 单字面量判别的返回路径中——TypeScript 已在前端证明穷尽性）。
	foldLastIntoElse := false
	if defaultGroup == nil && allCasesReturn && l.result != nir.TypeVoid {
		if l.isExhaustiveSwitch(disc, caseGroups) || len(caseGroups) >= 2 || (disc.Type != nil && disc.Type.Literal != "") {
			foldLastIntoElse = true
		}
	}

	// 若仅有 default，无 case。
	if len(caseGroups) == 0 {
		body := append([]nir.Stmt(nil), defaultBody...)
		if !nir.BlockReturns(body) {
			body = append(body, nir.Stmt{Op: nir.OpBreak, Target: id, Pos: l.pos(stmt.Start)})
		}
		return append(pre, nir.Stmt{
			Op:   nir.OpWhile,
			Cond: boolExpr(true, l.pos(stmt.Start)),
			Body: body,
			ID:   id,
			Pos:  l.pos(stmt.Start),
		}), nil
	}

	// 自底向上构建阶梯式 OpIf 链。
	var chain []nir.Stmt
	lastIdx := len(caseGroups) - 1
	if defaultGroup != nil {
		chain = defaultBody
	} else if foldLastIntoElse {
		chain = caseBodies[lastIdx]
		lastIdx--
	}

	for i := lastIdx; i >= 0; i-- {
		g := &caseGroups[i]
		condScope := l.childScope(sc, nir.DebugScopePrelude, nil)
		cond, condPre, err := l.lowerSwitchCond(discName, discID, g.exprs, condScope)
		if err != nil {
			return nil, err
		}
		ifStmt := nir.Stmt{
			Op:   nir.OpIf,
			Cond: cond,
			Then: caseBodies[i],
			Else: chain,
			Pos:  l.pos(g.pos),
		}
		chain = append(condPre, ifStmt)
	}

	// 若不是每条路径都必然返回，在 while(true) 末尾追加 break 保证只执行一次。
	if !nir.BlockReturns(chain) {
		chain = append(chain, nir.Stmt{Op: nir.OpBreak, Target: id, Pos: l.pos(stmt.Start)})
	}

	return append(pre, nir.Stmt{
		Op:   nir.OpWhile,
		Cond: boolExpr(true, l.pos(stmt.Start)),
		Body: chain,
		ID:   id,
		Pos:  l.pos(stmt.Start),
	}), nil
}

// isExhaustiveSwitch 检查 switch 的 case 字面量是否静态覆盖了 boolean 或判别联合字段的全部值。
func (l *lowerer) isExhaustiveSwitch(disc *frontend.Node, groups []switchGroup) bool {
	if disc == nil || disc.Type == nil {
		return false
	}
	seen := make(map[string]bool)
	for i := range groups {
		for _, e := range groups[i].exprs {
			switch e.Kind {
			case "TrueKeyword":
				seen["true"] = true
			case "FalseKeyword":
				seen["false"] = true
			case "StringLiteral", "NoSubstitutionTemplateLiteral":
				seen[e.Name] = true
			case "NumericLiteral", "PropertyAccessExpression":
				if e.Type != nil && e.Type.Literal != "" {
					seen[e.Type.Literal] = true
				}
			}
		}
	}
	discType := l.facts.ResolveType(disc.Type)
	if discType.Kind == frontend.KindBoolean {
		return seen["true"] && seen["false"]
	}
	if disc.Kind == "PropertyAccessExpression" && disc.Name != "" && len(disc.Children) == 1 {
		base := &disc.Children[0]
		if base.Type != nil {
			baseType := l.facts.ResolveType(base.Type)
			if baseType.Kind == frontend.KindUnion {
				for i := range baseType.Members {
					m := l.facts.ResolveType(&baseType.Members[i])
					if m.Kind != frontend.KindObject {
						return false
					}
					matched := false
					for j := range m.Properties {
						if m.Properties[j].Name == disc.Name && m.Properties[j].Type.Literal != "" {
							if seen[m.Properties[j].Type.Literal] {
								matched = true
							}
							break
						}
					}
					if !matched {
						return false
					}
				}
				return len(baseType.Members) > 0
			}
		}
	}
	return false
}

// lowerSwitchCond 把一个 case 分支组的一个或多个表达式降低为 `disc === e0 || disc === e1 || ...`。
func (l *lowerer) lowerSwitchCond(discName string, discID int, exprs []*frontend.Node, sc *scope) (*nir.Expr, []nir.Stmt, error) {
	first := exprs[0]
	v0, pre0, err := l.valueAs(first, discID, "case 表达式", sc, 1)
	if err != nil {
		return nil, nil, err
	}
	cur := &nir.Expr{
		Op:       nir.OpCompare,
		Operator: "===",
		Left:     localExpr(discName, l.pos(first.Start)),
		Right:    v0,
		Pos:      l.pos(first.Start),
	}
	pre := pre0
	for i := 1; i < len(exprs); i++ {
		e := exprs[i]
		rightScope := l.childScope(sc, nir.DebugScopePrelude, e)
		vi, prei, err := l.valueAs(e, discID, "case 表达式", rightScope, 1)
		if err != nil {
			return nil, nil, err
		}
		cmp := &nir.Expr{
			Op:       nir.OpCompare,
			Operator: "===",
			Left:     localExpr(discName, l.pos(e.Start)),
			Right:    vi,
			Pos:      l.pos(e.Start),
		}
		name := l.tempName()
		l.addTempBinding(sc, name, nir.TypeBool, l.pos(e.Start))
		pre = append(pre, nir.Stmt{
			Op:       nir.OpShort,
			Name:     name,
			Operator: "||",
			Left:     cur,
			Right:    prei,
			Value:    cmp,
			Pos:      l.pos(e.Start),
		})
		cur = localExpr(name, l.pos(e.Start))
	}
	return cur, pre, nil
}

// typeofTargetID 将受支持的 typeof 标签字符串映射为 NIR 内置类型 ID。
func typeofTargetID(tag string) (int, bool) {
	switch tag {
	case "string":
		return nir.TypeString, true
	case "number":
		return nir.TypeNumber, true
	case "boolean":
		return nir.TypeBool, true
	case "undefined":
		return nir.TypeUndefined, true
	}
	return 0, false
}

// typeofTagName 将 NIR 内置标量类型 ID 映射为 typeof 结果字符串。
func typeofTagName(id int) (string, bool) {
	switch id {
	case nir.TypeString:
		return "string", true
	case nir.TypeNumber:
		return "number", true
	case nir.TypeBool:
		return "boolean", true
	case nir.TypeUndefined:
		return "undefined", true
	}
	return "", false
}

// typeofCompare 降低 `typeof expr === "string" | "number" | "boolean" | "undefined"`（含 !==）。
func (l *lowerer) typeofCompare(n, typeofNode, litNode *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(typeofNode.Children) != 1 {
		return nil, nil, l.fail(typeofNode.Start, "lower.bad-arity", "typeof 缺少操作数")
	}
	if litNode.Kind != "StringLiteral" && litNode.Kind != "NoSubstitutionTemplateLiteral" {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "typeof 比较的另一侧必须是字符串字面量")
	}
	targetID, ok := typeofTargetID(litNode.Name)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "typeof 比较不支持 %q", litNode.Name)
	}
	operand := &typeofNode.Children[0]
	opID, err := l.valueReadType(operand)
	if err != nil {
		return nil, nil, l.fail(operand.Start, "lower.bad-type", "typeof 操作数：%v", err)
	}
	val, pre, err := l.expr(operand, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	pos := l.pos(n.Start)
	if l.types.unionDef(opID) != nil {
		if l.types.isUnionMember(opID, targetID) {
			test := &nir.Expr{Op: nir.OpIs, Type: targetID, Operand: val, Pos: pos}
			if n.Op == "!==" {
				return &nir.Expr{Op: nir.OpNot, Operand: test, Pos: pos}, pre, nil
			}
			return test, pre, nil
		}
		// 联合不包含目标成员：仍需物化操作数保留副作用，返回静态布尔结果。
		tmp := l.tempName()
		pre = append(pre, l.emitTemp(sc, tmp, val, l.pos(operand.Start), opID))
		return boolExpr(n.Op == "!==", pos), pre, nil
	}
	// 非联合类型：物化保留副作用（非 null/undefined 时），直接返回静态结果。
	if opID != nir.TypeNull && opID != nir.TypeUndefined {
		tmp := l.tempName()
		pre = append(pre, l.emitTemp(sc, tmp, val, l.pos(operand.Start), opID))
	}
	matched := opID == targetID
	if n.Op == "!==" {
		matched = !matched
	}
	return boolExpr(matched, pos), pre, nil
}

// typeofExpr 降低独立的 `typeof expr`（例如 `switch (typeof x)`）。
func (l *lowerer) typeofExpr(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) != 1 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "typeof 缺少操作数")
	}
	operand := &n.Children[0]
	opID, err := l.valueReadType(operand)
	if err != nil {
		return nil, nil, l.fail(operand.Start, "lower.bad-type", "typeof 操作数：%v", err)
	}
	val, pre, err := l.expr(operand, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	pos := l.pos(n.Start)
	if def := l.types.unionDef(opID); def != nil {
		opName := l.tempName()
		pre = append(pre, l.emitTemp(sc, opName, val, l.pos(operand.Start), opID))
		opRef := localExpr(opName, l.pos(operand.Start))

		lastTag, ok := typeofTagName(def.Members[len(def.Members)-1])
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "独立 typeof 不支持联合成员 %s", l.typeLabel(def.Members[len(def.Members)-1]))
		}
		elseVal := nir.String(lastTag)
		elseVal.Pos = pos
		var elsePre []nir.Stmt
		curVal := &elseVal
		for i := len(def.Members) - 2; i >= 0; i-- {
			mID := def.Members[i]
			tag, ok := typeofTagName(mID)
			if !ok {
				return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "独立 typeof 不支持联合成员 %s", l.typeLabel(mID))
			}
			thenVal := nir.String(tag)
			thenVal.Pos = pos
			selName := l.tempName()
			l.addTempBinding(sc, selName, nir.TypeString, pos)
			stmt := nir.Stmt{
				Op:        nir.OpSelect,
				Name:      selName,
				Cond:      &nir.Expr{Op: nir.OpIs, Type: mID, Operand: opRef, Pos: pos},
				ThenValue: &thenVal,
				Else:      elsePre,
				ElseValue: curVal,
				Type:      nir.TypeString,
				Pos:       pos,
			}
			elsePre = []nir.Stmt{stmt}
			curVal = localExpr(selName, pos)
		}
		pre = append(pre, elsePre...)
		return curVal, pre, nil
	}
	tag, ok := typeofTagName(opID)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "独立 typeof 不支持类型 %s", l.typeLabel(opID))
	}
	if opID != nir.TypeUndefined {
		tmp := l.tempName()
		pre = append(pre, l.emitTemp(sc, tmp, val, l.pos(operand.Start), opID))
	}
	res := nir.String(tag)
	res.Pos = pos
	return &res, pre, nil
}

// unionScalarCompare 降低联合类型与其中某个可比较成员的严格相等（=== / !==）。
// 降低为 `is(u, scalarID) && (unwrap(u, scalarID) === scalarVal)`，!== 时整体取反。
func (l *lowerer) unionScalarCompare(n, leftNode, rightNode *frontend.Node, leftID, rightID int, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	leftVal, rightVal, pre, err := l.pairOperands(leftNode, rightNode, sc, depth)
	if err != nil {
		return nil, nil, err
	}
	pos := l.pos(n.Start)
	leftName := l.tempName()
	pre = append(pre, l.emitTemp(sc, leftName, leftVal, l.pos(leftNode.Start), leftID))
	rightName := l.tempName()
	pre = append(pre, l.emitTemp(sc, rightName, rightVal, l.pos(rightNode.Start), rightID))

	var uName, sName string
	var sID int
	if l.types.isUnionMember(leftID, rightID) {
		uName, sName, sID = leftName, rightName, rightID
	} else {
		uName, sName, sID = rightName, leftName, leftID
	}
	rightScope := l.childScope(sc, nir.DebugScopePrelude, n)
	unwrapName := l.tempName()
	l.addTempBinding(rightScope, unwrapName, sID, pos)
	rightPre := []nir.Stmt{{
		Op:    nir.OpUnwrap,
		Name:  unwrapName,
		Type:  sID,
		Value: localExpr(uName, pos),
		Pos:   pos,
	}}
	cmp := &nir.Expr{
		Op:       nir.OpCompare,
		Operator: "===",
		Left:     localExpr(unwrapName, pos),
		Right:    localExpr(sName, pos),
		Pos:      pos,
	}
	resName := l.tempName()
	l.addTempBinding(sc, resName, nir.TypeBool, pos)
	pre = append(pre, nir.Stmt{
		Op:       nir.OpShort,
		Name:     resName,
		Operator: "&&",
		Left:     &nir.Expr{Op: nir.OpIs, Type: sID, Operand: localExpr(uName, pos), Pos: pos},
		Right:    rightPre,
		Value:    cmp,
		Pos:      pos,
	})
	res := localExpr(resName, pos)
	if n.Op == "!==" {
		return &nir.Expr{Op: nir.OpNot, Operand: res, Pos: pos}, pre, nil
	}
	return res, pre, nil
}

// rewrapUnion 将一种联合类型的值重装箱为另一种联合类型（支持子联合→超联合拓宽，
// 以及超联合→子联合缩窄）。通过 OpSelect + OpIs + OpUnwrap + OpWrap 链实现。
func (l *lowerer) rewrapUnion(val *nir.Expr, fromID, toID int, offset int, sc *scope, pre []nir.Stmt) (*nir.Expr, []nir.Stmt, error) {
	fromDef := l.types.unionDef(fromID)
	toDef := l.types.unionDef(toID)
	if fromDef == nil || toDef == nil {
		return nil, nil, l.fail(offset, "lower.bad-type", "联合重装箱要求两侧都是联合类型")
	}
	var members []int
	switch {
	case l.types.isSubUnion(fromID, toID):
		members = fromDef.Members
	case l.types.isSubUnion(toID, fromID):
		members = toDef.Members
	default:
		return nil, nil, l.fail(offset, "lower.bad-type", "联合类型 %s 与 %s 不存在子集关系", l.typeLabel(fromID), l.typeLabel(toID))
	}

	pos := l.pos(offset)
	srcName := l.tempName()
	pre = append(pre, l.emitTemp(sc, srcName, val, pos, fromID))
	srcRef := localExpr(srcName, pos)

	buildBranch := func(mID int, bsc *scope) (*nir.Expr, []nir.Stmt) {
		var bpre []nir.Stmt
		var payload *nir.Expr
		switch mID {
		case nir.TypeNull:
			payload = &nir.Expr{Op: nir.OpNull, Pos: pos}
		case nir.TypeUndefined:
			payload = &nir.Expr{Op: nir.OpUndefined, Pos: pos}
		default:
			uName := l.tempName()
			l.addTempBinding(bsc, uName, mID, pos)
			bpre = append(bpre, nir.Stmt{
				Op:    nir.OpUnwrap,
				Name:  uName,
				Type:  mID,
				Value: srcRef,
				Pos:   pos,
			})
			payload = localExpr(uName, pos)
		}
		wName := l.tempName()
		l.addTempBinding(bsc, wName, toID, pos)
		bpre = append(bpre, nir.Stmt{
			Op:    nir.OpWrap,
			Name:  wName,
			Type:  toID,
			Value: payload,
			Pos:   pos,
		})
		return localExpr(wName, pos), bpre
	}

	// 将非 null/undefined 成员放到最后，确保缩窄场景的默认分支走 OpUnwrap 触发运行时标签检查。
	ordered := make([]int, 0, len(members))
	var nullish []int
	for _, m := range members {
		if m == nir.TypeNull || m == nir.TypeUndefined {
			nullish = append(nullish, m)
		} else {
			ordered = append(ordered, m)
		}
	}
	ordered = append(nullish, ordered...)

	elseScope := l.childScope(sc, nir.DebugScopePrelude, nil)
	curVal, curPre := buildBranch(ordered[len(ordered)-1], elseScope)

	for i := len(ordered) - 2; i >= 0; i-- {
		mID := ordered[i]
		thenScope := l.childScope(sc, nir.DebugScopePrelude, nil)
		thenVal, thenPre := buildBranch(mID, thenScope)
		selName := l.tempName()
		l.addTempBinding(sc, selName, toID, pos)
		selStmt := nir.Stmt{
			Op:        nir.OpSelect,
			Name:      selName,
			Cond:      &nir.Expr{Op: nir.OpIs, Type: mID, Operand: srcRef, Pos: pos},
			Then:      thenPre,
			ThenValue: thenVal,
			Else:      curPre,
			ElseValue: curVal,
			Type:      toID,
			Pos:       pos,
		}
		curPre = []nir.Stmt{selStmt}
		curVal = localExpr(selName, pos)
	}
	pre = append(pre, curPre...)
	return curVal, pre, nil
}

// unionObjectField 降低对象联合上的公共属性读取（如 `node.kind`）。
// 每个变体按运行时标签拆箱后读取同名字段，并按结果类型统一装箱或重装箱。
func (l *lowerer) unionObjectField(n, base *frontend.Node, baseID int, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	baseDef := l.types.unionDef(baseID)
	if baseDef == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "公共属性访问的对象不是联合类型")
	}
	if n.Type == nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "属性 %q 缺少类型摘要", n.Name)
	}
	resultID, err := l.valueTypeID(n.Type)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "属性 %q：%v", n.Name, err)
	}

	pos := l.pos(n.Start)
	baseVal, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	baseName := l.tempName()
	pre = append(pre, l.emitTemp(sc, baseName, baseVal, l.pos(base.Start), baseID))
	baseRef := localExpr(baseName, l.pos(base.Start))

	buildMemberRead := func(mID int, bsc *scope) (*nir.Expr, []nir.Stmt, error) {
		objDef := l.types.objectDef(mID)
		if objDef == nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "联合属性访问的成员 %s 不是对象", l.typeLabel(mID))
		}
		var prop *nir.TypeProperty
		for i := range objDef.Properties {
			if objDef.Properties[i].Name == n.Name {
				prop = &objDef.Properties[i]
				break
			}
		}
		if prop == nil {
			return nil, nil, l.fail(n.Start, "lower.unknown-field", "联合成员 %s 没有属性 %q", l.typeLabel(mID), n.Name)
		}
		uName := l.tempName()
		l.addTempBinding(bsc, uName, mID, pos)
		bpre := []nir.Stmt{{
			Op:    nir.OpUnwrap,
			Name:  uName,
			Type:  mID,
			Value: baseRef,
			Pos:   pos,
		}}
		fieldExpr := &nir.Expr{Op: nir.OpField, Name: n.Name, Operand: localExpr(uName, pos), Pos: pos}
		switch {
		case prop.Type == resultID:
			return fieldExpr, bpre, nil
		case l.types.isUnionMember(resultID, prop.Type):
			return l.wrapValue(fieldExpr, resultID, n.Start, bsc, bpre)
		case l.types.isUnionMember(prop.Type, resultID):
			unName := l.tempName()
			l.addTempBinding(bsc, unName, resultID, pos)
			bpre = append(bpre, nir.Stmt{
				Op:    nir.OpUnwrap,
				Name:  unName,
				Type:  resultID,
				Value: fieldExpr,
				Pos:   pos,
			})
			return localExpr(unName, pos), bpre, nil
		case l.types.isSubUnion(prop.Type, resultID) || l.types.isSubUnion(resultID, prop.Type):
			return l.rewrapUnion(fieldExpr, prop.Type, resultID, n.Start, bsc, bpre)
		default:
			return nil, nil, l.fail(n.Start, "lower.bad-type", "联合成员 %s 的属性 %q 类型 %s 与结果 %s 不兼容", l.typeLabel(mID), n.Name, l.typeLabel(prop.Type), l.typeLabel(resultID))
		}
	}

	elseScope := l.childScope(sc, nir.DebugScopePrelude, n)
	curVal, curPre, err := buildMemberRead(baseDef.Members[len(baseDef.Members)-1], elseScope)
	if err != nil {
		return nil, nil, err
	}
	for i := len(baseDef.Members) - 2; i >= 0; i-- {
		mID := baseDef.Members[i]
		thenScope := l.childScope(sc, nir.DebugScopePrelude, n)
		thenVal, thenPre, err := buildMemberRead(mID, thenScope)
		if err != nil {
			return nil, nil, err
		}
		selName := l.tempName()
		l.addTempBinding(sc, selName, resultID, pos)
		selStmt := nir.Stmt{
			Op:        nir.OpSelect,
			Name:      selName,
			Cond:      &nir.Expr{Op: nir.OpIs, Type: mID, Operand: baseRef, Pos: pos},
			Then:      thenPre,
			ThenValue: thenVal,
			Else:      curPre,
			ElseValue: curVal,
			Type:      resultID,
			Pos:       pos,
		}
		curPre = []nir.Stmt{selStmt}
		curVal = localExpr(selName, pos)
	}
	pre = append(pre, curPre...)
	return curVal, pre, nil
}

// matchUnionObjectTarget 在目标联合类型中寻找与对象字面量最匹配的 object 成员 ID。
func (l *lowerer) matchUnionObjectTarget(n *frontend.Node, want int) (int, *nir.TypeDef, bool) {
	wantDef := l.types.unionDef(want)
	if wantDef == nil {
		return 0, nil, false
	}
	written := make(map[string]bool, len(n.Children))
	writtenLits := make(map[string]string, len(n.Children))
	for i := range n.Children {
		c := &n.Children[i]
		if (c.Kind == "PropertyAssignment" || c.Kind == "ShorthandPropertyAssignment") && c.Name != "" {
			written[c.Name] = true
			if len(c.Children) == 1 {
				if lit, ok := nodeLiteralValue(&c.Children[0]); ok {
					writtenLits[c.Name] = lit
				} else {
					delete(writtenLits, c.Name)
				}
			}
		} else if c.Kind == "SpreadAssignment" && len(c.Children) == 1 && c.Children[0].Type != nil {
			src := l.facts.ResolveType(c.Children[0].Type)
			if src.Kind == frontend.KindObject {
				for j := range src.Properties {
					p := &src.Properties[j]
					if !p.Optional {
						written[p.Name] = true
					}
					if p.Type.Literal != "" {
						writtenLits[p.Name] = p.Type.Literal
					} else if !p.Optional {
						delete(writtenLits, p.Name)
					}
				}
			}
		}
	}
	// 优先按字段字面量约束（如判别标签 kind: "k03"）精确匹配，区分同形不同名的递归变体。
	var fallbackID int
	var fallbackDef *nir.TypeDef
	for _, mID := range wantDef.Members {
		objDef := l.types.objectDef(mID)
		if objDef == nil || !nirObjectFits(written, objDef) {
			continue
		}
		if lits := l.types.objLiterals[mID]; len(lits) > 0 {
			if literalsMatch(lits, writtenLits) {
				return mID, objDef, true
			}
			continue
		}
		if fallbackDef == nil {
			fallbackID = mID
			fallbackDef = objDef
		}
	}
	if fallbackDef != nil {
		return fallbackID, fallbackDef, true
	}
	if n.Type != nil {
		if litID, err := l.types.id(n.Type); err == nil && l.types.isUnionMember(want, litID) {
			if objDef := l.types.objectDef(litID); objDef != nil {
				return litID, objDef, true
			}
		}
	}
	return 0, nil, false
}

func nodeLiteralValue(n *frontend.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	switch n.Kind {
	case "StringLiteral", "NoSubstitutionTemplateLiteral":
		return n.Name, true
	case "TrueKeyword":
		return "true", true
	case "FalseKeyword":
		return "false", true
	case "NumericLiteral":
		if n.Type != nil && n.Type.Literal != "" {
			return n.Type.Literal, true
		}
	}
	if n.Type != nil && n.Type.Literal != "" {
		return n.Type.Literal, true
	}
	return "", false
}

func literalsMatch(wantLits, gotLits map[string]string) bool {
	for k, wv := range wantLits {
		gv, ok := gotLits[k]
		if !ok || gv != wv {
			return false
		}
	}
	return true
}

func nirObjectFits(written map[string]bool, def *nir.TypeDef) bool {
	propMap := make(map[string]bool, len(def.Properties))
	for i := range def.Properties {
		propMap[def.Properties[i].Name] = true
		if !def.Properties[i].Optional && !written[def.Properties[i].Name] {
			return false
		}
	}
	for name := range written {
		if !propMap[name] {
			return false
		}
	}
	return true
}

// matchUnionArrayTarget 在目标联合类型中寻找与数组字面量匹配的 array 成员 ID。
func (l *lowerer) matchUnionArrayTarget(n *frontend.Node, want int) (int, *nir.TypeDef, bool) {
	wantDef := l.types.unionDef(want)
	if wantDef == nil {
		return 0, nil, false
	}
	if n.Type != nil {
		if litID, err := l.types.id(n.Type); err == nil && l.types.isUnionMember(want, litID) {
			if arrDef := l.types.arrayDef(litID); arrDef != nil {
				return litID, arrDef, true
			}
		}
	}
	for _, mID := range wantDef.Members {
		if arrDef := l.types.arrayDef(mID); arrDef != nil {
			return mID, arrDef, true
		}
	}
	return 0, nil, false
}
