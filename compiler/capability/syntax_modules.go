package capability

import (
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

func namespaceImports(facts *frontend.Facts) map[string]string {
	out := make(map[string]string)
	for _, imp := range facts.Imports {
		if imp.TypeOnly || !imp.Namespace {
			continue
		}
		out[imp.Local] = imp.Module
	}
	return out
}

// templateExpression 检查带插值的模板字符串：每个插值表达式必须是 string、number 或 boolean。
func (c *checker) templateExpression(n *frontend.Node) {
	for i := range n.Children {
		child := &n.Children[i]
		switch child.Kind {
		case "TemplateHead", "TemplateMiddle", "TemplateTail":
			continue
		}
		if child.Type != nil && child.Type.Kind == frontend.KindVoid {
			c.report(child.Start, "cap.void-value", "模板字符串插值需要一个值，但这里是 void 调用")
			continue
		}
		if child.Type == nil {
			c.report(child.Start, "cap.bad-type", "模板字符串插值缺少类型摘要")
			continue
		}
		resolved := c.facts.ResolveType(child.Type)
		if !isValueKind(resolved.Kind) {
			c.report(child.Start, "cap.bad-type", "模板字符串插值只支持 string、number 或 boolean，实际为 %s", describeType(resolved))
			continue
		}
		c.node(child)
	}
}

// checkNoSpreadArgs 拒绝调用点展开参数（fn(...xs)）。
func (c *checker) checkNoSpreadArgs(args []frontend.Node) bool {
	ok := true
	for i := range args {
		if args[i].Kind == "SpreadElement" {
			c.report(args[i].Start, "cap.unsupported-syntax", "调用点展开参数 (...xs) 不在本阶段子集内")
			ok = false
		}
	}
	return ok
}

// destructuringDecl 检查局部变量解构声明：const/let { ... } = expr 或 const/let [ ... ] = expr。
func (c *checker) destructuringDecl(n *frontend.Node) {
	if len(n.Children) != 2 {
		c.report(n.Start, "cap.unsupported-syntax", "解构声明缺少模式或初始值")
		return
	}
	pat, init := &n.Children[0], &n.Children[1]
	c.valueNode(init, "解构初始化值")
	if init.Type == nil {
		c.report(init.Start, "cap.bad-type", "解构初始化值缺少类型摘要")
		return
	}
	c.bindingPattern(pat, init.Type, "解构")
}

// bindingPattern 递归检查对象解构、定长元组解构与动态数组解构模式（含剩余元素/属性）。
func (c *checker) bindingPattern(pat *frontend.Node, srcType *frontend.Type, what string) {
	if pat == nil || srcType == nil {
		return
	}
	resolved := c.facts.ResolveType(srcType)
	switch pat.Kind {
	case "ObjectBindingPattern":
		if resolved.Kind != frontend.KindObject {
			c.report(pat.Start, "cap.bad-type", "%s目标类型是 %s，需要对象类型", what, describeType(resolved))
			return
		}
		if reason := c.objectProblem(resolved, 0); reason != "" {
			c.report(pat.Start, "cap.bad-type", "%s对象类型的%s", what, reason)
			return
		}
		excluded := make(map[string]bool, len(pat.Children))
		for i := range pat.Children {
			elem := &pat.Children[i]
			if elem.Kind != "BindingElement" {
				c.report(elem.Start, "cap.unsupported-syntax", "对象解构包含不支持的子节点 %s", elem.Kind)
				continue
			}
			if elem.Op == "..." {
				if i != len(pat.Children)-1 {
					c.report(elem.Start, "cap.unsupported-syntax", "对象解构中的剩余属性 (...rest) 必须位于最后")
					continue
				}
				if elem.Decl == 0 {
					c.report(elem.Start, "cap.unsupported-syntax", "对象剩余属性 (...rest) 缺少局部声明")
					continue
				}
				decl, ok := c.facts.Declaration(elem.Decl)
				if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet && decl.Kind != frontend.DeclConst) || decl.Type == nil {
					c.report(elem.Start, "cap.unknown-name", "对象剩余属性 (...rest) 没有有效的声明或类型摘要")
					continue
				}
				restType := c.facts.ResolveType(decl.Type)
				if restType.Kind != frontend.KindObject {
					c.report(elem.Start, "cap.bad-type", "对象剩余属性 (...rest) 的类型是 %s，需要对象类型", describeType(restType))
					continue
				}
				if reason := c.objectProblem(restType, 0); reason != "" {
					c.report(elem.Start, "cap.bad-type", "对象剩余属性 (...rest) 的%s", reason)
					continue
				}
				for j := range restType.Properties {
					rp := &restType.Properties[j]
					if excluded[rp.Name] {
						continue
					}
					if propertyNamed(resolved, rp.Name) == nil {
						c.report(elem.Start, "cap.unknown-field", "类型 %s 没有剩余属性 %q", describeType(resolved), rp.Name)
					}
				}
				continue
			}
			if elem.Name == "" {
				c.report(elem.Start, "cap.unsupported-syntax", "对象解构不支持计算属性名")
				continue
			}
			excluded[elem.Name] = true
			prop := propertyNamed(resolved, elem.Name)
			if prop == nil {
				c.report(elem.Start, "cap.unknown-field", "类型 %s 没有属性 %q", describeType(resolved), elem.Name)
				continue
			}
			c.bindingElement(elem, c.facts.ResolveType(&prop.Type), what+"属性 "+elem.Name)
		}
	case "ArrayBindingPattern":
		if resolved.Kind == frontend.KindArray {
			if reason := c.arrayProblem(resolved, 0); reason != "" {
				c.report(pat.Start, "cap.bad-type", "%s数组类型的%s", what, reason)
				return
			}
			elemType := c.facts.ResolveType(resolved.Element)
			for i := range pat.Children {
				elem := &pat.Children[i]
				if elem.Kind == "OmittedExpression" {
					continue
				}
				if elem.Kind != "BindingElement" {
					c.report(elem.Start, "cap.unsupported-syntax", "数组解构包含不支持的子节点 %s", elem.Kind)
					continue
				}
				if elem.Op == "..." {
					if i != len(pat.Children)-1 {
						c.report(elem.Start, "cap.unsupported-syntax", "数组解构中的剩余元素 (...rest) 必须位于最后")
						continue
					}
					c.bindingElement(elem, resolved, what+"剩余元素")
					continue
				}
				c.bindingElement(elem, elemType, fmt.Sprintf("%s第 %d 个元素", what, i+1))
			}
			return
		}
		if resolved.Kind != frontend.KindTuple {
			c.report(pat.Start, "cap.bad-type", "%s目标类型是 %s，需要定长元组或数组类型", what, describeType(resolved))
			return
		}
		if reason := c.tupleProblem(resolved, 0); reason != "" {
			c.report(pat.Start, "cap.bad-type", "%s元组类型的%s", what, reason)
			return
		}
		idx := 0
		for i := range pat.Children {
			elem := &pat.Children[i]
			if elem.Kind == "OmittedExpression" {
				idx++
				continue
			}
			if elem.Kind != "BindingElement" {
				c.report(elem.Start, "cap.unsupported-syntax", "元组解构包含不支持的子节点 %s", elem.Kind)
				idx++
				continue
			}
			if elem.Op == "..." {
				if i != len(pat.Children)-1 {
					c.report(elem.Start, "cap.unsupported-syntax", "元组解构中的剩余元素 (...rest) 必须位于最后")
					continue
				}
				if elem.Decl == 0 {
					c.report(elem.Start, "cap.unsupported-syntax", "元组剩余元素 (...rest) 缺少局部声明")
					continue
				}
				decl, ok := c.facts.Declaration(elem.Decl)
				if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet) || decl.Type == nil {
					c.report(elem.Start, "cap.unknown-name", "元组剩余元素 (...rest) 没有有效的局部声明或类型摘要")
					continue
				}
				restType := c.facts.ResolveType(decl.Type)
				switch restType.Kind {
				case frontend.KindTuple:
					if reason := c.tupleProblem(restType, 0); reason != "" {
						c.report(elem.Start, "cap.bad-type", "元组剩余元素 (...rest) 的%s", reason)
					}
				case frontend.KindArray:
					if reason := c.arrayProblem(restType, 0); reason != "" {
						c.report(elem.Start, "cap.bad-type", "元组剩余元素 (...rest) 的%s", reason)
					}
				default:
					c.report(elem.Start, "cap.bad-type", "元组剩余元素 (...rest) 的类型是 %s，需要元组或数组类型", describeType(restType))
				}
				continue
			}
			if idx >= len(resolved.Elements) {
				c.report(elem.Start, "cap.index-bounds", "元组解构索引 %d 越界；长度是 %d", idx, len(resolved.Elements))
				idx++
				continue
			}
			elemType := c.facts.ResolveType(&resolved.Elements[idx])
			c.bindingElement(elem, elemType, fmt.Sprintf("%s第 %d 个元素", what, idx+1))
			idx++
		}
	default:
		c.report(pat.Start, "cap.unsupported-syntax", "不支持的解构模式 %s", pat.Kind)
	}
}

