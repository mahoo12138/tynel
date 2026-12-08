//go:build tynelgc

package tynel

import "fmt"

// 固定支持文件提供的函数与类型名。
const (
	supportPrintFloat  = "tynelPrintFloat64"
	supportPrintBool   = "tynelPrintBool"
	supportPrintString = "tynelPrintString"
	supportBits        = "tynelNumberFromBits"

	supportStringType        = "tynelString"
	supportStringBuilderType = "tynelStringBuilder"
	supportBytesType         = "tynelBytes"
	supportStringFromUTF8    = "tynelStringFromUTF8"
	supportStringConcat   = "tynelStringConcat"
	supportStringLen      = "tynelStringLen"
	supportStringEqual    = "tynelStringEqual"
	supportNumberToString = "tynelNumberToString"

	supportIndexToInt = "tynelIndexToInt"
	supportBounds     = "tynelCheckBounds"
	supportCheckTag   = "tynelCheckUnionTag"

	supportMod    = "tynelMod"
	supportBitNot = "tynelBitNot"
	supportBitAnd = "tynelBitAnd"
	supportBitOr  = "tynelBitOr"
	supportBitXor = "tynelBitXor"
	supportShl    = "tynelShl"
	supportShr    = "tynelShr"
	supportUshr   = "tynelUshr"

	supportCollCap        = "tynelCollectionCap"
	supportCollCount      = "tynelCollectionCount"
	supportCollIndex      = "tynelCheckCollectionIndex"
	supportCollLast       = "tynelCheckCollectionLastIndex"
	supportCollConcatLen  = "tynelCheckCollectionConcatLen"
	supportCollSliceFrom  = "tynelCollectionSliceStart"
	supportCollSliceTo    = "tynelCollectionSliceEnd"
	supportCollKeyNumber  = "tynelCollectionKeyNumber"
	supportCollNormNumber = "tynelCollectionNormNumberKey"
	supportCollKeyString  = "tynelCollectionKeyString"
	supportCollStableSort = "tynelCollectionStableSort"

	supportJsonValueType  = "tynelJsonValue"
	supportJsonMakeNull   = "tynelJsonMakeNull"
	supportJsonMakeBool   = "tynelJsonMakeBool"
	supportJsonMakeNumber = "tynelJsonMakeNumber"
	supportJsonMakeString = "tynelJsonMakeString"
	supportJsonMakeArray  = "tynelJsonMakeArray"
	supportJsonArraySet   = "tynelJsonArraySet"
	supportJsonMakeObject = "tynelJsonMakeObject"
	supportJsonObjectSet  = "tynelJsonObjectSet"
	supportJsonKind       = "tynelJsonKind"
	supportJsonBool       = "tynelJsonBool"
	supportJsonNum        = "tynelJsonNum"
	supportJsonStr        = "tynelJsonStr"
	supportJsonArrLen     = "tynelJsonArrLen"
	supportJsonArrGet     = "tynelJsonArrGet"
	supportJsonObjLen     = "tynelJsonObjLen"
	supportJsonObjKey     = "tynelJsonObjKey"
	supportJsonObjVal     = "tynelJsonObjVal"

	supportErrorType     = "tynelError"
	supportErrorNew      = "tynelErrorNew"
	supportErrorNewNamed = "tynelErrorNewNamed"
	supportErrorName     = "tynelErrorName"
	supportErrorMessage  = "tynelErrorMessage"
	supportErrorStack    = "tynelErrorStack"
	supportErrorClassID  = "tynelErrorClassID"
	supportErrorAttach   = "tynelErrorAttach"
	supportErrorSetName  = "tynelErrorSetName"
	supportErrorPayload  = "tynelErrorPayload"
	supportErrorThrow    = "tynelErrorThrow"
	supportErrorRunTry   = "tynelErrorRunTry"
	supportErrorRunMain  = "tynelErrorRunMain"

	supportClassMetaType      = "tynelClassMeta"
	supportClassNewMeta       = "tynelClassNewMeta"
	supportClassInstanceOf    = "tynelClassInstanceOf"
	supportClassAbstractError = "tynelClassAbstractError"

	supportPromiseType             = "tynelPromise"
	supportPromiseSettledItemType  = "tynelPromiseSettledItem"
	supportPromiseGo               = "tynelPromiseGo"
	supportPromiseAwait            = "tynelPromiseAwait"
	supportPromiseResolved         = "tynelPromiseResolved"
	supportPromiseRejected         = "tynelPromiseRejected"
	supportPromiseAllRaw           = "tynelPromiseAllRaw"
	supportPromiseRaceRaw          = "tynelPromiseRaceRaw"
	supportPromiseAllSettledRaw    = "tynelPromiseAllSettledRaw"
	supportPromiseSettledFulfilled = "tynelPromiseSettledFulfilled"
	supportPromiseSettledValue     = "tynelPromiseSettledValue"
	supportPromiseSettledReason    = "tynelPromiseSettledReason"
	supportPromiseNew              = "tynelPromiseNew"
	supportPromiseResolve          = "tynelPromiseResolve"
	supportPromiseReject           = "tynelPromiseReject"

	supportAsyncSleepCancellable            = "tynelAsyncSleepCancellable"
	supportAsyncCancelSourceNew             = "tynelAsyncCancelSourceNew"
	supportAsyncCancelSourceCancel          = "tynelAsyncCancelSourceCancel"
	supportAsyncCancelTokenIsCancelled      = "tynelAsyncCancelTokenIsCancelled"
	supportAsyncCancelTokenReason           = "tynelAsyncCancelTokenReason"
	supportAsyncCancelTokenThrowIfCancelled = "tynelAsyncCancelTokenThrowIfCancelled"
	supportAsyncMapConcurrentRaw            = "tynelAsyncMapConcurrentRaw"
	supportAsyncTaskSpawnRaw                = "tynelAsyncTaskSpawnRaw"
	supportAsyncTaskIsDone                  = "tynelAsyncTaskIsDone"
	supportAsyncTaskGroupNew                = "tynelAsyncTaskGroupNew"
	supportAsyncTaskGroupCancel             = "tynelAsyncTaskGroupCancel"
	supportAsyncTaskGroupSpawn              = "tynelAsyncTaskGroupSpawn"
	supportAsyncTaskGroupWait               = "tynelAsyncTaskGroupWait"
	supportAsyncTimerNew                    = "tynelAsyncTimerNew"
	supportAsyncTimerWait                   = "tynelAsyncTimerWait"
	supportAsyncTimerReset                  = "tynelAsyncTimerReset"
	supportAsyncTimerStop                   = "tynelAsyncTimerStop"
	supportAsyncTimerDestroy                = "tynelAsyncTimerDestroy"
	supportAsyncTickerNew                   = "tynelAsyncTickerNew"
	supportAsyncTickerNext                  = "tynelAsyncTickerNext"
	supportAsyncTickerStop                  = "tynelAsyncTickerStop"
	supportAsyncTickerDestroy               = "tynelAsyncTickerDestroy"
	supportAsyncRuntimeStatsRaw             = "tynelAsyncRuntimeStatsRaw"

	supportChannelRecvItemType     = "tynelChannelRecvItem"
	supportSyncChannelNew          = "tynelSyncChannelNew"
	supportSyncChannelSend         = "tynelSyncChannelSend"
	supportSyncChannelTrySend      = "tynelSyncChannelTrySend"
	supportSyncChannelRecvRaw      = "tynelSyncChannelRecvRaw"
	supportSyncChannelRecvOk       = "tynelSyncChannelRecvOk"
	supportSyncChannelRecvClosed   = "tynelSyncChannelRecvClosed"
	supportSyncChannelRecvValue    = "tynelSyncChannelRecvValue"
	supportSyncChannelTryRecv      = "tynelSyncChannelTryRecv"
	supportSyncChannelClose        = "tynelSyncChannelClose"
	supportSyncChannelDestroy      = "tynelSyncChannelDestroy"
	supportSyncChannelIsClosed     = "tynelSyncChannelIsClosed"
	supportSyncChannelLen          = "tynelSyncChannelLen"
	supportSyncChannelCap          = "tynelSyncChannelCap"
	supportSyncSelectCaseRecvRaw   = "tynelSyncSelectCaseRecvRaw"
	supportSyncSelectCaseSendRaw   = "tynelSyncSelectCaseSendRaw"
	supportSyncSelectCaseTimeoutRaw = "tynelSyncSelectCaseTimeoutRaw"
	supportSyncSelectWait          = "tynelSyncSelectWait"
	supportSyncSelectTry           = "tynelSyncSelectTry"
	supportSyncMutexNew            = "tynelSyncMutexNew"
	supportSyncMutexLock           = "tynelSyncMutexLock"
	supportSyncMutexTryLock        = "tynelSyncMutexTryLock"
	supportSyncMutexUnlock         = "tynelSyncMutexUnlock"
	supportSyncMutexDestroy        = "tynelSyncMutexDestroy"
	supportSyncRWMutexNew          = "tynelSyncRWMutexNew"
	supportSyncRWMutexRLock        = "tynelSyncRWMutexRLock"
	supportSyncRWMutexTryRLock     = "tynelSyncRWMutexTryRLock"
	supportSyncRWMutexRUnlock      = "tynelSyncRWMutexRUnlock"
	supportSyncRWMutexLock         = "tynelSyncRWMutexLock"
	supportSyncRWMutexTryLock      = "tynelSyncRWMutexTryLock"
	supportSyncRWMutexUnlock       = "tynelSyncRWMutexUnlock"
	supportSyncRWMutexDestroy      = "tynelSyncRWMutexDestroy"
	supportSyncWaitGroupNew        = "tynelSyncWaitGroupNew"
	supportSyncWaitGroupAdd        = "tynelSyncWaitGroupAdd"
	supportSyncWaitGroupDone       = "tynelSyncWaitGroupDone"
	supportSyncWaitGroupWait       = "tynelSyncWaitGroupWait"
	supportSyncWaitGroupDestroy    = "tynelSyncWaitGroupDestroy"
	supportSyncOnceNew             = "tynelSyncOnceNew"
	supportSyncOnceDo              = "tynelSyncOnceDo"
	supportSyncOnceIsDone          = "tynelSyncOnceIsDone"
	supportSyncOnceDestroy         = "tynelSyncOnceDestroy"
	supportSyncSemaphoreNew        = "tynelSyncSemaphoreNew"
	supportSyncSemaphoreAcquire    = "tynelSyncSemaphoreAcquire"
	supportSyncSemaphoreTryAcquire = "tynelSyncSemaphoreTryAcquire"
	supportSyncSemaphoreRelease    = "tynelSyncSemaphoreRelease"
	supportSyncSemaphoreAvailable  = "tynelSyncSemaphoreAvailable"
	supportSyncSemaphoreDestroy    = "tynelSyncSemaphoreDestroy"
	supportSyncCondNew             = "tynelSyncCondNew"
	supportSyncCondWait            = "tynelSyncCondWait"
	supportSyncCondSignal          = "tynelSyncCondSignal"
	supportSyncCondBroadcast       = "tynelSyncCondBroadcast"
	supportSyncCondDestroy         = "tynelSyncCondDestroy"
	supportSyncAtomicIntNew        = "tynelSyncAtomicIntNew"
	supportSyncAtomicIntLoad       = "tynelSyncAtomicIntLoad"
	supportSyncAtomicIntStore      = "tynelSyncAtomicIntStore"
	supportSyncAtomicIntAdd        = "tynelSyncAtomicIntAdd"
	supportSyncAtomicIntSwap       = "tynelSyncAtomicIntSwap"
	supportSyncAtomicIntCAS        = "tynelSyncAtomicIntCAS"
	supportSyncAtomicIntDestroy    = "tynelSyncAtomicIntDestroy"
	supportSyncAtomicBoolNew       = "tynelSyncAtomicBoolNew"
	supportSyncAtomicBoolLoad      = "tynelSyncAtomicBoolLoad"
	supportSyncAtomicBoolStore     = "tynelSyncAtomicBoolStore"
	supportSyncAtomicBoolSwap      = "tynelSyncAtomicBoolSwap"
	supportSyncAtomicBoolCAS       = "tynelSyncAtomicBoolCAS"
	supportSyncAtomicBoolDestroy   = "tynelSyncAtomicBoolDestroy"
)

