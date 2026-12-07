package capability

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// unionContainsKind 报告多成员联合是否包含指定基础种类（如 null、undefined 或标量）。
func (c *checker) unionContainsKind(u *frontend.Type, k frontend.Kind) bool {
	if u == nil {
		return false
	}
	resolved := c.facts.ResolveType(u)
	if resolved.Kind != frontend.KindUnion {
		return false
	}
	for i := range resolved.Members {
		if c.facts.ResolveType(&resolved.Members[i]).Kind == k {
			return true
		}
	}
	return false
}

// matchUnionObjectMember 从多成员联合中挑选与对象字面量最匹配的 object 成员。
// 先筛出属性结构兼容（所有已写字段存在且所有必填字段齐全）的候选成员；若有多个
// 候选（例如字段名相同但可选字段或判别字面量不同），再按字段的字面量值精确消歧。
func (c *checker) matchUnionObjectMember(lit *frontend.Node, u *frontend.Type) *frontend.Type {
	if lit == nil || u == nil {
		return nil
	}
	resolved := c.facts.ResolveType(u)
	if resolved.Kind != frontend.KindUnion {
		return nil
	}
	written := make(map[string]*frontend.Node, len(lit.Children))
	for i := range lit.Children {
		f := &lit.Children[i]
		if (f.Kind == "PropertyAssignment" || f.Kind == "ShorthandPropertyAssignment") && f.Name != "" && len(f.Children) == 1 {
			written[f.Name] = &f.Children[0]
		} else if f.Kind == "SpreadAssignment" && len(f.Children) == 1 && f.Children[0].Type != nil {
			srcType := c.facts.ResolveType(f.Children[0].Type)
			if srcType.Kind == frontend.KindObject {
				for j := range srcType.Properties {
					p := &srcType.Properties[j]
					written[p.Name] = &frontend.Node{Type: &p.Type}
				}
			}
		}
	}
	var candidates []*frontend.Type
	for i := range resolved.Members {
		m := c.facts.ResolveType(&resolved.Members[i])
		if m.Kind != frontend.KindObject {
			continue
		}
		if objectLiteralFits(written, m) {
			candidates = append(candidates, m)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	if len(candidates) == 1 {
		return candidates[0]
	}
	// 多个对象成员结构兼容时，按字面量判别字段值消歧。
	for _, cand := range candidates {
		if objectLiteralMatchesDiscriminant(written, cand) {
			return cand
		}
	}
	return candidates[0]
}

func objectLiteralFits(written map[string]*frontend.Node, obj *frontend.Type) bool {
	for name := range written {
		if propertyNamed(obj, name) == nil {
			return false
		}
	}
	for i := range obj.Properties {
		prop := &obj.Properties[i]
		if !prop.Optional {
			if _, ok := written[prop.Name]; !ok {
				return false
			}
		}
	}
	return true
}

func objectLiteralMatchesDiscriminant(written map[string]*frontend.Node, obj *frontend.Type) bool {
	matchedAny := false
	for i := range obj.Properties {
		prop := &obj.Properties[i]
		if prop.Type.Literal == "" {
			continue
		}
		valNode, ok := written[prop.Name]
		if !ok {
			return false
		}
		if valNode.Type != nil && valNode.Type.Literal != "" {
			if valNode.Type.Literal != prop.Type.Literal {
				return false
			}
			matchedAny = true
			continue
		}
		if valNode.Kind == "StringLiteral" || valNode.Kind == "NoSubstitutionTemplateLiteral" {
			if valNode.Name != prop.Type.Literal {
				return false
			}
			matchedAny = true
		} else if valNode.Kind == "TrueKeyword" {
			if prop.Type.Literal != "true" {
				return false
			}
			matchedAny = true
		} else if valNode.Kind == "FalseKeyword" {
			if prop.Type.Literal != "false" {
				return false
			}
			matchedAny = true
		}
	}
	return matchedAny
}

// matchUnionArrayMember 从多成员联合中寻找与数组/元组字面量匹配的 array 或 tuple 成员。
func (c *checker) matchUnionArrayMember(lit *frontend.Node, u *frontend.Type) *frontend.Type {
	if lit == nil || u == nil {
		return nil
	}
	resolved := c.facts.ResolveType(u)
	if resolved.Kind != frontend.KindUnion {
		return nil
	}
	litKind := frontend.Kind("")
	if lit.Type != nil {
		litKind = c.facts.ResolveType(lit.Type).Kind
	}
	for i := range resolved.Members {
		m := c.facts.ResolveType(&resolved.Members[i])
		if m.Kind == frontend.KindArray && (litKind == frontend.KindArray || litKind == "") {
			return m
		}
		if m.Kind == frontend.KindTuple && litKind == frontend.KindTuple && len(m.Elements) == len(lit.Children) {
			return m
		}
	}
	for i := range resolved.Members {
		m := c.facts.ResolveType(&resolved.Members[i])
		if m.Kind == frontend.KindArray || (m.Kind == frontend.KindTuple && len(m.Elements) == len(lit.Children)) {
			return m
		}
	}
	return nil
}

// typeofCompare 检查 `typeof expr === "string" | "number" | "boolean" | "undefined"`（含 !==）。
// 明确拒绝 `"object"`、`"function"`、`"symbol"`、`"bigint"` 等模糊或不支持的 typeof 比较。
func (c *checker) typeofCompare(n, typeofNode, litNode *frontend.Node) {
	if len(typeofNode.Children) != 1 {
		c.report(typeofNode.Start, "cap.unsupported-syntax", "typeof 缺少操作数")
		return
	}
	if litNode.Kind != "StringLiteral" && litNode.Kind != "NoSubstitutionTemplateLiteral" {
		c.report(n.Start, "cap.unsupported-syntax", "typeof 比较的另一侧必须是字符串字面量（\"string\"、\"number\"、\"boolean\" 或 \"undefined\"）")
		return
	}
	switch litNode.Name {
	case "string", "number", "boolean", "undefined":
	default:
		c.report(n.Start, "cap.unsupported-syntax", "typeof 比较只支持 \"string\"、\"number\"、\"boolean\" 或 \"undefined\"，不支持 %q", litNode.Name)
		return
	}
	operand := &typeofNode.Children[0]
	if operand.Type == nil {
		c.report(operand.Start, "cap.bad-type", "typeof 的操作数缺少类型摘要")
		return
	}
	opType := c.facts.ResolveType(operand.Type)
	if storage := c.storageType(operand); storage != nil {
		opType = storage
	}
	if opType.Kind == frontend.KindVoid || opType.Kind == frontend.KindAny {
		c.report(operand.Start, "cap.bad-type", "typeof 的操作数类型 %s 不受支持", describeType(opType))
		return
	}
	c.node(operand)
}

// typeofExpr 检查独立的 `typeof expr`（例如 `switch (typeof x)` 或赋值）。
// 仅当操作数存储类型为 string / number / boolean / undefined 或它们的联合时放行，
// 避免 object / array / null / function 的模糊运行时 typeof 语义。
func (c *checker) typeofExpr(n *frontend.Node) {
	if len(n.Children) != 1 {
		c.report(n.Start, "cap.unsupported-syntax", "typeof 缺少操作数")
		return
	}
	operand := &n.Children[0]
	if operand.Type == nil {
		c.report(operand.Start, "cap.bad-type", "typeof 的操作数缺少类型摘要")
		return
	}
	opType := c.facts.ResolveType(operand.Type)
	if storage := c.storageType(operand); storage != nil {
		opType = storage
	}
	if !c.isSimpleTypeofType(opType) {
		c.report(n.Start, "cap.unsupported-syntax", "独立的 typeof 只支持 string、number、boolean、undefined 或它们的联合，实际为 %s", describeType(opType))
		return
	}
	c.node(operand)
}

func (c *checker) isSimpleTypeofType(t *frontend.Type) bool {
	if t == nil {
		return false
	}
	resolved := c.facts.ResolveType(t)
	switch resolved.Kind {
	case frontend.KindString, frontend.KindNumber, frontend.KindBoolean, frontend.KindUndefined:
		return true
	case frontend.KindUnion:
		for i := range resolved.Members {
			mk := c.facts.ResolveType(&resolved.Members[i]).Kind
			if mk != frontend.KindString && mk != frontend.KindNumber && mk != frontend.KindBoolean && mk != frontend.KindUndefined {
				return false
			}
		}
		return len(resolved.Members) >= 2
	}
	return false
}

// switchStatement 检查 switch (expr) { case ...: ... default: ... }。
// 要求判别表达式为 number / string / boolean，各 case 表达式同类型，允许空 case 合并，
// 拒绝非空非末尾子句的隐式贯穿（fallthrough）。
func (c *checker) switchStatement(n *frontend.Node) {
	if !c.inFunction {
		c.report(n.Start, "cap.unsupported-syntax", "模块级 switch 不在本阶段子集内")
		return
	}
	if len(n.Children) != 2 {
		c.report(n.Start, "cap.unsupported-syntax", "switch 有 %d 个子节点；需要判别表达式和分支块", len(n.Children))
		return
	}
	disc, block := &n.Children[0], &n.Children[1]
	if disc.Type == nil {
		c.report(disc.Start, "cap.bad-type", "switch 的判别表达式缺少类型摘要")
		return
	}
	discType := c.facts.ResolveType(disc.Type)
	if !isValueKind(discType.Kind) {
		c.report(disc.Start, "cap.bad-type", "switch 只支持 number、string 或 boolean 判别值，实际为 %s", describeType(discType))
		return
	}
	c.valueNode(disc, "switch 的判别表达式")
	if block.Kind != "CaseBlock" {
		c.report(block.Start, "cap.unsupported-syntax", "switch 缺少 CaseBlock")
		return
	}

	c.switchDepth++
	defer func() { c.switchDepth-- }()

	clauses := block.Children
	for i := range clauses {
		clause := &clauses[i]
		var stmts []frontend.Node
		switch clause.Kind {
		case "CaseClause":
			if len(clause.Children) == 0 {
				c.report(clause.Start, "cap.unsupported-syntax", "case 缺少匹配表达式")
				continue
			}
			caseExpr := &clause.Children[0]
			if caseExpr.Type == nil || c.facts.ResolveType(caseExpr.Type).Kind != discType.Kind {
				c.report(caseExpr.Start, "cap.bad-type", "case 表达式是 %s，需要 %s", describeType(caseExpr.Type), discType.Kind)
			} else {
				c.valueNode(caseExpr, "case 表达式")
			}
			stmts = clause.Children[1:]
		case "DefaultClause":
			stmts = clause.Children
		default:
			c.report(clause.Start, "cap.unsupported-syntax", "switch 分支 %s 不受支持", clause.Kind)
			continue
		}

		// 非空且非最后一个子句必须显式终止（break / continue / return），禁止隐式 fallthrough。
		if len(stmts) > 0 && i < len(clauses)-1 && !stmtsTerminate(stmts) {
			c.report(clause.Start, "cap.switch-fallthrough", "switch 的非空分支必须以 break、continue 或 return 显式结束，不允许隐式贯穿")
		}
		for j := range stmts {
			c.node(&stmts[j])
		}
	}
}

func stmtsTerminate(stmts []frontend.Node) bool {
	for i := range stmts {
		if stmtTerminates(&stmts[i]) {
			return true
		}
	}
	return false
}

func stmtTerminates(n *frontend.Node) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case "ReturnStatement", "BreakStatement", "ContinueStatement":
		return true
	case "Block":
		return stmtsTerminate(n.Children)
	case "IfStatement":
		return len(n.Children) == 3 && stmtTerminates(&n.Children[1]) && stmtTerminates(&n.Children[2])
	}
	return false
}
