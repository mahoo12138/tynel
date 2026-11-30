//go:build tynelgc

package tynel

import (
	"fmt"
	"strings"
)

// polymorphicCollectionNatives 列出由 collectionHelper 惰性生成静态 IR 助手的 37 项多态集合原语。
var polymorphicCollectionNatives = []string{
	"tynel.collections.list_new",
	"tynel.collections.list_with_capacity",
	"tynel.collections.list_from_array",
	"tynel.collections.list_len",
	"tynel.collections.list_cap",
	"tynel.collections.list_get",
	"tynel.collections.list_set",
	"tynel.collections.list_push",
	"tynel.collections.list_pop",
	"tynel.collections.list_clear",
	"tynel.collections.list_to_array",
	"tynel.collections.list_reverse",
	"tynel.collections.list_slice",
	"tynel.collections.list_extend",
	"tynel.collections.list_sort",
	"tynel.collections.array_filled",
	"tynel.collections.array_append",
	"tynel.collections.array_concat",
	"tynel.collections.array_slice",
	"tynel.collections.array_slice_from",
	"tynel.collections.array_sort",
	"tynel.collections.map_new",
	"tynel.collections.map_set",
	"tynel.collections.map_get",
	"tynel.collections.map_has",
	"tynel.collections.map_delete",
	"tynel.collections.map_size",
	"tynel.collections.map_clear",
	"tynel.collections.map_keys",
	"tynel.collections.map_values",
	"tynel.collections.set_new",
	"tynel.collections.set_add",
	"tynel.collections.set_has",
	"tynel.collections.set_delete",
	"tynel.collections.set_size",
	"tynel.collections.set_clear",
	"tynel.collections.set_values",
}

// collectionHelper 为多态 @tynel/collections 原生绑定生成或复用对应具体类型的
// 静态类型 Go IR 辅助函数，保持元素指针与切片/哈希表头对 GC 可见，不经过 any 装箱。
func (s *supportSymbols) collectionHelper(target *irPkg, nativeID string, typeArgs []typeID, resultTypeID typeID, pos irPos) (*irFunc, error) {
	if len(typeArgs) == 0 {
		return nil, fmt.Errorf("集合绑定 %q 缺少类型实参", nativeID)
	}
	var keyBuf strings.Builder
	keyBuf.WriteString(nativeID)
	for _, ta := range typeArgs {
		fmt.Fprintf(&keyBuf, "#%d", ta)
	}
	if nativeID == "tynel.collections.map_get" {
		fmt.Fprintf(&keyBuf, "#r%d", resultTypeID)
	}
	cacheKey := keyBuf.String()
	if fn, ok := s.collFuncs[cacheKey]; ok {
		return fn, nil
	}

	if strings.HasPrefix(nativeID, "tynel.collections.map_") {
		return s.mapCollectionHelper(cacheKey, nativeID, typeArgs, resultTypeID, pos)
	}
	if strings.HasPrefix(nativeID, "tynel.collections.set_") {
		return s.setCollectionHelper(cacheKey, nativeID, typeArgs, pos)
	}
	return s.listArrayCollectionHelper(target, cacheKey, nativeID, typeArgs[0], pos)
}

func (s *supportSymbols) normKeyExpr(keyID typeID, rawKey irNode, pos irPos) (irNode, error) {
	switch int(keyID) {
	case typeNumber:
		return irNewCall(pos, s.collKeyNumber, []irNode{rawKey}), nil
	case typeString:
		return irNewCall(pos, s.collKeyString, []irNode{rawKey}), nil
	case typeBool:
		return rawKey, nil
	}
	return nil, fmt.Errorf("集合键类型 id %d 不是单一标量 string/number/bool", keyID)
}

func (s *supportSymbols) storedKeyExpr(keyID typeID, rawKey irNode, pos irPos) irNode {
	if int(keyID) == typeNumber {
		return irNewCall(pos, s.collNormNumber, []irNode{rawKey})
	}
	return rawKey
}

