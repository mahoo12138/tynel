//go:build tynelgc

package tynel

import "fmt"

// promiseAllHelper 生成并缓存 typed Promise.all 包装函数：
// 等待 tynelPromiseAllRaw 返回的 []any，在异步闭包内转为强类型 []GoT 并返回。
func (s *supportSymbols) promiseAllHelper(target *irPkg, promArrTypeID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("_tynel_promise_all_%d", promArrTypeID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	pDef, ok := s.defs[int(promArrTypeID)]
	if !ok || pDef.Kind != "promise" {
		return nil, fmt.Errorf("promiseAll 的结果类型 id %d 不是 promise", promArrTypeID)
	}
	arrDef, ok := s.defs[int(pDef.Element)]
	if !ok || arrDef.Kind != "array" {
		return nil, fmt.Errorf("promiseAll 的结果 promise 元素 id %d 不是 array", pDef.Element)
	}
	elemGoType, err := s.typeFor(arrDef.Element)
	if err != nil {
		return nil, err
	}
	outSliceType := irNewSlice(elemGoType)
	inSliceType := irNewSlice(s.promisePtrType)
	anySliceType := irNewSlice(irTypeAny())

	itemsSym := irNewLocalSym("items")
	sig := irNewSignature(
		[]*irField{irNewField(pos, itemsSym, inSliceType)},
		[]*irField{irNewField(pos, nil, s.promisePtrType)},
	)
	fn := irCreateFunc(pos, irLookupLocalSym(key), sig)
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)

	itemsParam := fn.Dcl[0]
	rawPLocal := irNewLocal(fn, pos, irNewLocalSym("rawP"), s.promisePtrType)

	cloSig := irNewSignature(nil, []*irField{irNewField(pos, nil, irTypeAny())})
	clo := irNewClosureFunc(pos, cloSig, fn, target)
	rawPCap := irNewClosureVar(pos, clo, rawPLocal)

	rawLocal := irNewLocal(clo, pos, irNewLocalSym("raw"), anySliceType)
	nLocal := irNewLocal(clo, pos, irNewLocalSym("n"), irTypeInt())
	outLocal := irNewLocal(clo, pos, irNewLocalSym("out"), outSliceType)
	idxLocal := irNewLocal(clo, pos, irNewLocalSym("i"), irTypeInt())

	loopBody := []irNode{
		irNewIf(pos, irNewBinary(pos, irOpGE, idxLocal, nLocal), []irNode{irNewBreak(pos, nil)}, nil),
		irNewAssign(pos,
			irNewIndex(pos, outLocal, idxLocal),
			irNewTypeAssert(pos, irNewIndex(pos, rawLocal, idxLocal), elemGoType),
		),
		irNewAssign(pos, idxLocal, irNewBinary(pos, irOpAdd, idxLocal, irLitInt(pos, 1))),
	}

	clo.Body = []irNode{
		irNewDecl(pos, rawLocal),
		irNewAssign(pos, rawLocal, irNewTypeAssert(pos, irNewCall(pos, s.promiseAwait, []irNode{rawPCap}), anySliceType)),
		irNewDecl(pos, nLocal),
		irNewAssign(pos, nLocal, irNewLen(pos, rawLocal)),
		irNewDecl(pos, outLocal),
		irNewAssign(pos, outLocal, irNewMakeSlice(pos, outSliceType, nLocal)),
		irNewDecl(pos, idxLocal),
		irNewAssign(pos, idxLocal, irLitInt(pos, 0)),
		irNewFor(pos, loopBody, nil),
		irNewReturn(pos, []irNode{outLocal}),
	}
	cloExpr := irTypecheckClosure(clo)

	fn.Body = []irNode{
		irNewDecl(pos, rawPLocal),
		irNewAssign(pos, rawPLocal, irNewCall(pos, s.promiseAllRaw, []irNode{itemsParam})),
		irNewReturn(pos, []irNode{irNewCall(pos, s.promiseGo, []irNode{cloExpr})}),
	}
	return fn, nil
}

// promiseAllSettledHelper 生成并缓存 typed Promise.allSettled 包装函数：
// 将 []tynelPromiseSettledItem 逐项转为 PromiseSettledResult<T> 判别联合切片。
func (s *supportSymbols) promiseAllSettledHelper(target *irPkg, promArrTypeID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("_tynel_promise_all_settled_%d", promArrTypeID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	pDef, ok := s.defs[int(promArrTypeID)]
	if !ok || pDef.Kind != "promise" {
		return nil, fmt.Errorf("promiseAllSettled 的结果类型 id %d 不是 promise", promArrTypeID)
	}
	arrDef, ok := s.defs[int(pDef.Element)]
	if !ok || arrDef.Kind != "array" {
		return nil, fmt.Errorf("promiseAllSettled 的结果 promise 元素 id %d 不是 array", pDef.Element)
	}
	uInfo, err := s.union(arrDef.Element)
	if err != nil {
		return nil, fmt.Errorf("promiseAllSettled 的结果数组元素不是联合类型：%w", err)
	}

	var (
		fulfilledTag    int
		fulfilledPaySym *irSym
		fulfilledObj    *objectInfo
		rejectedTag     int
		rejectedPaySym  *irSym
		rejectedObj     *objectInfo
	)
	for _, memberID := range uInfo.members {
		obj, err := s.object(memberID)
		if err != nil {
			continue
		}
		if _, hasVal := obj.fields["value"]; hasVal {
			fulfilledTag = uInfo.tags[memberID]
			fulfilledPaySym = uInfo.payloadField[memberID]
			fulfilledObj = obj
		} else if _, hasReason := obj.fields["reason"]; hasReason {
			rejectedTag = uInfo.tags[memberID]
			rejectedPaySym = uInfo.payloadField[memberID]
			rejectedObj = obj
		}
	}
	if fulfilledObj == nil || rejectedObj == nil {
		return nil, fmt.Errorf("promiseAllSettled 的联合类型 id %d 缺少 fulfilled(value) 或 rejected(reason) 成员", arrDef.Element)
	}
	fulfilledStatusSym, ok1 := fulfilledObj.fields["status"]
	fulfilledValSym, ok2 := fulfilledObj.fields["value"]
	fulfilledValType := fulfilledObj.fieldTypes["value"]
	rejectedStatusSym, ok3 := rejectedObj.fields["status"]
	rejectedReasonSym, ok4 := rejectedObj.fields["reason"]
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return nil, fmt.Errorf("promiseAllSettled 的联合对象缺少 status/value/reason 字段")
	}

	inSliceType := irNewSlice(s.promisePtrType)
	outSliceType := irNewSlice(uInfo.ptrType)
	rawSliceType := irNewSlice(s.promiseSettledItemType)

	itemsSym := irNewLocalSym("items")
	sig := irNewSignature(
		[]*irField{irNewField(pos, itemsSym, inSliceType)},
		[]*irField{irNewField(pos, nil, s.promisePtrType)},
	)
	fn := irCreateFunc(pos, irLookupLocalSym(key), sig)
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)

	itemsParam := fn.Dcl[0]
	rawPLocal := irNewLocal(fn, pos, irNewLocalSym("rawP"), s.promisePtrType)

	cloSig := irNewSignature(nil, []*irField{irNewField(pos, nil, irTypeAny())})
	clo := irNewClosureFunc(pos, cloSig, fn, target)
	rawPCap := irNewClosureVar(pos, clo, rawPLocal)

	rawLocal := irNewLocal(clo, pos, irNewLocalSym("raw"), rawSliceType)
	nLocal := irNewLocal(clo, pos, irNewLocalSym("n"), irTypeInt())
	outLocal := irNewLocal(clo, pos, irNewLocalSym("out"), outSliceType)
	idxLocal := irNewLocal(clo, pos, irNewLocalSym("i"), irTypeInt())
	itemLocal := irNewLocal(clo, pos, irNewLocalSym("item"), s.promiseSettledItemType)
	uLocal := irNewLocal(clo, pos, irNewLocalSym("u"), uInfo.ptrType)
	fObjLocal := irNewLocal(clo, pos, irNewLocalSym("fObj"), fulfilledObj.ptrType)
	rObjLocal := irNewLocal(clo, pos, irNewLocalSym("rObj"), rejectedObj.ptrType)

	thenBranch := []irNode{
		irNewAssign(pos, fObjLocal, irNewAlloc(pos, fulfilledObj.structType)),
		irNewAssign(pos, irNewSelector(pos, fObjLocal, fulfilledStatusSym), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "fulfilled")})),
		irNewAssign(pos, irNewSelector(pos, fObjLocal, fulfilledValSym), irNewTypeAssert(pos, irNewCall(pos, s.promiseSettledValue, []irNode{itemLocal}), fulfilledValType)),
		irNewAssign(pos, irNewSelector(pos, uLocal, uInfo.tagField), irLitInt32(pos, fulfilledTag)),
		irNewAssign(pos, irNewSelector(pos, uLocal, fulfilledPaySym), fObjLocal),
	}
	elseBranch := []irNode{
		irNewAssign(pos, rObjLocal, irNewAlloc(pos, rejectedObj.structType)),
		irNewAssign(pos, irNewSelector(pos, rObjLocal, rejectedStatusSym), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "rejected")})),
		irNewAssign(pos, irNewSelector(pos, rObjLocal, rejectedReasonSym), irNewCall(pos, s.promiseSettledReason, []irNode{itemLocal})),
		irNewAssign(pos, irNewSelector(pos, uLocal, uInfo.tagField), irLitInt32(pos, rejectedTag)),
		irNewAssign(pos, irNewSelector(pos, uLocal, rejectedPaySym), rObjLocal),
	}

	loopBody := []irNode{
		irNewIf(pos, irNewBinary(pos, irOpGE, idxLocal, nLocal), []irNode{irNewBreak(pos, nil)}, nil),
		irNewAssign(pos, itemLocal, irNewIndex(pos, rawLocal, idxLocal)),
		irNewAssign(pos, uLocal, irNewAlloc(pos, uInfo.structType)),
		irNewIf(pos, irNewCall(pos, s.promiseSettledFulfilled, []irNode{itemLocal}), thenBranch, elseBranch),
		irNewAssign(pos, irNewIndex(pos, outLocal, idxLocal), uLocal),
		irNewAssign(pos, idxLocal, irNewBinary(pos, irOpAdd, idxLocal, irLitInt(pos, 1))),
	}

	clo.Body = []irNode{
		irNewDecl(pos, rawLocal),
		irNewAssign(pos, rawLocal, irNewTypeAssert(pos, irNewCall(pos, s.promiseAwait, []irNode{rawPCap}), rawSliceType)),
		irNewDecl(pos, nLocal),
		irNewAssign(pos, nLocal, irNewLen(pos, rawLocal)),
		irNewDecl(pos, outLocal),
		irNewAssign(pos, outLocal, irNewMakeSlice(pos, outSliceType, nLocal)),
		irNewDecl(pos, idxLocal),
		irNewAssign(pos, idxLocal, irLitInt(pos, 0)),
		irNewDecl(pos, itemLocal),
		irNewDecl(pos, uLocal),
		irNewDecl(pos, fObjLocal),
		irNewDecl(pos, rObjLocal),
		irNewFor(pos, loopBody, nil),
		irNewReturn(pos, []irNode{outLocal}),
	}
	cloExpr := irTypecheckClosure(clo)

	fn.Body = []irNode{
		irNewDecl(pos, rawPLocal),
		irNewAssign(pos, rawPLocal, irNewCall(pos, s.promiseAllSettledRaw, []irNode{itemsParam})),
		irNewReturn(pos, []irNode{irNewCall(pos, s.promiseGo, []irNode{cloExpr})}),
	}
	return fn, nil
}

