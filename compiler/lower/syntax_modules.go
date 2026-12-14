package lower

import (
	"fmt"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

// templateExpression 按严格从左到右求值顺序降低模板字符串插值：
// string 直接拼接，number 走 OpToString，boolean 走 OpSelect("true", "false")。
func (l *lowerer) templateExpression(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	var acc *nir.Expr
	var pre []nir.Stmt
	for i := range n.Children {
		child := &n.Children[i]
		switch child.Kind {
		case "TemplateHead", "TemplateMiddle", "TemplateTail":
			if child.Name == "" && acc != nil {
				continue
			}
			lit := nir.String(child.Name)
			lit.Pos = l.pos(child.Start)
			if acc == nil {
				acc = &lit
			} else {
				acc = &nir.Expr{Op: nir.OpConcat, Left: acc, Right: &lit, Pos: l.pos(child.Start)}
			}
			continue
		}
		// 在求值下一个插值表达式前先物化已累积的字符串，保证严格从左到右求值。
		if acc != nil && acc.Op != nir.OpLocal && acc.Op != nir.OpString {
			tmp := l.tempName()
			val := *acc
			pre = append(pre, l.emitTemp(sc, tmp, &val, l.pos(child.Start), nir.TypeString))
			acc = localExpr(tmp, l.pos(child.Start))
		}
		if child.Type == nil {
			return nil, nil, l.fail(child.Start, "lower.bad-type", "模板字符串插值缺少类型摘要")
		}
		resolved := l.facts.ResolveType(child.Type)
		val, childPre, err := l.expr(child, sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, childPre...)
		var strExpr *nir.Expr
		switch resolved.Kind {
		case frontend.KindString:
			strExpr = val
		case frontend.KindNumber:
			strExpr = &nir.Expr{Op: nir.OpToString, Operand: val, Pos: l.pos(child.Start)}
		case frontend.KindBoolean:
			tmp := l.tempName()
			l.addTempBinding(sc, tmp, nir.TypeString, l.pos(child.Start))
			tLit := nir.String("true")
			tLit.Pos = l.pos(child.Start)
			fLit := nir.String("false")
			fLit.Pos = l.pos(child.Start)
			pre = append(pre, nir.Stmt{
				Op:        nir.OpSelect,
				Name:      tmp,
				Cond:      val,
				ThenValue: &tLit,
				ElseValue: &fLit,
				Type:      nir.TypeString,
				Pos:       l.pos(child.Start),
			})
			strExpr = localExpr(tmp, l.pos(child.Start))
		default:
			return nil, nil, l.fail(child.Start, "lower.bad-type", "模板字符串插值只支持 string、number 或 boolean，实际为 %s", resolved.Kind)
		}
		if acc == nil {
			acc = strExpr
		} else {
			if strExpr.Op != nir.OpLocal && strExpr.Op != nir.OpString {
				tmp := l.tempName()
				v := *strExpr
				pre = append(pre, l.emitTemp(sc, tmp, &v, l.pos(child.Start), nir.TypeString))
				strExpr = localExpr(tmp, l.pos(child.Start))
			}
			acc = &nir.Expr{Op: nir.OpConcat, Left: acc, Right: strExpr, Pos: l.pos(child.Start)}
		}
	}
	if acc == nil {
		lit := nir.String("")
		lit.Pos = l.pos(n.Start)
		acc = &lit
	}
	return acc, pre, nil
}

// lowerDestructuringDecl 降低局部 const/let 对象或元组解构声明。
func (l *lowerer) lowerDestructuringDecl(declNode *frontend.Node, sc *scope) ([]nir.Stmt, error) {
	if len(declNode.Children) != 2 {
		return nil, l.fail(declNode.Start, "lower.bad-declaration", "解构声明缺少模式或初始值")
	}
	pat, init := &declNode.Children[0], &declNode.Children[1]
	if init.Type == nil {
		return nil, l.fail(init.Start, "lower.bad-type", "解构初始化值缺少类型摘要")
	}
	srcID, err := l.valueTypeID(init.Type)
	if err != nil {
		return nil, l.fail(init.Start, "lower.bad-type", "解构初始化值：%v", err)
	}
	val, pre, err := l.expr(init, sc, 1)
	if err != nil {
		return nil, err
	}
	srcName := l.tempName()
	pre = append(pre, l.emitTemp(sc, srcName, val, l.pos(init.Start), srcID))
	bindStmts, err := l.lowerBindingPattern(pat, localExpr(srcName, l.pos(init.Start)), srcID, sc)
	if err != nil {
		return nil, err
	}
	return append(pre, bindStmts...), nil
}

// lowerBindingPattern 递归降低对象/元组/动态数组解构模式（含剩余属性与剩余元素），按源码顺序生成绑定语句。
func (l *lowerer) lowerBindingPattern(pat *frontend.Node, src *nir.Expr, srcID int, sc *scope) ([]nir.Stmt, error) {
	var out []nir.Stmt
	switch pat.Kind {
	case "ObjectBindingPattern":
		def := l.types.objectDef(srcID)
		if def == nil {
			return nil, l.fail(pat.Start, "lower.bad-type", "对象解构目标不是静态对象类型")
		}
		srcName := ""
		if src.Op == nir.OpLocal {
			srcName = src.Name
		} else {
			srcName = l.tempName()
			out = append(out, l.emitTemp(sc, srcName, src, l.pos(pat.Start), srcID))
		}
		for i := range pat.Children {
			elem := &pat.Children[i]
			if elem.Kind != "BindingElement" {
				return nil, l.fail(elem.Start, "lower.unsupported-statement", "不支持的对象解构元素")
			}
			if elem.Op == "..." {
				decl, ok := l.facts.Declaration(elem.Decl)
				if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet && decl.Kind != frontend.DeclConst) || decl.Type == nil {
					return nil, l.fail(elem.Start, "lower.bad-declaration", "对象剩余属性 (...rest) 缺少声明或类型")
				}
				wantID, err := l.valueTypeID(decl.Type)
				if err != nil {
					return nil, l.fail(elem.Start, "lower.bad-type", "对象剩余属性 %q：%v", decl.Name, err)
				}
				restDef := l.types.objectDef(wantID)
				if restDef == nil {
					return nil, l.fail(elem.Start, "lower.bad-type", "对象剩余属性 %q 不是静态对象类型", decl.Name)
				}
				pos := l.pos(elem.Start)
				fields := make([]nir.ObjectField, 0, len(restDef.Properties))
				for j := range restDef.Properties {
					rp := &restDef.Properties[j]
					if l.isHiddenAccessorField(wantID, rp.Name) {
						uName := l.tempName()
						l.addTempBinding(sc, uName, rp.Type, pos)
						out = append(out, nir.Stmt{
							Op:    nir.OpWrap,
							Name:  uName,
							Type:  rp.Type,
							Value: &nir.Expr{Op: nir.OpUndefined, Pos: pos},
							Pos:   pos,
						})
						fields = append(fields, nir.ObjectField{Name: rp.Name, Value: *localExpr(uName, pos)})
						continue
					}
					var sp *nir.TypeProperty
					for k := range def.Properties {
						if def.Properties[k].Name == rp.Name {
							sp = &def.Properties[k]
							break
						}
					}
					if sp == nil {
						return nil, l.fail(elem.Start, "lower.unknown-field", "类型 %s 没有剩余属性 %q", l.typeLabel(srcID), rp.Name)
					}
					fieldExpr, readPre, err := l.readObjectField(srcName, srcID, sp.Name, elem.Start, sc)
					if err != nil {
						return nil, err
					}
					out = append(out, readPre...)
					convExpr, convPre, err := l.convertExprToType(fieldExpr, sp.Type, rp.Type, elem.Start, sc, nil)
					if err != nil {
						return nil, err
					}
					out = append(out, convPre...)
					if convExpr.Op != nir.OpLocal {
						tmp := l.tempName()
						out = append(out, l.emitTemp(sc, tmp, convExpr, pos, rp.Type))
						convExpr = localExpr(tmp, pos)
					}
					fields = append(fields, nir.ObjectField{Name: rp.Name, Value: *convExpr})
				}
				objName := l.tempName()
				l.addTempBinding(sc, objName, wantID, pos)
				out = append(out, nir.Stmt{Op: nir.OpObject, Name: objName, Type: wantID, Fields: fields, Pos: pos})
				stmts, err := l.lowerBindingElement(elem, localExpr(objName, pos), wantID, sc)
				if err != nil {
					return nil, err
				}
				out = append(out, stmts...)
				continue
			}
			if elem.Name == "" {
				return nil, l.fail(elem.Start, "lower.unsupported-statement", "不支持的对象解构元素")
			}
			var prop *nir.TypeProperty
			for j := range def.Properties {
				if def.Properties[j].Name == elem.Name {
					prop = &def.Properties[j]
					break
				}
			}
			if prop == nil {
				return nil, l.fail(elem.Start, "lower.unknown-field", "类型 %s 没有属性 %q", l.typeLabel(srcID), elem.Name)
			}
			fieldExpr, readPre, err := l.readObjectField(srcName, srcID, prop.Name, elem.Start, sc)
			if err != nil {
				return nil, err
			}
			out = append(out, readPre...)
			stmts, err := l.lowerBindingElement(elem, fieldExpr, prop.Type, sc)
			if err != nil {
				return nil, err
			}
			out = append(out, stmts...)
		}
		return out, nil
	case "ArrayBindingPattern":
		if arrDef := l.types.arrayDef(srcID); arrDef != nil {
			elemID := arrDef.Element
			idx := 0
			for i := range pat.Children {
				elem := &pat.Children[i]
				if elem.Kind == "OmittedExpression" {
					idx++
					continue
				}
				if elem.Kind != "BindingElement" {
					return nil, l.fail(elem.Start, "lower.unsupported-statement", "不支持的数组解构元素")
				}
				pos := l.pos(elem.Start)
				if elem.Op == "..." {
					// 通过 OpWhile + array_append 将 src[idx:] 拷贝为新切片，天然安全处理 idx >= len(src) 的空切片情形。
					emptyName := l.tempName()
					l.addTempBinding(sc, emptyName, srcID, pos)
					out = append(out, nir.Stmt{Op: nir.OpArray, Name: emptyName, Type: srcID, Pos: pos})
					mutAcc := l.tempName()
					out = append(out, l.emitLet(sc, mutAcc, localExpr(emptyName, pos), pos, "", nir.DebugLocalTemporary, srcID, true))
					idxName := l.tempName()
					out = append(out, l.emitLet(sc, idxName, numberExpr(float64(idx), pos), pos, "", nir.DebugLocalTemporary, nir.TypeNumber, true))

					loopID := l.nextLoop + 1
					l.nextLoop = loopID
					loopSc := l.childScope(sc, nir.DebugScopeLoop, elem)
					rawElem := l.tempName()
					l.addTempBinding(loopSc, rawElem, elemID, pos)
					loopBody := []nir.Stmt{
						{
							Op:    nir.OpIndex,
							Name:  rawElem,
							Type:  elemID,
							Value: src,
							Index: localExpr(idxName, pos),
							Pos:   pos,
						},
						{
							Op:   nir.OpSet,
							Name: mutAcc,
							Value: &nir.Expr{
								Op:       nir.OpNative,
								Function: "tynel.collections.array_append",
								Args:     []nir.Expr{*localExpr(mutAcc, pos), *localExpr(rawElem, pos)},
								TypeArgs: []int{elemID},
								Type:     srcID,
								Pos:      pos,
							},
							Pos: pos,
						},
						{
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
					}
					cond := &nir.Expr{
						Op:       nir.OpCompare,
						Operator: "<",
						Left:     localExpr(idxName, pos),
						Right:    &nir.Expr{Op: nir.OpLen, Operand: src, Pos: pos},
						Pos:      pos,
					}
					out = append(out, nir.Stmt{Op: nir.OpWhile, Cond: cond, Body: loopBody, ID: loopID, Pos: pos})
					stmts, err := l.lowerBindingElement(elem, localExpr(mutAcc, pos), srcID, sc)
					if err != nil {
						return nil, err
					}
					out = append(out, stmts...)
					continue
				}
				var initNode *frontend.Node
				for j := range elem.Children {
					ch := &elem.Children[j]
					if ch.Kind != "ObjectBindingPattern" && ch.Kind != "ArrayBindingPattern" {
						initNode = ch
					}
				}
				inBounds := &nir.Expr{
					Op:       nir.OpCompare,
					Operator: "<",
					Left:     numberExpr(float64(idx), pos),
					Right:    &nir.Expr{Op: nir.OpLen, Operand: src, Pos: pos},
					Pos:      pos,
				}
				if initNode != nil {
					elemIsUndefUnion := false
					if uDef := l.types.unionDef(elemID); uDef != nil {
						if _, nullish, ok := nullishMembers(uDef); ok && nullish == nir.TypeUndefined {
							elemIsUndefUnion = true
						}
					}
					if elemIsUndefUnion {
						thenSc := l.childScope(sc, nir.DebugScopePrelude, elem)
						rawName := l.tempName()
						l.addTempBinding(thenSc, rawName, elemID, pos)
						idxExpr := numberExpr(float64(idx), pos)
						elseSc := l.childScope(sc, nir.DebugScopePrelude, elem)
						uName := l.tempName()
						l.addTempBinding(elseSc, uName, elemID, pos)
						selName := l.tempName()
						l.addTempBinding(sc, selName, elemID, pos)
						out = append(out, nir.Stmt{
							Op:   nir.OpSelect,
							Name: selName,
							Cond: inBounds,
							Then: []nir.Stmt{{
								Op:    nir.OpIndex,
								Name:  rawName,
								Type:  elemID,
								Value: src,
								Index: idxExpr,
								Pos:   pos,
							}},
							ThenValue: localExpr(rawName, pos),
							Else: []nir.Stmt{{
								Op:    nir.OpWrap,
								Name:  uName,
								Type:  elemID,
								Value: &nir.Expr{Op: nir.OpUndefined, Pos: pos},
								Pos:   pos,
							}},
							ElseValue: localExpr(uName, pos),
							Type:      elemID,
							Pos:       pos,
						})
						stmts, err := l.lowerBindingElement(elem, localExpr(selName, pos), elemID, sc)
						if err != nil {
							return nil, err
						}
						out = append(out, stmts...)
					} else {
						thenSc := l.childScope(sc, nir.DebugScopePrelude, elem)
						rawName := l.tempName()
						l.addTempBinding(thenSc, rawName, elemID, pos)
						idxExpr := numberExpr(float64(idx), pos)
						elseSc := l.childScope(sc, nir.DebugScopePrelude, initNode)
						defVal, defPre, err := l.valueAs(initNode, elemID, "数组解构默认值", elseSc, 1)
						if err != nil {
							return nil, err
						}
						selName := l.tempName()
						l.addTempBinding(sc, selName, elemID, pos)
						out = append(out, nir.Stmt{
							Op:   nir.OpSelect,
							Name: selName,
							Cond: inBounds,
							Then: []nir.Stmt{{
								Op:    nir.OpIndex,
								Name:  rawName,
								Type:  elemID,
								Value: src,
								Index: idxExpr,
								Pos:   pos,
							}},
							ThenValue: localExpr(rawName, pos),
							Else:      defPre,
							ElseValue: defVal,
							Type:      elemID,
							Pos:       pos,
						})
						elemNoInit := *elem
						elemNoInit.Children = nil
						for j := range elem.Children {
							if elem.Children[j].Kind == "ObjectBindingPattern" || elem.Children[j].Kind == "ArrayBindingPattern" {
								elemNoInit.Children = append(elemNoInit.Children, elem.Children[j])
							}
						}
						stmts, err := l.lowerBindingElement(&elemNoInit, localExpr(selName, pos), elemID, sc)
						if err != nil {
							return nil, err
						}
						out = append(out, stmts...)
					}
					idx++
					continue
				}
				tmp := l.tempName()
				l.addTempBinding(sc, tmp, elemID, pos)
				idxExpr := nir.Number(float64(idx))
				idxExpr.Pos = pos
				out = append(out, nir.Stmt{
					Op:    nir.OpIndex,
					Name:  tmp,
					Type:  elemID,
					Value: src,
					Index: &idxExpr,
					Pos:   pos,
				})
				stmts, err := l.lowerBindingElement(elem, localExpr(tmp, pos), elemID, sc)
				if err != nil {
					return nil, err
				}
				out = append(out, stmts...)
				idx++
			}
			return out, nil
		}
		def := l.types.tupleDef(srcID)
		if def == nil {
			return nil, l.fail(pat.Start, "lower.bad-type", "元组解构目标不是定长元组或数组类型")
		}
		idx := 0
		for i := range pat.Children {
			elem := &pat.Children[i]
			if elem.Kind == "OmittedExpression" {
				idx++
				continue
			}
			if elem.Kind != "BindingElement" {
				return nil, l.fail(elem.Start, "lower.unsupported-statement", "不支持的元组解构元素")
			}
			pos := l.pos(elem.Start)
			if elem.Op == "..." {
				decl, ok := l.facts.Declaration(elem.Decl)
				if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet) || decl.Type == nil {
					return nil, l.fail(elem.Start, "lower.bad-declaration", "元组剩余元素 (...rest) 缺少声明或类型")
				}
				wantID, err := l.valueTypeID(decl.Type)
				if err != nil {
					return nil, l.fail(elem.Start, "lower.bad-type", "元组剩余元素 %q：%v", decl.Name, err)
				}
				if restTup := l.types.tupleDef(wantID); restTup != nil {
					items := make([]nir.Expr, 0, len(restTup.Elements))
					for j, wantElemID := range restTup.Elements {
						srcSlot := idx + j
						if srcSlot >= len(def.Elements) {
							return nil, l.fail(elem.Start, "lower.index-bounds", "元组剩余解构索引 %d 越界", srcSlot)
						}
						srcElemID := def.Elements[srcSlot]
						rawName := l.tempName()
						l.addTempBinding(sc, rawName, srcElemID, pos)
						idxExpr := nir.Number(float64(srcSlot))
						idxExpr.Pos = pos
						out = append(out, nir.Stmt{
							Op:    nir.OpIndex,
							Name:  rawName,
							Type:  srcElemID,
							Value: src,
							Index: &idxExpr,
							Pos:   pos,
						})
						convExpr, convPre, err := l.convertExprToType(localExpr(rawName, pos), srcElemID, wantElemID, elem.Start, sc, nil)
						if err != nil {
							return nil, err
						}
						out = append(out, convPre...)
						if convExpr.Op != nir.OpLocal {
							tmp := l.tempName()
							out = append(out, l.emitTemp(sc, tmp, convExpr, pos, wantElemID))
							convExpr = localExpr(tmp, pos)
						}
						items = append(items, *convExpr)
					}
					tupName := l.tempName()
					l.addTempBinding(sc, tupName, wantID, pos)
					out = append(out, nir.Stmt{Op: nir.OpTuple, Name: tupName, Type: wantID, Items: items, Pos: pos})
					stmts, err := l.lowerBindingElement(elem, localExpr(tupName, pos), wantID, sc)
					if err != nil {
						return nil, err
					}
					out = append(out, stmts...)
					continue
				}
				if restArr := l.types.arrayDef(wantID); restArr != nil {
					items := make([]nir.Expr, 0, len(def.Elements)-idx)
					for srcSlot := idx; srcSlot < len(def.Elements); srcSlot++ {
						srcElemID := def.Elements[srcSlot]
						rawName := l.tempName()
						l.addTempBinding(sc, rawName, srcElemID, pos)
						idxExpr := nir.Number(float64(srcSlot))
						idxExpr.Pos = pos
						out = append(out, nir.Stmt{
							Op:    nir.OpIndex,
							Name:  rawName,
							Type:  srcElemID,
							Value: src,
							Index: &idxExpr,
							Pos:   pos,
						})
						convExpr, convPre, err := l.convertExprToType(localExpr(rawName, pos), srcElemID, restArr.Element, elem.Start, sc, nil)
						if err != nil {
							return nil, err
						}
						out = append(out, convPre...)
						if convExpr.Op != nir.OpLocal {
							tmp := l.tempName()
							out = append(out, l.emitTemp(sc, tmp, convExpr, pos, restArr.Element))
							convExpr = localExpr(tmp, pos)
						}
						items = append(items, *convExpr)
					}
					arrName := l.tempName()
					l.addTempBinding(sc, arrName, wantID, pos)
					out = append(out, nir.Stmt{Op: nir.OpArray, Name: arrName, Type: wantID, Items: items, Pos: pos})
					stmts, err := l.lowerBindingElement(elem, localExpr(arrName, pos), wantID, sc)
					if err != nil {
						return nil, err
					}
					out = append(out, stmts...)
					continue
				}
				return nil, l.fail(elem.Start, "lower.bad-type", "元组剩余元素 %q 不是元组或数组类型", decl.Name)
			}
			if idx >= len(def.Elements) {
				return nil, l.fail(elem.Start, "lower.index-bounds", "元组解构索引 %d 越界", idx)
			}
			elemID := def.Elements[idx]
			tmp := l.tempName()
			l.addTempBinding(sc, tmp, elemID, pos)
			idxExpr := nir.Number(float64(idx))
			idxExpr.Pos = pos
			out = append(out, nir.Stmt{
				Op:    nir.OpIndex,
				Name:  tmp,
				Type:  elemID,
				Value: src,
				Index: &idxExpr,
				Pos:   pos,
			})
			stmts, err := l.lowerBindingElement(elem, localExpr(tmp, pos), elemID, sc)
			if err != nil {
				return nil, err
			}
			out = append(out, stmts...)
			idx++
		}
		return out, nil
	default:
		return nil, l.fail(pat.Start, "lower.unsupported-statement", "不支持的解构模式 %s", pat.Kind)
	}
}

