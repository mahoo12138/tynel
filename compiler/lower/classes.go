package lower

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

const userErrorClassIDBase = 100

func builtinErrorClassIDNumber(name string) float64 {
	switch name {
	case "TypeError":
		return 1
	case "RangeError":
		return 2
	case "SyntaxError":
		return 3
	case "ReferenceError":
		return 4
	default:
		return 0
	}
}

// indexClasses 预先建立类、成员与单继承树索引，供统一布局、构造器链、虚分派与 instanceof 使用。
func (l *lowerer) indexClasses() {
	l.classesByID = make(map[int]*frontend.Declaration)
	l.classByName = make(map[string][]*frontend.Declaration)
	l.classMembers = make(map[int][]*frontend.Declaration)
	l.classRoot = make(map[int]int)
	l.classIsError = make(map[int]bool)
	l.classBuiltinErrorBase = make(map[int]string)
	l.classSubtree = make(map[int][]int)
	l.classObjID = make(map[int]int)
	l.errorObjIDs = make(map[int]bool)
	l.virtualMethods = make(map[int]map[string]string)

	for i := range l.facts.Declarations {
		d := &l.facts.Declarations[i]
		switch d.Kind {
		case frontend.DeclClass:
			l.classesByID[d.ID] = d
			l.classByName[d.Name] = append(l.classByName[d.Name], d)
			if d.Type != nil {
				if resolved := l.facts.ResolveType(d.Type); resolved.Name != "" && resolved.Name != d.Name {
					l.classByName[resolved.Name] = append(l.classByName[resolved.Name], d)
				}
			}
		case frontend.DeclConstructor, frontend.DeclMethod, frontend.DeclField, frontend.DeclStaticField, frontend.DeclStaticBlock:
			if d.Owner != 0 {
				l.classMembers[d.Owner] = append(l.classMembers[d.Owner], d)
			}
		}
	}

	// 计算每个类的继承树根、是否 Error 子类，以及每棵子树包含的全部类 ID。
	for id, cls := range l.classesByID {
		cur := cls
		visited := make(map[int]bool)
		var chain []int
		for cur != nil && !visited[cur.ID] {
			visited[cur.ID] = true
			chain = append(chain, cur.ID)
			if cur.BaseClass == 0 {
				break
			}
			cur = l.classesByID[cur.BaseClass]
		}
		root := cur
		if root == nil {
			root = cls
		}
		l.classRoot[id] = root.ID
		if root.BaseClass == 0 && root.BaseName != "" && nir.IsBuiltinErrorName(root.BaseName) &&
			(root.BaseModule == "" || strings.HasPrefix(root.BaseModule, "bundled:")) {
			l.classIsError[id] = true
			l.classBuiltinErrorBase[id] = root.BaseName
		}
		for _, ancID := range chain {
			l.classSubtree[ancID] = append(l.classSubtree[ancID], id)
		}
	}
	for id := range l.classSubtree {
		sort.Ints(l.classSubtree[id])
	}
	l.analyzeVirtualMethods()
}

func (l *lowerer) isHierarchyClass(classID int) bool {
	rootID := l.classRoot[classID]
	if rootID == 0 {
		return false
	}
	if rootCls := l.classesByID[rootID]; rootCls != nil && len(rootCls.TypeParams) > 0 {
		return false
	}
	return len(l.classSubtree[rootID]) > 1 || l.classIsError[rootID]
}

// registerHierarchyTypes 为每棵继承树（含多类继承树或 Error 子类树）分配唯一的统一 NIR object 类型：
// 包含隐藏字段 `$classId: number`、Error 子类额外的 `$err: Error`，以及整棵树所有类的实例字段并集。
func (l *lowerer) registerHierarchyTypes() error {
	var roots []int
	for id := range l.classesByID {
		if l.classRoot[id] == id && l.isHierarchyClass(id) {
			roots = append(roots, id)
		}
	}
	sort.Ints(roots)
	if len(roots) == 0 {
		return nil
	}

	// 第一遍：预分配占位 TypeDef 并注册类名映射到 typeTable，支持自引用/互递归字段。
	slots := make(map[int]int, len(roots))
	for _, rootID := range roots {
		rootCls := l.classesByID[rootID]
		nirID := l.types.next
		l.types.next++
		slots[rootID] = len(l.types.defs)
		l.types.defs = append(l.types.defs, nir.TypeDef{
			ID:   nirID,
			Kind: nir.TypeKindObject,
			Name: rootCls.Name,
		})
		l.types.defByID[nirID] = slots[rootID]
		if l.classIsError[rootID] {
			l.errorObjIDs[nirID] = true
		}
		for _, cid := range l.classSubtree[rootID] {
			l.classObjID[cid] = nirID
			if c := l.classesByID[cid]; c != nil {
				l.types.classTypeByName[c.Name] = nirID
			}
		}
	}

	// 第二遍：收集每棵继承树全部实例字段并回填 TypeDef。
	for _, rootID := range roots {
		rootCls := l.classesByID[rootID]
		nirID := l.classObjID[rootID]
		fieldTypes := make(map[string]nir.TypeProperty)
		fieldTypes["$classId"] = nir.TypeProperty{Name: "$classId", Type: nir.TypeNumber}
		if l.classIsError[rootID] {
			fieldTypes["$err"] = nir.TypeProperty{Name: "$err", Type: l.types.errorType()}
		}
		for _, cid := range l.classSubtree[rootID] {
			cls := l.classesByID[cid]
			if cls == nil || cls.Type == nil {
				continue
			}
			resolved := l.facts.ResolveType(cls.Type)
			for i := range resolved.Properties {
				p := &resolved.Properties[i]
				if l.classIsError[rootID] && (p.Name == "name" || p.Name == "message" || p.Name == "stack") {
					continue
				}
				if _, exists := fieldTypes[p.Name]; exists {
					continue
				}
				fid, err := l.types.id(&p.Type)
				if err != nil {
					return l.fail(cls.Start, "lower.bad-type", "类 %q 字段 %q：%v", cls.Name, p.Name, err)
				}
				fieldTypes[p.Name] = nir.TypeProperty{Name: p.Name, Type: fid, Optional: p.Optional}
			}
		}
		names := make([]string, 0, len(fieldTypes))
		for name := range fieldTypes {
			names = append(names, name)
		}
		sort.Strings(names)
		props := make([]nir.TypeProperty, 0, len(names))
		for _, name := range names {
			props = append(props, fieldTypes[name])
		}
		l.types.defs[slots[rootID]] = nir.TypeDef{
			ID:         nirID,
			Kind:       nir.TypeKindObject,
			Name:       rootCls.Name,
			Properties: props,
		}
	}
	return nil
}

func (l *lowerer) classObjTypeID(cls *frontend.Declaration) (int, error) {
	if id := l.classObjID[cls.ID]; id != 0 {
		return id, nil
	}
	return l.types.id(cls.Type)
}

func (l *lowerer) classCtorName(cls *frontend.Declaration) string {
	return fmt.Sprintf("$cls$%d$%s$ctor", cls.ID, cls.Name)
}

func (l *lowerer) classInitName(cls *frontend.Declaration) string {
	return fmt.Sprintf("$cls$%d$%s$init", cls.ID, cls.Name)
}

func mangleSymbolMethodName(name string) string {
	switch name {
	case "[Symbol.iterator]":
		return "$sym_iterator"
	case "[Symbol.asyncIterator]":
		return "$sym_async_iterator"
	case "[Symbol.dispose]":
		return "$sym_dispose"
	case "[Symbol.asyncDispose]":
		return "$sym_async_dispose"
	default:
		return name
	}
}

func (l *lowerer) classMethodName(cls, meth *frontend.Declaration) string {
	mName := mangleSymbolMethodName(meth.Name)
	if meth.Accessor != "" {
		if meth.Static {
			return fmt.Sprintf("$cls$%d$%s$static$%s$%s", cls.ID, cls.Name, meth.Accessor, mName)
		}
		return fmt.Sprintf("$cls$%d$%s$%s$%s", cls.ID, cls.Name, meth.Accessor, mName)
	}
	if meth.Static {
		return fmt.Sprintf("$cls$%d$%s$static$%s", cls.ID, cls.Name, mName)
	}
	return fmt.Sprintf("$cls$%d$%s$%s", cls.ID, cls.Name, mName)
}

func (l *lowerer) classVCallName(root *frontend.Declaration, methodName string) string {
	return fmt.Sprintf("$cls$%d$%s$vcall$%s", root.ID, root.Name, mangleSymbolMethodName(methodName))
}

func (l *lowerer) classStaticFieldName(cls, sf *frontend.Declaration) string {
	return fmt.Sprintf("$cls$%d$%s$static$%s", cls.ID, cls.Name, sf.Name)
}

func (l *lowerer) findClassConstructor(classID int) *frontend.Declaration {
	for _, m := range l.classMembers[classID] {
		if m.Kind == frontend.DeclConstructor {
			return m
		}
	}
	return nil
}

func (l *lowerer) findClassConstructorChain(classID int) *frontend.Declaration {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		if ctor := l.findClassConstructor(cur); ctor != nil {
			return ctor
		}
		cls := l.classesByID[cur]
		if cls == nil {
			return nil
		}
		cur = cls.BaseClass
	}
	return nil
}

func (l *lowerer) findClassMethod(classID int, name string, isStatic bool) *frontend.Declaration {
	for _, m := range l.classMembers[classID] {
		if m.Kind == frontend.DeclMethod && m.Accessor == "" && m.Static == isStatic && m.Name == name {
			return m
		}
	}
	return nil
}

func (l *lowerer) findClassMethodChain(classID int, name string, isStatic bool) (*frontend.Declaration, *frontend.Declaration) {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		cls := l.classesByID[cur]
		if cls == nil {
			return nil, nil
		}
		if m := l.findClassMethod(cur, name, isStatic); m != nil {
			return cls, m
		}
		cur = cls.BaseClass
	}
	return nil, nil
}

func virtualMethodKey(m *frontend.Declaration) string {
	if m.Accessor != "" {
		return "$" + m.Accessor + "$" + m.Name
	}
	return m.Name
}

func parseVirtualMethodKey(key string) (accessor, name string) {
	if strings.HasPrefix(key, "$get$") {
		return "get", strings.TrimPrefix(key, "$get$")
	}
	if strings.HasPrefix(key, "$set$") {
		return "set", strings.TrimPrefix(key, "$set$")
	}
	return "", key
}

func (l *lowerer) findConcreteMethodChain(classID int, name string) (*frontend.Declaration, *frontend.Declaration) {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		cls := l.classesByID[cur]
		if cls == nil {
			return nil, nil
		}
		if m := l.findClassMethod(cur, name, false); m != nil && !m.Abstract && m.Body != nil {
			return cls, m
		}
		cur = cls.BaseClass
	}
	return nil, nil
}

func (l *lowerer) findConcreteAccessorChain(classID int, name, accessor string) (*frontend.Declaration, *frontend.Declaration) {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		cls := l.classesByID[cur]
		if cls == nil {
			return nil, nil
		}
		if m := l.findClassAccessor(cur, name, accessor, false); m != nil && !m.Abstract && m.Body != nil {
			return cls, m
		}
		cur = cls.BaseClass
	}
	return nil, nil
}

func (l *lowerer) findClassStaticFieldChain(classID int, name string) (*frontend.Declaration, *frontend.Declaration) {
	visited := make(map[int]bool)
	cur := classID
	for cur != 0 && !visited[cur] {
		visited[cur] = true
		cls := l.classesByID[cur]
		if cls == nil {
			return nil, nil
		}
		for _, m := range l.classMembers[cur] {
			if m.Kind == frontend.DeclStaticField && m.Name == name {
				return cls, m
			}
		}
		cur = cls.BaseClass
	}
	return nil, nil
}