func (s *supportSymbols) mapCollectionHelper(cacheKey, nativeID string, typeArgs []typeID, resultTypeID typeID, pos irPos) (*irFunc, error) {
	if len(typeArgs) != 2 {
		return nil, fmt.Errorf("Map 绑定 %q 需要 2 个类型实参，实际 %d 个", nativeID, len(typeArgs))
	}
	keyID, valID := typeArgs[0], typeArgs[1]
	info, err := s.mapForKeyElem(keyID, valID)
	if err != nil {
		return nil, fmt.Errorf("集合绑定 %q：%w", nativeID, err)
	}

	floatType := irTypeFloat64()
	boolType := irTypeBool()
	intType := irTypeInt()

	var resUnion *unionInfo
	var paramTypes []*irType
	var resultType *irType
	switch nativeID {
	case "tynel.collections.map_new":
		resultType = info.ptrType
	case "tynel.collections.map_set":
		paramTypes = []*irType{info.ptrType, info.keyType, info.valType}
	case "tynel.collections.map_get":
		resUnion, err = s.union(resultTypeID)
		if err != nil {
			return nil, fmt.Errorf("集合绑定 %q 的返回联合类型：%w", nativeID, err)
		}
		paramTypes, resultType = []*irType{info.ptrType, info.keyType}, resUnion.ptrType
	case "tynel.collections.map_has", "tynel.collections.map_delete":
		paramTypes, resultType = []*irType{info.ptrType, info.keyType}, boolType
	case "tynel.collections.map_size":
		paramTypes, resultType = []*irType{info.ptrType}, floatType
	case "tynel.collections.map_clear":
		paramTypes = []*irType{info.ptrType}
	case "tynel.collections.map_keys":
		paramTypes, resultType = []*irType{info.ptrType}, info.keysSliceType
	case "tynel.collections.map_values":
		paramTypes, resultType = []*irType{info.ptrType}, info.valsSliceType
	default:
		return nil, fmt.Errorf("未知的 Map 原生绑定 %q", nativeID)
	}

	shortOp := strings.TrimPrefix(nativeID, "tynel.collections.")
	baseName := fmt.Sprintf("_tynel_coll_%s$t%d_%d", shortOp, keyID, valID)
	if nativeID == "tynel.collections.map_get" {
		baseName = fmt.Sprintf("%s$r%d", baseName, resultTypeID)
	}
	fn := newBridgeHelperFunc(baseName, paramTypes, resultTypesFromSingle(resultType), pos)

	localSeq := 0
	newLocal := func(name string, t *irType) *irName {
		localSeq++
		lsym := irNewLocalSym(fmt.Sprintf("_%s_%d", name, localSeq))
		return irNewLocal(fn, pos, lsym, t)
	}
	indexSel := func(m irNode) irNode { return irNewSelector(pos, m, info.indexField) }
	keysSel := func(m irNode) irNode { return irNewSelector(pos, m, info.keysField) }
	valsSel := func(m irNode) irNode { return irNewSelector(pos, m, info.valsField) }
	aliveSel := func(m irNode) irNode { return irNewSelector(pos, m, info.aliveField) }
	sizeSel := func(m irNode) irNode { return irNewSelector(pos, m, info.sizeField) }

	var body []irNode
	switch nativeID {
	case "tynel.collections.map_new":
		m := newLocal("m", info.ptrType)
		body = []irNode{
			irNewAssign(pos, m, irNewAlloc(pos, info.structType)),
			irNewAssign(pos, indexSel(m), irNewMakeMap(pos, info.mapType)),
			irNewReturn(pos, []irNode{m}),
		}
	case "tynel.collections.map_set":
		m := fn.Dcl[0]
		nkExpr, err := s.normKeyExpr(keyID, fn.Dcl[1], pos)
		if err != nil {
			return nil, err
		}
		nk := newLocal("nk", info.goKeyType)
		idx := newLocal("idx", intType)
		ok := newLocal("ok", boolType)
		thenBody := []irNode{
			irNewAssign(pos, irNewIndex(pos, valsSel(m), idx), fn.Dcl[2]),
		}
		elseBody := []irNode{
			irNewAssign(pos, irNewIndex(pos, indexSel(m), nk), irNewLen(pos, keysSel(m))),
			irNewAssign(pos, keysSel(m), irNewAppend(pos, keysSel(m), s.storedKeyExpr(keyID, fn.Dcl[1], pos))),
			irNewAssign(pos, valsSel(m), irNewAppend(pos, valsSel(m), fn.Dcl[2])),
			irNewAssign(pos, aliveSel(m), irNewAppend(pos, aliveSel(m), irLitBool(pos, true))),
			irNewAssign(pos, sizeSel(m), irNewBinary(pos, irOpAdd, sizeSel(m), irLitInt(pos, 1))),
		}
		body = []irNode{
			irNewAssign(pos, nk, nkExpr),
			irNewMapLookup2(pos, idx, ok, indexSel(m), nk),
			irNewIf(pos, ok, thenBody, elseBody),
			irNewReturn(pos, nil),
		}
	case "tynel.collections.map_get":
		m := fn.Dcl[0]
		nkExpr, err := s.normKeyExpr(keyID, fn.Dcl[1], pos)
		if err != nil {
			return nil, err
		}
		nk := newLocal("nk", info.goKeyType)
		idx := newLocal("idx", intType)
		ok := newLocal("ok", boolType)
		undefTag, hasUndef := resUnion.tags[typeUndefined]
		if !hasUndef {
			return nil, fmt.Errorf("map_get 返回联合 %d 缺少 undefined 成员", resultTypeID)
		}
		var hitBody []irNode
		if valID == resultTypeID {
			hitBody = []irNode{
				irNewReturn(pos, []irNode{irNewIndex(pos, valsSel(m), idx)}),
			}
		} else if valUnion, uErr := s.union(valID); uErr == nil {
			// 值类型本身是联合（如 Map<string, JsonValue>）：将各成员重装箱到目标超联合 resUnion。
			src := newLocal("src", valUnion.ptrType)
			srcTag := newLocal("srcTag", irTypeInt32())
			uHit := newLocal("uHit", resUnion.ptrType)
			hitBody = []irNode{
				irNewAssign(pos, src, irNewIndex(pos, valsSel(m), idx)),
				irNewAssign(pos, srcTag, irNewSelector(pos, src, valUnion.tagField)),
				irNewAssign(pos, uHit, irNewAlloc(pos, resUnion.structType)),
			}
			for _, mid := range valUnion.members {
				srcMTag, ok1 := valUnion.tags[mid]
				dstMTag, ok2 := resUnion.tags[mid]
				if !ok1 || !ok2 {
					return nil, fmt.Errorf("map_get 返回联合 %d 缺少值联合成员 %d", resultTypeID, mid)
				}
				branch := []irNode{
					irNewAssign(pos, irNewSelector(pos, uHit, resUnion.tagField), irLitInt32(pos, dstMTag)),
				}
				if srcSym, hasSrc := valUnion.payloadField[mid]; hasSrc {
					dstSym, hasDst := resUnion.payloadField[mid]
					if !hasDst {
						return nil, fmt.Errorf("map_get 返回联合 %d 缺少成员 %d 的载荷字段", resultTypeID, mid)
					}
					branch = append(branch, irNewAssign(pos, irNewSelector(pos, uHit, dstSym), irNewSelector(pos, src, srcSym)))
				}
				hitBody = append(hitBody, irNewIf(pos, irNewBinary(pos, irOpEQ, srcTag, irLitInt32(pos, srcMTag)), branch, nil))
			}
			hitBody = append(hitBody, irNewReturn(pos, []irNode{uHit}))
		} else {
			valTag, hasVal := resUnion.tags[valID]
			valSym, hasSym := resUnion.payloadField[valID]
			if !hasVal || !hasSym {
				return nil, fmt.Errorf("map_get 返回联合 %d 缺少值成员 %d", resultTypeID, valID)
			}
			uHit := newLocal("uHit", resUnion.ptrType)
			hitBody = []irNode{
				irNewAssign(pos, uHit, irNewAlloc(pos, resUnion.structType)),
				irNewAssign(pos, irNewSelector(pos, uHit, resUnion.tagField), irLitInt32(pos, valTag)),
				irNewAssign(pos, irNewSelector(pos, uHit, valSym), irNewIndex(pos, valsSel(m), idx)),
				irNewReturn(pos, []irNode{uHit}),
			}
		}
		uMiss := newLocal("uMiss", resUnion.ptrType)
		body = []irNode{
			irNewAssign(pos, nk, nkExpr),
			irNewMapLookup2(pos, idx, ok, indexSel(m), nk),
			irNewIf(pos, ok, hitBody, nil),
			irNewAssign(pos, uMiss, irNewAlloc(pos, resUnion.structType)),
			irNewAssign(pos, irNewSelector(pos, uMiss, resUnion.tagField), irLitInt32(pos, undefTag)),
			irNewReturn(pos, []irNode{uMiss}),
		}
	case "tynel.collections.map_has":
		m := fn.Dcl[0]
		nkExpr, err := s.normKeyExpr(keyID, fn.Dcl[1], pos)
		if err != nil {
			return nil, err
		}
		nk := newLocal("nk", info.goKeyType)
		idx := newLocal("idx", intType)
		ok := newLocal("ok", boolType)
		body = []irNode{
			irNewAssign(pos, nk, nkExpr),
			irNewMapLookup2(pos, idx, ok, indexSel(m), nk),
			irNewReturn(pos, []irNode{ok}),
		}
	case "tynel.collections.map_delete":
		m := fn.Dcl[0]
		nkExpr, err := s.normKeyExpr(keyID, fn.Dcl[1], pos)
		if err != nil {
			return nil, err
		}
		nk := newLocal("nk", info.goKeyType)
		idx := newLocal("idx", intType)
		ok := newLocal("ok", boolType)
		nextIdx := newLocal("next", intType)
		resetEmpty := []irNode{
			irNewAssign(pos, keysSel(m), irNewSliceExpr(pos, keysSel(m), nil, irLitInt(pos, 0))),
			irNewAssign(pos, valsSel(m), irNewSliceExpr(pos, valsSel(m), nil, irLitInt(pos, 0))),
			irNewAssign(pos, aliveSel(m), irNewSliceExpr(pos, aliveSel(m), nil, irLitInt(pos, 0))),
		}
		body = []irNode{
			irNewAssign(pos, nk, nkExpr),
			irNewMapLookup2(pos, idx, ok, indexSel(m), nk),
			irNewIf(pos, irNewNot(pos, ok), []irNode{irNewReturn(pos, []irNode{irLitBool(pos, false)})}, nil),
			irNewDelete(pos, indexSel(m), nk),
			irNewAssign(pos, irNewIndex(pos, aliveSel(m), idx), irLitBool(pos, false)),
			irNewAssign(pos, nextIdx, irNewBinary(pos, irOpAdd, idx, irLitInt(pos, 1))),
			irNewClear(pos, irNewSliceExpr(pos, keysSel(m), idx, nextIdx)),
			irNewClear(pos, irNewSliceExpr(pos, valsSel(m), idx, nextIdx)),
			irNewAssign(pos, sizeSel(m), irNewBinary(pos, irOpSub, sizeSel(m), irLitInt(pos, 1))),
			irNewIf(pos, irNewBinary(pos, irOpEQ, sizeSel(m), irLitInt(pos, 0)), resetEmpty, nil),
			irNewReturn(pos, []irNode{irLitBool(pos, true)}),
		}
	case "tynel.collections.map_size":
		body = []irNode{
			irNewReturn(pos, []irNode{irNewConv(pos, floatType, sizeSel(fn.Dcl[0]))}),
		}
	case "tynel.collections.map_clear":
		m := fn.Dcl[0]
		body = []irNode{
			irNewClear(pos, indexSel(m)),
			irNewClear(pos, keysSel(m)),
			irNewClear(pos, valsSel(m)),
			irNewClear(pos, aliveSel(m)),
			irNewAssign(pos, keysSel(m), irNewSliceExpr(pos, keysSel(m), nil, irLitInt(pos, 0))),
			irNewAssign(pos, valsSel(m), irNewSliceExpr(pos, valsSel(m), nil, irLitInt(pos, 0))),
			irNewAssign(pos, aliveSel(m), irNewSliceExpr(pos, aliveSel(m), nil, irLitInt(pos, 0))),
			irNewAssign(pos, sizeSel(m), irLitInt(pos, 0)),
			irNewReturn(pos, nil),
		}
	case "tynel.collections.map_keys":
		m := fn.Dcl[0]
		out := newLocal("out", info.keysSliceType)
		n := newLocal("n", intType)
		i := newLocal("i", intType)
		loopBody := []irNode{
			irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, i, n)),
				[]irNode{irNewBreak(pos, nil)}, nil),
			irNewIf(pos, irNewIndex(pos, aliveSel(m), i),
				[]irNode{irNewAssign(pos, out, irNewAppend(pos, out, irNewIndex(pos, keysSel(m), i)))}, nil),
			irNewAssign(pos, i, irNewBinary(pos, irOpAdd, i, irLitInt(pos, 1))),
		}
		body = []irNode{
			irNewAssign(pos, out, irNewMakeSlice(pos, info.keysSliceType, irLitInt(pos, 0), sizeSel(m))),
			irNewAssign(pos, n, irNewLen(pos, keysSel(m))),
			irNewAssign(pos, i, irLitInt(pos, 0)),
			irNewFor(pos, loopBody, nil),
			irNewReturn(pos, []irNode{out}),
		}
	case "tynel.collections.map_values":
		m := fn.Dcl[0]
		out := newLocal("out", info.valsSliceType)
		n := newLocal("n", intType)
		i := newLocal("i", intType)
		loopBody := []irNode{
			irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, i, n)),
				[]irNode{irNewBreak(pos, nil)}, nil),
			irNewIf(pos, irNewIndex(pos, aliveSel(m), i),
				[]irNode{irNewAssign(pos, out, irNewAppend(pos, out, irNewIndex(pos, valsSel(m), i)))}, nil),
			irNewAssign(pos, i, irNewBinary(pos, irOpAdd, i, irLitInt(pos, 1))),
		}
		body = []irNode{
			irNewAssign(pos, out, irNewMakeSlice(pos, info.valsSliceType, irLitInt(pos, 0), sizeSel(m))),
			irNewAssign(pos, n, irNewLen(pos, valsSel(m))),
			irNewAssign(pos, i, irLitInt(pos, 0)),
			irNewFor(pos, loopBody, nil),
			irNewReturn(pos, []irNode{out}),
		}
	}

	fn.Body = body
	s.collFuncs[cacheKey] = fn
	s.collOrder = append(s.collOrder, fn)
	return fn, nil
}