func (l *lowerer) lowerBindingElement(elem *frontend.Node, val *nir.Expr, valID int, sc *scope) ([]nir.Stmt, error) {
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
	var out []nir.Stmt
	curVal := val
	curID := valID
	if init != nil {
		if def := l.types.unionDef(curID); def != nil {
			if payloadID, nullishID, ok := nullishMembers(def); ok && nullishID == nir.TypeUndefined {
				rawName := l.tempName()
				out = append(out, l.emitTemp(sc, rawName, curVal, l.pos(elem.Start), curID))
				rawRef := localExpr(rawName, l.pos(elem.Start))

				thenScope := l.childScope(sc, nir.DebugScopePrelude, init)
				defVal, defPre, err := l.valueAs(init, payloadID, "解构默认值", thenScope, 1)
				if err != nil {
					return nil, err
				}
				elseScope := l.childScope(sc, nir.DebugScopePrelude, elem)
				unwrapped := l.tempName()
				l.addTempBinding(elseScope, unwrapped, payloadID, l.pos(elem.Start))
				elsePre := []nir.Stmt{{
					Op:    nir.OpUnwrap,
					Name:  unwrapped,
					Type:  payloadID,
					Value: rawRef,
					Pos:   l.pos(elem.Start),
				}}
				selName := l.tempName()
				l.addTempBinding(sc, selName, payloadID, l.pos(elem.Start))
				out = append(out, nir.Stmt{
					Op:        nir.OpSelect,
					Name:      selName,
					Cond:      &nir.Expr{Op: nir.OpIs, Type: nir.TypeUndefined, Operand: rawRef, Pos: l.pos(elem.Start)},
					Then:      defPre,
					ThenValue: defVal,
					Else:      elsePre,
					ElseValue: localExpr(unwrapped, l.pos(elem.Start)),
					Type:      payloadID,
					Pos:       l.pos(elem.Start),
				})
				curVal = localExpr(selName, l.pos(elem.Start))
				curID = payloadID
			}
		}
	}
	if nested != nil {
		subName := l.tempName()
		out = append(out, l.emitTemp(sc, subName, curVal, l.pos(nested.Start), curID))
		subStmts, err := l.lowerBindingPattern(nested, localExpr(subName, l.pos(nested.Start)), curID, sc)
		if err != nil {
			return nil, err
		}
		return append(out, subStmts...), nil
	}
	decl, ok := l.facts.Declaration(elem.Decl)
	if !ok || (decl.Kind != frontend.DeclLocal && decl.Kind != frontend.DeclLet && decl.Kind != frontend.DeclConst) {
		return nil, l.fail(elem.Start, "lower.bad-declaration", "解构叶绑定缺少声明")
	}
	wantID, err := l.valueTypeID(decl.Type)
	if err != nil {
		return nil, l.fail(decl.Start, "lower.bad-type", "解构值 %q：%v", decl.Name, err)
	}
	if curID != wantID {
		if l.types.isUnionMember(wantID, curID) {
			wrapped, wPre, err := l.wrapValue(curVal, wantID, elem.Start, sc, nil)
			if err != nil {
				return nil, err
			}
			out = append(out, wPre...)
			curVal = wrapped
		} else if l.types.isSubUnion(curID, wantID) {
			rewrapped, wPre, err := l.rewrapUnion(curVal, curID, wantID, elem.Start, sc, nil)
			if err != nil {
				return nil, err
			}
			out = append(out, wPre...)
			curVal = rewrapped
		}
	}
	if decl.Kind == frontend.DeclConst {
		name, exists := l.globals[decl.ID]
		if !exists {
			name = decl.Name
			l.globals[decl.ID] = name
		}
		out = append(out, nir.Stmt{Op: nir.OpSetGlobal, Name: name, Value: curVal, Pos: l.pos(elem.Start)})
		l.initializedGlobals[decl.ID] = true
		return out, nil
	}
	if decl.Kind == frontend.DeclLet && l.boxedDecls[decl.ID] {
		nirName := l.uniqueLocalName(decl.Name)
		boxStmts, err := l.emitBoxedDecl(sc, decl, nirName, curVal, wantID, elem.Start, false)
		if err != nil {
			return nil, err
		}
		return append(out, boxStmts...), nil
	}
	nirName := l.uniqueLocalName(decl.Name)
	if !sc.define(decl.ID, nirName, decl.Mutable) {
		return nil, l.fail(decl.Start, "lower.duplicate-name", "局部值 %q 在同一个块里重复定义", decl.Name)
	}
	out = append(out, l.emitLet(sc, nirName, curVal, l.pos(elem.Start), decl.Name, nir.DebugLocalLocal, wantID, decl.Mutable))
	return out, nil
}