func (c *checker) bindingElement(elem *frontend.Node, srcType *frontend.Type, what string) {
	var nested *frontend.Node
	var init *frontend.Node
	for i := range elem.Children {
		ch := &elem.Children[i]
		if ch.Kind == "ObjectBindingPattern" || ch.Kind == "ArrayBindingPattern" {
			nested = ch
		} else {
			init = ch
		}
	}
	targetType := srcType
	if init != nil {
		if payload, nullish, ok := nullableUnion(srcType); ok && nullish == frontend.KindUndefined {
			targetType = c.facts.ResolveType(payload)
		}
		c.typedValue(init, targetType, what+"的默认值")
	}
	if nested != nil {
		c.bindingPattern(nested, targetType, what)
		return
	}
	if elem.Decl == 0 {
		c.report(elem.Start, "cap.unsupported-syntax", "解构绑定缺少声明；var 解构不在本阶段子集内")
		return
	}
	decl, ok := c.facts.Declaration(elem.Decl)
	if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet && decl.Kind != frontend.DeclConst) {
		c.report(elem.Start, "cap.unknown-name", "解构绑定没有对应的声明")
	}
}

// propertyAccessRoot 提取属性访问链最左侧的根标识符（如 A.B.c 返回 A）。
func propertyAccessRoot(n *frontend.Node) *frontend.Node {
	cur := n
	for cur != nil && cur.Kind == "PropertyAccessExpression" && len(cur.Children) == 1 {
		cur = &cur.Children[0]
	}
	if cur != nil && cur.Kind == "Identifier" {
		return cur
	}
	return nil
}

