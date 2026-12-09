package c99

import (
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func (e *emitter) ensurePromiseBoxHelper(elemTypeID int) (string, error) {
	if name, ok := e.promiseBoxHelpers[elemTypeID]; ok {
		return name, nil
	}
	ct, err := e.cType(elemTypeID)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("tynel_pbox_%d", elemTypeID)
	decl := fmt.Sprintf(
		"static void* %s(%s v) {\n  %s* slot = (%s*)tynel_arena_alloc(&tynel_global_arena, sizeof(%s));\n  *slot = v;\n  return (void*)slot;\n}",
		name, ct, ct, ct, ct,
	)
	e.promiseBoxHelpers[elemTypeID] = name
	e.cloDecls = append(e.cloDecls, decl)
	return name, nil
}

func (e *emitter) ensurePromiseUnboxHelper(elemTypeID int) (string, error) {
	if name, ok := e.promiseUnboxHelpers[elemTypeID]; ok {
		return name, nil
	}
	ct, err := e.cType(elemTypeID)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("tynel_punbox_%d", elemTypeID)
	decl := fmt.Sprintf(
		"static %s %s(TynelPromise* p) {\n  void* raw = tynel_promise_await_raw(p);\n  if (!raw) tynel_data_error();\n  return *(%s*)raw;\n}",
		ct, name, ct,
	)
	e.promiseUnboxHelpers[elemTypeID] = name
	e.cloDecls = append(e.cloDecls, decl)
	return name, nil
}

func (e *emitter) ensurePromiseAllHelper(promArrTypeID int) (string, error) {
	if name, ok := e.promiseAllHelpers[promArrTypeID]; ok {
		return name, nil
	}
	pDef, ok := e.types[promArrTypeID]
	if !ok || pDef.Kind != nir.TypeKindPromise {
		return "", diagnostic.New(diagnostic.Internal, "c99.bad-promise-all", "promiseAll 结果类型 %d 不是 promise", promArrTypeID)
	}
	arrDef, ok := e.types[pDef.Element]
	if !ok || arrDef.Kind != nir.TypeKindArray {
		return "", diagnostic.New(diagnostic.Internal, "c99.bad-promise-all", "promiseAll 结果元素类型 %d 不是 array", pDef.Element)
	}
	sliceBoxFn, err := e.ensurePromiseBoxHelper(pDef.Element)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("tynel_pall_%d", promArrTypeID)
	var b strings.Builder
	fmt.Fprintf(&b, "static TynelPromise* %s(TynelSlice items) {\n", name)
	fmt.Fprintf(&b, "  TynelSlice out = { NULL, items.length, items.length };\n")
	if arrDef.Element != nir.TypeVoid {
		elemCT, err := e.cType(arrDef.Element)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "  if (items.length > 0) {\n    out.data = tynel_alloc((size_t)items.length * sizeof(%s), %d);\n  }\n", elemCT, pDef.Element)
		fmt.Fprintf(&b, "  TynelPromise** arr = (TynelPromise**)items.data;\n")
		fmt.Fprintf(&b, "  for (int32_t i = 0; i < items.length; i++) {\n")
		fmt.Fprintf(&b, "    TynelPromise* p = arr[i];\n")
		fmt.Fprintf(&b, "    if (!p) {\n      return tynel_promise_rejected(%d, tynel_new_error(0, 1, tynel_ascii_to_string(\"TypeError\"), tynel_ascii_to_string(\"nil Promise in Promise.all\")));\n    }\n", promArrTypeID)
		fmt.Fprintf(&b, "    tynel_promise_wait_settled(p);\n")
		fmt.Fprintf(&b, "    if (p->state == 2) return tynel_promise_rejected(%d, p->err);\n", promArrTypeID)
		fmt.Fprintf(&b, "    if (p->state != 1 || !p->value) tynel_data_error();\n")
		fmt.Fprintf(&b, "    ((%s*)out.data)[i] = *(%s*)p->value;\n", elemCT, elemCT)
		fmt.Fprintf(&b, "  }\n")
	} else {
		fmt.Fprintf(&b, "  TynelPromise** arr = (TynelPromise**)items.data;\n")
		fmt.Fprintf(&b, "  for (int32_t i = 0; i < items.length; i++) {\n")
		fmt.Fprintf(&b, "    TynelPromise* p = arr[i];\n")
		fmt.Fprintf(&b, "    if (!p) {\n      return tynel_promise_rejected(%d, tynel_new_error(0, 1, tynel_ascii_to_string(\"TypeError\"), tynel_ascii_to_string(\"nil Promise in Promise.all\")));\n    }\n", promArrTypeID)
		fmt.Fprintf(&b, "    tynel_promise_wait_settled(p);\n")
		fmt.Fprintf(&b, "    if (p->state == 2) return tynel_promise_rejected(%d, p->err);\n", promArrTypeID)
		fmt.Fprintf(&b, "    if (p->state != 1) tynel_data_error();\n")
		fmt.Fprintf(&b, "  }\n")
	}
	fmt.Fprintf(&b, "  return tynel_promise_resolved(%d, %s(out));\n}", promArrTypeID, sliceBoxFn)
	e.promiseAllHelpers[promArrTypeID] = name
	e.cloDecls = append(e.cloDecls, b.String())
	return name, nil
}