// asyncWrappedNatives 列出由 asyncNativeHelper 生成静态 Go IR 包装器的 32 项 @tynel/async 绑定。
var asyncWrappedNatives = []string{
	"tynel.async.cancel_source_cancel",
	"tynel.async.cancel_source_new",
	"tynel.async.cancel_source_token",
	"tynel.async.cancel_token_is_cancelled",
	"tynel.async.cancel_token_reason",
	"tynel.async.cancel_token_throw_if_cancelled",
	"tynel.async.deferred_new",
	"tynel.async.deferred_promise",
	"tynel.async.deferred_reject",
	"tynel.async.deferred_resolve",
	"tynel.async.map_concurrent",
	"tynel.async.runtime_stats",
	"tynel.async.sleep_cancellable",
	"tynel.async.task_await",
	"tynel.async.task_cancel",
	"tynel.async.task_group_cancel",
	"tynel.async.task_group_new",
	"tynel.async.task_group_spawn",
	"tynel.async.task_group_token",
	"tynel.async.task_group_wait",
	"tynel.async.task_group_with_token",
	"tynel.async.task_is_cancelled",
	"tynel.async.task_is_done",
	"tynel.async.task_spawn",
	"tynel.async.task_spawn_with_token",
	"tynel.async.ticker_destroy",
	"tynel.async.ticker_new",
	"tynel.async.ticker_next",
	"tynel.async.ticker_stop",
	"tynel.async.timer_destroy",
	"tynel.async.timer_new",
	"tynel.async.timer_reset",
	"tynel.async.timer_stop",
	"tynel.async.timer_wait",
}

