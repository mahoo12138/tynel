package capability

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// indexClasses 预先建立类与其成员的索引，供能力检查快速查询构造器、方法与静态字段。
func (c *checker) indexClasses() {
	c.classesByID = make(map[int]*frontend.Declaration)
	c.classByName = make(map[string][]*frontend.Declaration)
	c.classMembers = make(map[int][]*frontend.Declaration)
	for i := range c.facts.Declarations {
		d := &c.facts.Declarations[i]
		switch d.Kind {
		case frontend.DeclClass:
			c.classesByID[d.ID] = d
			c.classByName[d.Name] = append(c.classByName[d.Name], d)
		case frontend.DeclConstructor, frontend.DeclMethod, frontend.DeclField, frontend.DeclStaticField:
			if d.Owner != 0 {
				c.classMembers[d.Owner] = append(c.classMembers[d.Owner], d)
			}
		}
	}
}

func (c *checker) findClassConstructor(classID int) *frontend.Declaration {
	for _, m := range c.classMembers[classID] {
		if m.Kind == frontend.DeclConstructor {
			return m
		}
	}
	return nil
}

func (c *checker) findClassMethod(classID int, name string, isStatic bool) *frontend.Declaration {
	for _, m := range c.classMembers[classID] {
		if m.Kind == frontend.DeclMethod && m.Static == isStatic && m.Name == name {
			return m
		}
	}
	return nil
}

func (c *checker) findClassStaticField(classID int, name string) *frontend.Declaration {
	for _, m := range c.classMembers[classID] {
		if m.Kind == frontend.DeclStaticField && m.Name == name {
			return m
		}
	}
	return nil
}

func (c *checker) findInstanceMethodByType(baseType *frontend.Type, name string) *frontend.Declaration {
	if baseType == nil {
		return nil
	}
	resolved := c.facts.ResolveType(baseType)
	if resolved.Kind != frontend.KindObject || resolved.Name == "" {
		return nil
	}
	for _, cls := range c.classByName[resolved.Name] {
		if m := c.findClassMethod(cls.ID, name, false); m != nil {
			return m
		}
	}
	return nil
}

// checkClassDecl 核对类声明本身是否落在 S7.3 子集内：拒绝 extends、泛型类、
// abstract、访问器、私有字段 #x、计算属性名与 static block 等未开放特性。
func (c *checker) checkClassDecl(d *frontend.Declaration) {
	if d.Body != nil {
		for i := range d.Body.Children {
			ch := &d.Body.Children[i]
			switch {
			case ch.Kind == "HeritageClause" && ch.Op == "extends":
				c.report(ch.Start, "cap.unsupported-syntax", "类继承 extends 不在当前子集内（留待 S7.4）")
			case ch.Kind == "AbstractKeyword":
				c.report(ch.Start, "cap.unsupported-syntax", "抽象类 abstract 不在当前子集内")
			case ch.Kind == "TypeParameter":
				c.report(ch.Start, "cap.unsupported-syntax", "泛型类或泛型方法不在当前子集内")
			case ch.Kind == "GetAccessor", ch.Kind == "SetAccessor":
				c.report(ch.Start, "cap.unsupported-syntax", "类访问器 get/set 不在当前子集内")
			case ch.Kind == "PrivateIdentifier":
				c.report(ch.Start, "cap.unsupported-syntax", "ES 私有字段 #private 不在当前子集内，请使用 private 修饰符")
			default:
				c.report(ch.Start, "cap.unsupported-syntax", "类成员 %s 不在当前子集内", ch.Kind)
			}
		}
	}
	if d.Type == nil {
		c.report(d.Start, "cap.bad-type", "类 %q 缺少实例类型摘要", d.Name)
		return
	}
	resolved := c.facts.ResolveType(d.Type)
	if resolved.Kind != frontend.KindObject {
		c.report(d.Start, "cap.bad-type", "类 %q 的实例类型是 %s，需要对象形状", d.Name, describeType(resolved))
		return
	}
	if reason := c.objectProblem(d.Type, 0); reason != "" {
		c.report(d.Start, "cap.bad-type", "类 %q 的%s", d.Name, reason)
	}
}

