package lower

import (
	"fmt"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func (l *lowerer) isHiddenAccessorField(typeID int, name string) bool {
	if l == nil || l.objLitHiddenFields == nil {
		return false
	}
	return l.objLitHiddenFields[typeID][name]
}

func (l *lowerer) allocHiddenAccessorFieldName(typeID int, base string) string {
	def := l.types.objectDef(typeID)
	used := make(map[string]bool)
	if def != nil {
		for i := range def.Properties {
			used[def.Properties[i].Name] = true
		}
	}
	if !used[base] {
		return base
	}
	for idx := 1; ; idx++ {
		cand := fmt.Sprintf("%s$%d", base, idx)
		if !used[cand] {
			return cand
		}
	}
}

type objAccessorSlot struct {
	field     string
	fnType    int
	optFnType int
	valType   int
}

func nodeRefsDecl(n *frontend.Node, declID int) bool {
	if n == nil || declID == 0 {
		return false
	}
	if n.Kind == "Identifier" && n.Target == declID {
		return true
	}
	for i := range n.Children {
		if nodeRefsDecl(&n.Children[i], declID) {
			return true
		}
	}
	return false
}

// scanObjectLiteralAccessors 在降级任何函数体之前预扫描全模块与函数声明中的对象字面量，
// 将带 get/set 访问器的对象类型的隐藏槽位 `$get_<prop>` / `$set_<prop>` 注册为可选字段
// (`fnType | undefined`)，使声明顺序无关且同结构类型的普通对象与访问器对象可安全混用。
func (l *lowerer) scanObjectLiteralAccessors(roots []*frontend.Node) {
	registerOnType := func(objNode *frontend.Node, ft *frontend.Type) {
		if ft == nil {
			return
		}
		typeID, err := l.types.id(ft)
		if err != nil {
			return
		}
		def := l.types.objectDef(typeID)
		if def == nil {
			return
		}
		props := make(map[string]*nir.TypeProperty, len(def.Properties))
		for i := range def.Properties {
			props[def.Properties[i].Name] = &def.Properties[i]
		}
		for i := range objNode.Children {
			child := &objNode.Children[i]
			switch child.Kind {
			case "GetAccessor":
				prop := props[child.Name]
				if prop == nil || child.Type == nil {
					continue
				}
				fnTypeID, err := l.types.id(child.Type)
				if err != nil {
					continue
				}
				l.registerObjLitAccessorSlot(typeID, child.Name, true, fnTypeID, prop.Type)
			case "SetAccessor":
				prop := props[child.Name]
				if prop == nil || child.Type == nil {
					continue
				}
				fnTypeID, err := l.types.id(child.Type)
				if err != nil {
					continue
				}
				l.registerObjLitAccessorSlot(typeID, child.Name, false, fnTypeID, prop.Type)
			}
		}
	}

	var walk func(n *frontend.Node, ctxType *frontend.Type, retType *frontend.Type)
	walk = func(n *frontend.Node, ctxType *frontend.Type, retType *frontend.Type) {
		if n == nil {
			return
		}
		nextRet := retType
		if n.Kind == "FunctionDeclaration" || n.Kind == "FunctionExpression" || n.Kind == "ArrowFunction" || n.Kind == "MethodDeclaration" {
			if n.Type != nil {
				resolved := l.facts.ResolveType(n.Type)
				if resolved != nil && resolved.Kind == frontend.KindFunction && resolved.Result != nil {
					nextRet = resolved.Result
				}
			}
		}
		switch n.Kind {
		case "ObjectLiteralExpression":
			hasAcc := false
			for i := range n.Children {
				if n.Children[i].Kind == "GetAccessor" || n.Children[i].Kind == "SetAccessor" {
					hasAcc = true
					break
				}
			}
			if hasAcc {
				registerOnType(n, n.Type)
				if ctxType != nil {
					registerOnType(n, ctxType)
				}
			}
			for i := range n.Children {
				walk(&n.Children[i], nil, nextRet)
			}
			return
		case "VariableDeclaration":
			var declType *frontend.Type
			if n.Decl != 0 {
				if decl, ok := l.facts.Declaration(n.Decl); ok {
					declType = decl.Type
				}
			}
			for i := range n.Children {
				walk(&n.Children[i], declType, nextRet)
			}
			return
		case "ReturnStatement":
			for i := range n.Children {
				walk(&n.Children[i], nextRet, nextRet)
			}
			return
		case "CallExpression":
			if len(n.Children) >= 1 {
				walk(&n.Children[0], nil, nextRet)
				var fnType *frontend.Type
				if n.Children[0].Type != nil {
					fnType = l.facts.ResolveType(n.Children[0].Type)
				}
				if (fnType == nil || fnType.Kind != frontend.KindFunction) && n.Children[0].Target != 0 {
					if decl, ok := l.facts.Declaration(n.Children[0].Target); ok && decl.Type != nil {
						fnType = l.facts.ResolveType(decl.Type)
					}
				}
				for i := 1; i < len(n.Children); i++ {
					var paramCtx *frontend.Type
					if fnType != nil && fnType.Kind == frontend.KindFunction && i-1 < len(fnType.Params) {
						p := &fnType.Params[i-1].Type
						paramCtx = p
					}
					walk(&n.Children[i], paramCtx, nextRet)
				}
			}
			return
		case "BinaryExpression":
			if n.Op == "=" && len(n.Children) == 2 {
				walk(&n.Children[0], nil, nextRet)
				walk(&n.Children[1], n.Children[0].Type, nextRet)
				return
			}
		case "ArrayLiteralExpression":
			var elemCtx *frontend.Type
			if ctxType != nil {
				if r := l.facts.ResolveType(ctxType); r != nil && r.Kind == frontend.KindArray {
					elemCtx = r.Element
				}
			}
			if elemCtx == nil && n.Type != nil {
				if r := l.facts.ResolveType(n.Type); r != nil && r.Kind == frontend.KindArray {
					elemCtx = r.Element
				}
			}
			for i := range n.Children {
				walk(&n.Children[i], elemCtx, nextRet)
			}
			return
		case "ParenthesizedExpression", "AsExpression", "SatisfiesExpression":
			for i := range n.Children {
				walk(&n.Children[i], ctxType, nextRet)
			}
			return
		}
		for i := range n.Children {
			walk(&n.Children[i], nil, nextRet)
		}
	}

	for _, r := range roots {
		walk(r, nil, nil)
	}
	for i := range l.facts.Declarations {
		decl := &l.facts.Declarations[i]
		if decl.Body != nil {
			var ret *frontend.Type
			if decl.Type != nil {
				if resolved := l.facts.ResolveType(decl.Type); resolved != nil && resolved.Kind == frontend.KindFunction {
					ret = resolved.Result
				}
			}
			walk(decl.Body, nil, ret)
		}
	}
}

func (l *lowerer) registerObjLitAccessorSlot(typeID int, propName string, isGetter bool, fnTypeID, valTypeID int) objAccessorSlot {
	optFnType := l.types.unionWithUndefined(fnTypeID)
	markHidden := func(fieldName string) {
		if l.objLitHiddenFields == nil {
			l.objLitHiddenFields = make(map[int]map[string]bool)
		}
		if l.objLitHiddenFields[typeID] == nil {
			l.objLitHiddenFields[typeID] = make(map[string]bool)
		}
		l.objLitHiddenFields[typeID][fieldName] = true
	}
	if isGetter {
		if existing, ok := l.objLitGetters[typeID][propName]; ok {
			return existing
		}
		fieldName := l.allocHiddenAccessorFieldName(typeID, "$get_"+propName)
		l.types.ensureOptionalObjectField(typeID, fieldName, optFnType)
		markHidden(fieldName)
		if l.objLitGetters == nil {
			l.objLitGetters = make(map[int]map[string]objAccessorSlot)
		}
		if l.objLitGetters[typeID] == nil {
			l.objLitGetters[typeID] = make(map[string]objAccessorSlot)
		}
		slot := objAccessorSlot{field: fieldName, fnType: fnTypeID, optFnType: optFnType, valType: valTypeID}
		l.objLitGetters[typeID][propName] = slot
		return slot
	}
	if existing, ok := l.objLitSetters[typeID][propName]; ok {
		return existing
	}
	fieldName := l.allocHiddenAccessorFieldName(typeID, "$set_"+propName)
	l.types.ensureOptionalObjectField(typeID, fieldName, optFnType)
	markHidden(fieldName)
	if l.objLitSetters == nil {
		l.objLitSetters = make(map[int]map[string]objAccessorSlot)
	}
	if l.objLitSetters[typeID] == nil {
		l.objLitSetters[typeID] = make(map[string]objAccessorSlot)
	}
	slot := objAccessorSlot{field: fieldName, fnType: fnTypeID, optFnType: optFnType, valType: valTypeID}
	l.objLitSetters[typeID][propName] = slot
	return slot
}

// prebindNestedFunctions 在块级语句降级前扫描同块内的嵌套 FunctionDeclaration：
// - 计算同块内嵌套函数的直接及传递提升依赖，将所有被提前调用的嵌套函数（含其传递依赖的同块函数）
//   预先装箱并提前降级到块首；
// - 若被提前降级的嵌套函数捕获了同块内后声明的 const/let 变量，预先在块首为其分配零值堆单元，
//   并在后续声明语句执行到该变量时回填真实值；
// - 若函数直接自递归或被同块内靠前的另一嵌套函数相互递归引用，预先在作用域分配堆单元，
//   使闭包能安全捕获自身/对方的堆单元并在声明点回填。
func (l *lowerer) prebindNestedFunctions(stmts []frontend.Node, sc *scope) ([]nir.Stmt, map[int]bool, error) {
	type fnEntry struct {
		idx            int
		node           *frontend.Node
		decl           *frontend.Declaration
		fnTypeID       int
		selfRec        bool
		refByEarlierFn bool
		hoistToTop     bool
		needsBox       bool
	}
	var allFns []fnEntry
	for i := range stmts {
		st := &stmts[i]
		if st.Kind != "FunctionDeclaration" || st.Decl == 0 {
			continue
		}
		decl, ok := l.facts.Declaration(st.Decl)
		if !ok {
			continue
		}
		fnTypeID, err := l.valueTypeID(st.Type)
		if err != nil {
			return nil, nil, l.fail(st.Start, "lower.bad-type", "嵌套函数 %q：%v", decl.Name, err)
		}
		selfRec := nodeRefsDecl(st, decl.ID)
		refByEarlierFn := false
		refByEarlierStmt := false
		for j := 0; j < i; j++ {
			if nodeRefsDecl(&stmts[j], decl.ID) {
				if stmts[j].Kind == "FunctionDeclaration" {
					refByEarlierFn = true
				} else {
					refByEarlierStmt = true
				}
			}
		}
		allFns = append(allFns, fnEntry{
			idx:            i,
			node:           st,
			decl:           decl,
			fnTypeID:       fnTypeID,
			selfRec:        selfRec,
			refByEarlierFn: refByEarlierFn,
			hoistToTop:     refByEarlierStmt,
		})
	}
	if len(allFns) == 0 {
		return nil, nil, nil
	}

	// 传递传播 hoistToTop：若提前提升的函数引用了同块中其他嵌套函数，则后者也必须一并提前提升并初始化。
	changed := true
	for changed {
		changed = false
		for i := range allFns {
			if !allFns[i].hoistToTop {
				continue
			}
			for j := range allFns {
				if i == j || allFns[j].hoistToTop {
					continue
				}
				if nodeRefsDecl(allFns[i].node, allFns[j].decl.ID) {
					allFns[j].hoistToTop = true
					changed = true
				}
			}
		}
	}

	var entries []fnEntry
	hasHoisted := false
	for i := range allFns {
		e := allFns[i]
		e.needsBox = e.selfRec || e.refByEarlierFn || e.hoistToTop
		if e.needsBox || e.hoistToTop {
			entries = append(entries, e)
			if e.hoistToTop {
				hasHoisted = true
			}
		}
	}
	if len(entries) == 0 {
		return nil, nil, nil
	}

	var pre []nir.Stmt
	hoisted := make(map[int]bool)

	// 第零步：若存在被提前降级的嵌套函数，扫描同块内被它们捕获的局部 const/let 变量，
	// 提前为其分配零值堆单元，使闭包在块首即可合法捕获，待执行到原声明语句时回填真实值。
	if hasHoisted {
		for i := range stmts {
			st := &stmts[i]
			if st.Kind != "VariableStatement" {
				continue
			}
			for j := range st.Children {
				list := &st.Children[j]
				if list.Kind != "VariableDeclarationList" {
					continue
				}
				for k := range list.Children {
					declNode := &list.Children[k]
					if declNode.Kind != "VariableDeclaration" || declNode.Decl == 0 {
						continue
					}
					decl, ok := l.facts.Declaration(declNode.Decl)
					if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet) {
						continue
					}
					if _, already := sc.lookupBoxed(decl.ID); already {
						continue
					}
					referenced := false
					for _, e := range entries {
						if e.hoistToTop && nodeRefsDecl(e.node, decl.ID) {
							referenced = true
							break
						}
					}
					if !referenced {
						continue
					}
					wantID, err := l.valueTypeID(decl.Type)
					if err != nil {
						return nil, nil, l.fail(decl.Start, "lower.bad-type", "局部值 %q：%v", decl.Name, err)
					}
					zVal, zPre, err := l.zeroValue(wantID, sc, declNode.Start)
					if err != nil {
						return nil, nil, err
					}
					pre = append(pre, zPre...)
					nirName := l.uniqueLocalName(decl.Name)
					boxStmts, err := l.emitBoxedDecl(sc, decl, nirName, zVal, wantID, declNode.Start, false)
					if err != nil {
						return nil, nil, err
					}
					pre = append(pre, boxStmts...)
				}
			}
		}
	}

	// 第一步：为需要自递归/相互递归/提升的嵌套函数预分配零值堆单元并登记到 sc。
	for _, e := range entries {
		if !e.needsBox {
			continue
		}
		zVal, zPre, err := l.zeroValue(e.fnTypeID, sc, e.node.Start)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, zPre...)
		nirName := l.uniqueLocalName(e.decl.Name)
		boxStmts, err := l.emitBoxedDecl(sc, e.decl, nirName, zVal, e.fnTypeID, e.node.Start, false)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, boxStmts...)
	}

	// 第二步：为被靠前普通语句调用（或被提升函数传递依赖）的嵌套函数提前降级并绑定/回填。
	for _, e := range entries {
		if !e.hoistToTop {
			continue
		}
		stmtsOut, err := l.localFunctionDeclaration(e.node, sc)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, stmtsOut...)
		hoisted[e.idx] = true
	}

	return pre, hoisted, nil
}

