package capability

import (
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

// indexClasses 预先建立类与其成员的索引，供能力检查快速查询构造器、方法、静态字段与继承关系。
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
			if d.Type != nil {
				if resolved := c.facts.ResolveType(d.Type); resolved.Name != "" && resolved.Name != d.Name {
					c.classByName[resolved.Name] = append(c.classByName[resolved.Name], d)
				}
			}
		case frontend.DeclConstructor, frontend.DeclMethod, frontend.DeclField, frontend.DeclStaticField, frontend.DeclStaticBlock:
			if d.Owner != 0 {
				c.classMembers[d.Owner] = append(c.classMembers[d.Owner], d)
			}
		}
	}
}

func (c *checker) isBuiltinErrorBase(cls *frontend.Declaration) bool {
	if cls == nil || cls.BaseClass != 0 || cls.BaseName == "" {
		return false
	}
	if !isBuiltinErrorCtorName(cls.BaseName) {
		return false
	}
	return cls.BaseModule == "" || strings.HasPrefix(cls.BaseModule, "bundled:")
}

func (c *checker) isErrorSubclass(classID int) bool {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		cls := c.classesByID[cur]
		if cls == nil {
			return false
		}
		if c.isBuiltinErrorBase(cls) {
			return true
		}
		cur = cls.BaseClass
	}
	return false
}

func (c *checker) isErrorSubclassType(t *frontend.Type) bool {
	if t == nil {
		return false
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindObject || resolved.Name == "" {
		return false
	}
	crossBase := false
	if classes := c.classByName[resolved.Name]; len(classes) > 0 {
		for _, cls := range classes {
			if c.isErrorSubclass(cls.ID) {
				return true
			}
			cur := cls
			visited := make(map[int]bool)
			for cur != nil && !visited[cur.ID] {
				visited[cur.ID] = true
				if cur.BaseClass == 0 && cur.BaseModule != "" && !strings.HasPrefix(cur.BaseModule, "bundled:") {
					crossBase = true
					break
				}
				if cur.BaseClass == 0 {
					break
				}
				cur = c.classesByID[cur.BaseClass]
			}
		}
		if !crossBase {
			return false
		}
	}
	// 单文件跨模块检查阶段：导入的 Error 子类在本文件没有 DeclClass，
	// 但其对象属性必定包含 name: string 与 message: string。
	hasName := false
	hasMsg := false
	for i := range resolved.Properties {
		p := &resolved.Properties[i]
		if p.Name == "name" && c.facts.ResolveType(&p.Type).Kind == frontend.KindString {
			hasName = true
		}
		if p.Name == "message" && c.facts.ResolveType(&p.Type).Kind == frontend.KindString {
			hasMsg = true
		}
	}
	return hasName && hasMsg
}

func (c *checker) classIsSubclassOf(subID, baseID int) bool {
	if subID == 0 || baseID == 0 {
		return false
	}
	visited := make(map[int]bool)
	cur := subID
	for cur != 0 && !visited[cur] {
		if cur == baseID {
			return true
		}
		visited[cur] = true
		cls := c.classesByID[cur]
		if cls == nil {
			return false
		}
		cur = cls.BaseClass
	}
	return false
}

// isTypeSubclassOf 判断 got 是否为 want 的类子类（含用户类单继承链与自定义 Error 子类）。
func (c *checker) isTypeSubclassOf(got, want *frontend.Type) bool {
	if got == nil || want == nil {
		return false
	}
	g := c.facts.ResolveType(got)
	w := c.facts.ResolveType(want)
	if g.Kind == frontend.KindObject && w.Kind == frontend.KindError {
		return c.isErrorSubclassType(g)
	}
	if g.Kind != frontend.KindObject || w.Kind != frontend.KindObject {
		return false
	}
	if g.Name == "" || w.Name == "" {
		return false
	}
	subClasses := c.classByName[g.Name]
	baseClasses := c.classByName[w.Name]
	for _, sc := range subClasses {
		for _, bc := range baseClasses {
			if c.classIsSubclassOf(sc.ID, bc.ID) {
				return true
			}
		}
		// 跨模块单文件阶段：子类在本文件，父类在外部模块。
		if sc.BaseClass == 0 && sc.BaseModule != "" && !strings.HasPrefix(sc.BaseModule, "bundled:") && sc.BaseName == w.Name {
			return true
		}
	}
	// 跨模块单文件阶段：父类或子类来自外部模块，tsgo 已通过类型检查，且 g 包含 w 的全部字段。
	if (len(subClasses) == 0 || len(baseClasses) == 0) && c.objectHasAllProps(g, w) {
		return true
	}
	return false
}

func (c *checker) objectHasAllProps(sub, base *frontend.Type) bool {
	for i := range base.Properties {
		bp := &base.Properties[i]
		sp := propertyNamed(sub, bp.Name)
		if sp == nil {
			return false
		}
		if !c.facts.SameType(&sp.Type, &bp.Type) {
			return false
		}
	}
	return true
}

func (c *checker) findClassConstructor(classID int) *frontend.Declaration {
	for _, m := range c.classMembers[classID] {
		if m.Kind == frontend.DeclConstructor {
			return m
		}
	}
	return nil
}

func (c *checker) findClassConstructorChain(classID int) *frontend.Declaration {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		if ctor := c.findClassConstructor(cur); ctor != nil {
			return ctor
		}
		cls := c.classesByID[cur]
		if cls == nil {
			return nil
		}
		cur = cls.BaseClass
	}
	return nil
}

