package sema

import "github.com/Mahoo12138/tynel/compiler/frontend"

// checkValueDeclCall 校验通过变量、常量、参数或字段（函数值）发起的调用。
// 防止将非函数值当函数调用，或对函数类型变量的实参数量/类型静默放行。
func (c *checker) checkValueDeclCall(call *frontend.Call, decl *frontend.Declaration) {
	if call == nil || decl == nil || decl.Type == nil {
		return
	}
	dt := c.eval.Resolve(decl.Type)
	if dt == nil || dt.Kind == frontend.KindAny || dt.Kind == frontend.KindTypeParameter || dt.Kind == frontend.KindNever {
		return
	}
	if dt.Kind != frontend.KindFunction {
		// 跳过类声明（new 表达式在 NewExpression 独立检查）。
		if decl.Kind == frontend.DeclClass {
			return
		}
		c.report(call.Start, "sema.not-callable", "不能调用非函数类型的 %q（类型 %s）", decl.Name, dt.String())
		return
	}
	if call.HasSpread {
		return
	}
	minArgs, maxArgs, hasRest := 0, 0, false
	for _, p := range dt.Params {
		if p.Rest {
			hasRest = true
			continue
		}
		maxArgs++
		if !p.Optional && !p.HasDefault {
			minArgs++
		}
	}
	gotArgs := len(call.Arguments)
	if gotArgs < minArgs || (!hasRest && gotArgs > maxArgs) {
		c.report(call.Start, "sema.arg-count", "调用函数值 %q 期望 %d..%d 个实参，实际传入 %d 个", decl.Name, minArgs, maxArgs, gotArgs)
		return
	}
	for idx, argType := range call.Arguments {
		var param *frontend.Field
		for i := range dt.Params {
			if dt.Params[i].Rest {
				param = &dt.Params[i]
				break
			}
			if i == idx {
				param = &dt.Params[i]
				break
			}
		}
		if param == nil {
			continue
		}
		expected := &param.Type
		if param.Rest {
			if r := c.eval.Resolve(expected); r != nil && r.Kind == frontend.KindArray && r.Element != nil {
				expected = r.Element
			}
		}
		if param.Optional || param.HasDefault {
			expected = &frontend.Type{
				Kind:    frontend.KindUnion,
				Members: []frontend.Type{*expected, {Kind: frontend.KindUndefined}},
			}
		}
		if c.facts.ContainsTypeParameter(expected) {
			continue
		}
		if !c.eval.AssignableTo(&argType, expected) {
			c.report(call.Start, "sema.type-mismatch", "调用函数值 %q 第 %d 个实参类型 %s 不能赋值给形参类型 %s",
				decl.Name, idx+1, argType.String(), expected.String())
		}
	}
}

// checkExprCallable 检查无绑定目标的被调表达式是否明显属于不可调用的基础/容器类型。
func (c *checker) checkExprCallable(start int, calleeType *frontend.Type) {
	if calleeType == nil {
		return
	}
	r := c.eval.Resolve(calleeType)
	if r == nil {
		return
	}
	switch r.Kind {
	case frontend.KindNumber, frontend.KindString, frontend.KindBoolean,
		frontend.KindNull, frontend.KindUndefined, frontend.KindVoid,
		frontend.KindArray, frontend.KindTuple, frontend.KindUnknown,
		frontend.KindConstructor:
		c.report(start, "sema.not-callable", "类型 %s 不可调用", r.String())
	case frontend.KindObject:
		if len(r.ConstructSignatures) > 0 && len(r.CallSignatures) == 0 {
			c.report(start, "sema.not-callable", "构造器接口类型 %s 不可作为普通函数调用，请使用 new", r.String())
		}
	}
}

func (c *checker) isSkippableOperand(t *frontend.Type) bool {
	if t == nil {
		return true
	}
	r := c.eval.Resolve(t)
	if r == nil {
		return true
	}
	return r.Kind == frontend.KindAny || r.Kind == frontend.KindTypeParameter || r.Kind == frontend.KindNever || r.Kind == ""
}

