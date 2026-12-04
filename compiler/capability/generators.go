package capability

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func (c *checker) generatorProblem(t *frontend.Type, _ int) string {
	return c.checkGenerator(t, newTypeCheckState())
}

func (c *checker) checkGenerator(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindGenerator)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindGenerator {
		return "不是 Generator 类型"
	}
	if resolved.Element == nil {
		return "缺少元素类型"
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

func (c *checker) generatorUnwrapElement(result *frontend.Type) *frontend.Type {
	if result == nil {
		return nil
	}
	resolved := c.facts.ResolveType(result)
	if resolved.Kind == frontend.KindGenerator && resolved.Element != nil {
		return resolved.Element
	}
	return nil
}

// iterableElementType 解析静态可迭代类型（数组 T[]、Generator<T>、或实现 [Symbol.iterator]() 的类）的元素类型。
func (c *checker) iterableElementType(typ *frontend.Type) (*frontend.Type, bool) {
	if typ == nil {
		return nil, false
	}
	resolved := c.facts.ResolveType(typ)
	switch resolved.Kind {
	case frontend.KindArray:
		if resolved.Element == nil {
			return nil, false
		}
		return resolved.Element, true
	case frontend.KindGenerator:
		if resolved.Element == nil {
			return nil, false
		}
		return resolved.Element, true
	case frontend.KindObject:
		if resolved.Name == "" {
			return nil, false
		}
		for _, cls := range c.classByName[resolved.Name] {
			symMeth := c.findClassMethodChain(cls.ID, "[Symbol.iterator]", false)
			if symMeth == nil || symMeth.Result == nil {
				continue
			}
			subst := c.ancestorClassSubst(cls, symMeth.Owner, c.classTypeSubst(cls, resolved, nil, nil))
			iterType := c.facts.ResolveType(symMeth.Result)
			if len(subst) > 0 {
				sub := substituteCapType(*iterType, subst)
				iterType = c.facts.ResolveType(&sub)
			}
			if iterType.Kind == frontend.KindGenerator && iterType.Element != nil {
				return iterType.Element, true
			}
			if iterType.Kind == frontend.KindObject && iterType.Name != "" {
				nextMeth := c.findInstanceMethodByType(iterType, "next")
				if nextMeth != nil && nextMeth.Result != nil {
					resType := c.facts.ResolveType(nextMeth.Result)
					if resType.Kind == frontend.KindObject {
						if valProp := propertyNamed(resType, "value"); valProp != nil {
							vt := c.facts.ResolveType(&valProp.Type)
							if payload, nullish, ok := nullableUnion(vt); ok && nullish == frontend.KindUndefined {
								return payload, true
							}
							return vt, true
						}
					}
				}
			}
		}
	}
	return nil, false
}

// yieldExpression 检查生成器函数或方法中的 yield / yield* 表达式。
func (c *checker) yieldExpression(n *frontend.Node) {
	if !c.inGenerator {
		c.report(n.Start, "cap.unsupported-syntax", "yield 只能在生成器函数或生成器方法（function* / *method）中使用")
		return
	}
	if len(n.Children) != 1 {
		c.report(n.Start, "cap.unsupported-syntax", "yield 必须提供产出值表达式")
		return
	}
	val := &n.Children[0]
	if n.Op == "*" {
		if val.Type == nil {
			c.report(val.Start, "cap.bad-type", "yield* 的目标缺少类型摘要")
			return
		}
		elemType, ok := c.iterableElementType(val.Type)
		if !ok {
			c.report(val.Start, "cap.unsupported-syntax", "yield* 只支持数组、Generator 或实现 [Symbol.iterator]() 的类，实际为 %s", describeType(val.Type))
			return
		}
		if c.genElemType != nil && !c.assignableTo(elemType, c.genElemType) {
			c.report(val.Start, "cap.bad-type", "yield* 委托的元素类型是 %s，生成器期望 %s", describeType(elemType), describeType(c.genElemType))
			return
		}
		c.valueNode(val, "yield* 的可迭代对象")
		return
	}
	if c.genElemType != nil {
		c.typedValue(val, c.genElemType, "yield 产出值")
		return
	}
	c.valueNode(val, "yield 产出值")
}

// generatorCall 检查 Generator<T> 上的 .next() 调用。
func (c *checker) generatorCall(n, callee *frontend.Node, args []frontend.Node) bool {
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || len(callee.Children) != 1 {
		return false
	}
	base := &callee.Children[0]
	if base.Type == nil || c.facts.ResolveType(base.Type).Kind != frontend.KindGenerator {
		return false
	}
	if callee.Name != "next" {
		c.report(n.Start, "cap.unsupported-syntax", "Generator 当前只支持 .next() 与 for...of / yield* 迭代，不支持 .%s", callee.Name)
		return true
	}
	if len(args) != 0 {
		c.report(n.Start, "cap.arg-count", "Generator.next() 当前不支持传参，收到 %d 个参数", len(args))
		return true
	}
	c.valueNode(base, "Generator.next() 的接收者")
	return true
}
