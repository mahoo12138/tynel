//go:build tynelgc

package tynel

import (
	"fmt"
	"strings"
)

// netAsyncSupportMap 列出由 netAsyncHelper 生成异步 Promise 包装器的 @tynel/net 原生绑定。
var netAsyncSupportMap = map[string]string{
	"tynel.net.dns_lookup":         "tynelNetDnsLookup",
	"tynel.net.tcp_listen":         "tynelNetTcpListen",
	"tynel.net.tcp_accept":         "tynelNetTcpAccept",
	"tynel.net.tcp_listener_close": "tynelNetTcpListenerClose",
	"tynel.net.tcp_connect":        "tynelNetTcpConnect",
	"tynel.net.tls_connect":        "tynelNetTlsConnect",
	"tynel.net.tcp_read":           "tynelNetTcpRead",
	"tynel.net.tcp_write":          "tynelNetTcpWrite",
	"tynel.net.tcp_close":          "tynelNetTcpClose",
}

// netAsyncHelper 为 @tynel/net 异步绑定生成静态类型 Go IR 包装函数：
// 在外层函数捕获参数后，通过 tynelPromiseGo 启动异步任务，在闭包内调用底层
// netpoller 阻塞原语并按 NIR 对象布局构造 NetResult<T> / NetStatus / NetReadResult。
func (s *supportSymbols) netAsyncHelper(target *irPkg, nativeID string, paramObjID, resultPromiseID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("net#%s#p%d#r%d", nativeID, paramObjID, resultPromiseID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	supportSym, ok := s.netNatives[nativeID]
	if !ok {
		return nil, fmt.Errorf("未知的网络原生绑定 %q", nativeID)
	}
	pDef, ok := s.defs[int(resultPromiseID)]
	if !ok || pDef.Kind != "promise" {
		return nil, fmt.Errorf("原生绑定 %q 的返回类型 id %d 不是 promise", nativeID, resultPromiseID)
	}
	resInfo, err := s.object(pDef.Element)
	if err != nil {
		return nil, fmt.Errorf("原生绑定 %q 的 Promise 结果对象：%w", nativeID, err)
	}
	var paramInfo *objectInfo
	if paramObjID != 0 {
		paramInfo, err = s.object(paramObjID)
		if err != nil {
			return nil, fmt.Errorf("原生绑定 %q 的参数对象：%w", nativeID, err)
		}
	}

	strType := s.stringType
	boolType := irTypeBool()
	floatType := irTypeFloat64()
	strSliceType := irNewSlice(strType)
	bytesPtrType := irNewPtr(s.bytesType)

	var paramTypes []*irType
	switch nativeID {
	case "tynel.net.dns_lookup", "tynel.net.tcp_listen":
		paramTypes = []*irType{strType}
	case "tynel.net.tcp_accept", "tynel.net.tcp_listener_close", "tynel.net.tcp_close":
		paramTypes = []*irType{paramInfo.ptrType}
	case "tynel.net.tcp_connect":
		paramTypes = []*irType{strType, floatType}
	case "tynel.net.tls_connect":
		paramTypes = []*irType{strType, strType, boolType, floatType}
	case "tynel.net.tcp_read":
		paramTypes = []*irType{paramInfo.ptrType, floatType}
	case "tynel.net.tcp_write":
		paramTypes = []*irType{paramInfo.ptrType, bytesPtrType}
	default:
		return nil, fmt.Errorf("未支持的网络原生包装 %q", nativeID)
	}

	shortOp := strings.NewReplacer(".", "_", "-", "_").Replace(nativeID)
	fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_net_%s$p%d$r%d", shortOp, paramObjID, resultPromiseID), paramTypes, []*irType{s.promisePtrType}, pos)
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)

	cloSig := irNewSignature(nil, []*irField{irNewField(pos, nil, irTypeAny())})
	clo := irNewClosureFunc(pos, cloSig, fn, target)

	capArgs := make([]irNode, len(paramTypes))
	for i := range paramTypes {
		capArgs[i] = irNewClosureVar(pos, clo, fn.Dcl[i])
	}

	localSeq := 0
	newLocal := func(name string, t *irType) *irName {
		localSeq++
		return irNewLocal(clo, pos, irNewLocalSym(fmt.Sprintf("_%s_%d", name, localSeq)), t)
	}
	dotField := func(obj irNode, oi *objectInfo, name string) (irNode, error) {
		fsym, ok := oi.fields[name]
		if !ok {
			return nil, fmt.Errorf("%s 对象缺少字段 %q", nativeID, name)
		}
		return irNewSelector(pos, obj, fsym), nil
	}
	assignFields := func(obj irNode, oi *objectInfo, pairs []struct {
		name string
		val  irNode
	}) ([]irNode, error) {
		stmts := make([]irNode, 0, len(pairs))
		for _, pair := range pairs {
			sel, err := dotField(obj, oi, pair.name)
			if err != nil {
				return nil, err
			}
			stmts = append(stmts, irNewAssign(pos, sel, pair.val))
		}
		return stmts, nil
	}

	callArgs := capArgs
	if paramInfo != nil {
		idSel, err := dotField(capArgs[0], paramInfo, "_id")
		if err != nil {
			return nil, err
		}
		callArgs = make([]irNode, len(capArgs))
		callArgs[0] = idSel
		copy(callArgs[1:], capArgs[1:])
	}

	type retSlot struct {
		name string
		typ  *irType
	}
	var slots []retSlot
	switch nativeID {
	case "tynel.net.dns_lookup":
		slots = []retSlot{{"ok", boolType}, {"addrs", strSliceType}, {"err", strType}}
	case "tynel.net.tcp_listen":
		slots = []retSlot{{"ok", boolType}, {"id", floatType}, {"addr", strType}, {"err", strType}}
	case "tynel.net.tcp_accept", "tynel.net.tcp_connect", "tynel.net.tls_connect":
		slots = []retSlot{{"ok", boolType}, {"id", floatType}, {"local", strType}, {"remote", strType}, {"err", strType}}
	case "tynel.net.tcp_listener_close", "tynel.net.tcp_close":
		slots = []retSlot{{"ok", boolType}, {"err", strType}}
	case "tynel.net.tcp_read":
		slots = []retSlot{{"ok", boolType}, {"data", bytesPtrType}, {"eof", boolType}, {"err", strType}}
	case "tynel.net.tcp_write":
		slots = []retSlot{{"ok", boolType}, {"n", floatType}, {"err", strType}}
	}

	vars := make([]*irName, len(slots))
	lhs := make([]irNode, len(slots))
	var cloBody []irNode
	for i, sl := range slots {
		v := newLocal(sl.name, sl.typ)
		vars[i] = v
		lhs[i] = v
		cloBody = append(cloBody, irNewDecl(pos, v))
	}
	cloBody = append(cloBody, irNewAssignMulti(pos, lhs, irNewCall(pos, supportSym, callArgs)))

	res := newLocal("res", resInfo.ptrType)
	cloBody = append(cloBody, irNewDecl(pos, res), irNewAssign(pos, res, irNewAlloc(pos, resInfo.structType)))

	switch nativeID {
	case "tynel.net.dns_lookup", "tynel.net.tcp_write":
		assigns, err := assignFields(res, resInfo, []struct {
			name string
			val  irNode
		}{
			{"ok", vars[0]}, {"value", vars[1]}, {"error", vars[2]},
		})
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, assigns...)

	case "tynel.net.tcp_listener_close", "tynel.net.tcp_close":
		assigns, err := assignFields(res, resInfo, []struct {
			name string
			val  irNode
		}{
			{"ok", vars[0]}, {"error", vars[1]},
		})
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, assigns...)

	case "tynel.net.tcp_read":
		assigns, err := assignFields(res, resInfo, []struct {
			name string
			val  irNode
		}{
			{"ok", vars[0]}, {"data", vars[1]}, {"eof", vars[2]}, {"error", vars[3]},
		})
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, assigns...)

	case "tynel.net.tcp_listen":
		valType, ok := resInfo.fieldTypes["value"]
		if !ok {
			return nil, fmt.Errorf("%s 返回对象缺少 value 字段", nativeID)
		}
		lnInfo, ok := s.byPointer[valType]
		if !ok {
			return nil, fmt.Errorf("%s 的 value 字段不是已知对象类型", nativeID)
		}
		lnObj := newLocal("ln", lnInfo.ptrType)
		cloBody = append(cloBody, irNewDecl(pos, lnObj), irNewAssign(pos, lnObj, irNewAlloc(pos, lnInfo.structType)))
		lnAssigns, err := assignFields(lnObj, lnInfo, []struct {
			name string
			val  irNode
		}{
			{"_tcpListenerBrand", irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "tcp-listener")})},
			{"_id", vars[1]},
			{"addr", vars[2]},
		})
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, lnAssigns...)
		resAssigns, err := assignFields(res, resInfo, []struct {
			name string
			val  irNode
		}{
			{"ok", vars[0]}, {"value", lnObj}, {"error", vars[3]},
		})
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, resAssigns...)

	case "tynel.net.tcp_accept", "tynel.net.tcp_connect", "tynel.net.tls_connect":
		valType, ok := resInfo.fieldTypes["value"]
		if !ok {
			return nil, fmt.Errorf("%s 返回对象缺少 value 字段", nativeID)
		}
		cInfo, ok := s.byPointer[valType]
		if !ok {
			return nil, fmt.Errorf("%s 的 value 字段不是已知对象类型", nativeID)
		}
		cObj := newLocal("conn", cInfo.ptrType)
		cloBody = append(cloBody, irNewDecl(pos, cObj), irNewAssign(pos, cObj, irNewAlloc(pos, cInfo.structType)))
		cAssigns, err := assignFields(cObj, cInfo, []struct {
			name string
			val  irNode
		}{
			{"_tcpConnBrand", irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "tcp-conn")})},
			{"_id", vars[1]},
			{"localAddr", vars[2]},
			{"remoteAddr", vars[3]},
		})
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, cAssigns...)
		resAssigns, err := assignFields(res, resInfo, []struct {
			name string
			val  irNode
		}{
			{"ok", vars[0]}, {"value", cObj}, {"error", vars[4]},
		})
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, resAssigns...)
	}

	cloBody = append(cloBody, irNewReturn(pos, []irNode{res}))
	clo.Body = cloBody
	cloExpr := irTypecheckClosure(clo)

	fn.Body = []irNode{
		irNewReturn(pos, []irNode{irNewCall(pos, s.promiseGo, []irNode{cloExpr})}),
	}
	return fn, nil
}