// lowerDefaultParamPrologue 在函数入口按顺序求值默认参数：raw === undefined 时求值 init，否则拆箱。
func (l *lowerer) lowerDefaultParamPrologue(rawParamName string, rawTypeID, valTypeID int, init *frontend.Node, targetName, sourceName string, sc *scope, offset int) ([]nir.Stmt, error) {
	pos := l.pos(offset)
	rawRef := &nir.Expr{Op: nir.OpParam, Name: rawParamName, Pos: pos}
	thenScope := l.childScope(sc, nir.DebugScopePrelude, init)
	defVal, defPre, err := l.valueAs(init, valTypeID, "默认参数 "+sourceName, thenScope, 1)
	if err != nil {
		return nil, err
	}
	var elsePre []nir.Stmt
	var elseVal *nir.Expr
	if rawTypeID == valTypeID {
		elseVal = rawRef
	} else if l.types.isSubUnion(valTypeID, rawTypeID) {
		elseScope := l.childScope(sc, nir.DebugScopePrelude, init)
		var err error
		elseVal, elsePre, err = l.rewrapUnion(rawRef, rawTypeID, valTypeID, offset, elseScope, nil)
		if err != nil {
			return nil, err
		}
	} else {
		elseScope := l.childScope(sc, nir.DebugScopePrelude, init)
		unwrapped := l.tempName()
		l.addTempBinding(elseScope, unwrapped, valTypeID, pos)
		elsePre = []nir.Stmt{{
			Op:    nir.OpUnwrap,
			Name:  unwrapped,
			Type:  valTypeID,
			Value: rawRef,
			Pos:   pos,
		}}
		elseVal = localExpr(unwrapped, pos)
	}
	l.addDebugLocal(sc, targetName, sourceName, nir.DebugLocalLocal, valTypeID, pos, false)
	return []nir.Stmt{{
		Op:        nir.OpSelect,
		Name:      targetName,
		Cond:      &nir.Expr{Op: nir.OpIs, Type: nir.TypeUndefined, Operand: rawRef, Pos: pos},
		Then:      defPre,
		ThenValue: defVal,
		Else:      elsePre,
		ElseValue: elseVal,
		Type:      valTypeID,
		Pos:       pos,
	}}, nil
}

