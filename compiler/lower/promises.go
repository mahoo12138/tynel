package lower

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// awaitExpr 降低 await expr：若操作数为 Promise<T>，生成 OpAwait；
// 若操作数为非 Promise 值 T，按 ECMAScript 规范直接求值返回 T。
func (l *lowerer) awaitExpr(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) != 1 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "await 表达式有 %d 个操作数", len(n.Children))
	}
	operand := &n.Children[0]
	if operand.Type == nil {
		return nil, nil, l.fail(operand.Start, "lower.bad-type", "await 的操作数缺少类型摘要")
	}
	opID, err := l.types.id(operand.Type)
	if err != nil {
		return nil, nil, l.fail(operand.Start, "lower.bad-type", "await 的操作数：%v", err)
	}
	val, pre, err := l.expr(operand, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	if pDef := l.types.promiseDef(opID); pDef != nil {
		return &nir.Expr{
			Op:      nir.OpAwait,
			Type:    pDef.Element,
			Operand: val,
			Pos:     l.pos(n.Start),
		}, pre, nil
	}
	return val, pre, nil
}

// tryPromiseStaticCall 尝试将 Promise.resolve / reject / all / race / allSettled 降级为对应 NIR 表达式。
func (l *lowerer) tryPromiseStaticCall(n, callee *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || len(callee.Children) != 1 {
		return nil, nil, false, nil
	}
	base := &callee.Children[0]
	if base.Kind != "Identifier" || base.Name != "Promise" || !l.builtinConsole(base) {
		return nil, nil, false, nil
	}
	if n.Type == nil {
		return nil, nil, true, l.fail(n.Start, "lower.bad-type", "Promise.%s 缺少返回类型摘要", callee.Name)
	}
	resID, err := l.types.id(n.Type)
	if err != nil {
		return nil, nil, true, l.fail(n.Start, "lower.bad-type", "Promise.%s 返回类型：%v", callee.Name, err)
	}
	pDef := l.types.promiseDef(resID)
	if pDef == nil {
		return nil, nil, true, l.fail(n.Start, "lower.bad-type", "Promise.%s 的返回类型不是 Promise", callee.Name)
	}
	args := n.Children[1:]
	switch callee.Name {
	case "resolve":
		if len(args) == 0 {
			return &nir.Expr{Op: nir.OpPromiseResolve, Type: resID, Pos: l.pos(n.Start)}, nil, true, nil
		}
		if len(args) != 1 {
			return nil, nil, true, l.fail(n.Start, "lower.bad-arity", "Promise.resolve 最多接受 1 个参数，收到 %d 个", len(args))
		}
		if pDef.Element == nir.TypeVoid {
			_, pre, err := l.expr(&args[0], sc, depth+1)
			if err != nil {
				return nil, nil, true, err
			}
			return &nir.Expr{Op: nir.OpPromiseResolve, Type: resID, Pos: l.pos(n.Start)}, pre, true, nil
		}
		val, pre, err := l.valueAs(&args[0], pDef.Element, "Promise.resolve 的参数", sc, depth+1)
		if err != nil {
			return nil, nil, true, err
		}
		return &nir.Expr{Op: nir.OpPromiseResolve, Type: resID, Operand: val, Pos: l.pos(n.Start)}, pre, true, nil
	case "reject":
		return l.lowerPromiseReject(n, args, resID, sc, depth)
	case "all":
		if len(args) != 1 {
			return nil, nil, true, l.fail(n.Start, "lower.bad-arity", "Promise.all 需要 1 个参数")
		}
		val, pre, err := l.expr(&args[0], sc, depth+1)
		if err != nil {
			return nil, nil, true, err
		}
		return &nir.Expr{Op: nir.OpPromiseAll, Type: resID, Operand: val, Pos: l.pos(n.Start)}, pre, true, nil
	case "race":
		if len(args) != 1 {
			return nil, nil, true, l.fail(n.Start, "lower.bad-arity", "Promise.race 需要 1 个参数")
		}
		val, pre, err := l.expr(&args[0], sc, depth+1)
		if err != nil {
			return nil, nil, true, err
		}
		return &nir.Expr{Op: nir.OpPromiseRace, Type: resID, Operand: val, Pos: l.pos(n.Start)}, pre, true, nil
	case "allSettled":
		if len(args) != 1 {
			return nil, nil, true, l.fail(n.Start, "lower.bad-arity", "Promise.allSettled 需要 1 个参数")
		}
		val, pre, err := l.expr(&args[0], sc, depth+1)
		if err != nil {
			return nil, nil, true, err
		}
		return &nir.Expr{Op: nir.OpPromiseAllSettled, Type: resID, Operand: val, Pos: l.pos(n.Start)}, pre, true, nil
	default:
		return nil, nil, true, l.fail(n.Start, "lower.unknown-callee", "不支持的 Promise 静态方法 %q", callee.Name)
	}
}