// classNewExpression 检查用户类的 new Foo(...) 调用。
func (c *checker) classNewExpression(n *frontend.Node) {
	callee := &n.Children[0]
	args := n.Children[1:]
	if !c.checkNoSpreadArgs(args) {
		return
	}

	// 本地类构造调用
	if callee.Kind == "Identifier" && callee.Target != 0 {
		if cls, ok := c.classesByID[callee.Target]; ok {
			ctor := c.findClassConstructor(cls.ID)
			if ctor == nil {
				if len(args) != 0 {
					c.report(n.Start, "cap.arg-count", "new %s 不需要参数，收到 %d 个", cls.Name, len(args))
				}
				return
			}
			c.checkCallableArgs(n, ctor, cls.Name, args)
			return
		}
	}
	// 跨模块导入类或命名空间导入类（单文件能力检查阶段）
	if callee.Kind == "Identifier" && callee.Target == 0 && c.crossModuleUse(callee, callee.Name) {
		for i := range args {
			c.valueNode(&args[i], "new "+callee.Name+" 的实参")
		}
		return
	}
	if callee.Kind == "PropertyAccessExpression" && len(callee.Children) == 1 &&
		callee.Children[0].Kind == "Identifier" && c.namespaces[callee.Children[0].Name] != "" {
		for i := range args {
			c.valueNode(&args[i], "new "+callee.Name+" 的实参")
		}
		return
	}

	c.report(n.Start, "cap.unsupported-syntax", "new 表达式只支持内置 Error 构造器与受支持的类声明")
}

// checkCallableArgs 按声明参数表（含可选、默认与剩余参数）核对构造器或方法调用的实参。
func (c *checker) checkCallableArgs(n *frontend.Node, decl *frontend.Declaration, label string, args []frontend.Node) {
	arity := c.facts.ArityOf(decl)
	if !arity.Allows(len(args)) {
		if arity.Variadic {
			c.report(n.Start, "cap.arg-count", "调用 %q 给了 %d 个实参，至少需要 %d 个", label, len(args), arity.Required)
		} else {
			c.report(n.Start, "cap.arg-count", "调用 %q 给了 %d 个实参，需要 %d 到 %d 个", label, len(args), arity.Required, arity.Total)
		}
		return
	}
	restIdx := -1
	var restElem *frontend.Type
	for i, pid := range decl.Parameters {
		p, ok := c.facts.Declaration(pid)
		if !ok {
			continue
		}
		if p.Rest {
			restIdx = i
			if p.Type != nil {
				if rt := c.facts.ResolveType(p.Type); rt.Kind == frontend.KindArray {
					restElem = rt.Element
				}
			}
			break
		}
	}
	for i := range args {
		if restIdx >= 0 && i >= restIdx {
			c.typedValue(&args[i], restElem, "调用 "+label+" 的剩余实参")
			continue
		}
		p, ok := c.facts.Declaration(decl.Parameters[i])
		if !ok || p.Type == nil {
			c.valueNode(&args[i], "调用 "+label+" 的实参")
			continue
		}
		if p.HasDefault {
			if kind, ok := nullishKind(&args[i]); ok && kind == frontend.KindUndefined {
				continue
			}
		}
		c.typedValue(&args[i], p.Type, "调用 "+label+" 的实参")
	}
}

// isClassRef 判断一个表达式节点是否指向类本身（本地类标识符、静态方法中的 this、
// 跨模块导入类或命名空间导入类）。
func (c *checker) isClassRef(n *frontend.Node) (classID int, isCrossModule bool, ok bool) {
	if n == nil {
		return 0, false, false
	}
	if n.Kind == "ThisKeyword" && c.currentClass != 0 && c.inStaticMethod {
		return c.currentClass, false, true
	}
	if n.Kind == "Identifier" {
		if n.Target != 0 {
			if _, exists := c.classesByID[n.Target]; exists {
				return n.Target, false, true
			}
		} else if c.crossModuleUse(n, n.Name) {
			// 跨模块导入的类在单文件阶段 Target==0，其类型不是函数/标量而是构造函数对象
			if n.Type != nil && c.facts.ResolveType(n.Type).Kind == frontend.KindObject {
				return 0, true, true
			}
		}
	}
	if n.Kind == "PropertyAccessExpression" && len(n.Children) == 1 &&
		n.Children[0].Kind == "Identifier" && c.namespaces[n.Children[0].Name] != "" {
		if n.Type != nil && c.facts.ResolveType(n.Type).Kind == frontend.KindObject {
			return 0, true, true
		}
	}
	return 0, false, false
}

