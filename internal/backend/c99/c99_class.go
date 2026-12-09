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
	b.WriteString(e.emitGCRootReg("l_"+mangle(st.Name), st.Type, indent))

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
	case nir.TypeKindObject, nir.TypeKindTuple, nir.TypeKindUnion, nir.TypeKindError, nir.TypeKindPromise,
		nir.TypeKindList, nir.TypeKindMap, nir.TypeKindSet, nir.TypeKindBytes, nir.TypeKindStringBuilder:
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

func isC99CollectionNative(id string) bool {
	return strings.HasPrefix(id, "tynel.collections.")
}

func (e *emitter) sameValueZeroExpr(typeID int, a, b string) string {
	switch typeID {
	case nir.TypeNumber:
		return fmt.Sprintf("(((%s) == (%s)) || (isnan(%s) && isnan(%s)))", a, b, a, b)
	case nir.TypeString:
		return fmt.Sprintf("tynel_str_eq(%s, %s)", a, b)
	default:
		if td, ok := e.types[typeID]; ok && td.Kind == nir.TypeKindConstructor {
			return fmt.Sprintf("((%s).meta == (%s).meta)", a, b)
		}
		return fmt.Sprintf("((%s) == (%s))", a, b)
	}
}

func (e *emitter) ensureMapEntryStruct(kID, vID int) (string, error) {
	key := fmt.Sprintf("map_entry_%d_%d", kID, vID)
	if name, ok := e.collHelpers[key]; ok {
		return name, nil
	}
	kCT, err := e.cType(kID)
	if err != nil {
		return "", err
	}
	vCT, err := e.cType(vID)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("TynelMapEntry_%d_%d", kID, vID)
	decl := fmt.Sprintf("typedef struct %s {\n  %s key;\n  %s val;\n  uint8_t alive;\n} %s;", name, kCT, vCT, name)
	e.collHelpers[key] = name
	e.cloDecls = append(e.cloDecls, decl)
	return name, nil
}

func (e *emitter) ensureSetEntryStruct(tID int) (string, error) {
	key := fmt.Sprintf("set_entry_%d", tID)
	if name, ok := e.collHelpers[key]; ok {
		return name, nil
	}
	tCT, err := e.cType(tID)
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("TynelSetEntry_%d", tID)
	decl := fmt.Sprintf("typedef struct %s {\n  %s val;\n  uint8_t alive;\n} %s;", name, tCT, name)
	e.collHelpers[key] = name
	e.cloDecls = append(e.cloDecls, decl)
	return name, nil
}

func (e *emitter) emitCollectionNativeExpr(ex *nir.Expr) (string, int, error) {
	e.usedNatives = true
	args := make([]string, len(ex.Args))
	argTypes := make([]int, len(ex.Args))
	for i := range ex.Args {
		a, at, err := e.emitExpr(&ex.Args[i])
		if err != nil {
			return "", 0, err
		}
		args[i] = a
		argTypes[i] = at
	}
	short := strings.TrimPrefix(ex.Function, "tynel.collections.")
	switch short {
	case "list_new":
		return fmt.Sprintf("((TynelList*)tynel_alloc(sizeof(TynelList), %d))", ex.Type), ex.Type, nil
	case "list_len":
		return fmt.Sprintf("((double)(%s)->length)", args[0]), nir.TypeNumber, nil
	case "list_cap":
		return fmt.Sprintf("((double)(%s)->capacity)", args[0]), nir.TypeNumber, nil
	case "map_new":
		return fmt.Sprintf("((TynelMap*)tynel_alloc(sizeof(TynelMap), %d))", ex.Type), ex.Type, nil
	case "map_size":
		return fmt.Sprintf("((double)(%s)->size)", args[0]), nir.TypeNumber, nil
	case "set_new":
		return fmt.Sprintf("((TynelSet*)tynel_alloc(sizeof(TynelSet), %d))", ex.Type), ex.Type, nil
	case "set_size":
		return fmt.Sprintf("((double)(%s)->size)", args[0]), nir.TypeNumber, nil
	}
	if strings.HasPrefix(short, "list_") {
		return e.emitListNative(short, ex, args, argTypes)
	}
	if strings.HasPrefix(short, "map_") {
		return e.emitMapNative(short, ex, args)
	}
	if strings.HasPrefix(short, "set_") {
		return e.emitSetNative(short, ex, args)
	}
	if strings.HasPrefix(short, "array_") {
		return e.emitArrayNative(short, ex, args, argTypes)
	}
	return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-collection-native", "未处理的集合原生绑定 %q", ex.Function)
}