// analyzeVirtualMethods 扫描每棵继承树，确定需要生成受控虚分派函数 `$vcall$` 的方法名。
func (l *lowerer) analyzeVirtualMethods() {
	for id := range l.classesByID {
		if l.classRoot[id] != id || !l.isHierarchyClass(id) {
			continue
		}
		rootCls := l.classesByID[id]
		counts := make(map[string]int)
		hasAbstract := make(map[string]bool)
		for _, cid := range l.classSubtree[id] {
			for _, m := range l.classMembers[cid] {
				if m.Kind == frontend.DeclMethod && !m.Static {
					key := virtualMethodKey(m)
					counts[key]++
					if m.Abstract {
						hasAbstract[key] = true
					}
				}
			}
		}
		vmap := make(map[string]string)
		for mName, cnt := range counts {
			if cnt > 1 || hasAbstract[mName] {
				fnName := l.classVCallName(rootCls, mName)
				vmap[mName] = fnName
				l.reserved[fnName] = true
			}
		}
		if len(vmap) > 0 {
			l.virtualMethods[id] = vmap
		}
	}
}

// registerClassStaticGlobals 在模块全局槽位预登记阶段为类的静态字段分配 NIR Global。
func (l *lowerer) registerClassStaticGlobals(cls *frontend.Declaration) ([]nir.Global, error) {
	var out []nir.Global
	for _, m := range l.classMembers[cls.ID] {
		if m.Kind != frontend.DeclStaticField {
			continue
		}
		if _, exists := l.globals[m.ID]; exists {
			continue
		}
		if m.Type == nil {
			return nil, l.fail(m.Start, "lower.bad-type", "静态字段 %s.%s 缺少类型摘要", cls.Name, m.Name)
		}
		wantID, err := l.valueTypeID(m.Type)
		if err != nil {
			return nil, l.fail(m.Start, "lower.bad-type", "静态字段 %s.%s：%v", cls.Name, m.Name, err)
		}
		name := l.classStaticFieldName(cls, m)
		l.globals[m.ID] = name
		l.reserved[name] = true
		out = append(out, nir.Global{
			Name:    name,
			Type:    wantID,
			Mutable: m.Mutable,
			Pos:     l.pos(m.Start),
		})
	}
	return out, nil
}

// lowerClassFunctions 为模块内所有类生成 $init、$ctor、方法与受控虚分派 $vcall$ 函数。
func (l *lowerer) lowerClassFunctions() ([]nir.Function, error) {
	var out []nir.Function
	for i := range l.facts.Declarations {
		cls := &l.facts.Declarations[i]
		if cls.Kind != frontend.DeclClass || len(cls.TypeParams) > 0 || l.classExprIDs[cls.ID] {
			continue
		}
		if l.isHierarchyClass(cls.ID) {
			initFn, err := l.lowerClassInit(cls)
			if err != nil {
				return nil, err
			}
			out = append(out, *initFn)
			if !cls.Abstract {
				ctorFn, err := l.lowerHierarchyCtor(cls, initFn)
				if err != nil {
					return nil, err
				}
				out = append(out, *ctorFn)
			}
		} else if !cls.Abstract {
			ctorFn, err := l.lowerStandaloneConstructor(cls)
			if err != nil {
				return nil, err
			}
			out = append(out, *ctorFn)
		}
		for _, m := range l.classMembers[cls.ID] {
			if m.Kind != frontend.DeclMethod || m.Abstract || len(m.TypeParams) > 0 {
				continue
			}
			mFn, err := l.lowerClassMethod(cls, m)
			if err != nil {
				return nil, err
			}
			out = append(out, *mFn)
		}
	}
	// 为每棵继承树的被覆写/抽象方法生成 $vcall$ 分派函数。
	var roots []int
	for rootID := range l.virtualMethods {
		roots = append(roots, rootID)
	}
	sort.Ints(roots)
	for _, rootID := range roots {
		rootCls := l.classesByID[rootID]
		vmap := l.virtualMethods[rootID]
		mNames := make([]string, 0, len(vmap))
		for mName := range vmap {
			mNames = append(mNames, mName)
		}
		sort.Strings(mNames)
		for _, mName := range mNames {
			vFn, err := l.lowerVirtualDispatch(rootCls, mName, vmap[mName])
			if err != nil {
				return nil, err
			}
			if vFn != nil {
				out = append(out, *vFn)
			}
		}
	}
	return out, nil
}

// lowerClassInit 为继承树中的类生成初始化函数 `$cls$<id>$<Name>$init($this, params...): void`。
// 严格遵循 ECMA-262 派生类初始化顺序：
// super(...) 前语句 → super(...) 调用 → 当前类参数属性 → 当前类实例字段初始化 → super(...) 后语句。
func (l *lowerer) lowerClassInit(cls *frontend.Declaration) (*nir.Function, error) {
	l.loops = nil
	l.nextLoopLabels = nil
	l.currentModule = cls.Module
	if snapshot := l.snapshots[cls.Module]; snapshot != nil {
		l.snapshot = snapshot
	}
	instTypeID, err := l.classObjTypeID(cls)
	if err != nil {
		return nil, l.fail(cls.Start, "lower.bad-type", "类 %q 实例类型：%v", cls.Name, err)
	}
	ctor := l.findClassConstructor(cls.ID)
	fnName := l.classInitName(cls)
	l.reserved[fnName] = true
	start, length := cls.Start, cls.Length
	if ctor != nil {
		start, length = ctor.Start, ctor.Length
	}
	fn := &nir.Function{
		Name:   fnName,
		Result: nir.TypeVoid,
		Pos:    l.pos(start),
	}
	l.beginDebugFunction(fnName)
	sc := l.rootScope(start, length)
	sc.params = make(map[int]string)

	thisName := "$this"
	l.reserved[thisName] = true
	fn.Params = append(fn.Params, nir.Param{Name: thisName, Type: instTypeID, Pos: l.pos(start)})
	l.addDebugLocal(sc, thisName, "this", nir.DebugLocalParameter, instTypeID, l.pos(start), false)

	if ctor != nil && ctor.Body != nil {
		l.collectBoxedDecls(ctor.Body)
	}
	for _, m := range l.classMembers[cls.ID] {
		if m.Kind == frontend.DeclField && m.Body != nil {
			l.collectBoxedDecls(m.Body)
		}
	}

	savedClass, savedStatic, savedCtor := l.currentClass, l.inStaticMethod, l.inConstructor
	savedThisName, savedThisParam, savedThisType := l.thisName, l.thisIsParam, l.thisType
	savedResult := l.result
	l.currentClass = cls.ID
	l.inStaticMethod = false
	l.inConstructor = true
	l.thisName = thisName
	l.thisIsParam = true
	l.thisType = instTypeID
	l.result = nir.TypeVoid
	defer func() {
		l.currentClass, l.inStaticMethod, l.inConstructor = savedClass, savedStatic, savedCtor
		l.thisName, l.thisIsParam, l.thisType = savedThisName, savedThisParam, savedThisType
		l.result = savedResult
	}()

	var body []nir.Stmt

	// 情况 1：省略 constructor，自动透传基类构造器签名并执行本类字段初始化。
	if ctor == nil {
		if cls.BaseClass != 0 {
			baseCls := l.classesByID[cls.BaseClass]
			inheritedCtor := l.findClassConstructorChain(cls.BaseClass)
			var forwardArgs []nir.Expr
			forwardArgs = append(forwardArgs, nir.Expr{Op: nir.OpParam, Name: thisName, Pos: l.pos(start)})
			if inheritedCtor != nil {
				for _, pid := range inheritedCtor.Parameters {
					param, ok := l.facts.Declaration(pid)
					if !ok || param.Type == nil {
						return nil, l.fail(start, "lower.unknown-param", "继承构造器参数 ID %d 缺少类型", pid)
					}
					paramID, err := l.types.id(param.Type)
					if err != nil {
						return nil, l.fail(param.Start, "lower.bad-type", "继承构造器参数 %q：%v", param.Name, err)
					}
					if param.HasDefault {
						paramID = l.types.unionWithUndefined(paramID)
					}
					pName := l.uniqueRawParamName(param.Name)
					fn.Params = append(fn.Params, nir.Param{Name: pName, Type: paramID, Pos: l.pos(start)})
					forwardArgs = append(forwardArgs, nir.Expr{Op: nir.OpParam, Name: pName, Pos: l.pos(start)})
				}
			} else if l.classIsError[cls.BaseClass] {
				msgType := l.types.unionWithUndefined(nir.TypeString)
				pName := l.uniqueRawParamName("message")
				fn.Params = append(fn.Params, nir.Param{Name: pName, Type: msgType, Pos: l.pos(start)})
				forwardArgs = append(forwardArgs, nir.Expr{Op: nir.OpParam, Name: pName, Pos: l.pos(start)})
			}
			body = append(body, nir.Stmt{
				Op: nir.OpDiscard,
				Value: &nir.Expr{
					Op:       nir.OpCall,
					Function: l.classInitName(baseCls),
					Args:     forwardArgs,
					Pos:      l.pos(start),
				},
				Pos: l.pos(start),
			})
		} else if l.classIsError[cls.ID] {
			// 直接继承内置 Error 且省略 constructor：接受可选 message?: string
			msgType := l.types.unionWithUndefined(nir.TypeString)
			pName := l.uniqueRawParamName("message")
			fn.Params = append(fn.Params, nir.Param{Name: pName, Type: msgType, Pos: l.pos(start)})
			msgLocal := l.tempName()
			emptyStr := nir.String("")
			emptyStr.Pos = l.pos(start)
			unwrapName := l.tempName()
			l.addTempBinding(sc, unwrapName, nir.TypeString, l.pos(start))
			l.addTempBinding(sc, msgLocal, nir.TypeString, l.pos(start))
			body = append(body, nir.Stmt{
				Op:   nir.OpSelect,
				Name: msgLocal,
				Cond: &nir.Expr{Op: nir.OpIs, Type: nir.TypeUndefined, Operand: &nir.Expr{Op: nir.OpParam, Name: pName, Pos: l.pos(start)}, Pos: l.pos(start)},
				ThenValue: &emptyStr,
				Else: []nir.Stmt{{
					Op:    nir.OpUnwrap,
					Name:  unwrapName,
					Type:  nir.TypeString,
					Value: &nir.Expr{Op: nir.OpParam, Name: pName, Pos: l.pos(start)},
					Pos:   l.pos(start),
				}},
				ElseValue: localExpr(unwrapName, l.pos(start)),
				Type:      nir.TypeString,
				Pos:       l.pos(start),
			})
			errStmts := l.emitBuiltinErrorSuperInit(cls, localExpr(msgLocal, l.pos(start)), sc, start)
			body = append(body, errStmts...)
		}
		fieldStmts, err := l.lowerInstanceFieldInits(cls, sc)
		if err != nil {
			return nil, err
		}
		body = append(body, fieldStmts...)
		if !nir.BlockReturns(body) {
			body = append(body, nir.Stmt{Op: nir.OpReturn, Pos: l.pos(start)})
		}
		fn.Body = body
		l.finishDebugFunction()
		return fn, nil
	}

	// 情况 2：显式声明了 constructor
	type paramEntry struct {
		decl    *frontend.Declaration
		rawName string
		rawType int
		valType int
	}
	var entries []paramEntry
	for _, id := range ctor.Parameters {
		param, ok := l.facts.Declaration(id)
		if !ok || param.Kind != frontend.DeclParameter {
			return nil, l.fail(ctor.Start, "lower.unknown-param", "类 %q 构造器参数 ID %d 不存在", cls.Name, id)
		}
		paramID, err := l.types.id(param.Type)
		if err != nil {
			return nil, l.fail(param.Start, "lower.bad-type", "构造器参数 %q：%v", param.Name, err)
		}
		rawName := param.Name
		rawType := paramID
		if param.HasDefault {
			rawName = l.uniqueRawParamName(param.Name)
			rawType = l.types.unionWithUndefined(paramID)
		}
		fn.Params = append(fn.Params, nir.Param{Name: rawName, Type: rawType, Pos: l.pos(param.Start)})
		if !param.HasDefault && param.Pattern == nil {
			sc.params[id] = rawName
		}
		l.addDebugLocal(sc, rawName, param.Name, nir.DebugLocalParameter, rawType, l.pos(param.Start), false)
		entries = append(entries, paramEntry{decl: param, rawName: rawName, rawType: rawType, valType: paramID})
	}

	var paramPropStmts []nir.Stmt
	for _, pe := range entries {
		param := pe.decl
		var valExpr *nir.Expr
		if param.HasDefault {
			targetName := param.Name
			if param.Pattern != nil {
				targetName = l.tempName()
			}
			stmts, err := l.lowerDefaultParamPrologue(pe.rawName, pe.rawType, pe.valType, param.Body, targetName, param.Name, sc, param.Start)
			if err != nil {
				return nil, err
			}
			body = append(body, stmts...)
			if param.Pattern == nil {
				sc.define(param.ID, targetName, false)
			}
			valExpr = localExpr(targetName, l.pos(param.Start))
		} else {
			valExpr = &nir.Expr{Op: nir.OpParam, Name: pe.rawName, Pos: l.pos(param.Start)}
		}
		if param.Pattern != nil {
			bindStmts, err := l.lowerBindingPattern(param.Pattern, valExpr, pe.valType, sc)
			if err != nil {
				return nil, err
			}
			body = append(body, bindStmts...)
		}
		if param.ParamProperty {
			paramPropStmts = append(paramPropStmts, nir.Stmt{
				Op:     nir.OpSetField,
				Object: l.thisExpr(param.Start),
				Name:   param.Name,
				Value:  valExpr,
				Pos:    l.pos(param.Start),
			})
		}
	}

	hasSuper := cls.BaseClass != 0 || l.classIsError[cls.ID]
	if !hasSuper {
		body = append(body, paramPropStmts...)
		fieldStmts, err := l.lowerInstanceFieldInits(cls, sc)
		if err != nil {
			return nil, err
		}
		body = append(body, fieldStmts...)
		if ctor.Body != nil {
			ctorStmts, err := l.blockStmts(ctor.Body, sc)
			if err != nil {
				return nil, err
			}
			body = append(body, ctorStmts...)
		}
	} else {
		// 派生类：先执行 super(...) 之前的语句，再执行 super(...)，再赋值参数属性与本类字段，最后执行 super(...) 之后的语句。
		superIdx := -1
		if ctor.Body != nil && ctor.Body.Kind == "Block" {
			for i := range ctor.Body.Children {
				if isSuperCallStmt(&ctor.Body.Children[i]) {
					superIdx = i
					break
				}
			}
		}
		if ctor.Body != nil && ctor.Body.Kind == "Block" {
			for i := 0; i < len(ctor.Body.Children); i++ {
				ch := &ctor.Body.Children[i]
				if i == superIdx {
					superStmts, err := l.lowerSuperCallStmt(cls, &ch.Children[0], sc)
					if err != nil {
						return nil, err
					}
					body = append(body, superStmts...)
					body = append(body, paramPropStmts...)
					fieldStmts, err := l.lowerInstanceFieldInits(cls, sc)
					if err != nil {
						return nil, err
					}
					body = append(body, fieldStmts...)
					continue
				}
				stmts, err := l.statement(ch, sc)
				if err != nil {
					return nil, err
				}
				body = append(body, stmts...)
			}
		}
		if superIdx < 0 {
			body = append(body, paramPropStmts...)
			fieldStmts, err := l.lowerInstanceFieldInits(cls, sc)
			if err != nil {
				return nil, err
			}
			body = append(body, fieldStmts...)
		}
	}

	if !nir.BlockReturns(body) {
		body = append(body, nir.Stmt{Op: nir.OpReturn, Pos: l.pos(start)})
	}
	fn.Body = body
	l.finishDebugFunction()
	return fn, nil
}