// localFunctionDeclaration 降低块内嵌套 function 声明。
func (l *lowerer) localFunctionDeclaration(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if stmt.Decl == 0 {
		return nil, l.fail(stmt.Start, "lower.bad-declaration", "嵌套函数缺少声明身份")
	}
	decl, ok := l.facts.Declaration(stmt.Decl)
	if !ok {
		return nil, l.fail(stmt.Start, "lower.bad-declaration", "嵌套函数的声明身份 %d 不存在", stmt.Decl)
	}
	fnTypeID, err := l.valueTypeID(stmt.Type)
	if err != nil {
		return nil, l.fail(stmt.Start, "lower.bad-type", "嵌套函数 %q：%v", decl.Name, err)
	}
	val, pre, err := l.liftArrow(stmt, sc, 1)
	if err != nil {
		return nil, err
	}
	if boxed, ok := sc.lookupBoxed(decl.ID); ok {
		pos := l.pos(stmt.Start)
		pre = append(pre, nir.Stmt{
			Op:     nir.OpSetField,
			Object: boxed.cellExpr(pos),
			Name:   "v",
			Value:  val,
			Pos:    pos,
		})
		return pre, nil
	}
	nirName := l.uniqueLocalName(decl.Name)
	if !sc.define(decl.ID, nirName, false) {
		return nil, l.fail(decl.Start, "lower.duplicate-name", "嵌套函数 %q 在同一个块里重复定义", decl.Name)
	}
	return append(pre, l.emitLet(sc, nirName, val, l.pos(stmt.Start), decl.Name, nir.DebugLocalLocal, fnTypeID, false)), nil
}