func (c *checker) findClassMethod(classID int, name string, isStatic bool) *frontend.Declaration {
	for _, m := range c.classMembers[classID] {
		if m.Kind == frontend.DeclMethod && m.Accessor == "" && m.Static == isStatic && m.Name == name {
			return m
		}
	}
	return nil
}

func (c *checker) findClassMethodChain(classID int, name string, isStatic bool) *frontend.Declaration {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		if m := c.findClassMethod(cur, name, isStatic); m != nil {
			return m
		}
		cls := c.classesByID[cur]
		if cls == nil {
			return nil
		}
		cur = cls.BaseClass
	}
	return nil
}

func (c *checker) findClassAccessor(classID int, name, accessor string, isStatic bool) *frontend.Declaration {
	for _, m := range c.classMembers[classID] {
		if m.Kind == frontend.DeclMethod && m.Accessor == accessor && m.Static == isStatic && m.Name == name {
			return m
		}
	}
	return nil
}

func (c *checker) findClassAccessorChain(classID int, name, accessor string, isStatic bool) *frontend.Declaration {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		if m := c.findClassAccessor(cur, name, accessor, isStatic); m != nil {
			return m
		}
		cls := c.classesByID[cur]
		if cls == nil {
			return nil
		}
		cur = cls.BaseClass
	}
	return nil
}

func (c *checker) findInstanceAccessorByType(baseType *frontend.Type, name, accessor string) *frontend.Declaration {
	if baseType == nil {
		return nil
	}
	resolved := c.facts.ResolveType(baseType)
	if resolved.Kind != frontend.KindObject || resolved.Name == "" {
		return nil
	}
	for _, cls := range c.classByName[resolved.Name] {
		if m := c.findClassAccessorChain(cls.ID, name, accessor, false); m != nil {
			return m
		}
	}
	return nil
}

func substituteCapType(t frontend.Type, subst map[string]frontend.Type) frontend.Type {
	if len(subst) == 0 {
		return t
	}
	switch t.Kind {
	case frontend.KindTypeParameter:
		if rep, ok := subst[t.Name]; ok {
			return rep
		}
		return t
	case frontend.KindArray, frontend.KindList, frontend.KindSet, frontend.KindPromise, frontend.KindGenerator:
		if t.Element != nil {
			cp := t
			el := substituteCapType(*t.Element, subst)
			cp.Element = &el
			return cp
		}
	case frontend.KindMap:
		cp := t
		if t.Key != nil {
			k := substituteCapType(*t.Key, subst)
			cp.Key = &k
		}
		if t.Element != nil {
			el := substituteCapType(*t.Element, subst)
			cp.Element = &el
		}
		return cp
	case frontend.KindObject:
		if len(t.TypeArgs) > 0 {
			cp := t
			cp.TypeArgs = make([]frontend.Type, len(t.TypeArgs))
			for i := range t.TypeArgs {
				cp.TypeArgs[i] = substituteCapType(t.TypeArgs[i], subst)
			}
			return cp
		}
	}
	return t
}

func (c *checker) ancestorClassSubst(startCls *frontend.Declaration, targetClassID int, initialSubst map[string]frontend.Type) map[string]frontend.Type {
	cur := startCls
	curSubst := initialSubst
	visited := make(map[int]bool)
	for cur != nil && !visited[cur.ID] {
		visited[cur.ID] = true
		if cur.ID == targetClassID {
			return curSubst
		}
		if cur.BaseClass == 0 {
			break
		}
		parent := c.classesByID[cur.BaseClass]
		if parent == nil {
			break
		}
		var nextSubst map[string]frontend.Type
		if len(parent.TypeParams) > 0 && len(cur.BaseTypeArgs) == len(parent.TypeParams) {
			nextSubst = make(map[string]frontend.Type, len(parent.TypeParams))
			for i, tp := range parent.TypeParams {
				nextSubst[tp] = substituteCapType(cur.BaseTypeArgs[i], curSubst)
			}
		}
		cur = parent
		curSubst = nextSubst
	}
	return curSubst
}

func (c *checker) findClassStaticField(classID int, name string) *frontend.Declaration {
	for _, m := range c.classMembers[classID] {
		if m.Kind == frontend.DeclStaticField && m.Name == name {
			return m
		}
	}
	return nil
}

func (c *checker) findClassStaticFieldChain(classID int, name string) *frontend.Declaration {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		if sf := c.findClassStaticField(cur, name); sf != nil {
			return sf
		}
		cls := c.classesByID[cur]
		if cls == nil {
			return nil
		}
		cur = cls.BaseClass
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
		if m := c.findClassMethodChain(cls.ID, name, false); m != nil {
			return m
		}
	}
	return nil
}