func isSuperCallStmt(stmt *frontend.Node) bool {
	if stmt == nil || stmt.Kind != "ExpressionStatement" || len(stmt.Children) != 1 {
		return false
	}
	call := &stmt.Children[0]
	return call.Kind == "CallExpression" && len(call.Children) >= 1 && call.Children[0].Kind == "SuperKeyword"
}

func (l *lowerer) thisExpr(offset int) *nir.Expr {
	if l.thisIsParam {
		return &nir.Expr{Op: nir.OpParam, Name: l.thisName, Pos: l.pos(offset)}
	}
	return localExpr(l.thisName, l.pos(offset))
}

func (l *lowerer) lowerInstanceFieldInits(cls *frontend.Declaration, sc *scope) ([]nir.Stmt, error) {
	var body []nir.Stmt
	for _, m := range l.classMembers[cls.ID] {
		if m.Kind != frontend.DeclField || m.Body == nil {
			continue
		}
		fieldTypeID, err := l.valueTypeID(m.Type)
		if err != nil {
			return nil, l.fail(m.Start, "lower.bad-type", "实例字段 %s.%s：%v", cls.Name, m.Name, err)
		}
		val, pre, err := l.valueAs(m.Body, fieldTypeID, "实例字段 "+m.Name, sc, 1)
		if err != nil {
			return nil, err
		}
		body = append(body, pre...)
		body = append(body, nir.Stmt{
			Op:     nir.OpSetField,
			Object: l.thisExpr(m.Start),
			Name:   m.Name,
			Value:  val,
			Pos:    l.pos(m.Start),
		})
	}
	return body, nil
}

func (l *lowerer) emitBuiltinErrorSuperInit(cls *frontend.Declaration, msgExpr *nir.Expr, sc *scope, offset int) []nir.Stmt {
	errID := l.types.errorType()
	errName := ""
	if baseName := l.classBuiltinErrorBase[cls.ID]; baseName != "" && baseName != "Error" {
		errName = baseName
	}
	tmpErr := l.tempName()
	return []nir.Stmt{
		l.emitTemp(sc, tmpErr, &nir.Expr{
			Op:      nir.OpNewError,
			Name:    errName,
			Type:    errID,
			Operand: msgExpr,
			Pos:     l.pos(offset),
		}, l.pos(offset), errID),
		{
			Op:     nir.OpSetField,
			Object: l.thisExpr(offset),
			Name:   "$err",
			Value:  localExpr(tmpErr, l.pos(offset)),
			Pos:    l.pos(offset),
		},
		{
			Op:     nir.OpErrorAttach,
			Object: localExpr(tmpErr, l.pos(offset)),
			Value:  l.thisExpr(offset),
			ID:     userErrorClassIDBase + cls.ID,
			Pos:    l.pos(offset),
		},
	}
}

func (l *lowerer) lowerSuperCallStmt(cls *frontend.Declaration, call *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	args := call.Children[1:]
	if cls.BaseClass == 0 && l.classIsError[cls.ID] {
		var msgExpr *nir.Expr
		var pre []nir.Stmt
		if len(args) == 0 {
			empty := nir.String("")
			empty.Pos = l.pos(call.Start)
			msgExpr = &empty
		} else {
			var err error
			msgExpr, pre, err = l.valueAs(&args[0], nir.TypeString, "super(...) 的消息参数", sc, 1)
			if err != nil {
				return nil, err
			}
		}
		return append(pre, l.emitBuiltinErrorSuperInit(cls, msgExpr, sc, call.Start)...), nil
	}
	baseCls := l.classesByID[cls.BaseClass]
	if baseCls == nil {
		return nil, l.fail(call.Start, "lower.unknown-class", "找不到基类 ID %d", cls.BaseClass)
	}
	baseCtor := l.findClassConstructorChain(baseCls.ID)
	var argExprs []nir.Expr
	var pre []nir.Stmt
	if baseCtor != nil {
		var err error
		argExprs, pre, err = l.lowerCallableArgs(baseCtor, args, sc, 1, call.Start)
		if err != nil {
			return nil, err
		}
	} else if l.classIsError[baseCls.ID] {
		msgType := l.types.unionWithUndefined(nir.TypeString)
		if len(args) == 0 {
			tmp := l.tempName()
			l.addTempBinding(sc, tmp, msgType, l.pos(call.Start))
			pre = append(pre, nir.Stmt{
				Op:    nir.OpWrap,
				Name:  tmp,
				Type:  msgType,
				Value: &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(call.Start)},
				Pos:   l.pos(call.Start),
			})
			argExprs = []nir.Expr{*localExpr(tmp, l.pos(call.Start))}
		} else {
			msgVal, msgPre, err := l.valueAs(&args[0], msgType, "super(...) 的消息参数", sc, 1)
			if err != nil {
				return nil, err
			}
			pre = append(pre, msgPre...)
			argExprs = []nir.Expr{*msgVal}
		}
	}
	allArgs := make([]nir.Expr, 0, len(argExprs)+1)
	allArgs = append(allArgs, *l.thisExpr(call.Start))
	allArgs = append(allArgs, argExprs...)
	return append(pre, nir.Stmt{
		Op: nir.OpDiscard,
		Value: &nir.Expr{
			Op:       nir.OpCall,
			Function: l.classInitName(baseCls),
			Args:     allArgs,
			Pos:      l.pos(call.Start),
		},
		Pos: l.pos(call.Start),
	}), nil
}

// lowerHierarchyCtor 为继承树中的具体类生成构造器包装 `$cls$<id>$<Name>$ctor(params...): UnifiedObj`：
// 分配统一对象、写入 `$classId`、调用 `$init`、若是 Error 子类则最终挂载最派生类的 `classID` 到 `$err`，最后返回 `$this`。
func (l *lowerer) lowerHierarchyCtor(cls *frontend.Declaration, initFn *nir.Function) (*nir.Function, error) {
	l.currentModule = cls.Module
	if snapshot := l.snapshots[cls.Module]; snapshot != nil {
		l.snapshot = snapshot
	}
	instTypeID, err := l.classObjTypeID(cls)
	if err != nil {
		return nil, err
	}
	fnName := l.classCtorName(cls)
	l.reserved[fnName] = true
	fn := &nir.Function{
		Name:   fnName,
		Result: instTypeID,
		Pos:    l.pos(cls.Start),
	}
	l.beginDebugFunction(fnName)
	sc := l.rootScope(cls.Start, cls.Length)
	sc.params = make(map[int]string)

	callArgs := make([]nir.Expr, 0, len(initFn.Params))
	thisName := "$this"
	l.reserved[thisName] = true
	callArgs = append(callArgs, *localExpr(thisName, l.pos(cls.Start)))
	for i := 1; i < len(initFn.Params); i++ {
		p := initFn.Params[i]
		fn.Params = append(fn.Params, p)
		callArgs = append(callArgs, nir.Expr{Op: nir.OpParam, Name: p.Name, Pos: p.Pos})
	}

	l.addDebugLocal(sc, thisName, "this", nir.DebugLocalLocal, instTypeID, l.pos(cls.Start), false)
	body := []nir.Stmt{
		{
			Op:   nir.OpAlloc,
			Name: thisName,
			Type: instTypeID,
			Pos:  l.pos(cls.Start),
		},
		{
			Op:     nir.OpSetField,
			Object: localExpr(thisName, l.pos(cls.Start)),
			Name:   "$classId",
			Value:  numberExpr(float64(cls.ID), l.pos(cls.Start)),
			Pos:    l.pos(cls.Start),
		},
		{
			Op: nir.OpDiscard,
			Value: &nir.Expr{
				Op:       nir.OpCall,
				Function: initFn.Name,
				Args:     callArgs,
				Pos:      l.pos(cls.Start),
			},
			Pos: l.pos(cls.Start),
		},
	}
	if l.classIsError[cls.ID] {
		body = append(body, nir.Stmt{
			Op: nir.OpErrorAttach,
			Object: &nir.Expr{
				Op:      nir.OpField,
				Name:    "$err",
				Operand: localExpr(thisName, l.pos(cls.Start)),
				Pos:     l.pos(cls.Start),
			},
			Value: localExpr(thisName, l.pos(cls.Start)),
			ID:    userErrorClassIDBase + cls.ID,
			Pos:   l.pos(cls.Start),
		})
	}
	body = append(body, nir.Stmt{
		Op:    nir.OpReturn,
		Value: localExpr(thisName, l.pos(cls.Start)),
		Pos:   l.pos(cls.Start),
	})
	fn.Body = body
	l.finishDebugFunction()
	return fn, nil
}

