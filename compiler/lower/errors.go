package lower

import (
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// newExpression 降低 new Error(msg?) 及内置 Error 子类为 OpNewError。
func (l *lowerer) newExpression(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) == 0 {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "new 表达式缺少构造器")
	}
	callee := &n.Children[0]
	args := n.Children[1:]
	if callee.Kind != "Identifier" || !nir.IsBuiltinErrorName(callee.Name) || !l.builtinError(callee) {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "new 表达式只支持内置 Error 及其标准子类")
	}
	if len(args) > 1 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "new %s 最多接受 1 个参数，实际 %d 个", callee.Name, len(args))
	}
	var msgExpr *nir.Expr
	var pre []nir.Stmt
	if len(args) == 0 {
		empty := nir.String("")
		empty.Pos = l.pos(n.Start)
		msgExpr = &empty
	} else {
		if err := l.typedOperand(&args[0], frontend.KindString, "new "+callee.Name+" 的消息参数"); err != nil {
			return nil, nil, err
		}
		var err error
		msgExpr, pre, err = l.expr(&args[0], sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
	}
	errID := l.types.errorType()
	errName := ""
	if callee.Name != "Error" {
		errName = callee.Name
	}
	return &nir.Expr{
		Op:      nir.OpNewError,
		Name:    errName,
		Type:    errID,
		Operand: msgExpr,
		Pos:     l.pos(n.Start),
	}, pre, nil
}

func (l *lowerer) builtinError(base *frontend.Node) bool {
	if base.Target != 0 {
		return false
	}
	for _, ref := range l.facts.References {
		if ref.Start == base.Start && ref.Name == base.Name {
			return strings.HasPrefix(ref.TargetModule, "bundled:")
		}
	}
	return true
}

// errorField 降低 Error.name / Error.message / Error.stack 读取。
func (l *lowerer) errorField(n, base *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	switch n.Name {
	case "name", "message", "stack":
	default:
		return nil, nil, l.fail(n.Start, "lower.unknown-field", "Error 类型没有属性 %q", n.Name)
	}
	value, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	return &nir.Expr{Op: nir.OpField, Name: n.Name, Operand: value, Pos: l.pos(n.Start)}, pre, nil
}

// throwStatement 降低 throw expr 为 OpThrow。
func (l *lowerer) throwStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if len(stmt.Children) != 1 {
		return nil, l.fail(stmt.Start, "lower.bad-arity", "throw 语句需要 1 个操作数")
	}
	errID := l.types.errorType()
	value, pre, err := l.valueAs(&stmt.Children[0], errID, "throw 表达式", sc, 1)
	if err != nil {
		return nil, err
	}
	return append(pre, nir.Stmt{
		Op:    nir.OpThrow,
		Value: value,
		Pos:   l.pos(stmt.Start),
	}), nil
}

// tryStatement 降低 try / catch / finally 为 OpTry。
func (l *lowerer) tryStatement(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if len(stmt.Children) < 2 || len(stmt.Children) > 3 {
		return nil, l.fail(stmt.Start, "lower.bad-arity", "try 语句结构不完整")
	}
	tryBlock := &stmt.Children[0]
	body, err := l.blockStmts(tryBlock, l.childScope(sc, nir.DebugScopeBranch, tryBlock))
	if err != nil {
		return nil, err
	}

	out := nir.Stmt{
		Op:   nir.OpTry,
		Body: body,
		Pos:  l.pos(stmt.Start),
	}

	for i := 1; i < len(stmt.Children); i++ {
		ch := &stmt.Children[i]
		switch ch.Kind {
		case "CatchClause":
			out.HasCatch = true
			if len(ch.Children) != 1 {
				return nil, l.fail(ch.Start, "lower.bad-body", "catch 子句缺少语句块")
			}
			catchScope := l.childScope(sc, nir.DebugScopeBranch, ch)
			if ch.Decl != 0 && ch.Name != "" {
				errID := l.types.errorType()
				out.CatchName = ch.Name
				out.Type = errID
				if !catchScope.define(ch.Decl, ch.Name, false) {
					return nil, l.fail(ch.Start, "lower.duplicate-name", "catch 绑定 %q 重复定义", ch.Name)
				}
				l.addDebugLocal(catchScope, ch.Name, ch.Name, nir.DebugLocalLocal, errID, l.pos(ch.Start), false)
			}
			catchBody, err := l.blockStmts(&ch.Children[0], catchScope)
			if err != nil {
				return nil, err
			}
			out.Catch = catchBody
		case "Block":
			out.HasFinally = true
			finallyBody, err := l.blockStmts(ch, l.childScope(sc, nir.DebugScopeBranch, ch))
			if err != nil {
				return nil, err
			}
			out.Finally = finallyBody
		default:
			return nil, l.fail(ch.Start, "lower.unsupported-statement", "try 子句包含未知节点 %s", ch.Kind)
		}
	}
	return []nir.Stmt{out}, nil
}