func (s *supportSymbols) setCollectionHelper(cacheKey, nativeID string, typeArgs []typeID, pos irPos) (*irFunc, error) {
	if len(typeArgs) != 1 {
		return nil, fmt.Errorf("Set 绑定 %q 需要 1 个类型实参，实际 %d 个", nativeID, len(typeArgs))
	}
	elemID := typeArgs[0]
	info, err := s.setForElem(elemID)
	if err != nil {
		return nil, fmt.Errorf("集合绑定 %q：%w", nativeID, err)
	}

	floatType := irTypeFloat64()
	boolType := irTypeBool()
	intType := irTypeInt()

	var paramTypes []*irType
	var resultType *irType
	switch nativeID {
	case "tynel.collections.set_new":
		resultType = info.ptrType
	case "tynel.collections.set_add", "tynel.collections.set_has", "tynel.collections.set_delete":
		paramTypes, resultType = []*irType{info.ptrType, info.elemType}, boolType
	case "tynel.collections.set_size":
		paramTypes, resultType = []*irType{info.ptrType}, floatType
	case "tynel.collections.set_clear":
		paramTypes = []*irType{info.ptrType}
	case "tynel.collections.set_values":
		paramTypes, resultType = []*irType{info.ptrType}, info.keysSliceType
	default:
		return nil, fmt.Errorf("未知的 Set 原生绑定 %q", nativeID)
	}

	shortOp := strings.TrimPrefix(nativeID, "tynel.collections.")
	baseName := fmt.Sprintf("_tynel_coll_%s$t%d", shortOp, elemID)
	fn := newBridgeHelperFunc(baseName, paramTypes, resultTypesFromSingle(resultType), pos)

	localSeq := 0
	newLocal := func(name string, t *irType) *irName {
		localSeq++
		lsym := irNewLocalSym(fmt.Sprintf("_%s_%d", name, localSeq))
		return irNewLocal(fn, pos, lsym, t)
	}
	indexSel := func(st irNode) irNode { return irNewSelector(pos, st, info.indexField) }
	keysSel := func(st irNode) irNode { return irNewSelector(pos, st, info.keysField) }
	aliveSel := func(st irNode) irNode { return irNewSelector(pos, st, info.aliveField) }
	sizeSel := func(st irNode) irNode { return irNewSelector(pos, st, info.sizeField) }

	var body []irNode
	switch nativeID {
	case "tynel.collections.set_new":
		st := newLocal("st", info.ptrType)
		body = []irNode{
			irNewAssign(pos, st, irNewAlloc(pos, info.structType)),
			irNewAssign(pos, indexSel(st), irNewMakeMap(pos, info.mapType)),
			irNewReturn(pos, []irNode{st}),
		}
	case "tynel.collections.set_add":
		st := fn.Dcl[0]
		nkExpr, err := s.normKeyExpr(elemID, fn.Dcl[1], pos)
		if err != nil {
			return nil, err
		}
		nk := newLocal("nk", info.goKeyType)
		idx := newLocal("idx", intType)
		ok := newLocal("ok", boolType)
		body = []irNode{
			irNewAssign(pos, nk, nkExpr),
			irNewMapLookup2(pos, idx, ok, indexSel(st), nk),
			irNewIf(pos, ok, []irNode{irNewReturn(pos, []irNode{irLitBool(pos, false)})}, nil),
			irNewAssign(pos, irNewIndex(pos, indexSel(st), nk), irNewLen(pos, keysSel(st))),
			irNewAssign(pos, keysSel(st), irNewAppend(pos, keysSel(st), s.storedKeyExpr(elemID, fn.Dcl[1], pos))),
			irNewAssign(pos, aliveSel(st), irNewAppend(pos, aliveSel(st), irLitBool(pos, true))),
			irNewAssign(pos, sizeSel(st), irNewBinary(pos, irOpAdd, sizeSel(st), irLitInt(pos, 1))),
			irNewReturn(pos, []irNode{irLitBool(pos, true)}),
		}
	case "tynel.collections.set_has":
		st := fn.Dcl[0]
		nkExpr, err := s.normKeyExpr(elemID, fn.Dcl[1], pos)
		if err != nil {
			return nil, err
		}
		nk := newLocal("nk", info.goKeyType)
		idx := newLocal("idx", intType)
		ok := newLocal("ok", boolType)
		body = []irNode{
			irNewAssign(pos, nk, nkExpr),
			irNewMapLookup2(pos, idx, ok, indexSel(st), nk),
			irNewReturn(pos, []irNode{ok}),
		}
	case "tynel.collections.set_delete":
		st := fn.Dcl[0]
		nkExpr, err := s.normKeyExpr(elemID, fn.Dcl[1], pos)
		if err != nil {
			return nil, err
		}
		nk := newLocal("nk", info.goKeyType)
		idx := newLocal("idx", intType)
		ok := newLocal("ok", boolType)
		nextIdx := newLocal("next", intType)
		resetEmpty := []irNode{
			irNewAssign(pos, keysSel(st), irNewSliceExpr(pos, keysSel(st), nil, irLitInt(pos, 0))),
			irNewAssign(pos, aliveSel(st), irNewSliceExpr(pos, aliveSel(st), nil, irLitInt(pos, 0))),
		}
		body = []irNode{
			irNewAssign(pos, nk, nkExpr),
			irNewMapLookup2(pos, idx, ok, indexSel(st), nk),
			irNewIf(pos, irNewNot(pos, ok), []irNode{irNewReturn(pos, []irNode{irLitBool(pos, false)})}, nil),
			irNewDelete(pos, indexSel(st), nk),
			irNewAssign(pos, irNewIndex(pos, aliveSel(st), idx), irLitBool(pos, false)),
			irNewAssign(pos, nextIdx, irNewBinary(pos, irOpAdd, idx, irLitInt(pos, 1))),
			irNewClear(pos, irNewSliceExpr(pos, keysSel(st), idx, nextIdx)),
			irNewAssign(pos, sizeSel(st), irNewBinary(pos, irOpSub, sizeSel(st), irLitInt(pos, 1))),
			irNewIf(pos, irNewBinary(pos, irOpEQ, sizeSel(st), irLitInt(pos, 0)), resetEmpty, nil),
			irNewReturn(pos, []irNode{irLitBool(pos, true)}),
		}
	case "tynel.collections.set_size":
		body = []irNode{
			irNewReturn(pos, []irNode{irNewConv(pos, floatType, sizeSel(fn.Dcl[0]))}),
		}
	case "tynel.collections.set_clear":
		st := fn.Dcl[0]
		body = []irNode{
			irNewClear(pos, indexSel(st)),
			irNewClear(pos, keysSel(st)),
			irNewClear(pos, aliveSel(st)),
			irNewAssign(pos, keysSel(st), irNewSliceExpr(pos, keysSel(st), nil, irLitInt(pos, 0))),
			irNewAssign(pos, aliveSel(st), irNewSliceExpr(pos, aliveSel(st), nil, irLitInt(pos, 0))),
			irNewAssign(pos, sizeSel(st), irLitInt(pos, 0)),
			irNewReturn(pos, nil),
		}
	case "tynel.collections.set_values":
		st := fn.Dcl[0]
		out := newLocal("out", info.keysSliceType)
		n := newLocal("n", intType)
		i := newLocal("i", intType)
		loopBody := []irNode{
			irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, i, n)),
				[]irNode{irNewBreak(pos, nil)}, nil),
			irNewIf(pos, irNewIndex(pos, aliveSel(st), i),
				[]irNode{irNewAssign(pos, out, irNewAppend(pos, out, irNewIndex(pos, keysSel(st), i)))}, nil),
			irNewAssign(pos, i, irNewBinary(pos, irOpAdd, i, irLitInt(pos, 1))),
		}
		body = []irNode{
			irNewAssign(pos, out, irNewMakeSlice(pos, info.keysSliceType, irLitInt(pos, 0), sizeSel(st))),
			irNewAssign(pos, n, irNewLen(pos, keysSel(st))),
			irNewAssign(pos, i, irLitInt(pos, 0)),
			irNewFor(pos, loopBody, nil),
			irNewReturn(pos, []irNode{out}),
		}
	}

	fn.Body = body
	s.collFuncs[cacheKey] = fn
	s.collOrder = append(s.collOrder, fn)
	return fn, nil
}