// localClassDeclaration 降低块内局部 class 声明（复用 ClassExpression 构造器值与闭包捕获机制）。
func (l *lowerer) localClassDeclaration(stmt *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	cls, ok := l.classesByID[stmt.Decl]
	if !ok {
		return nil, l.fail(stmt.Start, "lower.unknown-class", "局部类声明 ID %d 不存在", stmt.Decl)
	}
	val, pre, err := l.lowerClassExpression(stmt, sc, 1)
	if err != nil {
		return nil, err
	}
	var ctorTypeID int
	if stmt.Type != nil {
		if id, terr := l.types.id(stmt.Type); terr == nil && l.types.isConstructor(id) {
			ctorTypeID = id
		}
	}
	if ctorTypeID == 0 {
		ctorTypeID, err = l.classCtorTypeID(cls)
		if err != nil {
			return nil, err
		}
	}
	nirName := l.uniqueLocalName(cls.Name)
	if !sc.define(cls.ID, nirName, false) {
		return nil, l.fail(stmt.Start, "lower.duplicate-name", "局部类 %q 在同一个块里重复定义", cls.Name)
	}
	return append(pre, l.emitLet(sc, nirName, val, l.pos(stmt.Start), cls.Name, nir.DebugLocalLocal, ctorTypeID, false)), nil
}

