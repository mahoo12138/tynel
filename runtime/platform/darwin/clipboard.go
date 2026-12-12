//go:build darwin && arm64

package darwin

import (
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/objc"
)

const pasteboardTypeUTF8String = "public.utf8-plain-text"

func clipboardReadFrom(pb objc.ID) string {
	var out string
	objc.WithAutoreleasePool(func() {
		if pb == 0 {
			return
		}
		pbType := objc.NSStringFromGo(pasteboardTypeUTF8String)
		ns := objc.Send(pb, objc.RegisterSelector("stringForType:"), uintptr(pbType))
		out = objc.GoStringFromNSString(ns)
	})
	return out
}

func clipboardWriteTo(pb objc.ID, text string) {
	objc.WithAutoreleasePool(func() {
		if pb == 0 {
			return
		}
		objc.Send(pb, objc.RegisterSelector("clearContents"))
		pbType := objc.NSStringFromGo(pasteboardTypeUTF8String)
		ns := objc.NSStringFromGo(text)
		objc.Send(pb, objc.RegisterSelector("setString:forType:"), uintptr(ns), uintptr(pbType))
	})
}

func generalPasteboard() objc.ID {
	ensureAppKit()
	cls := objc.ID(objc.GetClass("NSPasteboard"))
	return objc.Send(cls, objc.RegisterSelector("generalPasteboard"))
}

// ClipboardReadText 读取 macOS 系统剪贴板 UTF-8 文本。
func (b *Backend) ClipboardReadText() string {
	return clipboardReadFrom(generalPasteboard())
}

// ClipboardWriteText 写入 macOS 系统剪贴板 UTF-8 文本。
func (b *Backend) ClipboardWriteText(text string) {
	clipboardWriteTo(generalPasteboard(), text)
}