// namespaceStdlibExport 查找单文件模式下的标准库命名空间成员（import * as m from "@tynel/math"）。
func (l *lowerer) namespaceStdlibExport(nsLocal, member string) (stdlib.Export, bool) {
	for _, imp := range l.facts.Imports {
		if imp.TypeOnly || !imp.Namespace || imp.Local != nsLocal {
			continue
		}
		if _, exp, ok := stdlib.LookupExport(imp.Module, member); ok {
			return exp, true
		}
	}
	return stdlib.Export{}, false
}

// namespaceMemberExpr 降低已解析的命名空间成员读取（mod.CONST 或 mod.fn 作为值）。
func (l *lowerer) namespaceMemberExpr(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, error) {
	decl, ok := l.facts.Declaration(n.Target)
	if !ok {
		return nil, nil, l.fail(n.Start, "lower.unknown-name", "命名空间成员 %q 指向不存在的声明", n.Name)
	}
	switch decl.Kind {
	case frontend.DeclStdlib:
		exp, ok := l.stdlibDeclExport(decl)
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.unknown-name", "标准库声明 %s.%s 不存在", decl.Module, decl.Name)
		}
		return l.lowerStdlibConst(n, exp)
	case frontend.DeclConst:
		name, ok := l.globals[decl.ID]
		if !ok {
			return nil, nil, l.fail(n.Start, "lower.unknown-name", "模块常量 %q 在初始化作用域里不可见", decl.Name)
		}
		if l.inInit && !l.initializedGlobals[decl.ID] {
			return nil, nil, l.failSource(n.Start, "lower.const-tdz", "模块初始化期间读取了尚未初始化的常量 %q", decl.Name)
		}
		return l.narrowedRead(n, decl, &nir.Expr{Op: nir.OpGlobal, Name: name, Pos: l.pos(n.Start)}, sc)
	case frontend.DeclFunction:
		if n.Type == nil || n.Type.Kind != frontend.KindFunction {
			return nil, nil, l.fail(n.Start, "lower.function-value", "函数 %q 作为值使用时缺少函数类型摘要", decl.Name)
		}
		id, err := l.types.id(n.Type)
		if err != nil {
			return nil, nil, l.fail(n.Start, "lower.bad-type", "函数 %q 作为值：%v", decl.Name, err)
		}
		return &nir.Expr{Op: nir.OpFunc, Function: decl.Name, Type: id, Pos: l.pos(n.Start)}, nil, nil
	default:
		return nil, nil, l.fail(n.Start, "lower.unsupported-expr", "命名空间成员 %q 不支持声明种类 %s", n.Name, decl.Kind)
	}
}