// asyncNativeHelper 生成并缓存 @tynel/async 的对象句柄包装与多态并发原语助手。
func (s *supportSymbols) asyncNativeHelper(target *irPkg, nativeID string, typeArgs []typeID, paramObjID, extraObjID, resultTypeID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("async#%s#ta%v#p%d#e%d#r%d", nativeID, typeArgs, paramObjID, extraObjID, resultTypeID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}

	switch nativeID {
	case "tynel.async.cancel_source_new":
		info, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_cancel_src_new$r%d", resultTypeID), nil, []*irType{info.ptrType}, pos)
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), info.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, res, irNewAlloc(pos, info.structType)),
			irNewAssign(pos, irNewSelector(pos, res, info.fields["_cancelSourceBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "cancel-source")})),
			irNewAssign(pos, irNewSelector(pos, res, info.fields["_signal"]), irNewCall(pos, s.asyncCancelSourceNew, nil)),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.cancel_source_token":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_cancel_src_tok$p%d$r%d", paramObjID, resultTypeID), []*irType{pInfo.ptrType}, []*irType{rInfo.ptrType}, pos)
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_cancelTokenBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "cancel-token")})),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_signal"]), irNewSelector(pos, fn.Dcl[0], pInfo.fields["_signal"])),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.cancel_source_cancel":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_cancel_src_cancel$p%d", paramObjID), []*irType{pInfo.ptrType, s.stringType}, nil, pos)
		fn.Body = []irNode{
			irNewCall(pos, s.asyncCancelSourceCancel, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_signal"]), fn.Dcl[1]}),
			irNewReturn(pos, nil),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.cancel_token_is_cancelled":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_cancel_tok_is$p%d", paramObjID), []*irType{pInfo.ptrType}, []*irType{irTypeBool()}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.asyncCancelTokenIsCancelled, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_signal"])})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.cancel_token_throw_if_cancelled":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_cancel_tok_throw$p%d", paramObjID), []*irType{pInfo.ptrType}, nil, pos)
		fn.Body = []irNode{
			irNewCall(pos, s.asyncCancelTokenThrowIfCanc, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_signal"])}),
			irNewReturn(pos, nil),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.cancel_token_reason":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		uInfo, err := s.union(resultTypeID)
		if err != nil {
			return nil, err
		}
		strTag, hasStr := uInfo.tags[typeString]
		strSym, hasStrSym := uInfo.payloadField[typeString]
		undefTag, hasUndef := uInfo.tags[typeUndefined]
		if !hasStr || !hasStrSym || !hasUndef {
			return nil, fmt.Errorf("cancel_token_reason 返回联合 %d 缺少 string 或 undefined 成员", resultTypeID)
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_cancel_tok_reason$p%d$r%d", paramObjID, resultTypeID), []*irType{pInfo.ptrType}, []*irType{uInfo.ptrType}, pos)
		valV := irNewLocal(fn, pos, irNewLocalSym("_val"), s.stringType)
		okV := irNewLocal(fn, pos, irNewLocalSym("_ok"), irTypeBool())
		u := irNewLocal(fn, pos, irNewLocalSym("_u"), uInfo.ptrType)
		fn.Body = []irNode{
			irNewAssignMulti(pos, []irNode{valV, okV}, irNewCall(pos, s.asyncCancelTokenReason, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_signal"])})),
			irNewAssign(pos, u, irNewAlloc(pos, uInfo.structType)),
			irNewIf(pos, okV, []irNode{
				irNewAssign(pos, irNewSelector(pos, u, uInfo.tagField), irLitInt32(pos, strTag)),
				irNewAssign(pos, irNewSelector(pos, u, strSym), valV),
				irNewReturn(pos, []irNode{u}),
			}, nil),
			irNewAssign(pos, irNewSelector(pos, u, uInfo.tagField), irLitInt32(pos, undefTag)),
			irNewReturn(pos, []irNode{u}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.sleep_cancellable":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_sleep_canc$p%d", paramObjID), []*irType{irTypeFloat64(), pInfo.ptrType}, []*irType{s.promisePtrType}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.asyncSleepCancellable, []irNode{fn.Dcl[0], irNewSelector(pos, fn.Dcl[1], pInfo.fields["_signal"])})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.deferred_new":
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_def_new$r%d", resultTypeID), nil, []*irType{rInfo.ptrType}, pos)
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_promise"]), irNewCall(pos, s.promiseNew, nil)),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.deferred_promise":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_def_prom$p%d", paramObjID), []*irType{pInfo.ptrType}, []*irType{s.promisePtrType}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_promise"])}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.deferred_resolve":
		if len(typeArgs) != 1 {
			return nil, fmt.Errorf("deferred_resolve 需要 1 个类型实参")
		}
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		valType, err := s.typeFor(typeArgs[0])
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_def_res$p%d$t%d", paramObjID, typeArgs[0]), []*irType{pInfo.ptrType, valType}, nil, pos)
		fn.Body = []irNode{
			irNewCall(pos, s.promiseResolve, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_promise"]), fn.Dcl[1]}),
			irNewReturn(pos, nil),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.deferred_reject":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_def_rej$p%d", paramObjID), []*irType{pInfo.ptrType, s.errorPtrType}, nil, pos)
		fn.Body = []irNode{
			irNewCall(pos, s.promiseReject, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_promise"]), fn.Dcl[1]}),
			irNewReturn(pos, nil),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.map_concurrent":
		if len(typeArgs) != 2 {
			return nil, fmt.Errorf("map_concurrent 需要 2 个类型实参")
		}
		tGo, err := s.typeFor(typeArgs[0])
		if err != nil {
			return nil, err
		}
		rGo, err := s.typeFor(typeArgs[1])
		if err != nil {
			return nil, err
		}
		inSliceType := irNewSlice(tGo)
		outSliceType := irNewSlice(rGo)
		anySliceType := irNewSlice(irTypeAny())
		cbType := irNewSignature([]*irField{irNewField(pos, nil, tGo)}, []*irField{irNewField(pos, nil, s.promisePtrType)})

		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_map_conc$t%d$r%d", typeArgs[0], typeArgs[1]), []*irType{inSliceType, irTypeFloat64(), cbType}, []*irType{s.promisePtrType}, pos)
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)

		itemsParam := fn.Dcl[0]
		limitParam := fn.Dcl[1]
		cbParam := fn.Dcl[2]

		// invokeClo: func(i int) *tynelPromise { return cb(items[i]) }
		invSig := irNewSignature([]*irField{irNewField(pos, irNewLocalSym("i"), irTypeInt())}, []*irField{irNewField(pos, nil, s.promisePtrType)})
		invClo := irNewClosureFunc(pos, invSig, fn, target)
		itemsCap := irNewClosureVar(pos, invClo, itemsParam)
		cbCap := irNewClosureVar(pos, invClo, cbParam)
		invClo.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, cbCap, []irNode{irNewIndex(pos, itemsCap, invClo.Dcl[0])})}),
		}
		invExpr := irTypecheckClosure(invClo)

		rawPLocal := irNewLocal(fn, pos, irNewLocalSym("rawP"), s.promisePtrType)

		// convertClo: func() any { raw := await(rawP).([]any); out := make([]R, len(raw)); ...; return out }
		convSig := irNewSignature(nil, []*irField{irNewField(pos, nil, irTypeAny())})
		convClo := irNewClosureFunc(pos, convSig, fn, target)
		rawPCap := irNewClosureVar(pos, convClo, rawPLocal)

		rawLocal := irNewLocal(convClo, pos, irNewLocalSym("raw"), anySliceType)
		nLocal := irNewLocal(convClo, pos, irNewLocalSym("n"), irTypeInt())
		outLocal := irNewLocal(convClo, pos, irNewLocalSym("out"), outSliceType)
		idxLocal := irNewLocal(convClo, pos, irNewLocalSym("i"), irTypeInt())

		loopBody := []irNode{
			irNewIf(pos, irNewBinary(pos, irOpGE, idxLocal, nLocal), []irNode{irNewBreak(pos, nil)}, nil),
			irNewAssign(pos, irNewIndex(pos, outLocal, idxLocal), irNewTypeAssert(pos, irNewIndex(pos, rawLocal, idxLocal), rGo)),
			irNewAssign(pos, idxLocal, irNewBinary(pos, irOpAdd, idxLocal, irLitInt(pos, 1))),
		}
		convClo.Body = []irNode{
			irNewDecl(pos, rawLocal),
			irNewAssign(pos, rawLocal, irNewTypeAssert(pos, irNewCall(pos, s.promiseAwait, []irNode{rawPCap}), anySliceType)),
			irNewDecl(pos, nLocal),
			irNewAssign(pos, nLocal, irNewLen(pos, rawLocal)),
			irNewDecl(pos, outLocal),
			irNewAssign(pos, outLocal, irNewMakeSlice(pos, outSliceType, nLocal)),
			irNewDecl(pos, idxLocal),
			irNewAssign(pos, idxLocal, irLitInt(pos, 0)),
			irNewFor(pos, loopBody, nil),
			irNewReturn(pos, []irNode{outLocal}),
		}
		convExpr := irTypecheckClosure(convClo)

		fn.Body = []irNode{
			irNewDecl(pos, rawPLocal),
			irNewAssign(pos, rawPLocal, irNewCall(pos, s.asyncMapConcurrentRaw, []irNode{irNewLen(pos, itemsParam), limitParam, invExpr})),
			irNewReturn(pos, []irNode{irNewCall(pos, s.promiseGo, []irNode{convExpr})}),
		}
		return fn, nil

	case "tynel.async.task_spawn":
		tokInfo, err := s.object(extraObjID)
		if err != nil {
			return nil, err
		}
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		cbType := irNewSignature([]*irField{irNewField(pos, nil, tokInfo.ptrType)}, []*irField{irNewField(pos, nil, s.promisePtrType)})
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_task_spawn$e%d$r%d", extraObjID, resultTypeID), []*irType{cbType}, []*irType{rInfo.ptrType}, pos)
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)

		cbParam := fn.Dcl[0]
		invSig := irNewSignature([]*irField{irNewField(pos, irNewLocalSym("sig"), s.promisePtrType)}, []*irField{irNewField(pos, nil, s.promisePtrType)})
		invClo := irNewClosureFunc(pos, invSig, fn, target)
		cbCap := irNewClosureVar(pos, invClo, cbParam)
		tokLocal := irNewLocal(invClo, pos, irNewLocalSym("_tok"), tokInfo.ptrType)
		invClo.Body = []irNode{
			irNewDecl(pos, tokLocal),
			irNewAssign(pos, tokLocal, irNewAlloc(pos, tokInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, tokLocal, tokInfo.fields["_cancelTokenBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "cancel-token")})),
			irNewAssign(pos, irNewSelector(pos, tokLocal, tokInfo.fields["_signal"]), invClo.Dcl[0]),
			irNewReturn(pos, []irNode{irNewCall(pos, cbCap, []irNode{tokLocal})}),
		}
		invExpr := irTypecheckClosure(invClo)

		pVal := irNewLocal(fn, pos, irNewLocalSym("_p"), s.promisePtrType)
		sigVal := irNewLocal(fn, pos, irNewLocalSym("_sig"), s.promisePtrType)
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssignMulti(pos, []irNode{pVal, sigVal}, irNewCall(pos, s.asyncTaskSpawnRaw, []irNode{irNewNil(pos, s.promisePtrType), invExpr})),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_promise"]), pVal),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_signal"]), sigVal),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_taskBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "task")})),
			irNewReturn(pos, []irNode{res}),
		}
		return fn, nil

	case "tynel.async.task_spawn_with_token":
		tokInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		cbType := irNewSignature([]*irField{irNewField(pos, nil, tokInfo.ptrType)}, []*irField{irNewField(pos, nil, s.promisePtrType)})
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_task_spawn_tok$p%d$r%d", paramObjID, resultTypeID), []*irType{tokInfo.ptrType, cbType}, []*irType{rInfo.ptrType}, pos)
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)

		parentParam := fn.Dcl[0]
		cbParam := fn.Dcl[1]
		invSig := irNewSignature([]*irField{irNewField(pos, irNewLocalSym("sig"), s.promisePtrType)}, []*irField{irNewField(pos, nil, s.promisePtrType)})
		invClo := irNewClosureFunc(pos, invSig, fn, target)
		cbCap := irNewClosureVar(pos, invClo, cbParam)
		tokLocal := irNewLocal(invClo, pos, irNewLocalSym("_tok"), tokInfo.ptrType)
		invClo.Body = []irNode{
			irNewDecl(pos, tokLocal),
			irNewAssign(pos, tokLocal, irNewAlloc(pos, tokInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, tokLocal, tokInfo.fields["_cancelTokenBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "cancel-token")})),
			irNewAssign(pos, irNewSelector(pos, tokLocal, tokInfo.fields["_signal"]), invClo.Dcl[0]),
			irNewReturn(pos, []irNode{irNewCall(pos, cbCap, []irNode{tokLocal})}),
		}
		invExpr := irTypecheckClosure(invClo)

		pVal := irNewLocal(fn, pos, irNewLocalSym("_p"), s.promisePtrType)
		sigVal := irNewLocal(fn, pos, irNewLocalSym("_sig"), s.promisePtrType)
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssignMulti(pos, []irNode{pVal, sigVal}, irNewCall(pos, s.asyncTaskSpawnRaw, []irNode{irNewSelector(pos, parentParam, tokInfo.fields["_signal"]), invExpr})),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_promise"]), pVal),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_signal"]), sigVal),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_taskBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "task")})),
			irNewReturn(pos, []irNode{res}),
		}
		return fn, nil

	case "tynel.async.task_await":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_task_await$p%d", paramObjID), []*irType{pInfo.ptrType}, []*irType{s.promisePtrType}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_promise"])}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.task_cancel":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_task_cancel$p%d", paramObjID), []*irType{pInfo.ptrType, s.stringType}, nil, pos)
		fn.Body = []irNode{
			irNewCall(pos, s.asyncCancelSourceCancel, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_signal"]), fn.Dcl[1]}),
			irNewReturn(pos, nil),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.task_is_done":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_task_done$p%d", paramObjID), []*irType{pInfo.ptrType}, []*irType{irTypeBool()}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.asyncTaskIsDone, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_promise"])})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.task_is_cancelled":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_task_canc$p%d", paramObjID), []*irType{pInfo.ptrType}, []*irType{irTypeBool()}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.asyncCancelTokenIsCancelled, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_signal"])})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.task_group_new":
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_tg_new$r%d", resultTypeID), []*irType{irTypeFloat64()}, []*irType{rInfo.ptrType}, pos)
		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		sigVal := irNewLocal(fn, pos, irNewLocalSym("_sig"), s.promisePtrType)
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssignMulti(pos, []irNode{idVal, sigVal}, irNewCall(pos, s.asyncTaskGroupNew, []irNode{fn.Dcl[0], irNewNil(pos, s.promisePtrType)})),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_groupBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "task-group")})),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_id"]), idVal),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_signal"]), sigVal),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.task_group_with_token":
		tokInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_tg_new_tok$p%d$r%d", paramObjID, resultTypeID), []*irType{irTypeFloat64(), tokInfo.ptrType}, []*irType{rInfo.ptrType}, pos)
		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		sigVal := irNewLocal(fn, pos, irNewLocalSym("_sig"), s.promisePtrType)
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssignMulti(pos, []irNode{idVal, sigVal}, irNewCall(pos, s.asyncTaskGroupNew, []irNode{fn.Dcl[0], irNewSelector(pos, fn.Dcl[1], tokInfo.fields["_signal"])})),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_groupBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "task-group")})),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_id"]), idVal),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_signal"]), sigVal),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.task_group_token":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_tg_tok$p%d$r%d", paramObjID, resultTypeID), []*irType{pInfo.ptrType}, []*irType{rInfo.ptrType}, pos)
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_cancelTokenBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "cancel-token")})),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_signal"]), irNewSelector(pos, fn.Dcl[0], pInfo.fields["_signal"])),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.task_group_cancel":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_tg_cancel$p%d", paramObjID), []*irType{pInfo.ptrType, s.stringType}, nil, pos)
		fn.Body = []irNode{
			irNewCall(pos, s.asyncTaskGroupCancel, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"]), fn.Dcl[1]}),
			irNewReturn(pos, nil),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.task_group_spawn":
		gInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		tokInfo, err := s.object(extraObjID)
		if err != nil {
			return nil, err
		}
		cbType := irNewSignature([]*irField{irNewField(pos, nil, tokInfo.ptrType)}, []*irField{irNewField(pos, nil, s.promisePtrType)})
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_tg_spawn$p%d$e%d", paramObjID, extraObjID), []*irType{gInfo.ptrType, cbType}, nil, pos)
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)

		groupParam := fn.Dcl[0]
		cbParam := fn.Dcl[1]
		invSig := irNewSignature([]*irField{irNewField(pos, irNewLocalSym("sig"), s.promisePtrType)}, []*irField{irNewField(pos, nil, s.promisePtrType)})
		invClo := irNewClosureFunc(pos, invSig, fn, target)
		cbCap := irNewClosureVar(pos, invClo, cbParam)
		tokLocal := irNewLocal(invClo, pos, irNewLocalSym("_tok"), tokInfo.ptrType)
		invClo.Body = []irNode{
			irNewDecl(pos, tokLocal),
			irNewAssign(pos, tokLocal, irNewAlloc(pos, tokInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, tokLocal, tokInfo.fields["_cancelTokenBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "cancel-token")})),
			irNewAssign(pos, irNewSelector(pos, tokLocal, tokInfo.fields["_signal"]), invClo.Dcl[0]),
			irNewReturn(pos, []irNode{irNewCall(pos, cbCap, []irNode{tokLocal})}),
		}
		invExpr := irTypecheckClosure(invClo)

		fn.Body = []irNode{
			irNewCall(pos, s.asyncTaskGroupSpawn, []irNode{irNewSelector(pos, groupParam, gInfo.fields["_id"]), invExpr}),
			irNewReturn(pos, nil),
		}
		return fn, nil

	case "tynel.async.task_group_wait":
		gInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_tg_wait$p%d", paramObjID), []*irType{gInfo.ptrType}, []*irType{s.promisePtrType}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.asyncTaskGroupWait, []irNode{irNewSelector(pos, fn.Dcl[0], gInfo.fields["_id"])})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.timer_new", "tynel.async.ticker_new":
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		targetSym := s.asyncTimerNew
		brandField, brandVal, namePrefix := "_timerBrand", "timer", "_tynel_async_timer_new"
		if nativeID == "tynel.async.ticker_new" {
			targetSym = s.asyncTickerNew
			brandField, brandVal, namePrefix = "_tickerBrand", "ticker", "_tynel_async_ticker_new"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$r%d", namePrefix, resultTypeID), []*irType{irTypeFloat64()}, []*irType{rInfo.ptrType}, pos)
		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, idVal, irNewCall(pos, targetSym, []irNode{fn.Dcl[0]})),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields[brandField]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, brandVal)})),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_id"]), idVal),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.timer_wait", "tynel.async.timer_stop", "tynel.async.timer_destroy", "tynel.async.ticker_next", "tynel.async.ticker_stop", "tynel.async.ticker_destroy":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		var targetSym *irName
		var retTypes []*irType
		var namePrefix string
		switch nativeID {
		case "tynel.async.timer_wait":
			targetSym, retTypes, namePrefix = s.asyncTimerWait, []*irType{s.promisePtrType}, "_tynel_async_timer_wait"
		case "tynel.async.timer_stop":
			targetSym, retTypes, namePrefix = s.asyncTimerStop, []*irType{irTypeBool()}, "_tynel_async_timer_stop"
		case "tynel.async.timer_destroy":
			targetSym, namePrefix = s.asyncTimerDestroy, "_tynel_async_timer_destroy"
		case "tynel.async.ticker_next":
			targetSym, retTypes, namePrefix = s.asyncTickerNext, []*irType{s.promisePtrType}, "_tynel_async_ticker_next"
		case "tynel.async.ticker_stop":
			targetSym, namePrefix = s.asyncTickerStop, "_tynel_async_ticker_stop"
		case "tynel.async.ticker_destroy":
			targetSym, namePrefix = s.asyncTickerDestroy, "_tynel_async_ticker_destroy"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$p%d", namePrefix, paramObjID), []*irType{pInfo.ptrType}, retTypes, pos)
		call := irNewCall(pos, targetSym, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"])})
		if len(retTypes) == 0 {
			fn.Body = []irNode{call, irNewReturn(pos, nil)}
		} else {
			fn.Body = []irNode{irNewReturn(pos, []irNode{call})}
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.timer_reset":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_timer_reset$p%d", paramObjID), []*irType{pInfo.ptrType, irTypeFloat64()}, []*irType{irTypeBool()}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.asyncTimerReset, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"]), fn.Dcl[1]})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.async.runtime_stats":
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_async_rt_stats$r%d", resultTypeID), nil, []*irType{rInfo.ptrType}, pos)
		vTasks := irNewLocal(fn, pos, irNewLocalSym("_tasks"), irTypeFloat64())
		vCpus := irNewLocal(fn, pos, irNewLocalSym("_cpus"), irTypeFloat64())
		vGc := irNewLocal(fn, pos, irNewLocalSym("_gc"), irTypeFloat64())
		vAlloc := irNewLocal(fn, pos, irNewLocalSym("_alloc"), irTypeFloat64())
		vObjs := irNewLocal(fn, pos, irNewLocalSym("_objs"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssignMulti(pos, []irNode{vTasks, vCpus, vGc, vAlloc, vObjs}, irNewCall(pos, s.asyncRuntimeStatsRaw, nil)),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["activeTasks"]), vTasks),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["cpuCount"]), vCpus),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["gcCount"]), vGc),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["heapAllocBytes"]), vAlloc),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["heapObjects"]), vObjs),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil
	}
	return nil, fmt.Errorf("未支持的 async 原生包装 %q", nativeID)
}