// lowerStandaloneConstructor 为无继承关系的独立类生成构造器函数（保持 S7.3 零开销布局）。
func (l *lowerer) lowerStandaloneConstructor(cls *frontend.Declaration) (*nir.Function, error) {
	return l.lowerStandaloneConstructorNamed(cls, l.classCtorName(cls))
}

func (l *lowerer) lowerStandaloneConstructorNamed(cls *frontend.Declaration, fnName string) (*nir.Function, error) {
	l.loops = nil
	l.nextLoopLabels = nil
	l.currentModule = cls.Module
	if snapshot := l.snapshots[cls.Module]; snapshot != nil {
		l.snapshot = snapshot
	}
	instTypeID, err := l.types.id(cls.Type)
	if err != nil {
		return nil, l.fail(cls.Start, "lower.bad-type", "类 %q 实例类型：%v", cls.Name, err)
	}
	ctor := l.findClassConstructor(cls.ID)
	l.reserved[fnName] = true
	start, length := cls.Start, cls.Length
	if ctor != nil {
		start, length = ctor.Start, ctor.Length
	}
	fn := &nir.Function{
		Name:   fnName,
		Result: instTypeID,
		Pos:    l.pos(start),
	}
	l.beginDebugFunction(fnName)
	sc := l.rootScope(start, length)
	sc.params = make(map[int]string)

	if ctor != nil && ctor.Body != nil {
		l.collectBoxedDecls(ctor.Body)
	}
	for _, m := range l.classMembers[cls.ID] {
		if m.Kind == frontend.DeclField && m.Body != nil {
			l.collectBoxedDecls(m.Body)
		}
	}

	type paramEntry struct {
		decl    *frontend.Declaration
		rawName string
		rawType int
		valType int
	}
	var entries []paramEntry
	if ctor != nil {
		for _, id := range ctor.Parameters {
			param, ok := l.facts.Declaration(id)
			if !ok || param.Kind != frontend.DeclParameter {
				return nil, l.fail(ctor.Start, "lower.unknown-param", "类 %q 构造器参数 ID %d 不存在", cls.Name, id)
			}
			paramID, err := l.types.id(param.Type)
			if err != nil {
				return nil, l.fail(param.Start, "lower.bad-type", "构造器参数 %q：%v", param.Name, err)
			}
			rawName := param.Name
			rawType := paramID
			if param.HasDefault {
				rawName = l.uniqueRawParamName(param.Name)
				rawType = l.types.unionWithUndefined(paramID)
			}
			fn.Params = append(fn.Params, nir.Param{Name: rawName, Type: rawType, Pos: l.pos(param.Start)})
			if !param.HasDefault && param.Pattern == nil {
				sc.params[id] = rawName
			}
			l.addDebugLocal(sc, rawName, param.Name, nir.DebugLocalParameter, rawType, l.pos(param.Start), false)
			entries = append(entries, paramEntry{decl: param, rawName: rawName, rawType: rawType, valType: paramID})
		}
	}

	thisName := "$this"
	l.reserved[thisName] = true
	savedClass, savedStatic, savedCtor := l.currentClass, l.inStaticMethod, l.inConstructor
	savedThisName, savedThisParam, savedThisType := l.thisName, l.thisIsParam, l.thisType
	savedResult := l.result
	l.currentClass = cls.ID
	l.inStaticMethod = false
	l.inConstructor = true
	l.thisName = thisName
	l.thisIsParam = false
	l.thisType = instTypeID
	l.result = instTypeID
	defer func() {
		l.currentClass, l.inStaticMethod, l.inConstructor = savedClass, savedStatic, savedCtor
		l.thisName, l.thisIsParam, l.thisType = savedThisName, savedThisParam, savedThisType
		l.result = savedResult
	}()

	var body []nir.Stmt
	l.addDebugLocal(sc, thisName, "this", nir.DebugLocalLocal, instTypeID, l.pos(start), false)
	body = append(body, nir.Stmt{
		Op:   nir.OpAlloc,
		Name: thisName,
		Type: instTypeID,
		Pos:  l.pos(start),
	})

	for _, pe := range entries {
		param := pe.decl
		var valExpr *nir.Expr
		if param.HasDefault {
			targetName := param.Name
			if param.Pattern != nil {
				targetName = l.tempName()
			}
			stmts, err := l.lowerDefaultParamPrologue(pe.rawName, pe.rawType, pe.valType, param.Body, targetName, param.Name, sc, param.Start)
			if err != nil {
				return nil, err
			}
			body = append(body, stmts...)
			if param.Pattern == nil {
				sc.define(param.ID, targetName, false)
			}
			valExpr = localExpr(targetName, l.pos(param.Start))
		} else {
			valExpr = &nir.Expr{Op: nir.OpParam, Name: pe.rawName, Pos: l.pos(param.Start)}
		}
		if param.Pattern != nil {
			bindStmts, err := l.lowerBindingPattern(param.Pattern, valExpr, pe.valType, sc)
			if err != nil {
				return nil, err
			}
			body = append(body, bindStmts...)
		}
		if param.ParamProperty {
			body = append(body, nir.Stmt{
				Op:     nir.OpSetField,
				Object: localExpr(thisName, l.pos(param.Start)),
				Name:   param.Name,
				Value:  valExpr,
				Pos:    l.pos(param.Start),
			})
		}
	}

	if cls.BaseClass != 0 {
		if ctor != nil && ctor.Body != nil {
			superIdx := -1
			for i := range ctor.Body.Children {
				if isSuperCallStmt(&ctor.Body.Children[i]) {
					superIdx = i
					break
				}
			}
			if superIdx >= 0 {
				for i := 0; i < superIdx; i++ {
					stmts, err := l.statement(&ctor.Body.Children[i], sc)
					if err != nil {
						return nil, err
					}
					body = append(body, stmts...)
				}
				superStmts, err := l.lowerGenericBaseSuperInit(cls, &ctor.Body.Children[superIdx].Children[0], sc)
				if err != nil {
					return nil, err
				}
				body = append(body, superStmts...)
				fieldStmts, err := l.lowerInstanceFieldInits(cls, sc)
				if err != nil {
					return nil, err
				}
				body = append(body, fieldStmts...)
				for i := superIdx + 1; i < len(ctor.Body.Children); i++ {
					stmts, err := l.statement(&ctor.Body.Children[i], sc)
					if err != nil {
						return nil, err
					}
					body = append(body, stmts...)
				}
			} else {
				fieldStmts, err := l.lowerInstanceFieldInits(cls, sc)
				if err != nil {
					return nil, err
				}
				body = append(body, fieldStmts...)
				ctorBody, err := l.blockStmts(ctor.Body, sc)
				if err != nil {
					return nil, err
				}
				body = append(body, ctorBody...)
			}
		} else if baseCls := l.classesByID[cls.BaseClass]; baseCls != nil {
			baseSubst := l.ancestorClassSubst(cls, baseCls.ID, l.types.subst)
			initInst, err := l.instantiateBaseClassInit(cls, baseCls, baseSubst, instTypeID, start)
			if err != nil {
				return nil, err
			}
			allArgs := []nir.Expr{*l.thisExpr(start)}
			for i := 1; i < len(initInst.fn.Params); i++ {
				p := initInst.fn.Params[i]
				fn.Params = append(fn.Params, p)
				allArgs = append(allArgs, nir.Expr{Op: nir.OpParam, Name: p.Name, Pos: l.pos(start)})
			}
			body = append(body, nir.Stmt{
				Op:    nir.OpDiscard,
				Value: &nir.Expr{Op: nir.OpCall, Function: initInst.name, Args: allArgs, Pos: l.pos(start)},
				Pos:   l.pos(start),
			})
			fieldStmts, err := l.lowerInstanceFieldInits(cls, sc)
			if err != nil {
				return nil, err
			}
			body = append(body, fieldStmts...)
		}
	} else {
		fieldStmts, err := l.lowerInstanceFieldInits(cls, sc)
		if err != nil {
			return nil, err
		}
		body = append(body, fieldStmts...)

		if ctor != nil && ctor.Body != nil {
			ctorBody, err := l.blockStmts(ctor.Body, sc)
			if err != nil {
				return nil, err
			}
			body = append(body, ctorBody...)
		}
	}

	if !nir.BlockReturns(body) {
		body = append(body, nir.Stmt{
			Op:    nir.OpReturn,
			Value: localExpr(thisName, l.pos(start)),
			Pos:   l.pos(start),
		})
	}
	fn.Body = body
	l.finishDebugFunction()
	return fn, nil
}