// classMethodCall 检查静态方法调用（Foo.m / this.m）与实例方法调用（obj.m / this.m）。
// 返回 true 表示已处理（含已报错），false 表示交回调用方处理（例如 console.log）。
func (c *checker) classMethodCall(n, callee *frontend.Node, args []frontend.Node) bool {
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || len(callee.Children) != 1 || callee.Name == "" {
		return false
	}
	base := &callee.Children[0]

	// 0. 内置 console.log 交回 consoleCall 处理，避免误匹配成跨模块类实例方法。
	if callee.Name == "log" && base.Kind == "Identifier" && base.Name == "console" && c.builtinConsole(base) {
		return false
	}

	// 1. 静态方法调用：Foo.sm(...) 或静态方法里的 this.sm(...)
	if classID, isCross, ok := c.isClassRef(base); ok {
		if !c.checkNoSpreadArgs(args) {
			return true
		}
		if !isCross {
			if m := c.findClassMethod(classID, callee.Name, true); m != nil {
				c.checkCallableArgs(n, m, callee.Name, args)
				return true
			}
			// 可能是静态函数字段 Foo.cb(...)
			if sf := c.findClassStaticField(classID, callee.Name); sf != nil && sf.Type != nil && c.facts.ResolveType(sf.Type).Kind == frontend.KindFunction {
				c.indirectCall(n, callee, args)
				return true
			}
			c.report(n.Start, "cap.unknown-callee", "类没有静态方法 %q", callee.Name)
			return true
		}
		for i := range args {
			c.valueNode(&args[i], "调用 "+callee.Name+" 的实参")
		}
		return true
	}

	// 2. 实例方法调用：this.m(...) 或 obj.m(...)
	if base.Type == nil {
		return false
	}
	baseType := c.facts.ResolveType(base.Type)
	if baseType.Kind != frontend.KindObject {
		return false
	}
	// 如果同名属性存在于对象数据字段中（如函数字段 obj.cb），走间接调用
	if prop := propertyNamed(baseType, callee.Name); prop != nil {
		if c.facts.ResolveType(&prop.Type).Kind == frontend.KindFunction {
			c.indirectCall(n, callee, args)
			return true
		}
		return false
	}
	// 查找本地类的实例方法
	if base.Kind == "ThisKeyword" && c.currentClass != 0 && !c.inStaticMethod {
		if m := c.findClassMethod(c.currentClass, callee.Name, false); m != nil {
			if !c.checkNoSpreadArgs(args) {
				return true
			}
			c.checkCallableArgs(n, m, callee.Name, args)
			return true
		}
	}
	if m := c.findInstanceMethodByType(baseType, callee.Name); m != nil {
		if !c.checkNoSpreadArgs(args) {
			return true
		}
		c.valueNode(base, "方法调用的接收者")
		c.checkCallableArgs(n, m, callee.Name, args)
		return true
	}
	// 跨模块导入类实例的方法调用（单文件阶段本地无 DeclClass，但 callee.Type 为函数类型且不在数据字段中；
	// 排除来自 bundled 声明库的内置全局对象如 Math/console，避免吞掉 cap.unknown-callee）
	if baseType.Name != "" && callee.Type != nil && c.facts.ResolveType(callee.Type).Kind == frontend.KindFunction && !c.isBundledGlobal(base) {
		if !c.checkNoSpreadArgs(args) {
			return true
		}
		c.valueNode(base, "方法调用的接收者")
		for i := range args {
			c.valueNode(&args[i], "调用 "+callee.Name+" 的实参")
		}
		return true
	}
	return false
}