func (c *checker) checkNumericOperand(start int, op string, t *frontend.Type) {
	if c.isSkippableOperand(t) {
		return
	}
	numT := &frontend.Type{Kind: frontend.KindNumber}
	if !c.eval.AssignableTo(t, numT) {
		c.report(start, "sema.type-mismatch", "运算符 %q 要求 number 操作数，实际为 %s", op, t.String())
	}
}

func (c *checker) checkBinaryOperandTypes(start int, op string, lhs, rhs *frontend.Type) {
	if c.isSkippableOperand(lhs) || c.isSkippableOperand(rhs) {
		return
	}
	numT := &frontend.Type{Kind: frontend.KindNumber}
	strT := &frontend.Type{Kind: frontend.KindString}
	switch op {
	case "-", "*", "/", "%", "**", "&", "|", "^", "<<", ">>", ">>>",
		"-=", "*=", "/=", "%=", "**=", "&=", "|=", "^=", "<<=", ">>=", ">>>=":
		if !c.eval.AssignableTo(lhs, numT) {
			c.report(start, "sema.type-mismatch", "运算符 %q 左操作数要求 number，实际为 %s", op, lhs.String())
		}
		if !c.eval.AssignableTo(rhs, numT) {
			c.report(start, "sema.type-mismatch", "运算符 %q 右操作数要求 number，实际为 %s", op, rhs.String())
		}
	case "<", "<=", ">", ">=":
		bothNum := c.eval.AssignableTo(lhs, numT) && c.eval.AssignableTo(rhs, numT)
		bothStr := c.eval.AssignableTo(lhs, strT) && c.eval.AssignableTo(rhs, strT)
		if !bothNum && !bothStr {
			c.report(start, "sema.type-mismatch", "比较运算符 %q 要求两侧同为 number 或同为 string，实际为 %s 与 %s", op, lhs.String(), rhs.String())
		}
	case "+", "+=":
		bothNum := c.eval.AssignableTo(lhs, numT) && c.eval.AssignableTo(rhs, numT)
		bothStr := c.eval.AssignableTo(lhs, strT) && c.eval.AssignableTo(rhs, strT)
		if bothNum || bothStr {
			return
		}
		// 仅允许 string 与 number/boolean 拼接；拒绝 boolean+number、object+number、null+number 等非法相加。
		strOrScalar := func(a, b *frontend.Type) bool {
			if !c.eval.AssignableTo(a, strT) {
				return false
			}
			return c.eval.AssignableTo(b, numT) || c.eval.AssignableTo(b, &frontend.Type{Kind: frontend.KindBoolean})
		}
		if op == "+" && (strOrScalar(lhs, rhs) || strOrScalar(rhs, lhs)) {
			return
		}
		c.report(start, "sema.type-mismatch", "运算符 %q 不支持操作数类型 %s 与 %s", op, lhs.String(), rhs.String())
	}
}

func (c *checker) checkElementAccess(start int, base, index *frontend.Type) {
	if c.isSkippableOperand(base) {
		return
	}
	rb := c.eval.Resolve(base)
	if rb == nil {
		return
	}
	switch rb.Kind {
	case frontend.KindNull, frontend.KindUndefined, frontend.KindVoid, frontend.KindNumber, frontend.KindBoolean, frontend.KindUnknown:
		c.report(start, "sema.invalid-index", "类型 %s 不支持索引访问", rb.String())
	case frontend.KindArray, frontend.KindTuple:
		if !c.isSkippableOperand(index) && !c.eval.AssignableTo(index, &frontend.Type{Kind: frontend.KindNumber}) {
			c.report(start, "sema.type-mismatch", "数组/元组索引必须为 number，实际为 %s", index.String())
		}
	case frontend.KindString:
		if !c.isSkippableOperand(index) && !c.eval.AssignableTo(index, &frontend.Type{Kind: frontend.KindNumber}) {
			c.report(start, "sema.type-mismatch", "字符串索引必须为 number，实际为 %s", index.String())
		}
	}
}