func (s *supportSymbols) listArrayCollectionHelper(target *irPkg, cacheKey, nativeID string, elemID typeID, pos irPos) (*irFunc, error) {
	elemType, err := goType(elemID, s)
	if err != nil {
		return nil, fmt.Errorf("集合绑定 %q 的元素类型：%w", nativeID, err)
	}
	sliceType := irNewSlice(elemType)
	floatType := irTypeFloat64()
	intType := irTypeInt()
	cmpFuncType := irNewSignature(
		[]*irField{irNewField(pos, nil, elemType), irNewField(pos, nil, elemType)},
		[]*irField{irNewField(pos, nil, floatType)},
	)

	var info *listInfo
	if strings.HasPrefix(nativeID, "tynel.collections.list_") {
		if info, err = s.listForElem(elemID); err != nil {
			return nil, fmt.Errorf("集合绑定 %q：%w", nativeID, err)
		}
	}

	var paramTypes []*irType
	var resultType *irType
	switch nativeID {
	case "tynel.collections.list_new":
		resultType = info.ptrType
	case "tynel.collections.list_with_capacity":
		paramTypes, resultType = []*irType{floatType}, info.ptrType
	case "tynel.collections.list_from_array":
		paramTypes, resultType = []*irType{sliceType}, info.ptrType
	case "tynel.collections.list_len", "tynel.collections.list_cap":
		paramTypes, resultType = []*irType{info.ptrType}, floatType
	case "tynel.collections.list_get":
		paramTypes, resultType = []*irType{info.ptrType, floatType}, elemType
	case "tynel.collections.list_set":
		paramTypes = []*irType{info.ptrType, floatType, elemType}
	case "tynel.collections.list_push":
		paramTypes, resultType = []*irType{info.ptrType, elemType}, floatType
	case "tynel.collections.list_pop":
		paramTypes, resultType = []*irType{info.ptrType}, elemType
	case "tynel.collections.list_clear", "tynel.collections.list_reverse":
		paramTypes = []*irType{info.ptrType}
	case "tynel.collections.list_to_array":
		paramTypes, resultType = []*irType{info.ptrType}, sliceType
	case "tynel.collections.list_slice":
		paramTypes, resultType = []*irType{info.ptrType, floatType, floatType}, info.ptrType
	case "tynel.collections.list_extend":
		paramTypes, resultType = []*irType{info.ptrType, sliceType}, floatType
	case "tynel.collections.list_sort":
		paramTypes = []*irType{info.ptrType, cmpFuncType}
	case "tynel.collections.array_filled":
		paramTypes, resultType = []*irType{floatType, elemType}, sliceType
	case "tynel.collections.array_append":
		paramTypes, resultType = []*irType{sliceType, elemType}, sliceType
	case "tynel.collections.array_concat":
		paramTypes, resultType = []*irType{sliceType, sliceType}, sliceType
	case "tynel.collections.array_slice":
		paramTypes, resultType = []*irType{sliceType, floatType, floatType}, sliceType
	case "tynel.collections.array_slice_from":
		paramTypes, resultType = []*irType{sliceType, floatType}, sliceType
	case "tynel.collections.array_sort":
		paramTypes, resultType = []*irType{sliceType, cmpFuncType}, sliceType
	default:
		return nil, fmt.Errorf("未知的集合原生绑定 %q", nativeID)
	}

	shortOp := strings.TrimPrefix(nativeID, "tynel.collections.")
	baseName := fmt.Sprintf("_tynel_coll_%s$t%d", shortOp, elemID)
	fn := newBridgeHelperFunc(baseName, paramTypes, resultTypesFromSingle(resultType), pos)

	localSeq := 0
	newLocal := func(name string, t *irType) *irName {
		localSeq++
		lsym := irNewLocalSym(fmt.Sprintf("_%s_%d", name, localSeq))
		return irNewLocal(fn, pos, lsym, t)
	}
	intLit := func(v int64) irNode {
		return irLitInt(pos, v)
	}
	itemsSel := func(lst irNode) irNode {
		return irNewSelector(pos, lst, info.itemsField)
	}
	makeSlice := func(lenNode irNode, capNode ...irNode) irNode {
		return irNewMakeSlice(pos, sliceType, lenNode, capNode...)
	}
	copyInto := func(dst, src irNode) irNode {
		copied := newLocal("copied", intType)
		return irNewAssign(pos, copied, irNewCopy(pos, dst, src))
	}
	toFloat := func(n irNode) irNode {
		return irNewConv(pos, floatType, n)
	}

	buildStableSortCall := func(xsLocal, cmpLocal *irName) irNode {
		lessSig := irNewSignature(
			[]*irField{
				irNewField(pos, irNewLocalSym("i"), intType),
				irNewField(pos, irNewLocalSym("j"), intType),
			},
			[]*irField{irNewField(pos, nil, irTypeBool())},
		)
		lessClo := irNewClosureFunc(pos, lessSig, fn, target)
		xsCapL := irNewClosureVar(pos, lessClo, xsLocal)
		cmpCapL := irNewClosureVar(pos, lessClo, cmpLocal)
		cmpCall := irNewCall(pos, cmpCapL, []irNode{
			irNewIndex(pos, xsCapL, lessClo.Dcl[0]),
			irNewIndex(pos, xsCapL, lessClo.Dcl[1]),
		})
		lessClo.Body = []irNode{
			irNewReturn(pos, []irNode{irNewBinary(pos, irOpLT, cmpCall, irLitFloat64(pos, 0))}),
		}
		lessExpr := irTypecheckClosure(lessClo)

		swapSig := irNewSignature(
			[]*irField{
				irNewField(pos, irNewLocalSym("i"), intType),
				irNewField(pos, irNewLocalSym("j"), intType),
			},
			nil,
		)
		swapClo := irNewClosureFunc(pos, swapSig, fn, target)
		xsCapS := irNewClosureVar(pos, swapClo, xsLocal)
		tmpSwap := irNewLocal(swapClo, pos, irNewLocalSym("_swap_tmp"), elemType)
		swapClo.Body = []irNode{
			irNewAssign(pos, tmpSwap, irNewIndex(pos, xsCapS, swapClo.Dcl[0])),
			irNewAssign(pos, irNewIndex(pos, xsCapS, swapClo.Dcl[0]), irNewIndex(pos, xsCapS, swapClo.Dcl[1])),
			irNewAssign(pos, irNewIndex(pos, xsCapS, swapClo.Dcl[1]), tmpSwap),
			irNewReturn(pos, nil),
		}
		swapExpr := irTypecheckClosure(swapClo)

		return irNewCall(pos, s.collStableSort, []irNode{
			irNewLen(pos, xsLocal), lessExpr, swapExpr,
		})
	}

	var body []irNode
	switch nativeID {
	case "tynel.collections.list_new":
		lst := newLocal("lst", info.ptrType)
		body = []irNode{
			irNewAssign(pos, lst, irNewAlloc(pos, info.structType)),
			irNewReturn(pos, []irNode{lst}),
		}
	case "tynel.collections.list_with_capacity":
		c := newLocal("cap", intType)
		lst := newLocal("lst", info.ptrType)
		body = []irNode{
			irNewAssign(pos, c, irNewCall(pos, s.collCap, []irNode{fn.Dcl[0]})),
			irNewAssign(pos, lst, irNewAlloc(pos, info.structType)),
			irNewAssign(pos, itemsSel(lst), makeSlice(intLit(0), c)),
			irNewReturn(pos, []irNode{lst}),
		}
	case "tynel.collections.list_from_array":
		n := newLocal("n", intType)
		dst := newLocal("dst", sliceType)
		lst := newLocal("lst", info.ptrType)
		body = []irNode{
			irNewAssign(pos, n, irNewLen(pos, fn.Dcl[0])),
			irNewAssign(pos, dst, makeSlice(n)),
			copyInto(dst, fn.Dcl[0]),
			irNewAssign(pos, lst, irNewAlloc(pos, info.structType)),
			irNewAssign(pos, itemsSel(lst), dst),
			irNewReturn(pos, []irNode{lst}),
		}
	case "tynel.collections.list_len":
		body = []irNode{
			irNewReturn(pos, []irNode{toFloat(irNewLen(pos, itemsSel(fn.Dcl[0])))}),
		}
	case "tynel.collections.list_cap":
		body = []irNode{
			irNewReturn(pos, []irNode{toFloat(irNewCap(pos, itemsSel(fn.Dcl[0])))}),
		}
	case "tynel.collections.list_get":
		idx := newLocal("idx", intType)
		body = []irNode{
			irNewAssign(pos, idx, irNewCall(pos, s.collIndex, []irNode{
				fn.Dcl[1], irNewLen(pos, itemsSel(fn.Dcl[0])),
			})),
			irNewReturn(pos, []irNode{irNewIndex(pos, itemsSel(fn.Dcl[0]), idx)}),
		}
	case "tynel.collections.list_set":
		idx := newLocal("idx", intType)
		body = []irNode{
			irNewAssign(pos, idx, irNewCall(pos, s.collIndex, []irNode{
				fn.Dcl[1], irNewLen(pos, itemsSel(fn.Dcl[0])),
			})),
			irNewAssign(pos, irNewIndex(pos, itemsSel(fn.Dcl[0]), idx), fn.Dcl[2]),
			irNewReturn(pos, nil),
		}
	case "tynel.collections.list_push":
		body = []irNode{
			irNewAssign(pos, itemsSel(fn.Dcl[0]), irNewAppend(pos, itemsSel(fn.Dcl[0]), fn.Dcl[1])),
			irNewReturn(pos, []irNode{toFloat(irNewLen(pos, itemsSel(fn.Dcl[0])))}),
		}
	case "tynel.collections.list_pop":
		n := newLocal("n", intType)
		last := newLocal("last", intType)
		val := newLocal("val", elemType)
		body = []irNode{
			irNewAssign(pos, n, irNewLen(pos, itemsSel(fn.Dcl[0]))),
			irNewAssign(pos, last, irNewCall(pos, s.collLast, []irNode{n})),
			irNewAssign(pos, val, irNewIndex(pos, itemsSel(fn.Dcl[0]), last)),
			irNewClear(pos, irNewSliceExpr(pos, itemsSel(fn.Dcl[0]), last, n)),
			irNewAssign(pos, itemsSel(fn.Dcl[0]), irNewSliceExpr(pos, itemsSel(fn.Dcl[0]), nil, last)),
			irNewReturn(pos, []irNode{val}),
		}
	case "tynel.collections.list_clear":
		body = []irNode{
			irNewClear(pos, itemsSel(fn.Dcl[0])),
			irNewAssign(pos, itemsSel(fn.Dcl[0]), irNewSliceExpr(pos, itemsSel(fn.Dcl[0]), nil, intLit(0))),
			irNewReturn(pos, nil),
		}
	case "tynel.collections.list_to_array":
		n := newLocal("n", intType)
		dst := newLocal("dst", sliceType)
		body = []irNode{
			irNewAssign(pos, n, irNewLen(pos, itemsSel(fn.Dcl[0]))),
			irNewAssign(pos, dst, makeSlice(n)),
			copyInto(dst, itemsSel(fn.Dcl[0])),
			irNewReturn(pos, []irNode{dst}),
		}
	case "tynel.collections.list_reverse":
		xs := newLocal("xs", sliceType)
		lo := newLocal("lo", intType)
		hi := newLocal("hi", intType)
		tmp := newLocal("tmp", elemType)
		loopBody := []irNode{
			irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, lo, hi)),
				[]irNode{irNewBreak(pos, nil)}, nil),
			irNewAssign(pos, tmp, irNewIndex(pos, xs, lo)),
			irNewAssign(pos, irNewIndex(pos, xs, lo), irNewIndex(pos, xs, hi)),
			irNewAssign(pos, irNewIndex(pos, xs, hi), tmp),
			irNewAssign(pos, lo, irNewBinary(pos, irOpAdd, lo, intLit(1))),
			irNewAssign(pos, hi, irNewBinary(pos, irOpSub, hi, intLit(1))),
		}
		body = []irNode{
			irNewAssign(pos, xs, itemsSel(fn.Dcl[0])),
			irNewAssign(pos, lo, intLit(0)),
			irNewAssign(pos, hi, irNewBinary(pos, irOpSub, irNewLen(pos, xs), intLit(1))),
			irNewFor(pos, loopBody, nil),
			irNewReturn(pos, nil),
		}
	case "tynel.collections.list_slice":
		n := newLocal("n", intType)
		from := newLocal("from", intType)
		to := newLocal("to", intType)
		dst := newLocal("dst", sliceType)
		lst := newLocal("lst", info.ptrType)
		body = []irNode{
			irNewAssign(pos, n, irNewLen(pos, itemsSel(fn.Dcl[0]))),
			irNewAssign(pos, from, irNewCall(pos, s.collSliceFrom, []irNode{n, fn.Dcl[1]})),
			irNewAssign(pos, to, irNewCall(pos, s.collSliceTo, []irNode{n, from, fn.Dcl[2]})),
			irNewAssign(pos, dst, makeSlice(irNewBinary(pos, irOpSub, to, from))),
			copyInto(dst, irNewSliceExpr(pos, itemsSel(fn.Dcl[0]), from, to)),
			irNewAssign(pos, lst, irNewAlloc(pos, info.structType)),
			irNewAssign(pos, itemsSel(lst), dst),
			irNewReturn(pos, []irNode{lst}),
		}
	case "tynel.collections.list_extend":
		n := newLocal("n", intType)
		m := newLocal("m", intType)
		total := newLocal("total", intType)
		i := newLocal("i", intType)
		loopBody := []irNode{
			irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, i, m)),
				[]irNode{irNewBreak(pos, nil)}, nil),
			irNewAssign(pos, itemsSel(fn.Dcl[0]), irNewAppend(pos, itemsSel(fn.Dcl[0]), irNewIndex(pos, fn.Dcl[1], i))),
			irNewAssign(pos, i, irNewBinary(pos, irOpAdd, i, intLit(1))),
		}
		body = []irNode{
			irNewAssign(pos, n, irNewLen(pos, itemsSel(fn.Dcl[0]))),
			irNewAssign(pos, m, irNewLen(pos, fn.Dcl[1])),
			irNewAssign(pos, total, irNewCall(pos, s.collConcatLen, []irNode{n, m})),
			irNewAssign(pos, i, intLit(0)),
			irNewFor(pos, loopBody, nil),
			irNewReturn(pos, []irNode{toFloat(total)}),
		}
	case "tynel.collections.list_sort":
		xs := newLocal("xs", sliceType)
		cmp := newLocal("cmp", cmpFuncType)
		body = []irNode{
			irNewDecl(pos, xs),
			irNewAssign(pos, xs, itemsSel(fn.Dcl[0])),
			irNewDecl(pos, cmp),
			irNewAssign(pos, cmp, fn.Dcl[1]),
			buildStableSortCall(xs, cmp),
			irNewReturn(pos, nil),
		}
	case "tynel.collections.array_filled":
		n := newLocal("n", intType)
		dst := newLocal("dst", sliceType)
		i := newLocal("i", intType)
		loopBody := []irNode{
			irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, i, n)),
				[]irNode{irNewBreak(pos, nil)}, nil),
			irNewAssign(pos, irNewIndex(pos, dst, i), fn.Dcl[1]),
			irNewAssign(pos, i, irNewBinary(pos, irOpAdd, i, intLit(1))),
		}
		body = []irNode{
			irNewAssign(pos, n, irNewCall(pos, s.collCount, []irNode{fn.Dcl[0]})),
			irNewAssign(pos, dst, makeSlice(n)),
			irNewAssign(pos, i, intLit(0)),
			irNewFor(pos, loopBody, nil),
			irNewReturn(pos, []irNode{dst}),
		}
	case "tynel.collections.array_append":
		n := newLocal("n", intType)
		total := newLocal("total", intType)
		dst := newLocal("dst", sliceType)
		body = []irNode{
			irNewAssign(pos, n, irNewLen(pos, fn.Dcl[0])),
			irNewAssign(pos, total, irNewCall(pos, s.collConcatLen, []irNode{n, intLit(1)})),
			irNewAssign(pos, dst, makeSlice(total)),
			copyInto(dst, fn.Dcl[0]),
			irNewAssign(pos, irNewIndex(pos, dst, n), fn.Dcl[1]),
			irNewReturn(pos, []irNode{dst}),
		}
	case "tynel.collections.array_concat":
		ln := newLocal("ln", intType)
		total := newLocal("total", intType)
		dst := newLocal("dst", sliceType)
		body = []irNode{
			irNewAssign(pos, ln, irNewLen(pos, fn.Dcl[0])),
			irNewAssign(pos, total, irNewCall(pos, s.collConcatLen, []irNode{
				ln, irNewLen(pos, fn.Dcl[1]),
			})),
			irNewAssign(pos, dst, makeSlice(total)),
			copyInto(dst, fn.Dcl[0]),
			copyInto(irNewSliceExpr(pos, dst, ln, nil), fn.Dcl[1]),
			irNewReturn(pos, []irNode{dst}),
		}
	case "tynel.collections.array_slice":
		n := newLocal("n", intType)
		from := newLocal("from", intType)
		to := newLocal("to", intType)
		dst := newLocal("dst", sliceType)
		body = []irNode{
			irNewAssign(pos, n, irNewLen(pos, fn.Dcl[0])),
			irNewAssign(pos, from, irNewCall(pos, s.collSliceFrom, []irNode{n, fn.Dcl[1]})),
			irNewAssign(pos, to, irNewCall(pos, s.collSliceTo, []irNode{n, from, fn.Dcl[2]})),
			irNewAssign(pos, dst, makeSlice(irNewBinary(pos, irOpSub, to, from))),
			copyInto(dst, irNewSliceExpr(pos, fn.Dcl[0], from, to)),
			irNewReturn(pos, []irNode{dst}),
		}
	case "tynel.collections.array_slice_from":
		n := newLocal("n", intType)
		from := newLocal("from", intType)
		dst := newLocal("dst", sliceType)
		body = []irNode{
			irNewAssign(pos, n, irNewLen(pos, fn.Dcl[0])),
			irNewAssign(pos, from, irNewCall(pos, s.collSliceFrom, []irNode{n, fn.Dcl[1]})),
			irNewAssign(pos, dst, makeSlice(irNewBinary(pos, irOpSub, n, from))),
			copyInto(dst, irNewSliceExpr(pos, fn.Dcl[0], from, n)),
			irNewReturn(pos, []irNode{dst}),
		}
	case "tynel.collections.array_sort":
		n := newLocal("n", intType)
		xs := newLocal("xs", sliceType)
		cmp := newLocal("cmp", cmpFuncType)
		body = []irNode{
			irNewAssign(pos, n, irNewLen(pos, fn.Dcl[0])),
			irNewDecl(pos, xs),
			irNewAssign(pos, xs, makeSlice(n)),
			copyInto(xs, fn.Dcl[0]),
			irNewDecl(pos, cmp),
			irNewAssign(pos, cmp, fn.Dcl[1]),
			buildStableSortCall(xs, cmp),
			irNewReturn(pos, []irNode{xs}),
		}
	}

	fn.Body = body
	s.collFuncs[cacheKey] = fn
	s.collOrder = append(s.collOrder, fn)
	return fn, nil
}
