// Package rtprocess 提供 Native ABI v1 @tynel/process 的参数访问与受控退出实现。
package rtprocess

import (
	"os"
	"sync"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

var (
	testMu   sync.Mutex
	argsFunc = func() []string { return os.Args }
	exitFunc = os.Exit
)

func userArgCount() int {
	args := argsFunc()
	if len(args) <= 1 {
		return 0
	}
	return len(args) - 1
}

func ArgCount() float64 {
	return float64(userArgCount())
}

func ArgAt(index float64) tynelrt.String {
	args := argsFunc()
	count := len(args) - 1
	if count < 0 {
		count = 0
	}
	idx := tynelrt.RequireIntInRange("参数索引", index, 0, count-1)
	return tynelrt.StringFromUTF8(args[1+idx])
}

func Exit(code float64) {
	status := tynelrt.RequireIntInRange("退出状态码", code, 0, 255)
	tynelrt.RunExitHooks()
	exitFunc(status)
}