func (e *emitter) ensurePromiseAllSettledHelper(promArrTypeID int) (string, error) {
	if name, ok := e.promiseSettledHelpers[promArrTypeID]; ok {
		return name, nil
	}
	pDef, ok := e.types[promArrTypeID]
	if !ok || pDef.Kind != nir.TypeKindPromise {
		return "", diagnostic.New(diagnostic.Internal, "c99.bad-promise-settled", "promiseAllSettled 结果类型 %d 不是 promise", promArrTypeID)
	}
	arrDef, ok := e.types[pDef.Element]
	if !ok || arrDef.Kind != nir.TypeKindArray {
		return "", diagnostic.New(diagnostic.Internal, "c99.bad-promise-settled", "promiseAllSettled 结果元素类型 %d 不是 array", pDef.Element)
	}
	uDef, ok := e.types[arrDef.Element]
	if !ok || uDef.Kind != nir.TypeKindUnion {
		return "", diagnostic.New(diagnostic.Internal, "c99.bad-promise-settled", "promiseAllSettled 数组元素类型 %d 不是 union", arrDef.Element)
	}

	var fulfilledID, rejectedID, valTypeID int
	for _, memberID := range uDef.Members {
		mDef, ok := e.types[memberID]
		if !ok || mDef.Kind != nir.TypeKindObject {
			continue
		}
		for _, prop := range mDef.Properties {
			if prop.Name == "value" {
				fulfilledID = memberID
				valTypeID = prop.Type
			} else if prop.Name == "reason" {
				rejectedID = memberID
			}
		}
	}
	if fulfilledID == 0 || rejectedID == 0 {
		return "", diagnostic.New(diagnostic.Internal, "c99.bad-promise-settled", "promiseAllSettled 联合类型 %d 缺少 fulfilled/rejected 成员", uDef.ID)
	}

	sliceBoxFn, err := e.ensurePromiseBoxHelper(pDef.Element)
	if err != nil {
		return "", err
	}
	var valCT string
	if valTypeID != 0 && valTypeID != nir.TypeVoid {
		valCT, err = e.cType(valTypeID)
		if err != nil {
			return "", err
		}
	}

	name := fmt.Sprintf("tynel_psettled_%d", promArrTypeID)
	var b strings.Builder
	fmt.Fprintf(&b, "static TynelPromise* %s(TynelSlice items) {\n", name)
	fmt.Fprintf(&b, "  TynelSlice out = { NULL, items.length, items.length };\n")
	fmt.Fprintf(&b, "  if (items.length > 0) {\n    out.data = tynel_alloc((size_t)items.length * sizeof(TynelUnion_%d*), %d);\n  }\n", uDef.ID, pDef.Element)
	fmt.Fprintf(&b, "  TynelPromise** arr = (TynelPromise**)items.data;\n")
	fmt.Fprintf(&b, "  for (int32_t i = 0; i < items.length; i++) {\n")
	fmt.Fprintf(&b, "    TynelPromise* p = arr[i];\n")
	fmt.Fprintf(&b, "    if (p) tynel_promise_wait_settled(p);\n")
	fmt.Fprintf(&b, "    TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n", uDef.ID, uDef.ID, uDef.ID, uDef.ID)
	fmt.Fprintf(&b, "    if (p && p->state == 1) {\n")
	fmt.Fprintf(&b, "      TynelObj_%d* fo = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", fulfilledID, fulfilledID, fulfilledID, fulfilledID)
	fmt.Fprintf(&b, "      fo->f_%s = tynel_ascii_to_string(\"fulfilled\");\n", mangle("status"))
	if valCT != "" {
		fmt.Fprintf(&b, "      if (!p->value) tynel_data_error();\n")
		fmt.Fprintf(&b, "      fo->f_%s = *(%s*)p->value;\n", mangle("value"), valCT)
	}
	fmt.Fprintf(&b, "      u->tag = %d;\n", fulfilledID)
	fmt.Fprintf(&b, "      u->v.m_%d = fo;\n", fulfilledID)
	fmt.Fprintf(&b, "    } else {\n")
	fmt.Fprintf(&b, "      TynelObj_%d* ro = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", rejectedID, rejectedID, rejectedID, rejectedID)
	fmt.Fprintf(&b, "      ro->f_%s = tynel_ascii_to_string(\"rejected\");\n", mangle("status"))
	fmt.Fprintf(&b, "      ro->f_%s = (p && p->err) ? p->err : tynel_new_error(0, 1, tynel_ascii_to_string(\"TypeError\"), tynel_ascii_to_string(\"nil Promise in Promise.allSettled\"));\n", mangle("reason"))
	fmt.Fprintf(&b, "      u->tag = %d;\n", rejectedID)
	fmt.Fprintf(&b, "      u->v.m_%d = ro;\n", rejectedID)
	fmt.Fprintf(&b, "    }\n")
	fmt.Fprintf(&b, "    ((TynelUnion_%d**)out.data)[i] = u;\n", uDef.ID)
	fmt.Fprintf(&b, "  }\n")
	fmt.Fprintf(&b, "  return tynel_promise_resolved(%d, %s(out));\n}", promArrTypeID, sliceBoxFn)
	e.promiseSettledHelpers[promArrTypeID] = name
	e.cloDecls = append(e.cloDecls, b.String())
	return name, nil
}

