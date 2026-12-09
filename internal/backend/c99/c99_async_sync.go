package c99

import (
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func isC99AsyncSyncNative(id string) bool {
	if strings.HasPrefix(id, "tynel.sync.") {
		return true
	}
	if strings.HasPrefix(id, "tynel.async.") && id != "tynel.async.runtime_gc" {
		return true
	}
	return false
}

func (e *emitter) emitSimpleHandleNew(key string, resID int, brandField, brandVal, rawCall string, params string, args string) string {
	fnName, ok := e.collHelpers[key]
	if !ok {
		fnName = "tynel_" + key
		var b strings.Builder
		fmt.Fprintf(&b, "static TynelObj_%d* %s(%s) {\n", resID, fnName, params)
		fmt.Fprintf(&b, "  TynelObj_%d* o = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", resID, resID, resID, resID)
		fmt.Fprintf(&b, "  o->f_%s = tynel_ascii_to_string(%q);\n", mangle(brandField), brandVal)
		fmt.Fprintf(&b, "  o->f__zid = %s;\n", rawCall)
		b.WriteString("  return o;\n}")
		e.collHelpers[key] = fnName
		e.cloDecls = append(e.cloDecls, b.String())
	}
	return fmt.Sprintf("%s(%s)", fnName, args)
}

func (e *emitter) ensureVoidCallbackTrampoline(cbTypeID int) string {
	key := fmt.Sprintf("sel_void_cb_%d", cbTypeID)
	fnName, ok := e.collHelpers[key]
	if !ok {
		fnName = "tynel_" + key
		decl := fmt.Sprintf("static void %s(TynelClosure cb) {\n  tynel_invoke_%d(cb);\n}", fnName, cbTypeID)
		e.collHelpers[key] = fnName
		e.cloDecls = append(e.cloDecls, decl)
	}
	return fnName
}

func (e *emitter) ensureChanRecvBuilder(recvObjID, elemTypeID int) (string, error) {
	key := fmt.Sprintf("chan_recv_build_%d_%d", recvObjID, elemTypeID)
	if fnName, ok := e.collHelpers[key]; ok {
		return fnName, nil
	}
	optUnionID, err := e.findFieldType(recvObjID, "value")
	if err != nil {
		return "", err
	}
	fnName := "tynel_" + key
	var b strings.Builder
	fmt.Fprintf(&b, "static TynelObj_%d* %s(uint8_t ok, uint8_t closed, void* boxed_val) {\n", recvObjID, fnName)
	fmt.Fprintf(&b, "  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", recvObjID, recvObjID, recvObjID, recvObjID)
	b.WriteString("  r->f_ok = ok;\n  r->f_closed = closed;\n")
	fmt.Fprintf(&b, "  TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n", optUnionID, optUnionID, optUnionID, optUnionID)
	if elemTypeID != nir.TypeVoid && elemTypeID != nir.TypeNull && elemTypeID != nir.TypeUndefined {
		elemCT, err := e.cType(elemTypeID)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "  if (ok && boxed_val) {\n    u->tag = %d;\n    u->v.m_%d = *(%s*)boxed_val;\n  } else {\n    u->tag = %d;\n  }\n",
			elemTypeID, elemTypeID, elemCT, nir.TypeUndefined)
	} else {
		fmt.Fprintf(&b, "  (void)boxed_val;\n  u->tag = ok ? %d : %d;\n", elemTypeID, nir.TypeUndefined)
	}
	b.WriteString("  r->f_value = u;\n  return r;\n}")
	e.collHelpers[key] = fnName
	e.cloDecls = append(e.cloDecls, b.String())
	return fnName, nil
}