// crossModuleNamespaceRef 若属性访问链指向跨模块导入的命名空间成员（含 export namespace 与 export * as ns from），返回对应的引用。
func (c *checker) crossModuleNamespaceRef(n *frontend.Node) (frontend.Reference, bool) {
	if n == nil || n.Kind != "PropertyAccessExpression" || n.Op == "?." {
		return frontend.Reference{}, false
	}
	root := propertyAccessRoot(n)
	if root == nil || root.Target != 0 {
		return frontend.Reference{}, false
	}
	isImported := c.namespaces[root.Name] != ""
	if !isImported {
		for _, imp := range c.facts.Imports {
			if !imp.TypeOnly && imp.Local == root.Name {
				isImported = true
				break
			}
		}
	}
	if !isImported {
		return frontend.Reference{}, false
	}
	for _, ref := range c.facts.References {
		if ref.Name == n.Name && ref.Start >= n.Start && ref.Start < n.Start+n.Length &&
			ref.TargetModule != "" && ref.TargetModule != c.facts.ModulePath &&
			!strings.HasPrefix(ref.TargetModule, "bundled:") {
			return ref, true
		}
	}
	return frontend.Reference{}, false
}

// isCrossModuleNamespaceRef 判断属性访问链是否指向跨模块导入的命名空间成员（含 export namespace 与 export * as ns from）。
func (c *checker) isCrossModuleNamespaceRef(n *frontend.Node) bool {
	_, ok := c.crossModuleNamespaceRef(n)
	return ok
}

// namespaceCall 检查通过命名空间发起的调用：mod.fn(...)、stdMod.fn(...) 或 Foo.fn(...)。
func (c *checker) namespaceCall(n, callee *frontend.Node, args []frontend.Node) bool {
	if callee.Target != 0 {
		decl, ok := c.facts.Declaration(callee.Target)
		if !ok {
			return false
		}
		if decl.Kind == frontend.DeclFunction {
			c.directFunctionCall(n, decl, args)
			return true
		}
		if decl.Kind == frontend.DeclStdlib {
			if mod, exp, ok := stdlib.LookupExport(decl.Module, decl.Name); ok {
				c.stdlibCall(n, mod, exp, args)
				return true
			}
		}
		return false
	}
	if len(callee.Children) == 1 && callee.Children[0].Kind == "Identifier" && callee.Children[0].Target == 0 {
		if modPath, ok := c.namespaces[callee.Children[0].Name]; ok {
			if mod, ok := stdlib.Lookup(modPath); ok {
				exp, found := mod.Export(callee.Name)
				if !found {
					c.report(n.Start, "cap.unknown-callee", "标准库模块 %s 没有导出 %q", mod.Specifier, callee.Name)
					return true
				}
				c.stdlibCall(n, mod, exp, args)
				return true
			}
			c.checkCrossModuleArgsWithSpread(args, callee.Children[0].Name+"."+callee.Name)
			return true
		}
	}
	if ref, ok := c.crossModuleNamespaceRef(callee); ok {
		if mod, exp, isStd := stdlib.LookupExport(ref.TargetModule, ref.TargetName); isStd {
			c.stdlibCall(n, mod, exp, args)
			return true
		}
		c.checkCrossModuleArgsWithSpread(args, callee.Name)
		return true
	}
	return false
}