// packRestArgs 把剩余实参按从左到右顺序求值并打包进 OpArray。
func (l *lowerer) packRestArgs(restArgs []frontend.Node, arrayTypeID int, sc *scope, depth int, offset int) (*nir.Expr, []nir.Stmt, error) {
	def := l.types.arrayDef(arrayTypeID)
	if def == nil {
		return nil, nil, l.fail(offset, "lower.bad-type", "剩余参数类型不是数组")
	}
	var pre []nir.Stmt
	items := make([]nir.Expr, 0, len(restArgs))
	for i := range restArgs {
		val, vPre, err := l.valueAs(&restArgs[i], def.Element, "剩余实参", sc, depth+1)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, vPre...)
		tmp := l.tempName()
		pre = append(pre, l.emitTemp(sc, tmp, val, l.pos(restArgs[i].Start), def.Element))
		items = append(items, *localExpr(tmp, l.pos(restArgs[i].Start)))
	}
	arrName := l.tempName()
	l.addTempBinding(sc, arrName, arrayTypeID, l.pos(offset))
	pre = append(pre, nir.Stmt{
		Op:    nir.OpArray,
		Name:  arrName,
		Type:  arrayTypeID,
		Items: items,
		Pos:   l.pos(offset),
	})
	return localExpr(arrName, l.pos(offset)), pre, nil
}

