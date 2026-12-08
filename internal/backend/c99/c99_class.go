package c99

import (
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func (e *emitter) emitConstructorHelpers(b *strings.Builder, td nir.TypeDef) error {
	for sigIdx, sig := range td.Signatures {
		if sig.Abstract {
			continue
		}
		retCT, err := e.cType(sig.Result)
		if err != nil {
			return err
		}
		paramDecls := []string{"TynelConstructor _c"}
		fnPtrParams := []string{"void*"}
		callArgs := []string{"_c.ctor.env"}
		for pi, p := range sig.Params {
			pt, err := e.cType(p.Type)
			if err != nil {
				return err
			}
			pname := fmt.Sprintf("_p%d", pi)
			paramDecls = append(paramDecls, fmt.Sprintf("%s %s", pt, pname))
			fnPtrParams = append(fnPtrParams, pt)
			callArgs = append(callArgs, pname)
		}
		fnPtrType := fmt.Sprintf("%s (*)(%s)", retCT, strings.Join(fnPtrParams, ", "))
		fmt.Fprintf(b, "static %s tynel_construct_%d_%d(%s) {\n", retCT, td.ID, sigIdx, strings.Join(paramDecls, ", "))
		b.WriteString("  if (!_c.ctor.code) tynel_data_error();\n")
		fmt.Fprintf(b, "  return ((%s)_c.ctor.code)(%s);\n}\n", fnPtrType, strings.Join(callArgs, ", "))
	}
	return nil
}

func (e *emitter) emitClassStmt(st nir.Stmt, indent string) (string, error) {
	td, ok := e.types[st.Type]
	if !ok || td.Kind != nir.TypeKindConstructor {
		return "", diagnostic.New(diagnostic.Internal, "c99.unknown-type", "class 类型 %d 不是 constructor", st.Type)
	}
	e.cloIdx++
	idx := e.cloIdx
	var b strings.Builder

	parentMetaExpr := "NULL"
	if st.Parent != nil {
		parentExpr, _, err := e.emitExpr(st.Parent)
		if err != nil {
			return "", err
		}
		parentMetaExpr = fmt.Sprintf("(%s).meta", parentExpr)
	}

	flags := uint32(0)
	if st.Function == "" {
		flags |= 1 // TYNEL_CLASS_FLAG_ABSTRACT
	}
	metaVar := fmt.Sprintf("_cmeta_%d", idx)
	fmt.Fprintf(&b, "%sconst TynelClassMeta* %s = tynel_new_class_meta(%dULL, %s, %du);\n",
		indent, metaVar, st.ID, parentMetaExpr, flags)

	// 先物化全部捕获项，确保仅求值一次并同时供给构造器环境与 StaticInit。
	capVars := make([]string, len(st.Items))
	capCTs := make([]string, len(st.Items))
	for i := range st.Items {
		val, valType, err := e.emitExpr(&st.Items[i])
		if err != nil {
			return "", err
		}
		ct, err := e.cType(valType)
		if err != nil {
			return "", err
		}
		cvar := fmt.Sprintf("_clscap_%d_%d", idx, i)
		fmt.Fprintf(&b, "%s%s %s = %s;\n", indent, ct, cvar, val)
		capVars[i] = cvar
		capCTs[i] = ct
	}

	ctorExpr := "(TynelClosure){ NULL, NULL }"
	if st.Function != "" {
		fn, ok := e.funcs[st.Function]
		if !ok {
			return "", diagnostic.New(diagnostic.Internal, "c99.unknown-func", "class 引用了未知构造器函数 %q", st.Function)
		}
		thunkName := fmt.Sprintf("tynel_cls_thunk_%d", idx)
		retCT, err := e.cType(fn.Result)
		if err != nil {
			return "", err
		}
		var declBuf strings.Builder
		if len(capCTs) > 0 {
			fmt.Fprintf(&declBuf, "typedef struct TynelClsEnv_%d {\n", idx)
			for i, ct := range capCTs {
				fmt.Fprintf(&declBuf, "  %s c_%d;\n", ct, i)
			}
			fmt.Fprintf(&declBuf, "} TynelClsEnv_%d;\n", idx)
		}
		thunkParams := []string{"void* _env_raw"}
		callArgs := make([]string, 0, len(fn.Params))
		for i := range capCTs {
			callArgs = append(callArgs, fmt.Sprintf("_env->c_%d", i))
		}
		for i := len(capCTs); i < len(fn.Params); i++ {
			pt, err := e.cType(fn.Params[i].Type)
			if err != nil {
				return "", err
			}
			pname := fmt.Sprintf("_p%d", i-len(capCTs))
			thunkParams = append(thunkParams, fmt.Sprintf("%s %s", pt, pname))
			callArgs = append(callArgs, pname)
		}
		fmt.Fprintf(&declBuf, "static %s %s(%s) {\n", retCT, thunkName, strings.Join(thunkParams, ", "))
		if len(capCTs) > 0 {
			fmt.Fprintf(&declBuf, "  TynelClsEnv_%d* _env = (TynelClsEnv_%d*)_env_raw;\n", idx, idx)
		} else {
			declBuf.WriteString("  (void)_env_raw;\n")
		}
		fmt.Fprintf(&declBuf, "  return fn_%s(%s);\n}", mangle(fn.Name), strings.Join(callArgs, ", "))
		e.cloDecls = append(e.cloDecls, declBuf.String())

		envPtrExpr := "NULL"
		if len(capVars) > 0 {
			envVar := fmt.Sprintf("_clsenv_%d", idx)
			fmt.Fprintf(&b, "%sTynelClsEnv_%d* %s = (TynelClsEnv_%d*)tynel_arena_alloc(&tynel_global_arena, sizeof(TynelClsEnv_%d));\n",
				indent, idx, envVar, idx, idx)
			for i, cvar := range capVars {
				fmt.Fprintf(&b, "%s%s->c_%d = %s;\n", indent, envVar, i, cvar)
			}
			envPtrExpr = fmt.Sprintf("(void*)%s", envVar)
		}
		ctorExpr = fmt.Sprintf("(TynelClosure){ (TynelFnPtr)%s, %s }", thunkName, envPtrExpr)
	}

	staticsExpr := "NULL"
	if st.Value != nil {
		sv, _, err := e.emitExpr(st.Value)
		if err != nil {
			return "", err
		}
		staticsExpr = fmt.Sprintf("(void*)(%s)", sv)
	} else if td.Statics != 0 {
		staticsExpr = fmt.Sprintf("tynel_alloc(sizeof(TynelObj_%d), %d)", td.Statics, td.Statics)
	}

	e.locals[st.Name] = st.Type
	fmt.Fprintf(&b, "%sTynelConstructor l_%s = { %s, %s, %s };\n",
		indent, mangle(st.Name), metaVar, ctorExpr, staticsExpr)

	if st.StaticInit != "" {
		initArgs := make([]string, 0, 1+len(capVars))
		initArgs = append(initArgs, "l_"+mangle(st.Name))
		initArgs = append(initArgs, capVars...)
		fmt.Fprintf(&b, "%sfn_%s(%s);\n", indent, mangle(st.StaticInit), strings.Join(initArgs, ", "))
	}
	return b.String(), nil
}

func (e *emitter) emitConstructExpr(ex *nir.Expr) (string, int, error) {
	callee, calleeType, err := e.emitExpr(ex.Callee)
	if err != nil {
		return "", 0, err
	}
	td, ok := e.types[calleeType]
	if !ok || td.Kind != nir.TypeKindConstructor {
		return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-construct", "construct 目标类型 %d 不是 constructor", calleeType)
	}
	sig := td.Signatures[ex.Signature]
	args := make([]string, 0, 1+len(sig.Params))
	args = append(args, callee)
	for i := range sig.Params {
		if i < len(ex.Args) {
			a, _, err := e.emitExpr(&ex.Args[i])
			if err != nil {
				return "", 0, err
			}
			args = append(args, a)
		} else {
			z, err := e.cZeroValue(sig.Params[i].Type)
			if err != nil {
				return "", 0, err
			}
			args = append(args, z)
		}
	}
	return fmt.Sprintf("tynel_construct_%d_%d(%s)", calleeType, ex.Signature, strings.Join(args, ", ")), ex.Type, nil
}

func (e *emitter) emitInstanceOfExpr(ex *nir.Expr) (string, int, error) {
	left, leftType, err := e.emitExpr(ex.Left)
	if err != nil {
		return "", 0, err
	}
	right, _, err := e.emitExpr(ex.Right)
	if err != nil {
		return "", 0, err
	}
	ltd, ok := e.types[leftType]
	if !ok {
		return "((uint8_t)0)", nir.TypeBool, nil
	}
	switch ltd.Kind {
	case nir.TypeKindObject:
		for _, p := range ltd.Properties {
			if p.Name == "$classDesc" {
				if ptd, ok := e.types[p.Type]; ok && ptd.Kind == nir.TypeKindConstructor {
					return fmt.Sprintf("tynel_instanceof((%s)->f_%s.meta, (%s).meta)", left, mangle("$classDesc"), right), nir.TypeBool, nil
				}
			}
		}
		return "((uint8_t)0)", nir.TypeBool, nil
	case nir.TypeKindError:
		return fmt.Sprintf("((uint8_t)((%s) != NULL && (%s).meta != NULL && (uint64_t)(%s)->class_id == (%s).meta->class_id))",
			left, right, left, right), nir.TypeBool, nil
	default:
		return "((uint8_t)0)", nir.TypeBool, nil
	}
}

func (e *emitter) cZeroValue(typeID int) (string, error) {
	switch typeID {
	case nir.TypeNumber:
		return "0.0", nil
	case nir.TypeBool, nir.TypeNull, nir.TypeUndefined:
		return "((uint8_t)0)", nil
	case nir.TypeString:
		return "((TynelString){ NULL, 0 })", nil
	}
	td, ok := e.types[typeID]
	if !ok {
		return "", diagnostic.New(diagnostic.Internal, "c99.unknown-type", "未知 NIR 类型 ID %d", typeID)
	}
	switch td.Kind {
	case nir.TypeKindObject, nir.TypeKindTuple, nir.TypeKindUnion, nir.TypeKindError, nir.TypeKindPromise:
		return "NULL", nil
	case nir.TypeKindArray:
		return "((TynelSlice){ NULL, 0, 0 })", nil
	case nir.TypeKindFunction:
		return "((TynelClosure){ NULL, NULL })", nil
	case nir.TypeKindConstructor:
		return "((TynelConstructor){ NULL, { NULL, NULL }, NULL })", nil
	default:
		return "", diagnostic.New(diagnostic.Capability, "c99.unsupported-type", "C99 后端不支持类型 %q 的零值", td.Kind)
	}
}
