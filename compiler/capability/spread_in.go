package capability

import (
	"fmt"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// inExpr 检查 `"prop" in obj`：左侧必须是静态字符串字面量，右侧必须是静态对象或纯对象联合。
func (c *checker) inExpr(n *frontend.Node) {
	if len(n.Children) != 2 {
		c.report(n.Start, "cap.unsupported-syntax", "in 表达式需要两个操作数")
		return
	}
	left, right := &n.Children[0], &n.Children[1]
	if (left.Kind != "StringLiteral" && left.Kind != "NoSubstitutionTemplateLiteral") || left.Name == "" {
		c.report(left.Start, "cap.unsupported-syntax", "in 运算符左侧只支持非空静态字符串字面量，不支持动态属性名")
		return
	}
	c.valueNode(right, "in 运算符的右操作数")
	if right.Type == nil {
		c.report(right.Start, "cap.bad-type", "in 运算符的右操作数缺少类型摘要")
		return
	}
	resolved := c.facts.ResolveType(right.Type)
	switch resolved.Kind {
	case frontend.KindObject:
		if reason := c.objectProblem(resolved, 0); reason != "" {
			c.report(right.Start, "cap.bad-type", "in 运算符右操作数的%s", reason)
		}
	case frontend.KindUnion:
		if reason := c.unionProblem(resolved, 0); reason != "" {
			c.report(right.Start, "cap.bad-type", "in 运算符右操作数的%s", reason)
			return
		}
		for i := range resolved.Members {
			m := c.facts.ResolveType(&resolved.Members[i])
			if m.Kind != frontend.KindObject {
				c.report(right.Start, "cap.bad-type", "in 运算符右侧只支持静态对象或纯对象联合，实际包含 %s", describeType(m))
				return
			}
		}
	default:
		c.report(right.Start, "cap.bad-type", "in 运算符右侧只支持静态对象或纯对象联合，实际为 %s", describeType(resolved))
	}
}

// checkArraySpreadElem 检查数组字面量或剩余参数中的展开项 `...expr`。
func (c *checker) checkArraySpreadElem(spread *frontend.Node, wantElem *frontend.Type, what string) {
	if len(spread.Children) != 1 {
		c.report(spread.Start, "cap.unsupported-syntax", "%s缺少展开表达式", what)
		return
	}
	inner := &spread.Children[0]
	c.valueNode(inner, what)
	if inner.Type == nil {
		c.report(inner.Start, "cap.bad-type", "%s缺少类型摘要", what)
		return
	}
	resolved := c.facts.ResolveType(inner.Type)
	switch resolved.Kind {
	case frontend.KindArray:
		if reason := c.arrayProblem(resolved, 0); reason != "" {
			c.report(inner.Start, "cap.bad-type", "%s的%s", what, reason)
			return
		}
		if wantElem != nil && resolved.Element != nil && !c.assignableTo(resolved.Element, wantElem) {
			c.report(inner.Start, "cap.bad-type", "%s元素是 %s，需要 %s", what, describeType(resolved.Element), describeType(wantElem))
		}
	case frontend.KindTuple:
		if reason := c.tupleProblem(resolved, 0); reason != "" {
			c.report(inner.Start, "cap.bad-type", "%s的%s", what, reason)
			return
		}
		if wantElem != nil {
			for i := range resolved.Elements {
				if !c.assignableTo(&resolved.Elements[i], wantElem) {
					c.report(inner.Start, "cap.bad-type", "%s元组第 %d 个元素是 %s，需要 %s", what, i+1, describeType(&resolved.Elements[i]), describeType(wantElem))
					return
				}
			}
		}
	default:
		c.report(inner.Start, "cap.bad-type", "%s只支持展开数组或定长元组，实际为 %s", what, describeType(resolved))
	}
}

// checkTupleElemsWithSpread 检查元组字面量（支持展开定长元组）。
func (c *checker) checkTupleElemsWithSpread(n *frontend.Node, wantElems []frontend.Type) {
	slot := 0
	for i := range n.Children {
		child := &n.Children[i]
		if child.Kind == "OmittedExpression" {
			c.report(child.Start, "cap.unsupported-syntax", "元组字面量不支持空槽")
			continue
		}
		if child.Kind == "SpreadElement" {
			if len(child.Children) != 1 {
				c.report(child.Start, "cap.unsupported-syntax", "元组展开元素缺少表达式")
				continue
			}
			inner := &child.Children[0]
			c.valueNode(inner, "元组展开元素")
			if inner.Type == nil {
				c.report(inner.Start, "cap.bad-type", "元组展开元素缺少类型摘要")
				continue
			}
			resolved := c.facts.ResolveType(inner.Type)
			if resolved.Kind != frontend.KindTuple {
				c.report(inner.Start, "cap.bad-type", "元组字面量只支持展开定长元组，实际为 %s", describeType(resolved))
				continue
			}
			if reason := c.tupleProblem(resolved, 0); reason != "" {
				c.report(inner.Start, "cap.bad-type", "元组展开元素的%s", reason)
				continue
			}
			for j := range resolved.Elements {
				if slot >= len(wantElems) {
					c.report(child.Start, "cap.bad-type", "元组字面量展开后元素过多，类型只需要 %d 个", len(wantElems))
					return
				}
				if !c.assignableTo(&resolved.Elements[j], &wantElems[slot]) {
					c.report(child.Start, "cap.bad-type", "元组展开第 %d 个元素是 %s，需要 %s", slot+1, describeType(&resolved.Elements[j]), describeType(&wantElems[slot]))
				}
				slot++
			}
			continue
		}
		if slot >= len(wantElems) {
			c.report(child.Start, "cap.bad-type", "元组字面量元素过多，类型只需要 %d 个", len(wantElems))
			return
		}
		c.checkSameShape(child, &wantElems[slot], "元组元素")
		c.valueNode(child, "元组元素")
		slot++
	}
	for ; slot < len(wantElems); slot++ {
		if !c.assignableTo(&frontend.Type{Kind: frontend.KindUndefined}, &wantElems[slot]) {
			c.report(n.Start, "cap.bad-type", "元组字面量有 %d 个元素，类型需要 %d 个", slot, len(wantElems))
			return
		}
	}
}

func objectLiteralHasSpread(n *frontend.Node) bool {
	if n == nil {
		return false
	}
	for i := range n.Children {
		if n.Children[i].Kind == "SpreadAssignment" {
			return true
		}
	}
	return false
}

// checkObjectLiteralWithSpread 按目标对象形状核对带 `...src` 的对象字面量：
// 验证展开源为静态对象、同名字段按从左到右覆盖、最终必填字段完备且类型可赋给目标属性。
func (c *checker) checkObjectLiteralWithSpread(value *frontend.Node, want *frontend.Type, what string, checkValues bool) {
	if reason := c.objectProblem(want, 0); reason != "" {
		c.report(value.Start, "cap.bad-type", "%s需要 %s，但目标对象%s", what, describeType(want), reason)
		return
	}
	type propSource struct {
		fromSpread bool
		propNode   *frontend.Node
		spreadProp *frontend.Property
		spreadNode *frontend.Node
	}
	final := make(map[string]propSource, len(want.Properties))
	seenDirect := make(map[string]bool)

	for i := range value.Children {
		field := &value.Children[i]
		switch field.Kind {
		case "PropertyAssignment", "ShorthandPropertyAssignment":
			if field.Name == "" || len(field.Children) != 1 {
				c.report(field.Start, "cap.unsupported-syntax", "对象字段必须是 name: value 或简写属性形式")
				continue
			}
			if seenDirect[field.Name] {
				c.report(field.Start, "cap.duplicate-field", "对象字段 %q 重复", field.Name)
				continue
			}
			seenDirect[field.Name] = true
			final[field.Name] = propSource{fromSpread: false, propNode: &field.Children[0]}
			if checkValues {
				c.valueNode(&field.Children[0], "对象字段 "+field.Name)
			}
		case "SpreadAssignment":
			if len(field.Children) != 1 {
				c.report(field.Start, "cap.unsupported-syntax", "对象展开缺少源表达式")
				continue
			}
			src := &field.Children[0]
			if checkValues {
				c.valueNode(src, "对象展开源")
			}
			if src.Type == nil {
				c.report(src.Start, "cap.bad-type", "对象展开源缺少类型摘要")
				continue
			}
			srcType := c.facts.ResolveType(src.Type)
			if srcType.Kind != frontend.KindObject {
				c.report(src.Start, "cap.bad-type", "对象展开源必须是静态对象，实际为 %s", describeType(srcType))
				continue
			}
			if reason := c.objectProblem(srcType, 0); reason != "" {
				c.report(src.Start, "cap.bad-type", "对象展开源的%s", reason)
				continue
			}
			for j := range srcType.Properties {
				sp := &srcType.Properties[j]
				if propertyNamed(want, sp.Name) == nil {
					continue
				}
				// 若之前已有确定的必填来源且本次展开的属性是可选属性，保持前值兜底语义，仍记录覆盖。
				prev, hasPrev := final[sp.Name]
				if sp.Optional && hasPrev {
					if !prev.fromSpread || (prev.spreadProp != nil && !prev.spreadProp.Optional) {
						continue
					}
				}
				final[sp.Name] = propSource{fromSpread: true, spreadProp: sp, spreadNode: src}
			}
		default:
			c.report(field.Start, "cap.unsupported-syntax", "对象字段必须是 name: value 或 ...obj 形式")
		}
	}

	for i := range want.Properties {
		wp := &want.Properties[i]
		src, ok := final[wp.Name]
		if !ok {
			if !wp.Optional {
				c.report(value.Start, "cap.unsupported-syntax", "对象字面量缺少必填字段 %q", wp.Name)
			}
			continue
		}
		if !src.fromSpread {
			c.checkSameShape(src.propNode, &wp.Type, "对象字段 "+wp.Name)
		} else if src.spreadProp != nil {
			spType := c.facts.ResolveType(&src.spreadProp.Type)
			wpType := c.facts.ResolveType(&wp.Type)
			if !c.assignableTo(spType, wpType) {
				// 允许 T | undefined 可选属性展开到同 T（由 TypeScript 保证合并后必有值，降低时用 OpSelect 保护）。
				if payload, nullish, ok := nullableUnion(spType); !(ok && nullish == frontend.KindUndefined && c.assignableTo(payload, wpType)) {
					c.report(src.spreadNode.Start, "cap.bad-type", "对象展开字段 %q 的类型是 %s，需要 %s", wp.Name, describeType(spType), describeType(wpType))
				}
			}
		}
	}
}

// hasSpreadArg 报告实参列表中是否包含展开实参 `...expr`。
func hasSpreadArg(args []frontend.Node) bool {
	for i := range args {
		if args[i].Kind == "SpreadElement" {
			return true
		}
	}
	return false
}

// checkCallArgsWithSpread 统一核对含 `...expr` 展开的调用实参：
// 1. 固定参数位置允许展开定长元组（按静态槽位展平）；
// 2. 尾部剩余参数（restIdx >= 0）位置允许混合普通实参与 `...arr` / `...tuple`；
// 3. 对没有剩余参数的位置展开动态数组 T[] 明确拒绝。
func (c *checker) checkCallArgsWithSpread(
	n *frontend.Node,
	paramTypes []*frontend.Type,
	hasDefault []bool,
	optional []bool,
	restIdx int,
	restElem *frontend.Type,
	label string,
	args []frontend.Node,
) {
	fixedCount := len(paramTypes)
	if restIdx >= 0 {
		fixedCount = restIdx
	}

	pos := 0
	inRest := restIdx == 0
	for i := range args {
		arg := &args[i]
		if arg.Kind == "SpreadElement" {
			if len(arg.Children) != 1 {
				c.report(arg.Start, "cap.unsupported-syntax", "调用 %q 的展开实参缺少表达式", label)
				return
			}
			inner := &arg.Children[0]
			if inRest || (restIdx >= 0 && pos >= restIdx) {
				inRest = true
				c.checkArraySpreadElem(arg, restElem, "调用 "+label+" 的展开剩余实参")
				continue
			}
			// 仍在固定参数位置：仅允许展开定长元组
			c.valueNode(inner, "调用 "+label+" 的展开实参")
			if inner.Type == nil {
				c.report(inner.Start, "cap.bad-type", "调用 %q 的展开实参缺少类型摘要", label)
				return
			}
			resolved := c.facts.ResolveType(inner.Type)
			if resolved.Kind != frontend.KindTuple {
				c.report(arg.Start, "cap.unsupported-syntax", "调用 %q 的固定参数位置只支持展开定长元组，动态数组 %s 只能展开到剩余参数", label, describeType(resolved))
				return
			}
			if reason := c.tupleProblem(resolved, 0); reason != "" {
				c.report(inner.Start, "cap.bad-type", "调用 %q 的展开元组的%s", label, reason)
				return
			}
			for j := range resolved.Elements {
				elemType := &resolved.Elements[j]
				if restIdx >= 0 && pos >= restIdx {
					inRest = true
					if restElem != nil && !c.assignableTo(elemType, restElem) {
						c.report(inner.Start, "cap.bad-type", "调用 %q 的展开元组第 %d 个元素是 %s，需要 %s", label, j+1, describeType(elemType), describeType(restElem))
					}
					pos++
					continue
				}
				if pos >= fixedCount {
					c.report(arg.Start, "cap.arg-count", "调用 %q 展开后实参过多，声明最多接受 %d 个参数", label, fixedCount)
					return
				}
				if paramTypes[pos] != nil && !c.assignableTo(elemType, paramTypes[pos]) {
					c.report(inner.Start, "cap.bad-type", "调用 %q 的第 %d 个实参是 %s，需要 %s", label, pos+1, describeType(elemType), describeType(paramTypes[pos]))
				}
				pos++
			}
			continue
		}

		if inRest || (restIdx >= 0 && pos >= restIdx) {
			inRest = true
			if restElem != nil {
				c.typedValue(arg, restElem, "调用 "+label+" 的剩余实参")
			} else {
				c.valueNode(arg, "调用 "+label+" 的剩余实参")
			}
			pos++
			continue
		}
		if pos >= fixedCount {
			c.report(arg.Start, "cap.arg-count", "调用 %q 实参过多，声明最多接受 %d 个参数", label, fixedCount)
			return
		}
		if paramTypes[pos] == nil {
			c.valueNode(arg, "调用 "+label+" 的实参")
		} else {
			if pos < len(hasDefault) && hasDefault[pos] {
				if kind, ok := nullishKind(arg); ok && kind == frontend.KindUndefined {
					pos++
					continue
				}
			}
			c.typedValue(arg, paramTypes[pos], "调用 "+label+" 的实参")
		}
		pos++
	}

	// 检查必填固定参数是否都已满足
	required := 0
	for i := 0; i < fixedCount; i++ {
		isOpt := i < len(optional) && optional[i]
		isDef := i < len(hasDefault) && hasDefault[i]
		if !isOpt && !isDef {
			required = i + 1
		}
	}
	if !inRest && pos < required {
		c.report(n.Start, "cap.arg-count", "调用 %q 给了 %d 个实参，至少需要 %d 个", label, pos, required)
	}
}

// checkCrossModuleArgsWithSpread 在单文件能力检查阶段放行跨模块调用中的合法数组/元组展开实参。
func (c *checker) checkCrossModuleArgsWithSpread(args []frontend.Node, label string) {
	for i := range args {
		if args[i].Kind == "SpreadElement" {
			c.checkArraySpreadElem(&args[i], nil, fmt.Sprintf("调用 %s 的展开实参", label))
			continue
		}
		c.valueNode(&args[i], "调用 "+label+" 的实参")
	}
}