func (e *emitter) emitAsyncSyncNativeExpr(ex *nir.Expr) (string, int, error) {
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

	resID := ex.Type
	var b strings.Builder

	switch ex.Function {
	/* ======================== @tynel/async ======================== */
	case "tynel.async.sleep":
		return fmt.Sprintf("tynel_async_sleep(%s)", args[0]), resID, nil

	case "tynel.async.sleep_cancellable":
		return fmt.Sprintf("tynel_async_sleep_cancellable(%s, ((%s) ? (%s)->f__zsignal : NULL))", args[0], args[1], args[1]), resID, nil

	case "tynel.async.yield_now":
		return "tynel_async_yield_now()", resID, nil

	case "tynel.async.with_timeout":
		return fmt.Sprintf("tynel_async_with_timeout(%d, %s, %s)", resID, args[0], args[1]), resID, nil

	case "tynel.async.cancel_source_new":
		sigTypeID, err := e.findFieldType(resID, "_signal")
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("async_csrc_new_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(void) {\n", resID, fnName)
			fmt.Fprintf(&b, "  TynelObj_%d* s = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", resID, resID, resID, resID)
			b.WriteString("  s->f__zcancelSourceBrand = tynel_ascii_to_string(\"cancel-source\");\n")
			fmt.Fprintf(&b, "  s->f__zsignal = tynel_promise_new_pending(%d);\n  return s;\n}", sigTypeID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s()", fnName), resID, nil

	case "tynel.async.cancel_source_token":
		srcID := argTypes[0]
		key := fmt.Sprintf("async_csrc_tok_%d_%d", resID, srcID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelObj_%d* src) {\n", resID, fnName, srcID)
			fmt.Fprintf(&b, "  TynelObj_%d* t = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", resID, resID, resID, resID)
			b.WriteString("  t->f__zcancelTokenBrand = tynel_ascii_to_string(\"cancel-token\");\n")
			b.WriteString("  t->f__zsignal = src ? src->f__zsignal : NULL;\n  return t;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.async.cancel_source_cancel":
		return fmt.Sprintf("tynel_async_cancel_sig(((%s) ? (%s)->f__zsignal : NULL), %s)", args[0], args[0], args[1]), nir.TypeVoid, nil

	case "tynel.async.cancel_token_is_cancelled":
		return fmt.Sprintf("tynel_async_sig_is_cancelled(((%s) ? (%s)->f__zsignal : NULL))", args[0], args[0]), nir.TypeBool, nil

	case "tynel.async.cancel_token_reason":
		tokID := argTypes[0]
		key := fmt.Sprintf("async_ctok_reason_%d_%d", resID, tokID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelUnion_%d* %s(TynelObj_%d* tok) {\n", resID, fnName, tokID)
			fmt.Fprintf(&b, "  TynelUnion_%d* u = (TynelUnion_%d*)tynel_alloc(sizeof(TynelUnion_%d), %d);\n", resID, resID, resID, resID)
			b.WriteString("  TynelString r = { NULL, 0 };\n")
			fmt.Fprintf(&b, "  if (tok && tynel_async_sig_reason(tok->f__zsignal, &r)) { u->tag = %d; u->v.m_%d = r; } else { u->tag = %d; }\n  return u;\n}",
				nir.TypeString, nir.TypeString, nir.TypeUndefined)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.async.cancel_token_throw_if_cancelled":
		return fmt.Sprintf("tynel_async_sig_throw_if_cancelled(((%s) ? (%s)->f__zsignal : NULL))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.async.deferred_new":
		promTypeID, err := e.findFieldType(resID, "_promise")
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("async_defer_new_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(void) {\n", resID, fnName)
			fmt.Fprintf(&b, "  TynelObj_%d* d = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", resID, resID, resID, resID)
			fmt.Fprintf(&b, "  d->f__zpromise = tynel_promise_new_pending(%d);\n  return d;\n}", promTypeID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s()", fnName), resID, nil

	case "tynel.async.deferred_promise":
		return fmt.Sprintf("((%s) ? (%s)->f__zpromise : NULL)", args[0], args[0]), resID, nil

	case "tynel.async.deferred_resolve":
		valTypeID := argTypes[1]
		if valTypeID == nir.TypeVoid {
			return fmt.Sprintf("tynel_promise_settle_resolve(((%s) ? (%s)->f__zpromise : NULL), NULL)", args[0], args[0]), nir.TypeVoid, nil
		}
		boxFn, err := e.ensurePromiseBoxHelper(valTypeID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_promise_settle_resolve(((%s) ? (%s)->f__zpromise : NULL), %s(%s))", args[0], args[0], boxFn, args[1]), nir.TypeVoid, nil

	case "tynel.async.deferred_reject":
		return fmt.Sprintf("tynel_promise_settle_reject(((%s) ? (%s)->f__zpromise : NULL), %s)", args[0], args[0], args[1]), nir.TypeVoid, nil

	case "tynel.async.task_spawn", "tynel.async.task_spawn_with_token":
		withParent := (ex.Function == "tynel.async.task_spawn_with_token")
		fnArgIdx := 0
		if withParent {
			fnArgIdx = 1
		}
		fnTypeID := argTypes[fnArgIdx]
		fnTD := e.types[fnTypeID]
		tokObjID := fnTD.Params[0]
		promTypeID, err := e.findFieldType(resID, "_promise")
		if err != nil {
			return "", 0, err
		}
		sigTypeID, err := e.findFieldType(resID, "_signal")
		if err != nil {
			return "", 0, err
		}
		parentParam := ""
		parentArg := ""
		key := fmt.Sprintf("async_task_spawn_%d_%d_%d", resID, fnTypeID, tokObjID)
		if withParent {
			parentID := argTypes[0]
			key = fmt.Sprintf("async_task_spawn_wt_%d_%d_%d_%d", resID, parentID, fnTypeID, tokObjID)
			parentParam = fmt.Sprintf("TynelObj_%d* parent, ", parentID)
			parentArg = args[0] + ", "
		}
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			wArgsT := fmt.Sprintf("TynelTaskArgs_%s", key)
			wFn := fmt.Sprintf("tynel_task_w_%s", key)
			fmt.Fprintf(&b, "typedef struct %s { TynelClosure fn; TynelObj_%d* tok; TynelPromise* out; } %s;\n", wArgsT, tokObjID, wArgsT)
			fmt.Fprintf(&b, "static void* %s(void* raw) {\n", wFn)
			fmt.Fprintf(&b, "  %s* a = (%s*)raw;\n  TynelClosure fn = a->fn; TynelObj_%d* tok = a->tok; TynelPromise* out = a->out; free(a);\n", wArgsT, wArgsT, tokObjID)
			b.WriteString("  TynelTryFrame tf;\n  tf.prev = tynel_try_top; tf.caught = NULL; tf.gc_root_top = tynel_gc_root_top; tynel_try_top = &tf;\n")
			b.WriteString("  if (TYNEL_SETJMP(tf.env) == 0) {\n")
			fmt.Fprintf(&b, "    TynelPromise* p = tynel_invoke_%d(fn, tok);\n", fnTypeID)
			b.WriteString("    if (p) {\n      tynel_promise_wait_settled(p);\n")
			b.WriteString("      if (tynel_try_top == &tf) tynel_try_top = tf.prev;\n")
			b.WriteString("      if (p->state == 2) tynel_promise_settle_reject(out, p->err);\n")
			b.WriteString("      else tynel_promise_settle_resolve(out, p->value);\n      return NULL;\n    }\n")
			b.WriteString("    if (tynel_try_top == &tf) tynel_try_top = tf.prev;\n    tynel_promise_settle_resolve(out, NULL);\n")
			b.WriteString("  } else {\n    if (tynel_try_top == &tf) tynel_try_top = tf.prev;\n    tynel_promise_settle_reject(out, tf.caught);\n  }\n  return NULL;\n}\n")
			fmt.Fprintf(&b, "static TynelObj_%d* %s(%sTynelClosure fn) {\n", resID, fnName, parentParam)
			fmt.Fprintf(&b, "  TynelObj_%d* t = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", resID, resID, resID, resID)
			b.WriteString("  t->f__ztaskBrand = tynel_ascii_to_string(\"task\");\n")
			fmt.Fprintf(&b, "  t->f__zsignal = tynel_promise_new_pending(%d);\n", sigTypeID)
			fmt.Fprintf(&b, "  t->f__zpromise = tynel_promise_new_pending(%d);\n", promTypeID)
			if withParent {
				b.WriteString("  if (parent && parent->f__zsignal) tynel_async_link_parent_signal(parent->f__zsignal, t->f__zsignal);\n")
			}
			fmt.Fprintf(&b, "  TynelObj_%d* tok = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", tokObjID, tokObjID, tokObjID, tokObjID)
			b.WriteString("  tok->f__zcancelTokenBrand = tynel_ascii_to_string(\"cancel-token\");\n")
			b.WriteString("  tok->f__zsignal = t->f__zsignal;\n")
			fmt.Fprintf(&b, "  %s* a = (%s*)malloc(sizeof(%s)); if (!a) tynel_data_error();\n", wArgsT, wArgsT, wArgsT)
			b.WriteString("  a->fn = fn; a->tok = tok; a->out = t->f__zpromise;\n")
			fmt.Fprintf(&b, "  tynel_spawn_worker(%s, a);\n  return t;\n}", wFn)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s%s)", fnName, parentArg, args[fnArgIdx]), resID, nil

	case "tynel.async.task_await":
		return fmt.Sprintf("((%s) ? (%s)->f__zpromise : NULL)", args[0], args[0]), resID, nil

	case "tynel.async.task_cancel":
		return fmt.Sprintf("tynel_async_cancel_sig(((%s) ? (%s)->f__zsignal : NULL), %s)", args[0], args[0], args[1]), nir.TypeVoid, nil

	case "tynel.async.task_is_done":
		return fmt.Sprintf("((uint8_t)((%s) && (%s)->f__zpromise && tynel_promise_state_load((%s)->f__zpromise) != 0))", args[0], args[0], args[0]), nir.TypeBool, nil

	case "tynel.async.task_is_cancelled":
		return fmt.Sprintf("tynel_async_sig_is_cancelled(((%s) ? (%s)->f__zsignal : NULL))", args[0], args[0]), nir.TypeBool, nil

	case "tynel.async.map_concurrent":
		inArrID := argTypes[0]
		fnTypeID := argTypes[2]
		outArrID := e.types[resID].Element
		tID := e.types[inArrID].Element
		rID := e.types[outArrID].Element
		tCT, err := e.cType(tID)
		if err != nil {
			return "", 0, err
		}
		rCT, err := e.cType(rID)
		if err != nil {
			return "", 0, err
		}
		sliceBoxFn, err := e.ensurePromiseBoxHelper(outArrID)
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("async_map_conc_%d_%d_%d", resID, inArrID, fnTypeID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			stT := fmt.Sprintf("TynelMapConcSt_%s", key)
			wFn := fmt.Sprintf("tynel_map_conc_w_%s", key)
			fmt.Fprintf(&b, "typedef struct %s {\n#ifndef _WIN32\n  pthread_mutex_t mu;\n#endif\n  %s* in_data;\n  %s* out_data;\n  int32_t count;\n  int32_t next_idx;\n  int32_t rem_workers;\n  TynelClosure fn;\n  TynelPromise* out_prom;\n  TynelError* first_err;\n} %s;\n", stT, tCT, rCT, stT)
			fmt.Fprintf(&b, "static void* %s(void* raw) {\n  %s* st = (%s*)raw;\n", wFn, stT, stT)
			b.WriteString("  while (1) {\n#ifndef _WIN32\n    pthread_mutex_lock(&st->mu);\n#endif\n")
			b.WriteString("    if (st->first_err || st->next_idx >= st->count) {\n#ifndef _WIN32\n      pthread_mutex_unlock(&st->mu);\n#endif\n      break;\n    }\n")
			b.WriteString("    int32_t idx = st->next_idx++;\n#ifndef _WIN32\n    pthread_mutex_unlock(&st->mu);\n#endif\n")
			b.WriteString("    TynelError* err = NULL;\n    TynelTryFrame tf;\n    tf.prev = tynel_try_top; tf.caught = NULL; tf.gc_root_top = tynel_gc_root_top; tynel_try_top = &tf;\n")
			b.WriteString("    if (TYNEL_SETJMP(tf.env) == 0) {\n")
			fmt.Fprintf(&b, "      TynelPromise* p = tynel_invoke_%d(st->fn, st->in_data[idx]);\n", fnTypeID)
			b.WriteString("      if (!p) { err = tynel_make_std_error(\"nil promise in mapConcurrent\"); }\n")
			b.WriteString("      else {\n        tynel_promise_wait_settled(p);\n")
			b.WriteString("        if (p->state == 2) { err = p->err ? p->err : tynel_make_std_error(\"mapConcurrent rejected\"); }\n")
			if rID != nir.TypeVoid {
				fmt.Fprintf(&b, "        else if (p->value) { st->out_data[idx] = *(%s*)p->value; }\n", rCT)
			}
			b.WriteString("      }\n      if (tynel_try_top == &tf) tynel_try_top = tf.prev;\n")
			b.WriteString("    } else {\n      if (tynel_try_top == &tf) tynel_try_top = tf.prev;\n      err = tf.caught ? tf.caught : tynel_make_std_error(\"mapConcurrent threw\");\n    }\n")
			b.WriteString("    if (err) {\n#ifndef _WIN32\n      pthread_mutex_lock(&st->mu);\n#endif\n      if (!st->first_err) st->first_err = err;\n#ifndef _WIN32\n      pthread_mutex_unlock(&st->mu);\n#endif\n      break;\n    }\n  }\n")
			b.WriteString("#ifndef _WIN32\n  pthread_mutex_lock(&st->mu);\n#endif\n  st->rem_workers--;\n  int is_last = (st->rem_workers == 0);\n#ifndef _WIN32\n  pthread_mutex_unlock(&st->mu);\n#endif\n")
			b.WriteString("  if (is_last) {\n    if (st->first_err) {\n      tynel_promise_settle_reject(st->out_prom, st->first_err);\n    } else {\n")
			fmt.Fprintf(&b, "      TynelSlice res = { st->out_data, st->count, st->count };\n      tynel_promise_settle_resolve(st->out_prom, %s(res));\n    }\n", sliceBoxFn)
			b.WriteString("#ifndef _WIN32\n    pthread_mutex_destroy(&st->mu);\n#endif\n    free(st);\n  }\n  return NULL;\n}\n")

			fmt.Fprintf(&b, "static TynelPromise* %s(TynelSlice items, double limit_d, TynelClosure fn) {\n", fnName)
			b.WriteString("  int64_t lim = 0;\n  if (!tynel_check_safe_int(limit_d, &lim) || lim < 1) {\n")
			fmt.Fprintf(&b, "    return tynel_promise_rejected(%d, tynel_make_range_error(\"mapConcurrent limit must be a positive integer\"));\n  }\n", resID)
			b.WriteString("  if (items.length <= 0) {\n")
			fmt.Fprintf(&b, "    TynelSlice empty = { NULL, 0, 0 };\n    return tynel_promise_resolved(%d, %s(empty));\n  }\n", resID, sliceBoxFn)
			fmt.Fprintf(&b, "  TynelPromise* out = tynel_promise_new_pending(%d);\n", resID)
			fmt.Fprintf(&b, "  %s* st = (%s*)calloc(1, sizeof(%s)); if (!st) tynel_data_error();\n", stT, stT, stT)
			b.WriteString("#ifndef _WIN32\n  pthread_mutex_init(&st->mu, NULL);\n#endif\n")
			fmt.Fprintf(&b, "  st->in_data = (%s*)items.data;\n  st->count = items.length;\n", tCT)
			fmt.Fprintf(&b, "  st->out_data = (%s*)tynel_alloc((size_t)items.length * sizeof(%s), %d);\n", rCT, rCT, outArrID)
			b.WriteString("  st->fn = fn;\n  st->out_prom = out;\n")
			b.WriteString("  int32_t nw = (lim < (int64_t)items.length) ? (int32_t)lim : items.length;\n")
			b.WriteString("  st->rem_workers = nw;\n")
			fmt.Fprintf(&b, "  for (int32_t i = 0; i < nw; i++) tynel_spawn_worker(%s, st);\n  return out;\n}", wFn)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s, %s)", fnName, args[0], args[1], args[2]), resID, nil

	case "tynel.async.task_group_new":
		key := fmt.Sprintf("async_tg_new_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(double limit) {\n", resID, fnName)
			fmt.Fprintf(&b, "  TynelObj_%d* g = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", resID, resID, resID, resID)
			b.WriteString("  g->f__zgroupBrand = tynel_ascii_to_string(\"task-group\");\n")
			b.WriteString("  g->f__zid = tynel_tg_new_raw(limit, NULL, &g->f__zsignal);\n  return g;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.async.task_group_with_token":
		tokID := argTypes[1]
		key := fmt.Sprintf("async_tg_wt_%d_%d", resID, tokID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(double limit, TynelObj_%d* parent) {\n", resID, fnName, tokID)
			fmt.Fprintf(&b, "  TynelObj_%d* g = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", resID, resID, resID, resID)
			b.WriteString("  g->f__zgroupBrand = tynel_ascii_to_string(\"task-group\");\n")
			b.WriteString("  g->f__zid = tynel_tg_new_raw(limit, parent ? parent->f__zsignal : NULL, &g->f__zsignal);\n  return g;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s, %s)", fnName, args[0], args[1]), resID, nil

	case "tynel.async.task_group_token":
		tgID := argTypes[0]
		key := fmt.Sprintf("async_tg_tok_%d_%d", resID, tgID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(TynelObj_%d* g) {\n", resID, fnName, tgID)
			fmt.Fprintf(&b, "  TynelObj_%d* t = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", resID, resID, resID, resID)
			b.WriteString("  t->f__zcancelTokenBrand = tynel_ascii_to_string(\"cancel-token\");\n")
			b.WriteString("  t->f__zsignal = g ? g->f__zsignal : NULL;\n  return t;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil

	case "tynel.async.task_group_cancel":
		return fmt.Sprintf("tynel_tg_cancel_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), nir.TypeVoid, nil

	case "tynel.async.task_group_spawn":
		fnTypeID := argTypes[1]
		tokObjID := e.types[fnTypeID].Params[0]
		key := fmt.Sprintf("async_tg_inv_%d_%d", fnTypeID, tokObjID)
		invFn, ok := e.collHelpers[key]
		if !ok {
			invFn = "tynel_" + key
			fmt.Fprintf(&b, "static TynelPromise* %s(TynelClosure fn, TynelPromise* sig) {\n", invFn)
			fmt.Fprintf(&b, "  TynelObj_%d* tok = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", tokObjID, tokObjID, tokObjID, tokObjID)
			b.WriteString("  tok->f__zcancelTokenBrand = tynel_ascii_to_string(\"cancel-token\");\n  tok->f__zsignal = sig;\n")
			fmt.Fprintf(&b, "  return tynel_invoke_%d(fn, tok);\n}", fnTypeID)
			e.collHelpers[key] = invFn
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("tynel_tg_spawn_raw(((%s) ? (%s)->f__zid : 0.0), %s, %s)", args[0], args[0], args[1], invFn), nir.TypeVoid, nil

	case "tynel.async.task_group_wait":
		return fmt.Sprintf("tynel_tg_wait_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), resID, nil

	case "tynel.async.timer_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("async_timer_new_%d", resID), resID, "_timerBrand", "timer", "tynel_timer_new_raw(ms)", "double ms", args[0]), resID, nil
	case "tynel.async.timer_wait":
		return fmt.Sprintf("tynel_timer_wait_raw(%d, ((%s) ? (%s)->f__zid : 0.0))", resID, args[0], args[0]), resID, nil
	case "tynel.async.timer_reset":
		return fmt.Sprintf("tynel_timer_reset_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), nir.TypeBool, nil
	case "tynel.async.timer_stop":
		return fmt.Sprintf("tynel_timer_stop_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeBool, nil
	case "tynel.async.timer_destroy":
		return fmt.Sprintf("tynel_timer_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.async.ticker_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("async_ticker_new_%d", resID), resID, "_tickerBrand", "ticker", "tynel_ticker_new_raw(ms)", "double ms", args[0]), resID, nil
	case "tynel.async.ticker_next":
		return fmt.Sprintf("tynel_ticker_next_raw(%d, ((%s) ? (%s)->f__zid : 0.0))", resID, args[0], args[0]), resID, nil
	case "tynel.async.ticker_stop":
		return fmt.Sprintf("tynel_ticker_stop_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil
	case "tynel.async.ticker_destroy":
		return fmt.Sprintf("tynel_ticker_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.async.runtime_stats":
		key := fmt.Sprintf("async_rstats_%d", resID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(void) {\n", resID, fnName)
			fmt.Fprintf(&b, "  TynelObj_%d* s = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", resID, resID, resID, resID)
			b.WriteString("  tynel_async_runtime_stats_raw(&s->f_activeTasks, &s->f_cpuCount, &s->f_gcCount, &s->f_heapAllocBytes, &s->f_heapObjects);\n  return s;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s()", fnName), resID, nil

	/* ======================== @tynel/sync ======================== */
	case "tynel.sync.atomic_int_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("sync_aint_new_%d", resID), resID, "_atomicIntBrand", "atomic-int", "tynel_sync_atomic_int_new_raw(v)", "double v", args[0]), resID, nil
	case "tynel.sync.atomic_int_load":
		return fmt.Sprintf("tynel_sync_atomic_int_load_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeNumber, nil
	case "tynel.sync.atomic_int_store":
		return fmt.Sprintf("tynel_sync_atomic_int_store_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), nir.TypeVoid, nil
	case "tynel.sync.atomic_int_add":
		return fmt.Sprintf("tynel_sync_atomic_int_add_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), nir.TypeNumber, nil
	case "tynel.sync.atomic_int_swap":
		return fmt.Sprintf("tynel_sync_atomic_int_swap_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), nir.TypeNumber, nil
	case "tynel.sync.atomic_int_cas":
		return fmt.Sprintf("tynel_sync_atomic_int_cas_raw(((%s) ? (%s)->f__zid : 0.0), %s, %s)", args[0], args[0], args[1], args[2]), nir.TypeBool, nil
	case "tynel.sync.atomic_int_destroy":
		return fmt.Sprintf("tynel_sync_atomic_int_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.sync.atomic_bool_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("sync_abool_new_%d", resID), resID, "_atomicBoolBrand", "atomic-bool", "tynel_sync_atomic_bool_new_raw(v)", "uint8_t v", args[0]), resID, nil
	case "tynel.sync.atomic_bool_load":
		return fmt.Sprintf("tynel_sync_atomic_bool_load_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeBool, nil
	case "tynel.sync.atomic_bool_store":
		return fmt.Sprintf("tynel_sync_atomic_bool_store_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), nir.TypeVoid, nil
	case "tynel.sync.atomic_bool_swap":
		return fmt.Sprintf("tynel_sync_atomic_bool_swap_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), nir.TypeBool, nil
	case "tynel.sync.atomic_bool_cas":
		return fmt.Sprintf("tynel_sync_atomic_bool_cas_raw(((%s) ? (%s)->f__zid : 0.0), %s, %s)", args[0], args[0], args[1], args[2]), nir.TypeBool, nil
	case "tynel.sync.atomic_bool_destroy":
		return fmt.Sprintf("tynel_sync_atomic_bool_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.sync.mutex_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("sync_mutex_new_%d", resID), resID, "_mutexBrand", "mutex", "tynel_sync_mutex_new_raw()", "void", ""), resID, nil
	case "tynel.sync.mutex_lock":
		return fmt.Sprintf("tynel_sync_mutex_lock_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), resID, nil
	case "tynel.sync.mutex_try_lock":
		return fmt.Sprintf("tynel_sync_mutex_try_lock_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeBool, nil
	case "tynel.sync.mutex_unlock":
		return fmt.Sprintf("tynel_sync_mutex_unlock_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil
	case "tynel.sync.mutex_destroy":
		return fmt.Sprintf("tynel_sync_mutex_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.sync.rw_mutex_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("sync_rwmutex_new_%d", resID), resID, "_rwMutexBrand", "rw-mutex", "tynel_sync_rwmutex_new_raw()", "void", ""), resID, nil
	case "tynel.sync.rw_mutex_r_lock":
		return fmt.Sprintf("tynel_sync_rwmutex_rlock_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), resID, nil
	case "tynel.sync.rw_mutex_try_r_lock":
		return fmt.Sprintf("tynel_sync_rwmutex_try_rlock_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeBool, nil
	case "tynel.sync.rw_mutex_r_unlock":
		return fmt.Sprintf("tynel_sync_rwmutex_runlock_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil
	case "tynel.sync.rw_mutex_lock":
		return fmt.Sprintf("tynel_sync_rwmutex_lock_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), resID, nil
	case "tynel.sync.rw_mutex_try_lock":
		return fmt.Sprintf("tynel_sync_rwmutex_try_lock_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeBool, nil
	case "tynel.sync.rw_mutex_unlock":
		return fmt.Sprintf("tynel_sync_rwmutex_unlock_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil
	case "tynel.sync.rw_mutex_destroy":
		return fmt.Sprintf("tynel_sync_rwmutex_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.sync.wait_group_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("sync_wg_new_%d", resID), resID, "_waitGroupBrand", "wait-group", "tynel_sync_wg_new_raw()", "void", ""), resID, nil
	case "tynel.sync.wait_group_add":
		return fmt.Sprintf("tynel_sync_wg_add_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), nir.TypeVoid, nil
	case "tynel.sync.wait_group_done":
		return fmt.Sprintf("tynel_sync_wg_done_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil
	case "tynel.sync.wait_group_wait":
		return fmt.Sprintf("tynel_sync_wg_wait_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), resID, nil
	case "tynel.sync.wait_group_destroy":
		return fmt.Sprintf("tynel_sync_wg_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.sync.once_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("sync_once_new_%d", resID), resID, "_onceBrand", "once", "tynel_sync_once_new_raw()", "void", ""), resID, nil
	case "tynel.sync.once_do":
		tramp := e.ensureVoidCallbackTrampoline(argTypes[1])
		return fmt.Sprintf("tynel_sync_once_do_raw(((%s) ? (%s)->f__zid : 0.0), %s, %s)", args[0], args[0], args[1], tramp), nir.TypeVoid, nil
	case "tynel.sync.once_is_done":
		return fmt.Sprintf("tynel_sync_once_is_done_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeBool, nil
	case "tynel.sync.once_destroy":
		return fmt.Sprintf("tynel_sync_once_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.sync.semaphore_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("sync_sem_new_%d", resID), resID, "_semaphoreBrand", "semaphore", "tynel_sync_sem_new_raw(p)", "double p", args[0]), resID, nil
	case "tynel.sync.semaphore_acquire":
		return fmt.Sprintf("tynel_sync_sem_acquire_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), resID, nil
	case "tynel.sync.semaphore_try_acquire":
		return fmt.Sprintf("tynel_sync_sem_try_acquire_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), nir.TypeBool, nil
	case "tynel.sync.semaphore_release":
		return fmt.Sprintf("tynel_sync_sem_release_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], args[1]), nir.TypeVoid, nil
	case "tynel.sync.semaphore_available":
		return fmt.Sprintf("tynel_sync_sem_available_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeNumber, nil
	case "tynel.sync.semaphore_destroy":
		return fmt.Sprintf("tynel_sync_sem_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.sync.cond_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("sync_cond_new_%d", resID), resID, "_condBrand", "cond", "tynel_sync_cond_new_raw(mid)", "double mid", fmt.Sprintf("((%s) ? (%s)->f__zid : 0.0)", args[0], args[0])), resID, nil
	case "tynel.sync.cond_wait":
		return fmt.Sprintf("tynel_sync_cond_wait_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), resID, nil
	case "tynel.sync.cond_signal":
		return fmt.Sprintf("tynel_sync_cond_signal_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil
	case "tynel.sync.cond_broadcast":
		return fmt.Sprintf("tynel_sync_cond_broadcast_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil
	case "tynel.sync.cond_destroy":
		return fmt.Sprintf("tynel_sync_cond_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil

	case "tynel.sync.channel_new":
		return e.emitSimpleHandleNew(fmt.Sprintf("sync_chan_new_%d", resID), resID, "_channelBrand", "channel", "tynel_sync_chan_new_raw(cap)", "double cap", args[0]), resID, nil

	case "tynel.sync.channel_send":
		valTypeID := argTypes[1]
		valExpr := "NULL"
		if valTypeID != nir.TypeVoid {
			boxFn, err := e.ensurePromiseBoxHelper(valTypeID)
			if err != nil {
				return "", 0, err
			}
			valExpr = fmt.Sprintf("%s(%s)", boxFn, args[1])
		}
		return fmt.Sprintf("tynel_sync_chan_send_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], valExpr), resID, nil

	case "tynel.sync.channel_try_send":
		valTypeID := argTypes[1]
		valExpr := "NULL"
		if valTypeID != nir.TypeVoid {
			boxFn, err := e.ensurePromiseBoxHelper(valTypeID)
			if err != nil {
				return "", 0, err
			}
			valExpr = fmt.Sprintf("%s(%s)", boxFn, args[1])
		}
		return fmt.Sprintf("tynel_sync_chan_try_send_raw(((%s) ? (%s)->f__zid : 0.0), %s)", args[0], args[0], valExpr), nir.TypeBool, nil

	case "tynel.sync.channel_recv":
		recvObjID := e.types[resID].Element
		elemTypeID := ex.TypeArgs[0]
		buildFn, err := e.ensureChanRecvBuilder(recvObjID, elemTypeID)
		if err != nil {
			return "", 0, err
		}
		boxObjFn, err := e.ensurePromiseBoxHelper(recvObjID)
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("sync_chan_maker_%d_%d", recvObjID, elemTypeID)
		makerFn, ok := e.collHelpers[key]
		if !ok {
			makerFn = "tynel_" + key
			decl := fmt.Sprintf("static void* %s(uint8_t ok, uint8_t closed, void* boxed_val) {\n  return %s(%s(ok, closed, boxed_val));\n}",
				makerFn, boxObjFn, buildFn)
			e.collHelpers[key] = makerFn
			e.cloDecls = append(e.cloDecls, decl)
		}
		return fmt.Sprintf("tynel_sync_chan_recv_raw(%d, ((%s) ? (%s)->f__zid : 0.0), %s)", resID, args[0], args[0], makerFn), resID, nil

	case "tynel.sync.channel_try_recv":
		elemTypeID := ex.TypeArgs[0]
		buildFn, err := e.ensureChanRecvBuilder(resID, elemTypeID)
		if err != nil {
			return "", 0, err
		}
		key := fmt.Sprintf("sync_chan_try_recv_%d_%d", resID, elemTypeID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelObj_%d* %s(double id_d) {\n  void* val = NULL; uint8_t ok = 0, closed = 0;\n  (void)tynel_sync_chan_try_recv_raw(id_d, &val, &ok, &closed);\n  return %s(ok, closed, val);\n}",
				resID, fnName, buildFn)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(((%s) ? (%s)->f__zid : 0.0))", fnName, args[0], args[0]), resID, nil

	case "tynel.sync.channel_close":
		return fmt.Sprintf("tynel_sync_chan_close_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil
	case "tynel.sync.channel_destroy":
		return fmt.Sprintf("tynel_sync_chan_destroy_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeVoid, nil
	case "tynel.sync.channel_is_closed":
		return fmt.Sprintf("tynel_sync_chan_is_closed_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeBool, nil
	case "tynel.sync.channel_len":
		return fmt.Sprintf("tynel_sync_chan_len_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeNumber, nil
	case "tynel.sync.channel_cap":
		return fmt.Sprintf("tynel_sync_chan_cap_raw(((%s) ? (%s)->f__zid : 0.0))", args[0], args[0]), nir.TypeNumber, nil

	case "tynel.sync.select_recv":
		cbTypeID := argTypes[1]
		recvObjID := e.types[cbTypeID].Params[0]
		elemTypeID := ex.TypeArgs[0]
		buildFn, err := e.ensureChanRecvBuilder(recvObjID, elemTypeID)
		if err != nil {
			return "", 0, err
		}
		trampKey := fmt.Sprintf("sel_recv_cb_%d_%d", cbTypeID, elemTypeID)
		trampFn, ok := e.collHelpers[trampKey]
		if !ok {
			trampFn = "tynel_" + trampKey
			decl := fmt.Sprintf("static void %s(TynelClosure cb, uint8_t ok, uint8_t closed, void* boxed_val) {\n  tynel_invoke_%d(cb, %s(ok, closed, boxed_val));\n}",
				trampFn, cbTypeID, buildFn)
			e.collHelpers[trampKey] = trampFn
			e.cloDecls = append(e.cloDecls, decl)
		}
		return e.emitSimpleHandleNew(
			fmt.Sprintf("sync_sel_recv_%d_%d_%d", resID, cbTypeID, elemTypeID),
			resID, "_caseBrand", "select-case",
			fmt.Sprintf("tynel_sync_select_recv_raw(ch_id, cb, %s)", trampFn),
			"double ch_id, TynelClosure cb",
			fmt.Sprintf("((%s) ? (%s)->f__zid : 0.0), %s", args[0], args[0], args[1]),
		), resID, nil

	case "tynel.sync.select_send":
		valTypeID := argTypes[1]
		cbTypeID := argTypes[2]
		valExpr := "NULL"
		if valTypeID != nir.TypeVoid {
			boxFn, err := e.ensurePromiseBoxHelper(valTypeID)
			if err != nil {
				return "", 0, err
			}
			valExpr = fmt.Sprintf("%s(%s)", boxFn, args[1])
		}
		trampFn := e.ensureVoidCallbackTrampoline(cbTypeID)
		return e.emitSimpleHandleNew(
			fmt.Sprintf("sync_sel_send_%d_%d", resID, cbTypeID),
			resID, "_caseBrand", "select-case",
			fmt.Sprintf("tynel_sync_select_send_raw(ch_id, val, cb, %s)", trampFn),
			"double ch_id, void* val, TynelClosure cb",
			fmt.Sprintf("((%s) ? (%s)->f__zid : 0.0), %s, %s", args[0], args[0], valExpr, args[2]),
		), resID, nil

	case "tynel.sync.select_timeout":
		cbTypeID := argTypes[1]
		trampFn := e.ensureVoidCallbackTrampoline(cbTypeID)
		return e.emitSimpleHandleNew(
			fmt.Sprintf("sync_sel_to_%d_%d", resID, cbTypeID),
			resID, "_caseBrand", "select-case",
			fmt.Sprintf("tynel_sync_select_timeout_raw(ms, cb, %s)", trampFn),
			"double ms, TynelClosure cb",
			fmt.Sprintf("%s, %s", args[0], args[1]),
		), resID, nil

	case "tynel.sync.select_try":
		caseID := e.types[argTypes[0]].Element
		key := fmt.Sprintf("sync_sel_try_%d", caseID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static double %s(TynelSlice cases) {\n  if (cases.length <= 0) return -1.0;\n", fnName)
			fmt.Fprintf(&b, "  double* ids = (double*)malloc((size_t)cases.length * sizeof(double)); if (!ids) tynel_data_error();\n  TynelObj_%d** arr = (TynelObj_%d**)cases.data;\n", caseID, caseID)
			b.WriteString("  for (int32_t i = 0; i < cases.length; i++) ids[i] = arr[i] ? arr[i]->f__zid : 0.0;\n")
			b.WriteString("  int32_t hit = tynel_select_try_ids(ids, cases.length);\n  free(ids);\n  return (double)hit;\n}")
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), nir.TypeNumber, nil

	case "tynel.sync.select_wait":
		caseID := e.types[argTypes[0]].Element
		key := fmt.Sprintf("sync_sel_wait_%d_%d", resID, caseID)
		fnName, ok := e.collHelpers[key]
		if !ok {
			fnName = "tynel_" + key
			fmt.Fprintf(&b, "static TynelPromise* %s(TynelSlice cases) {\n  if (cases.length <= 0) return tynel_sync_select_wait_raw(%d, NULL, 0);\n", fnName, resID)
			fmt.Fprintf(&b, "  double* ids = (double*)malloc((size_t)cases.length * sizeof(double)); if (!ids) tynel_data_error();\n  TynelObj_%d** arr = (TynelObj_%d**)cases.data;\n", caseID, caseID)
			b.WriteString("  for (int32_t i = 0; i < cases.length; i++) ids[i] = arr[i] ? arr[i]->f__zid : 0.0;\n")
			fmt.Fprintf(&b, "  TynelPromise* p = tynel_sync_select_wait_raw(%d, ids, cases.length);\n  free(ids);\n  return p;\n}", resID)
			e.collHelpers[key] = fnName
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fnName, args[0]), resID, nil
	}

	return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-async-sync-native", "未处理的 async/sync 原生绑定 %q", ex.Function)
}

/* ================================================================== */
/* @tynel/net (14) C99 Codegen                                        */
/* ================================================================== */

func isC99NetNative(id string) bool {
	switch id {
	case "tynel.net.dns_lookup",
		"tynel.net.tcp_listen",
		"tynel.net.tcp_accept",
		"tynel.net.tcp_listener_close",
		"tynel.net.tcp_connect",
		"tynel.net.tls_connect",
		"tynel.net.tcp_read",
		"tynel.net.tcp_write",
		"tynel.net.tcp_close",
		"tynel.net.http_fetch",
		"tynel.net.http_get",
		"tynel.net.http_post",
		"tynel.net.http_serve",
		"tynel.net.http_server_close":
		return true
	default:
		return false
	}
}

func (e *emitter) ensureNetStatusMaker(statusObjID int) (string, error) {
	key := fmt.Sprintf("net_status_maker_%d", statusObjID)
	if fn, ok := e.collHelpers[key]; ok {
		return fn, nil
	}
	boxFn, err := e.ensurePromiseBoxHelper(statusObjID)
	if err != nil {
		return "", err
	}
	fn := "tynel_" + key
	var b strings.Builder
	fmt.Fprintf(&b, "static void* %s(uint8_t ok, TynelString err) {\n", fn)
	fmt.Fprintf(&b, "  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", statusObjID, statusObjID, statusObjID, statusObjID)
	b.WriteString("  r->f_ok = ok;\n  r->f_error = err;\n")
	fmt.Fprintf(&b, "  return %s(r);\n}", boxFn)
	e.collHelpers[key] = fn
	e.cloDecls = append(e.cloDecls, b.String())
	return fn, nil
}

func (e *emitter) ensureNetDnsMaker(netResObjID int) (string, error) {
	key := fmt.Sprintf("net_dns_maker_%d", netResObjID)
	if fn, ok := e.collHelpers[key]; ok {
		return fn, nil
	}
	boxFn, err := e.ensurePromiseBoxHelper(netResObjID)
	if err != nil {
		return "", err
	}
	fn := "tynel_" + key
	var b strings.Builder
	fmt.Fprintf(&b, "static void* %s(uint8_t ok, TynelSlice addrs, TynelString err) {\n", fn)
	fmt.Fprintf(&b, "  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", netResObjID, netResObjID, netResObjID, netResObjID)
	b.WriteString("  r->f_ok = ok;\n  r->f_value = addrs;\n  r->f_error = err;\n")
	fmt.Fprintf(&b, "  return %s(r);\n}", boxFn)
	e.collHelpers[key] = fn
	e.cloDecls = append(e.cloDecls, b.String())
	return fn, nil
}

func (e *emitter) ensureNetListenerMaker(netResObjID int) (string, error) {
	key := fmt.Sprintf("net_ln_maker_%d", netResObjID)
	if fn, ok := e.collHelpers[key]; ok {
		return fn, nil
	}
	lnObjID, err := e.findFieldType(netResObjID, "value")
	if err != nil {
		return "", err
	}
	boxFn, err := e.ensurePromiseBoxHelper(netResObjID)
	if err != nil {
		return "", err
	}
	fn := "tynel_" + key
	var b strings.Builder
	fmt.Fprintf(&b, "static void* %s(uint8_t ok, double id, TynelString addr, TynelString err) {\n", fn)
	fmt.Fprintf(&b, "  TynelObj_%d* ln = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", lnObjID, lnObjID, lnObjID, lnObjID)
	b.WriteString("  ln->f__ztcpListenerBrand = tynel_ascii_to_string(\"tcp-listener\");\n")
	b.WriteString("  ln->f__zid = id;\n  ln->f_addr = addr;\n")
	fmt.Fprintf(&b, "  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", netResObjID, netResObjID, netResObjID, netResObjID)
	b.WriteString("  r->f_ok = ok;\n  r->f_value = ln;\n  r->f_error = err;\n")
	fmt.Fprintf(&b, "  return %s(r);\n}", boxFn)
	e.collHelpers[key] = fn
	e.cloDecls = append(e.cloDecls, b.String())
	return fn, nil
}

func (e *emitter) ensureNetConnMaker(netResObjID int) (string, error) {
	key := fmt.Sprintf("net_conn_maker_%d", netResObjID)
	if fn, ok := e.collHelpers[key]; ok {
		return fn, nil
	}
	connObjID, err := e.findFieldType(netResObjID, "value")
	if err != nil {
		return "", err
	}
	boxFn, err := e.ensurePromiseBoxHelper(netResObjID)
	if err != nil {
		return "", err
	}
	fn := "tynel_" + key
	var b strings.Builder
	fmt.Fprintf(&b, "static void* %s(uint8_t ok, double id, TynelString local_addr, TynelString remote_addr, TynelString err) {\n", fn)
	fmt.Fprintf(&b, "  TynelObj_%d* c = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", connObjID, connObjID, connObjID, connObjID)
	b.WriteString("  c->f__ztcpConnBrand = tynel_ascii_to_string(\"tcp-conn\");\n")
	b.WriteString("  c->f__zid = id;\n  c->f_localAddr = local_addr;\n  c->f_remoteAddr = remote_addr;\n")
	fmt.Fprintf(&b, "  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", netResObjID, netResObjID, netResObjID, netResObjID)
	b.WriteString("  r->f_ok = ok;\n  r->f_value = c;\n  r->f_error = err;\n")
	fmt.Fprintf(&b, "  return %s(r);\n}", boxFn)
	e.collHelpers[key] = fn
	e.cloDecls = append(e.cloDecls, b.String())
	return fn, nil
}

func (e *emitter) ensureNetReadMaker(readObjID int) (string, error) {
	key := fmt.Sprintf("net_read_maker_%d", readObjID)
	if fn, ok := e.collHelpers[key]; ok {
		return fn, nil
	}
	boxFn, err := e.ensurePromiseBoxHelper(readObjID)
	if err != nil {
		return "", err
	}
	fn := "tynel_" + key
	var b strings.Builder
	fmt.Fprintf(&b, "static void* %s(uint8_t ok, TynelBytes* data, uint8_t eof, TynelString err) {\n", fn)
	fmt.Fprintf(&b, "  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", readObjID, readObjID, readObjID, readObjID)
	b.WriteString("  r->f_ok = ok;\n  r->f_data = data;\n  r->f_eof = eof;\n  r->f_error = err;\n")
	fmt.Fprintf(&b, "  return %s(r);\n}", boxFn)
	e.collHelpers[key] = fn
	e.cloDecls = append(e.cloDecls, b.String())
	return fn, nil
}

func (e *emitter) ensureNetWriteMaker(netResObjID int) (string, error) {
	key := fmt.Sprintf("net_write_maker_%d", netResObjID)
	if fn, ok := e.collHelpers[key]; ok {
		return fn, nil
	}
	boxFn, err := e.ensurePromiseBoxHelper(netResObjID)
	if err != nil {
		return "", err
	}
	fn := "tynel_" + key
	var b strings.Builder
	fmt.Fprintf(&b, "static void* %s(uint8_t ok, double written, TynelString err) {\n", fn)
	fmt.Fprintf(&b, "  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", netResObjID, netResObjID, netResObjID, netResObjID)
	b.WriteString("  r->f_ok = ok;\n  r->f_value = written;\n  r->f_error = err;\n")
	fmt.Fprintf(&b, "  return %s(r);\n}", boxFn)
	e.collHelpers[key] = fn
	e.cloDecls = append(e.cloDecls, b.String())
	return fn, nil
}

func (e *emitter) ensureNetHttpRespMaker(netResObjID int) (string, error) {
	key := fmt.Sprintf("net_http_resp_maker_%d", netResObjID)
	if fn, ok := e.collHelpers[key]; ok {
		return fn, nil
	}
	respObjID, err := e.findFieldType(netResObjID, "value")
	if err != nil {
		return "", err
	}
	hdrArrID, err := e.findFieldType(respObjID, "headers")
	if err != nil {
		return "", err
	}
	hdrObjID := e.types[hdrArrID].Element
	boxFn, err := e.ensurePromiseBoxHelper(netResObjID)
	if err != nil {
		return "", err
	}
	fn := "tynel_" + key
	var b strings.Builder
	fmt.Fprintf(&b, "static void* %s(uint8_t ok, double status, TynelString status_text, const TynelString* h_names, const TynelString* h_vals, int32_t h_count, TynelString body, TynelString err) {\n", fn)
	b.WriteString("  TynelSlice hdrs = { NULL, h_count, h_count };\n")
	b.WriteString("  if (h_count > 0) {\n")
	fmt.Fprintf(&b, "    TynelObj_%d** arr = (TynelObj_%d**)tynel_alloc((size_t)h_count * sizeof(TynelObj_%d*), %d);\n", hdrObjID, hdrObjID, hdrObjID, hdrArrID)
	b.WriteString("    for (int32_t i = 0; i < h_count; i++) {\n")
	fmt.Fprintf(&b, "      TynelObj_%d* h = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", hdrObjID, hdrObjID, hdrObjID, hdrObjID)
	b.WriteString("      h->f_name = h_names[i];\n      h->f_value = h_vals[i];\n      arr[i] = h;\n    }\n    hdrs.data = arr;\n  }\n")
	fmt.Fprintf(&b, "  TynelObj_%d* resp = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", respObjID, respObjID, respObjID, respObjID)
	b.WriteString("  resp->f_status = status;\n  resp->f_statusText = status_text;\n  resp->f_headers = hdrs;\n  resp->f_body = body;\n")
	fmt.Fprintf(&b, "  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", netResObjID, netResObjID, netResObjID, netResObjID)
	b.WriteString("  r->f_ok = ok;\n  r->f_value = resp;\n  r->f_error = err;\n")
	fmt.Fprintf(&b, "  return %s(r);\n}", boxFn)
	e.collHelpers[key] = fn
	e.cloDecls = append(e.cloDecls, b.String())
	return fn, nil
}

func (e *emitter) ensureNetHttpServerMaker(netResObjID int) (string, error) {
	key := fmt.Sprintf("net_http_srv_maker_%d", netResObjID)
	if fn, ok := e.collHelpers[key]; ok {
		return fn, nil
	}
	srvObjID, err := e.findFieldType(netResObjID, "value")
	if err != nil {
		return "", err
	}
	boxFn, err := e.ensurePromiseBoxHelper(netResObjID)
	if err != nil {
		return "", err
	}
	fn := "tynel_" + key
	var b strings.Builder
	fmt.Fprintf(&b, "static void* %s(uint8_t ok, double id, TynelString addr, TynelString err) {\n", fn)
	fmt.Fprintf(&b, "  TynelObj_%d* s = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", srvObjID, srvObjID, srvObjID, srvObjID)
	b.WriteString("  s->f__zhttpServerBrand = tynel_ascii_to_string(\"http-server\");\n")
	b.WriteString("  s->f__zid = id;\n  s->f_addr = addr;\n")
	fmt.Fprintf(&b, "  TynelObj_%d* r = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", netResObjID, netResObjID, netResObjID, netResObjID)
	b.WriteString("  r->f_ok = ok;\n  r->f_value = s;\n  r->f_error = err;\n")
	fmt.Fprintf(&b, "  return %s(r);\n}", boxFn)
	e.collHelpers[key] = fn
	e.cloDecls = append(e.cloDecls, b.String())
	return fn, nil
}

func (e *emitter) emitNetNativeExpr(ex *nir.Expr) (string, int, error) {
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

	resID := ex.Type
	resTD := e.types[resID]
	if resTD == nil || resTD.Kind != nir.TypeKindPromise {
		return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-net-result", "net 原生绑定 %q 返回类型 %d 不是 promise", ex.Function, resID)
	}
	resElemID := resTD.Element
	var b strings.Builder

	switch ex.Function {
	case "tynel.net.dns_lookup":
		maker, err := e.ensureNetDnsMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_dns_lookup_raw(%d, %s, %s)", resID, args[0], maker), resID, nil

	case "tynel.net.tcp_listen":
		maker, err := e.ensureNetListenerMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_tcp_listen_raw(%d, %s, %s)", resID, args[0], maker), resID, nil

	case "tynel.net.tcp_accept":
		maker, err := e.ensureNetConnMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_tcp_accept_raw(%d, ((%s) ? (%s)->f__zid : 0.0), %s)", resID, args[0], args[0], maker), resID, nil

	case "tynel.net.tcp_listener_close":
		maker, err := e.ensureNetStatusMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_tcp_listener_close_raw(%d, ((%s) ? (%s)->f__zid : 0.0), %s)", resID, args[0], args[0], maker), resID, nil

	case "tynel.net.tcp_connect":
		maker, err := e.ensureNetConnMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_tcp_connect_raw(%d, %s, %s, %s)", resID, args[0], args[1], maker), resID, nil

	case "tynel.net.tls_connect":
		maker, err := e.ensureNetConnMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_tls_connect_raw(%d, %s, %s, %s, %s, %s)", resID, args[0], args[1], args[2], args[3], maker), resID, nil

	case "tynel.net.tcp_read":
		maker, err := e.ensureNetReadMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_tcp_read_raw(%d, ((%s) ? (%s)->f__zid : 0.0), %s, %s)", resID, args[0], args[0], args[1], maker), resID, nil

	case "tynel.net.tcp_write":
		maker, err := e.ensureNetWriteMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_tcp_write_raw(%d, ((%s) ? (%s)->f__zid : 0.0), %s, %s)", resID, args[0], args[0], args[1], maker), resID, nil

	case "tynel.net.tcp_close":
		maker, err := e.ensureNetStatusMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_tcp_close_raw(%d, ((%s) ? (%s)->f__zid : 0.0), %s)", resID, args[0], args[0], maker), resID, nil

	case "tynel.net.http_fetch":
		maker, err := e.ensureNetHttpRespMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		optsObjID := argTypes[0]
		hdrArrID, err := e.findFieldType(optsObjID, "headers")
		if err != nil {
			return "", 0, err
		}
		hdrObjID := e.types[hdrArrID].Element
		key := fmt.Sprintf("net_http_fetch_wrap_%d_%d", resID, optsObjID)
		fn, ok := e.collHelpers[key]
		if !ok {
			fn = "tynel_" + key
			fmt.Fprintf(&b, "static TynelPromise* %s(TynelObj_%d* opts) {\n", fn, optsObjID)
			b.WriteString("  if (!opts) return tynel_net_http_fetch_raw(")
			fmt.Fprintf(&b, "%d, (TynelString){ NULL, 0 }, (TynelString){ NULL, 0 }, NULL, NULL, 0, (TynelString){ NULL, 0 }, 0.0, %s);\n", resID, maker)
			b.WriteString("  int32_t hc = opts->f_headers.length;\n  TynelString* hn = NULL;\n  TynelString* hv = NULL;\n")
			b.WriteString("  if (hc > 0) {\n    hn = (TynelString*)malloc((size_t)hc * sizeof(TynelString));\n    hv = (TynelString*)malloc((size_t)hc * sizeof(TynelString));\n    if (!hn || !hv) tynel_data_error();\n")
			fmt.Fprintf(&b, "    TynelObj_%d** arr = (TynelObj_%d**)opts->f_headers.data;\n", hdrObjID, hdrObjID)
			b.WriteString("    for (int32_t i = 0; i < hc; i++) {\n      hn[i] = arr[i] ? arr[i]->f_name : (TynelString){ NULL, 0 };\n      hv[i] = arr[i] ? arr[i]->f_value : (TynelString){ NULL, 0 };\n    }\n  }\n")
			fmt.Fprintf(&b, "  TynelPromise* p = tynel_net_http_fetch_raw(%d, opts->f_method, opts->f_url, hn, hv, hc, opts->f_body, opts->f_timeoutMs, %s);\n", resID, maker)
			b.WriteString("  free(hn);\n  free(hv);\n  return p;\n}")
			e.collHelpers[key] = fn
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("%s(%s)", fn, args[0]), resID, nil

	case "tynel.net.http_get":
		maker, err := e.ensureNetHttpRespMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_http_get_raw(%d, %s, %s, %s)", resID, args[0], args[1], maker), resID, nil

	case "tynel.net.http_post":
		maker, err := e.ensureNetHttpRespMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_http_post_raw(%d, %s, %s, %s, %s, %s)", resID, args[0], args[1], args[2], args[3], maker), resID, nil

	case "tynel.net.http_serve":
		maker, err := e.ensureNetHttpServerMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		fnTypeID := argTypes[1]
		fnTD := e.types[fnTypeID]
		reqObjID := fnTD.Params[0]
		reqHdrArrID, err := e.findFieldType(reqObjID, "headers")
		if err != nil {
			return "", 0, err
		}
		reqHdrObjID := e.types[reqHdrArrID].Element
		respObjID := e.types[fnTD.Result].Element
		respHdrArrID, err := e.findFieldType(respObjID, "headers")
		if err != nil {
			return "", 0, err
		}
		respHdrObjID := e.types[respHdrArrID].Element
		invKey := fmt.Sprintf("net_http_srv_inv_%d_%d_%d", fnTypeID, reqObjID, respObjID)
		invFn, ok := e.collHelpers[invKey]
		if !ok {
			invFn = "tynel_" + invKey
			fmt.Fprintf(&b, "static void %s(TynelClosure fn, TynelString method, TynelString path, TynelString raw_query, const TynelString* req_h_names, const TynelString* req_h_vals, int32_t req_h_count, TynelString req_body, double* out_status, TynelString** out_h_names, TynelString** out_h_vals, int32_t* out_h_count, TynelString* out_body) {\n", invFn)
			b.WriteString("  TynelSlice rhdrs = { NULL, req_h_count, req_h_count };\n")
			b.WriteString("  if (req_h_count > 0) {\n")
			fmt.Fprintf(&b, "    TynelObj_%d** arr = (TynelObj_%d**)tynel_alloc((size_t)req_h_count * sizeof(TynelObj_%d*), %d);\n", reqHdrObjID, reqHdrObjID, reqHdrObjID, reqHdrArrID)
			b.WriteString("    for (int32_t i = 0; i < req_h_count; i++) {\n")
			fmt.Fprintf(&b, "      TynelObj_%d* h = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", reqHdrObjID, reqHdrObjID, reqHdrObjID, reqHdrObjID)
			b.WriteString("      h->f_name = req_h_names[i];\n      h->f_value = req_h_vals[i];\n      arr[i] = h;\n    }\n    rhdrs.data = arr;\n  }\n")
			fmt.Fprintf(&b, "  TynelObj_%d* req = (TynelObj_%d*)tynel_alloc(sizeof(TynelObj_%d), %d);\n", reqObjID, reqObjID, reqObjID, reqObjID)
			b.WriteString("  req->f_method = method;\n  req->f_path = path;\n  req->f_rawQuery = raw_query;\n  req->f_headers = rhdrs;\n  req->f_body = req_body;\n")
			fmt.Fprintf(&b, "  TynelPromise* p = tynel_invoke_%d(fn, req);\n", fnTypeID)
			fmt.Fprintf(&b, "  void* raw_v = tynel_promise_await_raw(p);\n  TynelObj_%d* r = raw_v ? *(TynelObj_%d**)raw_v : NULL;\n", respObjID, respObjID)
			b.WriteString("  if (!r) { *out_status = 500.0; *out_h_names = NULL; *out_h_vals = NULL; *out_h_count = 0; *out_body = (TynelString){ NULL, 0 }; return; }\n")
			b.WriteString("  *out_status = r->f_status;\n  *out_body = r->f_body;\n")
			b.WriteString("  int32_t hc = r->f_headers.length;\n  *out_h_count = hc;\n  *out_h_names = NULL;\n  *out_h_vals = NULL;\n")
			b.WriteString("  if (hc > 0) {\n    TynelString* hn = (TynelString*)malloc((size_t)hc * sizeof(TynelString));\n    TynelString* hv = (TynelString*)malloc((size_t)hc * sizeof(TynelString));\n    if (!hn || !hv) tynel_data_error();\n")
			fmt.Fprintf(&b, "    TynelObj_%d** harr = (TynelObj_%d**)r->f_headers.data;\n", respHdrObjID, respHdrObjID)
			b.WriteString("    for (int32_t i = 0; i < hc; i++) {\n      hn[i] = harr[i] ? harr[i]->f_name : (TynelString){ NULL, 0 };\n      hv[i] = harr[i] ? harr[i]->f_value : (TynelString){ NULL, 0 };\n    }\n    *out_h_names = hn;\n    *out_h_vals = hv;\n  }\n}")
			e.collHelpers[invKey] = invFn
			e.cloDecls = append(e.cloDecls, b.String())
		}
		return fmt.Sprintf("tynel_net_http_serve_raw(%d, %s, %s, %s, %s)", resID, args[0], args[1], invFn, maker), resID, nil

	case "tynel.net.http_server_close":
		maker, err := e.ensureNetStatusMaker(resElemID)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_net_http_server_close_raw(%d, ((%s) ? (%s)->f__zid : 0.0), %s)", resID, args[0], args[0], maker), resID, nil
	}

	return "", 0, diagnostic.New(diagnostic.Internal, "c99.bad-net-native", "未处理的 net 原生绑定 %q", ex.Function)
}