// namespaceField 检查通过命名空间读取成员值（如 mod.CONST、stdMod.PI 或 Foo.CONST）。
func (c *checker) namespaceField(n *frontend.Node) bool {
	if n.Target != 0 {
		decl, ok := c.facts.Declaration(n.Target)
		if !ok {
			return false
		}
		switch decl.Kind {
		case frontend.DeclStdlib:
			if mod, exp, ok := stdlib.LookupExport(decl.Module, decl.Name); ok {
				if exp.Kind == stdlib.ExportConstant {
					return true
				}
				c.report(n.Start, "cap.unsupported-syntax",
					"标准库原生函数 %s.%s 不能直接作为函数值使用，请直接调用或包一层箭头函数", mod.Specifier, exp.Name)
				return true
			}
		case frontend.DeclClass:
			c.report(n.Start, "cap.unsupported-syntax", "类 %q 不能作为一等值传递，请通过 new 或静态成员使用", n.Name)
			return true
		case frontend.DeclEnum:
			c.report(n.Start, "cap.unsupported-syntax", "枚举 %q 不能作为运行时对象值使用，请通过成员访问", n.Name)
			return true
		}
		return true
	}
	if len(n.Children) == 1 && n.Children[0].Kind == "Identifier" && n.Children[0].Target == 0 {
		if modPath, ok := c.namespaces[n.Children[0].Name]; ok {
			if mod, ok := stdlib.Lookup(modPath); ok {
				exp, found := mod.Export(n.Name)
				if !found {
					c.report(n.Start, "cap.unknown-field", "标准库模块 %s 没有导出 %q", mod.Specifier, n.Name)
					return true
				}
				if exp.Kind == stdlib.ExportConstant {
					return true
				}
				c.report(n.Start, "cap.unsupported-syntax",
					"标准库原生函数 %s.%s 不能直接作为函数值使用，请直接调用或包一层箭头函数", mod.Specifier, exp.Name)
				return true
			}
			return true
		}
	}
	if ref, ok := c.crossModuleNamespaceRef(n); ok {
		if mod, exp, isStd := stdlib.LookupExport(ref.TargetModule, ref.TargetName); isStd {
			if exp.Kind == stdlib.ExportConstant {
				return true
			}
			c.report(n.Start, "cap.unsupported-syntax",
				"标准库原生函数 %s.%s 不能直接作为函数值使用，请直接调用或包一层箭头函数", mod.Specifier, exp.Name)
			return true
		}
		return true
	}
	return false
}

// directFunctionCall 核对直接函数调用的参数个数、默认参数与剩余参数形状。
func (c *checker) directFunctionCall(n *frontend.Node, decl *frontend.Declaration, args []frontend.Node) {
	if len(c.facts.TypeParametersOf(decl)) > 0 {
		c.genericCall(n, decl, args)
		return
	}
	if hasSpreadArg(args) {
		c.checkCallableArgs(n, decl, decl.Name, args)
		return
	}
	arity := c.facts.ArityOf(decl)
	if !arity.Allows(len(args)) {
		if arity.Variadic {
			c.report(n.Start, "cap.arg-count", "调用 %q 给了 %d 个实参，函数声明至少需要 %d 个", decl.Name, len(args), arity.Required)
		} else {
			c.report(n.Start, "cap.arg-count", "调用 %q 给了 %d 个实参，函数声明需要 %d 到 %d 个", decl.Name, len(args), arity.Required, arity.Total)
		}
		return
	}
	var restElem *frontend.Type
	restIdx := -1
	if len(decl.Parameters) > 0 {
		if last, ok := c.facts.Declaration(decl.Parameters[len(decl.Parameters)-1]); ok && last.Rest && last.Type != nil {
			resolved := c.facts.ResolveType(last.Type)
			if resolved.Kind == frontend.KindArray && resolved.Element != nil {
				restIdx = len(decl.Parameters) - 1
				restElem = resolved.Element
			}
		}
	}
	for i := range args {
		c.valueNode(&args[i], "调用 "+decl.Name+" 的实参")
		if restIdx >= 0 && i >= restIdx {
			c.checkSameShape(&args[i], restElem, "调用 "+decl.Name+" 的剩余实参")
			continue
		}
		if i < len(decl.Parameters) {
			if param, ok := c.facts.Declaration(decl.Parameters[i]); ok {
				if param.HasDefault {
					if kind, ok := nullishKind(&args[i]); ok && kind == frontend.KindUndefined {
						continue
					}
				}
				c.checkSameShape(&args[i], param.Type, "调用 "+decl.Name+" 的实参")
			}
		}
	}
}

// isSupportedJsonImportAttributes 判断导入/导出属性是否为合法的 ES2025 `with { type: "json" }`。
func isSupportedJsonImportAttributes(n *frontend.Node) bool {
	if n == nil || n.Kind != "ImportAttributes" || n.Op != "with" || len(n.Children) == 0 {
		return false
	}
	for i := range n.Children {
		attr := &n.Children[i]
		if attr.Kind != "ImportAttribute" || attr.Name != "type" || attr.Op != "json" {
			return false
		}
	}
	return true
}