func objectLiteralHasMethodOrAccessor(children []frontend.Node) bool {
	for i := range children {
		switch children[i].Kind {
		case "MethodDeclaration", "GetAccessor", "SetAccessor":
			return true
		}
	}
	return false
}

// objectLiteralWithMethodsOrAccessors 降低带内联方法或 get/set 访问器的对象字面量：
// 先用 OpAlloc 分配对象实例并将该实例绑定为方法/访问器体内的词法 this，再逐成员通过 OpSetField 写入；
// 普通属性初始值按 JS 语义沿用外层词法 this；
// get/set 访问器作为可选隐藏闭包字段 `$get_<prop>` / `$set_<prop>` 挂载在对象实例上，零 NIR Schema 变更。
func (l *lowerer) objectLiteralWithMethodsOrAccessors(n *frontend.Node, typeID int, def *nir.TypeDef, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	props := make(map[string]*nir.TypeProperty, len(def.Properties))
	for i := range def.Properties {
		props[def.Properties[i].Name] = &def.Properties[i]
	}

	pos := l.pos(n.Start)
	objName := l.tempName()
	l.addTempBinding(sc, objName, typeID, pos)
	pre := []nir.Stmt{{
		Op:   nir.OpAlloc,
		Name: objName,
		Type: typeID,
		Pos:  pos,
	}}

	// 第一遍：预先登记所有 get/set 访问器的可选隐藏字段与分发表，使同一对象字面量内的
	// 其他方法或访问器通过 `this.prop` 访问时也能正确走访问器调用。
	getterSlots := make(map[string]objAccessorSlot)
	setterSlots := make(map[string]objAccessorSlot)
	for i := range n.Children {
		child := &n.Children[i]
		switch child.Kind {
		case "GetAccessor":
			prop := props[child.Name]
			if prop == nil {
				return nil, nil, l.fail(child.Start, "lower.unknown-field", "类型 %s 没有属性 %q", l.typeLabel(typeID), child.Name)
			}
			fnTypeID, err := l.types.id(child.Type)
			if err != nil {
				return nil, nil, l.fail(child.Start, "lower.bad-type", "对象 getter %q：%v", child.Name, err)
			}
			getterSlots[child.Name] = l.registerObjLitAccessorSlot(typeID, child.Name, true, fnTypeID, prop.Type)
		case "SetAccessor":
			prop := props[child.Name]
			if prop == nil {
				return nil, nil, l.fail(child.Start, "lower.unknown-field", "类型 %s 没有属性 %q", l.typeLabel(typeID), child.Name)
			}
			fnTypeID, err := l.types.id(child.Type)
			if err != nil {
				return nil, nil, l.fail(child.Start, "lower.bad-type", "对象 setter %q：%v", child.Name, err)
			}
			setterSlots[child.Name] = l.registerObjLitAccessorSlot(typeID, child.Name, false, fnTypeID, prop.Type)
		}
	}

	savedThisName, savedThisType, savedThisIsParam := l.thisName, l.thisType, l.thisIsParam
	l.thisName = objName
	l.thisType = typeID
	l.thisIsParam = false
	defer func() {
		l.thisName = savedThisName
		l.thisType = savedThisType
		l.thisIsParam = savedThisIsParam
	}()

	seen := make(map[string]bool, len(n.Children))
	for i := range n.Children {
		child := &n.Children[i]
		cPos := l.pos(child.Start)
		switch child.Kind {
		case "PropertyAssignment", "ShorthandPropertyAssignment":
			if child.Name == "" || len(child.Children) != 1 {
				return nil, nil, l.fail(child.Start, "lower.unsupported-object", "对象字段必须是 name: value 或简写属性形式")
			}
			prop := props[child.Name]
			if prop == nil {
				return nil, nil, l.fail(child.Start, "lower.unknown-field", "类型 %s 没有属性 %q", l.typeLabel(typeID), child.Name)
			}
			seen[child.Name] = true
			valueNode := &child.Children[0]
			// 普通属性初始值在外层词法 this 上下文中求值（不能指向尚未初始化的新对象）。
			l.thisName, l.thisType, l.thisIsParam = savedThisName, savedThisType, savedThisIsParam
			value, valuePre, err := l.valueAs(valueNode, prop.Type, "对象字段 "+child.Name, sc, depth+1)
			l.thisName, l.thisType, l.thisIsParam = objName, typeID, false
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, valuePre...)
			pre = append(pre, nir.Stmt{
				Op:     nir.OpSetField,
				Object: localExpr(objName, cPos),
				Name:   child.Name,
				Value:  value,
				Pos:    cPos,
			})
		case "MethodDeclaration":
			prop := props[child.Name]
			if prop == nil {
				return nil, nil, l.fail(child.Start, "lower.unknown-field", "类型 %s 没有属性 %q", l.typeLabel(typeID), child.Name)
			}
			seen[child.Name] = true
			methodVal, methodPre, err := l.liftArrow(child, sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, methodPre...)
			pre = append(pre, nir.Stmt{
				Op:     nir.OpSetField,
				Object: localExpr(objName, cPos),
				Name:   child.Name,
				Value:  methodVal,
				Pos:    cPos,
			})
		case "GetAccessor":
			slot := getterSlots[child.Name]
			seen[child.Name] = true
			seen[slot.field] = true
			getterVal, getterPre, err := l.liftArrow(child, sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, getterPre...)
			wName := l.tempName()
			l.addTempBinding(sc, wName, slot.optFnType, cPos)
			pre = append(pre,
				nir.Stmt{
					Op:    nir.OpWrap,
					Name:  wName,
					Type:  slot.optFnType,
					Value: getterVal,
					Pos:   cPos,
				},
				nir.Stmt{
					Op:     nir.OpSetField,
					Object: localExpr(objName, cPos),
					Name:   slot.field,
					Value:  localExpr(wName, cPos),
					Pos:    cPos,
				},
			)
		case "SetAccessor":
			slot := setterSlots[child.Name]
			seen[child.Name] = true
			seen[slot.field] = true
			setterVal, setterPre, err := l.liftArrow(child, sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, setterPre...)
			wName := l.tempName()
			l.addTempBinding(sc, wName, slot.optFnType, cPos)
			pre = append(pre,
				nir.Stmt{
					Op:    nir.OpWrap,
					Name:  wName,
					Type:  slot.optFnType,
					Value: setterVal,
					Pos:   cPos,
				},
				nir.Stmt{
					Op:     nir.OpSetField,
					Object: localExpr(objName, cPos),
					Name:   slot.field,
					Value:  localExpr(wName, cPos),
					Pos:    cPos,
				},
			)
		default:
			return nil, nil, l.fail(child.Start, "lower.unsupported-object", "对象字段必须是属性、方法或访问器形式")
		}
	}

	for i := range def.Properties {
		prop := &def.Properties[i]
		if seen[prop.Name] {
			continue
		}
		if !prop.Optional {
			return nil, nil, l.fail(n.Start, "lower.missing-field", "对象字面量缺少必填字段 %q", prop.Name)
		}
		uName := l.tempName()
		l.addTempBinding(sc, uName, prop.Type, pos)
		pre = append(pre,
			nir.Stmt{
				Op:    nir.OpWrap,
				Name:  uName,
				Type:  prop.Type,
				Value: &nir.Expr{Op: nir.OpUndefined, Pos: pos},
				Pos:   pos,
			},
			nir.Stmt{
				Op:     nir.OpSetField,
				Object: localExpr(objName, pos),
				Name:   prop.Name,
				Value:  localExpr(uName, pos),
				Pos:    pos,
			},
		)
	}
	return localExpr(objName, pos), pre, nil
}

