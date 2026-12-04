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

func (c *checker) asyncGeneratorProblem(t *frontend.Type, _ int) string {
	return c.checkAsyncGenerator(t, newTypeCheckState())
}

func (c *checker) checkAsyncGenerator(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindAsyncGenerator)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindAsyncGenerator {
		return "不是 AsyncGenerator 类型"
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
	if (resolved.Kind == frontend.KindGenerator || resolved.Kind == frontend.KindAsyncGenerator) && resolved.Element != nil {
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

// asyncIterableElementType 解析异步可迭代类型（AsyncGenerator<T>、实现 [Symbol.asyncIterator]() 的类、
// 以及可被 for await...of 消费的同步可迭代对象/Promise 数组）的产出元素类型。
func (c *checker) asyncIterableElementType(typ *frontend.Type) (*frontend.Type, bool) {
	if typ == nil {
		return nil, false
	}
	resolved := c.facts.ResolveType(typ)
	if resolved.Kind == frontend.KindAsyncGenerator && resolved.Element != nil {
		return resolved.Element, true
	}
	if resolved.Kind == frontend.KindObject && resolved.Name != "" {
		for _, cls := range c.classByName[resolved.Name] {
			symMeth := c.findClassMethodChain(cls.ID, "[Symbol.asyncIterator]", false)
			if symMeth == nil || symMeth.Result == nil {
				continue
			}
			subst := c.ancestorClassSubst(cls, symMeth.Owner, c.classTypeSubst(cls, resolved, nil, nil))
			iterType := c.facts.ResolveType(symMeth.Result)
			if len(subst) > 0 {
				sub := substituteCapType(*iterType, subst)
				iterType = c.facts.ResolveType(&sub)
			}
			if iterType.Kind == frontend.KindAsyncGenerator && iterType.Element != nil {
				return iterType.Element, true
			}
			if iterType.Kind == frontend.KindObject && iterType.Name != "" {
				nextMeth := c.findInstanceMethodByType(iterType, "next")
				if nextMeth != nil && nextMeth.Result != nil {
					resType := c.facts.ResolveType(nextMeth.Result)
					if resType.Kind == frontend.KindPromise && resType.Element != nil {
						resType = c.facts.ResolveType(resType.Element)
					}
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
	// for await...of 也支持消费同步可迭代对象（若元素是 Promise<T> 则自动解包为 T）。
	if elemType, ok := c.iterableElementType(resolved); ok && elemType != nil {
		er := c.facts.ResolveType(elemType)
		if er.Kind == frontend.KindPromise && er.Element != nil {
			return er.Element, true
		}
		return elemType, true
	}
	return nil, false
}

// yieldExpression 检查生成器函数或方法（含 async function*）中的 yield / yield* 表达式。
func (c *checker) yieldExpression(n *frontend.Node) {
	if !c.inGenerator {
		c.report(n.Start, "cap.unsupported-syntax", "yield 只能在生成器函数或生成器方法（function* / async function* / *method）中使用")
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
		var elemType *frontend.Type
		var ok bool
		if c.inAsync {
			elemType, ok = c.asyncIterableElementType(val.Type)
		} else {
			elemType, ok = c.iterableElementType(val.Type)
		}
		if !ok {
			if c.inAsync {
				c.report(val.Start, "cap.unsupported-syntax", "yield* 只支持数组、Generator、AsyncGenerator 或实现 [Symbol.iterator]()/[Symbol.asyncIterator]() 的类，实际为 %s", describeType(val.Type))
			} else {
				c.report(val.Start, "cap.unsupported-syntax", "yield* 只支持数组、Generator 或实现 [Symbol.iterator]() 的类，实际为 %s", describeType(val.Type))
			}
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
		if c.inAsync && val.Type != nil {
			vt := c.facts.ResolveType(val.Type)
			if vt.Kind == frontend.KindPromise && vt.Element != nil && c.assignableTo(vt.Element, c.genElemType) {
				c.valueNode(val, "yield 产出值")
				return
			}
		}
		c.typedValue(val, c.genElemType, "yield 产出值")
		return
	}
	c.valueNode(val, "yield 产出值")
}

// generatorCall 检查 Generator<T> 与 AsyncGenerator<T> 上的 .next() 调用。
func (c *checker) generatorCall(n, callee *frontend.Node, args []frontend.Node) bool {
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || len(callee.Children) != 1 {
		return false
	}
	base := &callee.Children[0]
	if base.Type == nil {
		return false
	}
	baseKind := c.facts.ResolveType(base.Type).Kind
	if baseKind != frontend.KindGenerator && baseKind != frontend.KindAsyncGenerator {
		return false
	}
	label := "Generator"
	if baseKind == frontend.KindAsyncGenerator {
		label = "AsyncGenerator"
	}
	if callee.Name != "next" {
		c.report(n.Start, "cap.unsupported-syntax", "%s 当前只支持 .next() 与 for...of / for await...of / yield* 迭代，不支持 .%s", label, callee.Name)
		return true
	}
	if len(args) != 0 {
		c.report(n.Start, "cap.arg-count", "%s.next() 当前不支持传参，收到 %d 个参数", label, len(args))
		return true
	}
	if baseKind == frontend.KindAsyncGenerator && !c.inAsync {
		c.report(n.Start, "cap.unsupported-syntax", "AsyncGenerator.next() 必须在 async 函数、方法或异步生成器内部调用")
		return true
	}
	c.valueNode(base, label+".next() 的接收者")
	return true
}