// syncWrappedNatives 列出由 syncNativeHelper 生成静态 Go IR 包装器的 52 项 @tynel/sync 绑定。
var syncWrappedNatives = []string{
	"tynel.sync.atomic_bool_cas",
	"tynel.sync.atomic_bool_destroy",
	"tynel.sync.atomic_bool_load",
	"tynel.sync.atomic_bool_new",
	"tynel.sync.atomic_bool_store",
	"tynel.sync.atomic_bool_swap",
	"tynel.sync.atomic_int_add",
	"tynel.sync.atomic_int_cas",
	"tynel.sync.atomic_int_destroy",
	"tynel.sync.atomic_int_load",
	"tynel.sync.atomic_int_new",
	"tynel.sync.atomic_int_store",
	"tynel.sync.atomic_int_swap",
	"tynel.sync.channel_cap",
	"tynel.sync.channel_close",
	"tynel.sync.channel_destroy",
	"tynel.sync.channel_is_closed",
	"tynel.sync.channel_len",
	"tynel.sync.channel_new",
	"tynel.sync.channel_recv",
	"tynel.sync.channel_send",
	"tynel.sync.channel_try_recv",
	"tynel.sync.channel_try_send",
	"tynel.sync.cond_broadcast",
	"tynel.sync.cond_destroy",
	"tynel.sync.cond_new",
	"tynel.sync.cond_signal",
	"tynel.sync.cond_wait",
	"tynel.sync.mutex_destroy",
	"tynel.sync.mutex_lock",
	"tynel.sync.mutex_new",
	"tynel.sync.mutex_try_lock",
	"tynel.sync.mutex_unlock",
	"tynel.sync.once_destroy",
	"tynel.sync.once_do",
	"tynel.sync.once_is_done",
	"tynel.sync.once_new",
	"tynel.sync.rw_mutex_destroy",
	"tynel.sync.rw_mutex_lock",
	"tynel.sync.rw_mutex_new",
	"tynel.sync.rw_mutex_r_lock",
	"tynel.sync.rw_mutex_r_unlock",
	"tynel.sync.rw_mutex_try_lock",
	"tynel.sync.rw_mutex_try_r_lock",
	"tynel.sync.rw_mutex_unlock",
	"tynel.sync.select_recv",
	"tynel.sync.select_send",
	"tynel.sync.select_timeout",
	"tynel.sync.select_try",
	"tynel.sync.select_wait",
	"tynel.sync.semaphore_acquire",
	"tynel.sync.semaphore_available",
	"tynel.sync.semaphore_destroy",
	"tynel.sync.semaphore_new",
	"tynel.sync.semaphore_release",
	"tynel.sync.semaphore_try_acquire",
	"tynel.sync.wait_group_add",
	"tynel.sync.wait_group_destroy",
	"tynel.sync.wait_group_done",
	"tynel.sync.wait_group_new",
	"tynel.sync.wait_group_wait",
}