// readObjectField 按统一路径读取对象字段：若该对象类型登记了对象字面量 getter 槽位则动态派发，否则直接 OpField。
func (l *lowerer) readObjectField(recvName string, recvTypeID int, propName string, offset int, sc *scope) (*nir.Expr, []nir.Stmt, error) {
	if slots := l.objLitGetters[recvTypeID]; slots != nil {
		if slot, ok := slots[propName]; ok {
			return l.emitObjLitGetterRead(recvName, propName, slot, offset, sc)
		}
	}
	pos := l.pos(offset)
	return &nir.Expr{Op: nir.OpField, Name: propName, Operand: localExpr(recvName, pos), Pos: pos}, nil, nil
}

func (l *lowerer) resolveObjLitRecvType(base *frontend.Node, resolvedBase *frontend.Type) (int, bool) {
	if base.Kind == "ThisKeyword" && l.thisType != 0 {
		return l.thisType, true
	}
	if resolvedBase != nil {
		if id, err := l.types.id(resolvedBase); err == nil {
			return id, true
		}
	}
	return 0, false
}

// emitObjLitGetterRead 在已知 recvName 上动态派发对象字面量 getter：
// 若 `$get_<prop>` 为 undefined（普通对象字面量）则直接读取字段 `prop`，否则拆箱并调用 getter。
func (l *lowerer) emitObjLitGetterRead(recvName, propName string, slot objAccessorSlot, offset int, sc *scope) (*nir.Expr, []nir.Stmt, error) {
	pos := l.pos(offset)
	optFnName := l.tempName()
	pre := []nir.Stmt{l.emitTemp(sc, optFnName, &nir.Expr{
		Op:      nir.OpField,
		Name:    slot.field,
		Operand: localExpr(recvName, pos),
		Pos:     pos,
	}, pos, slot.optFnType)}

	zVal, zPre, err := l.zeroValue(slot.valType, sc, offset)
	if err != nil {
		return nil, nil, err
	}
	pre = append(pre, zPre...)
	resName := l.tempName()
	pre = append(pre, l.emitLet(sc, resName, zVal, pos, "", nir.DebugLocalTemporary, slot.valType, true))

	elseScope := l.childScope(sc, nir.DebugScopeBranch, nil)
	fnName := l.tempName()
	l.addTempBinding(elseScope, fnName, slot.fnType, pos)
	pre = append(pre, nir.Stmt{
		Op:   nir.OpIf,
		Cond: &nir.Expr{Op: nir.OpIs, Type: nir.TypeUndefined, Operand: localExpr(optFnName, pos), Pos: pos},
		Then: []nir.Stmt{{
			Op:    nir.OpSet,
			Name:  resName,
			Value: &nir.Expr{Op: nir.OpField, Name: propName, Operand: localExpr(recvName, pos), Pos: pos},
			Pos:   pos,
		}},
		Else: []nir.Stmt{
			{
				Op:    nir.OpUnwrap,
				Name:  fnName,
				Type:  slot.fnType,
				Value: localExpr(optFnName, pos),
				Pos:   pos,
			},
			{
				Op:   nir.OpSet,
				Name: resName,
				Value: &nir.Expr{
					Op:     nir.OpInvoke,
					Callee: localExpr(fnName, pos),
					Type:   slot.valType,
					Pos:    pos,
				},
				Pos: pos,
			},
		},
		Pos: pos,
	})
	return localExpr(resName, pos), pre, nil
}

