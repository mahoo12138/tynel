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
	"tynel.net.http_fetch":         "tynelNetHttpFetch",
	"tynel.net.http_get":           "tynelNetHttpGet",
	"tynel.net.http_post":          "tynelNetHttpPost",
	"tynel.net.http_serve":         "tynelNetHttpServe",
	"tynel.net.http_server_close":  "tynelNetHttpServerClose",
}

// netAsyncHelper 为 @tynel/net 异步绑定生成静态类型 Go IR 包装函数：
// 在外层函数捕获参数后，通过 tynelPromiseGo 启动异步任务，在闭包内调用底层
// netpoller 阻塞原语并按 NIR 对象布局构造 NetResult<T> / NetStatus / NetReadResult。
func (s *supportSymbols) netAsyncHelper(target *irPkg, nativeID string, paramTypeID, resultPromiseID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("net#%s#p%d#r%d", nativeID, paramTypeID, resultPromiseID)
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

	strType := s.stringType
	boolType := irTypeBool()
	floatType := irTypeFloat64()
	strSliceType := irNewSlice(strType)
	bytesPtrType := irNewPtr(s.bytesType)

	var (
		paramInfo       *objectInfo
		handlerFnType   *irType
		srvReqInfo      *objectInfo
		srvRespInfo     *objectInfo
	)
	if nativeID == "tynel.net.http_serve" {
		fnDef, ok := s.defs[int(paramTypeID)]
		if !ok || fnDef.Kind != "function" || len(fnDef.Params) != 1 {
			return nil, fmt.Errorf("http_serve 处理器类型 id %d 不是单参数函数", paramTypeID)
		}
		handlerFnType, err = s.typeFor(paramTypeID)
		if err != nil {
			return nil, err
		}
		srvReqInfo, err = s.object(fnDef.Params[0])
		if err != nil {
			return nil, err
		}
		rpDef, ok := s.defs[int(fnDef.Result)]
		if !ok || rpDef.Kind != "promise" {
			return nil, fmt.Errorf("http_serve 处理器返回类型 id %d 不是 promise", fnDef.Result)
		}
		srvRespInfo, err = s.object(rpDef.Element)
		if err != nil {
			return nil, err
		}
	} else if paramTypeID != 0 {
		paramInfo, err = s.object(paramTypeID)
		if err != nil {
			return nil, fmt.Errorf("原生绑定 %q 的参数对象：%w", nativeID, err)
		}
	}

	var paramTypes []*irType
	switch nativeID {
	case "tynel.net.dns_lookup", "tynel.net.tcp_listen":
		paramTypes = []*irType{strType}
	case "tynel.net.tcp_accept", "tynel.net.tcp_listener_close", "tynel.net.tcp_close", "tynel.net.http_server_close", "tynel.net.http_fetch":
		paramTypes = []*irType{paramInfo.ptrType}
	case "tynel.net.tcp_connect", "tynel.net.http_get":
		paramTypes = []*irType{strType, floatType}
	case "tynel.net.http_post":
		paramTypes = []*irType{strType, strType, strType, floatType}
	case "tynel.net.tls_connect":
		paramTypes = []*irType{strType, strType, boolType, floatType}
	case "tynel.net.tcp_read":
		paramTypes = []*irType{paramInfo.ptrType, floatType}
	case "tynel.net.tcp_write":
		paramTypes = []*irType{paramInfo.ptrType, bytesPtrType}
	case "tynel.net.http_serve":
		paramTypes = []*irType{strType, handlerFnType}
	default:
		return nil, fmt.Errorf("未支持的网络原生包装 %q", nativeID)
	}

	shortOp := strings.NewReplacer(".", "_", "-", "_").Replace(nativeID)
	fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_net_%s$p%d$r%d", shortOp, paramTypeID, resultPromiseID), paramTypes, []*irType{s.promisePtrType}, pos)
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)

	cloSig := irNewSignature(nil, []*irField{irNewField(pos, nil, irTypeAny())})
	clo := irNewClosureFunc(pos, cloSig, fn, target)

	capArgs := make([]irNode, len(paramTypes))
	for i := range paramTypes {
		capArgs[i] = irNewClosureVar(pos, clo, fn.Dcl[i])
	}

	localSeq := 0
	newLocalIn := func(owner *irFunc, name string, t *irType) *irName {
		localSeq++
		return irNewLocal(owner, pos, irNewLocalSym(fmt.Sprintf("_%s_%d", name, localSeq)), t)
	}
	newLocal := func(name string, t *irType) *irName {
		return newLocalIn(clo, name, t)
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

	// 辅助：把 []HttpHeader 拆解为平行 (names, vals []tynelString)
	buildFlattenHeaders := func(owner *irFunc, hdrSlice irNode, hdrInfo *objectInfo) ([]irNode, *irName, *irName, error) {
		n := newLocalIn(owner, "hn", irTypeInt())
		names := newLocalIn(owner, "hnames", strSliceType)
		vals := newLocalIn(owner, "hvals", strSliceType)
		idx := newLocalIn(owner, "hi", irTypeInt())
		item := newLocalIn(owner, "hitem", hdrInfo.ptrType)
		nSel, err := dotField(item, hdrInfo, "name")
		if err != nil {
			return nil, nil, nil, err
		}
		vSel, err := dotField(item, hdrInfo, "value")
		if err != nil {
			return nil, nil, nil, err
		}
		stmts := []irNode{
			irNewDecl(pos, n),
			irNewAssign(pos, n, irNewLen(pos, hdrSlice)),
			irNewDecl(pos, names),
			irNewAssign(pos, names, irNewMakeSlice(pos, strSliceType, n)),
			irNewDecl(pos, vals),
			irNewAssign(pos, vals, irNewMakeSlice(pos, strSliceType, n)),
			irNewDecl(pos, idx),
			irNewAssign(pos, idx, irLitInt(pos, 0)),
			irNewDecl(pos, item),
			irNewFor(pos, []irNode{
				irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, idx, n)), []irNode{irNewBreak(pos, nil)}, nil),
				irNewAssign(pos, item, irNewIndex(pos, hdrSlice, idx)),
				irNewAssign(pos, irNewIndex(pos, names, idx), nSel),
				irNewAssign(pos, irNewIndex(pos, vals, idx), vSel),
				irNewAssign(pos, idx, irNewBinary(pos, irOpAdd, idx, irLitInt(pos, 1))),
			}, nil),
		}
		return stmts, names, vals, nil
	}

	// 辅助：把平行 (names, vals []tynelString) 组装为 []*HttpHeader
	buildPackHeaders := func(owner *irFunc, namesV, valsV irNode, hdrSliceType *irType, hdrInfo *objectInfo) ([]irNode, *irName, error) {
		n := newLocalIn(owner, "phn", irTypeInt())
		out := newLocalIn(owner, "phout", hdrSliceType)
		idx := newLocalIn(owner, "phi", irTypeInt())
		item := newLocalIn(owner, "phitem", hdrInfo.ptrType)
		nSel, err := dotField(item, hdrInfo, "name")
		if err != nil {
			return nil, nil, err
		}
		vSel, err := dotField(item, hdrInfo, "value")
		if err != nil {
			return nil, nil, err
		}
		stmts := []irNode{
			irNewDecl(pos, n),
			irNewAssign(pos, n, irNewLen(pos, namesV)),
			irNewDecl(pos, out),
			irNewAssign(pos, out, irNewMakeSlice(pos, hdrSliceType, n)),
			irNewDecl(pos, idx),
			irNewAssign(pos, idx, irLitInt(pos, 0)),
			irNewDecl(pos, item),
			irNewFor(pos, []irNode{
				irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, idx, n)), []irNode{irNewBreak(pos, nil)}, nil),
				irNewAssign(pos, item, irNewAlloc(pos, hdrInfo.structType)),
				irNewAssign(pos, nSel, irNewIndex(pos, namesV, idx)),
				irNewAssign(pos, vSel, irNewIndex(pos, valsV, idx)),
				irNewAssign(pos, irNewIndex(pos, out, idx), item),
				irNewAssign(pos, idx, irNewBinary(pos, irOpAdd, idx, irLitInt(pos, 1))),
			}, nil),
		}
		return stmts, out, nil
	}

	var cloBody []irNode
	callArgs := capArgs
	if nativeID == "tynel.net.http_fetch" {
		mSel, err := dotField(capArgs[0], paramInfo, "method")
		if err != nil {
			return nil, err
		}
		uSel, err := dotField(capArgs[0], paramInfo, "url")
		if err != nil {
			return nil, err
		}
		hSel, err := dotField(capArgs[0], paramInfo, "headers")
		if err != nil {
			return nil, err
		}
		bSel, err := dotField(capArgs[0], paramInfo, "body")
		if err != nil {
			return nil, err
		}
		tSel, err := dotField(capArgs[0], paramInfo, "timeoutMs")
		if err != nil {
			return nil, err
		}
		hdrSliceT := paramInfo.fieldTypes["headers"]
		hdrInfo, ok := s.byPointer[hdrSliceT.Elem()]
		if !ok {
			return nil, fmt.Errorf("http_fetch.headers 元素不是已知对象类型")
		}
		flatStmts, hnV, hvV, err := buildFlattenHeaders(clo, hSel, hdrInfo)
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, flatStmts...)
		callArgs = []irNode{mSel, uSel, hnV, hvV, bSel, tSel}
	} else if nativeID == "tynel.net.http_serve" {
		// 构造强类型 Go 桥接闭包：
		// func(method, path, rawQuery tynelString, hNames, hVals []tynelString, body tynelString) (float64, []tynelString, []tynelString, tynelString)
		hSig := irNewSignature(
			[]*irField{
				irNewField(pos, irNewLocalSym("m"), strType),
				irNewField(pos, irNewLocalSym("p"), strType),
				irNewField(pos, irNewLocalSym("q"), strType),
				irNewField(pos, irNewLocalSym("hn"), strSliceType),
				irNewField(pos, irNewLocalSym("hv"), strSliceType),
				irNewField(pos, irNewLocalSym("b"), strType),
			},
			[]*irField{
				irNewField(pos, nil, floatType),
				irNewField(pos, nil, strSliceType),
				irNewField(pos, nil, strSliceType),
				irNewField(pos, nil, strType),
			},
		)
		hClo := irNewClosureFunc(pos, hSig, clo, target)
		userHandlerCap := irNewClosureVar(pos, hClo, capArgs[1].(*irName))

		reqHdrSliceT := srvReqInfo.fieldTypes["headers"]
		reqHdrInfo, ok := s.byPointer[reqHdrSliceT.Elem()]
		if !ok {
			return nil, fmt.Errorf("HttpServerRequest.headers 元素不是已知对象类型")
		}
		packStmts, reqHdrsV, err := buildPackHeaders(hClo, hClo.Dcl[3], hClo.Dcl[4], reqHdrSliceT, reqHdrInfo)
		if err != nil {
			return nil, err
		}
		reqObj := newLocalIn(hClo, "sreq", srvReqInfo.ptrType)
		reqAssigns, err := assignFields(reqObj, srvReqInfo, []struct {
			name string
			val  irNode
		}{
			{"method", hClo.Dcl[0]},
			{"path", hClo.Dcl[1]},
			{"rawQuery", hClo.Dcl[2]},
			{"headers", reqHdrsV},
			{"body", hClo.Dcl[5]},
		})
		if err != nil {
			return nil, err
		}
		promV := newLocalIn(hClo, "sprom", s.promisePtrType)
		respObj := newLocalIn(hClo, "sresp", srvRespInfo.ptrType)
		respHdrSliceT := srvRespInfo.fieldTypes["headers"]
		respHdrInfo, ok := s.byPointer[respHdrSliceT.Elem()]
		if !ok {
			return nil, fmt.Errorf("HttpServerResponse.headers 元素不是已知对象类型")
		}
		respStatusSel, err := dotField(respObj, srvRespInfo, "status")
		if err != nil {
			return nil, err
		}
		respHdrsSel, err := dotField(respObj, srvRespInfo, "headers")
		if err != nil {
			return nil, err
		}
		respBodySel, err := dotField(respObj, srvRespInfo, "body")
		if err != nil {
			return nil, err
		}
		flatRespStmts, outHnV, outHvV, err := buildFlattenHeaders(hClo, respHdrsSel, respHdrInfo)
		if err != nil {
			return nil, err
		}

		hBody := append([]irNode{}, packStmts...)
		hBody = append(hBody, irNewDecl(pos, reqObj), irNewAssign(pos, reqObj, irNewAlloc(pos, srvReqInfo.structType)))
		hBody = append(hBody, reqAssigns...)
		hBody = append(hBody,
			irNewDecl(pos, promV),
			irNewAssign(pos, promV, irNewCall(pos, userHandlerCap, []irNode{reqObj})),
			irNewDecl(pos, respObj),
			irNewAssign(pos, respObj, irNewTypeAssert(pos, irNewCall(pos, s.promiseAwait, []irNode{promV}), srvRespInfo.ptrType)),
		)
		hBody = append(hBody, flatRespStmts...)
		hBody = append(hBody, irNewReturn(pos, []irNode{respStatusSel, outHnV, outHvV, respBodySel}))
		hClo.Body = hBody
		hCloExpr := irTypecheckClosure(hClo)
		callArgs = []irNode{capArgs[0], hCloExpr}
	} else if paramInfo != nil {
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
	case "tynel.net.tcp_listen", "tynel.net.http_serve":
		slots = []retSlot{{"ok", boolType}, {"id", floatType}, {"addr", strType}, {"err", strType}}
	case "tynel.net.tcp_accept", "tynel.net.tcp_connect", "tynel.net.tls_connect":
		slots = []retSlot{{"ok", boolType}, {"id", floatType}, {"local", strType}, {"remote", strType}, {"err", strType}}
	case "tynel.net.tcp_listener_close", "tynel.net.tcp_close", "tynel.net.http_server_close":
		slots = []retSlot{{"ok", boolType}, {"err", strType}}
	case "tynel.net.tcp_read":
		slots = []retSlot{{"ok", boolType}, {"data", bytesPtrType}, {"eof", boolType}, {"err", strType}}
	case "tynel.net.tcp_write":
		slots = []retSlot{{"ok", boolType}, {"n", floatType}, {"err", strType}}
	case "tynel.net.http_fetch", "tynel.net.http_get", "tynel.net.http_post":
		slots = []retSlot{
			{"ok", boolType}, {"status", floatType}, {"statusText", strType},
			{"hNames", strSliceType}, {"hVals", strSliceType}, {"body", strType}, {"err", strType},
		}
	}

	vars := make([]*irName, len(slots))
	lhs := make([]irNode, len(slots))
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

	case "tynel.net.tcp_listener_close", "tynel.net.tcp_close", "tynel.net.http_server_close":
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

	case "tynel.net.tcp_listen", "tynel.net.http_serve":
		valType, ok := resInfo.fieldTypes["value"]
		if !ok {
			return nil, fmt.Errorf("%s 返回对象缺少 value 字段", nativeID)
		}
		hInfo, ok := s.byPointer[valType]
		if !ok {
			return nil, fmt.Errorf("%s 的 value 字段不是已知对象类型", nativeID)
		}
		brandField := "_tcpListenerBrand"
		brandVal := "tcp-listener"
		if nativeID == "tynel.net.http_serve" {
			brandField = "_httpServerBrand"
			brandVal = "http-server"
		}
		hObj := newLocal("hobj", hInfo.ptrType)
		cloBody = append(cloBody, irNewDecl(pos, hObj), irNewAssign(pos, hObj, irNewAlloc(pos, hInfo.structType)))
		hAssigns, err := assignFields(hObj, hInfo, []struct {
			name string
			val  irNode
		}{
			{brandField, irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, brandVal)})},
			{"_id", vars[1]},
			{"addr", vars[2]},
		})
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, hAssigns...)
		resAssigns, err := assignFields(res, resInfo, []struct {
			name string
			val  irNode
		}{
			{"ok", vars[0]}, {"value", hObj}, {"error", vars[3]},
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

	case "tynel.net.http_fetch", "tynel.net.http_get", "tynel.net.http_post":
		valType, ok := resInfo.fieldTypes["value"]
		if !ok {
			return nil, fmt.Errorf("%s 返回对象缺少 value 字段", nativeID)
		}
		respInfo, ok := s.byPointer[valType]
		if !ok {
			return nil, fmt.Errorf("%s 的 value 字段不是已知对象类型", nativeID)
		}
		hdrSliceT := respInfo.fieldTypes["headers"]
		hdrInfo, ok := s.byPointer[hdrSliceT.Elem()]
		if !ok {
			return nil, fmt.Errorf("%s.headers 元素不是已知对象类型", nativeID)
		}
		packStmts, hdrsV, err := buildPackHeaders(clo, vars[3], vars[4], hdrSliceT, hdrInfo)
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, packStmts...)
		respObj := newLocal("hresp", respInfo.ptrType)
		cloBody = append(cloBody, irNewDecl(pos, respObj), irNewAssign(pos, respObj, irNewAlloc(pos, respInfo.structType)))
		respAssigns, err := assignFields(respObj, respInfo, []struct {
			name string
			val  irNode
		}{
			{"status", vars[1]},
			{"statusText", vars[2]},
			{"headers", hdrsV},
			{"body", vars[5]},
		})
		if err != nil {
			return nil, err
		}
		cloBody = append(cloBody, respAssigns...)
		resAssigns, err := assignFields(res, resInfo, []struct {
			name string
			val  irNode
		}{
			{"ok", vars[0]}, {"value", respObj}, {"error", vars[6]},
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
