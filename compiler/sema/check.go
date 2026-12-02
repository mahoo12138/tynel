package sema

import (
	"fmt"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/source"
)

// Finding 是独立语义层产出的一条源码级诊断（与 diagnostic.Source 语义对应）。
type Finding struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (f Finding) Error() string {
	if f.File != "" && f.Line > 0 {
		return fmt.Sprintf("%s:%d:%d: 语义错误 %s: %s", f.File, f.Line, f.Column, f.Code, f.Message)
	}
	return fmt.Sprintf("语义错误 %s: %s", f.Code, f.Message)
}

// ToDiagnostic 转换为标准编译器源码诊断（退出码 1）。
func (f Finding) ToDiagnostic() *diagnostic.Diagnostic {
	d := diagnostic.New(diagnostic.Source, f.Code, "%s", f.Message)
	if f.File != "" && f.Line > 0 {
		d = d.At(f.File, f.Line, f.Column)
	}
	return d
}

// Check 对单个模块的 frontend.Facts 执行 Tynel 独立语义校验。
func Check(snap *source.Snapshot, facts *frontend.Facts) []Finding {
	if facts == nil {
		return nil
	}
	c := &checker{
		snap:  snap,
		facts: facts,
		eval:  NewEvaluator(facts),
		decls: make(map[int]*frontend.Declaration, len(facts.Declarations)),
	}
	for i := range facts.Declarations {
		d := &facts.Declarations[i]
		c.decls[d.ID] = d
	}
	c.checkAliases()
	c.checkCalls()
	c.checkDeclarations()
	if facts.Module != nil {
		c.checkNode(facts.Module, nil, false)
	}
	return c.findings
}

type checker struct {
	snap     *source.Snapshot
	facts    *frontend.Facts
	eval     *Evaluator
	decls    map[int]*frontend.Declaration
	findings []Finding
}

func (c *checker) report(start int, code, format string, args ...any) {
	file := c.facts.File
	line, col := 0, 0
	if c.snap != nil {
		file = c.snap.Path()
		if pos, err := c.snap.Position(start); err == nil {
			line, col = pos.Line, pos.Column
		}
	}
	c.findings = append(c.findings, Finding{
		File:    file,
		Line:    line,
		Column:  col,
		Code:    code,
		Message: fmt.Sprintf(format, args...),
	})
}

func (c *checker) checkAliases() {
	for i := range c.facts.Aliases {
		al := &c.facts.Aliases[i]
		if al.Type == nil {
			continue
		}
		if _, err := c.eval.Evaluate(al.Type); err != nil {
			c.report(al.Start, "sema.intersection-conflict", "类型 %q 求值失败：%v", al.Name, err)
		}
	}
}

func (c *checker) checkCalls() {
	for i := range c.facts.Calls {
		call := &c.facts.Calls[i]
		if call.Callee == 0 || call.HasSpread {
			continue
		}
		decl, ok := c.decls[call.Callee]
		if !ok || (decl.Kind != frontend.DeclFunction && decl.Kind != frontend.DeclMethod) {
			continue
		}
		if len(c.facts.TypeParametersOf(decl)) > 0 {
			continue
		}
		minArgs, maxArgs, hasRest := c.paramArity(decl)
		gotArgs := len(call.Arguments)
		if gotArgs < minArgs || (!hasRest && gotArgs > maxArgs) {
			c.report(call.Start, "sema.arg-count", "调用 %q 期望 %d..%d 个实参，实际传入 %d 个", decl.Name, minArgs, maxArgs, gotArgs)
			continue
		}
		for idx, argType := range call.Arguments {
			paramDecl := c.paramAt(decl, idx)
			if paramDecl == nil || paramDecl.Type == nil {
				continue
			}
			expected := paramDecl.Type
			if paramDecl.Rest {
				r := c.eval.Resolve(expected)
				if r != nil && r.Kind == frontend.KindArray && r.Element != nil {
					expected = r.Element
				}
			}
			if paramDecl.Optional || paramDecl.HasDefault {
				expected = &frontend.Type{
					Kind:    frontend.KindUnion,
					Members: []frontend.Type{*expected, {Kind: frontend.KindUndefined}},
				}
			}
			if !c.eval.AssignableTo(&argType, expected) {
				c.report(call.Start, "sema.type-mismatch", "调用 %q 第 %d 个实参类型 %s 不能赋值给形参类型 %s",
					decl.Name, idx+1, argType.String(), expected.String())
			}
		}
	}
}