func (e *emitter) emitListNative(short string, ex *nir.Expr, args []string, argTypes []int) (string, int, error) {
	tID := ex.TypeArgs[0]
	tCT, err := e.cType(tID)
	if err != nil {
		return "", 0, err
	}
	var b strings.Builder
	switch short {
	case "list_with_capacity":
		key := fmt.Sprintf("list_wcap_%d_%d", ex.Type, tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelList* %s(double cap) {\n", fnName)
			b.WriteString("  if (!isfinite(cap) || trunc(cap) != cap || cap < 0.0 || cap > 16777216.0) tynel_data_error();\n")
			fmt.Fprintf(&b, "  TynelList* l = (TynelList*)tynel_alloc(sizeof(TynelList), %d);\n", ex.Type)
			fmt.Fprintf(&b, "  int32_t c = (int32_t)cap;\n  if (c > 0) { l->data = tynel_arena_alloc(&tynel_global_arena, (size_t)c * sizeof(%s)); l->capacity = c; }\n  return l;\n}", tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), ex.Type, nil

	case "list_from_array":
		key := fmt.Sprintf("list_from_arr_%d_%d", ex.Type, tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelList* %s(TynelSlice arr) {\n", fnName)
			fmt.Fprintf(&b, "  TynelList* l = (TynelList*)tynel_alloc(sizeof(TynelList), %d);\n", ex.Type)
			fmt.Fprintf(&b, "  if (arr.length > 0) { l->data = tynel_arena_alloc(&tynel_global_arena, (size_t)arr.length * sizeof(%s)); memcpy(l->data, arr.data, (size_t)arr.length * sizeof(%s)); l->length = arr.length; l->capacity = arr.length; }\n  return l;\n}", tCT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), ex.Type, nil

	case "list_get":
		key := fmt.Sprintf("list_get_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static %s %s(TynelList* l, double idx) {\n  if (!l) tynel_data_error();\n  return ((%s*)l->data)[tynel_check_index(idx, l->length)];\n}", tCT, fnName, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), ex.Type, nil

	case "list_set":
		key := fmt.Sprintf("list_set_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static void %s(TynelList* l, double idx, %s val) {\n  if (!l) tynel_data_error();\n  ((%s*)l->data)[tynel_check_index(idx, l->length)] = val;\n}", fnName, tCT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s, %s)", fnName, args[0], args[1], args[2]), nir.TypeVoid, nil

	case "list_push":
		key := fmt.Sprintf("list_push_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static double %s(TynelList* l, %s val) {\n  if (!l) tynel_data_error();\n", fnName, tCT)
			fmt.Fprintf(&b, "  if (l->length >= l->capacity) { int32_t nc = l->capacity > 0 ? l->capacity * 2 : 8; void* nd = tynel_arena_alloc(&tynel_global_arena, (size_t)nc * sizeof(%s)); if (l->length > 0 && l->data) memcpy(nd, l->data, (size_t)l->length * sizeof(%s)); l->data = nd; l->capacity = nc; }\n", tCT, tCT)
			fmt.Fprintf(&b, "  ((%s*)l->data)[l->length++] = val;\n  return (double)l->length;\n}", tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), nir.TypeNumber, nil

	case "list_pop":
		key := fmt.Sprintf("list_pop_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static %s %s(TynelList* l) {\n  if (!l || l->length <= 0) tynel_data_error();\n  l->length--;\n  %s v = ((%s*)l->data)[l->length];\n  memset((%s*)l->data + l->length, 0, sizeof(%s));\n  return v;\n}", tCT, fnName, tCT, tCT, tCT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), ex.Type, nil

	case "list_clear":
		key := fmt.Sprintf("list_clear_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static void %s(TynelList* l) {\n  if (!l) tynel_data_error();\n  if (l->length > 0 && l->data) memset(l->data, 0, (size_t)l->length * sizeof(%s));\n  l->length = 0;\n}", fnName, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), nir.TypeVoid, nil

	case "list_to_array":
		key := fmt.Sprintf("list_to_arr_%d_%d", ex.Type, tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(TynelList* l) {\n  if (!l) tynel_data_error();\n  TynelSlice out = { NULL, l->length, l->length };\n", fnName)
			fmt.Fprintf(&b, "  if (l->length > 0) { out.data = tynel_alloc((size_t)l->length * sizeof(%s), %d); memcpy(out.data, l->data, (size_t)l->length * sizeof(%s)); }\n  return out;\n}", tCT, ex.Type, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), ex.Type, nil

	case "list_reverse":
		key := fmt.Sprintf("list_rev_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static void %s(TynelList* l) {\n  if (!l) tynel_data_error();\n  %s* d = (%s*)l->data;\n  for (int32_t i = 0, j = l->length - 1; i < j; i++, j--) { %s tmp = d[i]; d[i] = d[j]; d[j] = tmp; }\n}", fnName, tCT, tCT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), nir.TypeVoid, nil

	case "list_slice":
		key := fmt.Sprintf("list_slice_%d_%d", ex.Type, tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelList* %s(TynelList* l, double start, double end) {\n  if (!l) tynel_data_error();\n  int32_t a = tynel_slice_idx(start, l->length);\n  int32_t b = tynel_slice_idx(end, l->length);\n", fnName)
			fmt.Fprintf(&b, "  TynelList* out = (TynelList*)tynel_alloc(sizeof(TynelList), %d);\n", ex.Type)
			fmt.Fprintf(&b, "  if (b > a) { int32_t n = b - a; out->data = tynel_arena_alloc(&tynel_global_arena, (size_t)n * sizeof(%s)); memcpy(out->data, (%s*)l->data + a, (size_t)n * sizeof(%s)); out->length = n; out->capacity = n; }\n  return out;\n}", tCT, tCT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s, %s)", fnName, args[0], args[1], args[2]), ex.Type, nil

	case "list_extend":
		key := fmt.Sprintf("list_ext_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static double %s(TynelList* l, TynelSlice arr) {\n  if (!l) tynel_data_error();\n", fnName)
			fmt.Fprintf(&b, "  if (arr.length > 0) { int32_t need = l->length + arr.length; if (need > l->capacity) { int32_t nc = l->capacity > 0 ? l->capacity * 2 : 8; while (nc < need) nc *= 2; void* nd = tynel_arena_alloc(&tynel_global_arena, (size_t)nc * sizeof(%s)); if (l->length > 0 && l->data) memcpy(nd, l->data, (size_t)l->length * sizeof(%s)); l->data = nd; l->capacity = nc; } memcpy((%s*)l->data + l->length, arr.data, (size_t)arr.length * sizeof(%s)); l->length = need; }\n  return (double)l->length;\n}", tCT, tCT, tCT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), nir.TypeNumber, nil

	case "list_sort":
		cmpTypeID := argTypes[1]
		key := fmt.Sprintf("list_sort_%d_%d", tID, cmpTypeID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static void %s(TynelList* l, TynelClosure cmp) {\n  if (!l) tynel_data_error();\n  %s* d = (%s*)l->data;\n", fnName, tCT, tCT)
			fmt.Fprintf(&b, "  for (int32_t i = 1; i < l->length; i++) { %s key = d[i]; int32_t j = i - 1; while (j >= 0 && tynel_invoke_%d(cmp, key, d[j]) < 0.0) { d[j + 1] = d[j]; j--; } d[j + 1] = key; }\n}", tCT, cmpTypeID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), nir.TypeVoid, nil
	}
	return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-list-native", "未处理的 list 原生绑定 %q", short)
}

func (e *emitter) emitMapNative(short string, ex *nir.Expr, args []string) (string, int, error) {
	kID, vID := ex.TypeArgs[0], ex.TypeArgs[1]
	entryT, err := e.ensureMapEntryStruct(kID, vID)
	if err != nil {
		return "", 0, err
	}
	kCT, _ := e.cType(kID)
	vCT, _ := e.cType(vID)
	eq := e.sameValueZeroExpr(kID, "es[i].key", "k")
	var b strings.Builder
	switch short {
	case "map_set":
		key := fmt.Sprintf("map_set_%d_%d", kID, vID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static void %s(TynelMap* m, %s k, %s v) {\n  if (!m) tynel_data_error();\n  %s* es = (%s*)m->entries;\n", fnName, kCT, vCT, entryT, entryT)
			fmt.Fprintf(&b, "  for (int32_t i = 0; i < m->capacity; i++) { if (es[i].alive && %s) { es[i].val = v; return; } }\n", eq)
			b.WriteString("  int32_t used = 0; for (int32_t i = 0; i < m->capacity; i++) { if (es[i].alive) used = i + 1; }\n")
			fmt.Fprintf(&b, "  if (used >= m->capacity) { int32_t nc = m->capacity > 0 ? m->capacity * 2 : 8; %s* ne = (%s*)tynel_arena_alloc(&tynel_global_arena, (size_t)nc * sizeof(%s)); int32_t dst = 0; for (int32_t i = 0; i < m->capacity; i++) { if (es[i].alive) ne[dst++] = es[i]; } m->entries = ne; m->capacity = nc; es = ne; used = dst; }\n", entryT, entryT, entryT)
			b.WriteString("  es[used].key = k; es[used].val = v; es[used].alive = 1; m->size++;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s, %s)", fnName, args[0], args[1], args[2]), nir.TypeVoid, nil

	case "map_get":
		key := fmt.Sprintf("map_get_%d_%d_%d", ex.Type, kID, vID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			setVal := ""
			if vID != nir.TypeNull && vID != nir.TypeUndefined {
				setVal = fmt.Sprintf("u->v.m_%d = es[i].val; ", vID)
			}
			fmt.Fprintf(&b, "static TynelUnion_%d* %s(TynelMap* m, %s k) {\n  if (!m) tynel_data_error();\n  TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n  %s* es = (%s*)m->entries;\n", ex.Type, fnName, kCT, ex.Type, ex.Type, ex.Type, ex.Type, entryT, entryT)
			fmt.Fprintf(&b, "  for (int32_t i = 0; i < m->capacity; i++) { if (es[i].alive && %s) { u->tag = %d; %sreturn u; } }\n  u->tag = %d;\n  return u;\n}", eq, vID, setVal, nir.TypeUndefined)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), ex.Type, nil

	case "map_has":
		key := fmt.Sprintf("map_has_%d_%d", kID, vID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static uint8_t %s(TynelMap* m, %s k) {\n  if (!m) tynel_data_error();\n  %s* es = (%s*)m->entries;\n  for (int32_t i = 0; i < m->capacity; i++) { if (es[i].alive && %s) return 1; }\n  return 0;\n}", fnName, kCT, entryT, entryT, eq)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), nir.TypeBool, nil

	case "map_delete":
		key := fmt.Sprintf("map_del_%d_%d", kID, vID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static uint8_t %s(TynelMap* m, %s k) {\n  if (!m) tynel_data_error();\n  %s* es = (%s*)m->entries;\n  for (int32_t i = 0; i < m->capacity; i++) { if (es[i].alive && %s) { memset(&es[i], 0, sizeof(%s)); m->size--; return 1; } }\n  return 0;\n}", fnName, kCT, entryT, entryT, eq, entryT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), nir.TypeBool, nil

	case "map_clear":
		key := fmt.Sprintf("map_clear_%d_%d", kID, vID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static void %s(TynelMap* m) {\n  if (!m) tynel_data_error();\n  if (m->capacity > 0 && m->entries) memset(m->entries, 0, (size_t)m->capacity * sizeof(%s));\n  m->size = 0;\n}", fnName, entryT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), nir.TypeVoid, nil

	case "map_keys":
		key := fmt.Sprintf("map_keys_%d_%d_%d", ex.Type, kID, vID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(TynelMap* m) {\n  if (!m) tynel_data_error();\n  TynelSlice out = { NULL, m->size, m->size };\n", fnName)
			fmt.Fprintf(&b, "  if (m->size > 0) { out.data = tynel_alloc((size_t)m->size * sizeof(%s), %d); %s* es = (%s*)m->entries; int32_t dst = 0; for (int32_t i = 0; i < m->capacity; i++) { if (es[i].alive) ((%s*)out.data)[dst++] = es[i].key; } }\n  return out;\n}", kCT, ex.Type, entryT, entryT, kCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), ex.Type, nil

	case "map_values":
		key := fmt.Sprintf("map_vals_%d_%d_%d", ex.Type, kID, vID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(TynelMap* m) {\n  if (!m) tynel_data_error();\n  TynelSlice out = { NULL, m->size, m->size };\n", fnName)
			fmt.Fprintf(&b, "  if (m->size > 0) { out.data = tynel_alloc((size_t)m->size * sizeof(%s), %d); %s* es = (%s*)m->entries; int32_t dst = 0; for (int32_t i = 0; i < m->capacity; i++) { if (es[i].alive) ((%s*)out.data)[dst++] = es[i].val; } }\n  return out;\n}", vCT, ex.Type, entryT, entryT, vCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), ex.Type, nil
	}
	return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-map-native", "未处理的 map 原生绑定 %q", short)
}

func (e *emitter) emitSetNative(short string, ex *nir.Expr, args []string) (string, int, error) {
	tID := ex.TypeArgs[0]
	entryT, err := e.ensureSetEntryStruct(tID)
	if err != nil {
		return "", 0, err
	}
	tCT, _ := e.cType(tID)
	eq := e.sameValueZeroExpr(tID, "es[i].val", "v")
	var b strings.Builder
	switch short {
	case "set_add":
		key := fmt.Sprintf("set_add_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static uint8_t %s(TynelSet* s, %s v) {\n  if (!s) tynel_data_error();\n  %s* es = (%s*)s->entries;\n", fnName, tCT, entryT, entryT)
			fmt.Fprintf(&b, "  for (int32_t i = 0; i < s->capacity; i++) { if (es[i].alive && %s) return 0; }\n", eq)
			b.WriteString("  int32_t used = 0; for (int32_t i = 0; i < s->capacity; i++) { if (es[i].alive) used = i + 1; }\n")
			fmt.Fprintf(&b, "  if (used >= s->capacity) { int32_t nc = s->capacity > 0 ? s->capacity * 2 : 8; %s* ne = (%s*)tynel_arena_alloc(&tynel_global_arena, (size_t)nc * sizeof(%s)); int32_t dst = 0; for (int32_t i = 0; i < s->capacity; i++) { if (es[i].alive) ne[dst++] = es[i]; } s->entries = ne; s->capacity = nc; es = ne; used = dst; }\n", entryT, entryT, entryT)
			b.WriteString("  es[used].val = v; es[used].alive = 1; s->size++; return 1;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), nir.TypeBool, nil

	case "set_has":
		key := fmt.Sprintf("set_has_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static uint8_t %s(TynelSet* s, %s v) {\n  if (!s) tynel_data_error();\n  %s* es = (%s*)s->entries;\n  for (int32_t i = 0; i < s->capacity; i++) { if (es[i].alive && %s) return 1; }\n  return 0;\n}", fnName, tCT, entryT, entryT, eq)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), nir.TypeBool, nil

	case "set_delete":
		key := fmt.Sprintf("set_del_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static uint8_t %s(TynelSet* s, %s v) {\n  if (!s) tynel_data_error();\n  %s* es = (%s*)s->entries;\n  for (int32_t i = 0; i < s->capacity; i++) { if (es[i].alive && %s) { memset(&es[i], 0, sizeof(%s)); s->size--; return 1; } }\n  return 0;\n}", fnName, tCT, entryT, entryT, eq, entryT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), nir.TypeBool, nil

	case "set_clear":
		key := fmt.Sprintf("set_clear_%d", tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static void %s(TynelSet* s) {\n  if (!s) tynel_data_error();\n  if (s->capacity > 0 && s->entries) memset(s->entries, 0, (size_t)s->capacity * sizeof(%s));\n  s->size = 0;\n}", fnName, entryT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), nir.TypeVoid, nil

	case "set_values":
		key := fmt.Sprintf("set_vals_%d_%d", ex.Type, tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(TynelSet* s) {\n  if (!s) tynel_data_error();\n  TynelSlice out = { NULL, s->size, s->size };\n", fnName)
			fmt.Fprintf(&b, "  if (s->size > 0) { out.data = tynel_alloc((size_t)s->size * sizeof(%s), %d); %s* es = (%s*)s->entries; int32_t dst = 0; for (int32_t i = 0; i < s->capacity; i++) { if (es[i].alive) ((%s*)out.data)[dst++] = es[i].val; } }\n  return out;\n}", tCT, ex.Type, entryT, entryT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), ex.Type, nil
	}
	return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-set-native", "未处理的 set 原生绑定 %q", short)
}

func (e *emitter) emitArrayNative(short string, ex *nir.Expr, args []string, argTypes []int) (string, int, error) {
	var b strings.Builder
	if short == "array_range" {
		key := fmt.Sprintf("arr_range_%d", ex.Type)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(double start, double end) {\n", fnName)
			b.WriteString("  if (!isfinite(start) || !isfinite(end) || trunc(start) != start || trunc(end) != end) tynel_data_error();\n")
			b.WriteString("  if (end <= start) return (TynelSlice){ NULL, 0, 0 };\n")
			b.WriteString("  double diff = end - start; if (diff > 16777216.0) tynel_data_error();\n")
			fmt.Fprintf(&b, "  int32_t n = (int32_t)diff; TynelSlice out = { NULL, n, n };\n  out.data = tynel_alloc((size_t)n * sizeof(double), %d);\n  for (int32_t i = 0; i < n; i++) ((double*)out.data)[i] = start + (double)i;\n  return out;\n}", ex.Type)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), ex.Type, nil
	}

	tID := ex.TypeArgs[0]
	tCT, err := e.cType(tID)
	if err != nil {
		return "", 0, err
	}
	switch short {
	case "array_filled":
		key := fmt.Sprintf("arr_filled_%d_%d", ex.Type, tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(double count, %s val) {\n", fnName, tCT)
			b.WriteString("  if (!isfinite(count) || trunc(count) != count || count < 0.0 || count > 16777216.0) tynel_data_error();\n")
			fmt.Fprintf(&b, "  int32_t n = (int32_t)count; TynelSlice out = { NULL, n, n };\n  if (n > 0) { out.data = tynel_alloc((size_t)n * sizeof(%s), %d); for (int32_t i = 0; i < n; i++) ((%s*)out.data)[i] = val; }\n  return out;\n}", tCT, ex.Type, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), ex.Type, nil

	case "array_append":
		key := fmt.Sprintf("arr_app_%d_%d", ex.Type, tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(TynelSlice arr, %s val) {\n  int32_t n = arr.length + 1; TynelSlice out = { NULL, n, n };\n", fnName, tCT)
			fmt.Fprintf(&b, "  out.data = tynel_alloc((size_t)n * sizeof(%s), %d); if (arr.length > 0) memcpy(out.data, arr.data, (size_t)arr.length * sizeof(%s)); ((%s*)out.data)[arr.length] = val;\n  return out;\n}", tCT, ex.Type, tCT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), ex.Type, nil

	case "array_concat":
		key := fmt.Sprintf("arr_cat_%d_%d", ex.Type, tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(TynelSlice a, TynelSlice b) {\n  int32_t n = a.length + b.length; TynelSlice out = { NULL, n, n };\n", fnName)
			fmt.Fprintf(&b, "  if (n > 0) { out.data = tynel_alloc((size_t)n * sizeof(%s), %d); if (a.length > 0) memcpy(out.data, a.data, (size_t)a.length * sizeof(%s)); if (b.length > 0) memcpy((%s*)out.data + a.length, b.data, (size_t)b.length * sizeof(%s)); }\n  return out;\n}", tCT, ex.Type, tCT, tCT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), ex.Type, nil

	case "array_slice":
		key := fmt.Sprintf("arr_slice_%d_%d", ex.Type, tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(TynelSlice arr, double start, double end) {\n  int32_t a = tynel_slice_idx(start, arr.length); int32_t b = tynel_slice_idx(end, arr.length);\n  if (b <= a) return (TynelSlice){ NULL, 0, 0 };\n", fnName)
			fmt.Fprintf(&b, "  int32_t n = b - a; TynelSlice out = { NULL, n, n }; out.data = tynel_alloc((size_t)n * sizeof(%s), %d); memcpy(out.data, (%s*)arr.data + a, (size_t)n * sizeof(%s));\n  return out;\n}", tCT, ex.Type, tCT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s, %s)", fnName, args[0], args[1], args[2]), ex.Type, nil

	case "array_slice_from":
		key := fmt.Sprintf("arr_slice_from_%d_%d", ex.Type, tID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(TynelSlice arr, double start) {\n  int32_t a = tynel_slice_idx(start, arr.length);\n  if (arr.length <= a) return (TynelSlice){ NULL, 0, 0 };\n", fnName)
			fmt.Fprintf(&b, "  int32_t n = arr.length - a; TynelSlice out = { NULL, n, n }; out.data = tynel_alloc((size_t)n * sizeof(%s), %d); memcpy(out.data, (%s*)arr.data + a, (size_t)n * sizeof(%s));\n  return out;\n}", tCT, ex.Type, tCT, tCT)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), ex.Type, nil

	case "array_sort":
		cmpTypeID := argTypes[1]
		key := fmt.Sprintf("arr_sort_%d_%d_%d", ex.Type, tID, cmpTypeID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(TynelSlice arr, TynelClosure cmp) {\n  TynelSlice out = { NULL, arr.length, arr.length };\n  if (arr.length <= 0) return out;\n", fnName)
			fmt.Fprintf(&b, "  out.data = tynel_alloc((size_t)arr.length * sizeof(%s), %d); memcpy(out.data, arr.data, (size_t)arr.length * sizeof(%s)); %s* d = (%s*)out.data;\n", tCT, ex.Type, tCT, tCT, tCT)
			fmt.Fprintf(&b, "  for (int32_t i = 1; i < out.length; i++) { %s key = d[i]; int32_t j = i - 1; while (j >= 0 && tynel_invoke_%d(cmp, key, d[j]) < 0.0) { d[j + 1] = d[j]; j--; } d[j + 1] = key; }\n  return out;\n}", tCT, cmpTypeID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), ex.Type, nil
	}
	return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-array-native", "未处理的 array 原生绑定 %q", short)
}
