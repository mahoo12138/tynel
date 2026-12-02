package lower

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// tryEnumMemberRead 将 Enum.Member 或 ns.Enum.Member 直接折叠为编译期 OpNumber / OpString。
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
	for i := range decl.EnumMembers {
		m := &decl.EnumMembers[i]
		if m.Name != n.Name {
			continue
		}
		switch m.Kind {
		case frontend.KindNumber:
			return &nir.Expr{Op: nir.OpNumber, Bits: m.Bits, Pos: l.pos(n.Start)}, true, nil
		case frontend.KindString:
			lit := nir.String(m.StringValue)
			lit.Pos = l.pos(n.Start)
			return &lit, true, nil
		}
	}
	return nil, true, l.fail(n.Start, "lower.unknown-field", "枚举 %s 没有成员 %q", decl.Name, n.Name)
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
