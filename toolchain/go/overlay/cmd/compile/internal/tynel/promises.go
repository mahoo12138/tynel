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
