package lower

import (
	"fmt"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// boxedBinding 记录一个被装箱到堆单元 `{ v: T }` 的可变 let 绑定。
// 在声明函数内 isParam=false（指向局部槽位），在捕获它的闭包内 isParam=true（指向捕获形参）。
type boxedBinding struct {
	name     string
	isParam  bool
	cellType int
	elemType int
}

func (b boxedBinding) cellExpr(pos *nir.Pos) *nir.Expr {
	if b.isParam {
		return &nir.Expr{Op: nir.OpParam, Name: b.name, Pos: pos}
	}
	return &nir.Expr{Op: nir.OpLocal, Name: b.name, Pos: pos}
}

// arrowParamBinding 记录匿名函数形参在当前函数体内的 NIR 读取方式与类型。
type arrowParamBinding struct {
	name    string
	isLocal bool
	typeID  int
}

func (b arrowParamBinding) expr(pos *nir.Pos) *nir.Expr {
	if b.isLocal {
		return localExpr(b.name, pos)
	}
	return &nir.Expr{Op: nir.OpParam, Name: b.name, Pos: pos}
}

// captureItem 描述匿名函数从外层作用域捕获的一个自由变量。
type captureItem struct {
	declID     int               // 非 0 表示捕获前端声明（DeclLocal / DeclLet / DeclParameter）
	arrowName  string            // declID==0 时表示捕获外层匿名函数参数名
	enumDeclID int               // 非 0 表示捕获外层局部计算枚举成员
	enumMember string            // 与 enumDeclID 配套的成员名
	isThis     bool              // 是否捕获词法外层的 this 实例
	paramName  string            // 提升函数的前置形参名
	typeID     int               // 传入提升函数的 NIR 类型 ID（可变 let 为 cellType，其余为值类型）
	elemTypeID int               // 可变 let 的底层值类型 ID
	boxed      bool              // 是否为装箱的可变 let 堆单元
	valueExpr  *nir.Expr         // 外层作用域中读取该捕获值的表达式
	pos        *nir.Pos
}

// collectBoxedDecls 预扫描 AST，标记所有被任意内层匿名函数捕获的可变 DeclLet ID。
// 只有被内层匿名函数引用（读或写）的外层 DeclLet 才装箱，未捕获的 let 保持普通栈变量。
func (l *lowerer) collectBoxedDecls(root *frontend.Node) {
	if root == nil {
		return
	}
	if l.boxedDecls == nil {
		l.boxedDecls = make(map[int]bool)
	}
	type span struct{ start, end int }
	var stack []span
	var walk func(n *frontend.Node)
	walk = func(n *frontend.Node) {
		if n == nil {
			return
		}
		pushed := false
		if n.Kind == "ArrowFunction" || n.Kind == "FunctionExpression" || n.Kind == "FunctionDeclaration" || n.Kind == "MethodDeclaration" || n.Kind == "GetAccessor" || n.Kind == "SetAccessor" || n.Kind == "ClassExpression" || (n.Kind == "ClassDeclaration" && n.Decl != 0 && l.classExprIDs[n.Decl]) {
			stack = append(stack, span{start: n.Start, end: n.Start + n.Length})
			pushed = true
		}
		if len(stack) > 0 && n.Kind == "Identifier" && n.Target != 0 {
			if decl, ok := l.facts.Declaration(n.Target); ok && decl.Kind == frontend.DeclLet {
				inner := stack[len(stack)-1]
				if decl.Start < inner.start || decl.Start >= inner.end {
					l.boxedDecls[decl.ID] = true
				}
			}
		}
		if (n.Kind == "ClassExpression" || (n.Kind == "ClassDeclaration" && l.classExprIDs[n.Decl])) && n.Decl != 0 {
			for _, m := range l.classMembers[n.Decl] {
				if m.Body != nil {
					walk(m.Body)
				}
			}
		}
		for i := range n.Children {
			walk(&n.Children[i])
		}
		if pushed {
			stack = stack[:len(stack)-1]
		}
	}
	walk(root)
}

// analyzeCaptures 收集匿名函数 n 需要从外层作用域 sc 捕获的所有自由变量（按首次出现稳定排序）。
func (l *lowerer) analyzeCaptures(n *frontend.Node, ownParams map[string]bool, sc *scope) ([]captureItem, error) {
	spanStart, spanEnd := n.Start, n.Start+n.Length
	seenDecl := make(map[int]bool)
	seenArrow := make(map[string]bool)
	seenEnum := make(map[string]bool)
	seenThis := false
	var items []captureItem
	usedNames := make(map[string]bool, len(ownParams))
	for k := range ownParams {
		usedNames[k] = true
	}
	allocCapName := func(base string) string {
		cand := "$cap_" + base
		for i := 2; usedNames[cand] || l.reserved[cand]; i++ {
			cand = fmt.Sprintf("$cap_%s_%d", base, i)
		}
		usedNames[cand] = true
		return cand
	}

	var walk func(x *frontend.Node, innerShadow []map[string]bool) error
	walk = func(x *frontend.Node, innerShadow []map[string]bool) error {
		if x == nil {
			return nil
		}
		// 进入更内层匿名函数、嵌套函数或对象方法/访问器时，把它自己的参数名压入遮蔽栈。
		if x != n && (x.Kind == "ArrowFunction" || x.Kind == "FunctionExpression" || x.Kind == "FunctionDeclaration" || x.Kind == "MethodDeclaration" || x.Kind == "GetAccessor" || x.Kind == "SetAccessor") {
			shadow := make(map[string]bool)
			if x.Type != nil {
				resolved := l.facts.ResolveType(x.Type)
				for i := range resolved.Params {
					pName := resolved.Params[i].Name
					if pName == "" {
						pName = fmt.Sprintf("p%d", i)
					}
					shadow[pName] = true
				}
			}
			innerShadow = append(innerShadow, shadow)
		}
		if x.Kind == "ThisKeyword" && l.thisName != "" && l.thisType != 0 && !seenThis {
			seenThis = true
			var valExpr *nir.Expr
			if l.thisIsParam {
				valExpr = &nir.Expr{Op: nir.OpParam, Name: l.thisName, Pos: l.pos(x.Start)}
			} else {
				valExpr = localExpr(l.thisName, l.pos(x.Start))
			}
			items = append(items, captureItem{
				isThis:    true,
				paramName: allocCapName("this"),
				typeID:    l.thisType,
				valueExpr: valExpr,
				pos:       l.pos(x.Start),
			})
		}
		if x.Kind == "PropertyAccessExpression" && x.Op != "?." && x.Name != "" && len(x.Children) == 1 {
			base := &x.Children[0]
			if base.Kind == "Identifier" && base.Target != 0 {
				if decl, ok := l.facts.Declaration(base.Target); ok && decl.Kind == frontend.DeclEnum {
					if decl.Start < spanStart || decl.Start >= spanEnd {
						key := fmt.Sprintf("%d:%s", decl.ID, x.Name)
						if !seenEnum[key] {
							var valExpr *nir.Expr
							if params := l.enumParams[decl.ID]; params != nil {
								if pName, ok := params[x.Name]; ok {
									valExpr = &nir.Expr{Op: nir.OpParam, Name: pName, Pos: l.pos(x.Start)}
								}
							}
							if valExpr == nil {
								if locals := l.enumLocals[decl.ID]; locals != nil {
									if lName, ok := locals[x.Name]; ok {
										valExpr = localExpr(lName, l.pos(x.Start))
									}
								}
							}
							if valExpr != nil {
								seenEnum[key] = true
								typeID := nir.TypeNumber
								for i := range decl.EnumMembers {
									if decl.EnumMembers[i].Name == x.Name && decl.EnumMembers[i].Kind == frontend.KindString {
										typeID = nir.TypeString
										break
									}
								}
								items = append(items, captureItem{
									enumDeclID: decl.ID,
									enumMember: x.Name,
									paramName:  allocCapName(decl.Name + "_" + x.Name),
									typeID:     typeID,
									valueExpr:  valExpr,
									pos:        l.pos(x.Start),
								})
							}
						}
					}
				}
			}
		}
		if x.Kind == "Identifier" {
			if x.Target != 0 {
				if decl, ok := l.facts.Declaration(x.Target); ok {
					if decl.Kind == frontend.DeclLocal || decl.Kind == frontend.DeclLet || decl.Kind == frontend.DeclParameter || (decl.Kind == frontend.DeclClass && l.classExprIDs[decl.ID]) {
						if (decl.Start < spanStart || decl.Start >= spanEnd || (n.Kind == "FunctionDeclaration" && decl.ID == n.Decl)) && !seenDecl[decl.ID] {
							seenDecl[decl.ID] = true
							item, err := l.captureDecl(decl, allocCapName(decl.Name), sc, x.Start)
							if err != nil {
								return err
							}
							items = append(items, item)
						}
					}
				}
			} else if x.Name != "" && !ownParams[x.Name] && !isShadowed(innerShadow, x.Name) && !seenArrow[x.Name] {
				if binding, ok := l.lookupEnclosingArrowParam(x.Name); ok {
					seenArrow[x.Name] = true
					items = append(items, captureItem{
						arrowName: x.Name,
						paramName: allocCapName(x.Name),
						typeID:    binding.typeID,
						valueExpr: binding.expr(l.pos(x.Start)),
						pos:       l.pos(x.Start),
					})
				}
			}
		}
		for i := range x.Children {
			if err := walk(&x.Children[i], innerShadow); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(n, nil); err != nil {
		return nil, err
	}
	return items, nil
}

func isShadowed(stack []map[string]bool, name string) bool {
	for _, m := range stack {
		if m[name] {
			return true
		}
	}
	return false
}

func (l *lowerer) lookupEnclosingArrowParam(name string) (arrowParamBinding, bool) {
	for i := len(l.arrowParamBindings) - 1; i >= 0; i-- {
		if b, ok := l.arrowParamBindings[i][name]; ok {
			return b, true
		}
	}
	return arrowParamBinding{}, false
}

func (l *lowerer) captureDecl(decl *frontend.Declaration, capName string, sc *scope, offset int) (captureItem, error) {
	pos := l.pos(offset)
	if boxed, ok := sc.lookupBoxed(decl.ID); ok {
		return captureItem{
			declID:     decl.ID,
			paramName:  capName,
			typeID:     boxed.cellType,
			elemTypeID: boxed.elemType,
			boxed:      true,
			valueExpr:  boxed.cellExpr(pos),
			pos:        pos,
		}, nil
	}
	var typeID int
	var err error
	if decl.Kind == frontend.DeclClass && l.classExprIDs[decl.ID] {
		typeID, err = l.classCtorTypeID(decl)
	} else {
		typeID, err = l.valueTypeID(decl.Type)
	}
	if err != nil {
		return captureItem{}, l.fail(offset, "lower.bad-type", "捕获变量 %q：%v", decl.Name, err)
	}
	if name, ok := sc.lookup(decl.ID); ok {
		return captureItem{
			declID:    decl.ID,
			paramName: capName,
			typeID:    typeID,
			valueExpr: localExpr(name, pos),
			pos:       pos,
		}, nil
	}
	if name, ok := sc.lookupParam(decl.ID); ok {
		return captureItem{
			declID:    decl.ID,
			paramName: capName,
			typeID:    typeID,
			valueExpr: &nir.Expr{Op: nir.OpParam, Name: name, Pos: pos},
			pos:       pos,
		}, nil
	}
	return captureItem{}, l.fail(offset, "lower.unknown-name", "捕获的变量 %q 不在外层作用域内", decl.Name)
}

// emitBoxedDecl 分配一个单字段堆单元 `{ v: initVal }` 并在当前作用域登记为装箱绑定。
// 若 forVar 为 true，额外用可变 OpLet 保存堆单元指针以支持 for 循环每轮独立环境复制。
func (l *lowerer) emitBoxedDecl(sc *scope, decl *frontend.Declaration, name string, value *nir.Expr, wantID int, offset int, forVar bool) ([]nir.Stmt, error) {
	pos := l.pos(offset)
	cellTypeID := l.types.cellType(wantID)
	if !forVar {
		if !sc.defineBoxed(decl.ID, boxedBinding{name: name, isParam: false, cellType: cellTypeID, elemType: wantID}) {
			return nil, l.fail(decl.Start, "lower.duplicate-name", "局部值 %q 在同一个块里重复定义", decl.Name)
		}
		l.addDebugLocal(sc, name, decl.Name, nir.DebugLocalLocal, cellTypeID, pos, false)
		return []nir.Stmt{{
			Op:     nir.OpObject,
			Name:   name,
			Type:   cellTypeID,
			Fields: []nir.ObjectField{{Name: "v", Value: *value}},
			Pos:    pos,
		}}, nil
	}
	initCell := l.tempName()
	l.addTempBinding(sc, initCell, cellTypeID, pos)
	if !sc.defineBoxed(decl.ID, boxedBinding{name: name, isParam: false, cellType: cellTypeID, elemType: wantID}) {
		return nil, l.fail(decl.Start, "lower.duplicate-name", "for 的循环变量 %q 重复定义", decl.Name)
	}
	return []nir.Stmt{
		{
			Op:     nir.OpObject,
			Name:   initCell,
			Type:   cellTypeID,
			Fields: []nir.ObjectField{{Name: "v", Value: *value}},
			Pos:    pos,
		},
		l.emitLet(sc, name, localExpr(initCell, pos), pos, decl.Name, nir.DebugLocalLocal, cellTypeID, true),
	}, nil
}

// cloneBoxedForVar 为经典 for (let i = ...) 在每轮进入更新前分配新堆单元，
// 复制当前值并更新循环槽位指针，使本轮迭代中创建的闭包永久持有独立环境。
func (l *lowerer) cloneBoxedForVar(name string, cellTypeID, elemTypeID int, sc *scope, offset int) []nir.Stmt {
	pos := l.pos(offset)
	oldVal := l.tempName()
	nextCell := l.tempName()
	l.addTempBinding(sc, nextCell, cellTypeID, pos)
	return []nir.Stmt{
		l.emitTemp(sc, oldVal, &nir.Expr{Op: nir.OpField, Name: "v", Operand: localExpr(name, pos), Pos: pos}, pos, elemTypeID),
		{
			Op:     nir.OpObject,
			Name:   nextCell,
			Type:   cellTypeID,
			Fields: []nir.ObjectField{{Name: "v", Value: *localExpr(oldVal, pos)}},
			Pos:    pos,
		},
		{
			Op:    nir.OpSet,
			Name:  name,
			Value: localExpr(nextCell, pos),
			Pos:   pos,
		},
	}
}

// mutableBoxedTarget 检查标识符赋值目标是否为被闭包捕获的可变 let 堆单元。
func (l *lowerer) mutableBoxedTarget(target *frontend.Node, sc *scope) (boxedBinding, bool) {
	if target == nil || target.Kind != "Identifier" || target.Target == 0 {
		return boxedBinding{}, false
	}
	decl, ok := l.facts.Declaration(target.Target)
	if !ok || decl.Kind != frontend.DeclLet {
		return boxedBinding{}, false
	}
	return sc.lookupBoxed(decl.ID)
}