func (c *checker) isBundledGlobal(base *frontend.Node) bool {
	if base == nil || base.Kind != "Identifier" || base.Target != 0 {
		return false
	}
	for _, ref := range c.facts.References {
		if ref.Start == base.Start && ref.Name == base.Name {
			return len(ref.TargetModule) >= 8 && ref.TargetModule[:8] == "bundled:"
		}
	}
	return false
}

// classPropertyRead 检查类静态字段读取或拦截未绑定方法引用（cap.unbound-method）。
// 返回 true 表示已处理。
func (c *checker) classPropertyRead(n *frontend.Node) bool {
	if n.Name == "" || len(n.Children) != 1 {
		return false
	}
	base := &n.Children[0]

	// 1. 类引用上的静态字段/方法访问
	if classID, isCross, ok := c.isClassRef(base); ok {
		if !isCross {
			if sf := c.findClassStaticField(classID, n.Name); sf != nil {
				return true
			}
			if m := c.findClassMethod(classID, n.Name, true); m != nil {
				c.report(n.Start, "cap.unbound-method", "静态方法 %q 不能作为裸函数值传递，请直接调用或用箭头函数包装", n.Name)
				return true
			}
			c.report(n.Start, "cap.unknown-field", "类没有静态字段 %q", n.Name)
			return true
		}
		if n.Type != nil && c.facts.ResolveType(n.Type).Kind == frontend.KindFunction {
			c.report(n.Start, "cap.unbound-method", "方法 %q 不能作为裸函数值传递，请直接调用或用箭头函数包装", n.Name)
			return true
		}
		if n.Type != nil {
			if reason := c.valueProblem(n.Type, 0); reason != "" {
				c.report(n.Start, "cap.bad-type", "静态字段 %q 的%s", n.Name, reason)
			}
		}
		return true
	}

	// 2. 实例对象上读取非字段的方法名 → 未绑定 this 逃逸守卫
	if base.Type != nil {
		baseType := c.facts.ResolveType(base.Type)
		if baseType.Kind == frontend.KindObject && propertyNamed(baseType, n.Name) == nil {
			isMethod := false
			if base.Kind == "ThisKeyword" && c.currentClass != 0 && !c.inStaticMethod {
				if c.findClassMethod(c.currentClass, n.Name, false) != nil {
					isMethod = true
				}
			}
			if !isMethod && c.findInstanceMethodByType(baseType, n.Name) != nil {
				isMethod = true
			}
			if !isMethod && baseType.Name != "" && n.Type != nil && c.facts.ResolveType(n.Type).Kind == frontend.KindFunction {
				isMethod = true
			}
			if isMethod {
				c.report(n.Start, "cap.unbound-method", "实例方法 %q 不能脱离接收者作为函数值传递，请改用箭头函数包装 () => obj.%s(...)", n.Name, n.Name)
				return true
			}
		}
	}
	return false
}

// classStaticFieldWriteTarget 检查静态字段写入目标（Foo.x = v 或静态方法内 this.x = v）。
// 返回 (字段类型, 已命中且合法, 是否已处理)。
func (c *checker) classStaticFieldWriteTarget(target *frontend.Node) (*frontend.Type, bool, bool) {
	if target.Kind != "PropertyAccessExpression" || target.Op == "?." || target.Name == "" || len(target.Children) != 1 {
		return nil, false, false
	}
	base := &target.Children[0]
	classID, isCross, ok := c.isClassRef(base)
	if !ok {
		return nil, false, false
	}
	if !isCross {
		sf := c.findClassStaticField(classID, target.Name)
		if sf == nil {
			c.report(target.Start, "cap.unknown-field", "类没有静态字段 %q", target.Name)
			return nil, false, true
		}
		if !sf.Mutable {
			c.report(target.Start, "cap.assign-immutable", "只读静态字段 %q 不能被写入", target.Name)
			return nil, false, true
		}
		return sf.Type, true, true
	}
	if target.Type == nil {
		c.report(target.Start, "cap.bad-type", "静态字段 %q 缺少类型摘要", target.Name)
		return nil, false, true
	}
	return target.Type, true, true
}