// lowerVirtualDispatch 为继承树中被覆写或声明为 abstract 的实例方法生成受控虚分派函数：
// 按 $this.$classId 静态分支到最派生具体实现，零 reflect / 零 unsafe。
func (l *lowerer) lowerVirtualDispatch(rootCls *frontend.Declaration, methodKey, vcallName string) (*nir.Function, error) {
	accessor, methodName := parseVirtualMethodKey(methodKey)
	l.currentModule = rootCls.Module
	if snapshot := l.snapshots[rootCls.Module]; snapshot != nil {
		l.snapshot = snapshot
	}
	instTypeID, err := l.classObjTypeID(rootCls)
	if err != nil {
		return nil, err
	}
	// 找到基类侧（最顶层）声明的签名作为 vcall 统一签名
	var sigMeth *frontend.Declaration
	for _, cid := range l.classSubtree[rootCls.ID] {
		var m *frontend.Declaration
		if accessor != "" {
			m = l.findClassAccessor(cid, methodName, accessor, false)
		} else {
			m = l.findClassMethod(cid, methodName, false)
		}
		if m != nil {
			sigMeth = m
			break
		}
	}
	if sigMeth == nil || sigMeth.Result == nil {
		return nil, nil
	}
	resultID, err := l.types.id(sigMeth.Result)
	if err != nil {
		return nil, err
	}
	fn := &nir.Function{
		Name:   vcallName,
		Result: resultID,
		Pos:    l.pos(sigMeth.Start),
	}
	l.beginDebugFunction(vcallName)
	sc := l.rootScope(sigMeth.Start, sigMeth.Length)
	thisName := "$this"
	fn.Params = append(fn.Params, nir.Param{Name: thisName, Type: instTypeID, Pos: l.pos(sigMeth.Start)})
	var forwardParams []nir.Expr
	forwardParams = append(forwardParams, nir.Expr{Op: nir.OpParam, Name: thisName, Pos: l.pos(sigMeth.Start)})
	for i, pid := range sigMeth.Parameters {
		param, ok := l.facts.Declaration(pid)
		if !ok || param.Type == nil {
			continue
		}
		paramID, err := l.types.id(param.Type)
		if err != nil {
			return nil, err
		}
		if param.HasDefault {
			paramID = l.types.unionWithUndefined(paramID)
		}
		pName := fmt.Sprintf("$vp%d", i)
		fn.Params = append(fn.Params, nir.Param{Name: pName, Type: paramID, Pos: l.pos(param.Start)})
		forwardParams = append(forwardParams, nir.Expr{Op: nir.OpParam, Name: pName, Pos: l.pos(param.Start)})
	}

	// 收集所有非抽象类对应的最近具体实现
	type dispatchCase struct {
		classID  int
		implName string
	}
	var cases []dispatchCase
	for _, cid := range l.classSubtree[rootCls.ID] {
		c := l.classesByID[cid]
		if c == nil || c.Abstract {
			continue
		}
		var implCls, implMeth *frontend.Declaration
		if accessor != "" {
			implCls, implMeth = l.findConcreteAccessorChain(cid, methodName, accessor)
		} else {
			implCls, implMeth = l.findConcreteMethodChain(cid, methodName)
		}
		if implCls == nil || implMeth == nil {
			continue
		}
		cases = append(cases, dispatchCase{
			classID:  cid,
			implName: l.classMethodName(implCls, implMeth),
		})
	}
	if len(cases) == 0 {
		l.finishDebugFunction()
		return nil, nil
	}

	makeCallStmt := func(target string) []nir.Stmt {
		callExpr := &nir.Expr{
			Op:       nir.OpCall,
			Function: target,
			Args:     forwardParams,
			Pos:      l.pos(sigMeth.Start),
		}
		if resultID == nir.TypeVoid {
			return []nir.Stmt{
				{Op: nir.OpDiscard, Value: callExpr, Pos: l.pos(sigMeth.Start)},
				{Op: nir.OpReturn, Pos: l.pos(sigMeth.Start)},
			}
		}
		return []nir.Stmt{{Op: nir.OpReturn, Value: callExpr, Pos: l.pos(sigMeth.Start)}}
	}

	cidTmp := l.tempName()
	body := []nir.Stmt{
		l.emitTemp(sc, cidTmp, &nir.Expr{
			Op:      nir.OpField,
			Name:    "$classId",
			Operand: &nir.Expr{Op: nir.OpParam, Name: thisName, Pos: l.pos(sigMeth.Start)},
			Pos:     l.pos(sigMeth.Start),
		}, l.pos(sigMeth.Start), nir.TypeNumber),
	}
	for i := 0; i < len(cases)-1; i++ {
		dc := cases[i]
		body = append(body, nir.Stmt{
			Op: nir.OpIf,
			Cond: &nir.Expr{
				Op:       nir.OpCompare,
				Operator: "===",
				Left:     localExpr(cidTmp, l.pos(sigMeth.Start)),
				Right:    numberExpr(float64(dc.classID), l.pos(sigMeth.Start)),
				Pos:      l.pos(sigMeth.Start),
			},
			Then: makeCallStmt(dc.implName),
			Pos:  l.pos(sigMeth.Start),
		})
	}
	// 最后一条分支直接执行兜底，保证 NIR BlockReturns 完备。
	body = append(body, makeCallStmt(cases[len(cases)-1].implName)...)
	fn.Body = body
	l.finishDebugFunction()
	return fn, nil
}

// lowerClassMethod 将类的实例方法或静态方法降级为具名 NIR 函数。
func (l *lowerer) lowerClassMethod(cls, meth *frontend.Declaration) (*nir.Function, error) {
	return l.lowerClassMethodNamed(cls, meth, l.classMethodName(cls, meth))
}

func (l *lowerer) lowerClassMethodNamed(cls, meth *frontend.Declaration, fnName string) (*nir.Function, error) {
	return l.lowerClassMethodNamedWithThis(cls, meth, fnName, 0)
}

func (l *lowerer) lowerClassMethodNamedWithThis(cls, meth *frontend.Declaration, fnName string, overrideThisType int) (*nir.Function, error) {
	l.loops = nil
	l.nextLoopLabels = nil
	l.currentModule = cls.Module
	if snapshot := l.snapshots[cls.Module]; snapshot != nil {
		l.snapshot = snapshot
	}
	if meth.Result == nil {
		return nil, l.fail(meth.Start, "lower.bad-type", "方法 %s.%s 缺少返回类型摘要", cls.Name, meth.Name)
	}
	if meth.Body == nil {
		return nil, l.fail(meth.Start, "lower.missing-body", "方法 %s.%s 缺少方法体", cls.Name, meth.Name)
	}
	l.collectBoxedDecls(meth.Body)
	resultID, err := l.types.id(meth.Result)
	if err != nil {
		return nil, l.fail(meth.Start, "lower.bad-type", "方法 %s.%s 返回类型：%v", cls.Name, meth.Name, err)
	}
	instTypeID := overrideThisType
	if instTypeID == 0 {
		instTypeID, err = l.classObjTypeID(cls)
		if err != nil {
			return nil, l.fail(cls.Start, "lower.bad-type", "类 %q 实例类型：%v", cls.Name, err)
		}
	}
	l.reserved[fnName] = true
	fn := &nir.Function{
		Name:   fnName,
		Result: resultID,
		Async:  meth.Async,
		Pos:    l.pos(meth.Start),
	}
	bodyResult := resultID
	genElemID := 0
	genResultID := resultID
	if meth.Generator && meth.Async {
		genObjID, elemID, ok := l.types.asyncGeneratorElemID(resultID)
		if !ok {
			return nil, l.fail(meth.Start, "lower.bad-type", "异步生成器方法 %s.%s 返回类型必须是 AsyncGenerator<T>", cls.Name, meth.Name)
		}
		genElemID = elemID
		genResultID = genObjID
		bodyResult = nir.TypeVoid
	} else if meth.Generator {
		elemID, ok := l.types.generatorElemID(resultID)
		if !ok {
			return nil, l.fail(meth.Start, "lower.bad-type", "生成器方法 %s.%s 返回类型必须是 Generator<T>", cls.Name, meth.Name)
		}
		genElemID = elemID
		bodyResult = nir.TypeVoid
	} else if meth.Async {
		pDef := l.types.promiseDef(resultID)
		if pDef == nil {
			return nil, l.fail(meth.Start, "lower.bad-type", "async 方法 %s.%s 返回类型必须是 Promise<T>", cls.Name, meth.Name)
		}
		bodyResult = pDef.Element
	}
	l.beginDebugFunction(fnName)
	sc := l.rootScope(meth.Start, meth.Length)
	sc.params = make(map[int]string, len(meth.Parameters))

	savedClass, savedStatic, savedCtor := l.currentClass, l.inStaticMethod, l.inConstructor
	savedThisName, savedThisParam, savedThisType := l.thisName, l.thisIsParam, l.thisType
	savedResult, savedAsync := l.result, l.inAsync
	l.currentClass = cls.ID
	l.inStaticMethod = meth.Static
	l.inConstructor = false
	if !meth.Static {
		thisName := "$this"
		l.reserved[thisName] = true
		fn.Params = append(fn.Params, nir.Param{Name: thisName, Type: instTypeID, Pos: l.pos(meth.Start)})
		l.addDebugLocal(sc, thisName, "this", nir.DebugLocalParameter, instTypeID, l.pos(meth.Start), false)
		l.thisName = thisName
		l.thisIsParam = true
		l.thisType = instTypeID
	} else {
		l.thisName = ""
		l.thisIsParam = false
		l.thisType = 0
	}
	l.result = bodyResult
	l.inAsync = meth.Async
	defer func() {
		l.currentClass, l.inStaticMethod, l.inConstructor = savedClass, savedStatic, savedCtor
		l.thisName, l.thisIsParam, l.thisType = savedThisName, savedThisParam, savedThisType
		l.result, l.inAsync = savedResult, savedAsync
	}()

	type paramEntry struct {
		decl    *frontend.Declaration
		rawName string
		rawType int
		valType int
	}
	entries := make([]paramEntry, 0, len(meth.Parameters))
	for _, id := range meth.Parameters {
		param, ok := l.facts.Declaration(id)
		if !ok || param.Kind != frontend.DeclParameter {
			return nil, l.fail(meth.Start, "lower.unknown-param", "方法 %s.%s 参数 ID %d 不存在", cls.Name, meth.Name, id)
		}
		paramID, err := l.types.id(param.Type)
		if err != nil {
			return nil, l.fail(param.Start, "lower.bad-type", "参数 %q：%v", param.Name, err)
		}
		rawName := param.Name
		rawType := paramID
		if param.HasDefault {
			rawName = l.uniqueRawParamName(param.Name)
			rawType = l.types.unionWithUndefined(paramID)
		}
		fn.Params = append(fn.Params, nir.Param{Name: rawName, Type: rawType, Pos: l.pos(param.Start)})
		if !param.HasDefault && param.Pattern == nil {
			sc.params[id] = rawName
		}
		l.addDebugLocal(sc, rawName, param.Name, nir.DebugLocalParameter, rawType, l.pos(param.Start), false)
		entries = append(entries, paramEntry{decl: param, rawName: rawName, rawType: rawType, valType: paramID})
	}

	savedGen, savedGenBuf, savedGenElem, savedGenRes := l.inGenerator, l.genBufName, l.genElemType, l.genResultType
	l.inGenerator = meth.Generator
	l.genElemType = genElemID
	l.genResultType = genResultID
	defer func() {
		l.inGenerator, l.genBufName, l.genElemType, l.genResultType = savedGen, savedGenBuf, savedGenElem, savedGenRes
	}()

	var prologue []nir.Stmt
	if meth.Generator {
		bufName, bufStmt := l.emitGeneratorPrologue(sc, genElemID, meth.Start)
		l.genBufName = bufName
		prologue = append(prologue, bufStmt)
	}
	for _, pe := range entries {
		param := pe.decl
		var valExpr *nir.Expr
		if param.HasDefault {
			targetName := param.Name
			if param.Pattern != nil {
				targetName = l.tempName()
			}
			stmts, err := l.lowerDefaultParamPrologue(pe.rawName, pe.rawType, pe.valType, param.Body, targetName, param.Name, sc, param.Start)
			if err != nil {
				return nil, err
			}
			prologue = append(prologue, stmts...)
			if param.Pattern == nil {
				sc.define(param.ID, targetName, false)
			}
			valExpr = localExpr(targetName, l.pos(param.Start))
		} else {
			valExpr = &nir.Expr{Op: nir.OpParam, Name: pe.rawName, Pos: l.pos(param.Start)}
		}
		if param.Pattern != nil {
			bindStmts, err := l.lowerBindingPattern(param.Pattern, valExpr, pe.valType, sc)
			if err != nil {
				return nil, err
			}
			prologue = append(prologue, bindStmts...)
		}
	}

	var body []nir.Stmt
	if meth.Generator {
		body, err = l.blockStmts(meth.Body, sc)
		if err != nil {
			return nil, err
		}
		if !nir.BlockReturns(body) {
			body = append(body, l.emitGeneratorReturn(sc, meth.Start)...)
		}
	} else {
		body, err = l.block(meth.Body, sc, bodyResult)
		if err != nil {
			return nil, err
		}
	}
	fn.Body = append(prologue, body...)
	l.finishDebugFunction()
	return fn, nil
}

