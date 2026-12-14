package lower

import (
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func hasSpreadNode(nodes []frontend.Node) bool {
	for i := range nodes {
		if nodes[i].Kind == "SpreadElement" || nodes[i].Kind == "SpreadAssignment" {
			return true
		}
	}
	return false
}

// convertExprToType 将已求值的 NIR 表达式从 gotID 转换为目标类型 wantID
//（支持同类型、Error 子类提 $err、子联合重装箱、联合成员装箱）。
func (l *lowerer) convertExprToType(val *nir.Expr, gotID, wantID int, offset int, sc *scope, pre []nir.Stmt) (*nir.Expr, []nir.Stmt, error) {
	if gotID == wantID {
		return val, pre, nil
	}
	pos := l.pos(offset)
	if l.errorObjIDs[gotID] && l.types.isError(wantID) {
		return &nir.Expr{Op: nir.OpField, Name: "$err", Operand: val, Pos: pos}, pre, nil
	}
	if l.errorObjIDs[gotID] && l.types.isUnionMember(wantID, l.types.errorType()) {
		errExpr := &nir.Expr{Op: nir.OpField, Name: "$err", Operand: val, Pos: pos}
		return l.wrapValue(errExpr, wantID, offset, sc, pre)
	}
	if l.types.isSubUnion(gotID, wantID) {
		return l.rewrapUnion(val, gotID, wantID, offset, sc, pre)
	}
	if l.types.isUnionMember(wantID, gotID) {
		return l.wrapValue(val, wantID, offset, sc, pre)
	}
	return nil, nil, l.fail(offset, "lower.bad-type", "值类型是 %s，需要 %s", l.typeLabel(gotID), l.typeLabel(wantID))
}

// stripUndefinedAndConvert 在已知 val 不是 undefined 的分支中，将可选字段类型 srcID
// 拆箱并转换为目标必填类型 wantID。
func (l *lowerer) stripUndefinedAndConvert(val *nir.Expr, srcID, wantID int, offset int, sc *scope) (*nir.Expr, []nir.Stmt, error) {
	if srcID == wantID {
		return val, nil, nil
	}
	pos := l.pos(offset)
	if l.types.isUnionMember(srcID, wantID) {
		uName := l.tempName()
		l.addTempBinding(sc, uName, wantID, pos)
		return localExpr(uName, pos), []nir.Stmt{{
			Op:    nir.OpUnwrap,
			Name:  uName,
			Type:  wantID,
			Value: val,
			Pos:   pos,
		}}, nil
	}
	if l.types.isSubUnion(wantID, srcID) {
		return l.rewrapUnion(val, srcID, wantID, offset, sc, nil)
	}
	if def := l.types.unionDef(srcID); def != nil {
		if payload, nullish, ok := nullishMembers(def); ok && nullish == nir.TypeUndefined {
			uName := l.tempName()
			l.addTempBinding(sc, uName, payload, pos)
			pre := []nir.Stmt{{
				Op:    nir.OpUnwrap,
				Name:  uName,
				Type:  payload,
				Value: val,
				Pos:   pos,
			}}
			return l.convertExprToType(localExpr(uName, pos), payload, wantID, offset, sc, pre)
		}
	}
	return l.convertExprToType(val, srcID, wantID, offset, sc, nil)
}

// arraySpreadBuilder 按严格从左到右顺序将普通元素、数组展开与元组展开组装成新分配的 T[]，
// 保证即使只有单个 `[...xs]` 也会分配新切片并与原数组引用隔离。
type arraySpreadBuilder struct {
	l         *lowerer
	sc        *scope
	typeID    int
	elementID int
	pre       []nir.Stmt
	accName   string
	pending   []nir.Expr
}

func (b *arraySpreadBuilder) emitEmpty(pos *nir.Pos) string {
	name := b.l.tempName()
	b.l.addTempBinding(b.sc, name, b.typeID, pos)
	b.pre = append(b.pre, nir.Stmt{
		Op:   nir.OpArray,
		Name: name,
		Type: b.typeID,
		Pos:  pos,
	})
	return name
}

func (b *arraySpreadBuilder) concatSlice(rightExpr *nir.Expr, pos *nir.Pos) {
	leftName := b.accName
	if leftName == "" {
		// 单个 [...xs] 也通过 array_concat([], xs) 分配独立副本，防止共享底层数组。
		leftName = b.emitEmpty(pos)
	}
	outName := b.l.tempName()
	b.pre = append(b.pre, b.l.emitTemp(b.sc, outName, &nir.Expr{
		Op:       nir.OpNative,
		Function: "tynel.collections.array_concat",
		Args:     []nir.Expr{*localExpr(leftName, pos), *rightExpr},
		TypeArgs: []int{b.elementID},
		Type:     b.typeID,
		Pos:      pos,
	}, pos, b.typeID))
	b.accName = outName
}

func (b *arraySpreadBuilder) flushPending(pos *nir.Pos) {
	if len(b.pending) == 0 {
		return
	}
	segName := b.l.tempName()
	b.l.addTempBinding(b.sc, segName, b.typeID, pos)
	b.pre = append(b.pre, nir.Stmt{
		Op:    nir.OpArray,
		Name:  segName,
		Type:  b.typeID,
		Items: b.pending,
		Pos:   pos,
	})
	b.pending = nil
	if b.accName == "" {
		b.accName = segName
	} else {
		b.concatSlice(localExpr(segName, pos), pos)
	}
}

func (b *arraySpreadBuilder) appendItem(val *nir.Expr, pos *nir.Pos) {
	if val.Op != nir.OpLocal {
		tmp := b.l.tempName()
		b.pre = append(b.pre, b.l.emitTemp(b.sc, tmp, val, pos, b.elementID))
		val = localExpr(tmp, pos)
	}
	b.pending = append(b.pending, *val)
}

func (b *arraySpreadBuilder) appendArraySpread(src *frontend.Node, srcID int, srcElemID int, depth int) error {
	pos := b.l.pos(src.Start)
	b.flushPending(pos)
	srcVal, srcPre, err := b.l.expr(src, b.sc, depth+1)
	if err != nil {
		return err
	}
	b.pre = append(b.pre, srcPre...)
	srcName := b.l.tempName()
	b.pre = append(b.pre, b.l.emitTemp(b.sc, srcName, srcVal, pos, srcID))
	if srcElemID == b.elementID {
		b.concatSlice(localExpr(srcName, pos), pos)
		return nil
	}
	// 元素类型不同（如 number[] 展开到 (number | string)[] 或子类数组展开到 Error[]）：
	// 通过 OpWhile + array_append 逐个转换并追加。
	if b.accName == "" {
		b.accName = b.emitEmpty(pos)
	}
	mutAcc := b.l.tempName()
	b.pre = append(b.pre, b.l.emitLet(b.sc, mutAcc, localExpr(b.accName, pos), pos, "", nir.DebugLocalTemporary, b.typeID, true))
	idxName := b.l.tempName()
	b.pre = append(b.pre, b.l.emitLet(b.sc, idxName, numberExpr(0, pos), pos, "", nir.DebugLocalTemporary, nir.TypeNumber, true))

	loopID := b.l.nextLoop + 1
	b.l.nextLoop = loopID
	loopSc := b.l.childScope(b.sc, nir.DebugScopeLoop, src)
	rawElem := b.l.tempName()
	b.l.addTempBinding(loopSc, rawElem, srcElemID, pos)
	body := []nir.Stmt{{
		Op:    nir.OpIndex,
		Name:  rawElem,
		Type:  srcElemID,
		Value: localExpr(srcName, pos),
		Index: localExpr(idxName, pos),
		Pos:   pos,
	}}
	convExpr, convPre, err := b.l.convertExprToType(localExpr(rawElem, pos), srcElemID, b.elementID, src.Start, loopSc, nil)
	if err != nil {
		return err
	}
	body = append(body, convPre...)
	body = append(body,
		nir.Stmt{
			Op:   nir.OpSet,
			Name: mutAcc,
			Value: &nir.Expr{
				Op:       nir.OpNative,
				Function: "tynel.collections.array_append",
				Args:     []nir.Expr{*localExpr(mutAcc, pos), *convExpr},
				TypeArgs: []int{b.elementID},
				Type:     b.typeID,
				Pos:      pos,
			},
			Pos: pos,
		},
		nir.Stmt{
			Op:   nir.OpSet,
			Name: idxName,
			Value: &nir.Expr{
				Op:       nir.OpBinary,
				Operator: "+",
				Left:     localExpr(idxName, pos),
				Right:    numberExpr(1, pos),
				Pos:      pos,
			},
			Pos: pos,
		},
	)
	cond := &nir.Expr{
		Op:       nir.OpCompare,
		Operator: "<",
		Left:     localExpr(idxName, pos),
		Right:    &nir.Expr{Op: nir.OpLen, Operand: localExpr(srcName, pos), Pos: pos},
		Pos:      pos,
	}
	b.pre = append(b.pre, nir.Stmt{
		Op:   nir.OpWhile,
		Cond: cond,
		Body: body,
		ID:   loopID,
		Pos:  pos,
	})
	b.accName = mutAcc
	return nil
}

func (b *arraySpreadBuilder) appendTupleSpread(src *frontend.Node, srcID int, tupDef *nir.TypeDef, depth int) error {
	pos := b.l.pos(src.Start)
	srcVal, srcPre, err := b.l.expr(src, b.sc, depth+1)
	if err != nil {
		return err
	}
	b.pre = append(b.pre, srcPre...)
	tupName := b.l.tempName()
	b.pre = append(b.pre, b.l.emitTemp(b.sc, tupName, srcVal, pos, srcID))
	for j, elemID := range tupDef.Elements {
		idxExpr := nir.Number(float64(j))
		idxExpr.Pos = pos
		rawName := b.l.tempName()
		b.l.addTempBinding(b.sc, rawName, elemID, pos)
		b.pre = append(b.pre, nir.Stmt{
			Op:    nir.OpIndex,
			Name:  rawName,
			Type:  elemID,
			Value: localExpr(tupName, pos),
			Index: &idxExpr,
			Pos:   pos,
		})
		convExpr, convPre, err := b.l.convertExprToType(localExpr(rawName, pos), elemID, b.elementID, src.Start, b.sc, nil)
		if err != nil {
			return err
		}
		b.pre = append(b.pre, convPre...)
		b.appendItem(convExpr, pos)
	}
	return nil
}

func (b *arraySpreadBuilder) finish(offset int) (*nir.Expr, []nir.Stmt) {
	pos := b.l.pos(offset)
	b.flushPending(pos)
	if b.accName == "" {
		b.accName = b.emitEmpty(pos)
	}
	return localExpr(b.accName, pos), b.pre
}

// lowerArraySpreadNodes 降低含 SpreadElement 的数组元素序列（供数组字面量与 rest 实参共用）。
func (l *lowerer) lowerArraySpreadNodes(nodes []frontend.Node, typeID, elementID int, sc *scope, depth, offset int) (*nir.Expr, []nir.Stmt, error) {
	b := &arraySpreadBuilder{
		l:         l,
		sc:        sc,
		typeID:    typeID,
		elementID: elementID,
	}
	for i := range nodes {
		child := &nodes[i]
		if child.Kind == "OmittedExpression" {
			return nil, nil, l.fail(child.Start, "lower.unsupported-array", "数组字面量不支持空洞元素")
		}
		if child.Kind != "SpreadElement" {
			val, vPre, err := l.valueAs(child, elementID, "数组元素", sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			b.pre = append(b.pre, vPre...)
			b.appendItem(val, l.pos(child.Start))
			continue
		}
		if len(child.Children) != 1 || child.Children[0].Type == nil {
			return nil, nil, l.fail(child.Start, "lower.bad-type", "数组展开缺少操作数或类型摘要")
		}
		inner := &child.Children[0]
		innerType := l.facts.ResolveType(inner.Type)
		innerID, err := l.types.id(innerType)
		if err != nil {
			return nil, nil, l.fail(inner.Start, "lower.bad-type", "数组展开操作数：%v", err)
		}
		switch innerType.Kind {
		case frontend.KindArray:
			arrDef := l.types.arrayDef(innerID)
			if arrDef == nil {
				return nil, nil, l.fail(inner.Start, "lower.bad-type", "数组展开操作数不是数组类型")
			}
			if err := b.appendArraySpread(inner, innerID, arrDef.Element, depth); err != nil {
				return nil, nil, err
			}
		case frontend.KindTuple:
			tupDef := l.types.tupleDef(innerID)
			if tupDef == nil {
				return nil, nil, l.fail(inner.Start, "lower.bad-type", "数组展开操作数不是元组类型")
			}
			if err := b.appendTupleSpread(inner, innerID, tupDef, depth); err != nil {
				return nil, nil, err
			}
		default:
			return nil, nil, l.fail(inner.Start, "lower.bad-type", "数组展开只支持数组或定长元组，实际为 %s", innerType.Kind)
		}
	}
	expr, pre := b.finish(offset)
	return expr, pre, nil
}

// lowerTupleSpread 降低含定长元组展开的元组字面量（如 `[...pair, true]`）。
func (l *lowerer) lowerTupleSpread(n *frontend.Node, typeID int, def *nir.TypeDef, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	var pre []nir.Stmt
	items := make([]nir.Expr, 0, len(def.Elements))
	slot := 0
	for i := range n.Children {
		child := &n.Children[i]
		if child.Kind == "OmittedExpression" {
			return nil, nil, l.fail(child.Start, "lower.unsupported-array", "元组字面量不支持空洞元素")
		}
		if child.Kind != "SpreadElement" {
			if slot >= len(def.Elements) {
				return nil, nil, l.fail(child.Start, "lower.bad-type", "元组字面量元素个数超出目标长度 %d", len(def.Elements))
			}
			val, vPre, err := l.valueAs(child, def.Elements[slot], "元组元素", sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, vPre...)
			name := l.tempName()
			pre = append(pre, l.emitTemp(sc, name, val, l.pos(child.Start), def.Elements[slot]))
			items = append(items, *localExpr(name, l.pos(child.Start)))
			slot++
			continue
		}
		if len(child.Children) != 1 || child.Children[0].Type == nil {
			return nil, nil, l.fail(child.Start, "lower.bad-type", "元组展开缺少操作数或类型摘要")
		}
		inner := &child.Children[0]
		innerType := l.facts.ResolveType(inner.Type)
		innerID, err := l.types.id(innerType)
		if err != nil {
			return nil, nil, l.fail(inner.Start, "lower.bad-type", "元组展开操作数：%v", err)
		}
		tupDef := l.types.tupleDef(innerID)
		if tupDef == nil {
			return nil, nil, l.fail(inner.Start, "lower.bad-type", "元组字面量中只能展开定长元组，实际为 %s", innerType.Kind)
		}
		pos := l.pos(inner.Start)
		tupVal, tupPre, err := l.expr(inner, sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, tupPre...)
		tupName := l.tempName()
		pre = append(pre, l.emitTemp(sc, tupName, tupVal, pos, innerID))
		for j, elemID := range tupDef.Elements {
			if slot >= len(def.Elements) {
				return nil, nil, l.fail(inner.Start, "lower.bad-type", "元组展开后元素个数超出目标长度 %d", len(def.Elements))
			}
			idxExpr := nir.Number(float64(j))
			idxExpr.Pos = pos
			rawName := l.tempName()
			l.addTempBinding(sc, rawName, elemID, pos)
			pre = append(pre, nir.Stmt{
				Op:    nir.OpIndex,
				Name:  rawName,
				Type:  elemID,
				Value: localExpr(tupName, pos),
				Index: &idxExpr,
				Pos:   pos,
			})
			convExpr, convPre, err := l.convertExprToType(localExpr(rawName, pos), elemID, def.Elements[slot], inner.Start, sc, nil)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, convPre...)
			if convExpr.Op != nir.OpLocal {
				tmp := l.tempName()
				pre = append(pre, l.emitTemp(sc, tmp, convExpr, pos, def.Elements[slot]))
				convExpr = localExpr(tmp, pos)
			}
			items = append(items, *convExpr)
			slot++
		}
	}
	if slot < len(def.Elements) {
		var err error
		items, pre, err = l.padOptionalTupleTrailing(items, pre, def.Elements, n.Start, sc)
		if err != nil {
			return nil, nil, err
		}
	}
	name := l.tempName()
	l.addTempBinding(sc, name, typeID, l.pos(n.Start))
	pre = append(pre, nir.Stmt{Op: nir.OpTuple, Name: name, Type: typeID, Items: items, Pos: l.pos(n.Start)})
	return localExpr(name, l.pos(n.Start)), pre, nil
}

// padOptionalTupleTrailing 为省略尾部可选位置的元组字面量补齐 undefined（装箱到目标联合）。
func (l *lowerer) padOptionalTupleTrailing(items []nir.Expr, pre []nir.Stmt, elems []int, offset int, sc *scope) ([]nir.Expr, []nir.Stmt, error) {
	pos := l.pos(offset)
	for i := len(items); i < len(elems); i++ {
		elemID := elems[i]
		undef := &nir.Expr{Op: nir.OpUndefined, Pos: pos}
		if elemID == nir.TypeUndefined {
			name := l.tempName()
			pre = append(pre, l.emitTemp(sc, name, undef, pos, nir.TypeUndefined))
			items = append(items, *localExpr(name, pos))
			continue
		}
		if l.types.isUnionMember(elemID, nir.TypeUndefined) {
			name := l.tempName()
			l.addTempBinding(sc, name, elemID, pos)
			pre = append(pre, nir.Stmt{
				Op:    nir.OpWrap,
				Name:  name,
				Type:  elemID,
				Value: undef,
				Pos:   pos,
			})
			items = append(items, *localExpr(name, pos))
			continue
		}
		return nil, nil, l.fail(offset, "lower.bad-type", "元组字面量有 %d 个元素，类型需要 %d 个", len(items), len(elems))
	}
	return items, pre, nil
}

// propOverwrittenLater 检查对象字面量下标 idx 处的属性赋值是否会被后续项无条件覆写。
func (l *lowerer) propOverwrittenLater(children []frontend.Node, idx int, propName string) bool {
	for j := idx + 1; j < len(children); j++ {
		c := &children[j]
		if (c.Kind == "PropertyAssignment" || c.Kind == "ShorthandPropertyAssignment") && c.Name == propName {
			return true
		}
		if c.Kind == "SpreadAssignment" && len(c.Children) == 1 && c.Children[0].Type != nil {
			srcType := l.facts.ResolveType(c.Children[0].Type)
			if srcType.Kind == frontend.KindObject {
				for k := range srcType.Properties {
					if srcType.Properties[k].Name == propName && !srcType.Properties[k].Optional {
						return true
					}
				}
			}
		}
	}
	return false
}

// objectLiteralSpreadAs 按严格从左到右求值顺序降低含 SpreadAssignment 的对象字面量：
// 右侧覆写左侧；被覆写项的副作用完整保留；可选源属性覆写已有字段时用 OpSelect 保留非 undefined 语义。
func (l *lowerer) objectLiteralSpreadAs(n *frontend.Node, typeID int, def *nir.TypeDef, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	props := make(map[string]*nir.TypeProperty, len(def.Properties))
	for i := range def.Properties {
		props[def.Properties[i].Name] = &def.Properties[i]
	}
	type fieldSlot struct {
		expr     *nir.Expr
		hasValue bool
	}
	state := make(map[string]*fieldSlot, len(def.Properties))
	var pre []nir.Stmt

	for i := range n.Children {
		child := &n.Children[i]
		switch child.Kind {
		case "PropertyAssignment", "ShorthandPropertyAssignment":
			if child.Name == "" || len(child.Children) != 1 {
				return nil, nil, l.fail(child.Start, "lower.unsupported-object", "对象字段必须是 name: value 或简写属性形式")
			}
			valueNode := &child.Children[0]
			prop := props[child.Name]
			if prop == nil || l.propOverwrittenLater(n.Children, i, child.Name) {
				// 仍按源码顺序求值以保留副作用，但不强制转换到最终目标属性类型。
				val, valPre, err := l.expr(valueNode, sc, depth+1)
				if err != nil {
					return nil, nil, err
				}
				pre = append(pre, valPre...)
				pre = append(pre, nir.Stmt{Op: nir.OpDiscard, Value: val, Pos: l.pos(valueNode.Start)})
				continue
			}
			val, valPre, err := l.valueAs(valueNode, prop.Type, "对象字段 "+child.Name, sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, valPre...)
			tmp := l.tempName()
			pre = append(pre, l.emitTemp(sc, tmp, val, l.pos(valueNode.Start), prop.Type))
			state[child.Name] = &fieldSlot{expr: localExpr(tmp, l.pos(valueNode.Start)), hasValue: true}

		case "SpreadAssignment":
			if len(child.Children) != 1 || child.Children[0].Type == nil {
				return nil, nil, l.fail(child.Start, "lower.bad-type", "对象展开缺少源表达式或类型摘要")
			}
			srcNode := &child.Children[0]
			srcType := l.facts.ResolveType(srcNode.Type)
			if srcType.Kind != frontend.KindObject {
				return nil, nil, l.fail(srcNode.Start, "lower.bad-type", "对象展开源必须是静态对象类型，实际为 %s", srcType.Kind)
			}
			srcID, err := l.types.id(srcType)
			if err != nil {
				return nil, nil, l.fail(srcNode.Start, "lower.bad-type", "对象展开源：%v", err)
			}
			srcDef := l.types.objectDef(srcID)
			if srcDef == nil {
				return nil, nil, l.fail(srcNode.Start, "lower.bad-type", "对象展开源没有静态布局")
			}
			pos := l.pos(srcNode.Start)
			srcVal, srcPre, err := l.expr(srcNode, sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, srcPre...)
			srcName := l.tempName()
			pre = append(pre, l.emitTemp(sc, srcName, srcVal, pos, srcID))

			srcPropByName := make(map[string]*nir.TypeProperty, len(srcDef.Properties))
			for j := range srcDef.Properties {
				sp := &srcDef.Properties[j]
				if l.isHiddenAccessorField(srcID, sp.Name) {
					continue
				}
				srcPropByName[sp.Name] = sp
			}
			// 按源对象类型的源码声明/枚举顺序读取属性，而非 NIR 规范化排序后的物理布局顺序；
			// 即使目标类型不保留该属性，也必须先求值以保留 getter 副作用。
			orderedProps := make([]*nir.TypeProperty, 0, len(srcPropByName))
			visitedProps := make(map[string]bool, len(srcPropByName))
			for j := range srcType.Properties {
				name := srcType.Properties[j].Name
				if sp, ok := srcPropByName[name]; ok && !visitedProps[name] {
					orderedProps = append(orderedProps, sp)
					visitedProps[name] = true
				}
			}
			for j := range srcDef.Properties {
				sp := &srcDef.Properties[j]
				if l.isHiddenAccessorField(srcID, sp.Name) || visitedProps[sp.Name] {
					continue
				}
				orderedProps = append(orderedProps, sp)
				visitedProps[sp.Name] = true
			}
			for _, sp := range orderedProps {
				fieldExpr, readPre, err := l.readObjectField(srcName, srcID, sp.Name, child.Start, sc)
				if err != nil {
					return nil, nil, err
				}
				pre = append(pre, readPre...)
				prop := props[sp.Name]
				if prop == nil {
					continue
				}
				prev := state[sp.Name]
				if sp.Optional && prev != nil && prev.hasValue {
					// 源属性为可选（T | undefined）且前面已有值：仅在源属性非 undefined 时覆盖。
					elseScope := l.childScope(sc, nir.DebugScopePrelude, child)
					var elseVal *nir.Expr
					var elsePre []nir.Stmt
					if prop.Optional {
						elseVal, elsePre, err = l.convertExprToType(fieldExpr, sp.Type, prop.Type, child.Start, elseScope, nil)
					} else {
						elseVal, elsePre, err = l.stripUndefinedAndConvert(fieldExpr, sp.Type, prop.Type, child.Start, elseScope)
					}
					if err != nil {
						return nil, nil, err
					}
					selName := l.tempName()
					l.addTempBinding(sc, selName, prop.Type, pos)
					pre = append(pre, nir.Stmt{
						Op:        nir.OpSelect,
						Name:      selName,
						Cond:      &nir.Expr{Op: nir.OpIs, Type: nir.TypeUndefined, Operand: fieldExpr, Pos: pos},
						ThenValue: prev.expr,
						Else:      elsePre,
						ElseValue: elseVal,
						Type:      prop.Type,
						Pos:       pos,
					})
					state[sp.Name] = &fieldSlot{expr: localExpr(selName, pos), hasValue: true}
					continue
				}
				convExpr, convPre, err := l.convertExprToType(fieldExpr, sp.Type, prop.Type, child.Start, sc, nil)
				if err != nil {
					return nil, nil, err
				}
				pre = append(pre, convPre...)
				if convExpr.Op != nir.OpLocal {
					tmp := l.tempName()
					pre = append(pre, l.emitTemp(sc, tmp, convExpr, pos, prop.Type))
					convExpr = localExpr(tmp, pos)
				}
				state[sp.Name] = &fieldSlot{expr: convExpr, hasValue: true}
			}

		default:
			return nil, nil, l.fail(child.Start, "lower.unsupported-object", "对象字面量不支持节点 %s", child.Kind)
		}
	}

	fields := make([]nir.ObjectField, 0, len(def.Properties))
	for i := range def.Properties {
		prop := &def.Properties[i]
		if slot := state[prop.Name]; slot != nil && slot.hasValue {
			fields = append(fields, nir.ObjectField{Name: prop.Name, Value: *slot.expr})
			continue
		}
		if !prop.Optional {
			return nil, nil, l.fail(n.Start, "lower.missing-field", "对象字面量缺少必填字段 %q", prop.Name)
		}
		uName := l.tempName()
		l.addTempBinding(sc, uName, prop.Type, l.pos(n.Start))
		pre = append(pre, nir.Stmt{
			Op:    nir.OpWrap,
			Name:  uName,
			Type:  prop.Type,
			Value: &nir.Expr{Op: nir.OpUndefined, Pos: l.pos(n.Start)},
			Pos:   l.pos(n.Start),
		})
		fields = append(fields, nir.ObjectField{Name: prop.Name, Value: *localExpr(uName, l.pos(n.Start))})
	}
	name := l.tempName()
	l.addTempBinding(sc, name, typeID, l.pos(n.Start))
	pre = append(pre, nir.Stmt{Op: nir.OpObject, Name: name, Type: typeID, Fields: fields, Pos: l.pos(n.Start)})
	return localExpr(name, l.pos(n.Start)), pre, nil
}

// lowerCallArgsWithSpread 按严格从左到右顺序降低含 SpreadElement 的调用实参列表：
// 定长元组展开可摊平到固定参数位或跨越到尾部 rest 参数；动态数组展开进入尾部 rest 参数并做浅拷贝隔离。
func (l *lowerer) lowerCallArgsWithSpread(args []frontend.Node, paramIDs []int, hasDefault []bool, optional []bool, restIdx int, sc *scope, depth int, offset int) ([]nir.Expr, []nir.Stmt, error) {
	fixedCount := len(paramIDs)
	var restBuilder *arraySpreadBuilder
	if restIdx >= 0 {
		fixedCount = restIdx
		restArrID := paramIDs[restIdx]
		restDef := l.types.arrayDef(restArrID)
		if restDef == nil {
			return nil, nil, l.fail(offset, "lower.bad-type", "剩余参数类型不是数组")
		}
		restBuilder = &arraySpreadBuilder{
			l:         l,
			sc:        sc,
			typeID:    restArrID,
			elementID: restDef.Element,
		}
	}

	var pre []nir.Stmt
	fixedExprs := make([]nir.Expr, 0, fixedCount)

	pushRestPre := func() {
		if restBuilder != nil && len(restBuilder.pre) > 0 {
			pre = append(pre, restBuilder.pre...)
			restBuilder.pre = nil
		}
	}

	for i := range args {
		arg := &args[i]
		if arg.Kind != "SpreadElement" {
			if len(fixedExprs) < fixedCount {
				slot := len(fixedExprs)
				val, vPre, err := l.valueAs(arg, paramIDs[slot], "调用的实参", sc, depth+1)
				if err != nil {
					return nil, nil, err
				}
				pre = append(pre, vPre...)
				tmp := l.tempName()
				pre = append(pre, l.emitTemp(sc, tmp, val, l.pos(arg.Start), paramIDs[slot]))
				fixedExprs = append(fixedExprs, *localExpr(tmp, l.pos(arg.Start)))
			} else {
				if restBuilder == nil {
					return nil, nil, l.fail(arg.Start, "lower.bad-arity", "调用实参过多")
				}
				val, vPre, err := l.valueAs(arg, restBuilder.elementID, "剩余实参", sc, depth+1)
				if err != nil {
					return nil, nil, err
				}
				restBuilder.pre = append(restBuilder.pre, vPre...)
				restBuilder.appendItem(val, l.pos(arg.Start))
				pushRestPre()
			}
			continue
		}

		if len(arg.Children) != 1 || arg.Children[0].Type == nil {
			return nil, nil, l.fail(arg.Start, "lower.bad-type", "调用点展开缺少操作数或类型摘要")
		}
		inner := &arg.Children[0]
		innerType := l.facts.ResolveType(inner.Type)
		innerID, err := l.types.id(innerType)
		if err != nil {
			return nil, nil, l.fail(inner.Start, "lower.bad-type", "调用点展开操作数：%v", err)
		}
		switch innerType.Kind {
		case frontend.KindTuple:
			tupDef := l.types.tupleDef(innerID)
			if tupDef == nil {
				return nil, nil, l.fail(inner.Start, "lower.bad-type", "调用点展开操作数不是元组")
			}
			pos := l.pos(inner.Start)
			tupVal, tupPre, err := l.expr(inner, sc, depth+1)
			if err != nil {
				return nil, nil, err
			}
			pre = append(pre, tupPre...)
			tupName := l.tempName()
			pre = append(pre, l.emitTemp(sc, tupName, tupVal, pos, innerID))
			for j, elemID := range tupDef.Elements {
				idxExpr := nir.Number(float64(j))
				idxExpr.Pos = pos
				rawName := l.tempName()
				l.addTempBinding(sc, rawName, elemID, pos)
				pre = append(pre, nir.Stmt{
					Op:    nir.OpIndex,
					Name:  rawName,
					Type:  elemID,
					Value: localExpr(tupName, pos),
					Index: &idxExpr,
					Pos:   pos,
				})
				if len(fixedExprs) < fixedCount {
					slot := len(fixedExprs)
					convExpr, convPre, err := l.convertExprToType(localExpr(rawName, pos), elemID, paramIDs[slot], inner.Start, sc, nil)
					if err != nil {
						return nil, nil, err
					}
					pre = append(pre, convPre...)
					if convExpr.Op != nir.OpLocal {
						tmp := l.tempName()
						pre = append(pre, l.emitTemp(sc, tmp, convExpr, pos, paramIDs[slot]))
						convExpr = localExpr(tmp, pos)
					}
					fixedExprs = append(fixedExprs, *convExpr)
				} else {
					if restBuilder == nil {
						return nil, nil, l.fail(inner.Start, "lower.bad-arity", "元组展开后的实参数量超出函数形参个数")
					}
					convExpr, convPre, err := l.convertExprToType(localExpr(rawName, pos), elemID, restBuilder.elementID, inner.Start, sc, nil)
					if err != nil {
						return nil, nil, err
					}
					restBuilder.pre = append(restBuilder.pre, convPre...)
					restBuilder.appendItem(convExpr, pos)
					pushRestPre()
				}
			}

		case frontend.KindArray:
			if restBuilder == nil || len(fixedExprs) < fixedCount {
				return nil, nil, l.fail(inner.Start, "lower.unsupported-spread", "动态数组展开只能传入尾部剩余参数位")
			}
			arrDef := l.types.arrayDef(innerID)
			if arrDef == nil {
				return nil, nil, l.fail(inner.Start, "lower.bad-type", "调用点展开操作数不是数组")
			}
			if err := restBuilder.appendArraySpread(inner, innerID, arrDef.Element, depth); err != nil {
				return nil, nil, err
			}
			pushRestPre()

		default:
			return nil, nil, l.fail(inner.Start, "lower.bad-type", "调用点展开只支持数组或定长元组，实际为 %s", innerType.Kind)
		}
	}

	pos := l.pos(offset)
	for i := len(fixedExprs); i < fixedCount; i++ {
		if !optional[i] && !hasDefault[i] {
			return nil, nil, l.fail(offset, "lower.bad-arity", "调用缺少第 %d 个必填实参", i+1)
		}
		if !l.types.isUnionMember(paramIDs[i], nir.TypeUndefined) {
			return nil, nil, l.fail(offset, "lower.bad-type", "第 %d 个可选/默认参数不是包含 undefined 的联合", i+1)
		}
		name := l.tempName()
		l.addTempBinding(sc, name, paramIDs[i], pos)
		pre = append(pre, nir.Stmt{
			Op:    nir.OpWrap,
			Name:  name,
			Type:  paramIDs[i],
			Value: &nir.Expr{Op: nir.OpUndefined, Pos: pos},
			Pos:   pos,
		})
		fixedExprs = append(fixedExprs, *localExpr(name, pos))
	}
	if restBuilder != nil {
		restExpr, restPre := restBuilder.finish(offset)
		pre = append(pre, restPre...)
		fixedExprs = append(fixedExprs, *restExpr)
	}
	return fixedExprs, pre, nil
}

// lowerInExpr 降低 `"prop" in obj`：对静态对象或纯对象联合按运行时标签与可选属性定义性求值。
func (l *lowerer) lowerInExpr(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	if len(n.Children) != 2 {
		return nil, nil, l.fail(n.Start, "lower.bad-arity", "in 运算需要两个操作数")
	}
	lhsNode, rhsNode := &n.Children[0], &n.Children[1]
	if (lhsNode.Kind != "StringLiteral" && lhsNode.Kind != "NoSubstitutionTemplateLiteral") || lhsNode.Name == "" {
		return nil, nil, l.fail(lhsNode.Start, "lower.unsupported-expr", "in 左侧必须是非空字符串字面量")
	}
	propName := lhsNode.Name
	pos := l.pos(n.Start)

	rhsReadID, err := l.storageReadType(rhsNode)
	if err != nil {
		return nil, nil, l.fail(rhsNode.Start, "lower.bad-type", "in 右操作数：%v", err)
	}
	rhsVal, pre, err := l.storageValue(rhsNode, sc, depth+1)
	if err != nil {
		return nil, nil, err
	}
	rhsName := l.tempName()
	pre = append(pre, l.emitTemp(sc, rhsName, rhsVal, l.pos(rhsNode.Start), rhsReadID))
	rhsRef := localExpr(rhsName, l.pos(rhsNode.Start))

	if uDef := l.types.unionDef(rhsReadID); uDef != nil {
		var checks []*nir.Expr
		for _, mID := range uDef.Members {
			objDef := l.types.objectDef(mID)
			if objDef == nil {
				continue
			}
			var prop *nir.TypeProperty
			for j := range objDef.Properties {
				if objDef.Properties[j].Name == propName {
					prop = &objDef.Properties[j]
					break
				}
			}
			if prop == nil {
				continue
			}
			isExpr := &nir.Expr{Op: nir.OpIs, Type: mID, Operand: rhsRef, Pos: pos}
			if !prop.Optional {
				checks = append(checks, isExpr)
				continue
			}
			rightScope := l.childScope(sc, nir.DebugScopePrelude, n)
			uName := l.tempName()
			l.addTempBinding(rightScope, uName, mID, pos)
			rightPre := []nir.Stmt{{
				Op:    nir.OpUnwrap,
				Name:  uName,
				Type:  mID,
				Value: rhsRef,
				Pos:   pos,
			}}
			fieldExpr := &nir.Expr{Op: nir.OpField, Name: propName, Operand: localExpr(uName, pos), Pos: pos}
			notUndef := &nir.Expr{
				Op:      nir.OpNot,
				Operand: &nir.Expr{Op: nir.OpIs, Type: nir.TypeUndefined, Operand: fieldExpr, Pos: pos},
				Pos:     pos,
			}
			shortName := l.tempName()
			l.addTempBinding(sc, shortName, nir.TypeBool, pos)
			pre = append(pre, nir.Stmt{
				Op:       nir.OpShort,
				Name:     shortName,
				Operator: "&&",
				Left:     isExpr,
				Right:    rightPre,
				Value:    notUndef,
				Pos:      pos,
			})
			checks = append(checks, localExpr(shortName, pos))
		}
		res, orPre := l.combineOr(checks, sc, n.Start)
		return res, append(pre, orPre...), nil
	}

	objDef := l.types.objectDef(rhsReadID)
	if objDef == nil {
		return nil, nil, l.fail(rhsNode.Start, "lower.bad-type", "in 右侧必须是静态对象或纯对象联合，实际为 %s", l.typeLabel(rhsReadID))
	}
	for j := range objDef.Properties {
		prop := &objDef.Properties[j]
		if prop.Name != propName {
			continue
		}
		if !prop.Optional {
			return boolExpr(true, pos), pre, nil
		}
		fieldExpr := &nir.Expr{Op: nir.OpField, Name: propName, Operand: rhsRef, Pos: pos}
		return &nir.Expr{
			Op:      nir.OpNot,
			Operand: &nir.Expr{Op: nir.OpIs, Type: nir.TypeUndefined, Operand: fieldExpr, Pos: pos},
			Pos:     pos,
		}, pre, nil
	}
	return boolExpr(false, pos), pre, nil
}
