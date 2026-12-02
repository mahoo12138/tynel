package capability

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// promiseProblem 检查 Promise<T> 类型：元素可以是 void、never 或任意受支持的值类型。
func (c *checker) promiseProblem(t *frontend.Type, _ int) string {
	return c.checkPromise(t, newTypeCheckState())
}

func (c *checker) checkPromise(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindPromise)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindPromise {
		return "不是 Promise 类型"
	}
	if resolved.Element == nil {
		return "缺少元素类型"
	}
	elem := c.facts.ResolveType(resolved.Element)
	if elem.Kind == frontend.KindVoid || elem.Kind == frontend.KindNever {
		return ""
	}
	st.guardedDepth++
	st.depth++
	reason := c.checkValue(resolved.Element, st)
	st.depth--
	st.guardedDepth--
	if reason != "" {
		return "元素" + reason
	}
	return ""
}

// awaitExpression 检查 await expr：允许在 async 函数/方法/箭头函数内或模块顶层使用。
func (c *checker) awaitExpression(n *frontend.Node) {
	if !c.inAsync && c.inFunction {
		c.report(n.Start, "cap.unsupported-syntax", "await 只能在 async 函数、async 方法、async 箭头函数或模块顶层使用")
		return
	}
	if len(n.Children) != 1 {
		c.report(n.Start, "cap.unsupported-syntax", "await 表达式缺少操作数")
		return
	}
	operand := &n.Children[0]
	c.valueNode(operand, "await 的操作数")
	if n.Type != nil {
		res := c.facts.ResolveType(n.Type)
		if res.Kind != frontend.KindVoid && res.Kind != frontend.KindNever {
			if reason := c.valueProblem(res, 0); reason != "" {
				c.report(n.Start, "cap.bad-type", "await 结果的%s", reason)
			}
		}
	}
}

// promiseCall 检查内置 Promise 静态方法与拒绝 Promise 实例链式方法（.then/.catch/.finally）。
func (c *checker) promiseCall(n, callee *frontend.Node, args []frontend.Node) bool {
	if callee.Kind != "PropertyAccessExpression" || len(callee.Children) != 1 {
		return false
	}
	base := &callee.Children[0]
	// 1. 拒绝 Promise<T> 实例上的链式回调方法（.then / .catch / .finally）
	if base.Type != nil && c.facts.ResolveType(base.Type).Kind == frontend.KindPromise {
		c.report(n.Start, "cap.unsupported-syntax", "Promise 实例方法 .%s 不在当前子集内，请使用 async/await 与 try/catch/finally", callee.Name)
		return true
	}
	// 2. 内置全局 Promise 静态方法
	if base.Kind != "Identifier" || base.Name != "Promise" {
		return false
	}
	if !c.builtinConsole(base) {
		c.report(base.Start, "cap.shadowed-promise", "Promise 被本地声明或导入绑定遮蔽，不是内置全局对象")
		return true
	}
	if !c.checkNoSpreadArgs(args) {
		return true
	}
	switch callee.Name {
	case "resolve":
		if len(args) > 1 {
			c.report(n.Start, "cap.arg-count", "Promise.resolve 最多接受 1 个参数，收到 %d 个", len(args))
			return true
		}
		if len(args) == 1 {
			c.valueNode(&args[0], "Promise.resolve 的参数")
			if args[0].Type != nil && c.facts.ResolveType(args[0].Type).Kind == frontend.KindPromise {
				c.report(args[0].Start, "cap.bad-type", "Promise.resolve 参数暂不支持直接传入另一个 Promise，请直接返回或 await")
				return true
			}
		}
		if n.Type != nil {
			if reason := c.promiseProblem(n.Type, 0); reason != "" {
				c.report(n.Start, "cap.bad-type", "Promise.resolve 结果的%s", reason)
			}
		}
	case "reject":
		if len(args) != 1 {
			c.report(n.Start, "cap.arg-count", "Promise.reject 需要 1 个 Error 参数，收到 %d 个", len(args))
			return true
		}
		if args[0].Type == nil {
			c.report(args[0].Start, "cap.bad-type", "Promise.reject 只能拒绝 Error 值，实际为缺少类型")
			return true
		}
		argType := c.facts.ResolveType(args[0].Type)
		if argType.Kind != frontend.KindError && !c.isErrorSubclassType(argType) {
			c.report(args[0].Start, "cap.bad-type", "Promise.reject 只能拒绝 Error 值，实际为 %s", describeType(argType))
			return true
		}
		c.valueNode(&args[0], "Promise.reject 的错误参数")
	case "all", "race", "allSettled":
		if len(args) != 1 {
			c.report(n.Start, "cap.arg-count", "Promise.%s 需要 1 个 Promise[] 参数，收到 %d 个", callee.Name, len(args))
			return true
		}
		if args[0].Type == nil {
			c.report(args[0].Start, "cap.bad-type", "Promise.%s 的参数缺少类型摘要", callee.Name)
			return true
		}
		argType := c.facts.ResolveType(args[0].Type)
		if argType.Kind != frontend.KindArray || argType.Element == nil || c.facts.ResolveType(argType.Element).Kind != frontend.KindPromise {
			c.report(args[0].Start, "cap.bad-type", "Promise.%s 只支持同构 Promise<T>[] 数组参数，实际为 %s", callee.Name, describeType(argType))
			return true
		}
		c.valueNode(&args[0], "Promise."+callee.Name+" 的参数")
		if n.Type != nil {
			if reason := c.promiseProblem(n.Type, 0); reason != "" {
				c.report(n.Start, "cap.bad-type", "Promise.%s 结果的%s", callee.Name, reason)
			}
		}
	default:
		c.report(n.Start, "cap.unsupported-syntax", "Promise.%s 不在当前子集内，只支持 resolve、reject、all、race 与 allSettled", callee.Name)
	}
	return true
}

// asyncUnwrapResult 从 async 声明/箭头函数的 Promise<T> 返回类型中解包出函数体期望的 T。
func (c *checker) asyncUnwrapResult(t *frontend.Type) *frontend.Type {
	if t == nil {
		return nil
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind == frontend.KindPromise && resolved.Element != nil {
		return resolved.Element
	}
	return t
}