// initClassStatics 在模块初始化体中按声明顺序执行类的静态字段初始化与 static {} 代码块。
func (l *lowerer) initClassStatics(cls *frontend.Declaration, sc *scope) ([]nir.Stmt, error) {
	savedClass, savedStatic := l.currentClass, l.inStaticMethod
	l.currentClass = cls.ID
	l.inStaticMethod = true
	defer func() {
		l.currentClass, l.inStaticMethod = savedClass, savedStatic
	}()

	var out []nir.Stmt
	useClassVal := l.classUsesClassValStatics(cls)
	var classValGlobal string
	if useClassVal {
		var err error
		classValGlobal, err = l.ensureClassValGlobal(cls, nil)
		if err != nil {
			return nil, err
		}
	}
	for _, m := range l.classMembers[cls.ID] {
		switch m.Kind {
		case frontend.DeclStaticField:
			if m.Body != nil {
				wantID, err := l.valueTypeID(m.Type)
				if err != nil {
					return nil, l.fail(m.Start, "lower.bad-type", "静态字段 %s.%s：%v", cls.Name, m.Name, err)
				}
				l.collectBoxedDecls(m.Body)
				val, pre, err := l.valueAs(m.Body, wantID, "静态字段 "+cls.Name+"."+m.Name, sc, 1)
				if err != nil {
					return nil, err
				}
				out = append(out, pre...)
				if useClassVal {
					out = append(out, nir.Stmt{
						Op:     nir.OpSetField,
						Object: &nir.Expr{Op: nir.OpGlobal, Name: classValGlobal, Pos: l.pos(m.Start)},
						Name:   m.Name,
						Value:  val,
						Pos:    l.pos(m.Start),
					})
				} else {
					out = append(out, nir.Stmt{
						Op:    nir.OpSetGlobal,
						Name:  l.globals[m.ID],
						Value: val,
						Pos:   l.pos(m.Start),
					})
				}
			}
			l.initializedGlobals[m.ID] = true
		case frontend.DeclStaticBlock:
			if m.Body == nil {
				continue
			}
			savedInInit, savedResult := l.inInit, l.result
			l.inInit = false
			l.result = nir.TypeVoid
			l.collectBoxedDecls(m.Body)
			stmts, err := l.blockStmts(m.Body, l.childScope(sc, nir.DebugScopeBranch, m.Body))
			l.inInit, l.result = savedInInit, savedResult
			if err != nil {
				return nil, err
			}
			out = append(out, stmts...)
		}
	}
	return out, nil
}

// resolveClassRef 解析指向类本身的节点（Identifier、命名空间 PropertyAccessExpression 或静态方法内的 ThisKeyword）。
func (l *lowerer) resolveClassRef(n *frontend.Node) (*frontend.Declaration, bool) {
	if n == nil {
		return nil, false
	}
	if n.Kind == "ThisKeyword" && l.currentClass != 0 && l.inStaticMethod {
		cls, ok := l.classesByID[l.currentClass]
		return cls, ok
	}
	if n.Kind == "Identifier" && n.Target != 0 {
		cls, ok := l.classesByID[n.Target]
		if ok && l.classExprIDs[cls.ID] {
			return nil, false
		}
		return cls, ok
	}
	if n.Kind == "PropertyAccessExpression" && n.Target != 0 {
		cls, ok := l.classesByID[n.Target]
		return cls, ok
	}
	return nil, false
}

// lowerClassNew 将 new ClassName(args...) 降级为对构造器函数的直接调用；
// 若目标为动态构造器值（TypeKindConstructor），则转交 lowerDynamicConstruct 生成 OpConstruct。
func (l *lowerer) lowerClassNew(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	callee := &n.Children[0]
	cls, ok := l.resolveClassRef(callee)
	if !ok {
		return l.lowerDynamicConstruct(n, sc, depth)
	}
	if cls.Abstract {
		return nil, nil, l.fail(n.Start, "lower.abstract-instantiation", "不能实例化抽象类 %q", cls.Name)
	}
	args := n.Children[1:]
	ctor := l.findClassConstructorChain(cls.ID)
	if len(cls.TypeParams) > 0 {
		subst, typeIDs, err := l.resolveGenericClassSubst(cls, n.Type, ctor, args, n.Start)
		if err != nil {
			return nil, nil, err
		}
		inst, err := l.instantiateClassCtor(cls, subst, typeIDs, n.Start)
		if err != nil {
			return nil, nil, err
		}
		if ctor == nil {
			if len(args) != 0 {
				return nil, nil, l.fail(n.Start, "lower.bad-arity", "new %s 不需要参数，收到 %d 个", cls.Name, len(args))
			}
			return &nir.Expr{Op: nir.OpCall, Function: inst.name, Pos: l.pos(n.Start)}, nil, nil
		}
		paramIDs := make([]int, len(inst.fn.Params))
		for i := range inst.fn.Params {
			paramIDs[i] = inst.fn.Params[i].Type
		}
		exprs, pre, err := l.callArguments(args, paramIDs, sc, depth)
		if err != nil {
			return nil, nil, err
		}
		return &nir.Expr{Op: nir.OpCall, Function: inst.name, Args: exprs, Pos: l.pos(n.Start)}, pre, nil
	}
	if ctor == nil {
		if l.classIsError[cls.ID] {
			msgType := l.types.unionWithUndefined(nir.TypeString)
			if len(args) == 0 {
				tmp := l.tempName()
				l.addTempBinding(sc, tmp, msgType, l.pos(n.Start))
				pre := []nir.Stmt{{
					Op:    nir.OpWrap,
					Name:  tmp,
					Type:  msgType,
					Value: &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(n.Start)},
					Pos:   l.pos(n.Start),
				}}
				return &nir.Expr{
					Op:       nir.OpCall,
					Function: l.classCtorName(cls),
					Args:     []nir.Expr{*localExpr(tmp, l.pos(n.Start))},
					Pos:      l.pos(n.Start),
				}, pre, nil
			}
			msgVal, pre, err := l.valueAs(&args[0], msgType, "new "+cls.Name+" 的消息参数", sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			return &nir.Expr{
				Op:       nir.OpCall,
				Function: l.classCtorName(cls),
				Args:     []nir.Expr{*msgVal},
				Pos:      l.pos(n.Start),
			}, pre, nil
		}
		if len(args) != 0 {
			return nil, nil, l.fail(n.Start, "lower.bad-arity", "new %s 不需要参数，收到 %d 个", cls.Name, len(args))
		}
		return &nir.Expr{
			Op:       nir.OpCall,
			Function: l.classCtorName(cls),
			Pos:      l.pos(n.Start),
		}, nil, nil
	}
	exprs, pre, err := l.lowerCallableArgs(ctor, args, sc, depth, n.Start)
	if err != nil {
		return nil, nil, err
	}
	return &nir.Expr{
		Op:       nir.OpCall,
		Function: l.classCtorName(cls),
		Args:     exprs,
		Pos:      l.pos(n.Start),
	}, pre, nil
}

// lowerCallableArgs 按函数/构造器/方法的声明形参表（含默认、可选与剩余参数）降低实参。
func (l *lowerer) lowerCallableArgs(decl *frontend.Declaration, args []frontend.Node, sc *scope, depth int, offset int) ([]nir.Expr, []nir.Stmt, error) {
	paramIDs := make([]int, 0, len(decl.Parameters))
	hasDefault := make([]bool, len(decl.Parameters))
	optional := make([]bool, len(decl.Parameters))
	restIdx := -1
	for i, pid := range decl.Parameters {
		param, ok := l.facts.Declaration(pid)
		if !ok || param.Type == nil {
			return nil, nil, l.fail(offset, "lower.unknown-param", "参数 ID %d 缺少类型摘要", pid)
		}
		paramID, err := l.types.id(param.Type)
		if err != nil {
			return nil, nil, l.fail(offset, "lower.bad-type", "参数 %q：%v", param.Name, err)
		}
		if param.HasDefault {
			paramID = l.types.unionWithUndefined(paramID)
			hasDefault[i] = true
		}
		optional[i] = param.Optional
		if param.Rest {
			restIdx = i
		}
		paramIDs = append(paramIDs, paramID)
	}
	return l.lowerCallWithDefaultsAndRest(args, paramIDs, hasDefault, optional, restIdx, sc, depth, offset)
}

// findInstanceClassMethod 按接收者表达式定位实例方法所属的类与方法声明（沿继承链查找）。
func (l *lowerer) findInstanceClassMethod(callNode, base *frontend.Node, methodName string) (*frontend.Declaration, *frontend.Declaration) {
	if base.Kind == "ThisKeyword" && l.currentClass != 0 && !l.inStaticMethod {
		if cls, m := l.findClassMethodChain(l.currentClass, methodName, false); cls != nil && m != nil {
			return cls, m
		}
	}
	if base.Type == nil {
		return nil, nil
	}
	resolved := l.facts.ResolveType(base.Type)
	if len(l.types.subst) > 0 && l.facts.ContainsTypeParameter(resolved) {
		if sub, err := l.substituteCurrent(resolved); err == nil && sub != nil {
			resolved = l.facts.ResolveType(sub)
		}
	}
	if resolved.Kind != frontend.KindObject || resolved.Name == "" {
		return nil, nil
	}
	candidates := l.classByName[resolved.Name]
	var matchedCls *frontend.Declaration
	var matchedMeth *frontend.Declaration
	matchCount := 0
	for _, cls := range candidates {
		if ownerCls, m := l.findClassMethodChain(cls.ID, methodName, false); ownerCls != nil && m != nil {
			matchedCls = ownerCls
			matchedMeth = m
			matchCount++
		}
	}
	if matchCount == 1 {
		return matchedCls, matchedMeth
	}
	if matchCount > 1 {
		targetMod := l.currentModule
		for _, c := range l.facts.Calls {
			if c.Start == callNode.Start && c.CalleeName == methodName && c.CalleeModule != "" {
				targetMod = c.CalleeModule
				break
			}
		}
		for _, cls := range candidates {
			if cls.Module == targetMod {
				if ownerCls, m := l.findClassMethodChain(cls.ID, methodName, false); ownerCls != nil && m != nil {
					return ownerCls, m
				}
			}
		}
	}
	return matchedCls, matchedMeth
}

