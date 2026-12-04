package capability

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// usingStatement 检查块级 `using x = expr` 与 `await using x = expr` 显式资源管理声明。
// 要求每个声明的资源类型为实现 [Symbol.dispose]() / [Symbol.asyncDispose]() 的类（或其可空联合 T | null / T | undefined）。
func (c *checker) usingStatement(stmt, list *frontend.Node) {
	isAwait := list.Op == "await-using"
	if !c.inFunction {
		c.report(stmt.Start, "cap.unsupported-syntax", "模块级 %s 不在本阶段子集内，请在函数或块级作用域中使用", list.Op)
		return
	}
	if isAwait && !c.inAsync {
		c.report(stmt.Start, "cap.unsupported-syntax", "await using 只能在 async 函数、方法或异步生成器内部使用")
		return
	}
	if len(list.Children) == 0 {
		c.report(list.Start, "cap.unsupported-syntax", "%s 声明列表为空", list.Op)
		return
	}
	for i := range list.Children {
		declNode := &list.Children[i]
		if declNode.Kind != "VariableDeclaration" {
			c.report(declNode.Start, "cap.unsupported-syntax", "%s 只支持具名变量声明", list.Op)
			continue
		}
		if len(declNode.Children) == 2 && (declNode.Children[0].Kind == "ObjectBindingPattern" || declNode.Children[0].Kind == "ArrayBindingPattern") {
			c.report(declNode.Start, "cap.unsupported-syntax", "%s 不支持解构绑定，请使用具名标识符", list.Op)
			continue
		}
		if declNode.Decl == 0 {
			c.report(declNode.Start, "cap.unknown-name", "%s 变量缺少对应的局部声明", list.Op)
			continue
		}
		decl, ok := c.facts.Declaration(declNode.Decl)
		if !ok || decl.Kind != frontend.DeclLocal {
			c.report(declNode.Start, "cap.unknown-name", "%s 变量没有对应的不可变局部声明", list.Op)
			continue
		}
		if len(declNode.Children) != 1 {
			c.report(declNode.Start, "cap.unsupported-syntax", "%s 绑定 %q 必须有且只有一个初始化表达式", list.Op, decl.Name)
			continue
		}
		if decl.Type == nil {
			c.report(declNode.Start, "cap.bad-type", "%s 绑定 %q 缺少类型摘要", list.Op, decl.Name)
			continue
		}
		if reason := c.disposableTypeProblem(decl.Type, isAwait); reason != "" {
			c.report(declNode.Start, "cap.bad-type", "%s 绑定 %q 的类型 %s %s", list.Op, decl.Name, describeType(decl.Type), reason)
			continue
		}
		init := &declNode.Children[0]
		if init.Kind != "ObjectLiteralExpression" && init.Kind != "ArrayLiteralExpression" {
			c.checkSameShape(init, decl.Type, list.Op+" 绑定 "+decl.Name)
		}
		c.typedValue(init, decl.Type, list.Op+" 绑定 "+decl.Name)
	}
}

// disposableTypeProblem 检查类型是否满足 using / await using 的静态释放协议。
func (c *checker) disposableTypeProblem(t *frontend.Type, isAwait bool) string {
	if t == nil {
		return "缺少类型摘要"
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind == frontend.KindUnion {
		payload, _, ok := nullableUnion(resolved)
		if !ok {
			return "必须是实现释放协议的类或可空联合 T | null / T | undefined"
		}
		resolved = c.facts.ResolveType(payload)
	}
	if resolved.Kind != frontend.KindObject || resolved.Name == "" {
		if isAwait {
			return "需要实现 [Symbol.asyncDispose]() 或 [Symbol.dispose]() 的类实例"
		}
		return "需要实现 [Symbol.dispose]() 的类实例"
	}
	var meth *frontend.Declaration
	if isAwait {
		meth = c.findClassDisposeMethod(resolved.Name, "[Symbol.asyncDispose]")
		if meth == nil {
			meth = c.findClassDisposeMethod(resolved.Name, "[Symbol.dispose]")
		}
		if meth == nil {
			return "未实现 [Symbol.asyncDispose]() 或 [Symbol.dispose]() 方法"
		}
	} else {
		meth = c.findClassDisposeMethod(resolved.Name, "[Symbol.dispose]")
		if meth == nil {
			return "未实现 [Symbol.dispose]() 方法"
		}
	}
	arity := c.facts.ArityOf(meth)
	if arity.Required > 0 {
		return "的释放方法不能要求必填参数"
	}
	return ""
}

func (c *checker) findClassDisposeMethod(className, methodName string) *frontend.Declaration {
	for _, cls := range c.classByName[className] {
		visited := make(map[int]bool)
		cur := cls
		for cur != nil && !visited[cur.ID] {
			visited[cur.ID] = true
			for _, m := range c.classMembers[cur.ID] {
				if m.Kind == frontend.DeclMethod && !m.Static && m.Accessor == "" && m.Name == methodName {
					return m
				}
			}
			if cur.BaseClass == 0 {
				break
			}
			cur = c.classesByID[cur.BaseClass]
		}
	}
	return nil
}
