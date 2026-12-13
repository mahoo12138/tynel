package lower

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

type objAccessorSlot struct {
	field   string
	fnType  int
	valType int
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

// prebindNestedFunctions 在块级语句降级前扫描同块内的嵌套 FunctionDeclaration：
// - 若函数被同块内靠前的普通语句引用（词法提升），预先装箱并提前降级到块首；
// - 若函数直接自递归或被同块内靠前的另一嵌套函数相互递归引用，预先在作用域分配堆单元，
//   使闭包能安全捕获自身/对方的堆单元并在声明点回填。
func (l *lowerer) prebindNestedFunctions(stmts []frontend.Node, sc *scope) ([]nir.Stmt, map[int]bool, error) {
	type fnEntry struct {
		idx           int
		node          *frontend.Node
		decl          *frontend.Declaration
		fnTypeID      int
		needsBox      bool
		hoistToTop    bool
	}
	var entries []fnEntry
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
		if selfRec || refByEarlierFn || refByEarlierStmt {
			entries = append(entries, fnEntry{
				idx:        i,
				node:       st,
				decl:       decl,
				fnTypeID:   fnTypeID,
				needsBox:   selfRec || refByEarlierFn,
				hoistToTop: refByEarlierStmt,
			})
		}
	}
	if len(entries) == 0 {
		return nil, nil, nil
	}

	var pre []nir.Stmt
	hoisted := make(map[int]bool)

	// 第一步：为需要自递归/相互递归的嵌套函数预分配零值堆单元并登记到 sc。
	for _, e := range entries {
		if !e.needsBox {
			continue
		}
		zVal, zPre, err := l.zeroValue(e.fnTypeID, sc, e.node.Start)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, zPre...)
		boxStmts, err := l.emitBoxedDecl(sc, e.decl, e.decl.Name, zVal, e.fnTypeID, e.node.Start, false)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, boxStmts...)
	}

	// 第二步：为被靠前普通语句调用的嵌套函数提前降级并绑定/回填。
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
	if !sc.define(decl.ID, decl.Name, false) {
		return nil, l.fail(decl.Start, "lower.duplicate-name", "嵌套函数 %q 在同一个块里重复定义", decl.Name)
	}
	return append(pre, l.emitLet(sc, decl.Name, val, l.pos(stmt.Start), decl.Name, nir.DebugLocalLocal, fnTypeID, false)), nil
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
	if !sc.define(cls.ID, cls.Name, false) {
		return nil, l.fail(stmt.Start, "lower.duplicate-name", "局部类 %q 在同一个块里重复定义", cls.Name)
	}
	return append(pre, l.emitLet(sc, cls.Name, val, l.pos(stmt.Start), cls.Name, nir.DebugLocalLocal, ctorTypeID, false)), nil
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
// get/set 访问器作为隐藏闭包字段 `$get_<prop>` / `$set_<prop>` 挂载在对象实例上，零 NIR Schema 变更。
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

	// 第一遍：预先登记所有 get/set 访问器的隐藏字段与分发表，使同一对象字面量内的
	// 其他方法或访问器通过 `this.prop` 访问时也能正确走访问器调用。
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
			fieldName := "$get_" + child.Name
			l.types.ensureObjectField(typeID, fieldName, fnTypeID)
			if l.objLitGetters == nil {
				l.objLitGetters = make(map[int]map[string]objAccessorSlot)
			}
			if l.objLitGetters[typeID] == nil {
				l.objLitGetters[typeID] = make(map[string]objAccessorSlot)
			}
			l.objLitGetters[typeID][child.Name] = objAccessorSlot{field: fieldName, fnType: fnTypeID, valType: prop.Type}
		case "SetAccessor":
			prop := props[child.Name]
			if prop == nil {
				return nil, nil, l.fail(child.Start, "lower.unknown-field", "类型 %s 没有属性 %q", l.typeLabel(typeID), child.Name)
			}
			fnTypeID, err := l.types.id(child.Type)
			if err != nil {
				return nil, nil, l.fail(child.Start, "lower.bad-type", "对象 setter %q：%v", child.Name, err)
			}
			fieldName := "$set_" + child.Name
			l.types.ensureObjectField(typeID, fieldName, fnTypeID)
			if l.objLitSetters == nil {
				l.objLitSetters = make(map[int]map[string]objAccessorSlot)
			}
			if l.objLitSetters[typeID] == nil {
				l.objLitSetters[typeID] = make(map[string]objAccessorSlot)
			}
			l.objLitSetters[typeID][child.Name] = objAccessorSlot{field: fieldName, fnType: fnTypeID, valType: prop.Type}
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
			value, valuePre, err := l.valueAs(valueNode, prop.Type, "对象字段 "+child.Name, sc, depth+1)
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
			seen[child.Name] = true
			seen["$get_"+child.Name] = true
			getterVal, getterPre, err := l.liftArrow(child, sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, getterPre...)
			pre = append(pre, nir.Stmt{
				Op:     nir.OpSetField,
				Object: localExpr(objName, cPos),
				Name:   "$get_" + child.Name,
				Value:  getterVal,
				Pos:    cPos,
			})
		case "SetAccessor":
			seen[child.Name] = true
			seen["$set_"+child.Name] = true
			setterVal, setterPre, err := l.liftArrow(child, sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, setterPre...)
			pre = append(pre, nir.Stmt{
				Op:     nir.OpSetField,
				Object: localExpr(objName, cPos),
				Name:   "$set_" + child.Name,
				Value:  setterVal,
				Pos:    cPos,
			})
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

