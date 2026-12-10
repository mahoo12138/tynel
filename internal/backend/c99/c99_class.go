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
		parentExpr, _, err := e.emitExprInto(&b, indent, st.Parent)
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
		val, valType, err := e.emitExprInto(&b, indent, &st.Items[i])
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
		sv, _, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		staticsExpr = fmt.Sprintf("(void*)(%s)", sv)
	} else if td.Statics != 0 {
		staticsExpr = fmt.Sprintf("tynel_alloc(sizeof(TynelObj_%d), %d)", td.Statics, td.Statics)
	}

	e.locals[st.Name] = st.Type
	initExpr := fmt.Sprintf("((TynelConstructor){ %s, %s, %s })", metaVar, ctorExpr, staticsExpr)
	b.WriteString(e.emitLocalDecl(st.Name, st.Type, "TynelConstructor", initExpr, indent))

	if st.StaticInit != "" {
		initArgs := make([]string, 0, 1+len(capVars))
		initArgs = append(initArgs, e.localLValue(st.Name))
		initArgs = append(initArgs, capVars...)
		fmt.Fprintf(&b, "%sfn_%s(%s);\n", indent, mangle(st.StaticInit), strings.Join(initArgs, ", "))
	}
	return b.String(), nil
}

func (e *emitter) emitConstructExpr(ex *nir.Expr) (string, int, error) {
	callee, calleeType, err := e.materializeExpr(ex.Callee)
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
			a, _, err := e.materializeExpr(&ex.Args[i])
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
	left, leftType, err := e.materializeExpr(ex.Left)
	if err != nil {
		return "", 0, err
	}
	right, _, err := e.materializeExpr(ex.Right)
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
		a, at, err := e.materializeExpr(&ex.Args[i])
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

func isC99Phase4ObjectNative(id string) bool {
	switch id {
	case "tynel.text.parse_int_radix",
		"tynel.text.parse_number",
		"tynel.text.utf16_offset_to_utf8",
		"tynel.text.utf8_offset_to_utf16",
		"tynel.bytes.bytes_from_hex",
		"tynel.bytes.bytes_to_utf8",
		"tynel.path.parse",
		"tynel.path.format",
		"tynel.encoding.base64_decode",
		"tynel.encoding.base64_url_decode",
		"tynel.encoding.hex_decode",
		"tynel.encoding.utf8_decode",
		"tynel.encoding.url_decode_component",
		"tynel.encoding.url_decode_query",
		"tynel.encoding.query_parse",
		"tynel.encoding.query_stringify",
		"tynel.time.format_utc_iso",
		"tynel.time.parse_utc_iso",
		"tynel.time.from_utc_date_time",
		"tynel.time.to_utc_date_time",
		"tynel.io.read_stdin_all",
		"tynel.io.read_stdin_line",
		"tynel.io.read_stdin_bytes",
		"tynel.process.get_env",
		"tynel.process.cwd",
		"tynel.process.exec",
		"tynel.fs.append_text_file",
		"tynel.fs.copy_file",
		"tynel.fs.cwd",
		"tynel.fs.exists",
		"tynel.fs.make_temp_dir",
		"tynel.fs.mkdir",
		"tynel.fs.mkdir_all",
		"tynel.fs.read_bytes_file",
		"tynel.fs.read_dir",
		"tynel.fs.read_text_file",
		"tynel.fs.realpath",
		"tynel.fs.remove",
		"tynel.fs.remove_all",
		"tynel.fs.rename",
		"tynel.fs.stat",
		"tynel.fs.symlink_target",
		"tynel.fs.write_bytes_file",
		"tynel.fs.write_text_file",
		"tynel.json.null",
		"tynel.json.bool",
		"tynel.json.number",
		"tynel.json.string",
		"tynel.json.array",
		"tynel.json.object",
		"tynel.json.parse",
		"tynel.json.stringify",
		"tynel.json.stringify_pretty",
		"tynel.regex.compile",
		"tynel.regex.compile_with_flags",
		"tynel.regex.pattern",
		"tynel.regex.test",
		"tynel.regex.find",
		"tynel.regex.find_all",
		"tynel.regex.replace",
		"tynel.regex.replace_all",
		"tynel.regex.split":
		return true
	default:
		return false
	}
}

func (e *emitter) findFieldType(objTypeID int, fieldName string) (int, error) {
	td, ok := e.types[objTypeID]
	if !ok || td.Kind != nir.TypeKindObject {
		return 0, diagnostic.New(diagnostic.Internal, "c99.bad-obj-type", "类型 %d 不是 object", objTypeID)
	}
	for _, p := range td.Properties {
		if p.Name == fieldName {
			return p.Type, nil
		}
	}
	return 0, diagnostic.New(diagnostic.Internal, "c99.missing-field", "类型 %d 缺少字段 %q", objTypeID, fieldName)
}

type c99JsonMembers struct {
	unionID int
	nullID  int
	boolID  int
	numID   int
	strID   int
	arrID   int
	objID   int
	listID  int
	mapID   int
	entryT  string
}

func (e *emitter) resolveJsonMembers(jsonUnionID int) (*c99JsonMembers, error) {
	td, ok := e.types[jsonUnionID]
	if !ok || td.Kind != nir.TypeKindUnion {
		return nil, diagnostic.New(diagnostic.Internal, "c99.bad-json-union", "JsonValue 类型 %d 不是 union", jsonUnionID)
	}
	jm := &c99JsonMembers{unionID: jsonUnionID}
	for _, mid := range td.Members {
		mtd, ok := e.types[mid]
		if !ok || mtd.Kind != nir.TypeKindObject {
			continue
		}
		if len(mtd.Properties) == 1 && mtd.Properties[0].Name == "kind" {
			jm.nullID = mid
			continue
		}
		for _, p := range mtd.Properties {
			switch p.Name {
			case "value":
				switch p.Type {
				case nir.TypeBool:
					jm.boolID = mid
				case nir.TypeNumber:
					jm.numID = mid
				case nir.TypeString:
					jm.strID = mid
				}
			case "items":
				jm.arrID = mid
				jm.listID = p.Type
			case "entries":
				jm.objID = mid
				jm.mapID = p.Type
			}
		}
	}
	if jm.nullID == 0 || jm.boolID == 0 || jm.numID == 0 || jm.strID == 0 || jm.arrID == 0 || jm.objID == 0 {
		return nil, diagnostic.New(diagnostic.Internal, "c99.bad-json-members", "JsonValue 联合 %d 成员不完整", jsonUnionID)
	}
	entryT, err := e.ensureMapEntryStruct(nir.TypeString, jsonUnionID)
	if err != nil {
		return nil, err
	}
	jm.entryT = entryT
	return jm, nil
}

func (e *emitter) ensureJsonBridge(jsonUnionID int) (*c99JsonMembers, error) {
	jm, err := e.resolveJsonMembers(jsonUnionID)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("json_bridge_%d", jsonUnionID)
	if _, ok := e.collHelpers[key]; ok {
		return jm, nil
	}
	e.collHelpers[key] = "1"

	uT := fmt.Sprintf("TynelUnion_%d*", jsonUnionID)
	var b strings.Builder
	fmt.Fprintf(&b, "static %s tynel_json_to_nir_%d(const TynelJsonNode* node);\n", uT, jsonUnionID)
	fmt.Fprintf(&b, "static TynelJsonNode* tynel_json_from_nir_%d(%s u);\n", jsonUnionID, uT)

	fmt.Fprintf(&b, "static %s tynel_json_to_nir_%d(const TynelJsonNode* node) {\n", uT, jsonUnionID)
	fmt.Fprintf(&b, "  %s u = (%s)tynel_alloc(sizeof(TynelUnion_%d), %d);\n", uT, uT, jsonUnionID, jsonUnionID)
	b.WriteString("  int32_t kind = node ? node->kind : 0;\n")
	b.WriteString("  switch (kind) {\n")
	fmt.Fprintf(&b, "    case 1: {\n      TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n      o->f_kind = tynel_ascii_to_string(\"boolean\"); o->f_value = node->bool_val;\n      u->tag = %d; u->v.m_%d = o; return u;\n    }\n",
		jm.boolID, jm.boolID, jm.boolID, jm.boolID, jm.boolID, jm.boolID)
	fmt.Fprintf(&b, "    case 2: {\n      TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n      o->f_kind = tynel_ascii_to_string(\"number\"); o->f_value = node->num_val;\n      u->tag = %d; u->v.m_%d = o; return u;\n    }\n",
		jm.numID, jm.numID, jm.numID, jm.numID, jm.numID, jm.numID)
	fmt.Fprintf(&b, "    case 3: {\n      TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n      o->f_kind = tynel_ascii_to_string(\"string\"); o->f_value = node->str_val;\n      u->tag = %d; u->v.m_%d = o; return u;\n    }\n",
		jm.strID, jm.strID, jm.strID, jm.strID, jm.strID, jm.strID)
	fmt.Fprintf(&b, "    case 4: {\n      TynelList* l = (TynelList*)tynel_alloc(sizeof(TynelList), %d);\n", jm.listID)
	fmt.Fprintf(&b, "      if (node->item_count > 0) {\n        l->data = tynel_arena_alloc(&tynel_global_arena, (size_t)node->item_count * sizeof(%s));\n        l->length = node->item_count; l->capacity = node->item_count;\n        for (int32_t i = 0; i < node->item_count; i++) ((%s*)l->data)[i] = tynel_json_to_nir_%d(node->items[i]);\n      }\n",
		uT, uT, jsonUnionID)
	fmt.Fprintf(&b, "      TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n      o->f_kind = tynel_ascii_to_string(\"array\"); o->f_items = l;\n      u->tag = %d; u->v.m_%d = o; return u;\n    }\n",
		jm.arrID, jm.arrID, jm.arrID, jm.arrID, jm.arrID, jm.arrID)
	fmt.Fprintf(&b, "    case 5: {\n      TynelMap* m = (TynelMap*)tynel_alloc(sizeof(TynelMap), %d);\n", jm.mapID)
	fmt.Fprintf(&b, "      if (node->entry_count > 0) {\n        %s* es = (%s*)tynel_arena_alloc(&tynel_global_arena, (size_t)node->entry_count * sizeof(%s));\n",
		jm.entryT, jm.entryT, jm.entryT)
	fmt.Fprintf(&b, "        for (int32_t i = 0; i < node->entry_count; i++) { es[i].key = node->keys[i]; es[i].val = tynel_json_to_nir_%d(node->vals[i]); es[i].alive = 1; }\n        m->entries = es; m->size = node->entry_count; m->capacity = node->entry_count;\n      }\n",
		jsonUnionID)
	fmt.Fprintf(&b, "      TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n      o->f_kind = tynel_ascii_to_string(\"object\"); o->f_entries = m;\n      u->tag = %d; u->v.m_%d = o; return u;\n    }\n",
		jm.objID, jm.objID, jm.objID, jm.objID, jm.objID, jm.objID)
	fmt.Fprintf(&b, "    default: {\n      TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n      o->f_kind = tynel_ascii_to_string(\"null\");\n      u->tag = %d; u->v.m_%d = o; return u;\n    }\n  }\n}\n",
		jm.nullID, jm.nullID, jm.nullID, jm.nullID, jm.nullID, jm.nullID)

	fmt.Fprintf(&b, "static TynelJsonNode* tynel_json_from_nir_%d(%s u) {\n", jsonUnionID, uT)
	b.WriteString("  if (!u) return tynel_json_node_new(0);\n")
	fmt.Fprintf(&b, "  if (u->tag == %d && u->v.m_%d) { TynelJsonNode* n = tynel_json_node_new(1); n->bool_val = u->v.m_%d->f_value; return n; }\n",
		jm.boolID, jm.boolID, jm.boolID)
	fmt.Fprintf(&b, "  if (u->tag == %d && u->v.m_%d) { TynelJsonNode* n = tynel_json_node_new(2); n->num_val = u->v.m_%d->f_value; return n; }\n",
		jm.numID, jm.numID, jm.numID)
	fmt.Fprintf(&b, "  if (u->tag == %d && u->v.m_%d) { TynelJsonNode* n = tynel_json_node_new(3); n->str_val = u->v.m_%d->f_value; return n; }\n",
		jm.strID, jm.strID, jm.strID)
	fmt.Fprintf(&b, "  if (u->tag == %d && u->v.m_%d) {\n    TynelJsonNode* n = tynel_json_node_new(4);\n    TynelList* l = u->v.m_%d->f_items;\n    if (l && l->length > 0) {\n      n->items = (TynelJsonNode**)tynel_arena_alloc(&tynel_global_arena, (size_t)l->length * sizeof(TynelJsonNode*));\n      n->item_count = l->length;\n      for (int32_t i = 0; i < l->length; i++) n->items[i] = tynel_json_from_nir_%d(((%s*)l->data)[i]);\n    }\n    return n;\n  }\n",
		jm.arrID, jm.arrID, jm.arrID, jsonUnionID, uT)
	fmt.Fprintf(&b, "  if (u->tag == %d && u->v.m_%d) {\n    TynelJsonNode* n = tynel_json_node_new(5);\n    TynelMap* m = u->v.m_%d->f_entries;\n    if (m && m->size > 0) {\n      %s* es = (%s*)m->entries;\n      n->keys = (TynelString*)tynel_arena_alloc(&tynel_global_arena, (size_t)m->size * sizeof(TynelString));\n      n->vals = (TynelJsonNode**)tynel_arena_alloc(&tynel_global_arena, (size_t)m->size * sizeof(TynelJsonNode*));\n      int32_t dst = 0;\n      for (int32_t i = 0; i < m->capacity; i++) {\n        if (es[i].alive) { n->keys[dst] = es[i].key; n->vals[dst] = tynel_json_from_nir_%d(es[i].val); dst++; }\n      }\n      n->entry_count = dst;\n    }\n    return n;\n  }\n",
		jm.objID, jm.objID, jm.objID, jm.entryT, jm.entryT, jsonUnionID)
	b.WriteString("  return tynel_json_node_new(0);\n}")
	e.cloDecls = append(e.cloDecls, b.String())
	return jm, nil
}

func (e *emitter) emitPhase4ObjectNativeExpr(ex *nir.Expr) (string, int, error) {
	e.usedNatives = true
	args := make([]string, len(ex.Args))
	argTypes := make([]int, len(ex.Args))
	for i := range ex.Args {
		a, at, err := e.materializeExpr(&ex.Args[i])
		if err != nil {
			return "", 0, err
		}
		args[i] = a
		argTypes[i] = at
	}

	var b strings.Builder
	resID := ex.Type

	switch ex.Function {
	case "tynel.text.parse_int_radix":
		key := fmt.Sprintf("p4_parse_int_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString s, double radix) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_text_parse_int_radix_raw(s, radix, &r->f_value, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), resID, nil

	case "tynel.text.parse_number":
		key := fmt.Sprintf("p4_parse_num_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString s) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_text_parse_number_raw(s, &r->f_value, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.text.utf16_offset_to_utf8":
		key := fmt.Sprintf("p4_u16_to_u8_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString s, double off) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_text_utf16_offset_to_utf8_raw(s, off, &r->f_value, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), resID, nil

	case "tynel.text.utf8_offset_to_utf16":
		key := fmt.Sprintf("p4_u8_to_u16_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString s, double off) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_text_utf8_offset_to_utf16_raw(s, off, &r->f_value, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), resID, nil

	case "tynel.bytes.bytes_from_hex":
		key := fmt.Sprintf("p4_bytes_from_hex_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString s) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_bytes_from_hex_raw(s, &r->f_value, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.bytes.bytes_to_utf8":
		key := fmt.Sprintf("p4_bytes_to_utf8_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelBytes* b) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_bytes_to_utf8_raw(b, &r->f_value, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.path.parse":
		key := fmt.Sprintf("p4_path_parse_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString p) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  tynel_path_parse_raw(p, &r->f_root, &r->f_dir, &r->f_base, &r->f_ext, &r->f_name);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.path.format":
		parsedID := argTypes[0]
		key := fmt.Sprintf("p4_path_format_%d", parsedID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelString %s(TynelObj_%d* p) {\n  if (!p) tynel_data_error();\n  return tynel_path_format_raw(p->f_root, p->f_dir, p->f_base, p->f_ext, p->f_name);\n}",
				fnName, parsedID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), nir.TypeString, nil

	case "tynel.encoding.base64_decode", "tynel.encoding.base64_url_decode", "tynel.encoding.hex_decode",
		"tynel.encoding.utf8_decode", "tynel.encoding.url_decode_component", "tynel.encoding.url_decode_query":
		short := strings.TrimPrefix(ex.Function, "tynel.encoding.")
		rawFn := "tynel_encoding_" + short + "_raw"
		inCT := "TynelString"
		if short == "utf8_decode" {
			inCT = "TynelBytes*"
		}
		key := fmt.Sprintf("p4_enc_%s_%d", short, resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(%s in) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = %s(in, &r->f_value, &r->f_error);\n  return r;\n}",
				resID, fnName, inCT, resID, resID, resID, resID, rawFn)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.encoding.query_parse":
		arrID, err := e.findFieldType(resID, "value")
		if err != nil {
			return "", 0, err
		}
		entryID := e.types[arrID].Element
		key := fmt.Sprintf("p4_query_parse_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString raw) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n",
				resID, fnName, resID, resID, resID, resID)
			b.WriteString("  TynelSlice ks = { NULL, 0, 0 }, vs = { NULL, 0, 0 };\n")
			b.WriteString("  r->f_ok = tynel_encoding_query_parse_raw(raw, &ks, &vs, &r->f_error);\n")
			fmt.Fprintf(&b, "  if (r->f_ok && ks.length > 0) {\n    TynelObj_%d** out = (TynelObj_%d**)tynel_alloc((size_t)ks.length * sizeof(TynelObj_%d*), %d);\n",
				entryID, entryID, entryID, arrID)
			fmt.Fprintf(&b, "    for (int32_t i = 0; i < ks.length; i++) {\n      TynelObj_%d* e = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n",
				entryID, entryID, entryID, entryID)
			b.WriteString("      e->f_key = ((TynelString*)ks.data)[i]; e->f_value = ((TynelString*)vs.data)[i]; out[i] = e;\n    }\n    r->f_value = (TynelSlice){ out, ks.length, ks.length };\n  }\n  return r;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.encoding.query_stringify":
		arrID := argTypes[0]
		entryID := e.types[arrID].Element
		key := fmt.Sprintf("p4_query_stringify_%d", entryID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelString %s(TynelSlice s) {\n  if (s.length <= 0) return (TynelString){ NULL, 0 };\n", fnName)
			fmt.Fprintf(&b, "  TynelObj_%d** arr = (TynelObj_%d**)s.data;\n", entryID, entryID)
			b.WriteString("  TynelString* ks = (TynelString*)malloc((size_t)s.length * sizeof(TynelString));\n")
			b.WriteString("  TynelString* vs = (TynelString*)malloc((size_t)s.length * sizeof(TynelString));\n  if (!ks || !vs) tynel_data_error();\n")
			b.WriteString("  for (int32_t i = 0; i < s.length; i++) { ks[i] = arr[i]->f_key; vs[i] = arr[i]->f_value; }\n")
			b.WriteString("  TynelString out = tynel_encoding_query_stringify_raw(s.length, ks, vs);\n  free(ks); free(vs); return out;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), nir.TypeString, nil

	case "tynel.time.format_utc_iso":
		key := fmt.Sprintf("p4_time_fmt_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(double ms) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_time_format_utc_iso_raw(ms, &r->f_value, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.time.parse_utc_iso":
		key := fmt.Sprintf("p4_time_parse_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString s) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_time_parse_utc_iso_raw(s, &r->f_value, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.time.from_utc_date_time":
		dtID := argTypes[0]
		key := fmt.Sprintf("p4_time_from_utc_%d_%d", resID, dtID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelObj_%d* dt) {\n  if (!dt) tynel_data_error();\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n",
				resID, fnName, dtID, resID, resID, resID, resID)
			b.WriteString("  r->f_ok = tynel_time_from_utc_raw(dt->f_year, dt->f_month, dt->f_day, dt->f_hour, dt->f_minute, dt->f_second, dt->f_millisecond, &r->f_value, &r->f_error);\n  return r;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.time.to_utc_date_time":
		dtID, err := e.findFieldType(resID, "value")
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_time_to_utc_%d_%d", resID, dtID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(double unix_ms) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n",
				resID, fnName, resID, resID, resID, resID)
			fmt.Fprintf(&b, "  TynelObj_%d* dt = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_value = dt;\n",
				dtID, dtID, dtID, dtID)
			b.WriteString("  r->f_ok = tynel_time_to_utc_raw(unix_ms, &dt->f_year, &dt->f_month, &dt->f_day, &dt->f_hour, &dt->f_minute, &dt->f_second, &dt->f_millisecond, &dt->f_weekday, &r->f_error);\n  return r;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.io.read_stdin_all", "tynel.io.read_stdin_line", "tynel.io.read_stdin_bytes":
		short := strings.TrimPrefix(ex.Function, "tynel.io.")
		rawFn := "tynel_io_" + short + "_raw"
		key := fmt.Sprintf("p4_io_%s_%d", short, resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(void) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = %s(&r->f_value, &r->f_eof, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID, rawFn)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s()", fnName), resID, nil

	case "tynel.process.get_env":
		key := fmt.Sprintf("p4_proc_getenv_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelUnion_%d* %s(TynelString name) {\n  TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n",
				resID, fnName, resID, resID, resID, resID)
			fmt.Fprintf(&b, "  TynelString val = { NULL, 0 };\n  if (tynel_process_get_env_raw(name, &val)) { u->tag = %d; u->v.m_%d = val; } else { u->tag = %d; }\n  return u;\n}",
				nir.TypeString, nir.TypeString, nir.TypeUndefined)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.process.cwd":
		key := fmt.Sprintf("p4_proc_cwd_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(void) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_process_cwd_raw(&r->f_value, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s()", fnName), resID, nil

	case "tynel.process.exec":
		optsID := argTypes[0]
		key := fmt.Sprintf("p4_proc_exec_%d_%d", resID, optsID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelObj_%d* opts) {\n  if (!opts) tynel_data_error();\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n",
				resID, fnName, optsID, resID, resID, resID, resID)
			b.WriteString("  r->f_ok = tynel_process_exec_raw(opts->f_program, opts->f_args, opts->f_cwd, opts->f_env, opts->f_clearEnv, opts->f_stdin, opts->f_timeoutMs, &r->f_exitCode, &r->f_stdout, &r->f_stderr, &r->f_timedOut, &r->f_errorMessage);\n  return r;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.fs.cwd":
		key := fmt.Sprintf("p4_fs_cwd_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(void) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_fs_cwd_raw(&r->f_value, &r->f_code, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s()", fnName), resID, nil

	case "tynel.fs.read_text_file", "tynel.fs.read_bytes_file", "tynel.fs.exists",
		"tynel.fs.read_dir", "tynel.fs.realpath", "tynel.fs.symlink_target":
		short := strings.TrimPrefix(ex.Function, "tynel.fs.")
		rawFn := "tynel_fs_" + short + "_raw"
		key := fmt.Sprintf("p4_fs_%s_%d", short, resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString p) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = %s(p, &r->f_value, &r->f_code, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID, rawFn)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.fs.stat":
		statID, err := e.findFieldType(resID, "value")
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_fs_stat_%d_%d", resID, statID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString p) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  TynelObj_%d* st = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_value = st;\n  r->f_ok = tynel_fs_stat_raw(p, &st->f_isFile, &st->f_isDir, &st->f_size, &r->f_code, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID, statID, statID, statID, statID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.fs.make_temp_dir":
		key := fmt.Sprintf("p4_fs_mkdtemp_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString dir, TynelString prefix) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = tynel_fs_make_temp_dir_raw(dir, prefix, &r->f_value, &r->f_code, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), resID, nil

	case "tynel.fs.mkdir", "tynel.fs.mkdir_all", "tynel.fs.remove", "tynel.fs.remove_all":
		short := strings.TrimPrefix(ex.Function, "tynel.fs.")
		rawFn := "tynel_fs_" + short + "_raw"
		key := fmt.Sprintf("p4_fs_%s_%d", short, resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString p) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = %s(p, &r->f_code, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID, rawFn)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.fs.write_text_file", "tynel.fs.append_text_file", "tynel.fs.write_bytes_file",
		"tynel.fs.rename", "tynel.fs.copy_file":
		short := strings.TrimPrefix(ex.Function, "tynel.fs.")
		rawFn := "tynel_fs_" + short + "_raw"
		arg2CT := "TynelString"
		if short == "write_bytes_file" {
			arg2CT = "TynelBytes*"
		}
		key := fmt.Sprintf("p4_fs_%s_%d", short, resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString a, %s b) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  r->f_ok = %s(a, b, &r->f_code, &r->f_error);\n  return r;\n}",
				resID, fnName, arg2CT, resID, resID, resID, resID, rawFn)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), resID, nil

	case "tynel.json.null":
		jm, err := e.ensureJsonBridge(resID)
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_json_null_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelUnion_%d* %s(void) {\n  TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n  TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  o->f_kind = tynel_ascii_to_string(\"null\");\n  u->tag = %d; u->v.m_%d = o; return u;\n}",
				resID, fnName, resID, resID, resID, resID, jm.nullID, jm.nullID, jm.nullID, jm.nullID, jm.nullID, jm.nullID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s()", fnName), resID, nil

	case "tynel.json.bool":
		jm, err := e.ensureJsonBridge(resID)
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_json_bool_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelUnion_%d* %s(uint8_t v) {\n  TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n  TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  o->f_kind = tynel_ascii_to_string(\"boolean\"); o->f_value = v;\n  u->tag = %d; u->v.m_%d = o; return u;\n}",
				resID, fnName, resID, resID, resID, resID, jm.boolID, jm.boolID, jm.boolID, jm.boolID, jm.boolID, jm.boolID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.json.number":
		jm, err := e.ensureJsonBridge(resID)
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_json_num_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelUnion_%d* %s(double v) {\n  TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n  TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  o->f_kind = tynel_ascii_to_string(\"number\"); o->f_value = v;\n  u->tag = %d; u->v.m_%d = o; return u;\n}",
				resID, fnName, resID, resID, resID, resID, jm.numID, jm.numID, jm.numID, jm.numID, jm.numID, jm.numID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.json.string":
		jm, err := e.ensureJsonBridge(resID)
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_json_str_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelUnion_%d* %s(TynelString v) {\n  TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n  TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  o->f_kind = tynel_ascii_to_string(\"string\"); o->f_value = v;\n  u->tag = %d; u->v.m_%d = o; return u;\n}",
				resID, fnName, resID, resID, resID, resID, jm.strID, jm.strID, jm.strID, jm.strID, jm.strID, jm.strID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.json.array":
		jm, err := e.ensureJsonBridge(resID)
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_json_arr_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelUnion_%d* %s(TynelList* items) {\n  if (!items) tynel_data_error();\n  TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n  TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  o->f_kind = tynel_ascii_to_string(\"array\"); o->f_items = items;\n  u->tag = %d; u->v.m_%d = o; return u;\n}",
				resID, fnName, resID, resID, resID, resID, jm.arrID, jm.arrID, jm.arrID, jm.arrID, jm.arrID, jm.arrID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.json.object":
		jm, err := e.ensureJsonBridge(resID)
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_json_obj_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelUnion_%d* %s(TynelMap* entries) {\n  if (!entries) tynel_data_error();\n  TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n  TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  o->f_kind = tynel_ascii_to_string(\"object\"); o->f_entries = entries;\n  u->tag = %d; u->v.m_%d = o; return u;\n}",
				resID, fnName, resID, resID, resID, resID, jm.objID, jm.objID, jm.objID, jm.objID, jm.objID, jm.objID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.json.parse":
		jsonUnionID, err := e.findFieldType(resID, "value")
		if err != nil {
			return "", 0, err
		}
		if _, err := e.ensureJsonBridge(jsonUnionID); err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_json_parse_%d_%d", resID, jsonUnionID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString input) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  TynelJsonNode* node = NULL;\n",
				resID, fnName, resID, resID, resID, resID)
			b.WriteString("  r->f_ok = tynel_json_parse_raw(input, &node, &r->f_errorMessage, &r->f_offset, &r->f_line, &r->f_column);\n")
			fmt.Fprintf(&b, "  r->f_value = tynel_json_to_nir_%d(node);\n  return r;\n}", jsonUnionID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.json.stringify":
		jsonUnionID := argTypes[0]
		if _, err := e.ensureJsonBridge(jsonUnionID); err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_json_stringify_%d_%d", resID, jsonUnionID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelUnion_%d* val) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n",
				resID, fnName, jsonUnionID, resID, resID, resID, resID)
			fmt.Fprintf(&b, "  TynelJsonNode* node = tynel_json_from_nir_%d(val);\n  r->f_ok = tynel_json_stringify_raw(node, 0.0, &r->f_value, &r->f_errorMessage);\n  return r;\n}",
				jsonUnionID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.json.stringify_pretty":
		jsonUnionID := argTypes[0]
		if _, err := e.ensureJsonBridge(jsonUnionID); err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_json_stringify_pretty_%d_%d", resID, jsonUnionID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelUnion_%d* val, double indent) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n",
				resID, fnName, jsonUnionID, resID, resID, resID, resID)
			fmt.Fprintf(&b, "  TynelJsonNode* node = tynel_json_from_nir_%d(val);\n  r->f_ok = tynel_json_stringify_raw(node, indent, &r->f_value, &r->f_errorMessage);\n  return r;\n}",
				jsonUnionID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), resID, nil

	case "tynel.regex.compile":
		reID, err := e.findFieldType(resID, "value")
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_regex_compile_%d_%d", resID, reID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString pat) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  TynelObj_%d* re = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  re->f__zregexBrand = tynel_ascii_to_string(\"regex\");\n  r->f_value = re;\n  r->f_ok = tynel_regex_compile_raw(pat, &re->f__zpattern, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID, reID, reID, reID, reID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.regex.compile_with_flags":
		reID, err := e.findFieldType(resID, "value")
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("p4_regex_compile_flags_%d_%d", resID, reID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelString pat, TynelString flags) {\n  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  TynelObj_%d* re = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  re->f__zregexBrand = tynel_ascii_to_string(\"regex\");\n  r->f_value = re;\n  r->f_ok = tynel_regex_compile_with_flags_raw(pat, flags, &re->f__zpattern, &r->f_error);\n  return r;\n}",
				resID, fnName, resID, resID, resID, resID, reID, reID, reID, reID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), resID, nil

	case "tynel.regex.pattern":
		return fmt.Sprintf("((%s) ? (%s)->f__zpattern : ((TynelString){ NULL, 0 }))", args[0], args[0]), nir.TypeString, nil

	case "tynel.regex.test":
		return fmt.Sprintf("tynel_regex_test_pat(((%s) ? (%s)->f__zpattern : ((TynelString){ NULL, 0 })), %s)", args[0], args[0], args[1]), nir.TypeBool, nil

	case "tynel.regex.find":
		reID := argTypes[0]
		key := fmt.Sprintf("p4_regex_find_%d_%d", resID, reID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelObj_%d* re, TynelString input) {\n  TynelObj_%d* m = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n  TynelString pat = re ? re->f__zpattern : ((TynelString){ NULL, 0 });\n  m->f_matched = tynel_regex_find_pat(pat, input, &m->f_text, &m->f_start, &m->f_end, &m->f_groups);\n  return m;\n}",
				resID, fnName, reID, resID, resID, resID, resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), resID, nil

	case "tynel.regex.find_all":
		reID := argTypes[0]
		matchID := e.types[resID].Element
		key := fmt.Sprintf("p4_regex_find_all_%d_%d_%d", resID, reID, matchID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelSlice %s(TynelObj_%d* re, TynelString input, double limit) {\n  TynelString pat = re ? re->f__zpattern : ((TynelString){ NULL, 0 });\n  TynelReMatchRaw* raw = NULL;\n  int32_t cnt = tynel_regex_find_all_pat(pat, input, limit, &raw);\n  if (cnt <= 0) return (TynelSlice){ NULL, 0, 0 };\n",
				fnName, reID)
			fmt.Fprintf(&b, "  TynelObj_%d** out = (TynelObj_%d**)tynel_alloc((size_t)cnt * sizeof(TynelObj_%d*), %d);\n",
				matchID, matchID, matchID, resID)
			fmt.Fprintf(&b, "  for (int32_t i = 0; i < cnt; i++) {\n    TynelObj_%d* m = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n    m->f_matched = 1; m->f_text = raw[i].text; m->f_start = raw[i].start; m->f_end = raw[i].end; m->f_groups = raw[i].groups;\n    out[i] = m;\n  }\n  free(raw);\n  return (TynelSlice){ out, cnt, cnt };\n}",
				matchID, matchID, matchID, matchID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s, %s)", fnName, args[0], args[1], args[2]), resID, nil

	case "tynel.regex.replace":
		return fmt.Sprintf("tynel_regex_replace_pat(((%s) ? (%s)->f__zpattern : ((TynelString){ NULL, 0 })), %s, %s, 0)", args[0], args[0], args[1], args[2]), nir.TypeString, nil

	case "tynel.regex.replace_all":
		return fmt.Sprintf("tynel_regex_replace_pat(((%s) ? (%s)->f__zpattern : ((TynelString){ NULL, 0 })), %s, %s, 1)", args[0], args[0], args[1], args[2]), nir.TypeString, nil

	case "tynel.regex.split":
		return fmt.Sprintf("tynel_regex_split_pat(((%s) ? (%s)->f__zpattern : ((TynelString){ NULL, 0 })), %s, %s)", args[0], args[0], args[1], args[2]), resID, nil
	}
	return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-p4-native", "未处理的 Phase4 原生绑定 %q", ex.Function)
}