func (e *emitter) emitAsyncReturnAction(expr, indent string) (string, error) {
	if e.curFuncResult == nir.TypeVoid || expr == "" {
		return fmt.Sprintf(
			"%sif (tynel_try_top == &_async_frame) tynel_try_top = _async_frame.prev;\n%stynel_gc_root_top = _gc_fn_base;\n%sreturn tynel_promise_resolved(%d, NULL);\n",
			indent, indent, indent, e.curFuncPromiseType,
		), nil
	}
	ct, err := e.cType(e.curFuncResult)
	if err != nil {
		return "", err
	}
	boxFn, err := e.ensurePromiseBoxHelper(e.curFuncResult)
	if err != nil {
		return "", err
	}
	e.tmpIdx++
	retTmp := fmt.Sprintf("_aret_%d", e.tmpIdx)
	return fmt.Sprintf(
		"%s{ %s %s = (%s); if (tynel_try_top == &_async_frame) tynel_try_top = _async_frame.prev; tynel_gc_root_top = _gc_fn_base; return tynel_promise_resolved(%d, %s(%s)); }\n",
		indent, ct, retTmp, expr, e.curFuncPromiseType, boxFn, retTmp,
	), nil
}

func (e *emitter) emitPromiseExpr(ex *nir.Expr) (string, int, error) {
	switch ex.Op {
	case nir.OpToString:
		op, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_number_to_string(%s)", op), nir.TypeString, nil
	case nir.OpAwait:
		op, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		if ex.Type == nir.TypeVoid {
			return fmt.Sprintf("tynel_promise_await_void(%s)", op), nir.TypeVoid, nil
		}
		unboxFn, err := e.ensurePromiseUnboxHelper(ex.Type)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("%s(%s)", unboxFn, op), ex.Type, nil
	case nir.OpPromiseResolve:
		pDef, ok := e.types[ex.Type]
		if !ok || pDef.Kind != nir.TypeKindPromise {
			return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-promise-resolve", "promiseResolve 类型 %d 不是 promise", ex.Type)
		}
		if ex.Operand == nil || pDef.Element == nir.TypeVoid {
			return fmt.Sprintf("tynel_promise_resolved(%d, NULL)", ex.Type), ex.Type, nil
		}
		val, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		boxFn, err := e.ensurePromiseBoxHelper(pDef.Element)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_promise_resolved(%d, %s(%s))", ex.Type, boxFn, val), ex.Type, nil
	case nir.OpPromiseReject:
		errExpr, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_promise_rejected(%d, %s)", ex.Type, errExpr), ex.Type, nil
	case nir.OpPromiseAll:
		items, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		helper, err := e.ensurePromiseAllHelper(ex.Type)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("%s(%s)", helper, items), ex.Type, nil
	case nir.OpPromiseRace:
		items, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_promise_race(%d, %s)", ex.Type, items), ex.Type, nil
	case nir.OpPromiseAllSettled:
		items, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		helper, err := e.ensurePromiseAllSettledHelper(ex.Type)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("%s(%s)", helper, items), ex.Type, nil
	default:
		return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-promise-expr", "未处理的 async/promise 表达式 %q", ex.Op)
	}
}