func (l *lowerer) lowerPromiseReject(n *frontend.Node, args []frontend.Node, targetPromiseID int, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if len(args) != 1 {
		return nil, nil, true, l.fail(n.Start, "lower.bad-arity", "Promise.reject 需要 1 个 Error 参数")
	}
	val, pre, err := l.valueAs(&args[0], l.types.errorType(), "Promise.reject 的错误参数", sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	return &nir.Expr{Op: nir.OpPromiseReject, Type: targetPromiseID, Operand: val, Pos: l.pos(n.Start)}, pre, true, nil
}

// isPromiseRejectCall 判断节点是否为内置 Promise.reject(...) 调用，用于在上下文目标为 Promise<T> 时直接构造目标类型。
func (l *lowerer) isPromiseRejectCall(n *frontend.Node) bool {
	if n == nil || n.Kind != "CallExpression" || len(n.Children) != 2 {
		return false
	}
	callee := &n.Children[0]
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || callee.Name != "reject" || len(callee.Children) != 1 {
		return false
	}
	base := &callee.Children[0]
	return base.Kind == "Identifier" && base.Name == "Promise" && l.builtinConsole(base)
}

// asyncReturnValue 降低 async 函数/方法/箭头函数的返回值：支持直接返回 T，也支持返回 Promise<T>（自动插入 OpAwait 解包）。
func (l *lowerer) asyncReturnValue(n *frontend.Node, wantElem int, what string, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if n != nil && n.Type != nil {
		resolved := l.facts.ResolveType(n.Type)
		if resolved.Kind == frontend.KindPromise {
			pID, err := l.types.id(resolved)
			if err != nil {
				return nil, nil, l.fail(n.Start, "lower.bad-type", "%s：%v", what, err)
			}
			pDef := l.types.promiseDef(pID)
			if pDef != nil && (pDef.Element == wantElem || (pDef.Element == nir.TypeVoid && l.isPromiseRejectCall(n))) {
				targetPID := pID
				if pDef.Element != wantElem {
					targetPID = l.types.intern(nir.TypeDef{Kind: nir.TypeKindPromise, Element: wantElem}, "promise{"+nirIntStr(wantElem)+"}")
				}
				var val *nir.Expr
				var pre []nir.Stmt
				if l.isPromiseRejectCall(n) && targetPID != pID {
					val, pre, _, err = l.lowerPromiseReject(n, n.Children[1:], targetPID, sc, depth)
				} else {
					val, pre, err = l.expr(n, sc, depth)
				}
				if err != nil {
					return nil, nil, err
				}
				return &nir.Expr{
					Op:      nir.OpAwait,
					Type:    wantElem,
					Operand: val,
					Pos:     l.pos(n.Start),
				}, pre, nil
			}
		}
	}
	return l.valueAs(n, wantElem, what, sc, depth)
}

func nirIntStr(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