// tryClassMethodCall 尝试将 PropertyAccessExpression 调用降级为 super.m(...)、类静态方法或实例方法（含虚分派）调用。
func (l *lowerer) tryClassMethodCall(n, callee *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || len(callee.Children) != 1 || callee.Name == "" {
		return nil, nil, false, nil
	}
	base := &callee.Children[0]
	args := n.Children[1:]

	// 0. super.method(...) 静态祖先分派（绕过 $vcall$）
	if base.Kind == "SuperKeyword" {
		if l.currentClass == 0 || l.inStaticMethod {
			return nil, nil, true, l.fail(n.Start, "lower.unsupported-expr", "super.%s(...) 不在实例方法或构造器作用域内", callee.Name)
		}
		curCls := l.classesByID[l.currentClass]
		if curCls == nil || curCls.BaseClass == 0 {
			return nil, nil, true, l.fail(n.Start, "lower.unknown-callee", "当前类没有可分派的基类方法 %q", callee.Name)
		}
		ancCls, ancMeth := l.findConcreteMethodChain(curCls.BaseClass, callee.Name)
		if ancCls == nil || ancMeth == nil {
			return nil, nil, true, l.fail(n.Start, "lower.unknown-callee", "基类链上没有具体方法实现 %q", callee.Name)
		}
		if len(ancCls.TypeParams) > 0 || len(ancMeth.TypeParams) > 0 {
			subst, typeIDs, err := l.resolveInheritedMethodSubst(curCls, ancCls, ancMeth, nil, args, n.Type, n.Start)
			if err != nil {
				return nil, nil, true, err
			}
			inst, err := l.instantiateClassMethodOnRecv(curCls, ancCls, ancMeth, subst, l.thisType, typeIDs, n.Start)
			if err != nil {
				return nil, nil, true, err
			}
			paramIDs := make([]int, len(inst.fn.Params)-1)
			for i := 1; i < len(inst.fn.Params); i++ {
				paramIDs[i-1] = inst.fn.Params[i].Type
			}
			argExprs, argPre, err := l.callArguments(args, paramIDs, sc, depth)
			if err != nil {
				return nil, nil, true, err
			}
			allArgs := make([]nir.Expr, 0, len(argExprs)+1)
			allArgs = append(allArgs, *l.thisExpr(base.Start))
			allArgs = append(allArgs, argExprs...)
			return &nir.Expr{Op: nir.OpCall, Function: inst.name, Args: allArgs, Pos: l.pos(n.Start)}, argPre, true, nil
		}
		argExprs, argPre, err := l.lowerCallableArgs(ancMeth, args, sc, depth, n.Start)
		if err != nil {
			return nil, nil, true, err
		}
		allArgs := make([]nir.Expr, 0, len(argExprs)+1)
		allArgs = append(allArgs, *l.thisExpr(base.Start))
		allArgs = append(allArgs, argExprs...)
		callExpr := &nir.Expr{
			Op:       nir.OpCall,
			Function: l.classMethodName(ancCls, ancMeth),
			Args:     allArgs,
			Pos:      l.pos(n.Start),
		}
		res, outPre, err := l.coerceCallResult(n, ancMeth, callExpr, argPre, sc)
		return res, outPre, true, err
	}

	// 1. 静态方法调用（支持继承的静态方法与泛型静态方法）
	if cls, ok := l.resolveClassRef(base); ok {
		if ownerCls, meth := l.findClassMethodChain(cls.ID, callee.Name, true); ownerCls != nil && meth != nil {
			if len(ownerCls.TypeParams) > 0 || len(meth.TypeParams) > 0 {
				subst, typeIDs, err := l.resolveGenericMethodSubst(ownerCls, meth, nil, args, n.Type, n.Start)
				if err != nil {
					return nil, nil, true, err
				}
				inst, err := l.instantiateClassMethod(ownerCls, meth, subst, typeIDs, n.Start)
				if err != nil {
					return nil, nil, true, err
				}
				paramIDs := make([]int, len(inst.fn.Params))
				for i := range inst.fn.Params {
					paramIDs[i] = inst.fn.Params[i].Type
				}
				exprs, pre, err := l.callArguments(args, paramIDs, sc, depth)
				if err != nil {
					return nil, nil, true, err
				}
				return &nir.Expr{Op: nir.OpCall, Function: inst.name, Args: exprs, Pos: l.pos(n.Start)}, pre, true, nil
			}
			exprs, pre, err := l.lowerCallableArgs(meth, args, sc, depth, n.Start)
			if err != nil {
				return nil, nil, true, err
			}
			callExpr := &nir.Expr{
				Op:       nir.OpCall,
				Function: l.classMethodName(ownerCls, meth),
				Args:     exprs,
				Pos:      l.pos(n.Start),
			}
			res, outPre, err := l.coerceCallResult(n, meth, callExpr, pre, sc)
			return res, outPre, true, err
		}
		return nil, nil, false, nil
	}

	// 2. 实例方法调用（支持协议约束泛型接收者、泛型类方法、泛型方法与受控 $vcall$ 分派）
	var resolvedBase *frontend.Type
	if base.Type != nil {
		resolvedBase = l.facts.ResolveType(base.Type)
		if len(l.types.subst) > 0 && l.facts.ContainsTypeParameter(resolvedBase) {
			if sub, err := l.substituteCurrent(resolvedBase); err == nil && sub != nil {
				resolvedBase = l.facts.ResolveType(sub)
			}
		}
		if resolvedBase.Kind == frontend.KindObject {
			for i := range resolvedBase.Properties {
				if resolvedBase.Properties[i].Name == callee.Name {
					return nil, nil, false, nil
				}
			}
		}
	}
	cls, meth := l.findInstanceClassMethod(n, base, callee.Name)
	if cls == nil || meth == nil {
		return nil, nil, false, nil
	}
	if len(cls.TypeParams) > 0 || len(meth.TypeParams) > 0 {
		recvCls := l.resolveReceiverClass(base, resolvedBase)
		var inst *genericInstance
		if recvCls != nil && recvCls.ID != cls.ID {
			recvTypeID := 0
			if base.Kind == "ThisKeyword" && l.thisType != 0 {
				recvTypeID = l.thisType
			} else if resolvedBase != nil {
				var err error
				recvTypeID, err = l.types.id(resolvedBase)
				if err != nil {
					return nil, nil, true, err
				}
			}
			subst, typeIDs, err := l.resolveInheritedMethodSubst(recvCls, cls, meth, resolvedBase, args, n.Type, n.Start)
			if err != nil {
				return nil, nil, true, err
			}
			inst, err = l.instantiateClassMethodOnRecv(recvCls, cls, meth, subst, recvTypeID, typeIDs, n.Start)
			if err != nil {
				return nil, nil, true, err
			}
		} else {
			subst, typeIDs, err := l.resolveGenericMethodSubst(cls, meth, resolvedBase, args, n.Type, n.Start)
			if err != nil {
				return nil, nil, true, err
			}
			inst, err = l.instantiateClassMethod(cls, meth, subst, typeIDs, n.Start)
			if err != nil {
				return nil, nil, true, err
			}
		}
		instTypeID := inst.fn.Params[0].Type
		recvVal, recvPre, err := l.expr(base, sc, depth+1)
		if err != nil {
			return nil, nil, true, err
		}
		recvName := l.tempName()
		pre := append(recvPre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), instTypeID))
		paramIDs := make([]int, len(inst.fn.Params)-1)
		hasDefault := make([]bool, len(meth.Parameters))
		optional := make([]bool, len(meth.Parameters))
		restIdx := -1
		for i := 1; i < len(inst.fn.Params); i++ {
			paramIDs[i-1] = inst.fn.Params[i].Type
		}
		for i, pid := range meth.Parameters {
			if p, ok := l.facts.Declaration(pid); ok {
				hasDefault[i] = p.HasDefault
				optional[i] = p.Optional
				if p.Rest {
					restIdx = i
				}
			}
		}
		argExprs, argPre, err := l.lowerCallWithDefaultsAndRest(args, paramIDs, hasDefault, optional, restIdx, sc, depth, n.Start)
		if err != nil {
			return nil, nil, true, err
		}
		pre = append(pre, argPre...)
		allArgs := make([]nir.Expr, 0, len(argExprs)+1)
		allArgs = append(allArgs, *localExpr(recvName, l.pos(base.Start)))
		allArgs = append(allArgs, argExprs...)
		return &nir.Expr{Op: nir.OpCall, Function: inst.name, Args: allArgs, Pos: l.pos(n.Start)}, pre, true, nil
	}
	instTypeID, err := l.classObjTypeID(cls)
	if err != nil {
		return nil, nil, true, l.fail(base.Start, "lower.bad-type", "方法接收者类型：%v", err)
	}
	recvVal, recvPre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	recvName := l.tempName()
	pre := append(recvPre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), instTypeID))
	argExprs, argPre, err := l.lowerCallableArgs(meth, args, sc, depth, n.Start)
	if err != nil {
		return nil, nil, true, err
	}
	pre = append(pre, argPre...)
	allArgs := make([]nir.Expr, 0, len(argExprs)+1)
	allArgs = append(allArgs, *localExpr(recvName, l.pos(base.Start)))
	allArgs = append(allArgs, argExprs...)

	targetFn := l.classMethodName(cls, meth)
	if rootID := l.classRoot[cls.ID]; rootID != 0 {
		if vName, isVirt := l.virtualMethods[rootID][meth.Name]; isVirt {
			targetFn = vName
		}
	}
	callExpr := &nir.Expr{
		Op:       nir.OpCall,
		Function: targetFn,
		Args:     allArgs,
		Pos:      l.pos(n.Start),
	}
	res, outPre, err := l.coerceCallResult(n, meth, callExpr, pre, sc)
	return res, outPre, true, err
}

type staticFieldTarget struct {
	globalName     string
	classValGlobal string
	fieldName      string
	wantID         int
}

func (t staticFieldTarget) readExpr(pos *nir.Pos) *nir.Expr {
	if t.classValGlobal != "" {
		return &nir.Expr{
			Op:      nir.OpField,
			Name:    t.fieldName,
			Operand: &nir.Expr{Op: nir.OpGlobal, Name: t.classValGlobal, Pos: pos},
			Pos:     pos,
		}
	}
	return &nir.Expr{Op: nir.OpGlobal, Name: t.globalName, Pos: pos}
}

func (t staticFieldTarget) writeStmt(val *nir.Expr, pos *nir.Pos) nir.Stmt {
	if t.classValGlobal != "" {
		return nir.Stmt{
			Op:     nir.OpSetField,
			Object: &nir.Expr{Op: nir.OpGlobal, Name: t.classValGlobal, Pos: pos},
			Name:   t.fieldName,
			Value:  val,
			Pos:    pos,
		}
	}
	return nir.Stmt{Op: nir.OpSetGlobal, Name: t.globalName, Value: val, Pos: pos}
}

// tryStaticFieldRead 尝试将 Foo.field 或静态方法内 this.field 降级为 OpGlobal 或一等类描述符 OpField（支持继承静态字段）。
func (l *lowerer) tryStaticFieldRead(n *frontend.Node) (*nir.Expr, bool, error) {
	if n.Kind != "PropertyAccessExpression" || n.Op == "?." || len(n.Children) != 1 || n.Name == "" {
		return nil, false, nil
	}
	cls, ok := l.resolveClassRef(&n.Children[0])
	if !ok {
		return nil, false, nil
	}
	ownerCls, sf := l.findClassStaticFieldChain(cls.ID, n.Name)
	if ownerCls == nil || sf == nil {
		return nil, false, nil
	}
	if l.classUsesClassValStatics(ownerCls) {
		cvGlobal, err := l.ensureClassValGlobal(ownerCls, nil)
		if err != nil {
			return nil, true, err
		}
		pos := l.pos(n.Start)
		return &nir.Expr{
			Op:      nir.OpField,
			Name:    sf.Name,
			Operand: &nir.Expr{Op: nir.OpGlobal, Name: cvGlobal, Pos: pos},
			Pos:     pos,
		}, true, nil
	}
	gName, ok := l.globals[sf.ID]
	if !ok {
		return nil, true, l.fail(n.Start, "lower.unknown-name", "静态字段 %s.%s 未登记全局槽位", ownerCls.Name, sf.Name)
	}
	return &nir.Expr{Op: nir.OpGlobal, Name: gName, Pos: l.pos(n.Start)}, true, nil
}

// resolveStaticFieldWriteTarget 若赋值目标为类静态字段，返回其统一写入目标与值类型 ID。
func (l *lowerer) resolveStaticFieldWriteTarget(target *frontend.Node) (staticFieldTarget, bool, error) {
	if target == nil || target.Kind != "PropertyAccessExpression" || target.Op == "?." || len(target.Children) != 1 || target.Name == "" {
		return staticFieldTarget{}, false, nil
	}
	cls, ok := l.resolveClassRef(&target.Children[0])
	if !ok {
		return staticFieldTarget{}, false, nil
	}
	ownerCls, sf := l.findClassStaticFieldChain(cls.ID, target.Name)
	if ownerCls == nil || sf == nil {
		return staticFieldTarget{}, true, l.fail(target.Start, "lower.unknown-field", "类 %s 没有静态字段 %q", cls.Name, target.Name)
	}
	if !sf.Mutable {
		return staticFieldTarget{}, true, l.fail(target.Start, "lower.assign-immutable", "只读静态字段 %s.%s 不能被写入", ownerCls.Name, sf.Name)
	}
	wantID, err := l.valueTypeID(sf.Type)
	if err != nil {
		return staticFieldTarget{}, true, l.fail(target.Start, "lower.bad-type", "静态字段 %s.%s：%v", ownerCls.Name, sf.Name, err)
	}
	if l.classUsesClassValStatics(ownerCls) {
		cvGlobal, err := l.ensureClassValGlobal(ownerCls, nil)
		if err != nil {
			return staticFieldTarget{}, true, err
		}
		return staticFieldTarget{classValGlobal: cvGlobal, fieldName: sf.Name, wantID: wantID}, true, nil
	}
	gName, ok := l.globals[sf.ID]
	if !ok {
		return staticFieldTarget{}, true, l.fail(target.Start, "lower.unknown-name", "静态字段 %s.%s 未登记全局槽位", ownerCls.Name, sf.Name)
	}
	return staticFieldTarget{globalName: gName, fieldName: sf.Name, wantID: wantID}, true, nil
}

