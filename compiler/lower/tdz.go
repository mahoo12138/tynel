package lower

import "github.com/Mahoo12138/tynel/compiler/frontend"

// checkInitTDZ 在降低阶段对单模块及合并模块图执行初始化 TDZ 静态兜底检测。
// 若初始化体中直接读取、或经函数调用（含作为实参传入的回调）传递读取了尚未完成
// 写入的 DeclConst，返回 Source 类诊断 lower.const-tdz。
func (l *lowerer) checkInitTDZ(bodies []*frontend.Node, modules []string) error {
	directReads := make(map[int]map[int]bool)
	directCalls := make(map[int]map[int]bool)

	var collectBody func(fnID int, n *frontend.Node)
	collectBody = func(fnID int, n *frontend.Node) {
		if n == nil {
			return
		}
		if n.Kind == "Identifier" && n.Target != 0 {
			if decl, ok := l.facts.Declaration(n.Target); ok {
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

	for i := range l.facts.Declarations {
		decl := &l.facts.Declarations[i]
		if decl.Kind == frontend.DeclFunction && decl.Body != nil {
			collectBody(decl.ID, decl.Body)
		}
	}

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
			for cid := range directReads[id] {
				reads[cid] = true
			}
			for callee := range directCalls[id] {
				if !visited[callee] {
					stack = append(stack, callee)
				}
			}
		}
		return reads
	}

	var collectNodeReads func(n *frontend.Node, out map[int]bool)
	collectNodeReads = func(n *frontend.Node, out map[int]bool) {
		if n == nil {
			return
		}
		if n.Kind == "Identifier" && n.Target != 0 {
			if decl, ok := l.facts.Declaration(n.Target); ok {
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

	initialized := make(map[int]bool)
	var checkExpr func(n *frontend.Node) error
	checkExpr = func(n *frontend.Node) error {
		if n == nil {
			return nil
		}
		switch n.Kind {
		case "ArrowFunction", "FunctionExpression":
			return nil
		case "Identifier":
			if n.Target != 0 {
				if decl, ok := l.facts.Declaration(n.Target); ok && decl.Kind == frontend.DeclConst && !initialized[decl.ID] {
					return l.failSource(n.Start, "lower.const-tdz", "模块初始化期间读取了尚未初始化的常量 %q", decl.Name)
				}
			}
			return nil
		case "CallExpression":
			if len(n.Children) > 0 {
				callee := &n.Children[0]
				if callee.Kind == "Identifier" && callee.Target != 0 {
					if decl, ok := l.facts.Declaration(callee.Target); ok && decl.Kind == frontend.DeclFunction {
						for cid := range transitiveReads(decl.ID) {
							if !initialized[cid] {
								if target, ok := l.facts.Declaration(cid); ok {
									return l.failSource(n.Start, "lower.const-tdz", "模块初始化期间调用 %q 间接读取了尚未初始化的常量 %q", decl.Name, target.Name)
								}
							}
						}
					}
				} else if callee.Kind == "ArrowFunction" || callee.Kind == "FunctionExpression" {
					reads := make(map[int]bool)
					collectNodeReads(callee, reads)
					for cid := range reads {
						if !initialized[cid] {
							if target, ok := l.facts.Declaration(cid); ok {
								return l.failSource(n.Start, "lower.const-tdz", "模块初始化期间立即调用的匿名函数读取了尚未初始化的常量 %q", target.Name)
							}
						}
					}
				}
				for i := 1; i < len(n.Children); i++ {
					arg := &n.Children[i]
					if arg.Kind == "Identifier" && arg.Target != 0 {
						if decl, ok := l.facts.Declaration(arg.Target); ok && decl.Kind == frontend.DeclFunction {
							for cid := range transitiveReads(decl.ID) {
								if !initialized[cid] {
									if target, ok := l.facts.Declaration(cid); ok {
										return l.failSource(n.Start, "lower.const-tdz", "模块初始化期间传入回调 %q 可能读取尚未初始化的常量 %q", decl.Name, target.Name)
									}
								}
							}
						}
					} else if arg.Kind == "ArrowFunction" || arg.Kind == "FunctionExpression" {
						reads := make(map[int]bool)
						collectNodeReads(arg, reads)
						for cid := range reads {
							if !initialized[cid] {
								if target, ok := l.facts.Declaration(cid); ok {
									return l.failSource(n.Start, "lower.const-tdz", "模块初始化期间传入的匿名回调可能读取尚未初始化的常量 %q", target.Name)
								}
							}
						}
					}
				}
			}
		}
		for i := range n.Children {
			if err := checkExpr(&n.Children[i]); err != nil {
				return err
			}
		}
		return nil
	}

	for idx, body := range bodies {
		if idx < len(modules) {
			if snap := l.snapshots[modules[idx]]; snap != nil {
				l.snapshot = snap
			}
		}
		if body == nil {
			continue
		}
		for i := range body.Children {
			stmt := &body.Children[i]
			switch stmt.Kind {
			case "Const":
				decl, ok := l.facts.Declaration(stmt.Decl)
				if !ok || decl.Kind != frontend.DeclConst {
					continue
				}
				if decl.Body != nil {
					if err := checkExpr(decl.Body); err != nil {
						return err
					}
				}
				initialized[decl.ID] = true
			case "VariableStatement":
				for j := range stmt.Children {
					list := &stmt.Children[j]
					if list.Kind != "VariableDeclarationList" {
						continue
					}
					for k := range list.Children {
						dn := &list.Children[k]
						if dn.Kind == "VariableDeclaration" && len(dn.Children) == 2 && (dn.Children[0].Kind == "ObjectBindingPattern" || dn.Children[0].Kind == "ArrayBindingPattern") {
							if err := checkExpr(&dn.Children[1]); err != nil {
								return err
							}
							var markPat func(p *frontend.Node) error
							markPat = func(p *frontend.Node) error {
								if p == nil {
									return nil
								}
								if p.Kind == "BindingElement" {
									for m := range p.Children {
										ch := &p.Children[m]
										if ch.Kind == "ObjectBindingPattern" || ch.Kind == "ArrayBindingPattern" {
											if err := markPat(ch); err != nil {
												return err
											}
										} else if err := checkExpr(ch); err != nil {
											return err
										}
									}
									if p.Decl != 0 {
										if decl, ok := l.facts.Declaration(p.Decl); ok && decl.Kind == frontend.DeclConst {
											initialized[decl.ID] = true
										}
									}
									return nil
								}
								for m := range p.Children {
									if err := markPat(&p.Children[m]); err != nil {
										return err
									}
								}
								return nil
							}
							if err := markPat(&dn.Children[0]); err != nil {
								return err
							}
						}
					}
				}
			case "ExpressionStatement":
				if err := checkExpr(stmt); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
