//go:build tynelapp

// Package main 是 Tynel 的极薄固定支持入口。
//
// 所有 Runtime 核心与 8 个 @tynel/* 原生域实现均已拆分至可独立 go test 的
// runtime/... 包；本文件只保留 package main 类型别名与单行转发函数，供修改版
// Go 编译器（cmd/compile/internal/tynel）在 LocalPkg 中查找并绑定符号。
// 这个文件对所有输入都相同，不随 NIR 变化。
package main

import (
	rtfont "github.com/Mahoo12138/tynel/runtime/font"
	rtgfx "github.com/Mahoo12138/tynel/runtime/gfx"
	rtapp "github.com/Mahoo12138/tynel/runtime/app"
	rtasync "github.com/Mahoo12138/tynel/runtime/async"
	rtbytes "github.com/Mahoo12138/tynel/runtime/bytes"
	rtcollections "github.com/Mahoo12138/tynel/runtime/collections"
	rtcrypto "github.com/Mahoo12138/tynel/runtime/crypto"
	rtencoding "github.com/Mahoo12138/tynel/runtime/encoding"
	rtfs "github.com/Mahoo12138/tynel/runtime/fs"
	rtio "github.com/Mahoo12138/tynel/runtime/io"
	rtjson "github.com/Mahoo12138/tynel/runtime/json"
	rtmath "github.com/Mahoo12138/tynel/runtime/math"
	rtnet "github.com/Mahoo12138/tynel/runtime/net"
	rtpath "github.com/Mahoo12138/tynel/runtime/path"
	rtprocess "github.com/Mahoo12138/tynel/runtime/process"
	rtregex "github.com/Mahoo12138/tynel/runtime/regex"
	rttest "github.com/Mahoo12138/tynel/runtime/testrt"
	rttext "github.com/Mahoo12138/tynel/runtime/text"
	rttime "github.com/Mahoo12138/tynel/runtime/time"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// tynelString 与 tynelrt.String 共享完全相同的 Runtime ABI v1 结构体物理布局。
type tynelString = tynelrt.String

// tynelStringBuilder 与 rttext.Builder 共享同一 GC 可见结构体物理布局。
type tynelStringBuilder = rttext.Builder

// tynelBytes 与 rtbytes.Buffer 共享同一 GC 可见结构体物理布局。
type tynelBytes = rtbytes.Buffer

// tynelJsonValue 与 rtjson.Value 共享同一 GC 可见结构体物理布局。
type tynelJsonValue = rtjson.Value

// tynelError 与 tynelrt.Error 共享同一 GC 可见结构体物理布局。
type tynelError = tynelrt.Error

// tynelPromise 与 tynelrt.Promise 共享同一 GC 可见结构体物理布局。
type tynelPromise = tynelrt.Promise

// tynelPromiseSettledItem 与 tynelrt.PromiseSettledItem 共享同一 GC 可见结构体物理布局。
type tynelPromiseSettledItem = tynelrt.PromiseSettledItem

// tynelChannelRecvItem 与 rtasync.ChannelRecvItem 共享同一 GC 可见结构体物理布局。
type tynelChannelRecvItem = rtasync.ChannelRecvItem

// tynelClassMeta 与 tynelrt.ClassMeta 共享同一 Runtime ABI v3 不可变类身份描述符布局。
type tynelClassMeta = tynelrt.ClassMeta

// 核心字符串、数值与边界检查支持（runtime/tynelrt）。
func tynelStringFromUTF8(v string) tynelString       { return tynelrt.StringFromUTF8(v) }
func tynelStringConcat(a, b tynelString) tynelString { return tynelrt.StringConcat(a, b) }
func tynelStringLen(s tynelString) float64           { return tynelrt.StringLen(s) }
func tynelStringEqual(a, b tynelString) bool         { return tynelrt.StringEqual(a, b) }
func tynelNumberToString(v float64) tynelString      { return tynelrt.NumberToString(v) }
func tynelNumberFromBits(bits uint64) float64        { return tynelrt.NumberFromBits(bits) }
func tynelPrintFloat64(v float64)                    { tynelrt.PrintFloat64(v) }
func tynelPrintBool(v bool)                          { tynelrt.PrintBool(v) }
func tynelPrintString(s tynelString)                 { tynelrt.PrintString(s) }
func tynelIndexToInt(v float64) int                  { return tynelrt.IndexToInt(v) }
func tynelCheckBounds(index, length int)             { tynelrt.CheckBounds(index, length) }
func tynelCheckUnionTag(tag, expected int32)         { tynelrt.CheckUnionTag(tag, expected) }
func tynelMod(a, b float64) float64                  { return tynelrt.Mod(a, b) }
func tynelBitNot(x float64) float64                  { return tynelrt.BitNot(x) }
func tynelBitAnd(a, b float64) float64               { return tynelrt.BitAnd(a, b) }
func tynelBitOr(a, b float64) float64                { return tynelrt.BitOr(a, b) }
func tynelBitXor(a, b float64) float64               { return tynelrt.BitXor(a, b) }
func tynelShl(a, b float64) float64                  { return tynelrt.Shl(a, b) }
func tynelShr(a, b float64) float64                  { return tynelrt.Shr(a, b) }
func tynelUshr(a, b float64) float64                 { return tynelrt.Ushr(a, b) }

// 语言级 Error 与结构化异常展开支持（runtime/tynelrt）。
func tynelErrorNew(message tynelString) *tynelError { return tynelrt.ErrorNew(message) }
func tynelErrorNewNamed(name, message tynelString) *tynelError {
	return tynelrt.ErrorNewNamed(name, message)
}
func tynelErrorName(e *tynelError) tynelString    { return tynelrt.ErrorName(e) }
func tynelErrorMessage(e *tynelError) tynelString { return tynelrt.ErrorMessage(e) }
func tynelErrorStack(e *tynelError) tynelString   { return tynelrt.ErrorStack(e) }
func tynelErrorClassID(e *tynelError) float64     { return tynelrt.ErrorClassID(e) }
func tynelErrorAttach(e *tynelError, classID float64, payload any) {
	tynelrt.ErrorAttach(e, classID, payload)
}
func tynelErrorSetName(e *tynelError, name tynelString) { tynelrt.ErrorSetName(e, name) }
func tynelErrorPayload(e *tynelError) any               { return tynelrt.ErrorPayload(e) }
func tynelErrorThrow(e *tynelError)                     { tynelrt.ErrorThrow(e) }
func tynelErrorRunTry(body func(), hasCatch bool, catchFn func(*tynelError), hasFinally bool, finallyFn func() bool) {
	tynelrt.ErrorRunTry(body, hasCatch, catchFn, hasFinally, finallyFn)
}
func tynelErrorRunMain(entry func()) { tynelrt.ErrorRunMain(entry) }

// 一等类描述符与动态 instanceof 支持（Runtime ABI v3，runtime/tynelrt）。
func tynelClassNewMeta(staticID uint64, parent *tynelClassMeta, flags uint32) *tynelClassMeta {
	return tynelrt.ClassNewMeta(staticID, parent, flags)
}
func tynelClassInstanceOf(inst, target *tynelClassMeta) bool {
	return tynelrt.ClassInstanceOf(inst, target)
}
func tynelClassAbstractError() { tynelrt.ClassAbstractError() }

// 语言级 Promise 与 async/await 支持（runtime/tynelrt）。
func tynelPromiseGo(fn func() any) *tynelPromise             { return tynelrt.PromiseGo(fn) }
func tynelPromiseAwait(p *tynelPromise) any                  { return tynelrt.PromiseAwait(p) }
func tynelPromiseResolved(val any) *tynelPromise             { return tynelrt.PromiseResolved(val) }
func tynelPromiseRejected(err *tynelError) *tynelPromise     { return tynelrt.PromiseRejected(err) }
func tynelPromiseAllRaw(items []*tynelPromise) *tynelPromise { return tynelrt.PromiseAllRaw(items) }
func tynelPromiseRaceRaw(items []*tynelPromise) *tynelPromise {
	return tynelrt.PromiseRaceRaw(items)
}
func tynelPromiseAllSettledRaw(items []*tynelPromise) *tynelPromise {
	return tynelrt.PromiseAllSettledRaw(items)
}
func tynelPromiseSettledFulfilled(item tynelPromiseSettledItem) bool { return item.Fulfilled }
func tynelPromiseSettledValue(item tynelPromiseSettledItem) any      { return item.Value }
func tynelPromiseSettledReason(item tynelPromiseSettledItem) *tynelError {
	return item.Reason
}
func tynelPromiseNew() *tynelPromise                      { return tynelrt.PromiseNew() }
func tynelPromiseResolve(p *tynelPromise, val any)        { tynelrt.PromiseResolve(p, val) }
func tynelPromiseReject(p *tynelPromise, err *tynelError) { tynelrt.PromiseReject(p, err) }

// Native ABI v1: @tynel/async（runtime/async）。
func tynelAsyncSleep(ms float64) *tynelPromise { return rtasync.Sleep(ms) }
func tynelAsyncSleepCancellable(ms float64, sig *tynelPromise) *tynelPromise {
	return rtasync.SleepCancellable(ms, sig)
}
func tynelAsyncYieldNow() *tynelPromise { return rtasync.YieldNow() }
func tynelAsyncWithTimeout(p *tynelPromise, ms float64) *tynelPromise {
	return rtasync.WithTimeout(p, ms)
}
func tynelAsyncCancelSourceNew() *tynelPromise { return rtasync.CancelSourceNew() }
func tynelAsyncCancelSourceCancel(sig *tynelPromise, reason tynelString) {
	rtasync.CancelSourceCancel(sig, reason)
}
func tynelAsyncCancelTokenIsCancelled(sig *tynelPromise) bool {
	return rtasync.CancelTokenIsCancelled(sig)
}
func tynelAsyncCancelTokenReason(sig *tynelPromise) (tynelString, bool) {
	return rtasync.CancelTokenReason(sig)
}
func tynelAsyncCancelTokenThrowIfCancelled(sig *tynelPromise) {
	rtasync.CancelTokenThrowIfCancelled(sig)
}
func tynelAsyncMapConcurrentRaw(n int, limit float64, invoke func(int) *tynelPromise) *tynelPromise {
	return rtasync.MapConcurrentRaw(n, limit, invoke)
}
func tynelAsyncTaskSpawnRaw(parentSig *tynelPromise, invoke func(*tynelPromise) *tynelPromise) (*tynelPromise, *tynelPromise) {
	return rtasync.TaskSpawnRaw(parentSig, invoke)
}
func tynelAsyncTaskIsDone(p *tynelPromise) bool {
	return rtasync.TaskIsDone(p)
}
func tynelAsyncTaskGroupNew(limit float64, parentSig *tynelPromise) (float64, *tynelPromise) {
	return rtasync.TaskGroupNew(limit, parentSig)
}
func tynelAsyncTaskGroupCancel(id float64, reason tynelString) {
	rtasync.TaskGroupCancel(id, reason)
}
func tynelAsyncTaskGroupSpawn(id float64, invoke func(*tynelPromise) *tynelPromise) {
	rtasync.TaskGroupSpawn(id, invoke)
}
func tynelAsyncTaskGroupWait(id float64) *tynelPromise {
	return rtasync.TaskGroupWait(id)
}
func tynelAsyncTimerNew(ms float64) float64          { return rtasync.TimerNew(ms) }
func tynelAsyncTimerWait(id float64) *tynelPromise   { return rtasync.TimerWait(id) }
func tynelAsyncTimerReset(id, ms float64) bool       { return rtasync.TimerReset(id, ms) }
func tynelAsyncTimerStop(id float64) bool            { return rtasync.TimerStop(id) }
func tynelAsyncTimerDestroy(id float64)              { rtasync.TimerDestroy(id) }
func tynelAsyncTickerNew(intervalMs float64) float64 { return rtasync.TickerNew(intervalMs) }
func tynelAsyncTickerNext(id float64) *tynelPromise  { return rtasync.TickerNext(id) }
func tynelAsyncTickerStop(id float64)                { rtasync.TickerStop(id) }
func tynelAsyncTickerDestroy(id float64)             { rtasync.TickerDestroy(id) }
func tynelAsyncRuntimeStatsRaw() (float64, float64, float64, float64, float64) {
	return rtasync.RuntimeStatsRaw()
}
func tynelAsyncRuntimeGC() { rtasync.RuntimeGC() }

// Native ABI v1: @tynel/sync（runtime/async）。
func tynelSyncChannelNew(capacity float64) float64           { return rtasync.ChannelNew(capacity) }
func tynelSyncChannelSend(id float64, val any) *tynelPromise { return rtasync.ChannelSend(id, val) }
func tynelSyncChannelTrySend(id float64, val any) bool       { return rtasync.ChannelTrySend(id, val) }
func tynelSyncChannelRecvRaw(id float64) *tynelPromise       { return rtasync.ChannelRecvRaw(id) }
func tynelSyncChannelRecvOk(item tynelChannelRecvItem) bool  { return item.Ok }
func tynelSyncChannelRecvClosed(item tynelChannelRecvItem) bool {
	return item.Closed
}
func tynelSyncChannelRecvValue(item tynelChannelRecvItem) any { return item.Value }
func tynelSyncChannelTryRecv(id float64) (any, bool, bool)    { return rtasync.ChannelTryRecv(id) }
func tynelSyncChannelClose(id float64)                        { rtasync.ChannelClose(id) }
func tynelSyncChannelDestroy(id float64)                      { rtasync.ChannelDestroy(id) }
func tynelSyncChannelIsClosed(id float64) bool                { return rtasync.ChannelIsClosed(id) }
func tynelSyncChannelLen(id float64) float64                  { return rtasync.ChannelLen(id) }
func tynelSyncChannelCap(id float64) float64                  { return rtasync.ChannelCap(id) }
func tynelSyncSelectCaseRecvRaw(chID float64, onRecv func(any, bool, bool)) float64 {
	return rtasync.SelectCaseRecvRaw(chID, onRecv)
}
func tynelSyncSelectCaseSendRaw(chID float64, val any, onSent func()) float64 {
	return rtasync.SelectCaseSendRaw(chID, val, onSent)
}
func tynelSyncSelectCaseTimeoutRaw(ms float64, onTimeout func()) float64 {
	return rtasync.SelectCaseTimeoutRaw(ms, onTimeout)
}
func tynelSyncSelectWait(caseIDs []float64) *tynelPromise { return rtasync.SelectWait(caseIDs) }
func tynelSyncSelectTry(caseIDs []float64) float64        { return rtasync.SelectTry(caseIDs) }
func tynelSyncMutexNew() float64                          { return rtasync.MutexNew() }
func tynelSyncMutexLock(id float64) *tynelPromise         { return rtasync.MutexLock(id) }
func tynelSyncMutexTryLock(id float64) bool               { return rtasync.MutexTryLock(id) }
func tynelSyncMutexUnlock(id float64)                     { rtasync.MutexUnlock(id) }
func tynelSyncMutexDestroy(id float64)                    { rtasync.MutexDestroy(id) }
func tynelSyncRWMutexNew() float64                        { return rtasync.RWMutexNew() }
func tynelSyncRWMutexRLock(id float64) *tynelPromise      { return rtasync.RWMutexRLock(id) }
func tynelSyncRWMutexTryRLock(id float64) bool            { return rtasync.RWMutexTryRLock(id) }
func tynelSyncRWMutexRUnlock(id float64)                  { rtasync.RWMutexRUnlock(id) }
func tynelSyncRWMutexLock(id float64) *tynelPromise       { return rtasync.RWMutexLock(id) }
func tynelSyncRWMutexTryLock(id float64) bool             { return rtasync.RWMutexTryLock(id) }
func tynelSyncRWMutexUnlock(id float64)                   { rtasync.RWMutexUnlock(id) }
func tynelSyncRWMutexDestroy(id float64)                  { rtasync.RWMutexDestroy(id) }
func tynelSyncWaitGroupNew() float64                      { return rtasync.WaitGroupNew() }
func tynelSyncWaitGroupAdd(id, delta float64)             { rtasync.WaitGroupAdd(id, delta) }
func tynelSyncWaitGroupDone(id float64)                   { rtasync.WaitGroupDone(id) }
func tynelSyncWaitGroupWait(id float64) *tynelPromise     { return rtasync.WaitGroupWait(id) }
func tynelSyncWaitGroupDestroy(id float64)                { rtasync.WaitGroupDestroy(id) }
func tynelSyncOnceNew() float64                           { return rtasync.OnceNew() }
func tynelSyncOnceDo(id float64, fn func())               { rtasync.OnceDo(id, fn) }
func tynelSyncOnceIsDone(id float64) bool                 { return rtasync.OnceIsDone(id) }
func tynelSyncOnceDestroy(id float64)                     { rtasync.OnceDestroy(id) }
func tynelSyncSemaphoreNew(permits float64) float64       { return rtasync.SemaphoreNew(permits) }
func tynelSyncSemaphoreAcquire(id, n float64) *tynelPromise {
	return rtasync.SemaphoreAcquire(id, n)
}
func tynelSyncSemaphoreTryAcquire(id, n float64) bool { return rtasync.SemaphoreTryAcquire(id, n) }
func tynelSyncSemaphoreRelease(id, n float64)         { rtasync.SemaphoreRelease(id, n) }
func tynelSyncSemaphoreAvailable(id float64) float64  { return rtasync.SemaphoreAvailable(id) }
func tynelSyncSemaphoreDestroy(id float64)            { rtasync.SemaphoreDestroy(id) }
func tynelSyncCondNew(mutexID float64) float64        { return rtasync.CondNew(mutexID) }
func tynelSyncCondWait(id float64) *tynelPromise      { return rtasync.CondWait(id) }
func tynelSyncCondSignal(id float64)                  { rtasync.CondSignal(id) }
func tynelSyncCondBroadcast(id float64)               { rtasync.CondBroadcast(id) }
func tynelSyncCondDestroy(id float64)                 { rtasync.CondDestroy(id) }
func tynelSyncAtomicIntNew(initial float64) float64   { return rtasync.AtomicIntNew(initial) }
func tynelSyncAtomicIntLoad(id float64) float64       { return rtasync.AtomicIntLoad(id) }
func tynelSyncAtomicIntStore(id, value float64)       { rtasync.AtomicIntStore(id, value) }
func tynelSyncAtomicIntAdd(id, delta float64) float64 { return rtasync.AtomicIntAdd(id, delta) }
func tynelSyncAtomicIntSwap(id, newVal float64) float64 {
	return rtasync.AtomicIntSwap(id, newVal)
}
func tynelSyncAtomicIntCAS(id, oldVal, newVal float64) bool {
	return rtasync.AtomicIntCompareAndSwap(id, oldVal, newVal)
}
func tynelSyncAtomicIntDestroy(id float64)            { rtasync.AtomicIntDestroy(id) }
func tynelSyncAtomicBoolNew(initial bool) float64     { return rtasync.AtomicBoolNew(initial) }
func tynelSyncAtomicBoolLoad(id float64) bool         { return rtasync.AtomicBoolLoad(id) }
func tynelSyncAtomicBoolStore(id float64, value bool) { rtasync.AtomicBoolStore(id, value) }
func tynelSyncAtomicBoolSwap(id float64, newVal bool) bool {
	return rtasync.AtomicBoolSwap(id, newVal)
}
func tynelSyncAtomicBoolCAS(id float64, oldVal, newVal bool) bool {
	return rtasync.AtomicBoolCompareAndSwap(id, oldVal, newVal)
}
func tynelSyncAtomicBoolDestroy(id float64)           { rtasync.AtomicBoolDestroy(id) }

// Native ABI v1: @tynel/math（runtime/math）。
func tynelMathAbs(x float64) float64         { return rtmath.Abs(x) }
func tynelMathFloor(x float64) float64       { return rtmath.Floor(x) }
func tynelMathCeil(x float64) float64        { return rtmath.Ceil(x) }
func tynelMathTrunc(x float64) float64       { return rtmath.Trunc(x) }
func tynelMathRound(x float64) float64       { return rtmath.Round(x) }
func tynelMathSign(x float64) float64        { return rtmath.Sign(x) }
func tynelMathSqrt(x float64) float64        { return rtmath.Sqrt(x) }
func tynelMathSin(x float64) float64         { return rtmath.Sin(x) }
func tynelMathCos(x float64) float64         { return rtmath.Cos(x) }
func tynelMathTan(x float64) float64         { return rtmath.Tan(x) }
func tynelMathAsin(x float64) float64        { return rtmath.Asin(x) }
func tynelMathAcos(x float64) float64        { return rtmath.Acos(x) }
func tynelMathAtan(x float64) float64        { return rtmath.Atan(x) }
func tynelMathExp(x float64) float64         { return rtmath.Exp(x) }
func tynelMathLog(x float64) float64         { return rtmath.Log(x) }
func tynelMathLog2(x float64) float64        { return rtmath.Log2(x) }
func tynelMathLog10(x float64) float64       { return rtmath.Log10(x) }
func tynelMathMin(a, b float64) float64      { return rtmath.Min(a, b) }
func tynelMathMax(a, b float64) float64      { return rtmath.Max(a, b) }
func tynelMathPow(base, exp float64) float64 { return rtmath.Pow(base, exp) }
func tynelMathAtan2(y, x float64) float64    { return rtmath.Atan2(y, x) }
func tynelMathHypot(a, b float64) float64    { return rtmath.Hypot(a, b) }

// Native ABI v1: @tynel/text（runtime/text）。
func tynelTextSlice(s tynelString, start, end float64) tynelString {
	return rttext.Slice(s, start, end)
}
func tynelTextSliceFrom(s tynelString, start float64) tynelString {
	return rttext.SliceFrom(s, start)
}
func tynelTextSubstring(s tynelString, start, end float64) tynelString {
	return rttext.Substring(s, start, end)
}
func tynelTextSubstringFrom(s tynelString, start float64) tynelString {
	return rttext.SubstringFrom(s, start)
}
func tynelTextIndexOf(s, search tynelString) float64 {
	return rttext.IndexOf(s, search)
}
func tynelTextIndexOfFrom(s, search tynelString, pos float64) float64 {
	return rttext.IndexOfFrom(s, search, pos)
}
func tynelTextLastIndexOf(s, search tynelString) float64 {
	return rttext.LastIndexOf(s, search)
}
func tynelTextLastIndexOfFrom(s, search tynelString, pos float64) float64 {
	return rttext.LastIndexOfFrom(s, search, pos)
}
func tynelTextIncludes(s, search tynelString) bool {
	return rttext.Includes(s, search)
}
func tynelTextIncludesFrom(s, search tynelString, pos float64) bool {
	return rttext.IncludesFrom(s, search, pos)
}
func tynelTextStartsWith(s, search tynelString) bool {
	return rttext.StartsWith(s, search)
}
func tynelTextStartsWithAt(s, search tynelString, pos float64) bool {
	return rttext.StartsWithAt(s, search, pos)
}
func tynelTextEndsWith(s, search tynelString) bool {
	return rttext.EndsWith(s, search)
}
func tynelTextEndsWithAt(s, search tynelString, endPos float64) bool {
	return rttext.EndsWithAt(s, search, endPos)
}
func tynelTextTrim(s tynelString) tynelString              { return rttext.Trim(s) }
func tynelTextTrimStart(s tynelString) tynelString         { return rttext.TrimStart(s) }
func tynelTextTrimEnd(s tynelString) tynelString           { return rttext.TrimEnd(s) }
func tynelTextCharAt(s tynelString, i float64) tynelString { return rttext.CharAt(s, i) }
func tynelTextCharCodeAt(s tynelString, i float64) float64 { return rttext.CharCodeAt(s, i) }
func tynelTextFromCharCode(code float64) tynelString       { return rttext.FromCharCode(code) }
func tynelTextRepeat(s tynelString, n float64) tynelString { return rttext.Repeat(s, n) }
func tynelTextFormatNumber(v float64) tynelString          { return rttext.FormatNumber(v) }
func tynelTextFormatBool(v bool) tynelString               { return rttext.FormatBool(v) }
func tynelTextParseNumber(s tynelString) (bool, float64, tynelString) {
	return rttext.ParseNumber(s)
}
func tynelTextParseIntRadix(s tynelString, radix float64) (bool, float64, tynelString) {
	return rttext.ParseIntRadix(s, radix)
}
func tynelTextSplit(s, sep tynelString) []tynelString { return rttext.Split(s, sep) }
func tynelTextSplitN(s, sep tynelString, limit float64) []tynelString {
	return rttext.SplitN(s, sep, limit)
}
func tynelTextJoin(parts []tynelString, sep tynelString) tynelString { return rttext.Join(parts, sep) }
func tynelTextReplace(s, search, replacement tynelString) tynelString {
	return rttext.Replace(s, search, replacement)
}
func tynelTextReplaceAll(s, search, replacement tynelString) tynelString {
	return rttext.ReplaceAll(s, search, replacement)
}
func tynelTextToLowerCase(s tynelString) tynelString { return rttext.ToLowerCase(s) }
func tynelTextToUpperCase(s tynelString) tynelString { return rttext.ToUpperCase(s) }
func tynelTextPadStart(s tynelString, targetLength float64, padString tynelString) tynelString {
	return rttext.PadStart(s, targetLength, padString)
}
func tynelTextPadEnd(s tynelString, targetLength float64, padString tynelString) tynelString {
	return rttext.PadEnd(s, targetLength, padString)
}
func tynelTextSbNew() *tynelStringBuilder                     { return rttext.SbNew() }
func tynelTextSbWithCapacity(cap float64) *tynelStringBuilder { return rttext.SbWithCapacity(cap) }
func tynelTextSbAppend(sb *tynelStringBuilder, s tynelString) { rttext.SbAppend(sb, s) }
func tynelTextSbAppendChar(sb *tynelStringBuilder, c float64) { rttext.SbAppendChar(sb, c) }
func tynelTextSbLen(sb *tynelStringBuilder) float64           { return rttext.SbLen(sb) }
func tynelTextSbClear(sb *tynelStringBuilder)                 { rttext.SbClear(sb) }
func tynelTextSbToString(sb *tynelStringBuilder) tynelString  { return rttext.SbToString(sb) }
func tynelTextUtf8ByteLen(s tynelString) float64              { return rttext.Utf8ByteLen(s) }
func tynelTextUtf8OffsetToUtf16(s tynelString, off float64) (bool, float64, tynelString) {
	return rttext.Utf8OffsetToUtf16(s, off)
}
func tynelTextUtf16OffsetToUtf8(s tynelString, off float64) (bool, float64, tynelString) {
	return rttext.Utf16OffsetToUtf8(s, off)
}

// Native ABI v1: @tynel/process 与 @tynel/io（runtime/process、runtime/io）。
func tynelProcessArgCount() float64           { return rtprocess.ArgCount() }
func tynelProcessArgAt(i float64) tynelString { return rtprocess.ArgAt(i) }
func tynelProcessExit(code float64)           { rtprocess.Exit(code) }
func tynelIOWriteStdout(s tynelString)        { rtio.WriteStdout(s) }
func tynelIOWriteStdoutLine(s tynelString)    { rtio.WriteStdoutLine(s) }
func tynelIOWriteStderr(s tynelString)        { rtio.WriteStderr(s) }
func tynelIOWriteStderrLine(s tynelString)    { rtio.WriteStderrLine(s) }
func tynelIOReadStdinAll() (bool, tynelString, bool, tynelString) {
	return rtio.ReadStdinAll()
}
func tynelIOReadStdinLine() (bool, tynelString, bool, tynelString) {
	return rtio.ReadStdinLine()
}
func tynelIOReadStdinBytes() (bool, *tynelBytes, bool, tynelString) {
	return rtio.ReadStdinBytes()
}
func tynelProcessArgs() []tynelString                         { return rtprocess.Args() }
func tynelProcessGetEnv(name tynelString) (tynelString, bool) { return rtprocess.GetEnv(name) }
func tynelProcessEnvKeys() []tynelString                      { return rtprocess.EnvKeys() }
func tynelProcessCwd() (bool, tynelString, tynelString)       { return rtprocess.Cwd() }
func tynelProcessExec(program tynelString, args []tynelString, cwd tynelString, env []tynelString, clearEnv bool, stdin tynelString, timeoutMs float64) (bool, float64, tynelString, tynelString, bool, tynelString) {
	return rtprocess.Exec(program, args, cwd, env, clearEnv, stdin, timeoutMs)
}

// Native ABI v1: @tynel/collections（runtime/collections）。
func tynelCollectionCap(v float64) int   { return rtcollections.Cap(v) }
func tynelCollectionCount(v float64) int { return rtcollections.Count(v) }
func tynelCheckCollectionIndex(index float64, length int) int {
	return rtcollections.CheckIndex(index, length)
}
func tynelCheckCollectionLastIndex(length int) int { return rtcollections.CheckLastIndex(length) }
func tynelCheckCollectionConcatLen(a, b int) int   { return rtcollections.CheckConcatLen(a, b) }
func tynelCollectionSliceStart(length int, start float64) int {
	return rtcollections.SliceStart(length, start)
}
func tynelCollectionSliceEnd(length, from int, end float64) int {
	return rtcollections.SliceEnd(length, from, end)
}
func tynelCollectionsArrayRange(start, end float64) []float64 {
	return rtcollections.ArrayRange(start, end)
}
func tynelCollectionKeyNumber(v float64) uint64      { return rtcollections.KeyNumber(v) }
func tynelCollectionNormNumberKey(v float64) float64 { return rtcollections.NormNumberKey(v) }
func tynelCollectionKeyString(s tynelString) string  { return rtcollections.KeyString(s) }
func tynelCollectionStableSort(n int, less func(i, j int) bool, swap func(i, j int)) {
	rtcollections.StableSort(n, less, swap)
}

// Native ABI v1: @tynel/path（runtime/path）。
func tynelPathIsAbsolute(p tynelString) bool           { return rtpath.IsAbsolute(p) }
func tynelPathNormalize(p tynelString) tynelString     { return rtpath.Normalize(p) }
func tynelPathJoin(a, b tynelString) tynelString       { return rtpath.Join(a, b) }
func tynelPathJoinAll(parts []tynelString) tynelString { return rtpath.JoinAll(parts) }
func tynelPathDirname(p tynelString) tynelString       { return rtpath.Dirname(p) }
func tynelPathBasename(p tynelString) tynelString      { return rtpath.Basename(p) }
func tynelPathBasenameWithoutExt(p, ext tynelString) tynelString {
	return rtpath.BasenameWithoutExt(p, ext)
}
func tynelPathExtname(p tynelString) tynelString { return rtpath.Extname(p) }
func tynelPathResolveFrom(base, target tynelString) tynelString {
	return rtpath.ResolveFrom(base, target)
}
func tynelPathRelative(from, to tynelString) tynelString { return rtpath.Relative(from, to) }
func tynelPathParse(p tynelString) (tynelString, tynelString, tynelString, tynelString, tynelString) {
	return rtpath.Parse(p)
}
func tynelPathFormat(root, dir, base, ext, name tynelString) tynelString {
	return rtpath.Format(root, dir, base, ext, name)
}

// Native ABI v1: @tynel/fs（runtime/fs）。
func tynelFsReadTextFile(p tynelString) (bool, tynelString, tynelString, tynelString) {
	return rtfs.ReadTextFile(p)
}
func tynelFsWriteTextFile(p, content tynelString) (bool, tynelString, tynelString) {
	return rtfs.WriteTextFile(p, content)
}
func tynelFsAppendTextFile(p, content tynelString) (bool, tynelString, tynelString) {
	return rtfs.AppendTextFile(p, content)
}
func tynelFsExists(p tynelString) (bool, bool, tynelString, tynelString) {
	return rtfs.Exists(p)
}
func tynelFsStat(p tynelString) (bool, bool, bool, float64, tynelString, tynelString) {
	return rtfs.Stat(p)
}
func tynelFsReadDir(p tynelString) (bool, []tynelString, tynelString, tynelString) {
	return rtfs.ReadDir(p)
}
func tynelFsMkdir(p tynelString) (bool, tynelString, tynelString)     { return rtfs.Mkdir(p) }
func tynelFsMkdirAll(p tynelString) (bool, tynelString, tynelString)  { return rtfs.MkdirAll(p) }
func tynelFsRemove(p tynelString) (bool, tynelString, tynelString)    { return rtfs.Remove(p) }
func tynelFsRemoveAll(p tynelString) (bool, tynelString, tynelString) { return rtfs.RemoveAll(p) }
func tynelFsRename(oldP, newP tynelString) (bool, tynelString, tynelString) {
	return rtfs.Rename(oldP, newP)
}
func tynelFsCopyFile(src, dst tynelString) (bool, tynelString, tynelString) {
	return rtfs.CopyFile(src, dst)
}
func tynelFsCwd() (bool, tynelString, tynelString, tynelString) { return rtfs.Cwd() }

func tynelFsReadBytesFile(p tynelString) (bool, *tynelBytes, tynelString, tynelString) {
	return rtfs.ReadBytesFile(p)
}
func tynelFsWriteBytesFile(p tynelString, data *tynelBytes) (bool, tynelString, tynelString) {
	return rtfs.WriteBytesFile(p, data)
}
func tynelFsRealpath(p tynelString) (bool, tynelString, tynelString, tynelString) {
	return rtfs.Realpath(p)
}
func tynelFsSymlinkTarget(p tynelString) (bool, tynelString, tynelString, tynelString) {
	return rtfs.SymlinkTarget(p)
}
func tynelFsMakeTempDir(dir, prefix tynelString) (bool, tynelString, tynelString, tynelString) {
	return rtfs.MakeTempDir(dir, prefix)
}

// Native ABI v1: @tynel/time（runtime/time）。
func tynelTimeNowUnixMs() float64   { return rttime.NowUnixMs() }
func tynelTimeNowUnixSec() float64  { return rttime.NowUnixSec() }
func tynelTimeMonotonicMs() float64 { return rttime.MonotonicMs() }
func tynelTimeMonotonicNs() float64 { return rttime.MonotonicNs() }
func tynelTimeSleepMs(ms float64)   { rttime.SleepMs(ms) }
func tynelTimeToUtcDateTime(unixMs float64) (bool, float64, float64, float64, float64, float64, float64, float64, float64, tynelString) {
	return rttime.ToUtcDateTime(unixMs)
}
func tynelTimeFromUtcDateTime(year, month, day, hour, minute, second, millisecond float64) (bool, float64, tynelString) {
	return rttime.FromUtcDateTime(year, month, day, hour, minute, second, millisecond)
}
func tynelTimeFormatUtcIso(unixMs float64) (bool, tynelString, tynelString) {
	return rttime.FormatUtcIso(unixMs)
}
func tynelTimeParseUtcIso(text tynelString) (bool, float64, tynelString) {
	return rttime.ParseUtcIso(text)
}

// Native ABI v1: @tynel/test（runtime/testrt）。
func tynelTestFail(message tynelString)                   { rttest.Fail(message) }
func tynelTestAssert(condition bool, message tynelString) { rttest.Assert(condition, message) }
func tynelTestAssertTrue(actual bool)                     { rttest.AssertTrue(actual) }
func tynelTestAssertFalse(actual bool)                    { rttest.AssertFalse(actual) }
func tynelTestAssertEqualNumber(actual, expected float64) { rttest.AssertEqualNumber(actual, expected) }
func tynelTestAssertNotEqualNumber(actual, expected float64) {
	rttest.AssertNotEqualNumber(actual, expected)
}
func tynelTestAssertApprox(actual, expected, tolerance float64) {
	rttest.AssertApprox(actual, expected, tolerance)
}
func tynelTestAssertEqualString(actual, expected tynelString) {
	rttest.AssertEqualString(actual, expected)
}
func tynelTestAssertNotEqualString(actual, expected tynelString) {
	rttest.AssertNotEqualString(actual, expected)
}
func tynelTestAssertEqualBool(actual, expected bool) { rttest.AssertEqualBool(actual, expected) }

// Native ABI v1: @tynel/bytes（runtime/bytes）。
func tynelBytesNew(length float64) *tynelBytes     { return rtbytes.BytesNew(length) }
func tynelBytesFromUtf8(s tynelString) *tynelBytes { return rtbytes.BytesFromUtf8(s) }
func tynelBytesToUtf8(b *tynelBytes) (bool, tynelString, tynelString) {
	return rtbytes.BytesToUtf8(b)
}
func tynelBytesFromHex(s tynelString) (bool, *tynelBytes, tynelString) {
	return rtbytes.BytesFromHex(s)
}
func tynelBytesToHex(b *tynelBytes) tynelString          { return rtbytes.BytesToHex(b) }
func tynelBytesLen(b *tynelBytes) float64                { return rtbytes.BytesLen(b) }
func tynelBytesGet(b *tynelBytes, index float64) float64 { return rtbytes.BytesGet(b, index) }
func tynelBytesSet(b *tynelBytes, index, value float64)  { rtbytes.BytesSet(b, index, value) }
func tynelBytesSlice(b *tynelBytes, start, end float64) *tynelBytes {
	return rtbytes.BytesSlice(b, start, end)
}
func tynelBytesAppend(b *tynelBytes, value float64) float64 {
	return rtbytes.BytesAppend(b, value)
}
func tynelBytesConcat(a, b *tynelBytes) *tynelBytes { return rtbytes.BytesConcat(a, b) }
func tynelBytesEqual(a, b *tynelBytes) bool         { return rtbytes.BytesEqual(a, b) }
func tynelBytesReadU32LE(b *tynelBytes, offset float64) float64 {
	return rtbytes.BytesReadU32LE(b, offset)
}
func tynelBytesWriteU32LE(b *tynelBytes, offset, value float64) {
	rtbytes.BytesWriteU32LE(b, offset, value)
}
func tynelBytesReadU32BE(b *tynelBytes, offset float64) float64 {
	return rtbytes.BytesReadU32BE(b, offset)
}
func tynelBytesWriteU32BE(b *tynelBytes, offset, value float64) {
	rtbytes.BytesWriteU32BE(b, offset, value)
}
func tynelBytesReadU16LE(b *tynelBytes, offset float64) float64 {
	return rtbytes.BytesReadU16LE(b, offset)
}
func tynelBytesWriteU16LE(b *tynelBytes, offset, value float64) {
	rtbytes.BytesWriteU16LE(b, offset, value)
}
func tynelBytesReadF32LE(b *tynelBytes, offset float64) float64 {
	return rtbytes.BytesReadF32LE(b, offset)
}
func tynelBytesWriteF32LE(b *tynelBytes, offset, value float64) {
	rtbytes.BytesWriteF32LE(b, offset, value)
}
func tynelBytesEnsureCapacity(b *tynelBytes, capacity float64) {
	rtbytes.BytesEnsureCapacity(b, capacity)
}
func tynelBytesReset(b *tynelBytes) {
	rtbytes.BytesReset(b)
}

// Native ABI v1: @tynel/crypto（runtime/crypto）。
func tynelCryptoSha256Hex(data *tynelBytes) tynelString    { return rtcrypto.Sha256Hex(data) }
func tynelCryptoSha256StringHex(s tynelString) tynelString { return rtcrypto.Sha256StringHex(s) }
func tynelCryptoSha256Bytes(data *tynelBytes) *tynelBytes  { return rtcrypto.Sha256Bytes(data) }

// Native ABI v1: @tynel/json（runtime/json）。
func tynelJsonMakeNull() *tynelJsonValue                { return rtjson.MakeNull() }
func tynelJsonMakeBool(b bool) *tynelJsonValue          { return rtjson.MakeBool(b) }
func tynelJsonMakeNumber(n float64) *tynelJsonValue     { return rtjson.MakeNumber(n) }
func tynelJsonMakeString(s tynelString) *tynelJsonValue { return rtjson.MakeString(s) }
func tynelJsonMakeArray(n int) *tynelJsonValue          { return rtjson.MakeArray(n) }
func tynelJsonArraySet(a *tynelJsonValue, i int, v *tynelJsonValue) {
	rtjson.ArraySet(a, i, v)
}
func tynelJsonMakeObject(n int) *tynelJsonValue { return rtjson.MakeObject(n) }
func tynelJsonObjectSet(o *tynelJsonValue, i int, k tynelString, v *tynelJsonValue) {
	rtjson.ObjectSet(o, i, k, v)
}
func tynelJsonKind(v *tynelJsonValue) int32      { return rtjson.KindOf(v) }
func tynelJsonBool(v *tynelJsonValue) bool       { return rtjson.BoolOf(v) }
func tynelJsonNum(v *tynelJsonValue) float64     { return rtjson.NumOf(v) }
func tynelJsonStr(v *tynelJsonValue) tynelString { return rtjson.StrOf(v) }
func tynelJsonArrLen(v *tynelJsonValue) int      { return rtjson.ArrayLen(v) }
func tynelJsonArrGet(v *tynelJsonValue, i int) *tynelJsonValue {
	return rtjson.ArrayGet(v, i)
}
func tynelJsonObjLen(v *tynelJsonValue) int { return rtjson.ObjectLen(v) }
func tynelJsonObjKey(v *tynelJsonValue, i int) tynelString {
	return rtjson.ObjectKeyAt(v, i)
}
func tynelJsonObjVal(v *tynelJsonValue, i int) *tynelJsonValue {
	return rtjson.ObjectValAt(v, i)
}
func tynelJsonParse(input tynelString) (bool, *tynelJsonValue, tynelString, float64, float64, float64) {
	return rtjson.Parse(input)
}
func tynelJsonStringify(v *tynelJsonValue) (bool, tynelString, tynelString, float64, float64, float64) {
	return rtjson.Stringify(v)
}
func tynelJsonStringifyPretty(v *tynelJsonValue, indent float64) (bool, tynelString, tynelString, float64, float64, float64) {
	return rtjson.StringifyPretty(v, indent)
}

// Native ABI v1: @tynel/encoding（runtime/encoding）。
func tynelEncodingBase64Encode(b *tynelBytes) tynelString {
	return tynelrt.StringFromUTF8(rtencoding.Base64Encode(b.Data()))
}
func tynelEncodingBase64Decode(s tynelString) (bool, *tynelBytes, tynelString) {
	ok, out, errMsg := rtencoding.Base64Decode(s.ToUTF8())
	if !ok {
		return false, rtbytes.FromSlice(nil), tynelrt.StringFromUTF8(errMsg)
	}
	return true, rtbytes.FromSlice(out), tynelString{}
}
func tynelEncodingBase64UrlEncode(b *tynelBytes) tynelString {
	return tynelrt.StringFromUTF8(rtencoding.Base64UrlEncode(b.Data()))
}
func tynelEncodingBase64UrlDecode(s tynelString) (bool, *tynelBytes, tynelString) {
	ok, out, errMsg := rtencoding.Base64UrlDecode(s.ToUTF8())
	if !ok {
		return false, rtbytes.FromSlice(nil), tynelrt.StringFromUTF8(errMsg)
	}
	return true, rtbytes.FromSlice(out), tynelString{}
}
func tynelEncodingHexEncode(b *tynelBytes) tynelString {
	return tynelrt.StringFromUTF8(rtencoding.HexEncode(b.Data()))
}
func tynelEncodingHexDecode(s tynelString) (bool, *tynelBytes, tynelString) {
	ok, out, errMsg := rtencoding.HexDecode(s.ToUTF8())
	if !ok {
		return false, rtbytes.FromSlice(nil), tynelrt.StringFromUTF8(errMsg)
	}
	return true, rtbytes.FromSlice(out), tynelString{}
}
func tynelEncodingUtf8Encode(s tynelString) *tynelBytes {
	return rtbytes.FromSlice(rtencoding.Utf8Encode(s.ToUTF8()))
}
func tynelEncodingUtf8Decode(b *tynelBytes) (bool, tynelString, tynelString) {
	ok, out, errMsg := rtencoding.Utf8Decode(b.Data())
	if !ok {
		return false, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	return true, tynelrt.StringFromUTF8(out), tynelString{}
}
func tynelEncodingUrlEncodeComponent(s tynelString) tynelString {
	return tynelrt.StringFromUTF8(rtencoding.UrlEncodeComponent(s.ToUTF8()))
}
func tynelEncodingUrlDecodeComponent(s tynelString) (bool, tynelString, tynelString) {
	ok, out, errMsg := rtencoding.UrlDecodeComponent(s.ToUTF8())
	if !ok {
		return false, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	return true, tynelrt.StringFromUTF8(out), tynelString{}
}
func tynelEncodingUrlEncodeQuery(s tynelString) tynelString {
	return tynelrt.StringFromUTF8(rtencoding.UrlEncodeQuery(s.ToUTF8()))
}
func tynelEncodingUrlDecodeQuery(s tynelString) (bool, tynelString, tynelString) {
	ok, out, errMsg := rtencoding.UrlDecodeQuery(s.ToUTF8())
	if !ok {
		return false, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	return true, tynelrt.StringFromUTF8(out), tynelString{}
}
func tynelEncodingQueryParse(raw tynelString) (bool, []tynelString, []tynelString, tynelString) {
	ok, keys, vals, errMsg := rtencoding.QueryParse(raw.ToUTF8())
	if !ok {
		return false, nil, nil, tynelrt.StringFromUTF8(errMsg)
	}
	kOut := make([]tynelString, len(keys))
	vOut := make([]tynelString, len(vals))
	for i := range keys {
		kOut[i] = tynelrt.StringFromUTF8(keys[i])
		vOut[i] = tynelrt.StringFromUTF8(vals[i])
	}
	return true, kOut, vOut, tynelString{}
}
func tynelEncodingQueryStringify(keys, vals []tynelString) tynelString {
	kIn := make([]string, len(keys))
	vIn := make([]string, len(vals))
	for i := range keys {
		kIn[i] = keys[i].ToUTF8()
	}
	for i := range vals {
		vIn[i] = vals[i].ToUTF8()
	}
	return tynelrt.StringFromUTF8(rtencoding.QueryStringify(kIn, vIn))
}

// Native ABI v1: @tynel/regex（runtime/regex）。
func tynelRegexCompile(pattern tynelString) (bool, tynelString, tynelString) {
	ok, pat, errMsg := rtregex.Compile(pattern.ToUTF8())
	if !ok {
		return false, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	return true, tynelrt.StringFromUTF8(pat), tynelString{}
}
func tynelRegexCompileWithFlags(pattern, flags tynelString) (bool, tynelString, tynelString) {
	ok, pat, errMsg := rtregex.CompileWithFlags(pattern.ToUTF8(), flags.ToUTF8())
	if !ok {
		return false, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	return true, tynelrt.StringFromUTF8(pat), tynelString{}
}
func tynelRegexPattern(pattern tynelString) tynelString {
	return tynelrt.StringFromUTF8(rtregex.Pattern(pattern.ToUTF8()))
}
func tynelRegexTest(pattern, input tynelString) bool {
	return rtregex.Test(pattern.ToUTF8(), input.ToUTF8())
}
func tynelRegexFind(pattern, input tynelString) (bool, tynelString, float64, float64, []tynelString) {
	matched, text, start, end, groups := rtregex.Find(pattern.ToUTF8(), input.ToUTF8())
	gOut := make([]tynelString, len(groups))
	for i := range groups {
		gOut[i] = tynelrt.StringFromUTF8(groups[i])
	}
	return matched, tynelrt.StringFromUTF8(text), start, end, gOut
}
func tynelRegexFindAll(pattern, input tynelString, limit float64) ([]tynelString, []float64, []float64, []tynelString, []int) {
	texts, starts, ends, flat, lens := rtregex.FindAll(pattern.ToUTF8(), input.ToUTF8(), limit)
	tOut := make([]tynelString, len(texts))
	for i := range texts {
		tOut[i] = tynelrt.StringFromUTF8(texts[i])
	}
	fOut := make([]tynelString, len(flat))
	for i := range flat {
		fOut[i] = tynelrt.StringFromUTF8(flat[i])
	}
	return tOut, starts, ends, fOut, lens
}
func tynelRegexReplace(pattern, input, replacement tynelString) tynelString {
	return tynelrt.StringFromUTF8(rtregex.Replace(pattern.ToUTF8(), input.ToUTF8(), replacement.ToUTF8()))
}
func tynelRegexReplaceAll(pattern, input, replacement tynelString) tynelString {
	return tynelrt.StringFromUTF8(rtregex.ReplaceAll(pattern.ToUTF8(), input.ToUTF8(), replacement.ToUTF8()))
}
func tynelRegexSplit(pattern, input tynelString, limit float64) []tynelString {
	parts := rtregex.Split(pattern.ToUTF8(), input.ToUTF8(), limit)
	out := make([]tynelString, len(parts))
	for i := range parts {
		out[i] = tynelrt.StringFromUTF8(parts[i])
	}
	return out
}
func tynelRegexEscape(literal tynelString) tynelString {
	return tynelrt.StringFromUTF8(rtregex.Escape(literal.ToUTF8()))
}

// Native ABI v1: @tynel/net（runtime/net）。
func tynelNetDnsLookup(host tynelString) (bool, []tynelString, tynelString) {
	ok, addrs, errMsg := rtnet.DnsLookup(host.ToUTF8())
	if !ok {
		return false, nil, tynelrt.StringFromUTF8(errMsg)
	}
	out := make([]tynelString, len(addrs))
	for i := range addrs {
		out[i] = tynelrt.StringFromUTF8(addrs[i])
	}
	return true, out, tynelString{}
}
func tynelNetTcpListen(addr tynelString) (bool, float64, tynelString, tynelString) {
	ok, id, bound, errMsg := rtnet.TcpListen(addr.ToUTF8())
	if !ok {
		return false, 0, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	return true, id, tynelrt.StringFromUTF8(bound), tynelString{}
}
func tynelNetTcpAccept(listenerID float64) (bool, float64, tynelString, tynelString, tynelString) {
	ok, cid, local, remote, errMsg := rtnet.TcpAccept(listenerID)
	if !ok {
		return false, 0, tynelString{}, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	return true, cid, tynelrt.StringFromUTF8(local), tynelrt.StringFromUTF8(remote), tynelString{}
}
func tynelNetTcpListenerClose(listenerID float64) (bool, tynelString) {
	ok, errMsg := rtnet.TcpListenerClose(listenerID)
	return ok, tynelrt.StringFromUTF8(errMsg)
}
func tynelNetTcpConnect(addr tynelString, timeoutMs float64) (bool, float64, tynelString, tynelString, tynelString) {
	ok, cid, local, remote, errMsg := rtnet.TcpConnect(addr.ToUTF8(), timeoutMs)
	if !ok {
		return false, 0, tynelString{}, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	return true, cid, tynelrt.StringFromUTF8(local), tynelrt.StringFromUTF8(remote), tynelString{}
}
func tynelNetTlsConnect(addr, serverName tynelString, insecureSkipVerify bool, timeoutMs float64) (bool, float64, tynelString, tynelString, tynelString) {
	ok, cid, local, remote, errMsg := rtnet.TlsConnect(addr.ToUTF8(), serverName.ToUTF8(), insecureSkipVerify, timeoutMs)
	if !ok {
		return false, 0, tynelString{}, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	return true, cid, tynelrt.StringFromUTF8(local), tynelrt.StringFromUTF8(remote), tynelString{}
}
func tynelNetTcpRead(connID, maxBytes float64) (bool, *tynelBytes, bool, tynelString) {
	ok, data, eof, errMsg := rtnet.TcpRead(connID, maxBytes)
	if !ok {
		return false, rtbytes.FromSlice(nil), eof, tynelrt.StringFromUTF8(errMsg)
	}
	return true, rtbytes.FromSlice(data), eof, tynelString{}
}
func tynelNetTcpWrite(connID float64, data *tynelBytes) (bool, float64, tynelString) {
	ok, n, errMsg := rtnet.TcpWrite(connID, data.Data())
	return ok, n, tynelrt.StringFromUTF8(errMsg)
}
func tynelNetTcpClose(connID float64) (bool, tynelString) {
	ok, errMsg := rtnet.TcpClose(connID)
	return ok, tynelrt.StringFromUTF8(errMsg)
}
func tynelNetHttpFetch(method, rawURL tynelString, headerNames, headerVals []tynelString, body tynelString, timeoutMs float64) (bool, float64, tynelString, []tynelString, []tynelString, tynelString, tynelString) {
	hn := make([]string, len(headerNames))
	for i := range headerNames {
		hn[i] = headerNames[i].ToUTF8()
	}
	hv := make([]string, len(headerVals))
	for i := range headerVals {
		hv[i] = headerVals[i].ToUTF8()
	}
	ok, status, statusText, rNames, rVals, rBody, errMsg := rtnet.HttpFetch(method.ToUTF8(), rawURL.ToUTF8(), hn, hv, body.ToUTF8(), timeoutMs)
	if !ok {
		return false, 0, tynelString{}, nil, nil, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	rnOut := make([]tynelString, len(rNames))
	rvOut := make([]tynelString, len(rVals))
	for i := range rNames {
		rnOut[i] = tynelrt.StringFromUTF8(rNames[i])
		rvOut[i] = tynelrt.StringFromUTF8(rVals[i])
	}
	return true, status, tynelrt.StringFromUTF8(statusText), rnOut, rvOut, tynelrt.StringFromUTF8(rBody), tynelString{}
}
func tynelNetHttpGet(rawURL tynelString, timeoutMs float64) (bool, float64, tynelString, []tynelString, []tynelString, tynelString, tynelString) {
	return tynelNetHttpFetch(tynelrt.StringFromUTF8("GET"), rawURL, nil, nil, tynelString{}, timeoutMs)
}
func tynelNetHttpPost(rawURL, contentType, body tynelString, timeoutMs float64) (bool, float64, tynelString, []tynelString, []tynelString, tynelString, tynelString) {
	var hn, hv []tynelString
	if contentType.ToUTF8() != "" {
		hn = []tynelString{tynelrt.StringFromUTF8("Content-Type")}
		hv = []tynelString{contentType}
	}
	return tynelNetHttpFetch(tynelrt.StringFromUTF8("POST"), rawURL, hn, hv, body, timeoutMs)
}
func tynelNetHttpServe(addr tynelString, handler func(tynelString, tynelString, tynelString, []tynelString, []tynelString, tynelString) (float64, []tynelString, []tynelString, tynelString)) (bool, float64, tynelString, tynelString) {
	goHandler := func(method, path, rawQuery string, headerNames, headerVals []string, body string) (float64, []string, []string, string) {
		hn := make([]tynelString, len(headerNames))
		hv := make([]tynelString, len(headerVals))
		for i := range headerNames {
			hn[i] = tynelrt.StringFromUTF8(headerNames[i])
			hv[i] = tynelrt.StringFromUTF8(headerVals[i])
		}
		st, rn, rv, rb := handler(tynelrt.StringFromUTF8(method), tynelrt.StringFromUTF8(path), tynelrt.StringFromUTF8(rawQuery), hn, hv, tynelrt.StringFromUTF8(body))
		rnOut := make([]string, len(rn))
		rvOut := make([]string, len(rv))
		for i := range rn {
			rnOut[i] = rn[i].ToUTF8()
		}
		for i := range rv {
			rvOut[i] = rv[i].ToUTF8()
		}
		return st, rnOut, rvOut, rb.ToUTF8()
	}
	ok, id, bound, errMsg := rtnet.HttpServe(addr.ToUTF8(), goHandler)
	if !ok {
		return false, 0, tynelString{}, tynelrt.StringFromUTF8(errMsg)
	}
	return true, id, tynelrt.StringFromUTF8(bound), tynelString{}
}
func tynelNetHttpServerClose(serverID float64) (bool, tynelString) {
	ok, errMsg := rtnet.HttpServerClose(serverID)
	return ok, tynelrt.StringFromUTF8(errMsg)
}

// Native ABI v1: @tynel/app（runtime/app）。
func tynelAppBackendName() tynelString { return tynelrt.StringFromUTF8(rtapp.AppBackendName()) }
func tynelAppIsMainThread() bool       { return rtapp.AppIsMainThread() }
func tynelAppQuit()                    { rtapp.AppQuit() }
func tynelAppCreateWindow(title tynelString, width, height float64, resizable, highDPI bool) float64 {
	return float64(rtapp.AppCreateWindow(title.ToUTF8(), width, height, resizable, highDPI))
}
func tynelAppWindowSetTitle(windowID float64, title tynelString) {
	rtapp.AppWindowSetTitle(int64(windowID), title.ToUTF8())
}
func tynelAppWindowResize(windowID, width, height float64) {
	rtapp.AppWindowResize(int64(windowID), width, height)
}
func tynelAppWindowShow(windowID float64)  { rtapp.AppWindowShow(int64(windowID)) }
func tynelAppWindowHide(windowID float64)  { rtapp.AppWindowHide(int64(windowID)) }
func tynelAppWindowClose(windowID float64) { rtapp.AppWindowClose(int64(windowID)) }
func tynelAppWindowWidth(windowID float64) float64 {
	return rtapp.AppWindowWidth(int64(windowID))
}
func tynelAppWindowHeight(windowID float64) float64 {
	return rtapp.AppWindowHeight(int64(windowID))
}
func tynelAppWindowScale(windowID float64) float64 {
	return rtapp.AppWindowScale(int64(windowID))
}
func tynelAppWindowRequestFrame(windowID float64) {
	rtapp.AppWindowRequestFrame(int64(windowID))
}
func tynelAppWindowIsFrameLoopActive(windowID float64) bool {
	return rtapp.AppWindowIsFrameLoopActive(int64(windowID))
}
func tynelAppWindowNativeLayer(windowID float64) float64 {
	return float64(rtapp.AppWindowNativeLayer(int64(windowID)))
}
func tynelAppWindowSetImeRect(windowID, x, y, width, height float64) {
	rtapp.AppWindowSetIMERect(int64(windowID), x, y, width, height)
}
func tynelAppPollEventCount() float64 { return float64(rtapp.AppPollEventCount()) }
func tynelAppPollEventKind(index float64) float64 {
	return float64(rtapp.AppPollEventKind(int64(index)))
}
func tynelAppPollEventWindowID(index float64) float64 {
	return float64(rtapp.AppPollEventWindowID(int64(index)))
}
func tynelAppPollEventX(index float64) float64      { return rtapp.AppPollEventX(int64(index)) }
func tynelAppPollEventY(index float64) float64      { return rtapp.AppPollEventY(int64(index)) }
func tynelAppPollEventDeltaX(index float64) float64 { return rtapp.AppPollEventDeltaX(int64(index)) }
func tynelAppPollEventDeltaY(index float64) float64 { return rtapp.AppPollEventDeltaY(int64(index)) }
func tynelAppPollEventWidth(index float64) float64  { return rtapp.AppPollEventWidth(int64(index)) }
func tynelAppPollEventHeight(index float64) float64 { return rtapp.AppPollEventHeight(int64(index)) }
func tynelAppPollEventScale(index float64) float64  { return rtapp.AppPollEventScale(int64(index)) }
func tynelAppPollEventButton(index float64) float64 {
	return float64(rtapp.AppPollEventButton(int64(index)))
}
func tynelAppPollEventKeyCode(index float64) float64 {
	return float64(rtapp.AppPollEventKeyCode(int64(index)))
}
func tynelAppPollEventModifiers(index float64) float64 {
	return float64(rtapp.AppPollEventModifiers(int64(index)))
}
func tynelAppPollEventText(index float64) tynelString {
	return tynelrt.StringFromUTF8(rtapp.AppPollEventText(int64(index)))
}
func tynelAppPollEventPreeditStart(index float64) float64 {
	return float64(rtapp.AppPollEventPreeditStart(int64(index)))
}
func tynelAppPollEventPreeditEnd(index float64) float64 {
	return float64(rtapp.AppPollEventPreeditEnd(int64(index)))
}
func tynelAppClipboardReadText() tynelString {
	return tynelrt.StringFromUTF8(rtapp.AppClipboardReadText())
}
func tynelAppClipboardWriteText(text tynelString) {
	rtapp.AppClipboardWriteText(text.ToUTF8())
}

// Native ABI v1: @tynel/gfx（runtime/gfx）。
func tynelGfxCreateRenderer() float64          { return float64(rtgfx.GfxCreateRenderer()) }
func tynelGfxDestroyRenderer(id float64)       { rtgfx.GfxDestroyRenderer(int64(id)) }
func tynelGfxRendererBackend(id float64) tynelString {
	return tynelrt.StringFromUTF8(rtgfx.GfxRendererBackend(int64(id)))
}
func tynelGfxPresentLayer(id, layerPtr float64, dl *tynelBytes, physW, physH, scale float64, syncTx bool) bool {
	return rtgfx.GfxPresentLayer(int64(id), int64(layerPtr), dl, physW, physH, scale, syncTx)
}
func tynelGfxRenderOffscreen(id float64, dl *tynelBytes, physW, physH, scale float64) *tynelBytes {
	return rtgfx.GfxRenderOffscreen(int64(id), dl, physW, physH, scale)
}
func tynelGfxLastDrawCallCount(id float64) float64 {
	return float64(rtgfx.GfxLastDrawCallCount(int64(id)))
}
func tynelGfxLastInstanceCount(id float64) float64 {
	return float64(rtgfx.GfxLastInstanceCount(int64(id)))
}
func tynelGfxLastFrameTimeUs(id float64) float64 {
	return float64(rtgfx.GfxLastFrameTimeUs(int64(id)))
}
func tynelGfxPackRgba(r, g, b, a float64) float64 {
	return float64(rtgfx.GfxPackRgba(r, g, b, a))
}

// Native ABI v1: @tynel/font（runtime/font）。
func tynelFontLayoutText(text, fontName tynelString, fontSize, maxWidth, maxLines float64, ellipsis bool) float64 {
	return float64(rtfont.FontLayoutText(text.ToUTF8(), fontName.ToUTF8(), fontSize, maxWidth, int64(maxLines), ellipsis))
}
func tynelFontLayoutDestroy(handle float64) { rtfont.FontLayoutDestroy(int64(handle)) }
func tynelFontLayoutBackend(handle float64) tynelString {
	return tynelrt.StringFromUTF8(rtfont.FontLayoutBackend(int64(handle)))
}
func tynelFontLayoutWidth(handle float64) float64     { return rtfont.FontLayoutWidth(int64(handle)) }
func tynelFontLayoutHeight(handle float64) float64    { return rtfont.FontLayoutHeight(int64(handle)) }
func tynelFontLayoutLineCount(handle float64) float64 { return float64(rtfont.FontLayoutLineCount(int64(handle))) }
func tynelFontLayoutHitTest(handle, x, y float64) float64 {
	return float64(rtfont.FontLayoutHitTest(int64(handle), x, y))
}
func tynelFontLayoutCaretX(handle, utf16Offset float64) float64 {
	return rtfont.FontLayoutCaretX(int64(handle), int64(utf16Offset))
}
func tynelFontLayoutCaretY(handle, utf16Offset float64) float64 {
	return rtfont.FontLayoutCaretY(int64(handle), int64(utf16Offset))
}
func tynelFontLayoutCaretHeight(handle, utf16Offset float64) float64 {
	return rtfont.FontLayoutCaretHeight(int64(handle), int64(utf16Offset))
}
func tynelFontLayoutSelectionCount(handle, startUTF16, endUTF16 float64) float64 {
	return float64(rtfont.FontLayoutSelectionCount(int64(handle), int64(startUTF16), int64(endUTF16)))
}
func tynelFontLayoutSelectionX(handle, startUTF16, endUTF16, index float64) float64 {
	return rtfont.FontLayoutSelectionX(int64(handle), int64(startUTF16), int64(endUTF16), int64(index))
}
func tynelFontLayoutSelectionY(handle, startUTF16, endUTF16, index float64) float64 {
	return rtfont.FontLayoutSelectionY(int64(handle), int64(startUTF16), int64(endUTF16), int64(index))
}
func tynelFontLayoutSelectionWidth(handle, startUTF16, endUTF16, index float64) float64 {
	return rtfont.FontLayoutSelectionWidth(int64(handle), int64(startUTF16), int64(endUTF16), int64(index))
}
func tynelFontLayoutSelectionHeight(handle, startUTF16, endUTF16, index float64) float64 {
	return rtfont.FontLayoutSelectionHeight(int64(handle), int64(startUTF16), int64(endUTF16), int64(index))
}
func tynelFontLayoutEmitGlyphs(handle float64, dl *tynelBytes, originX, originY, colorRgba, scale float64) float64 {
	return float64(rtfont.FontLayoutEmitGlyphs(int64(handle), dl, originX, originY, int64(colorRgba), scale))
}
func tynelFontAtlasR8Count() float64    { return float64(rtfont.FontAtlasR8Count()) }
func tynelFontAtlasColorCount() float64 { return float64(rtfont.FontAtlasColorCount()) }
func tynelFontAtlasRevision() float64   { return float64(rtfont.FontAtlasRevision()) }