// lowerCallWithDefaultsAndRest 统一处理带可选/默认/剩余参数的实参降低（用于直接调用与间接调用）。
func (l *lowerer) lowerCallWithDefaultsAndRest(args []frontend.Node, paramIDs []int, hasDefault []bool, optional []bool, restIdx int, sc *scope, depth int, offset int) ([]nir.Expr, []nir.Stmt, error) {
	if hasSpreadNode(args) {
		return l.lowerCallArgsWithSpread(args, paramIDs, hasDefault, optional, restIdx, sc, depth, offset)
	}
	fixedCount := len(paramIDs)
	if restIdx >= 0 {
		fixedCount = restIdx
	}
	fixedArgs := args
	var restArgs []frontend.Node
	if restIdx >= 0 && len(args) > restIdx {
		fixedArgs = args[:restIdx]
		restArgs = args[restIdx:]
	}
	exprs, pre, err := l.callArguments(fixedArgs, paramIDs[:len(fixedArgs)], sc, depth)
	if err != nil {
		return nil, nil, err
	}
	pos := l.pos(offset)
	for i := len(fixedArgs); i < fixedCount; i++ {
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
		exprs = append(exprs, *localExpr(name, pos))
	}
	if restIdx >= 0 {
		// 如果前面固定实参存在未物化的表达式且剩余实参可能产生准备语句，先物化所有固定实参。
		for i := range exprs {
			if exprs[i].Op != nir.OpLocal {
				tmp := l.tempName()
				v := exprs[i]
				pre = append(pre, l.emitTemp(sc, tmp, &v, pos, paramIDs[i]))
				exprs[i] = *localExpr(tmp, pos)
			}
		}
		restExpr, restPre, err := l.packRestArgs(restArgs, paramIDs[restIdx], sc, depth, offset)
		if err != nil {
			return nil, nil, err
		}
		pre = append(pre, restPre...)
		exprs = append(exprs, *restExpr)
	}
	return exprs, pre, nil
}

