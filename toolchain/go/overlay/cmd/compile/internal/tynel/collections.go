//go:build tynelgc

package tynel

import (
	"fmt"
	"strings"
)

// polymorphicCollectionNatives 列出由 collectionHelper 惰性生成静态 IR 助手的 16 项多态集合原语。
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
	"tynel.collections.array_filled",
	"tynel.collections.array_append",
	"tynel.collections.array_concat",
	"tynel.collections.array_slice",
	"tynel.collections.array_slice_from",
}

// collectionHelper 为多态 @tynel/collections 原生绑定生成或复用对应具体元素的
// 静态类型 Go IR 辅助函数，保持元素指针与切片头对 GC 可见，不经过 any 装箱。
func (s *supportSymbols) collectionHelper(nativeID string, elemID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("%s#%d", nativeID, elemID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	elemType, err := goType(elemID, s)
	if err != nil {
		return nil, fmt.Errorf("集合绑定 %q 的元素类型：%w", nativeID, err)
	}
	sliceType := irNewSlice(elemType)
	floatType := irTypeFloat64()
	intType := irTypeInt()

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
	case "tynel.collections.list_clear":
		paramTypes = []*irType{info.ptrType}
	case "tynel.collections.list_to_array":
		paramTypes, resultType = []*irType{info.ptrType}, sliceType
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
	}

	fn.Body = body
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)
	return fn, nil
}
