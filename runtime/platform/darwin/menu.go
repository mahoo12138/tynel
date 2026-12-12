//go:build darwin && arm64

package darwin

import (
	"sync"

	"github.com/Mahoo12138/tynel/runtime/platform"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/ffi"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin/objc"
)

var (
	menuClassOnce sync.Once
	menuTargetCls objc.Class
	menuTargetObj objc.ID

	menuMu       sync.Mutex
	menuActions  = map[int64]string{}
	menuCallback func(string)
)

func ensureMenuTarget() objc.ID {
	menuClassOnce.Do(func() {
		ensureAppKit()
		super := objc.GetClass("NSObject")
		cls := objc.AllocateClassPair(super, "TynelMenuTarget", 0)
		imp := ffi.RegisterCallback(func(f *ffi.CallbackFrame) {
			sender := objc.ID(f.X[2])
			if sender == 0 {
				return
			}
			tag := objc.SendInt(sender, objc.RegisterSelector("tag"))
			menuMu.Lock()
			actionID := menuActions[tag]
			cb := menuCallback
			menuMu.Unlock()
			if cb != nil && actionID != "" {
				cb(actionID)
			}
		})
		objc.AddMethod(cls, objc.RegisterSelector("handleMenuAction:"), imp, "v@:@")
		objc.RegisterClassPair(cls)
		menuTargetCls = cls
		menuTargetObj = objc.Send(objc.Send(objc.ID(cls), objc.RegisterSelector("alloc")), objc.RegisterSelector("init"))
	})
	return menuTargetObj
}

// SetMenu 构建并挂载 macOS 原生顶部菜单栏（NSMenu / NSMenuItem）。
func (b *Backend) SetMenu(menus []platform.MenuSpec, onAction func(actionID string)) {
	ensureAppKit()
	objc.WithAutoreleasePool(func() {
		target := ensureMenuTarget()
		nsMenuCls := objc.ID(objc.GetClass("NSMenu"))
		nsMenuItemCls := objc.ID(objc.GetClass("NSMenuItem"))

		mainMenu := objc.Send(objc.Send(nsMenuCls, objc.RegisterSelector("alloc")), objc.RegisterSelector("init"))
		nextTag := int64(1)
		newActions := make(map[int64]string)

		selAlloc := objc.RegisterSelector("alloc")
		selInitTitle := objc.RegisterSelector("initWithTitle:")
		selInitItem := objc.RegisterSelector("initWithTitle:action:keyEquivalent:")
		selAddItem := objc.RegisterSelector("addItem:")
		selSetSubmenu := objc.RegisterSelector("setSubmenu:")
		selSetTarget := objc.RegisterSelector("setTarget:")
		selSetTag := objc.RegisterSelector("setTag:")
		selSeparator := objc.RegisterSelector("separatorItem")
		selAction := objc.RegisterSelector("handleMenuAction:")

		for _, m := range menus {
			topItem := objc.Send(objc.Send(nsMenuItemCls, selAlloc), objc.RegisterSelector("init"))
			subMenu := objc.Send(objc.Send(nsMenuCls, selAlloc), selInitTitle, uintptr(objc.NSStringFromGo(m.Title)))

			for _, item := range m.Items {
				if item.Separator {
					sep := objc.Send(nsMenuItemCls, selSeparator)
					objc.Send(subMenu, selAddItem, uintptr(sep))
					continue
				}
				mi := objc.Send(
					objc.Send(nsMenuItemCls, selAlloc),
					selInitItem,
					uintptr(objc.NSStringFromGo(item.Title)),
					uintptr(selAction),
					uintptr(objc.NSStringFromGo(item.Shortcut)),
				)
				tag := nextTag
				nextTag++
				newActions[tag] = item.ActionID
				objc.Send(mi, selSetTarget, uintptr(target))
				objc.Send(mi, selSetTag, uintptr(tag))
				objc.Send(subMenu, selAddItem, uintptr(mi))
			}

			objc.Send(topItem, selSetSubmenu, uintptr(subMenu))
			objc.Send(mainMenu, selAddItem, uintptr(topItem))
		}

		menuMu.Lock()
		menuActions = newActions
		menuCallback = onAction
		menuMu.Unlock()

		nsApp := objc.Send(objc.ID(objc.GetClass("NSApplication")), objc.RegisterSelector("sharedApplication"))
		objc.Send(nsApp, objc.RegisterSelector("setMainMenu:"), uintptr(mainMenu))
	})
}