func (c *checker) paramArity(decl *frontend.Declaration) (minArgs, maxArgs int, hasRest bool) {
	for _, pid := range decl.Parameters {
		p, ok := c.decls[pid]
		if !ok {
			continue
		}
		if p.Rest {
			hasRest = true
			continue
		}
		maxArgs++
		if !p.Optional && !p.HasDefault {
			minArgs++
		}
	}
	return minArgs, maxArgs, hasRest
}

func (c *checker) paramAt(decl *frontend.Declaration, index int) *frontend.Declaration {
	for i, pid := range decl.Parameters {
		p, ok := c.decls[pid]
		if !ok {
			continue
		}
		if p.Rest {
			return p
		}
		if i == index {
			return p
		}
	}
	return nil
}

func (c *checker) checkDeclarations() {
	for i := range c.facts.Declarations {
		d := &c.facts.Declarations[i]
		if d.Type != nil {
			if _, err := c.eval.Evaluate(d.Type); err != nil {
				c.report(d.Start, "sema.intersection-conflict", "声明 %q 的类型求值失败：%v", d.Name, err)
			}
		}
		if (d.Kind == frontend.DeclFunction || d.Kind == frontend.DeclMethod) && d.Body != nil {
			expectedRet := d.Result
			if d.Async && expectedRet != nil {
				r := c.eval.Resolve(expectedRet)
				if r != nil && r.Kind == frontend.KindPromise {
					expectedRet = r.Element
				}
			}
			c.checkNode(d.Body, expectedRet, d.Async)
			if expectedRet != nil && expectedRet.Kind != frontend.KindVoid && expectedRet.Kind != frontend.KindNever {
				if !nodeDefinitelyTerminates(d.Body) {
					c.report(d.Start, "sema.missing-return", "函数 %q 声明返回 %s，但存在未返回路径", d.Name, expectedRet.String())
				}
			}
		}
	}
}

func (c *checker) checkNode(n *frontend.Node, expectedRet *frontend.Type, isAsync bool) {
	if n == nil {
		return
	}
	switch n.Kind {
	case "BinaryExpression":
		if isAssignOperator(n.Op) && len(n.Children) >= 2 {
			lhs := &n.Children[0]
			rhs := &n.Children[1]
			if lhs.Kind == "Identifier" && lhs.Target > 0 {
				if targetDecl, ok := c.decls[lhs.Target]; ok {
					if targetDecl.Kind == frontend.DeclConst || (targetDecl.Kind == frontend.DeclLocal && !targetDecl.Mutable) {
						c.report(n.Start, "sema.immutable-assign", "不能对不可变常量 %q 赋值", targetDecl.Name)
					} else if n.Op == "=" && targetDecl.Type != nil && rhs.Type != nil {
						if !c.eval.AssignableTo(rhs.Type, targetDecl.Type) {
							c.report(n.Start, "sema.type-mismatch", "不能将类型 %s 赋值给 %q（类型 %s）",
								rhs.Type.String(), targetDecl.Name, targetDecl.Type.String())
						}
					}
				}
			}
		}
	case "PrefixUnaryExpression", "PostfixUnaryExpression":
		if (n.Op == "++" || n.Op == "--") && len(n.Children) >= 1 {
			target := &n.Children[0]
			if target.Kind == "Identifier" && target.Target > 0 {
				if targetDecl, ok := c.decls[target.Target]; ok {
					if targetDecl.Kind == frontend.DeclConst || (targetDecl.Kind == frontend.DeclLocal && !targetDecl.Mutable) {
						c.report(n.Start, "sema.immutable-assign", "不能对不可变常量 %q 执行 %s", targetDecl.Name, n.Op)
					}
				}
			}
		}
	case "ReturnStatement":
		if expectedRet != nil {
			if len(n.Children) == 0 {
				if expectedRet.Kind != frontend.KindVoid && expectedRet.Kind != frontend.KindUndefined {
					c.report(n.Start, "sema.type-mismatch", "函数期望返回 %s，但 return 缺少返回值", expectedRet.String())
				}
			} else if n.Children[0].Type != nil {
				got := n.Children[0].Type
				if expectedRet.Kind == frontend.KindVoid {
					if got.Kind != frontend.KindVoid && got.Kind != frontend.KindUndefined {
						c.report(n.Start, "sema.type-mismatch", "void 函数不能返回类型 %s 的值", got.String())
					}
				} else if !c.eval.AssignableTo(got, expectedRet) {
					c.report(n.Start, "sema.type-mismatch", "返回值类型 %s 不能赋值给声明返回类型 %s", got.String(), expectedRet.String())
				}
			}
		}
	case "PropertyAccessExpression":
		if len(n.Children) >= 1 && n.Name != "" && n.Children[0].Type != nil {
			base, err := c.eval.Evaluate(n.Children[0].Type)
			if err == nil && base != nil && base.Kind == frontend.KindObject && len(base.Properties) > 0 {
				found := false
				for i := range base.Properties {
					if base.Properties[i].Name == n.Name {
						found = true
						break
					}
				}
				if !found {
					c.report(n.Start, "sema.unknown-property", "类型 %s 上不存在属性 %q", base.String(), n.Name)
				}
			}
		}
	case "ArrowFunction", "FunctionExpression":
		var innerRet *frontend.Type
		if n.Type != nil {
			r := c.eval.Resolve(n.Type)
			if r != nil && r.Kind == frontend.KindFunction {
				innerRet = r.Result
			}
		}
		for i := range n.Children {
			c.checkNode(&n.Children[i], innerRet, false)
		}
		return
	}

	for i := range n.Children {
		c.checkNode(&n.Children[i], expectedRet, isAsync)
	}
}