// emitObjLitSetterWrite 在已知 recvName 与 valExpr 上动态派发对象字面量 setter：
// 若 `$set_<prop>` 为 undefined（普通对象字面量）则直接写字段 `prop`，否则拆箱并调用 setter。
func (l *lowerer) emitObjLitSetterWrite(recvName, propName string, slot objAccessorSlot, valExpr *nir.Expr, offset int, sc *scope) []nir.Stmt {
	pos := l.pos(offset)
	optFnName := l.tempName()
	pre := []nir.Stmt{l.emitTemp(sc, optFnName, &nir.Expr{
		Op:      nir.OpField,
		Name:    slot.field,
		Operand: localExpr(recvName, pos),
		Pos:     pos,
	}, pos, slot.optFnType)}

	elseScope := l.childScope(sc, nir.DebugScopeBranch, nil)
	fnName := l.tempName()
	l.addTempBinding(elseScope, fnName, slot.fnType, pos)
	pre = append(pre, nir.Stmt{
		Op:   nir.OpIf,
		Cond: &nir.Expr{Op: nir.OpIs, Type: nir.TypeUndefined, Operand: localExpr(optFnName, pos), Pos: pos},
		Then: []nir.Stmt{{
			Op:     nir.OpSetField,
			Object: localExpr(recvName, pos),
			Name:   propName,
			Value:  valExpr,
			Pos:    pos,
		}},
		Else: []nir.Stmt{
			{
				Op:    nir.OpUnwrap,
				Name:  fnName,
				Type:  slot.fnType,
				Value: localExpr(optFnName, pos),
				Pos:   pos,
			},
			{
				Op: nir.OpDiscard,
				Value: &nir.Expr{
					Op:     nir.OpInvoke,
					Callee: localExpr(fnName, pos),
					Args:   []nir.Expr{*valExpr},
					Type:   nir.TypeVoid,
					Pos:    pos,
				},
				Pos: pos,
			},
		},
		Pos: pos,
	})
	return pre
}