// supportSymbols 是固定支持文件里的类型和函数。签名与打印目标都从这里取，
// 后端不假设 Go 类型的内存布局，只使用支持文件声明的名字。
type supportSymbols struct {
	printFloat    *irName
	printBool     *irName
	printString   *irName
	bits          *irName
	fromUTF8      *irName
	concat        *irName
	length         *irName
	equal          *irName
	numberToString *irName
	indexToInt    *irName
	bounds        *irName
	checkTag      *irName
	mod           *irName
	bitNot        *irName
	bitAnd        *irName
	bitOr         *irName
	bitXor        *irName
	shl           *irName
	shr           *irName
	ushr          *irName
	collCap        *irName
	collCount      *irName
	collIndex      *irName
	collLast       *irName
	collConcatLen  *irName
	collSliceFrom  *irName
	collSliceTo    *irName
	collKeyNumber  *irName
	collNormNumber *irName
	collKeyString  *irName
	collStableSort *irName
	natives        map[string]*irName
	objectNatives     map[string]*irName
	netNatives        map[string]*irName
	stringType        *irType
	stringBuilderType *irType
	bytesType         *irType
	jsonValueType     *irType
	jsonMakeNull      *irName
	jsonMakeBool      *irName
	jsonMakeNumber    *irName
	jsonMakeString    *irName
	jsonMakeArray     *irName
	jsonArraySet      *irName
	jsonMakeObject    *irName
	jsonObjectSet     *irName
	jsonKind          *irName
	jsonBool          *irName
	jsonNum           *irName
	jsonStr           *irName
	jsonArrLen        *irName
	jsonArrGet        *irName
	jsonObjLen        *irName
	jsonObjKey        *irName
	jsonObjVal        *irName
	errorType         *irType
	errorPtrType      *irType
	errorNew          *irName
	errorNewNamed     *irName
	errorName         *irName
	errorMessage      *irName
	errorStack        *irName
	errorClassID      *irName
	errorAttach       *irName
	errorSetName      *irName
	errorPayload      *irName
	errorThrow              *irName
	errorRunTry             *irName
	errorRunMain            *irName
	classMetaType           *irType
	classMetaPtrType        *irType
	classNewMeta            *irName
	classInstanceOf         *irName
	classAbstractError      *irName
	promiseType             *irType
	promisePtrType          *irType
	promiseSettledItemType  *irType
	promiseGo               *irName
	promiseAwait            *irName
	promiseResolved         *irName
	promiseRejected         *irName
	promiseAllRaw           *irName
	promiseRaceRaw          *irName
	promiseAllSettledRaw    *irName
	promiseSettledFulfilled      *irName
	promiseSettledValue          *irName
	promiseSettledReason         *irName
	promiseNew                   *irName
	promiseResolve               *irName
	promiseReject                *irName
	asyncSleepCancellable        *irName
	asyncCancelSourceNew         *irName
	asyncCancelSourceCancel      *irName
	asyncCancelTokenIsCancelled  *irName
	asyncCancelTokenReason       *irName
	asyncCancelTokenThrowIfCanc  *irName
	asyncMapConcurrentRaw        *irName
	asyncTaskSpawnRaw            *irName
	asyncTaskIsDone              *irName
	asyncTaskGroupNew            *irName
	asyncTaskGroupCancel         *irName
	asyncTaskGroupSpawn          *irName
	asyncTaskGroupWait           *irName
	asyncTimerNew                *irName
	asyncTimerWait               *irName
	asyncTimerReset              *irName
	asyncTimerStop               *irName
	asyncTimerDestroy            *irName
	asyncTickerNew               *irName
	asyncTickerNext              *irName
	asyncTickerStop              *irName
	asyncTickerDestroy           *irName
	asyncRuntimeStatsRaw         *irName
	channelRecvItemType          *irType
	syncChannelNew               *irName
	syncChannelSend              *irName
	syncChannelTrySend           *irName
	syncChannelRecvRaw           *irName
	syncChannelRecvOk            *irName
	syncChannelRecvClosed        *irName
	syncChannelRecvValue         *irName
	syncChannelTryRecv           *irName
	syncChannelClose             *irName
	syncChannelDestroy           *irName
	syncChannelIsClosed          *irName
	syncChannelLen               *irName
	syncChannelCap               *irName
	syncSelectCaseRecvRaw        *irName
	syncSelectCaseSendRaw        *irName
	syncSelectCaseTimeoutRaw     *irName
	syncSelectWait               *irName
	syncSelectTry                *irName
	syncMutexNew                 *irName
	syncMutexLock                *irName
	syncMutexTryLock             *irName
	syncMutexUnlock              *irName
	syncMutexDestroy             *irName
	syncRWMutexNew               *irName
	syncRWMutexRLock             *irName
	syncRWMutexTryRLock          *irName
	syncRWMutexRUnlock           *irName
	syncRWMutexLock              *irName
	syncRWMutexTryLock           *irName
	syncRWMutexUnlock            *irName
	syncRWMutexDestroy           *irName
	syncWaitGroupNew             *irName
	syncWaitGroupAdd             *irName
	syncWaitGroupDone            *irName
	syncWaitGroupWait            *irName
	syncWaitGroupDestroy         *irName
	syncOnceNew                  *irName
	syncOnceDo                   *irName
	syncOnceIsDone               *irName
	syncOnceDestroy              *irName
	syncSemaphoreNew             *irName
	syncSemaphoreAcquire         *irName
	syncSemaphoreTryAcquire      *irName
	syncSemaphoreRelease         *irName
	syncSemaphoreAvailable       *irName
	syncSemaphoreDestroy         *irName
	syncCondNew                  *irName
	syncCondWait                 *irName
	syncCondSignal               *irName
	syncCondBroadcast            *irName
	syncCondDestroy              *irName
	syncAtomicIntNew             *irName
	syncAtomicIntLoad            *irName
	syncAtomicIntStore           *irName
	syncAtomicIntAdd             *irName
	syncAtomicIntSwap            *irName
	syncAtomicIntCAS             *irName
	syncAtomicIntDestroy         *irName
	syncAtomicBoolNew            *irName
	syncAtomicBoolLoad           *irName
	syncAtomicBoolStore          *irName
	syncAtomicBoolSwap           *irName
	syncAtomicBoolCAS            *irName
	syncAtomicBoolDestroy        *irName
	defs           map[int]typeDef
	objects        map[int]*objectInfo
	byPointer      map[*irType]*objectInfo
	tuples         map[int]*tupleInfo
	tupleByPtr     map[*irType]*tupleInfo
	unions         map[int]*unionInfo
	unionByPtr     map[*irType]*unionInfo
	lists          map[int]*listInfo
	listByElem     map[int]*listInfo
	maps           map[int]*mapInfo
	mapByKeyElem   map[mapKeyElem]*mapInfo
	sets           map[int]*setInfo
	setByElem      map[int]*setInfo
	collFuncs      map[string]*irFunc
	collOrder      []*irFunc
	funcTypes      map[int]*irType
	ctors          map[int]*ctorInfo
	ctorByPtr      map[*irType]*ctorInfo
	building       map[int]bool
}