// checkClassDecl 核对类声明本身是否落在 S7.4 子集内：开放单继承 extends、abstract，
// 仍拒绝多继承、泛型类/泛型基类、非标识符基类表达式、访问器、私有字段 #x、计算属性名等未开放特性。
func (c *checker) checkClassDecl(d *frontend.Declaration) {
	if d.Body != nil {
		for i := range d.Body.Children {
			ch := &d.Body.Children[i]
			switch {
			case ch.Kind == "HeritageClause" && ch.Op == "extends-multi":
				c.report(ch.Start, "cap.unsupported-syntax", "多继承不在当前子集内，只支持单继承 extends")
			case ch.Kind == "HeritageClause" && ch.Op == "extends-generic":
				c.report(ch.Start, "cap.unsupported-syntax", "继承泛型基类不在当前子集内")
			case ch.Kind == "HeritageClause" && ch.Op == "extends-expr":
				c.report(ch.Start, "cap.unsupported-syntax", "extends 基类必须是具名类标识符，不支持动态表达式或 mixin")
			case ch.Kind == "HeritageClause":
				c.report(ch.Start, "cap.unsupported-syntax", "不受支持的 extends 继承形式")
			case ch.Kind == "TypeParameter":
				c.report(ch.Start, "cap.unsupported-syntax", "泛型类或泛型方法不在当前子集内")
			case ch.Kind == "GetAccessor", ch.Kind == "SetAccessor":
				c.report(ch.Start, "cap.unsupported-syntax", "类访问器 get/set 不在当前子集内")
			case ch.Kind == "PrivateIdentifier":
				c.report(ch.Start, "cap.unsupported-syntax", "ES 私有字段 #private 不在当前子集内，请使用 private 修饰符")
			case ch.Kind == "Decorator":
				c.report(ch.Start, "cap.unsupported-syntax", "装饰器（Decorators）不在当前子集内；Stage 3 与 legacy 装饰器需等待初始化顺序与 AOT 元数据 RFC 后再评估")
			default:
				c.report(ch.Start, "cap.unsupported-syntax", "类成员 %s 不在当前子集内", ch.Kind)
			}
		}
	}
	// 检查 extends 基类合法性
	if d.BaseClass != 0 {
		// 检查继承环
		visited := map[int]bool{d.ID: true}
		cur := d.BaseClass
		for cur != 0 {
			if visited[cur] {
				c.report(d.Start, "cap.unsupported-syntax", "类 %q 存在循环继承", d.Name)
				break
			}
			visited[cur] = true
			parent := c.classesByID[cur]
			if parent == nil {
				break
			}
			cur = parent.BaseClass
		}
	} else if d.BaseName != "" {
		if !c.isBuiltinErrorBase(d) && (d.BaseModule == "" || strings.HasPrefix(d.BaseModule, "bundled:")) {
			c.report(d.Start, "cap.unsupported-syntax", "类 %q 不能继承内置或未导入的基类 %q；内置基类仅支持 Error 及其标准子类", d.Name, d.BaseName)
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

	// 本地类构造调用（含命名空间内类 new Foo.Bar(...)）
	if (callee.Kind == "Identifier" || callee.Kind == "PropertyAccessExpression") && callee.Target != 0 {
		if cls, ok := c.classesByID[callee.Target]; ok {
			if cls.Abstract {
				c.report(n.Start, "cap.abstract-instantiation", "不能直接实例化抽象类 %q", cls.Name)
				return
			}
			ctor := c.findClassConstructorChain(cls.ID)
			if ctor == nil {
				if c.isErrorSubclass(cls.ID) {
					if !c.checkNoSpreadArgs(args) {
						return
					}
					if len(args) > 1 {
						c.report(n.Start, "cap.arg-count", "new %s 最多接受 1 个参数，收到 %d 个", cls.Name, len(args))
						return
					}
					if len(args) == 1 {
						c.typedOperand(&args[0], frontend.KindString, "new "+cls.Name+" 的消息参数")
					}
					return
				}
				// 跨模块父类可能带构造器参数
				if cls.BaseClass == 0 && cls.BaseModule != "" && !strings.HasPrefix(cls.BaseModule, "bundled:") {
					c.checkCrossModuleArgsWithSpread(args, "new "+cls.Name)
					return
				}
				if len(args) != 0 {
					c.report(n.Start, "cap.arg-count", "new %s 不需要参数，收到 %d 个", cls.Name, len(args))
				}
				return
			}
			subst := c.classTypeSubst(cls, n.Type, ctor, args)
			c.checkCallableArgsSubst(n, ctor, cls.Name, args, subst)
			return
		}
	}
	// 跨模块导入类或命名空间导入类（单文件能力检查阶段）
	if callee.Kind == "Identifier" && callee.Target == 0 && c.crossModuleUse(callee, callee.Name) {
		c.checkCrossModuleArgsWithSpread(args, "new "+callee.Name)
		return
	}
	if callee.Kind == "PropertyAccessExpression" && len(callee.Children) == 1 &&
		callee.Children[0].Kind == "Identifier" && c.namespaces[callee.Children[0].Name] != "" {
		c.checkCrossModuleArgsWithSpread(args, "new "+callee.Name)
		return
	}
	if c.isCrossModuleNamespaceRef(callee) {
		c.checkCrossModuleArgsWithSpread(args, "new "+callee.Name)
		return
	}

	// Stage 23: 动态构造器值（变量、参数、工厂返回值或带 ConstructSignatures 的构造接口）
	if callee.Type != nil {
		ct := c.facts.ResolveType(callee.Type)
		if ct.Kind == frontend.KindConstructor || (ct.Kind == frontend.KindObject && len(ct.ConstructSignatures) > 0) {
			c.valueNode(callee, "new 构造器")
			for i := range args {
				c.valueNode(&args[i], "动态构造器实参")
			}
			return
		}
	}
	c.report(n.Start, "cap.unsupported-syntax", "new 表达式只支持内置 Error 构造器、类声明或构造器类型值")
}

// constructorProblem 检查构造器类型（含多构造签名与静态属性约束）。
func (c *checker) constructorProblem(t *frontend.Type, _ int) string {
	return c.checkConstructor(t, newTypeCheckState())
}

func (c *checker) checkConstructor(t *frontend.Type, st *typeCheckState) string {
	if t == nil {
		return "缺少类型摘要"
	}
	if t.Kind == frontend.KindRef {
		return c.checkRef(t, st, frontend.KindConstructor)
	}
	resolved := c.facts.ResolveType(t)
	if resolved.Kind != frontend.KindConstructor {
		return "不是构造器类型"
	}
	st.guardedDepth++
	defer func() { st.guardedDepth-- }()
	for si := range resolved.ConstructSignatures {
		sig := &resolved.ConstructSignatures[si]
		for pi := range sig.Params {
			st.depth++
			reason := c.checkValue(&sig.Params[pi].Type, st)
			st.depth--
			if reason != "" {
				return reason
			}
		}
		if sig.Result != nil {
			st.depth++
			reason := c.checkValue(sig.Result, st)
			st.depth--
			if reason != "" {
				return reason
			}
		}
	}
	for pi := range resolved.Properties {
		st.depth++
		reason := c.checkValue(&resolved.Properties[pi].Type, st)
		st.depth--
		if reason != "" {
			return reason
		}
	}
	return ""
}

// classExpression 检查 Stage 23 类表达式节点。
func (c *checker) classExpression(n *frontend.Node) {
	if n.Decl != 0 {
		if cls, ok := c.classesByID[n.Decl]; ok {
			c.checkClassDecl(cls)
			return
		}
	}
	if n.Type != nil {
		if reason := c.valueProblem(n.Type, 0); reason != "" {
			c.report(n.Start, "cap.bad-type", "类表达式的%s", reason)
		}
	}
}

// superCall 检查派生类构造器中的 super(...) 调用。
func (c *checker) superCall(n *frontend.Node, args []frontend.Node) {
	if !c.inConstructor || c.currentClass == 0 {
		c.report(n.Start, "cap.unsupported-syntax", "super(...) 只能在派生类的构造器中调用")
		return
	}
	cls := c.classesByID[c.currentClass]
	if cls == nil || (cls.BaseClass == 0 && cls.BaseName == "") {
		c.report(n.Start, "cap.unsupported-syntax", "当前类没有基类，不能调用 super(...)")
		return
	}
	if c.isBuiltinErrorBase(cls) {
		if !c.checkNoSpreadArgs(args) {
			return
		}
		if len(args) > 1 {
			c.report(n.Start, "cap.arg-count", "super(...) 对内置 %s 最多接受 1 个参数，收到 %d 个", cls.BaseName, len(args))
			return
		}
		if len(args) == 1 {
			c.typedOperand(&args[0], frontend.KindString, "super(...) 的消息参数")
		}
		return
	}
	if cls.BaseClass != 0 {
		ctor := c.findClassConstructorChain(cls.BaseClass)
		if ctor == nil {
			if c.isErrorSubclass(cls.BaseClass) {
				if len(args) > 1 {
					c.report(n.Start, "cap.arg-count", "super(...) 最多接受 1 个参数，收到 %d 个", len(args))
					return
				}
				if len(args) == 1 {
					c.typedOperand(&args[0], frontend.KindString, "super(...) 的消息参数")
				}
				return
			}
			// 父类可能继承自跨模块类
			baseCls := c.classesByID[cls.BaseClass]
			if baseCls != nil && baseCls.BaseClass == 0 && baseCls.BaseModule != "" && !strings.HasPrefix(baseCls.BaseModule, "bundled:") {
				for i := range args {
					c.valueNode(&args[i], "super(...) 的实参")
				}
				return
			}
			if len(args) != 0 {
				c.report(n.Start, "cap.arg-count", "基类构造器不需要参数，收到 %d 个", len(args))
			}
			return
		}
		subst := c.ancestorClassSubst(cls, ctor.Owner, nil)
		c.checkCallableArgsSubst(n, ctor, "super", args, subst)
		return
	}
	// 跨模块父类
	for i := range args {
		c.valueNode(&args[i], "super(...) 的实参")
	}
}

// instanceofExpr 检查 x instanceof ClassName / Error。
func (c *checker) instanceofExpr(n *frontend.Node) {
	if len(n.Children) != 2 {
		c.report(n.Start, "cap.unsupported-syntax", "instanceof 表达式需要两个操作数")
		return
	}
	left, right := &n.Children[0], &n.Children[1]
	c.valueNode(left, "instanceof 的左操作数")
	if left.Type != nil {
		if reason := c.valueProblem(left.Type, 0); reason != "" {
			c.report(left.Start, "cap.bad-type", "instanceof 的左操作数%s", reason)
			return
		}
	}
	// 检查右侧必须是受支持的类构造器或内置 Error 构造器
	if right.Kind == "Identifier" {
		if isBuiltinErrorCtorName(right.Name) && c.builtinError(right) {
			return
		}
		if right.Target != 0 {
			if _, ok := c.classesByID[right.Target]; ok {
				return
			}
		}
		if right.Target == 0 && c.crossModuleUse(right, right.Name) {
			return
		}
	}
	if right.Kind == "PropertyAccessExpression" && right.Target != 0 {
		if _, ok := c.classesByID[right.Target]; ok {
			return
		}
	}
	if right.Kind == "PropertyAccessExpression" && len(right.Children) == 1 &&
		right.Children[0].Kind == "Identifier" && c.namespaces[right.Children[0].Name] != "" {
		return
	}
	if c.isCrossModuleNamespaceRef(right) {
		return
	}
	// Stage 23: 允许动态构造器值参与 instanceof
	if right.Type != nil {
		rt := c.facts.ResolveType(right.Type)
		if rt.Kind == frontend.KindConstructor || (rt.Kind == frontend.KindObject && len(rt.ConstructSignatures) > 0) {
			c.valueNode(right, "instanceof 的右操作数")
			return
		}
	}
	c.report(right.Start, "cap.unsupported-syntax", "instanceof 右侧只支持类声明、构造器值或内置 Error 构造器")
}

// checkCallableArgs 按声明参数表（含可选、默认与剩余参数）核对构造器或方法调用的实参。
func (c *checker) checkCallableArgs(n *frontend.Node, decl *frontend.Declaration, label string, args []frontend.Node) {
	if hasSpreadArg(args) {
		paramTypes := make([]*frontend.Type, len(decl.Parameters))
		hasDefault := make([]bool, len(decl.Parameters))
		optional := make([]bool, len(decl.Parameters))
		restIdx := -1
		var restElem *frontend.Type
		for i, pid := range decl.Parameters {
			if p, ok := c.facts.Declaration(pid); ok {
				paramTypes[i] = p.Type
				hasDefault[i] = p.HasDefault
				optional[i] = p.Optional
				if p.Rest {
					restIdx = i
					if p.Type != nil {
						if rt := c.facts.ResolveType(p.Type); rt.Kind == frontend.KindArray {
							restElem = rt.Element
						}
					}
				}
			}
		}
		c.checkCallArgsWithSpread(n, paramTypes, hasDefault, optional, restIdx, restElem, label, args)
		return
	}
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

func (c *checker) classTypeSubst(cls *frontend.Declaration, instType *frontend.Type, callable *frontend.Declaration, args []frontend.Node) map[string]frontend.Type {
	if cls == nil || len(cls.TypeParams) == 0 {
		return nil
	}
	subst := make(map[string]frontend.Type, len(cls.TypeParams))
	if instType != nil {
		r := c.facts.ResolveType(instType)
		if len(r.TypeArgs) == len(cls.TypeParams) {
			for i, tp := range cls.TypeParams {
				subst[tp] = r.TypeArgs[i]
			}
			return subst
		}
	}
	if callable != nil && len(args) == len(callable.Parameters) {
		params := make([]frontend.Type, 0, len(callable.Parameters))
		actuals := make([]frontend.Type, 0, len(args))
		for i, pid := range callable.Parameters {
			p, ok := c.facts.Declaration(pid)
			if !ok || p.Type == nil || args[i].Type == nil {
				return subst
			}
			params = append(params, *p.Type)
			actuals = append(actuals, *args[i].Type)
		}
		if inferred, ok := c.facts.InferTypeParams(params, actuals); ok {
			for k, v := range inferred {
				subst[k] = v
			}
		}
	}
	return subst
}

func (c *checker) methodTypeSubst(cls *frontend.Declaration, baseType *frontend.Type, meth *frontend.Declaration, args []frontend.Node, callRes *frontend.Type) map[string]frontend.Type {
	subst := c.classTypeSubst(cls, baseType, nil, nil)
	if meth == nil || (len(meth.TypeParams) == 0 && len(subst) == 0) {
		return subst
	}
	if subst == nil {
		subst = make(map[string]frontend.Type)
	}
	if len(meth.TypeParams) > 0 {
		params := make([]frontend.Type, 0, len(meth.Parameters))
		okParams := true
		for _, pid := range meth.Parameters {
			p, ok := c.facts.Declaration(pid)
			if !ok || p.Type == nil {
				okParams = false
				break
			}
			params = append(params, *p.Type)
		}
		actuals := make([]frontend.Type, 0, len(args))
		okArgs := okParams
		if okArgs {
			for i := range args {
				at := args[i].Type
				if args[i].Kind == "SpreadElement" && len(args[i].Children) == 1 {
					at = args[i].Children[0].Type
				}
				if at == nil {
					okArgs = false
					break
				}
				actuals = append(actuals, *at)
			}
		}
		if okArgs {
			if inferred, ok := c.facts.InferGenericCallTypeParams(meth, params, args, actuals, callRes); ok {
				for k, v := range inferred {
					subst[k] = v
				}
			}
		}
	}
	return subst
}

func (c *checker) checkCallableArgsSubst(n *frontend.Node, decl *frontend.Declaration, label string, args []frontend.Node, subst map[string]frontend.Type) {
	if len(subst) == 0 {
		c.checkCallableArgs(n, decl, label, args)
		return
	}
	if hasSpreadArg(args) {
		instParams := make([]*frontend.Type, len(decl.Parameters))
		hasDefault := make([]bool, len(decl.Parameters))
		optional := make([]bool, len(decl.Parameters))
		restIdx := -1
		var restElem *frontend.Type
		for i, pid := range decl.Parameters {
			p, ok := c.facts.Declaration(pid)
			if !ok || p.Type == nil {
				c.report(n.Start, "cap.bad-type", "调用 %q 的第 %d 个参数缺少类型摘要", label, i+1)
				return
			}
			inst, err := frontend.SubstituteType(p.Type, subst)
			if err != nil {
				c.report(n.Start, "cap.bad-type", "调用 %q 的第 %d 个参数实例化失败：%v", label, i+1, err)
				return
			}
			instParams[i] = inst
			hasDefault[i] = p.HasDefault
			optional[i] = p.Optional
			if p.Rest {
				restIdx = i
				if r := c.facts.ResolveType(inst); r != nil && r.Kind == frontend.KindArray {
					restElem = r.Element
				}
			}
		}
		c.checkCallArgsWithSpread(n, instParams, hasDefault, optional, restIdx, restElem, label, args)
		return
	}
	arity := c.facts.ArityOf(decl)
	if !arity.Allows(len(args)) {
		c.report(n.Start, "cap.arg-count", "调用 %q 给了 %d 个实参，需要 %d 到 %d 个", label, len(args), arity.Required, arity.Total)
		return
	}
	restIdx := -1
	var restElem *frontend.Type
	if len(decl.Parameters) > 0 {
		if last, ok := c.facts.Declaration(decl.Parameters[len(decl.Parameters)-1]); ok && last.Rest && last.Type != nil {
			restIdx = len(decl.Parameters) - 1
			if inst, err := frontend.SubstituteType(last.Type, subst); err == nil {
				if r := c.facts.ResolveType(inst); r != nil && r.Kind == frontend.KindArray {
					restElem = r.Element
				}
			}
		}
	}
	for i := range args {
		if restIdx >= 0 && i >= restIdx {
			if args[i].Kind == "ObjectLiteralExpression" || args[i].Kind == "ArrayLiteralExpression" {
				c.node(&args[i])
				continue
			}
			if restElem != nil {
				c.typedValue(&args[i], restElem, "调用 "+label+" 的剩余实参")
			} else {
				c.valueNode(&args[i], "调用 "+label+" 的剩余实参")
			}
			continue
		}
		if i >= len(decl.Parameters) {
			c.valueNode(&args[i], "调用 "+label+" 的实参")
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
		if args[i].Kind == "ObjectLiteralExpression" || args[i].Kind == "ArrayLiteralExpression" {
			c.node(&args[i])
			continue
		}
		if args[i].Type == nil || !c.assignableToSubst(args[i].Type, p.Type, subst) {
			c.report(args[i].Start, "cap.bad-type", "调用 %s 的实参是 %s，需要 %s", label, describeType(args[i].Type), describeType(p.Type))
			return
		}
		c.node(&args[i])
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
			if n.Type != nil && c.facts.ResolveType(n.Type).Kind == frontend.KindObject {
				return 0, true, true
			}
		}
	}
	if n.Kind == "PropertyAccessExpression" && n.Target != 0 {
		if _, exists := c.classesByID[n.Target]; exists {
			return n.Target, false, true
		}
	}
	if n.Kind == "PropertyAccessExpression" && len(n.Children) == 1 &&
		n.Children[0].Kind == "Identifier" && c.namespaces[n.Children[0].Name] != "" {
		if n.Type != nil && c.facts.ResolveType(n.Type).Kind == frontend.KindObject {
			return 0, true, true
		}
	}
	if c.isCrossModuleNamespaceRef(n) {
		if n.Type != nil && c.facts.ResolveType(n.Type).Kind == frontend.KindObject {
			return 0, true, true
		}
	}
	return 0, false, false
}

// classMethodCall 检查 super.m(...)、静态方法调用（Foo.m / this.m）与实例方法调用（obj.m / this.m）。
// 返回 true 表示已处理（含已报错），false 表示交回调用方处理（例如 console.log）。
func (c *checker) classMethodCall(n, callee *frontend.Node, args []frontend.Node) bool {
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || len(callee.Children) != 1 || callee.Name == "" {
		return false
	}
	base := &callee.Children[0]

	// 0. super.method(...) 调用
	if base.Kind == "SuperKeyword" {
		if c.currentClass == 0 || c.inStaticMethod {
			c.report(n.Start, "cap.unsupported-syntax", "super.%s(...) 只能在派生类的实例方法或构造器中使用", callee.Name)
			return true
		}
		cls := c.classesByID[c.currentClass]
		if cls == nil || (cls.BaseClass == 0 && cls.BaseName == "") {
			c.report(n.Start, "cap.unsupported-syntax", "当前类没有基类，不能调用 super.%s(...)", callee.Name)
			return true
		}
		if cls.BaseClass != 0 {
			m := c.findClassMethodChain(cls.BaseClass, callee.Name, false)
			if m == nil {
				// 父类可能继承自跨模块类
				baseCls := c.classesByID[cls.BaseClass]
				if baseCls != nil && baseCls.BaseClass == 0 && baseCls.BaseModule != "" && !strings.HasPrefix(baseCls.BaseModule, "bundled:") {
					c.checkCrossModuleArgsWithSpread(args, "super."+callee.Name)
					return true
				}
				c.report(n.Start, "cap.unknown-callee", "基类没有实例方法 %q", callee.Name)
				return true
			}
			if m.Abstract {
				c.report(n.Start, "cap.unsupported-syntax", "不能通过 super.%s(...) 直接调用抽象方法", callee.Name)
				return true
			}
			subst := c.ancestorClassSubst(cls, m.Owner, nil)
			c.checkCallableArgsSubst(n, m, "super."+callee.Name, args, subst)
			return true
		}
		c.checkCrossModuleArgsWithSpread(args, "super."+callee.Name)
		return true
	}

	// 1. 内置 console.log 交回 consoleCall 处理，避免误匹配成跨模块类实例方法。
	if callee.Name == "log" && base.Kind == "Identifier" && base.Name == "console" && c.builtinConsole(base) {
		return false
	}

	// 2. 静态方法调用：Foo.sm(...) 或静态方法里的 this.sm(...)
	if classID, isCross, ok := c.isClassRef(base); ok {
		if !isCross {
			if m := c.findClassMethodChain(classID, callee.Name, true); m != nil {
				subst := c.methodTypeSubst(c.classesByID[classID], nil, m, args, n.Type)
				c.checkCallableArgsSubst(n, m, callee.Name, args, subst)
				return true
			}
			if sf := c.findClassStaticFieldChain(classID, callee.Name); sf != nil && sf.Type != nil && c.facts.ResolveType(sf.Type).Kind == frontend.KindFunction {
				c.indirectCall(n, callee, args)
				return true
			}
			c.report(n.Start, "cap.unknown-callee", "类没有静态方法 %q", callee.Name)
			return true
		}
		c.checkCrossModuleArgsWithSpread(args, callee.Name)
		return true
	}

	// 3. 实例方法调用：this.m(...)、obj.m(...) 或受结构协议约束的泛型参数 a.compareTo(b)
	if base.Type == nil {
		return false
	}
	baseType := c.facts.ResolveType(base.Type)
	if baseType.Kind == frontend.KindTypeParameter && baseType.Constraint != nil {
		constraint := c.facts.ResolveType(baseType.Constraint)
		if constraint.Kind == frontend.KindObject {
			var sig *frontend.Type
			for i := range constraint.Methods {
				if constraint.Methods[i].Name == callee.Name {
					sig = c.facts.ResolveType(&constraint.Methods[i].Type)
					break
				}
			}
			if sig == nil {
				if prop := propertyNamed(constraint, callee.Name); prop != nil && c.facts.ResolveType(&prop.Type).Kind == frontend.KindFunction {
					sig = c.facts.ResolveType(&prop.Type)
				}
			}
			if sig != nil && sig.Kind == frontend.KindFunction {
				c.valueNode(base, "协议方法调用的接收者")
				for i := range args {
					c.valueNode(&args[i], "协议方法调用的实参")
				}
				return true
			}
		}
		return false
	}
	if baseType.Kind != frontend.KindObject {
		return false
	}
	if prop := propertyNamed(baseType, callee.Name); prop != nil {
		if c.facts.ResolveType(&prop.Type).Kind == frontend.KindFunction {
			c.indirectCall(n, callee, args)
			return true
		}
		return false
	}
	if base.Kind == "ThisKeyword" && c.currentClass != 0 && !c.inStaticMethod {
		if m := c.findClassMethodChain(c.currentClass, callee.Name, false); m != nil {
			curCls := c.classesByID[c.currentClass]
			subst := c.ancestorClassSubst(curCls, m.Owner, c.classTypeSubst(curCls, baseType, nil, nil))
			for k, v := range c.methodTypeSubst(c.classesByID[m.Owner], nil, m, args, n.Type) {
				if subst == nil {
					subst = make(map[string]frontend.Type)
				}
				subst[k] = v
			}
			c.checkCallableArgsSubst(n, m, callee.Name, args, subst)
			return true
		}
	}
	if m := c.findInstanceMethodByType(baseType, callee.Name); m != nil {
		c.valueNode(base, "方法调用的接收者")
		ownerCls := c.classesByID[m.Owner]
		var recvCls *frontend.Declaration
		if baseType.Name != "" && len(c.classByName[baseType.Name]) > 0 {
			recvCls = c.classByName[baseType.Name][0]
		}
		var subst map[string]frontend.Type
		if recvCls != nil && recvCls.ID != m.Owner {
			subst = c.ancestorClassSubst(recvCls, m.Owner, c.classTypeSubst(recvCls, baseType, nil, nil))
			for k, v := range c.methodTypeSubst(ownerCls, nil, m, args, n.Type) {
				if subst == nil {
					subst = make(map[string]frontend.Type)
				}
				subst[k] = v
			}
		} else {
			subst = c.methodTypeSubst(ownerCls, baseType, m, args, n.Type)
		}
		c.checkCallableArgsSubst(n, m, callee.Name, args, subst)
		return true
	}
	if baseType.Name != "" && callee.Type != nil && c.facts.ResolveType(callee.Type).Kind == frontend.KindFunction && !c.isBundledGlobal(base) {
		c.valueNode(base, "方法调用的接收者")
		c.checkCrossModuleArgsWithSpread(args, callee.Name)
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
			if sf := c.findClassStaticFieldChain(classID, n.Name); sf != nil {
				return true
			}
			if g := c.findClassAccessorChain(classID, n.Name, "get", true); g != nil {
				return true
			}
			if m := c.findClassMethodChain(classID, n.Name, true); m != nil {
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

	// 2. Stage 24: 构造器类型值（typeof Foo / ClassExpression）上的静态字段读取
	if base.Type != nil {
		baseType := c.facts.ResolveType(base.Type)
		if baseType.Kind == frontend.KindConstructor {
			if prop := propertyNamed(baseType, n.Name); prop != nil {
				if reason := c.valueProblem(&prop.Type, 0); reason != "" {
					c.report(n.Start, "cap.bad-type", "静态字段 %q 的%s", n.Name, reason)
					return true
				}
				c.valueNode(base, "构造器值")
				return true
			}
			c.report(n.Start, "cap.unknown-field", "构造器类型 %s 没有静态字段 %q", describeType(baseType), n.Name)
			return true
		}
		// 3. 实例对象上读取非字段的方法名 → 未绑定 this 逃逸守卫
		if baseType.Kind == frontend.KindObject && propertyNamed(baseType, n.Name) == nil {
			isMethod := false
			if base.Kind == "ThisKeyword" && c.currentClass != 0 && !c.inStaticMethod {
				if c.findClassMethodChain(c.currentClass, n.Name, false) != nil {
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

// classStaticFieldWriteTarget 检查静态字段写入目标（Foo.x = v、静态方法内 this.x = v 或构造器值 Ctor.x = v）。
// 返回 (字段类型, 已命中且合法, 是否已处理)。
func (c *checker) classStaticFieldWriteTarget(target *frontend.Node) (*frontend.Type, bool, bool) {
	if target.Kind != "PropertyAccessExpression" || target.Op == "?." || target.Name == "" || len(target.Children) != 1 {
		return nil, false, false
	}
	base := &target.Children[0]
	classID, isCross, ok := c.isClassRef(base)
	if !ok {
		if base.Type != nil {
			baseType := c.facts.ResolveType(base.Type)
			if baseType.Kind == frontend.KindConstructor {
				prop := propertyNamed(baseType, target.Name)
				if prop == nil {
					c.report(target.Start, "cap.unknown-field", "构造器类型 %s 没有静态字段 %q", describeType(baseType), target.Name)
					return nil, false, true
				}
				if prop.Readonly {
					c.report(target.Start, "cap.assign-immutable", "只读静态字段 %q 不能被写入", target.Name)
					return nil, false, true
				}
				c.valueNode(base, "构造器值")
				return &prop.Type, true, true
			}
		}
		return nil, false, false
	}
	if !isCross {
		sf := c.findClassStaticFieldChain(classID, target.Name)
		if sf == nil {
			if s := c.findClassAccessorChain(classID, target.Name, "set", true); s != nil {
				if len(s.Parameters) > 0 {
					if p, ok := c.facts.Declaration(s.Parameters[0]); ok && p.Type != nil {
						return p.Type, true, true
					}
				}
				if target.Type != nil {
					return target.Type, true, true
				}
			}
			if g := c.findClassAccessorChain(classID, target.Name, "get", true); g != nil {
				c.report(target.Start, "cap.assign-immutable", "只读静态访问器 %q 没有 setter，不能被写入", target.Name)
				return nil, false, true
			}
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
