package capability

import (
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func isBuiltinErrorCtorName(name string) bool {
	switch name {
	case "Error", "TypeError", "RangeError", "SyntaxError", "ReferenceError":
		return true
	}
	return false
}

// newExpression 检查 new Error(...) 及内置 Error 子类构造器。
// 接受 0 个或 1 个 string 参数，拒绝本地遮蔽的构造器或任意其他类。
func (c *checker) newExpression(n *frontend.Node) {
	if len(n.Children) == 0 {
		c.report(n.Start, "cap.unsupported-syntax", "new 表达式缺少构造函数")
		return
	}
	callee := &n.Children[0]
	args := n.Children[1:]
	if callee.Kind == "Identifier" && callee.Name == "Promise" && c.builtinConsole(callee) {
		c.report(n.Start, "cap.unsupported-syntax", "new Promise(...) 不在当前子集内，请使用 async 函数或 Promise.resolve/reject")
		return
	}
	if callee.Kind != "Identifier" || !isBuiltinErrorCtorName(callee.Name) {
		c.classNewExpression(n)
		return
	}
	if !c.builtinError(callee) {
		c.report(callee.Start, "cap.shadowed-error", "%s 被本地声明或导入绑定遮蔽，不是内置全局 %s", callee.Name, callee.Name)
		return
	}
	if len(args) > 1 {
		c.report(n.Start, "cap.arg-count", "new %s 最多接受 1 个参数，收到 %d 个", callee.Name, len(args))
		return
	}
	if len(args) == 1 {
		c.typedOperand(&args[0], frontend.KindString, "new "+callee.Name+" 的消息参数")
	}
}

func (c *checker) builtinError(base *frontend.Node) bool {
	if base.Target != 0 {
		return false
	}
	for _, ref := range c.facts.References {
		if ref.Start == base.Start && ref.Name == base.Name {
			return strings.HasPrefix(ref.TargetModule, "bundled:")
		}
	}
	return true
}

// errorField 检查内置 Error 值的只读属性访问：仅开放 name、message、stack。
func (c *checker) errorField(n, base *frontend.Node) {
	switch n.Name {
	case "name", "message", "stack":
		c.node(base)
	default:
		c.report(n.Start, "cap.unknown-field", "内置 Error 只支持 name、message 与 stack 属性，不支持 %q", n.Name)
	}
}

// throwStatement 检查 throw expr。本切片限定只能抛出内置 Error 类型，
// 拒绝抛出原始值或任意对象，避免无类型动态异常破坏零 any 红线。
func (c *checker) throwStatement(n *frontend.Node) {
	if !c.inFunction {
		c.report(n.Start, "cap.unsupported-syntax", "模块级 throw 不在本阶段子集内")
		return
	}
	if len(n.Children) != 1 {
		c.report(n.Start, "cap.unsupported-syntax", "throw 语句缺少抛出表达式")
		return
	}
	val := &n.Children[0]
	if val.Type == nil {
		c.report(val.Start, "cap.throw-non-error", "throw 只能抛出 Error 值，实际为 %s", describeType(val.Type))
		return
	}
	resolved := c.facts.ResolveType(val.Type)
	if resolved.Kind != frontend.KindError && !c.isErrorSubclassType(resolved) {
		c.report(val.Start, "cap.throw-non-error", "throw 只能抛出 Error 值，实际为 %s", describeType(val.Type))
		return
	}
	c.valueNode(val, "throw 表达式")
}

// tryStatement 检查 try / catch / finally 语句。模块顶层不开放裸 try，
// 函数体与匿名函数内均支持嵌套及与循环/返回控制流组合。
func (c *checker) tryStatement(n *frontend.Node) {
	if !c.inFunction {
		c.report(n.Start, "cap.unsupported-syntax", "模块级 try 不在本阶段子集内")
		return
	}
	if len(n.Children) < 2 || len(n.Children) > 3 {
		c.report(n.Start, "cap.unsupported-syntax", "try 语句结构不完整")
		return
	}
	tryBlock := &n.Children[0]
	if tryBlock.Kind != "Block" {
		c.report(tryBlock.Start, "cap.unsupported-syntax", "try 主体必须是语句块")
		return
	}
	c.node(tryBlock)

	var catchClause, finallyBlock *frontend.Node
	for i := 1; i < len(n.Children); i++ {
		ch := &n.Children[i]
		switch ch.Kind {
		case "CatchClause":
			catchClause = ch
		case "Block":
			finallyBlock = ch
		default:
			c.report(ch.Start, "cap.unsupported-syntax", "try 子句包含未知节点 %s", ch.Kind)
			return
		}
	}
	if catchClause == nil && finallyBlock == nil {
		c.report(n.Start, "cap.unsupported-syntax", "try 必须包含 catch 或 finally")
		return
	}
	if catchClause != nil {
		if catchClause.Type != nil {
			resolved := c.facts.ResolveType(catchClause.Type)
			if resolved.Kind == frontend.KindAny {
				c.report(catchClause.Start, "cap.any", "catch 绑定不允许显式标注 any 或 unknown，请省略类型注解（默认类型为 Error）")
				return
			}
			if resolved.Kind != frontend.KindError {
				c.report(catchClause.Start, "cap.bad-type", "catch 绑定类型只能是 Error，实际为 %s", describeType(resolved))
				return
			}
		}
		if len(catchClause.Children) != 1 || catchClause.Children[0].Kind != "Block" {
			c.report(catchClause.Start, "cap.unsupported-syntax", "catch 子句缺少语句块")
			return
		}
		c.node(&catchClause.Children[0])
	}
	if finallyBlock != nil {
		c.node(finallyBlock)
	}
}