type mapKeyElem struct {
	keyID  int
	elemID int
}

// mapInfo 是有序哈希表 Map<K, V> 在 Go 类型系统里的静态布局：
// index 为 map[goKeyType]int，keys/vals/alive 维护插入顺序与删除墓碑，size 记录存活条目数。
type mapInfo struct {
	id             int
	keyID          int
	elemID         int
	structType     *irType
	ptrType        *irType
	goKeyType      *irType
	mapType        *irType
	keyType        *irType
	valType        *irType
	keysSliceType  *irType
	valsSliceType  *irType
	aliveSliceType *irType
	indexField     *irSym
	keysField      *irSym
	valsField      *irSym
	aliveField     *irSym
	sizeField      *irSym
}

// setInfo 是有序哈希集合 Set<T> 在 Go 类型系统里的静态布局。
type setInfo struct {
	id             int
	elemID         int
	structType     *irType
	ptrType        *irType
	goKeyType      *irType
	mapType        *irType
	elemType       *irType
	keysSliceType  *irType
	aliveSliceType *irType
	indexField     *irSym
	keysField      *irSym
	aliveField     *irSym
	sizeField      *irSym
}

// listInfo 是动态列表 List<T> 在 Go 类型系统里的引用包装：指向含 Go 切片
// 字段 items 的堆结构体指针，保持元素指针与引用身份对 GC 可见。
type listInfo struct {
	id         int
	elemID     int
	structType *irType
	ptrType    *irType
	sliceType  *irType
	elemType   *irType
	itemsField *irSym
}