// syncNativeHelper 生成并缓存 @tynel/sync 通道与同步原语的类型化 Go IR 包装助手。
func (s *supportSymbols) syncNativeHelper(target *irPkg, nativeID string, typeArgs []typeID, paramObjID, extraObjID, resultTypeID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("sync#%s#ta%v#p%d#e%d#r%d", nativeID, typeArgs, paramObjID, extraObjID, resultTypeID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}

	switch nativeID {
	case "tynel.sync.channel_new":
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_ch_new$r%d", resultTypeID), []*irType{irTypeFloat64()}, []*irType{rInfo.ptrType}, pos)
		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, idVal, irNewCall(pos, s.syncChannelNew, []irNode{fn.Dcl[0]})),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_channelBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "channel")})),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_id"]), idVal),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.channel_send":
		if len(typeArgs) != 1 {
			return nil, fmt.Errorf("channel_send 需要 1 个类型实参")
		}
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		valType, err := s.typeFor(typeArgs[0])
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_ch_send$p%d$t%d", paramObjID, typeArgs[0]), []*irType{pInfo.ptrType, valType}, []*irType{s.promisePtrType}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.syncChannelSend, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"]), fn.Dcl[1]})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.channel_try_send":
		if len(typeArgs) != 1 {
			return nil, fmt.Errorf("channel_try_send 需要 1 个类型实参")
		}
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		valType, err := s.typeFor(typeArgs[0])
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_ch_try_send$p%d$t%d", paramObjID, typeArgs[0]), []*irType{pInfo.ptrType, valType}, []*irType{irTypeBool()}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.syncChannelTrySend, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"]), fn.Dcl[1]})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.channel_recv":
		if len(typeArgs) != 1 {
			return nil, fmt.Errorf("channel_recv 需要 1 个类型实参")
		}
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		pDef, ok := s.defs[int(resultTypeID)]
		if !ok || pDef.Kind != "promise" {
			return nil, fmt.Errorf("channel_recv 返回类型 %d 不是 promise", resultTypeID)
		}
		resObj, err := s.object(pDef.Element)
		if err != nil {
			return nil, err
		}
		uInfo, ok := s.unionByPtr[resObj.fieldTypes["value"]]
		if !ok {
			return nil, fmt.Errorf("channel_recv 结果对象 value 字段不是联合类型")
		}
		undefTag, hasUndef := uInfo.tags[typeUndefined]
		if !hasUndef {
			return nil, fmt.Errorf("channel_recv 结果对象 value 联合缺少 undefined 成员")
		}
		valTag, hasValTag := uInfo.tags[typeArgs[0]]
		valSym := uInfo.payloadField[typeArgs[0]]
		valGoType := uInfo.payloadType[typeArgs[0]]

		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_ch_recv$p%d$r%d", paramObjID, resultTypeID), []*irType{pInfo.ptrType}, []*irType{s.promisePtrType}, pos)
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)

		rawPLocal := irNewLocal(fn, pos, irNewLocalSym("rawP"), s.promisePtrType)
		cloSig := irNewSignature(nil, []*irField{irNewField(pos, nil, irTypeAny())})
		clo := irNewClosureFunc(pos, cloSig, fn, target)
		rawPCap := irNewClosureVar(pos, clo, rawPLocal)

		itemLocal := irNewLocal(clo, pos, irNewLocalSym("_item"), s.channelRecvItemType)
		okLocal := irNewLocal(clo, pos, irNewLocalSym("_ok"), irTypeBool())
		resLocal := irNewLocal(clo, pos, irNewLocalSym("_res"), resObj.ptrType)
		uLocal := irNewLocal(clo, pos, irNewLocalSym("_u"), uInfo.ptrType)

		var okBranch []irNode
		if hasValTag && valSym != nil && valGoType != nil {
			okBranch = []irNode{
				irNewAssign(pos, uLocal, irNewAlloc(pos, uInfo.structType)),
				irNewAssign(pos, irNewSelector(pos, uLocal, uInfo.tagField), irLitInt32(pos, valTag)),
				irNewAssign(pos, irNewSelector(pos, uLocal, valSym), irNewTypeAssert(pos, irNewCall(pos, s.syncChannelRecvValue, []irNode{itemLocal}), valGoType)),
			}
		} else {
			okBranch = []irNode{
				irNewAssign(pos, uLocal, irNewTypeAssert(pos, irNewCall(pos, s.syncChannelRecvValue, []irNode{itemLocal}), uInfo.ptrType)),
			}
		}
		elseBranch := []irNode{
			irNewAssign(pos, uLocal, irNewAlloc(pos, uInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, uLocal, uInfo.tagField), irLitInt32(pos, undefTag)),
		}

		clo.Body = []irNode{
			irNewDecl(pos, itemLocal),
			irNewAssign(pos, itemLocal, irNewTypeAssert(pos, irNewCall(pos, s.promiseAwait, []irNode{rawPCap}), s.channelRecvItemType)),
			irNewDecl(pos, okLocal),
			irNewAssign(pos, okLocal, irNewCall(pos, s.syncChannelRecvOk, []irNode{itemLocal})),
			irNewDecl(pos, uLocal),
			irNewIf(pos, okLocal, okBranch, elseBranch),
			irNewDecl(pos, resLocal),
			irNewAssign(pos, resLocal, irNewAlloc(pos, resObj.structType)),
			irNewAssign(pos, irNewSelector(pos, resLocal, resObj.fields["closed"]), irNewCall(pos, s.syncChannelRecvClosed, []irNode{itemLocal})),
			irNewAssign(pos, irNewSelector(pos, resLocal, resObj.fields["ok"]), okLocal),
			irNewAssign(pos, irNewSelector(pos, resLocal, resObj.fields["value"]), uLocal),
			irNewReturn(pos, []irNode{resLocal}),
		}
		cloExpr := irTypecheckClosure(clo)

		fn.Body = []irNode{
			irNewDecl(pos, rawPLocal),
			irNewAssign(pos, rawPLocal, irNewCall(pos, s.syncChannelRecvRaw, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"])})),
			irNewReturn(pos, []irNode{irNewCall(pos, s.promiseGo, []irNode{cloExpr})}),
		}
		return fn, nil

	case "tynel.sync.channel_try_recv":
		if len(typeArgs) != 1 {
			return nil, fmt.Errorf("channel_try_recv 需要 1 个类型实参")
		}
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		resObj, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		uInfo, ok := s.unionByPtr[resObj.fieldTypes["value"]]
		if !ok {
			return nil, fmt.Errorf("channel_try_recv 结果对象 value 字段不是联合类型")
		}
		undefTag, hasUndef := uInfo.tags[typeUndefined]
		if !hasUndef {
			return nil, fmt.Errorf("channel_try_recv 结果对象 value 联合缺少 undefined 成员")
		}
		valTag, hasValTag := uInfo.tags[typeArgs[0]]
		valSym := uInfo.payloadField[typeArgs[0]]
		valGoType := uInfo.payloadType[typeArgs[0]]

		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_ch_try_recv$p%d$r%d", paramObjID, resultTypeID), []*irType{pInfo.ptrType}, []*irType{resObj.ptrType}, pos)
		valAny := irNewLocal(fn, pos, irNewLocalSym("_val"), irTypeAny())
		okLocal := irNewLocal(fn, pos, irNewLocalSym("_ok"), irTypeBool())
		closedLocal := irNewLocal(fn, pos, irNewLocalSym("_closed"), irTypeBool())
		uLocal := irNewLocal(fn, pos, irNewLocalSym("_u"), uInfo.ptrType)
		resLocal := irNewLocal(fn, pos, irNewLocalSym("_res"), resObj.ptrType)

		var okBranch []irNode
		if hasValTag && valSym != nil && valGoType != nil {
			okBranch = []irNode{
				irNewAssign(pos, uLocal, irNewAlloc(pos, uInfo.structType)),
				irNewAssign(pos, irNewSelector(pos, uLocal, uInfo.tagField), irLitInt32(pos, valTag)),
				irNewAssign(pos, irNewSelector(pos, uLocal, valSym), irNewTypeAssert(pos, valAny, valGoType)),
			}
		} else {
			okBranch = []irNode{
				irNewAssign(pos, uLocal, irNewTypeAssert(pos, valAny, uInfo.ptrType)),
			}
		}
		elseBranch := []irNode{
			irNewAssign(pos, uLocal, irNewAlloc(pos, uInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, uLocal, uInfo.tagField), irLitInt32(pos, undefTag)),
		}

		fn.Body = []irNode{
			irNewAssignMulti(pos, []irNode{valAny, okLocal, closedLocal}, irNewCall(pos, s.syncChannelTryRecv, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"])})),
			irNewIf(pos, okLocal, okBranch, elseBranch),
			irNewAssign(pos, resLocal, irNewAlloc(pos, resObj.structType)),
			irNewAssign(pos, irNewSelector(pos, resLocal, resObj.fields["closed"]), closedLocal),
			irNewAssign(pos, irNewSelector(pos, resLocal, resObj.fields["ok"]), okLocal),
			irNewAssign(pos, irNewSelector(pos, resLocal, resObj.fields["value"]), uLocal),
			irNewReturn(pos, []irNode{resLocal}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.channel_close", "tynel.sync.channel_destroy":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		targetSym, namePrefix := s.syncChannelClose, "_tynel_sync_ch_close"
		if nativeID == "tynel.sync.channel_destroy" {
			targetSym, namePrefix = s.syncChannelDestroy, "_tynel_sync_ch_destroy"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$p%d", namePrefix, paramObjID), []*irType{pInfo.ptrType}, nil, pos)
		fn.Body = []irNode{
			irNewCall(pos, targetSym, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"])}),
			irNewReturn(pos, nil),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.channel_is_closed":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_ch_is_closed$p%d", paramObjID), []*irType{pInfo.ptrType}, []*irType{irTypeBool()}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.syncChannelIsClosed, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"])})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.channel_len":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_ch_len$p%d", paramObjID), []*irType{pInfo.ptrType}, []*irType{irTypeFloat64()}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.syncChannelLen, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"])})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.channel_cap":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_ch_cap$p%d", paramObjID), []*irType{pInfo.ptrType}, []*irType{irTypeFloat64()}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.syncChannelCap, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"])})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.select_recv":
		if len(typeArgs) != 1 {
			return nil, fmt.Errorf("select_recv 需要 1 个类型实参")
		}
		chInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		recvObj, err := s.object(extraObjID)
		if err != nil {
			return nil, err
		}
		resInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		uInfo, ok := s.unionByPtr[recvObj.fieldTypes["value"]]
		if !ok {
			return nil, fmt.Errorf("select_recv 回调参数 value 字段不是联合类型")
		}
		undefTag, hasUndef := uInfo.tags[typeUndefined]
		if !hasUndef {
			return nil, fmt.Errorf("select_recv 回调参数 value 联合缺少 undefined 成员")
		}
		valTag, hasValTag := uInfo.tags[typeArgs[0]]
		valSym := uInfo.payloadField[typeArgs[0]]
		valGoType := uInfo.payloadType[typeArgs[0]]

		cbType := irNewSignature([]*irField{irNewField(pos, nil, recvObj.ptrType)}, nil)
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_sel_recv$p%d$e%d$r%d", paramObjID, extraObjID, resultTypeID), []*irType{chInfo.ptrType, cbType}, []*irType{resInfo.ptrType}, pos)
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)

		wrapSig := irNewSignature([]*irField{
			irNewField(pos, irNewLocalSym("_v"), irTypeAny()),
			irNewField(pos, irNewLocalSym("_ok"), irTypeBool()),
			irNewField(pos, irNewLocalSym("_closed"), irTypeBool()),
		}, nil)
		wrapClo := irNewClosureFunc(pos, wrapSig, fn, target)
		cbCap := irNewClosureVar(pos, wrapClo, fn.Dcl[1])
		uLocal := irNewLocal(wrapClo, pos, irNewLocalSym("_u"), uInfo.ptrType)
		recvLocal := irNewLocal(wrapClo, pos, irNewLocalSym("_recv"), recvObj.ptrType)

		var okBranch []irNode
		if hasValTag && valSym != nil && valGoType != nil {
			okBranch = []irNode{
				irNewAssign(pos, uLocal, irNewAlloc(pos, uInfo.structType)),
				irNewAssign(pos, irNewSelector(pos, uLocal, uInfo.tagField), irLitInt32(pos, valTag)),
				irNewAssign(pos, irNewSelector(pos, uLocal, valSym), irNewTypeAssert(pos, wrapClo.Dcl[0], valGoType)),
			}
		} else {
			okBranch = []irNode{
				irNewAssign(pos, uLocal, irNewTypeAssert(pos, wrapClo.Dcl[0], uInfo.ptrType)),
			}
		}
		elseBranch := []irNode{
			irNewAssign(pos, uLocal, irNewAlloc(pos, uInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, uLocal, uInfo.tagField), irLitInt32(pos, undefTag)),
		}

		wrapClo.Body = []irNode{
			irNewDecl(pos, uLocal),
			irNewIf(pos, wrapClo.Dcl[1], okBranch, elseBranch),
			irNewDecl(pos, recvLocal),
			irNewAssign(pos, recvLocal, irNewAlloc(pos, recvObj.structType)),
			irNewAssign(pos, irNewSelector(pos, recvLocal, recvObj.fields["closed"]), wrapClo.Dcl[2]),
			irNewAssign(pos, irNewSelector(pos, recvLocal, recvObj.fields["ok"]), wrapClo.Dcl[1]),
			irNewAssign(pos, irNewSelector(pos, recvLocal, recvObj.fields["value"]), uLocal),
			irNewCall(pos, cbCap, []irNode{recvLocal}),
			irNewReturn(pos, nil),
		}
		wrapExpr := irTypecheckClosure(wrapClo)

		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), resInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, idVal, irNewCall(pos, s.syncSelectCaseRecvRaw, []irNode{irNewSelector(pos, fn.Dcl[0], chInfo.fields["_id"]), wrapExpr})),
			irNewAssign(pos, res, irNewAlloc(pos, resInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, resInfo.fields["_caseBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "select-case")})),
			irNewAssign(pos, irNewSelector(pos, res, resInfo.fields["_id"]), idVal),
			irNewReturn(pos, []irNode{res}),
		}
		return fn, nil

	case "tynel.sync.select_send":
		if len(typeArgs) != 1 {
			return nil, fmt.Errorf("select_send 需要 1 个类型实参")
		}
		chInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		valType, err := s.typeFor(typeArgs[0])
		if err != nil {
			return nil, err
		}
		resInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		cbType := irNewSignature(nil, nil)
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_sel_send$p%d$t%d$r%d", paramObjID, typeArgs[0], resultTypeID), []*irType{chInfo.ptrType, valType, cbType}, []*irType{resInfo.ptrType}, pos)
		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), resInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, idVal, irNewCall(pos, s.syncSelectCaseSendRaw, []irNode{irNewSelector(pos, fn.Dcl[0], chInfo.fields["_id"]), fn.Dcl[1], fn.Dcl[2]})),
			irNewAssign(pos, res, irNewAlloc(pos, resInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, resInfo.fields["_caseBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "select-case")})),
			irNewAssign(pos, irNewSelector(pos, res, resInfo.fields["_id"]), idVal),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.select_timeout":
		resInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		cbType := irNewSignature(nil, nil)
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_sel_timeout$r%d", resultTypeID), []*irType{irTypeFloat64(), cbType}, []*irType{resInfo.ptrType}, pos)
		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), resInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, idVal, irNewCall(pos, s.syncSelectCaseTimeoutRaw, []irNode{fn.Dcl[0], fn.Dcl[1]})),
			irNewAssign(pos, res, irNewAlloc(pos, resInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, resInfo.fields["_caseBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "select-case")})),
			irNewAssign(pos, irNewSelector(pos, res, resInfo.fields["_id"]), idVal),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.select_wait", "tynel.sync.select_try":
		cInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		inSliceType := irNewSlice(cInfo.ptrType)
		idsSliceType := irNewSlice(irTypeFloat64())
		retType := s.promisePtrType
		targetSym := s.syncSelectWait
		namePrefix := "_tynel_sync_sel_wait"
		if nativeID == "tynel.sync.select_try" {
			retType = irTypeFloat64()
			targetSym = s.syncSelectTry
			namePrefix = "_tynel_sync_sel_try"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$p%d", namePrefix, paramObjID), []*irType{inSliceType}, []*irType{retType}, pos)
		nLocal := irNewLocal(fn, pos, irNewLocalSym("_n"), irTypeInt())
		idsLocal := irNewLocal(fn, pos, irNewLocalSym("_ids"), idsSliceType)
		idxLocal := irNewLocal(fn, pos, irNewLocalSym("_i"), irTypeInt())
		loopBody := []irNode{
			irNewIf(pos, irNewBinary(pos, irOpGE, idxLocal, nLocal), []irNode{irNewBreak(pos, nil)}, nil),
			irNewAssign(pos, irNewIndex(pos, idsLocal, idxLocal), irNewSelector(pos, irNewIndex(pos, fn.Dcl[0], idxLocal), cInfo.fields["_id"])),
			irNewAssign(pos, idxLocal, irNewBinary(pos, irOpAdd, idxLocal, irLitInt(pos, 1))),
		}
		fn.Body = []irNode{
			irNewAssign(pos, nLocal, irNewLen(pos, fn.Dcl[0])),
			irNewAssign(pos, idsLocal, irNewMakeSlice(pos, idsSliceType, nLocal)),
			irNewAssign(pos, idxLocal, irLitInt(pos, 0)),
			irNewFor(pos, loopBody, nil),
			irNewReturn(pos, []irNode{irNewCall(pos, targetSym, []irNode{idsLocal})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.mutex_new", "tynel.sync.rw_mutex_new", "tynel.sync.wait_group_new", "tynel.sync.once_new":
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		var targetSym *irName
		var brandField, brandVal, namePrefix string
		switch nativeID {
		case "tynel.sync.mutex_new":
			targetSym, brandField, brandVal, namePrefix = s.syncMutexNew, "_mutexBrand", "mutex", "_tynel_sync_mutex_new"
		case "tynel.sync.rw_mutex_new":
			targetSym, brandField, brandVal, namePrefix = s.syncRWMutexNew, "_rwMutexBrand", "rw-mutex", "_tynel_sync_rw_new"
		case "tynel.sync.wait_group_new":
			targetSym, brandField, brandVal, namePrefix = s.syncWaitGroupNew, "_waitGroupBrand", "wait-group", "_tynel_sync_wg_new"
		case "tynel.sync.once_new":
			targetSym, brandField, brandVal, namePrefix = s.syncOnceNew, "_onceBrand", "once", "_tynel_sync_once_new"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$r%d", namePrefix, resultTypeID), nil, []*irType{rInfo.ptrType}, pos)
		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, idVal, irNewCall(pos, targetSym, nil)),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields[brandField]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, brandVal)})),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_id"]), idVal),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.semaphore_new":
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_sem_new$r%d", resultTypeID), []*irType{irTypeFloat64()}, []*irType{rInfo.ptrType}, pos)
		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, idVal, irNewCall(pos, s.syncSemaphoreNew, []irNode{fn.Dcl[0]})),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_semaphoreBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "semaphore")})),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_id"]), idVal),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.cond_new":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_cond_new$p%d$r%d", paramObjID, resultTypeID), []*irType{pInfo.ptrType}, []*irType{rInfo.ptrType}, pos)
		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, idVal, irNewCall(pos, s.syncCondNew, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"])})),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_condBrand"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "cond")})),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_id"]), idVal),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.once_do":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		cbType := irNewSignature(nil, nil)
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_sync_once_do$p%d", paramObjID), []*irType{pInfo.ptrType, cbType}, nil, pos)
		fn.Body = []irNode{
			irNewCall(pos, s.syncOnceDo, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"]), fn.Dcl[1]}),
			irNewReturn(pos, nil),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.mutex_lock", "tynel.sync.rw_mutex_r_lock", "tynel.sync.rw_mutex_lock", "tynel.sync.wait_group_wait", "tynel.sync.cond_wait",
		"tynel.sync.mutex_try_lock", "tynel.sync.rw_mutex_try_r_lock", "tynel.sync.rw_mutex_try_lock", "tynel.sync.once_is_done",
		"tynel.sync.mutex_unlock", "tynel.sync.rw_mutex_r_unlock", "tynel.sync.rw_mutex_unlock", "tynel.sync.wait_group_done", "tynel.sync.cond_signal", "tynel.sync.cond_broadcast",
		"tynel.sync.mutex_destroy", "tynel.sync.rw_mutex_destroy", "tynel.sync.wait_group_destroy", "tynel.sync.once_destroy", "tynel.sync.semaphore_destroy", "tynel.sync.cond_destroy",
		"tynel.sync.atomic_int_destroy", "tynel.sync.atomic_bool_destroy",
		"tynel.sync.semaphore_available":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		var targetSym *irName
		var retTypes []*irType
		var namePrefix string
		switch nativeID {
		case "tynel.sync.mutex_lock":
			targetSym, retTypes, namePrefix = s.syncMutexLock, []*irType{s.promisePtrType}, "_tynel_sync_mutex_lock"
		case "tynel.sync.rw_mutex_r_lock":
			targetSym, retTypes, namePrefix = s.syncRWMutexRLock, []*irType{s.promisePtrType}, "_tynel_sync_rw_rlock"
		case "tynel.sync.rw_mutex_lock":
			targetSym, retTypes, namePrefix = s.syncRWMutexLock, []*irType{s.promisePtrType}, "_tynel_sync_rw_lock"
		case "tynel.sync.wait_group_wait":
			targetSym, retTypes, namePrefix = s.syncWaitGroupWait, []*irType{s.promisePtrType}, "_tynel_sync_wg_wait"
		case "tynel.sync.cond_wait":
			targetSym, retTypes, namePrefix = s.syncCondWait, []*irType{s.promisePtrType}, "_tynel_sync_cond_wait"
		case "tynel.sync.mutex_try_lock":
			targetSym, retTypes, namePrefix = s.syncMutexTryLock, []*irType{irTypeBool()}, "_tynel_sync_mutex_trylock"
		case "tynel.sync.rw_mutex_try_r_lock":
			targetSym, retTypes, namePrefix = s.syncRWMutexTryRLock, []*irType{irTypeBool()}, "_tynel_sync_rw_tryrlock"
		case "tynel.sync.rw_mutex_try_lock":
			targetSym, retTypes, namePrefix = s.syncRWMutexTryLock, []*irType{irTypeBool()}, "_tynel_sync_rw_trylock"
		case "tynel.sync.once_is_done":
			targetSym, retTypes, namePrefix = s.syncOnceIsDone, []*irType{irTypeBool()}, "_tynel_sync_once_done"
		case "tynel.sync.semaphore_available":
			targetSym, retTypes, namePrefix = s.syncSemaphoreAvailable, []*irType{irTypeFloat64()}, "_tynel_sync_sem_avail"
		case "tynel.sync.mutex_unlock":
			targetSym, namePrefix = s.syncMutexUnlock, "_tynel_sync_mutex_unlock"
		case "tynel.sync.rw_mutex_r_unlock":
			targetSym, namePrefix = s.syncRWMutexRUnlock, "_tynel_sync_rw_runlock"
		case "tynel.sync.rw_mutex_unlock":
			targetSym, namePrefix = s.syncRWMutexUnlock, "_tynel_sync_rw_unlock"
		case "tynel.sync.wait_group_done":
			targetSym, namePrefix = s.syncWaitGroupDone, "_tynel_sync_wg_done"
		case "tynel.sync.cond_signal":
			targetSym, namePrefix = s.syncCondSignal, "_tynel_sync_cond_signal"
		case "tynel.sync.cond_broadcast":
			targetSym, namePrefix = s.syncCondBroadcast, "_tynel_sync_cond_broadcast"
		case "tynel.sync.mutex_destroy":
			targetSym, namePrefix = s.syncMutexDestroy, "_tynel_sync_mutex_destroy"
		case "tynel.sync.rw_mutex_destroy":
			targetSym, namePrefix = s.syncRWMutexDestroy, "_tynel_sync_rw_destroy"
		case "tynel.sync.wait_group_destroy":
			targetSym, namePrefix = s.syncWaitGroupDestroy, "_tynel_sync_wg_destroy"
		case "tynel.sync.once_destroy":
			targetSym, namePrefix = s.syncOnceDestroy, "_tynel_sync_once_destroy"
		case "tynel.sync.semaphore_destroy":
			targetSym, namePrefix = s.syncSemaphoreDestroy, "_tynel_sync_sem_destroy"
		case "tynel.sync.cond_destroy":
			targetSym, namePrefix = s.syncCondDestroy, "_tynel_sync_cond_destroy"
		case "tynel.sync.atomic_int_destroy":
			targetSym, namePrefix = s.syncAtomicIntDestroy, "_tynel_sync_ai_destroy"
		case "tynel.sync.atomic_bool_destroy":
			targetSym, namePrefix = s.syncAtomicBoolDestroy, "_tynel_sync_ab_destroy"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$p%d", namePrefix, paramObjID), []*irType{pInfo.ptrType}, retTypes, pos)
		call := irNewCall(pos, targetSym, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"])})
		if len(retTypes) == 0 {
			fn.Body = []irNode{call, irNewReturn(pos, nil)}
		} else {
			fn.Body = []irNode{irNewReturn(pos, []irNode{call})}
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.wait_group_add", "tynel.sync.semaphore_acquire", "tynel.sync.semaphore_try_acquire", "tynel.sync.semaphore_release":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		var targetSym *irName
		var retTypes []*irType
		var namePrefix string
		switch nativeID {
		case "tynel.sync.wait_group_add":
			targetSym, namePrefix = s.syncWaitGroupAdd, "_tynel_sync_wg_add"
		case "tynel.sync.semaphore_acquire":
			targetSym, retTypes, namePrefix = s.syncSemaphoreAcquire, []*irType{s.promisePtrType}, "_tynel_sync_sem_acq"
		case "tynel.sync.semaphore_try_acquire":
			targetSym, retTypes, namePrefix = s.syncSemaphoreTryAcquire, []*irType{irTypeBool()}, "_tynel_sync_sem_tryacq"
		case "tynel.sync.semaphore_release":
			targetSym, namePrefix = s.syncSemaphoreRelease, "_tynel_sync_sem_rel"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$p%d", namePrefix, paramObjID), []*irType{pInfo.ptrType, irTypeFloat64()}, retTypes, pos)
		call := irNewCall(pos, targetSym, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"]), fn.Dcl[1]})
		if len(retTypes) == 0 {
			fn.Body = []irNode{call, irNewReturn(pos, nil)}
		} else {
			fn.Body = []irNode{irNewReturn(pos, []irNode{call})}
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.atomic_int_new", "tynel.sync.atomic_bool_new":
		rInfo, err := s.object(resultTypeID)
		if err != nil {
			return nil, err
		}
		initType := irTypeFloat64()
		targetSym := s.syncAtomicIntNew
		brandField, brandVal, namePrefix := "_atomicIntBrand", "atomic-int", "_tynel_sync_ai_new"
		if nativeID == "tynel.sync.atomic_bool_new" {
			initType = irTypeBool()
			targetSym = s.syncAtomicBoolNew
			brandField, brandVal, namePrefix = "_atomicBoolBrand", "atomic-bool", "_tynel_sync_ab_new"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$r%d", namePrefix, resultTypeID), []*irType{initType}, []*irType{rInfo.ptrType}, pos)
		idVal := irNewLocal(fn, pos, irNewLocalSym("_id"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), rInfo.ptrType)
		fn.Body = []irNode{
			irNewAssign(pos, idVal, irNewCall(pos, targetSym, []irNode{fn.Dcl[0]})),
			irNewAssign(pos, res, irNewAlloc(pos, rInfo.structType)),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields[brandField]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, brandVal)})),
			irNewAssign(pos, irNewSelector(pos, res, rInfo.fields["_id"]), idVal),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.atomic_int_load", "tynel.sync.atomic_bool_load":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		retType := irTypeFloat64()
		targetSym := s.syncAtomicIntLoad
		namePrefix := "_tynel_sync_ai_load"
		if nativeID == "tynel.sync.atomic_bool_load" {
			retType = irTypeBool()
			targetSym = s.syncAtomicBoolLoad
			namePrefix = "_tynel_sync_ab_load"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$p%d", namePrefix, paramObjID), []*irType{pInfo.ptrType}, []*irType{retType}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, targetSym, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"])})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.atomic_int_store", "tynel.sync.atomic_int_add", "tynel.sync.atomic_int_swap", "tynel.sync.atomic_bool_store", "tynel.sync.atomic_bool_swap":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		argType := irTypeFloat64()
		var targetSym *irName
		var retTypes []*irType
		var namePrefix string
		switch nativeID {
		case "tynel.sync.atomic_int_store":
			targetSym, namePrefix = s.syncAtomicIntStore, "_tynel_sync_ai_store"
		case "tynel.sync.atomic_int_add":
			targetSym, retTypes, namePrefix = s.syncAtomicIntAdd, []*irType{irTypeFloat64()}, "_tynel_sync_ai_add"
		case "tynel.sync.atomic_int_swap":
			targetSym, retTypes, namePrefix = s.syncAtomicIntSwap, []*irType{irTypeFloat64()}, "_tynel_sync_ai_swap"
		case "tynel.sync.atomic_bool_store":
			argType, targetSym, namePrefix = irTypeBool(), s.syncAtomicBoolStore, "_tynel_sync_ab_store"
		case "tynel.sync.atomic_bool_swap":
			argType, targetSym, retTypes, namePrefix = irTypeBool(), s.syncAtomicBoolSwap, []*irType{irTypeBool()}, "_tynel_sync_ab_swap"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$p%d", namePrefix, paramObjID), []*irType{pInfo.ptrType, argType}, retTypes, pos)
		call := irNewCall(pos, targetSym, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"]), fn.Dcl[1]})
		if len(retTypes) == 0 {
			fn.Body = []irNode{call, irNewReturn(pos, nil)}
		} else {
			fn.Body = []irNode{irNewReturn(pos, []irNode{call})}
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil

	case "tynel.sync.atomic_int_cas", "tynel.sync.atomic_bool_cas":
		pInfo, err := s.object(paramObjID)
		if err != nil {
			return nil, err
		}
		argType := irTypeFloat64()
		targetSym := s.syncAtomicIntCAS
		namePrefix := "_tynel_sync_ai_cas"
		if nativeID == "tynel.sync.atomic_bool_cas" {
			argType = irTypeBool()
			targetSym = s.syncAtomicBoolCAS
			namePrefix = "_tynel_sync_ab_cas"
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("%s$p%d", namePrefix, paramObjID), []*irType{pInfo.ptrType, argType, argType}, []*irType{irTypeBool()}, pos)
		fn.Body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, targetSym, []irNode{irNewSelector(pos, fn.Dcl[0], pInfo.fields["_id"]), fn.Dcl[1], fn.Dcl[2]})}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil
	}
	return nil, fmt.Errorf("未支持的 sync 原生包装 %q", nativeID)
}