// uniqueRawParamName 为带默认值的参数分配不与用户声明冲突的底层 NIR 参数名。
func (l *lowerer) uniqueRawParamName(base string) string {
	candidate := "$raw_" + base
	for i := 2; l.reserved[candidate]; i++ {
		candidate = fmt.Sprintf("$raw_%s_%d", base, i)
	}
	l.reserved[candidate] = true
	return candidate
}

// lowerRegexLiteral 将已通过 RE2 与标志校验的正则字面量降低为
// tynel.regex.compile_with_flags(pattern, flags).value，零 NIR/ABI 改动桥接 @tynel/regex。
func (l *lowerer) lowerRegexLiteral(n *frontend.Node, sc *scope) (*nir.Expr, []nir.Stmt, error) {
	pattern, flags, errCode, errMsg := frontend.ParseRegexLiteral(n.Name)
	if errCode != "" {
		return nil, nil, l.fail(n.Start, errCode, "%s", errMsg)
	}
	regexFT := &frontend.Type{
		Kind: frontend.KindObject,
		Name: "RegExp",
		Properties: []frontend.Property{
			{Name: "_pattern", Readonly: true, Type: frontend.Type{Kind: frontend.KindString}},
			{Name: "_regexBrand", Readonly: true, Type: frontend.Type{Kind: frontend.KindString}},
		},
	}
	resultFT := &frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "error", Type: frontend.Type{Kind: frontend.KindString}},
			{Name: "ok", Type: frontend.Type{Kind: frontend.KindBoolean}},
			{Name: "value", Type: *regexFT},
		},
	}
	resID, err := l.types.id(resultFT)
	if err != nil {
		return nil, nil, l.fail(n.Start, "lower.bad-type", "注册 RegExp 编译结果类型失败：%v", err)
	}
	pos := l.pos(n.Start)
	patLit := nir.String(pattern)
	patLit.Pos = pos
	flagsLit := nir.String(flags)
	flagsLit.Pos = pos
	compileExpr := &nir.Expr{
		Op:       nir.OpNative,
		Function: "tynel.regex.compile_with_flags",
		Args:     []nir.Expr{patLit, flagsLit},
		Type:     resID,
		Pos:      pos,
	}
	resTmp := l.tempName()
	pre := []nir.Stmt{l.emitTemp(sc, resTmp, compileExpr, pos, resID)}
	valExpr := &nir.Expr{
		Op:      nir.OpField,
		Name:    "value",
		Operand: localExpr(resTmp, pos),
		Pos:     pos,
	}
	return valExpr, pre, nil
}

