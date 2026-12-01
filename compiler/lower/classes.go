package lower

import (
	"fmt"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// indexClasses 预先建立类与成员的索引，供构造器、方法与静态字段降级使用。
func (l *lowerer) indexClasses() {
	l.classesByID = make(map[int]*frontend.Declaration)
	l.classByName = make(map[string][]*frontend.Declaration)
	l.classMembers = make(map[int][]*frontend.Declaration)
	for i := range l.facts.Declarations {
		d := &l.facts.Declarations[i]
		switch d.Kind {
		case frontend.DeclClass:
			l.classesByID[d.ID] = d
			l.classByName[d.Name] = append(l.classByName[d.Name], d)
		case frontend.DeclConstructor, frontend.DeclMethod, frontend.DeclField, frontend.DeclStaticField:
			if d.Owner != 0 {
				l.classMembers[d.Owner] = append(l.classMembers[d.Owner], d)
			}
		}
	}
}

func (l *lowerer) classCtorName(cls *frontend.Declaration) string {
	return fmt.Sprintf("$cls$%d$%s$ctor", cls.ID, cls.Name)
}

func (l *lowerer) classMethodName(cls, meth *frontend.Declaration) string {
	if meth.Static {
		return fmt.Sprintf("$cls$%d$%s$static$%s", cls.ID, cls.Name, meth.Name)
	}
	return fmt.Sprintf("$cls$%d$%s$%s", cls.ID, cls.Name, meth.Name)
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

func (l *lowerer) findClassMethod(classID int, name string, isStatic bool) *frontend.Declaration {
	for _, m := range l.classMembers[classID] {
		if m.Kind == frontend.DeclMethod && m.Static == isStatic && m.Name == name {
			return m
		}
	}
	return nil
}

func (l *lowerer) findClassStaticField(classID int, name string) *frontend.Declaration {
	for _, m := range l.classMembers[classID] {
		if m.Kind == frontend.DeclStaticField && m.Name == name {
			return m
		}
	}
	return nil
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

// lowerClassFunctions 为模块内所有类生成构造器函数与方法函数。
func (l *lowerer) lowerClassFunctions() ([]nir.Function, error) {
	var out []nir.Function
	for i := range l.facts.Declarations {
		cls := &l.facts.Declarations[i]
		if cls.Kind != frontend.DeclClass {
			continue
		}
		ctorFn, err := l.lowerClassConstructor(cls)
		if err != nil {
			return nil, err
		}
		out = append(out, *ctorFn)
		for _, m := range l.classMembers[cls.ID] {
			if m.Kind != frontend.DeclMethod {
				continue
			}
			mFn, err := l.lowerClassMethod(cls, m)
			if err != nil {
				return nil, err
			}
			out = append(out, *mFn)
		}
	}
	return out, nil
}

// lowerClassConstructor 将类构造器降级为 `$cls$<id>$<Name>$ctor(params...): ClassObj`。
// 执行顺序严格遵循 TypeScript 语义：
// 1. OpAlloc 分配零值实例 $this；
// 2. 参数默认值与解构序言；
// 3. 构造器参数属性（public/private/protected/readonly）按参数顺序写入 $this；
// 4. 实例字段初始化表达式按声明顺序写入 $this；
// 5. 构造器主体（裸 return 降级为 return $this）；
// 6. 尾部返回 $this。
func (l *lowerer) lowerClassConstructor(cls *frontend.Declaration) (*nir.Function, error) {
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
	fnName := l.classCtorName(cls)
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
	// 1. 分配零值堆对象 $this
	l.addDebugLocal(sc, thisName, "this", nir.DebugLocalLocal, instTypeID, l.pos(start), false)
	body = append(body, nir.Stmt{
		Op:   nir.OpAlloc,
		Name: thisName,
		Type: instTypeID,
		Pos:  l.pos(start),
	})

	// 2. 参数默认值、解构序言与参数属性赋值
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

	// 3. 实例字段初始化表达式（按声明顺序）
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
			Object: localExpr(thisName, l.pos(m.Start)),
			Name:   m.Name,
			Value:  val,
			Pos:    l.pos(m.Start),
		})
	}

	// 4. 构造器函数体
	if ctor != nil && ctor.Body != nil {
		ctorBody, err := l.blockStmts(ctor.Body, sc)
		if err != nil {
			return nil, err
		}
		body = append(body, ctorBody...)
	}

	// 5. 返回 $this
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

// lowerClassMethod 将类的实例方法或静态方法降级为具名 NIR 函数。
func (l *lowerer) lowerClassMethod(cls, meth *frontend.Declaration) (*nir.Function, error) {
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
	instTypeID, err := l.types.id(cls.Type)
	if err != nil {
		return nil, l.fail(cls.Start, "lower.bad-type", "类 %q 实例类型：%v", cls.Name, err)
	}
	fnName := l.classMethodName(cls, meth)
	l.reserved[fnName] = true
	fn := &nir.Function{
		Name:   fnName,
		Result: resultID,
		Pos:    l.pos(meth.Start),
	}
	l.beginDebugFunction(fnName)
	sc := l.rootScope(meth.Start, meth.Length)
	sc.params = make(map[int]string, len(meth.Parameters))

	savedClass, savedStatic, savedCtor := l.currentClass, l.inStaticMethod, l.inConstructor
	savedThisName, savedThisParam, savedThisType := l.thisName, l.thisIsParam, l.thisType
	savedResult := l.result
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
	l.result = resultID
	defer func() {
		l.currentClass, l.inStaticMethod, l.inConstructor = savedClass, savedStatic, savedCtor
		l.thisName, l.thisIsParam, l.thisType = savedThisName, savedThisParam, savedThisType
		l.result = savedResult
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

	var prologue []nir.Stmt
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

	body, err := l.block(meth.Body, sc, resultID)
	if err != nil {
		return nil, err
	}
	fn.Body = append(prologue, body...)
	l.finishDebugFunction()
	return fn, nil
}

// initClassStatics 在模块初始化体中按声明顺序执行类的静态字段初始化。
func (l *lowerer) initClassStatics(cls *frontend.Declaration, sc *scope) ([]nir.Stmt, error) {
	savedClass, savedStatic := l.currentClass, l.inStaticMethod
	l.currentClass = cls.ID
	l.inStaticMethod = true
	defer func() {
		l.currentClass, l.inStaticMethod = savedClass, savedStatic
	}()

	var out []nir.Stmt
	for _, m := range l.classMembers[cls.ID] {
		if m.Kind != frontend.DeclStaticField {
			continue
		}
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
			out = append(out, nir.Stmt{
				Op:    nir.OpSetGlobal,
				Name:  l.globals[m.ID],
				Value: val,
				Pos:   l.pos(m.Start),
			})
		}
		l.initializedGlobals[m.ID] = true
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
		return cls, ok
	}
	if n.Kind == "PropertyAccessExpression" && n.Target != 0 {
		cls, ok := l.classesByID[n.Target]
		return cls, ok
	}
	return nil, false
}

// lowerClassNew 将 new ClassName(args...) 降级为对构造器函数的直接调用。
func (l *lowerer) lowerClassNew(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	callee := &n.Children[0]
	cls, ok := l.resolveClassRef(callee)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "new 表达式目标不是受支持的类")
	}
	args := n.Children[1:]
	ctor := l.findClassConstructor(cls.ID)
	if ctor == nil {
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

// findInstanceClassMethod 按接收者表达式定位实例方法所属的类与方法声明。
func (l *lowerer) findInstanceClassMethod(callNode, base *frontend.Node, methodName string) (*frontend.Declaration, *frontend.Declaration) {
	if base.Kind == "ThisKeyword" && l.currentClass != 0 && !l.inStaticMethod {
		if cls := l.classesByID[l.currentClass]; cls != nil {
			if m := l.findClassMethod(cls.ID, methodName, false); m != nil {
				return cls, m
			}
		}
	}
	if base.Type == nil {
		return nil, nil
	}
	resolved := l.facts.ResolveType(base.Type)
	if resolved.Kind != frontend.KindObject || resolved.Name == "" {
		return nil, nil
	}
	candidates := l.classByName[resolved.Name]
	var matchedCls *frontend.Declaration
	var matchedMeth *frontend.Declaration
	matchCount := 0
	for _, cls := range candidates {
		if m := l.findClassMethod(cls.ID, methodName, false); m != nil {
			matchedCls = cls
			matchedMeth = m
			matchCount++
		}
	}
	if matchCount == 1 {
		return matchedCls, matchedMeth
	}
	if matchCount > 1 {
		// 多模块同名类消歧：优先按 calls 表中的 CalleeModule，否则匹配当前模块。
		targetMod := l.currentModule
		for _, c := range l.facts.Calls {
			if c.Start == callNode.Start && c.CalleeName == methodName && c.CalleeModule != "" {
				targetMod = c.CalleeModule
				break
			}
		}
		for _, cls := range candidates {
			if cls.Module == targetMod {
				if m := l.findClassMethod(cls.ID, methodName, false); m != nil {
					return cls, m
				}
			}
		}
	}
	return matchedCls, matchedMeth
}

// tryClassMethodCall 尝试将 PropertyAccessExpression 调用降级为类静态方法或实例方法调用。
func (l *lowerer) tryClassMethodCall(n, callee *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || len(callee.Children) != 1 || callee.Name == "" {
		return nil, nil, false, nil
	}
	base := &callee.Children[0]
	args := n.Children[1:]

	// 1. 静态方法调用
	if cls, ok := l.resolveClassRef(base); ok {
		if meth := l.findClassMethod(cls.ID, callee.Name, true); meth != nil {
			exprs, pre, err := l.lowerCallableArgs(meth, args, sc, depth, n.Start)
			if err != nil {
				return nil, nil, true, err
			}
			return &nir.Expr{
				Op:       nir.OpCall,
				Function: l.classMethodName(cls, meth),
				Args:     exprs,
				Pos:      l.pos(n.Start),
			}, pre, true, nil
		}
		// 静态函数字段：交给 indirectCall
		return nil, nil, false, nil
	}

	// 2. 实例方法调用
	if base.Type != nil {
		baseType := l.facts.ResolveType(base.Type)
		if baseType.Kind == frontend.KindObject {
			// 若是对象上的函数字段，留给 indirectCall
			for i := range baseType.Properties {
				if baseType.Properties[i].Name == callee.Name {
					return nil, nil, false, nil
				}
			}
		}
	}
	cls, meth := l.findInstanceClassMethod(n, base, callee.Name)
	if cls == nil || meth == nil {
		return nil, nil, false, nil
	}
	instTypeID, err := l.types.id(cls.Type)
	if err != nil {
		return nil, nil, true, l.fail(base.Start, "lower.bad-type", "方法接收者类型：%v", err)
	}
	recvVal, recvPre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	// 物化接收者以保证先求值接收者、再按从左到右求值实参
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
	return &nir.Expr{
		Op:       nir.OpCall,
		Function: l.classMethodName(cls, meth),
		Args:     allArgs,
		Pos:      l.pos(n.Start),
	}, pre, true, nil
}

// tryStaticFieldRead 尝试将 Foo.field 或静态方法内 this.field 降级为 OpGlobal。
func (l *lowerer) tryStaticFieldRead(n *frontend.Node) (*nir.Expr, bool, error) {
	if n.Kind != "PropertyAccessExpression" || n.Op == "?." || len(n.Children) != 1 || n.Name == "" {
		return nil, false, nil
	}
	cls, ok := l.resolveClassRef(&n.Children[0])
	if !ok {
		return nil, false, nil
	}
	sf := l.findClassStaticField(cls.ID, n.Name)
	if sf == nil {
		return nil, false, nil
	}
	gName, ok := l.globals[sf.ID]
	if !ok {
		return nil, true, l.fail(n.Start, "lower.unknown-name", "静态字段 %s.%s 未登记全局槽位", cls.Name, sf.Name)
	}
	return &nir.Expr{Op: nir.OpGlobal, Name: gName, Pos: l.pos(n.Start)}, true, nil
}

// resolveStaticFieldWriteTarget 若赋值目标为类静态字段，返回其全局槽位名与值类型 ID。
func (l *lowerer) resolveStaticFieldWriteTarget(target *frontend.Node) (string, int, bool, error) {
	if target == nil || target.Kind != "PropertyAccessExpression" || target.Op == "?." || len(target.Children) != 1 || target.Name == "" {
		return "", 0, false, nil
	}
	cls, ok := l.resolveClassRef(&target.Children[0])
	if !ok {
		return "", 0, false, nil
	}
	sf := l.findClassStaticField(cls.ID, target.Name)
	if sf == nil {
		return "", 0, true, l.fail(target.Start, "lower.unknown-field", "类 %s 没有静态字段 %q", cls.Name, target.Name)
	}
	if !sf.Mutable {
		return "", 0, true, l.fail(target.Start, "lower.assign-immutable", "只读静态字段 %s.%s 不能被写入", cls.Name, sf.Name)
	}
	gName, ok := l.globals[sf.ID]
	if !ok {
		return "", 0, true, l.fail(target.Start, "lower.unknown-name", "静态字段 %s.%s 未登记全局槽位", cls.Name, sf.Name)
	}
	wantID, err := l.valueTypeID(sf.Type)
	if err != nil {
		return "", 0, true, l.fail(target.Start, "lower.bad-type", "静态字段 %s.%s：%v", cls.Name, sf.Name, err)
	}
	return gName, wantID, true, nil
}
