// Package unsupported 为非 macOS 平台提供可编译占位实现。
package unsupported

import (
	"errors"

	"github.com/Mahoo12138/tynel/runtime/platform"
)

var errUnsupported = errors.New("platform: 当前目标平台尚未实现原生 GUI 底座（Tier 1 仅支持 darwin/arm64）")

// Backend 占位实现。
type Backend struct{}

func New() *Backend { return &Backend{} }

func (*Backend) Name() string                                             { return "unsupported" }
func (*Backend) Run(func(platform.Backend)) error                         { return errUnsupported }
func (*Backend) Quit()                                                    {}
func (*Backend) PostMain(fn func())                                       { if fn != nil { fn() } }
func (*Backend) IsMainThread() bool                                       { return false }
func (*Backend) CreateWindow(platform.WindowOptions) (platform.Window, error) { return nil, errUnsupported }
func (*Backend) ClipboardReadText() string                                { return "" }
func (*Backend) ClipboardWriteText(string)                                {}
func (*Backend) SetMenu([]platform.MenuSpec, func(string))                {}
func (*Backend) PollEvents() []platform.Event                             { return nil }