// tryRegexPropertyRead 将 RegExp.source 降低为 tynel.regex.pattern(re)。
func (l *lowerer) tryRegexPropertyRead(n *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if n.Kind != "PropertyAccessExpression" || n.Op == "?." || len(n.Children) != 1 || n.Name != "source" {
		return nil, nil, false, nil
	}
	base := &n.Children[0]
	resolvedBase := l.resolvedBaseTypeForNode(base)
	if !frontend.IsRegExpObjectType(resolvedBase) {
		return nil, nil, false, nil
	}
	recvExpr, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	return &nir.Expr{
		Op:       nir.OpNative,
		Function: "tynel.regex.pattern",
		Args:     []nir.Expr{*recvExpr},
		Type:     nir.TypeString,
		Pos:      l.pos(n.Start),
	}, pre, true, nil
}

// tryRegexMethodCall 将 RegExp.test(input) 降低为 tynel.regex.test(re, input)。
func (l *lowerer) tryRegexMethodCall(n, callee *frontend.Node, sc *scope, depth int) (*nir.Expr, []nir.Stmt, bool, error) {
	if callee.Kind != "PropertyAccessExpression" || callee.Op == "?." || len(callee.Children) != 1 || callee.Name != "test" {
		return nil, nil, false, nil
	}
	base := &callee.Children[0]
	resolvedBase := l.resolvedBaseTypeForNode(base)
	if !frontend.IsRegExpObjectType(resolvedBase) {
		return nil, nil, false, nil
	}
	args := n.Children[1:]
	if len(args) != 1 {
		return nil, nil, true, l.fail(n.Start, "lower.bad-arity", "RegExp.test 需要 1 个参数，收到 %d 个", len(args))
	}
	pos := l.pos(n.Start)
	recvExpr, pre, err := l.expr(base, sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	argExpr, argPre, err := l.valueAs(&args[0], nir.TypeString, "RegExp.test 参数", sc, depth+1)
	if err != nil {
		return nil, nil, true, err
	}
	if len(argPre) > 0 {
		recvTypeID, err := l.types.id(resolvedBase)
		if err != nil {
			return nil, nil, true, err
		}
		tmp := l.tempName()
		pre = append(pre, l.emitTemp(sc, tmp, recvExpr, pos, recvTypeID))
		recvExpr = localExpr(tmp, pos)
		pre = append(pre, argPre...)
	}
	return &nir.Expr{
		Op:       nir.OpNative,
		Function: "tynel.regex.test",
		Args:     []nir.Expr{*recvExpr, *argExpr},
		Type:     nir.TypeBool,
		Pos:      pos,
	}, pre, true, nil
}