// tryObjectLiteralGetter 尝试按对象字面量隐藏 `$get_<prop>` 闭包字段降低属性读取。
func (l *lowerer) tryObjectLiteralGetter(n, base *frontend.Node, resolvedBase *frontend.Type, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if len(l.objLitGetters) == 0 {
		return nil, nil, false, nil
	}
	recvTypeID, ok := l.resolveObjLitRecvType(base, resolvedBase)
	if !ok {
		return nil, nil, false, nil
	}
	slots := l.objLitGetters[recvTypeID]
	if slots == nil {
		return nil, nil, false, nil
	}
	slot, ok := slots[n.Name]
	if !ok {
		return nil, nil, false, nil
	}
	recvVal, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	recvName := l.tempName()
	pre = append(pre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), recvTypeID))
	resExpr, readPre, err := l.emitObjLitGetterRead(recvName, n.Name, slot, n.Start, sc)
	if err != nil {
		return nil, nil, true, err
	}
	return resExpr, append(pre, readPre...), true, nil
}

// tryObjectLiteralSetter 尝试按对象字面量隐藏 `$set_<prop>` 闭包字段降低属性写入。
func (l *lowerer) tryObjectLiteralSetter(n, target, base, rhs *frontend.Node, resolvedBase *frontend.Type, sc *scope) ([]nir.Stmt, bool, error) {
	if len(l.objLitSetters) == 0 {
		return nil, false, nil
	}
	recvTypeID, ok := l.resolveObjLitRecvType(base, resolvedBase)
	if !ok {
		return nil, false, nil
	}
	slots := l.objLitSetters[recvTypeID]
	if slots == nil {
		return nil, false, nil
	}
	slot, ok := slots[target.Name]
	if !ok {
		return nil, false, nil
	}
	recvVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return nil, true, err
	}
	recvName := l.tempName()
	pre = append(pre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), recvTypeID))
	valExpr, valPre, err := l.valueAs(rhs, slot.valType, "setter 实参", sc, 1)
	if err != nil {
		return nil, true, err
	}
	pre = append(pre, valPre...)
	pre = append(pre, l.emitObjLitSetterWrite(recvName, target.Name, slot, valExpr, n.Start, sc)...)
	return pre, true, nil
}

func (l *lowerer) lookupObjLitAccessors(base *frontend.Node, resolvedBase *frontend.Type, propName string) (recvTypeID int, gSlot objAccessorSlot, hasG bool, sSlot objAccessorSlot, hasS bool) {
	recvTypeID, ok := l.resolveObjLitRecvType(base, resolvedBase)
	if !ok {
		return 0, objAccessorSlot{}, false, objAccessorSlot{}, false
	}
	if gs := l.objLitGetters[recvTypeID]; gs != nil {
		gSlot, hasG = gs[propName]
	}
	if ss := l.objLitSetters[recvTypeID]; ss != nil {
		sSlot, hasS = ss[propName]
	}
	return recvTypeID, gSlot, hasG, sSlot, hasS
}

// tryObjectLiteralCompoundWrite 将对象字面量访问器上的 `obj.prop += rhs` 降级为 getter + 运算 + setter。
func (l *lowerer) tryObjectLiteralCompoundWrite(n, target, base, rhs *frontend.Node, op string, resolvedBase *frontend.Type, sc *scope) ([]nir.Stmt, bool, error) {
	recvTypeID, gSlot, hasG, sSlot, hasS := l.lookupObjLitAccessors(base, resolvedBase, target.Name)
	if !hasG && !hasS {
		return nil, false, nil
	}
	valType := gSlot.valType
	if !hasG {
		valType = sSlot.valType
	}
	recvVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return nil, true, err
	}
	recvName := l.tempName()
	pre = append(pre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), recvTypeID))

	var oldExpr *nir.Expr
	if hasG {
		var readPre []nir.Stmt
		oldExpr, readPre, err = l.emitObjLitGetterRead(recvName, target.Name, gSlot, target.Start, sc)
		if err != nil {
			return nil, true, err
		}
		pre = append(pre, readPre...)
	} else {
		oldName := l.tempName()
		pre = append(pre, l.emitTemp(sc, oldName, &nir.Expr{
			Op:      nir.OpField,
			Name:    target.Name,
			Operand: localExpr(recvName, l.pos(target.Start)),
			Pos:     l.pos(target.Start),
		}, l.pos(target.Start), valType))
		oldExpr = localExpr(oldName, l.pos(target.Start))
	}

	newVal, rhsPre, err := l.compoundOpExpr(n, op, valType, oldExpr, rhs, sc)
	if err != nil {
		return nil, true, err
	}
	pre = append(pre, rhsPre...)

	if hasS {
		pre = append(pre, l.emitObjLitSetterWrite(recvName, target.Name, sSlot, newVal, n.Start, sc)...)
	} else {
		pre = append(pre, nir.Stmt{
			Op:     nir.OpSetField,
			Object: localExpr(recvName, l.pos(n.Start)),
			Name:   target.Name,
			Value:  newVal,
			Pos:    l.pos(n.Start),
		})
	}
	return pre, true, nil
}

