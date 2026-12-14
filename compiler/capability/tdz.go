package capability

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// checkModuleConstTDZ 静态检测模块初始化期间对未初始化模块级 const 的读取（TDZ）。
//
// 模块级 const 按源码顺序写入全局槽位；若某条初始化表达式或顶层语句直接读取了
// 尚未初始化的 const，或调用了直接/间接读取尚未初始化 const 的函数（含作为实参
// 传入被调函数的回调），必须在编译期报错，避免静默读到零值。
func (c *checker) checkModuleConstTDZ() {
	if c.facts == nil || c.facts.Module == nil {
		return
	}
	// 1. 收集所有顶层函数直接读取的本模块 DeclConst 以及可能执行的被调函数。
	directReads := make(map[int]map[int]bool)
	directCalls := make(map[int]map[int]bool)

	var collectBody func(fnID int, n *frontend.Node)
	collectBody = func(fnID int, n *frontend.Node) {
		if n == nil {
			return
		}
		if n.Kind == "Identifier" && n.Target != 0 {
			if decl, ok := c.facts.Declaration(n.Target); ok {
				switch decl.Kind {
				case frontend.DeclConst:
					if directReads[fnID] == nil {
						directReads[fnID] = make(map[int]bool)
					}
					directReads[fnID][decl.ID] = true
				case frontend.DeclFunction:
					if directCalls[fnID] == nil {
						directCalls[fnID] = make(map[int]bool)
					}
					directCalls[fnID][decl.ID] = true
				}
			}
		}
		for i := range n.Children {
			collectBody(fnID, &n.Children[i])
		}
	}

	for i := range c.facts.Declarations {
		decl := &c.facts.Declarations[i]
		if decl.Kind == frontend.DeclFunction && decl.Body != nil {
			collectBody(decl.ID, decl.Body)
		}
	}

	// 2. 求每个函数传递读取的本模块 DeclConst 集合。
	transitiveReads := func(startFn int) map[int]bool {
		reads := make(map[int]bool)
		visited := make(map[int]bool)
		stack := []int{startFn}
		for len(stack) > 0 {
			id := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if visited[id] {
				continue
			}
			visited[id] = true
			for constID := range directReads[id] {
				reads[constID] = true
			}
			for calleeID := range directCalls[id] {
				if !visited[calleeID] {
					stack = append(stack, calleeID)
				}
			}
		}
		return reads
	}

	// collectNodeReads 收集匿名函数体内（含传递调用）读取的所有 DeclConst。
	var collectNodeReads func(n *frontend.Node, out map[int]bool)
	collectNodeReads = func(n *frontend.Node, out map[int]bool) {
		if n == nil {
			return
		}
		if n.Kind == "Identifier" && n.Target != 0 {
			if decl, ok := c.facts.Declaration(n.Target); ok {
				switch decl.Kind {
				case frontend.DeclConst:
					out[decl.ID] = true
				case frontend.DeclFunction:
					for cid := range transitiveReads(decl.ID) {
						out[cid] = true
					}
				}
			}
		}
		for i := range n.Children {
			collectNodeReads(&n.Children[i], out)
		}
	}

	// 3. 按模块体源码顺序模拟初始化，检查每条语句对尚未初始化 DeclConst 的读取。
	initialized := make(map[int]bool)

	// checkInitExpr 检查初始化期间会被立即求值的表达式；不进入未立即调用的匿名函数体。
	var checkInitExpr func(n *frontend.Node, reported map[int]bool)
	checkInitExpr = func(n *frontend.Node, reported map[int]bool) {
		if n == nil {
			return
		}
		switch n.Kind {
		case "ArrowFunction", "FunctionExpression":
			// 定义函数值本身不执行函数体；只有在调用点才检查其体。
			return
		case "Identifier":
			if n.Target != 0 {
				if decl, ok := c.facts.Declaration(n.Target); ok && decl.Kind == frontend.DeclConst && !initialized[decl.ID] && !reported[decl.ID] {
					reported[decl.ID] = true
					c.report(n.Start, "cap.const-tdz", "模块初始化期间读取了尚未初始化的常量 %q", decl.Name)
				}
			}
			return
		case "CallExpression":
			if len(n.Children) > 0 {
				callee := &n.Children[0]
				// 检查直接调用具名函数、IIFE 或传入回调实参可能触发的读取。
				if callee.Kind == "Identifier" && callee.Target != 0 {
					if decl, ok := c.facts.Declaration(callee.Target); ok && decl.Kind == frontend.DeclFunction {
						for cid := range transitiveReads(decl.ID) {
							if !initialized[cid] && !reported[cid] {
								reported[cid] = true
								if target, ok := c.facts.Declaration(cid); ok {
									c.report(n.Start, "cap.const-tdz", "模块初始化期间调用 %q 间接读取了尚未初始化的常量 %q", decl.Name, target.Name)
								}
							}
						}
					}
				} else if callee.Kind == "ArrowFunction" || callee.Kind == "FunctionExpression" {
					reads := make(map[int]bool)
					collectNodeReads(callee, reads)
					for cid := range reads {
						if !initialized[cid] && !reported[cid] {
							reported[cid] = true
							if target, ok := c.facts.Declaration(cid); ok {
								c.report(n.Start, "cap.const-tdz", "模块初始化期间立即调用的匿名函数读取了尚未初始化的常量 %q", target.Name)
							}
						}
					}
				}
				// 作为实参传入在初始化期立即执行的调用的函数值，也可能在调用期内被执行。
				for i := 1; i < len(n.Children); i++ {
					arg := &n.Children[i]
					if arg.Kind == "Identifier" && arg.Target != 0 {
						if decl, ok := c.facts.Declaration(arg.Target); ok && decl.Kind == frontend.DeclFunction {
							for cid := range transitiveReads(decl.ID) {
								if !initialized[cid] && !reported[cid] {
									reported[cid] = true
									if target, ok := c.facts.Declaration(cid); ok {
										c.report(n.Start, "cap.const-tdz", "模块初始化期间传入回调 %q 可能读取尚未初始化的常量 %q", decl.Name, target.Name)
									}
								}
							}
						}
					} else if arg.Kind == "ArrowFunction" || arg.Kind == "FunctionExpression" {
						reads := make(map[int]bool)
						collectNodeReads(arg, reads)
						for cid := range reads {
							if !initialized[cid] && !reported[cid] {
								reported[cid] = true
								if target, ok := c.facts.Declaration(cid); ok {
									c.report(n.Start, "cap.const-tdz", "模块初始化期间传入的匿名回调可能读取尚未初始化的常量 %q", target.Name)
								}
							}
						}
					}
				}
			}
		}
		for i := range n.Children {
			checkInitExpr(&n.Children[i], reported)
		}
	}

	for i := range c.facts.Module.Children {
		stmt := &c.facts.Module.Children[i]
		switch stmt.Kind {
		case "Const":
			decl, ok := c.facts.Declaration(stmt.Decl)
			if !ok || decl.Kind != frontend.DeclConst {
				continue
			}
			if decl.Body != nil {
				checkInitExpr(decl.Body, make(map[int]bool))
			}
			initialized[decl.ID] = true
		case "VariableStatement":
			if list := variableList(stmt); list != nil {
				for j := range list.Children {
					dn := &list.Children[j]
					if dn.Kind == "VariableDeclaration" && len(dn.Children) == 2 && (dn.Children[0].Kind == "ObjectBindingPattern" || dn.Children[0].Kind == "ArrayBindingPattern") {
						checkInitExpr(&dn.Children[1], make(map[int]bool))
						var markPat func(p *frontend.Node)
						markPat = func(p *frontend.Node) {
							if p == nil {
								return
							}
							if p.Kind == "BindingElement" {
								for k := range p.Children {
									ch := &p.Children[k]
									if ch.Kind == "ObjectBindingPattern" || ch.Kind == "ArrayBindingPattern" {
										markPat(ch)
									} else {
										checkInitExpr(ch, make(map[int]bool))
									}
								}
								if p.Decl != 0 {
									if decl, ok := c.facts.Declaration(p.Decl); ok && decl.Kind == frontend.DeclConst {
										initialized[decl.ID] = true
									}
								}
								return
							}
							for k := range p.Children {
								markPat(&p.Children[k])
							}
						}
						markPat(&dn.Children[0])
					}
				}
			}
		case "ExpressionStatement", "IfStatement", "WhileStatement", "DoStatement",
			"ForStatement", "ForOfStatement", "ForInStatement", "LabeledStatement", "Block":
			checkInitExpr(stmt, make(map[int]bool))
		}
	}
}