// tryErrorSubclassSetName 将自定义 Error 子类上的 `this.name = expr`（或 `e.name = expr`）降级为 OpErrorSetName。
func (l *lowerer) tryErrorSubclassSetName(n, target, rhs *frontend.Node, sc *scope) ([]nir.Stmt, bool, error) {
	if target.Kind != "PropertyAccessExpression" || target.Op == "?." || target.Name != "name" || len(target.Children) != 1 {
		return nil, false, nil
	}
	base := &target.Children[0]
	if base.Type == nil {
		return nil, false, nil
	}
	baseID, err := l.types.id(base.Type)
	if err != nil || !l.errorObjIDs[baseID] {
		return nil, false, nil
	}
	baseVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return nil, true, err
	}
	baseName := l.tempName()
	pre = append(pre, l.emitTemp(sc, baseName, baseVal, l.pos(base.Start), baseID))
	val, valPre, err := l.valueAs(rhs, nir.TypeString, "赋值右侧", sc, 1)
	if err != nil {
		return nil, true, err
	}
	pre = append(pre, valPre...)
	return append(pre, nir.Stmt{
		Op: nir.OpErrorSetName,
		Object: &nir.Expr{
			Op:      nir.OpField,
			Name:    "$err",
			Operand: localExpr(baseName, l.pos(base.Start)),
			Pos:     l.pos(target.Start),
		},
		Value: val,
		Pos:   l.pos(n.Start),
	}), true, nil
}

// lowerInstanceof 降级 `lhs instanceof RHS`：支持用户类继承树、联合类型、内置 Error 及自定义 Error 子类。
func (l *lowerer) lowerInstanceof(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) != 2 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "instanceof 需要两个操作数")
	}
	lhsNode, rhsNode := &n.Children[0], &n.Children[1]

	// 1. 解析 RHS 目标
	builtinErrName := ""
	var targetCls *frontend.Declaration
	if rhsNode.Kind == "Identifier" && nir.IsBuiltinErrorName(rhsNode.Name) && l.builtinError(rhsNode) {
		builtinErrName = rhsNode.Name
	} else if cls, ok := l.resolveClassRef(rhsNode); ok {
		targetCls = cls
	} else {
		return l.lowerDynamicInstanceOf(n, lhsNode, rhsNode, sc, depth)
	}

	// 2. 按存储形态求值并物化 LHS（避免在检查前被前端缩窄拆箱）
	lhsReadID, err := l.storageReadType(lhsNode)
	if err != nil {
		return nil, nil, l.fail(lhsNode.Start, "lower.bad-type", "instanceof 左操作数：%v", err)
	}
	lhsVal, pre, err := l.storageValue(lhsNode, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	lhsName := l.tempName()
	pre = append(pre, l.emitTemp(sc, lhsName, lhsVal, l.pos(lhsNode.Start), lhsReadID))
	lhsRef := localExpr(lhsName, l.pos(lhsNode.Start))

	// 3. 若 LHS 是联合类型，先用 OpIs 匹配对应成员，再在短路 && 右侧拆箱后检查类标签。
	if uDef := l.types.unionDef(lhsReadID); uDef != nil {
		var memberIDs []int
		for _, mID := range uDef.Members {
			if l.instanceofMemberCanMatch(mID, builtinErrName, targetCls) {
				memberIDs = append(memberIDs, mID)
			}
		}
		if len(memberIDs) == 0 {
			return boolExpr(false, l.pos(n.Start)), pre, nil
		}
		var checks []*nir.Expr
		for _, mID := range memberIDs {
			isExpr := &nir.Expr{Op: nir.OpIs, Type: mID, Operand: lhsRef, Pos: l.pos(n.Start)}
			rightScope := l.childScope(sc, nir.DebugScopePrelude, n)
			unwrappedName := l.tempName()
			l.addTempBinding(rightScope, unwrappedName, mID, l.pos(n.Start))
			rightPre := []nir.Stmt{{
				Op:    nir.OpUnwrap,
				Name:  unwrappedName,
				Type:  mID,
				Value: lhsRef,
				Pos:   l.pos(n.Start),
			}}
			innerCheck, innerPre := l.emitConcreteInstanceof(localExpr(unwrappedName, l.pos(n.Start)), mID, builtinErrName, targetCls, rightScope, n.Start)
			rightPre = append(rightPre, innerPre...)
			shortName := l.tempName()
			l.addTempBinding(sc, shortName, nir.TypeBool, l.pos(n.Start))
			pre = append(pre, nir.Stmt{
				Op:       nir.OpShort,
				Name:     shortName,
				Operator: "&&",
				Left:     isExpr,
				Right:    rightPre,
				Value:    innerCheck,
				Pos:      l.pos(n.Start),
			})
			checks = append(checks, localExpr(shortName, l.pos(n.Start)))
		}
		res, orPre := l.combineOr(checks, sc, n.Start)
		return res, append(pre, orPre...), nil
	}

	res, checkPre := l.emitConcreteInstanceof(lhsRef, lhsReadID, builtinErrName, targetCls, sc, n.Start)
	return res, append(pre, checkPre...), nil
}

// storageReadType 返回 storageValue 实际产出的存储类型 ID（例如 catch (e) 窄化后仍按 Error 存储读取）。
func (l *lowerer) storageReadType(n *frontend.Node) (int, error) {
	if n != nil && n.Kind == "Identifier" && n.Target != 0 {
		if decl, ok := l.facts.Declaration(n.Target); ok && decl.Type != nil {
			return l.types.id(decl.Type)
		}
	}
	return l.valueReadType(n)
}

func (l *lowerer) instanceofMemberCanMatch(memberID int, builtinErrName string, targetCls *frontend.Declaration) bool {
	if builtinErrName != "" {
		return l.types.isError(memberID) || l.errorObjIDs[memberID]
	}
	if targetCls == nil {
		return false
	}
	if l.classIsError[targetCls.ID] && l.types.isError(memberID) {
		return true
	}
	targetObjID, err := l.classObjTypeID(targetCls)
	return err == nil && memberID == targetObjID
}

// emitConcreteInstanceof 对已确定非联合类型的对象/Error 值生成类别标签比对表达式。
func (l *lowerer) emitConcreteInstanceof(val *nir.Expr, valID int, builtinErrName string, targetCls *frontend.Declaration, sc *scope, offset int) (*nir.Expr, []nir.Stmt) {
	pos := l.pos(offset)
	// A. RHS 是内置 Error / TypeError / RangeError / SyntaxError / ReferenceError
	if builtinErrName != "" {
		if l.types.isError(valID) {
			if builtinErrName == "Error" {
				return boolExpr(true, pos), nil
			}
			cidExpr := &nir.Expr{Op: nir.OpErrorClassID, Operand: val, Pos: pos}
			cidName := l.tempName()
			pre := []nir.Stmt{l.emitTemp(sc, cidName, cidExpr, pos, nir.TypeNumber)}
			wantIDs := []float64{builtinErrorClassIDNumber(builtinErrName)}
			for id, base := range l.classBuiltinErrorBase {
				if base == builtinErrName {
					wantIDs = append(wantIDs, float64(userErrorClassIDBase+id))
				}
			}
			sort.Float64s(wantIDs)
			expr, orPre := l.matchNumberIDs(localExpr(cidName, pos), wantIDs, sc, offset)
			return expr, append(pre, orPre...)
		}
		if l.errorObjIDs[valID] {
			if builtinErrName == "Error" {
				return boolExpr(true, pos), nil
			}
			errExpr := &nir.Expr{Op: nir.OpField, Name: "$err", Operand: val, Pos: pos}
			return l.emitConcreteInstanceof(errExpr, l.types.errorType(), builtinErrName, nil, sc, offset)
		}
		return boolExpr(false, pos), nil
	}

	// B. RHS 是用户类 targetCls
	if targetCls == nil {
		return boolExpr(false, pos), nil
	}
	// B1. LHS 是内置 Error，RHS 是自定义 Error 子类
	if l.types.isError(valID) {
		if !l.classIsError[targetCls.ID] {
			return boolExpr(false, pos), nil
		}
		cidExpr := &nir.Expr{Op: nir.OpErrorClassID, Operand: val, Pos: pos}
		cidName := l.tempName()
		pre := []nir.Stmt{l.emitTemp(sc, cidName, cidExpr, pos, nir.TypeNumber)}
		var wantIDs []float64
		for _, subID := range l.classSubtree[targetCls.ID] {
			wantIDs = append(wantIDs, float64(userErrorClassIDBase+subID))
		}
		expr, orPre := l.matchNumberIDs(localExpr(cidName, pos), wantIDs, sc, offset)
		return expr, append(pre, orPre...)
	}

	// B2. LHS 是对象类型
	targetObjID, err := l.classObjTypeID(targetCls)
	if err != nil || valID != targetObjID {
		return boolExpr(false, pos), nil
	}
	if !l.isHierarchyClass(targetCls.ID) {
		return boolExpr(true, pos), nil
	}
	cidExpr := &nir.Expr{Op: nir.OpField, Name: "$classId", Operand: val, Pos: pos}
	cidName := l.tempName()
	pre := []nir.Stmt{l.emitTemp(sc, cidName, cidExpr, pos, nir.TypeNumber)}
	var wantIDs []float64
	for _, subID := range l.classSubtree[targetCls.ID] {
		wantIDs = append(wantIDs, float64(subID))
	}
	expr, orPre := l.matchNumberIDs(localExpr(cidName, pos), wantIDs, sc, offset)
	return expr, append(pre, orPre...)
}

func (l *lowerer) matchNumberIDs(cidRef *nir.Expr, wantIDs []float64, sc *scope, offset int) (*nir.Expr, []nir.Stmt) {
	pos := l.pos(offset)
	if len(wantIDs) == 0 {
		return boolExpr(false, pos), nil
	}
	checks := make([]*nir.Expr, 0, len(wantIDs))
	for _, id := range wantIDs {
		checks = append(checks, &nir.Expr{
			Op:       nir.OpCompare,
			Operator: "===",
			Left:     cidRef,
			Right:    numberExpr(id, pos),
			Pos:      pos,
		})
	}
	return l.combineOr(checks, sc, offset)
}

func (l *lowerer) combineOr(exprs []*nir.Expr, sc *scope, offset int) (*nir.Expr, []nir.Stmt) {
	pos := l.pos(offset)
	if len(exprs) == 0 {
		return boolExpr(false, pos), nil
	}
	cur := exprs[0]
	var pre []nir.Stmt
	for i := 1; i < len(exprs); i++ {
		name := l.tempName()
		l.addTempBinding(sc, name, nir.TypeBool, pos)
		pre = append(pre, nir.Stmt{
			Op:       nir.OpShort,
			Name:     name,
			Operator: "||",
			Left:     cur,
			Value:    exprs[i],
			Pos:      pos,
		})
		cur = localExpr(name, pos)
	}
	return cur, pre
}