// tryObjectLiteralLogicalCompoundWrite 将对象字面量访问器上的 ||=、&&=、??= 降级为 getter + 短路 + setter。
func (l *lowerer) tryObjectLiteralLogicalCompoundWrite(n, target, base, rhs *frontend.Node, resolvedBase *frontend.Type, sc *scope) ([]nir.Stmt, bool, error) {
	recvTypeID, gSlot, hasG, sSlot, hasS := l.lookupObjLitAccessors(base, resolvedBase, target.Name)
	if !hasG && !hasS {
		return nil, false, nil
	}
	valType := gSlot.valType
	if !hasG {
		valType = sSlot.valType
	}
	recvVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return nil, true, err
	}
	recvName := l.tempName()
	pre = append(pre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), recvTypeID))

	var oldExpr *nir.Expr
	if hasG {
		var readPre []nir.Stmt
		oldExpr, readPre, err = l.emitObjLitGetterRead(recvName, target.Name, gSlot, target.Start, sc)
		if err != nil {
			return nil, true, err
		}
		pre = append(pre, readPre...)
	} else {
		oldName := l.tempName()
		pre = append(pre, l.emitTemp(sc, oldName, &nir.Expr{
			Op:      nir.OpField,
			Name:    target.Name,
			Operand: localExpr(recvName, l.pos(target.Start)),
			Pos:     l.pos(target.Start),
		}, l.pos(target.Start), valType))
		oldExpr = localExpr(oldName, l.pos(target.Start))
	}

	cond, condPre, alwaysSkip, err := l.logicalAssignCond(n.Op, oldExpr, valType, n.Start, sc)
	if err != nil {
		return nil, true, err
	}
	pre = append(pre, condPre...)
	if alwaysSkip {
		return pre, true, nil
	}
	thenScope := l.childScope(sc, nir.DebugScopePrelude, rhs)
	rhsVal, rhsPre, err := l.valueAs(rhs, valType, "复合赋值 "+n.Op+" 的右侧", thenScope, 1)
	if err != nil {
		return nil, true, err
	}
	var thenBody []nir.Stmt
	thenBody = append(thenBody, rhsPre...)
	if hasS {
		thenBody = append(thenBody, l.emitObjLitSetterWrite(recvName, target.Name, sSlot, rhsVal, n.Start, thenScope)...)
	} else {
		thenBody = append(thenBody, nir.Stmt{
			Op:     nir.OpSetField,
			Object: localExpr(recvName, l.pos(n.Start)),
			Name:   target.Name,
			Value:  rhsVal,
			Pos:    l.pos(n.Start),
		})
	}
	pre = append(pre, nir.Stmt{
		Op:   nir.OpIf,
		Cond: cond,
		Then: thenBody,
		Pos:  l.pos(n.Start),
	})
	return pre, true, nil
}

// tryObjectLiteralIncDec 将对象字面量访问器上的 `obj.prop++` / `obj.prop--` 降级为 getter + (+/-1) + setter。
func (l *lowerer) tryObjectLiteralIncDec(n, target, base *frontend.Node, op string, resolvedBase *frontend.Type, sc *scope) ([]nir.Stmt, bool, error) {
	recvTypeID, gSlot, hasG, sSlot, hasS := l.lookupObjLitAccessors(base, resolvedBase, target.Name)
	if !hasG && !hasS {
		return nil, false, nil
	}
	valType := gSlot.valType
	if !hasG {
		valType = sSlot.valType
	}
	if valType != nir.TypeNumber {
		return nil, true, l.fail(target.Start, "lower.bad-type", "自增自减 %q 只支持 number，实际为 %s", n.Op, l.typeLabel(valType))
	}
	recvVal, pre, err := l.expr(base, sc, 1)
	if err != nil {
		return nil, true, err
	}
	recvName := l.tempName()
	pre = append(pre, l.emitTemp(sc, recvName, recvVal, l.pos(base.Start), recvTypeID))

	var oldExpr *nir.Expr
	if hasG {
		var readPre []nir.Stmt
		oldExpr, readPre, err = l.emitObjLitGetterRead(recvName, target.Name, gSlot, target.Start, sc)
		if err != nil {
			return nil, true, err
		}
		pre = append(pre, readPre...)
	} else {
		oldName := l.tempName()
		pre = append(pre, l.emitTemp(sc, oldName, &nir.Expr{
			Op:      nir.OpField,
			Name:    target.Name,
			Operand: localExpr(recvName, l.pos(target.Start)),
			Pos:     l.pos(target.Start),
		}, l.pos(target.Start), valType))
		oldExpr = localExpr(oldName, l.pos(target.Start))
	}

	newVal := &nir.Expr{
		Op:       nir.OpBinary,
		Operator: op,
		Left:     oldExpr,
		Right:    numberExpr(1, l.pos(n.Start)),
		Pos:      l.pos(n.Start),
	}
	if hasS {
		pre = append(pre, l.emitObjLitSetterWrite(recvName, target.Name, sSlot, newVal, n.Start, sc)...)
	} else {
		pre = append(pre, nir.Stmt{
			Op:     nir.OpSetField,
			Object: localExpr(recvName, l.pos(n.Start)),
			Name:   target.Name,
			Value:  newVal,
			Pos:    l.pos(n.Start),
		})
	}
	return pre, true, nil
}