func isAssignOperator(op string) bool {
	switch op {
	case "=", "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "<<=", ">>=", ">>>=":
		return true
	}
	return false
}

// nodeDefinitelyTerminates 判断语句或代码块是否在所有控制流路径上必然 return 或 throw。
func nodeDefinitelyTerminates(n *frontend.Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case "ReturnStatement", "ThrowStatement":
		return true
	case "Block":
		for i := range n.Children {
			if nodeDefinitelyTerminates(&n.Children[i]) {
				return true
			}
		}
		return false
	case "IfStatement":
		if len(n.Children) < 3 {
			return false
		}
		return nodeDefinitelyTerminates(&n.Children[1]) && nodeDefinitelyTerminates(&n.Children[2])
	case "TryStatement":
		if len(n.Children) == 0 {
			return false
		}
		tryTerm := nodeDefinitelyTerminates(&n.Children[0])
		hasCatch := false
		catchTerm := false
		finallyTerm := false
		for i := 1; i < len(n.Children); i++ {
			ch := &n.Children[i]
			switch ch.Kind {
			case "CatchClause":
				hasCatch = true
				for j := range ch.Children {
					if ch.Children[j].Kind == "Block" {
						catchTerm = nodeDefinitelyTerminates(&ch.Children[j])
					}
				}
			case "Block":
				finallyTerm = nodeDefinitelyTerminates(ch)
			}
		}
		if finallyTerm {
			return true
		}
		if hasCatch {
			return tryTerm && catchTerm
		}
		return tryTerm
	case "SwitchStatement":
		hasDefault := false
		allCasesTerm := true
		caseCount := 0
		for i := 1; i < len(n.Children); i++ {
			ch := &n.Children[i]
			if ch.Kind == "DefaultClause" {
				hasDefault = true
				caseCount++
				if !clauseTerminates(ch) {
					allCasesTerm = false
				}
			} else if ch.Kind == "CaseClause" {
				caseCount++
				if !clauseTerminates(ch) {
					allCasesTerm = false
				}
			}
		}
		return hasDefault && caseCount > 0 && allCasesTerm
	}
	return false
}

func clauseTerminates(clause *frontend.Node) bool {
	start := 0
	if clause.Kind == "CaseClause" {
		start = 1
	}
	for i := start; i < len(clause.Children); i++ {
		if nodeDefinitelyTerminates(&clause.Children[i]) {
			return true
		}
	}
	return false
}
