//go:build darwin && arm64

package darwin

import (
	"math"
	"time"
	"unicode/utf16"

	"github.com/Mahoo12138/tynel/runtime/platform"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/objc"
)

const nsNotFound = math.MaxUint64

type imeState struct {
	markedText    string
	markedUTF16   int
	selectedStart int
	selectedLen   int
	candX         float64
	candY         float64
	candW         float64
	candH         float64
}

func extractNSString(obj objc.ID) string {
	if obj == 0 {
		return ""
	}
	// insertText / setMarkedText 可能传入 NSString 或 NSAttributedString
	selString := objc.RegisterSelector("string")
	if objc.SendUint(obj, objc.RegisterSelector("respondsToSelector:"), uintptr(selString)) != 0 {
		obj = objc.Send(obj, selString)
	}
	return objc.GoStringFromNSString(obj)
}

func windowFromView(view objc.ID) *Window {
	winRegistryMu.RLock()
	w := winByNSView[view]
	winRegistryMu.RUnlock()
	return w
}

// registerIMEInputClientMethods 为 TynelMetalView 注册 NSTextInputClient 协议与全部回调方法，
// 支持原生 macOS 中文拼音/五笔/日文 IME 预编辑态、提交态与光标跟随候选框定位。
func registerIMEInputClientMethods(cls objc.Class) {
	objc.AddProtocol(cls, "NSTextInputClient")

	// - (void)insertText:(id)string replacementRange:(NSRange)replacementRange
	objc.AddMethod(cls, objc.RegisterSelector("insertText:replacementRange:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		w := windowFromView(objc.ID(f.X[0]))
		if w == nil {
			return
		}
		text := extractNSString(objc.ID(f.X[2]))
		w.mu.Lock()
		w.ime.markedText = ""
		w.ime.markedUTF16 = 0
		w.ime.selectedStart = 0
		w.ime.selectedLen = 0
		w.mu.Unlock()

		w.backend.pushEvent(platform.Event{
			Kind:        platform.EventIMECommit,
			WindowID:    w.id,
			Text:        text,
			TimestampNs: time.Now().UnixNano(),
		})
	}), "v@:@{_NSRange=QQ}")

	// - (void)setMarkedText:(id)string selectedRange:(NSRange)selectedRange replacementRange:(NSRange)replacementRange
	// arm64 AAPCS64: X0=self, X1=_cmd, X2=string, X3=sel.loc, X4=sel.len, X5=rep.loc, X6=rep.len
	objc.AddMethod(cls, objc.RegisterSelector("setMarkedText:selectedRange:replacementRange:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		w := windowFromView(objc.ID(f.X[0]))
		if w == nil {
			return
		}
		text := extractNSString(objc.ID(f.X[2]))
		selLoc := int(f.X[3])
		selLen := int(f.X[4])
		utf16Len := len(utf16.Encode([]rune(text)))
		if selLoc < 0 {
			selLoc = 0
		}
		if selLoc > utf16Len {
			selLoc = utf16Len
		}
		if selLen < 0 {
			selLen = 0
		}
		if selLoc+selLen > utf16Len {
			selLen = utf16Len - selLoc
		}

		w.mu.Lock()
		w.ime.markedText = text
		w.ime.markedUTF16 = utf16Len
		w.ime.selectedStart = selLoc
		w.ime.selectedLen = selLen
		w.mu.Unlock()

		w.backend.pushEvent(platform.Event{
			Kind:         platform.EventIMEPreedit,
			WindowID:     w.id,
			Text:         text,
			PreeditStart: int32(selLoc),
			PreeditEnd:   int32(selLoc + selLen),
			TimestampNs:  time.Now().UnixNano(),
		})
	}), "v@:@{_NSRange=QQ}{_NSRange=QQ}")

	// - (void)unmarkText
	objc.AddMethod(cls, objc.RegisterSelector("unmarkText"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		w := windowFromView(objc.ID(f.X[0]))
		if w == nil {
			return
		}
		w.mu.Lock()
		hadMarked := w.ime.markedText != ""
		w.ime.markedText = ""
		w.ime.markedUTF16 = 0
		w.ime.selectedStart = 0
		w.ime.selectedLen = 0
		w.mu.Unlock()

		if hadMarked {
			w.backend.pushEvent(platform.Event{
				Kind:        platform.EventIMEPreedit,
				WindowID:    w.id,
				Text:        "",
				TimestampNs: time.Now().UnixNano(),
			})
		}
	}), "v@:")

	// - (BOOL)hasMarkedText
	objc.AddMethod(cls, objc.RegisterSelector("hasMarkedText"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		w := windowFromView(objc.ID(f.X[0]))
		if w == nil {
			f.RetX0 = 0
			return
		}
		w.mu.Lock()
		has := w.ime.markedUTF16 > 0
		w.mu.Unlock()
		if has {
			f.RetX0 = 1
		} else {
			f.RetX0 = 0
		}
	}), "B@:")

	// - (NSRange)markedRange
	objc.AddMethod(cls, objc.RegisterSelector("markedRange"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		w := windowFromView(objc.ID(f.X[0]))
		if w == nil {
			f.RetX0 = nsNotFound
			f.RetX1 = 0
			return
		}
		w.mu.Lock()
		mlen := w.ime.markedUTF16
		w.mu.Unlock()
		if mlen <= 0 {
			f.RetX0 = nsNotFound
			f.RetX1 = 0
			return
		}
		f.RetX0 = 0
		f.RetX1 = uintptr(mlen)
	}), "{_NSRange=QQ}@:")

	// - (NSRange)selectedRange
	objc.AddMethod(cls, objc.RegisterSelector("selectedRange"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		w := windowFromView(objc.ID(f.X[0]))
		if w == nil {
			f.RetX0 = 0
			f.RetX1 = 0
			return
		}
		w.mu.Lock()
		sLoc := w.ime.selectedStart
		sLen := w.ime.selectedLen
		w.mu.Unlock()
		f.RetX0 = uintptr(sLoc)
		f.RetX1 = uintptr(sLen)
	}), "{_NSRange=QQ}@:")

	// - (NSRect)firstRectForCharacterRange:(NSRange)range actualRange:(NSRangePointer)actualRange
	// 返回屏幕坐标系下的 CGRect（D0..D3）以定位系统 IME 候选词弹窗。
	objc.AddMethod(cls, objc.RegisterSelector("firstRectForCharacterRange:actualRange:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		view := objc.ID(f.X[0])
		w := windowFromView(view)
		if w == nil {
			return
		}
		w.mu.Lock()
		localRect := objc.CGRect{
			Origin: objc.CGPoint{X: w.ime.candX, Y: w.ime.candY},
			Size:   objc.CGSize{Width: w.ime.candW, Height: w.ime.candH},
		}
		nsWin := w.nsWindow
		w.mu.Unlock()

		// 将翻转视图坐标系（左上原点）转换为窗口坐标系，再转换至屏幕坐标系
		var winRect objc.CGRect
		if view != 0 {
			var cf ffi.CallFrame
			cf.Fn = objc.MsgSendAddr()
			cf.X[0] = uintptr(view)
			cf.X[1] = uintptr(objc.RegisterSelector("convertRect:toView:"))
			cf.D[0] = ffi.Float64Bits(localRect.Origin.X)
			cf.D[1] = ffi.Float64Bits(localRect.Origin.Y)
			cf.D[2] = ffi.Float64Bits(localRect.Size.Width)
			cf.D[3] = ffi.Float64Bits(localRect.Size.Height)
			cf.X[2] = 0
			ffi.Call(&cf)
			winRect = objc.CGRect{
				Origin: objc.CGPoint{X: ffi.Float64FromBits(cf.RetD0), Y: ffi.Float64FromBits(cf.RetD1)},
				Size:   objc.CGSize{Width: ffi.Float64FromBits(cf.RetD2), Height: ffi.Float64FromBits(cf.RetD3)},
			}
		} else {
			winRect = localRect
		}

		screenRect := winRect
		if nsWin != 0 {
			var cf ffi.CallFrame
			cf.Fn = objc.MsgSendAddr()
			cf.X[0] = uintptr(nsWin)
			cf.X[1] = uintptr(objc.RegisterSelector("convertRectToScreen:"))
			cf.D[0] = ffi.Float64Bits(winRect.Origin.X)
			cf.D[1] = ffi.Float64Bits(winRect.Origin.Y)
			cf.D[2] = ffi.Float64Bits(winRect.Size.Width)
			cf.D[3] = ffi.Float64Bits(winRect.Size.Height)
			ffi.Call(&cf)
			screenRect = objc.CGRect{
				Origin: objc.CGPoint{X: ffi.Float64FromBits(cf.RetD0), Y: ffi.Float64FromBits(cf.RetD1)},
				Size:   objc.CGSize{Width: ffi.Float64FromBits(cf.RetD2), Height: ffi.Float64FromBits(cf.RetD3)},
			}
		}
		f.RetD0 = ffi.Float64Bits(screenRect.Origin.X)
		f.RetD1 = ffi.Float64Bits(screenRect.Origin.Y)
		f.RetD2 = ffi.Float64Bits(screenRect.Size.Width)
		f.RetD3 = ffi.Float64Bits(screenRect.Size.Height)
	}), "{CGRect={CGPoint=dd}{CGSize=dd}}@:{_NSRange=QQ}^{_NSRange=QQ}")

	// - (NSArray<NSAttributedStringKey> *)validAttributesForMarkedText
	objc.AddMethod(cls, objc.RegisterSelector("validAttributesForMarkedText"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		arr := objc.Send(objc.ID(objc.GetClass("NSArray")), objc.RegisterSelector("array"))
		f.RetX0 = uintptr(arr)
	}), "@@:")

	// - (NSAttributedString *)attributedSubstringForProposedRange:(NSRange)range actualRange:(NSRangePointer)actualRange
	objc.AddMethod(cls, objc.RegisterSelector("attributedSubstringForProposedRange:actualRange:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		f.RetX0 = 0
	}), "@@:{_NSRange=QQ}^{_NSRange=QQ}")

	// - (NSUInteger)characterIndexForPoint:(NSPoint)point
	objc.AddMethod(cls, objc.RegisterSelector("characterIndexForPoint:"), ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
		f.RetX0 = 0
	}), "Q@:{CGPoint=dd}")
}

// SetIMECandidateRect 记录当前输入框光标在窗口逻辑坐标系下的矩形（左上角原点）。
func (w *Window) SetIMECandidateRect(x, y, width, height float64) {
	w.mu.Lock()
	w.ime.candX = x
	w.ime.candY = y
	w.ime.candW = width
	w.ime.candH = height
	w.mu.Unlock()
}