// objectInfo 是一个对象形状在 Go 类型系统里的布局。字段按 NIR 类型表里的
// 顺序排列；对象值用指针表示，=== 因此就是指针身份比较。
type objectInfo struct {
	id         int
	structType *irType
	ptrType    *irType
	fields     map[string]*irSym
	fieldTypes map[string]*irType
}

// tupleInfo 是一个定长元组在 Go 类型系统里的布局。字段按位置命名 f0、f1。
type tupleInfo struct {
	id         int
	structType *irType
	ptrType    *irType
	fields     []*irSym
	fieldTypes []*irType
}

// unionInfo 是可空联合在 Go 类型系统里的布局：tag 记录成员位置，非空成员
// 各占一个 payload 字段，保证其中指针字段对 GC 可见。
type unionInfo struct {
	id           int
	structType   *irType
	ptrType      *irType
	tagField     *irSym
	members      []typeID
	tags         map[typeID]int
	payloadField map[typeID]*irSym
	payloadType  map[typeID]*irType
}

func loadSupport(defs []typeDef) (*supportSymbols, error) {
	lookup := func(name string) (*irName, error) {
		def, ok := irLookupSupportName(name)
		if !ok {
			return nil, fmt.Errorf("缺少固定支持声明 %s", name)
		}
		return def, nil
	}
	s := &supportSymbols{
		defs:          make(map[int]typeDef, len(defs)),
		objects:       make(map[int]*objectInfo),
		byPointer:     make(map[*irType]*objectInfo),
		tuples:        make(map[int]*tupleInfo),
		tupleByPtr:    make(map[*irType]*tupleInfo),
		unions:        make(map[int]*unionInfo),
		unionByPtr:    make(map[*irType]*unionInfo),
		lists:         make(map[int]*listInfo),
		listByElem:    make(map[int]*listInfo),
		maps:          make(map[int]*mapInfo),
		mapByKeyElem:  make(map[mapKeyElem]*mapInfo),
		sets:          make(map[int]*setInfo),
		setByElem:     make(map[int]*setInfo),
		collFuncs:     make(map[string]*irFunc),
		funcTypes:     make(map[int]*irType),
		ctors:         make(map[int]*ctorInfo),
		ctorByPtr:     make(map[*irType]*ctorInfo),
		building:      make(map[int]bool),
		natives:       make(map[string]*irName, len(nativeSupportMap)),
		objectNatives: make(map[string]*irName, len(objectNativeSupportMap)),
		netNatives:    make(map[string]*irName, len(netAsyncSupportMap)),
	}
	for _, def := range defs {
		s.defs[def.ID] = def
	}
	var err error
	for _, item := range []struct {
		name string
		dst  **irName
	}{
		{supportPrintFloat, &s.printFloat},
		{supportPrintBool, &s.printBool},
		{supportPrintString, &s.printString},
		{supportBits, &s.bits},
		{supportStringFromUTF8, &s.fromUTF8},
		{supportStringConcat, &s.concat},
		{supportStringLen, &s.length},
		{supportStringEqual, &s.equal},
		{supportNumberToString, &s.numberToString},
		{supportIndexToInt, &s.indexToInt},
		{supportBounds, &s.bounds},
		{supportCheckTag, &s.checkTag},
		{supportMod, &s.mod},
		{supportBitNot, &s.bitNot},
		{supportBitAnd, &s.bitAnd},
		{supportBitOr, &s.bitOr},
		{supportBitXor, &s.bitXor},
		{supportShl, &s.shl},
		{supportShr, &s.shr},
		{supportUshr, &s.ushr},
		{supportCollCap, &s.collCap},
		{supportCollCount, &s.collCount},
		{supportCollIndex, &s.collIndex},
		{supportCollLast, &s.collLast},
		{supportCollConcatLen, &s.collConcatLen},
		{supportCollSliceFrom, &s.collSliceFrom},
		{supportCollSliceTo, &s.collSliceTo},
		{supportCollKeyNumber, &s.collKeyNumber},
		{supportCollNormNumber, &s.collNormNumber},
		{supportCollKeyString, &s.collKeyString},
		{supportCollStableSort, &s.collStableSort},
		{supportJsonMakeNull, &s.jsonMakeNull},
		{supportJsonMakeBool, &s.jsonMakeBool},
		{supportJsonMakeNumber, &s.jsonMakeNumber},
		{supportJsonMakeString, &s.jsonMakeString},
		{supportJsonMakeArray, &s.jsonMakeArray},
		{supportJsonArraySet, &s.jsonArraySet},
		{supportJsonMakeObject, &s.jsonMakeObject},
		{supportJsonObjectSet, &s.jsonObjectSet},
		{supportJsonKind, &s.jsonKind},
		{supportJsonBool, &s.jsonBool},
		{supportJsonNum, &s.jsonNum},
		{supportJsonStr, &s.jsonStr},
		{supportJsonArrLen, &s.jsonArrLen},
		{supportJsonArrGet, &s.jsonArrGet},
		{supportJsonObjLen, &s.jsonObjLen},
		{supportJsonObjKey, &s.jsonObjKey},
		{supportJsonObjVal, &s.jsonObjVal},
		{supportErrorNew, &s.errorNew},
		{supportErrorNewNamed, &s.errorNewNamed},
		{supportErrorName, &s.errorName},
		{supportErrorMessage, &s.errorMessage},
		{supportErrorStack, &s.errorStack},
		{supportErrorClassID, &s.errorClassID},
		{supportErrorAttach, &s.errorAttach},
		{supportErrorSetName, &s.errorSetName},
		{supportErrorPayload, &s.errorPayload},
		{supportErrorThrow, &s.errorThrow},
		{supportErrorRunTry, &s.errorRunTry},
		{supportErrorRunMain, &s.errorRunMain},
		{supportClassNewMeta, &s.classNewMeta},
		{supportClassInstanceOf, &s.classInstanceOf},
		{supportClassAbstractError, &s.classAbstractError},
		{supportPromiseGo, &s.promiseGo},
		{supportPromiseAwait, &s.promiseAwait},
		{supportPromiseResolved, &s.promiseResolved},
		{supportPromiseRejected, &s.promiseRejected},
		{supportPromiseAllRaw, &s.promiseAllRaw},
		{supportPromiseRaceRaw, &s.promiseRaceRaw},
		{supportPromiseAllSettledRaw, &s.promiseAllSettledRaw},
		{supportPromiseSettledFulfilled, &s.promiseSettledFulfilled},
		{supportPromiseSettledValue, &s.promiseSettledValue},
		{supportPromiseSettledReason, &s.promiseSettledReason},
		{supportPromiseNew, &s.promiseNew},
		{supportPromiseResolve, &s.promiseResolve},
		{supportPromiseReject, &s.promiseReject},
		{supportAsyncSleepCancellable, &s.asyncSleepCancellable},
		{supportAsyncCancelSourceNew, &s.asyncCancelSourceNew},
		{supportAsyncCancelSourceCancel, &s.asyncCancelSourceCancel},
		{supportAsyncCancelTokenIsCancelled, &s.asyncCancelTokenIsCancelled},
		{supportAsyncCancelTokenReason, &s.asyncCancelTokenReason},
		{supportAsyncCancelTokenThrowIfCancelled, &s.asyncCancelTokenThrowIfCanc},
		{supportAsyncMapConcurrentRaw, &s.asyncMapConcurrentRaw},
		{supportAsyncTaskSpawnRaw, &s.asyncTaskSpawnRaw},
		{supportAsyncTaskIsDone, &s.asyncTaskIsDone},
		{supportAsyncTaskGroupNew, &s.asyncTaskGroupNew},
		{supportAsyncTaskGroupCancel, &s.asyncTaskGroupCancel},
		{supportAsyncTaskGroupSpawn, &s.asyncTaskGroupSpawn},
		{supportAsyncTaskGroupWait, &s.asyncTaskGroupWait},
		{supportAsyncTimerNew, &s.asyncTimerNew},
		{supportAsyncTimerWait, &s.asyncTimerWait},
		{supportAsyncTimerReset, &s.asyncTimerReset},
		{supportAsyncTimerStop, &s.asyncTimerStop},
		{supportAsyncTimerDestroy, &s.asyncTimerDestroy},
		{supportAsyncTickerNew, &s.asyncTickerNew},
		{supportAsyncTickerNext, &s.asyncTickerNext},
		{supportAsyncTickerStop, &s.asyncTickerStop},
		{supportAsyncTickerDestroy, &s.asyncTickerDestroy},
		{supportAsyncRuntimeStatsRaw, &s.asyncRuntimeStatsRaw},
		{supportSyncChannelNew, &s.syncChannelNew},
		{supportSyncChannelSend, &s.syncChannelSend},
		{supportSyncChannelTrySend, &s.syncChannelTrySend},
		{supportSyncChannelRecvRaw, &s.syncChannelRecvRaw},
		{supportSyncChannelRecvOk, &s.syncChannelRecvOk},
		{supportSyncChannelRecvClosed, &s.syncChannelRecvClosed},
		{supportSyncChannelRecvValue, &s.syncChannelRecvValue},
		{supportSyncChannelTryRecv, &s.syncChannelTryRecv},
		{supportSyncChannelClose, &s.syncChannelClose},
		{supportSyncChannelDestroy, &s.syncChannelDestroy},
		{supportSyncChannelIsClosed, &s.syncChannelIsClosed},
		{supportSyncChannelLen, &s.syncChannelLen},
		{supportSyncChannelCap, &s.syncChannelCap},
		{supportSyncSelectCaseRecvRaw, &s.syncSelectCaseRecvRaw},
		{supportSyncSelectCaseSendRaw, &s.syncSelectCaseSendRaw},
		{supportSyncSelectCaseTimeoutRaw, &s.syncSelectCaseTimeoutRaw},
		{supportSyncSelectWait, &s.syncSelectWait},
		{supportSyncSelectTry, &s.syncSelectTry},
		{supportSyncMutexNew, &s.syncMutexNew},
		{supportSyncMutexLock, &s.syncMutexLock},
		{supportSyncMutexTryLock, &s.syncMutexTryLock},
		{supportSyncMutexUnlock, &s.syncMutexUnlock},
		{supportSyncMutexDestroy, &s.syncMutexDestroy},
		{supportSyncRWMutexNew, &s.syncRWMutexNew},
		{supportSyncRWMutexRLock, &s.syncRWMutexRLock},
		{supportSyncRWMutexTryRLock, &s.syncRWMutexTryRLock},
		{supportSyncRWMutexRUnlock, &s.syncRWMutexRUnlock},
		{supportSyncRWMutexLock, &s.syncRWMutexLock},
		{supportSyncRWMutexTryLock, &s.syncRWMutexTryLock},
		{supportSyncRWMutexUnlock, &s.syncRWMutexUnlock},
		{supportSyncRWMutexDestroy, &s.syncRWMutexDestroy},
		{supportSyncWaitGroupNew, &s.syncWaitGroupNew},
		{supportSyncWaitGroupAdd, &s.syncWaitGroupAdd},
		{supportSyncWaitGroupDone, &s.syncWaitGroupDone},
		{supportSyncWaitGroupWait, &s.syncWaitGroupWait},
		{supportSyncWaitGroupDestroy, &s.syncWaitGroupDestroy},
		{supportSyncOnceNew, &s.syncOnceNew},
		{supportSyncOnceDo, &s.syncOnceDo},
		{supportSyncOnceIsDone, &s.syncOnceIsDone},
		{supportSyncOnceDestroy, &s.syncOnceDestroy},
		{supportSyncSemaphoreNew, &s.syncSemaphoreNew},
		{supportSyncSemaphoreAcquire, &s.syncSemaphoreAcquire},
		{supportSyncSemaphoreTryAcquire, &s.syncSemaphoreTryAcquire},
		{supportSyncSemaphoreRelease, &s.syncSemaphoreRelease},
		{supportSyncSemaphoreAvailable, &s.syncSemaphoreAvailable},
		{supportSyncSemaphoreDestroy, &s.syncSemaphoreDestroy},
		{supportSyncCondNew, &s.syncCondNew},
		{supportSyncCondWait, &s.syncCondWait},
		{supportSyncCondSignal, &s.syncCondSignal},
		{supportSyncCondBroadcast, &s.syncCondBroadcast},
		{supportSyncCondDestroy, &s.syncCondDestroy},
		{supportSyncAtomicIntNew, &s.syncAtomicIntNew},
		{supportSyncAtomicIntLoad, &s.syncAtomicIntLoad},
		{supportSyncAtomicIntStore, &s.syncAtomicIntStore},
		{supportSyncAtomicIntAdd, &s.syncAtomicIntAdd},
		{supportSyncAtomicIntSwap, &s.syncAtomicIntSwap},
		{supportSyncAtomicIntCAS, &s.syncAtomicIntCAS},
		{supportSyncAtomicIntDestroy, &s.syncAtomicIntDestroy},
		{supportSyncAtomicBoolNew, &s.syncAtomicBoolNew},
		{supportSyncAtomicBoolLoad, &s.syncAtomicBoolLoad},
		{supportSyncAtomicBoolStore, &s.syncAtomicBoolStore},
		{supportSyncAtomicBoolSwap, &s.syncAtomicBoolSwap},
		{supportSyncAtomicBoolCAS, &s.syncAtomicBoolCAS},
		{supportSyncAtomicBoolDestroy, &s.syncAtomicBoolDestroy},
	} {
		if *item.dst, err = lookup(item.name); err != nil {
			return nil, err
		}
	}
	for id, fnName := range nativeSupportMap {
		fn, err := lookup(fnName)
		if err != nil {
			return nil, err
		}
		s.natives[id] = fn
	}
	for id, fnName := range objectNativeSupportMap {
		fn, err := lookup(fnName)
		if err != nil {
			return nil, err
		}
		s.objectNatives[id] = fn
	}
	for id, fnName := range netAsyncSupportMap {
		fn, err := lookup(fnName)
		if err != nil {
			return nil, err
		}
		s.netNatives[id] = fn
	}
	typeName, err := lookup(supportStringType)
	if err != nil {
		return nil, err
	}
	s.stringType = typeName.Type()
	if !irIsStructType(s.stringType) {
		return nil, fmt.Errorf("固定支持类型 %s 不是结构体", supportStringType)
	}
	sbTypeName, err := lookup(supportStringBuilderType)
	if err != nil {
		return nil, err
	}
	s.stringBuilderType = sbTypeName.Type()
	if !irIsStructType(s.stringBuilderType) {
		return nil, fmt.Errorf("固定支持类型 %s 不是结构体", supportStringBuilderType)
	}
	bytesTypeName, err := lookup(supportBytesType)
	if err != nil {
		return nil, err
	}
	s.bytesType = bytesTypeName.Type()
	if !irIsStructType(s.bytesType) {
		return nil, fmt.Errorf("固定支持类型 %s 不是结构体", supportBytesType)
	}
	jsonTypeName, err := lookup(supportJsonValueType)
	if err != nil {
		return nil, err
	}
	s.jsonValueType = jsonTypeName.Type()
	if !irIsStructType(s.jsonValueType) {
		return nil, fmt.Errorf("固定支持类型 %s 不是结构体", supportJsonValueType)
	}
	errTypeName, err := lookup(supportErrorType)
	if err != nil {
		return nil, err
	}
	s.errorType = errTypeName.Type()
	if !irIsStructType(s.errorType) {
		return nil, fmt.Errorf("固定支持类型 %s 不是结构体", supportErrorType)
	}
	s.errorPtrType = irNewPtr(s.errorType)
	promTypeName, err := lookup(supportPromiseType)
	if err != nil {
		return nil, err
	}
	s.promiseType = promTypeName.Type()
	if !irIsStructType(s.promiseType) {
		return nil, fmt.Errorf("固定支持类型 %s 不是结构体", supportPromiseType)
	}
	s.promisePtrType = irNewPtr(s.promiseType)
	settledTypeName, err := lookup(supportPromiseSettledItemType)
	if err != nil {
		return nil, err
	}
	s.promiseSettledItemType = settledTypeName.Type()
	if !irIsStructType(s.promiseSettledItemType) {
		return nil, fmt.Errorf("固定支持类型 %s 不是结构体", supportPromiseSettledItemType)
	}
	chanRecvTypeName, err := lookup(supportChannelRecvItemType)
	if err != nil {
		return nil, err
	}
	s.channelRecvItemType = chanRecvTypeName.Type()
	if !irIsStructType(s.channelRecvItemType) {
		return nil, fmt.Errorf("固定支持类型 %s 不是结构体", supportChannelRecvItemType)
	}
	classMetaTypeName, err := lookup(supportClassMetaType)
	if err != nil {
		return nil, err
	}
	s.classMetaType = classMetaTypeName.Type()
	if !irIsStructType(s.classMetaType) {
		return nil, fmt.Errorf("固定支持类型 %s 不是结构体", supportClassMetaType)
	}
	s.classMetaPtrType = irNewPtr(s.classMetaType)
	irDeferCheckSize()
	defer irResumeCheckSize()
	for _, def := range defs {
		switch def.Kind {
		case "object":
			if _, err := s.object(typeID(def.ID)); err != nil {
				return nil, err
			}
		case "constructor":
			if _, err := s.constructor(typeID(def.ID)); err != nil {
				return nil, err
			}
		case "list":
			if _, err := s.list(typeID(def.ID)); err != nil {
				return nil, err
			}
		case "map":
			if _, err := s.mapInfo(typeID(def.ID)); err != nil {
				return nil, err
			}
		case "set":
			if _, err := s.setInfo(typeID(def.ID)); err != nil {
				return nil, err
			}
		case "tuple":
			if _, err := s.tuple(typeID(def.ID)); err != nil {
				return nil, err
			}
		case "union":
			if _, err := s.union(typeID(def.ID)); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}

// object 为一个 NIR object 类型采用两阶段具名类型构造 Go 结构体和指针类型：
// 先注册具名 TFORW 类型及其指针，再递归解析字段并调用 SetUnderlying 填充
// 底层 struct，从而原生支持自引用与互递归对象且全部指针保持 GC 可见。
func (s *supportSymbols) object(id typeID) (*objectInfo, error) {
	if info, ok := s.objects[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "object" {
		return nil, fmt.Errorf("类型 id %d 不是 object 类型", id)
	}
	named := irNewNamedType(irDefaultPos(), irLookupLocalSym(fmt.Sprintf("_tynel_obj_%d", def.ID)))
	ptrType := irNewPtr(named)
	info := &objectInfo{
		id:         def.ID,
		structType: named,
		ptrType:    ptrType,
		fields:     make(map[string]*irSym, len(def.Properties)),
		fieldTypes: make(map[string]*irType, len(def.Properties)),
	}
	s.objects[int(id)] = info
	s.byPointer[ptrType] = info

	fields := make([]*irField, 0, len(def.Properties))
	for _, prop := range def.Properties {
		fieldType, err := s.typeFor(prop.Type)
		if err != nil {
			return nil, fmt.Errorf("对象类型 id %d 的属性 %q：%w", id, prop.Name, err)
		}
		sym := irLookupLocalSym(prop.Name)
		fields = append(fields, irNewField(irDefaultPos(), sym, fieldType))
		info.fields[prop.Name] = sym
		info.fieldTypes[prop.Name] = fieldType
	}
	irSetUnderlying(named, irNewStruct(fields))
	return info, nil
}

// typeFor 把 NIR 类型 ID 映射成 Go 类型。对象和元组变成指针，数组变成 Go
// 切片；切片头对 GC 可见，元素中的指针保持可见。
func (s *supportSymbols) typeFor(id typeID) (*irType, error) {
	switch int(id) {
	case typeNumber:
		return irTypeFloat64(), nil
	case typeBool:
		return irTypeBool(), nil
	case typeString:
		return s.stringType, nil
	}
	if int(id) < 8 {
		return nil, fmt.Errorf("类型 id %d 不是值类型", id)
	}
	def, ok := s.defs[int(id)]
	if !ok {
		return nil, fmt.Errorf("类型 id %d 不存在", id)
	}
	switch def.Kind {
	case "object":
		info, err := s.object(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	case "array":
		element, err := s.typeFor(def.Element)
		if err != nil {
			return nil, fmt.Errorf("数组类型 id %d 的元素：%w", id, err)
		}
		return irNewSlice(element), nil
	case "list":
		info, err := s.list(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	case "map":
		info, err := s.mapInfo(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	case "set":
		info, err := s.setInfo(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	case "stringBuilder":
		return irNewPtr(s.stringBuilderType), nil
	case "bytes":
		return irNewPtr(s.bytesType), nil
	case "error":
		return s.errorPtrType, nil
	case "promise":
		return s.promisePtrType, nil
	case "tuple":
		info, err := s.tuple(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	case "union":
		info, err := s.union(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	case "function":
		return s.functionType(id, def)
	case "constructor":
		info, err := s.constructor(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	}
	return nil, fmt.Errorf("类型 id %d 的 kind %q 还没有 Go 表示", id, def.Kind)
}

// list 为动态列表 List<T> 采用两阶段具名类型构造 Go 指针包装类型，底层元素 ID 相同者复用同一布局。
func (s *supportSymbols) list(id typeID) (*listInfo, error) {
	if info, ok := s.lists[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "list" {
		return nil, fmt.Errorf("类型 id %d 不是 list 类型", id)
	}
	if existing, ok := s.listByElem[int(def.Element)]; ok {
		s.lists[int(id)] = existing
		return existing, nil
	}
	named := irNewNamedType(irDefaultPos(), irLookupLocalSym(fmt.Sprintf("_tynel_list_%d", def.ID)))
	ptrType := irNewPtr(named)
	itemsSym := irLookupLocalSym("items")
	info := &listInfo{
		id:         def.ID,
		elemID:     int(def.Element),
		structType: named,
		ptrType:    ptrType,
		itemsField: itemsSym,
	}
	s.lists[int(id)] = info
	s.listByElem[int(def.Element)] = info

	elemType, err := s.typeFor(def.Element)
	if err != nil {
		return nil, fmt.Errorf("列表类型 id %d 的元素：%w", id, err)
	}
	sliceType := irNewSlice(elemType)
	info.sliceType = sliceType
	info.elemType = elemType
	irSetUnderlying(named, irNewStruct([]*irField{irNewField(irDefaultPos(), itemsSym, sliceType)}))
	return info, nil
}

func (s *supportSymbols) listForElem(elemID typeID) (*listInfo, error) {
	if info, ok := s.listByElem[int(elemID)]; ok {
		return info, nil
	}
	return nil, fmt.Errorf("元素类型 %d 缺少对应的 list 类型定义", elemID)
}

func goHashKeyType(keyID typeID) (*irType, error) {
	switch int(keyID) {
	case typeNumber:
		return irTypeUint64(), nil
	case typeString:
		return irTypeString(), nil
	case typeBool:
		return irTypeBool(), nil
	}
	return nil, fmt.Errorf("集合键类型 id %d 不是单一标量 string/number/bool", keyID)
}

func (s *supportSymbols) mapInfo(id typeID) (*mapInfo, error) {
	if info, ok := s.maps[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "map" {
		return nil, fmt.Errorf("类型 id %d 不是 map 类型", id)
	}
	mk := mapKeyElem{keyID: int(def.Key), elemID: int(def.Element)}
	if existing, ok := s.mapByKeyElem[mk]; ok {
		s.maps[int(id)] = existing
		return existing, nil
	}
	goKeyType, err := goHashKeyType(def.Key)
	if err != nil {
		return nil, fmt.Errorf("Map 类型 id %d：%w", id, err)
	}
	named := irNewNamedType(irDefaultPos(), irLookupLocalSym(fmt.Sprintf("_tynel_map_%d", def.ID)))
	ptrType := irNewPtr(named)
	indexSym := irLookupLocalSym("index")
	keysSym := irLookupLocalSym("keys")
	valsSym := irLookupLocalSym("vals")
	aliveSym := irLookupLocalSym("alive")
	sizeSym := irLookupLocalSym("size")
	info := &mapInfo{
		id:         def.ID,
		keyID:      int(def.Key),
		elemID:     int(def.Element),
		structType: named,
		ptrType:    ptrType,
		goKeyType:  goKeyType,
		indexField: indexSym,
		keysField:  keysSym,
		valsField:  valsSym,
		aliveField: aliveSym,
		sizeField:  sizeSym,
	}
	s.maps[int(id)] = info
	s.mapByKeyElem[mk] = info

	keyType, err := s.typeFor(def.Key)
	if err != nil {
		return nil, fmt.Errorf("Map 类型 id %d 的键：%w", id, err)
	}
	valType, err := s.typeFor(def.Element)
	if err != nil {
		return nil, fmt.Errorf("Map 类型 id %d 的值：%w", id, err)
	}
	info.keyType = keyType
	info.valType = valType
	info.mapType = irNewMap(goKeyType, irTypeInt())
	info.keysSliceType = irNewSlice(keyType)
	info.valsSliceType = irNewSlice(valType)
	info.aliveSliceType = irNewSlice(irTypeBool())
	irSetUnderlying(named, irNewStruct([]*irField{
		irNewField(irDefaultPos(), indexSym, info.mapType),
		irNewField(irDefaultPos(), keysSym, info.keysSliceType),
		irNewField(irDefaultPos(), valsSym, info.valsSliceType),
		irNewField(irDefaultPos(), aliveSym, info.aliveSliceType),
		irNewField(irDefaultPos(), sizeSym, irTypeInt()),
	}))
	return info, nil
}

func (s *supportSymbols) mapForKeyElem(keyID, elemID typeID) (*mapInfo, error) {
	if info, ok := s.mapByKeyElem[mapKeyElem{keyID: int(keyID), elemID: int(elemID)}]; ok {
		return info, nil
	}
	return nil, fmt.Errorf("键值类型 (%d, %d) 缺少对应的 map 类型定义", keyID, elemID)
}

func (s *supportSymbols) setInfo(id typeID) (*setInfo, error) {
	if info, ok := s.sets[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "set" {
		return nil, fmt.Errorf("类型 id %d 不是 set 类型", id)
	}
	if existing, ok := s.setByElem[int(def.Element)]; ok {
		s.sets[int(id)] = existing
		return existing, nil
	}
	goKeyType, err := goHashKeyType(def.Element)
	if err != nil {
		return nil, fmt.Errorf("Set 类型 id %d：%w", id, err)
	}
	named := irNewNamedType(irDefaultPos(), irLookupLocalSym(fmt.Sprintf("_tynel_set_%d", def.ID)))
	ptrType := irNewPtr(named)
	indexSym := irLookupLocalSym("index")
	keysSym := irLookupLocalSym("keys")
	aliveSym := irLookupLocalSym("alive")
	sizeSym := irLookupLocalSym("size")
	info := &setInfo{
		id:         def.ID,
		elemID:     int(def.Element),
		structType: named,
		ptrType:    ptrType,
		goKeyType:  goKeyType,
		indexField: indexSym,
		keysField:  keysSym,
		aliveField: aliveSym,
		sizeField:  sizeSym,
	}
	s.sets[int(id)] = info
	s.setByElem[int(def.Element)] = info

	elemType, err := s.typeFor(def.Element)
	if err != nil {
		return nil, fmt.Errorf("Set 类型 id %d 的元素：%w", id, err)
	}
	info.elemType = elemType
	info.mapType = irNewMap(goKeyType, irTypeInt())
	info.keysSliceType = irNewSlice(elemType)
	info.aliveSliceType = irNewSlice(irTypeBool())
	irSetUnderlying(named, irNewStruct([]*irField{
		irNewField(irDefaultPos(), indexSym, info.mapType),
		irNewField(irDefaultPos(), keysSym, info.keysSliceType),
		irNewField(irDefaultPos(), aliveSym, info.aliveSliceType),
		irNewField(irDefaultPos(), sizeSym, irTypeInt()),
	}))
	return info, nil
}

func (s *supportSymbols) setForElem(elemID typeID) (*setInfo, error) {
	if info, ok := s.setByElem[int(elemID)]; ok {
		return info, nil
	}
	return nil, fmt.Errorf("元素类型 %d 缺少对应的 set 类型定义", elemID)
}

// tuple 为定长元组采用两阶段具名类型构造 Go 结构体。字段名是位置名 f0、f1，
// 索引越界在 NIR 验证阶段已经拒绝，后端只按位置选择字段。
func (s *supportSymbols) tuple(id typeID) (*tupleInfo, error) {
	if info, ok := s.tuples[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "tuple" {
		return nil, fmt.Errorf("类型 id %d 不是 tuple 类型", id)
	}
	if len(def.Elements) == 0 {
		return nil, fmt.Errorf("元组类型 id %d 没有元素", id)
	}
	named := irNewNamedType(irDefaultPos(), irLookupLocalSym(fmt.Sprintf("_tynel_tuple_%d", def.ID)))
	ptrType := irNewPtr(named)
	info := &tupleInfo{
		id:         def.ID,
		structType: named,
		ptrType:    ptrType,
	}
	s.tuples[int(id)] = info
	s.tupleByPtr[ptrType] = info

	fields := make([]*irField, 0, len(def.Elements))
	for index, element := range def.Elements {
		fieldType, err := s.typeFor(element)
		if err != nil {
			return nil, fmt.Errorf("元组类型 id %d 的第 %d 个元素：%w", id, index+1, err)
		}
		sym := irLookupLocalSym(fmt.Sprintf("f%d", index))
		fields = append(fields, irNewField(irDefaultPos(), sym, fieldType))
		info.fields = append(info.fields, sym)
		info.fieldTypes = append(info.fieldTypes, fieldType)
	}
	irSetUnderlying(named, irNewStruct(fields))
	return info, nil
}

// functionType 把 NIR 函数类型构造成 Go 签名。函数值直接使用 Go func 值，
// 这只是后端表示，不进入 NIR。
func (s *supportSymbols) functionType(id typeID, def typeDef) (*irType, error) {
	if t, ok := s.funcTypes[int(id)]; ok {
		return t, nil
	}
	if s.building[int(id)] {
		return nil, fmt.Errorf("递归函数类型 id %d 还没有实现", id)
	}
	s.building[int(id)] = true
	defer delete(s.building, int(id))

	params := make([]*irField, 0, len(def.Params))
	for _, pid := range def.Params {
		t, err := goType(pid, s)
		if err != nil {
			return nil, fmt.Errorf("函数类型 id %d 的参数：%w", id, err)
		}
		params = append(params, irNewField(irDefaultPos(), nil, t))
	}
	var results []*irField
	if def.Result != typeVoid {
		t, err := goType(def.Result, s)
		if err != nil {
			return nil, fmt.Errorf("函数类型 id %d 的返回值：%w", id, err)
		}
		results = append(results, irNewField(irDefaultPos(), nil, t))
	}
	sig := irNewSignature(params, results)
	s.funcTypes[int(id)] = sig
	return sig, nil
}

// union 为带标签联合采用两阶段具名类型构造 Go 结构体。空值成员只写标签，
// 非空成员各有一个 payload 字段；标签编号就是成员在类型表里的位置。
func (s *supportSymbols) union(id typeID) (*unionInfo, error) {
	if info, ok := s.unions[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "union" {
		return nil, fmt.Errorf("类型 id %d 不是 union 类型", id)
	}
	if len(def.Members) < 2 {
		return nil, fmt.Errorf("联合类型 id %d 少于两个成员", id)
	}
	named := irNewNamedType(irDefaultPos(), irLookupLocalSym(fmt.Sprintf("_tynel_union_%d", def.ID)))
	ptrType := irNewPtr(named)
	tag := irLookupLocalSym("tag")
	info := &unionInfo{
		id:           def.ID,
		structType:   named,
		ptrType:      ptrType,
		tagField:     tag,
		members:      def.Members,
		tags:         make(map[typeID]int, len(def.Members)),
		payloadField: make(map[typeID]*irSym),
		payloadType:  make(map[typeID]*irType),
	}
	s.unions[int(id)] = info
	s.unionByPtr[ptrType] = info

	fields := []*irField{irNewField(irDefaultPos(), tag, irTypeInt32())}
	for index, member := range def.Members {
		info.tags[member] = index
		if int(member) == typeNull || int(member) == typeUndefined {
			continue
		}
		fieldType, err := s.typeFor(member)
		if err != nil {
			return nil, fmt.Errorf("联合类型 id %d 的成员 %d：%w", id, member, err)
		}
		sym := irLookupLocalSym(fmt.Sprintf("v%d", index))
		fields = append(fields, irNewField(irDefaultPos(), sym, fieldType))
		info.payloadField[member] = sym
		info.payloadType[member] = fieldType
	}
	irSetUnderlying(named, irNewStruct(fields))
	return info, nil
}

func paramSymbol(name string) *irSym {
	if name == "" || name == "_" {
		return nil
	}
	return irNewLocalSym(name)
}

func signature(f function, fnPos irPos, pm *posMapper, support *supportSymbols) (*irType, error) {
	params := make([]*irField, 0, len(f.Params))
	for _, p := range f.Params {
		paramPos := fnPos
		if pm != nil {
			paramPos = pm.resolve(p.Pos, fnPos)
		}
		t, err := goType(p.Type, support)
		if err != nil {
			return nil, errAtf(paramPos, "函数 %q 的参数 %q：%w", f.Name, p.Name, err)
		}
		params = append(params, irNewField(paramPos, paramSymbol(p.Name), t))
	}
	var results []*irField
	if f.Result != typeVoid {
		t, err := goType(f.Result, support)
		if err != nil {
			return nil, errAtf(fnPos, "函数 %q 的返回类型：%w", f.Name, err)
		}
		results = append(results, irNewField(fnPos, nil, t))
	}
	return irNewSignature(params, results), nil
}

// goType 把 NIR 类型 ID 映射成 Go 类型。bool 用一字节的 TBOOL，不借 float64
// 的 0 与 1 表示；string 用支持文件声明的 UTF-16 结构体。
func goType(t typeID, support *supportSymbols) (*irType, error) {
	switch int(t) {
	case typeNumber:
		return irTypeFloat64(), nil
	case typeBool:
		return irTypeBool(), nil
	case typeString:
		return support.stringType, nil
	}
	if int(t) >= 8 {
		return support.typeFor(t)
	}
	return nil, fmt.Errorf("类型 id %d 不支持", t)
}