// tryObjectLiteralGetter 尝试按对象字面量隐藏 `$get_<prop>` 闭包字段降低属性读取。
func (l *lowerer) tryObjectLiteralGetter(n, base *frontend.Node, resolvedBase *frontend.Type, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if len(l.objLitGetters) == 0 {
		return nil, nil, false, nil
	}
	recvTypeID := 0
	if base.Kind == "ThisKeyword" && l.thisType != 0 {
		recvTypeID = l.thisType
	} else if resolvedBase != nil {
		id, err := l.types.id(resolvedBase)
		if err != nil {
			return nil, nil, false, nil
		}
		recvTypeID = id
	}
	slots := l.objLitGetters[recvTypeID]
	if slots == nil {
		return nil, nil, false, nil
	}
	slot, ok := slots[n.Name]
	if !ok {
		return nil, nil, false, nil
	}
	pos := l.pos(n.Start)
	recvVal, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	fnName := l.tempName()
	pre = append(pre, l.emitTemp(sc, fnName, &nir.Expr{
		Op:      nir.OpField,
		Name:    slot.field,
		Operand: recvVal,
		Pos:     pos,
	}, pos, slot.fnType))
	resName := l.tempName()
	pre = append(pre, l.emitTemp(sc, resName, &nir.Expr{
		Op:     nir.OpInvoke,
		Callee: localExpr(fnName, pos),
		Type:   slot.valType,
		Pos:    pos,
	}, pos, slot.valType))
	return localExpr(resName, pos), pre, true, nil
}

// tryObjectLiteralSetter 尝试按对象字面量隐藏 `$set_<prop>` 闭包字段降低属性写入。
func (l *lowerer) tryObjectLiteralSetter(n, target, base, rhs *frontend.Node, resolvedBase *frontend.Type, sc *scope) ([]nir.Stmt, bool, error) {
	if len(l.objLitSetters) == 0 {
		return nil, false, nil
	}
	recvTypeID := 0
	if base.Kind == "ThisKeyword" && l.thisType != 0 {
		recvTypeID = l.thisType
	} else if resolvedBase != nil {
		id, err := l.types.id(resolvedBase)
		if err != nil {
			return nil, false, nil
		}
		recvTypeID = id
	}
	slots := l.objLitSetters[recvTypeID]
	if slots == nil {
		return nil, false, nil
	}
	slot, ok := slots[target.Name]
	if !ok {
		return nil, false, nil
	}
	pos := l.pos(n.Start)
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
	fnName := l.tempName()
	pre = append(pre, l.emitTemp(sc, fnName, &nir.Expr{
		Op:      nir.OpField,
		Name:    slot.field,
		Operand: localExpr(recvName, pos),
		Pos:     pos,
	}, pos, slot.fnType))
	pre = append(pre, nir.Stmt{
		Op: nir.OpDiscard,
		Value: &nir.Expr{
			Op:     nir.OpInvoke,
			Callee: localExpr(fnName, pos),
			Args:   []nir.Expr{*valExpr},
			Type:   nir.TypeVoid,
			Pos:    pos,
		},
		Pos: pos,
	})
	return pre, true, nil
}
