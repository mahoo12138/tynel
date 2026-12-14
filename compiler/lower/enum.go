package lower

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// tryEnumMemberRead 将 Enum.Member 或 ns.Enum.Member 折叠为编译期常量，或读取运行时计算枚举成员槽位。
func (l *lowerer) tryEnumMemberRead(n *frontend.Node) (*nir.Expr, bool, error) {
	if n == nil || n.Kind != "PropertyAccessExpression" || n.Op == "?." || n.Name == "" || len(n.Children) != 1 {
		return nil, false, nil
	}
	base := &n.Children[0]
	if base.Target == 0 || (base.Kind != "Identifier" && base.Kind != "PropertyAccessExpression") {
		return nil, false, nil
	}
	decl, ok := l.facts.Declaration(base.Target)
	if !ok || decl.Kind != frontend.DeclEnum {
		return nil, false, nil
	}
	expr, found, err := l.enumMemberValueExpr(decl, n.Name, n.Start)
	if err != nil {
		return nil, true, err
	}
	if !found {
		return nil, true, l.fail(n.Start, "lower.unknown-field", "枚举 %s 没有成员 %q", decl.Name, n.Name)
	}
	return expr, true, nil
}

func (l *lowerer) enumMemberValueExpr(decl *frontend.Declaration, memberName string, start int) (*nir.Expr, bool, error) {
	if decl == nil || decl.Kind != frontend.DeclEnum {
		return nil, false, nil
	}
	for i := range decl.EnumMembers {
		m := &decl.EnumMembers[i]
		if m.Name != memberName {
			continue
		}
		if m.Init != nil {
			if params := l.enumParams[decl.ID]; params != nil {
				if pName, ok := params[m.Name]; ok {
					return &nir.Expr{Op: nir.OpParam, Name: pName, Pos: l.pos(start)}, true, nil
				}
			}
			if locals := l.enumLocals[decl.ID]; locals != nil {
				if localName, ok := locals[m.Name]; ok {
					return localExpr(localName, l.pos(start)), true, nil
				}
			}
			if globals := l.enumGlobals[decl.ID]; globals != nil {
				if gName, ok := globals[m.Name]; ok {
					return &nir.Expr{Op: nir.OpGlobal, Name: gName, Pos: l.pos(start)}, true, nil
				}
			}
			return nil, true, l.fail(start, "lower.enum-uninitialized", "枚举成员 %s.%s 尚未初始化", decl.Name, m.Name)
		}
		switch m.Kind {
		case frontend.KindNumber:
			return &nir.Expr{Op: nir.OpNumber, Bits: m.Bits, Pos: l.pos(start)}, true, nil
		case frontend.KindString:
			lit := nir.String(m.StringValue)
			lit.Pos = l.pos(start)
			return &lit, true, nil
		}
	}
	return nil, false, nil
}

func (l *lowerer) initEnumDecl(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	decl, ok := l.facts.Declaration(stmt.Decl)
	if !ok || decl.Kind != frontend.DeclEnum {
		return nil, l.fail(stmt.Start, "lower.unknown-enum", "枚举声明 ID %d 不存在", stmt.Decl)
	}
	prevEnum := l.currentEnum
	l.currentEnum = decl
	defer func() { l.currentEnum = prevEnum }()
	var out []nir.Stmt
	for i := range decl.EnumMembers {
		m := &decl.EnumMembers[i]
		if m.Init == nil {
			continue
		}
		wantID := nir.TypeNumber
		if m.Kind == frontend.KindString {
			wantID = nir.TypeString
		}
		l.collectBoxedDecls(m.Init)
		value, pre, err := l.valueAs(m.Init, wantID, "枚举成员 "+decl.Name+"."+m.Name+" ", sc, 1)
		if err != nil {
			return nil, err
		}
		gName := l.enumGlobals[decl.ID][m.Name]
		out = append(out, pre...)
		out = append(out, nir.Stmt{Op: nir.OpSetGlobal, Name: gName, Value: value, Pos: l.pos(m.Start)})
	}
	return out, nil
}

func (l *lowerer) localEnumDeclaration(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	decl, ok := l.facts.Declaration(stmt.Decl)
	if !ok || decl.Kind != frontend.DeclEnum {
		return nil, l.fail(stmt.Start, "lower.unknown-enum", "局部枚举声明 ID %d 不存在", stmt.Decl)
	}
	prevEnum := l.currentEnum
	l.currentEnum = decl
	defer func() { l.currentEnum = prevEnum }()
	var out []nir.Stmt
	for i := range decl.EnumMembers {
		m := &decl.EnumMembers[i]
		if m.Init == nil {
			continue
		}
		wantID := nir.TypeNumber
		if m.Kind == frontend.KindString {
			wantID = nir.TypeString
		}
		value, pre, err := l.valueAs(m.Init, wantID, "枚举成员 "+decl.Name+"."+m.Name+" ", sc, 1)
		if err != nil {
			return nil, err
		}
		name := l.tempName()
		l.addTempBinding(sc, name, wantID, l.pos(m.Start))
		if l.enumLocals[decl.ID] == nil {
			l.enumLocals[decl.ID] = make(map[string]string)
		}
		l.enumLocals[decl.ID][m.Name] = name
		out = append(out, pre...)
		out = append(out, nir.Stmt{Op: nir.OpLet, Name: name, Value: value, Pos: l.pos(m.Start)})
	}
	return out, nil
}

// coerceCallResult 在函数或类方法重载调用点把实现体返回类型（如联合）转换到调用点窄化后的返回类型。
func (l *lowerer) coerceCallResult(n *frontend.Node, decl *frontend.Declaration, callExpr *nir.Expr, pre []nir.Stmt, sc *scope) (*nir.Expr, []nir.Stmt, error) {
	if n == nil || n.Type == nil || decl == nil || decl.Result == nil {
		return callExpr, pre, nil
	}
	calleeResID, err := l.types.id(decl.Result)
	if err != nil || calleeResID == nir.TypeVoid {
		return callExpr, pre, nil
	}
	callResID, err := l.types.id(n.Type)
	if err != nil || callResID == calleeResID || callResID == nir.TypeVoid {
		return callExpr, pre, nil
	}
	if l.types.isUnionMember(calleeResID, callResID) {
		name := l.tempName()
		l.addTempBinding(sc, name, callResID, l.pos(n.Start))
		pre = append(pre, nir.Stmt{
			Op:    nir.OpUnwrap,
			Name:  name,
			Type:  callResID,
			Value: callExpr,
			Pos:   l.pos(n.Start),
		})
		return localExpr(name, l.pos(n.Start)), pre, nil
	}
	if l.types.isSubUnion(callResID, calleeResID) || l.types.isSubUnion(calleeResID, callResID) {
		return l.rewrapUnion(callExpr, calleeResID, callResID, n.Start, sc, pre)
	}
	if l.types.isUnionMember(callResID, calleeResID) {
		return l.wrapValue(callExpr, callResID, n.Start, sc, pre)
	}
	return callExpr, pre, nil
}
