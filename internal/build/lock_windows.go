//go:build windows

package build

import (
	"errors"
	"os"
	"syscall"
	"unsafe"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

var (
	modkernel32      = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = modkernel32.NewProc("LockFileEx")
	procUnlockFileEx = modkernel32.NewProc("UnlockFileEx")
)

const (
	lockfileFailImmediately = 0x00000001
	lockfileExclusiveLock   = 0x00000002
	errLockViolation        = syscall.Errno(33) // ERROR_LOCK_VIOLATION
)

// outputLock 是 Windows 下同一输出路径的构建锁，使用 LockFileEx 非阻塞排他锁。
type outputLock struct {
	file *os.File
}

func acquireOutputLock(output string) (*outputLock, error) {
	p := newPublication(output)
	f, err := os.OpenFile(p.lock, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "build.output-unwritable", "无法在 %s 创建构建锁", p.lock).WithDetail(err.Error())
	}
	var ol syscall.Overlapped
	r1, _, e1 := procLockFileEx.Call(
		f.Fd(),
		uintptr(lockfileExclusiveLock|lockfileFailImmediately),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	if r1 == 0 {
		f.Close()
		if errors.Is(e1, errLockViolation) {
			return nil, diagnostic.New(diagnostic.Environment, "build.output-busy", "另一个构建正在写 %s；等它结束或换一个输出路径", output)
		}
		return nil, diagnostic.New(diagnostic.Environment, "build.lock-failed", "无法锁定输出 %s", output).WithDetail(e1.Error())
	}
	return &outputLock{file: f}, nil
}

func (l *outputLock) release() {
	if l == nil || l.file == nil {
		return
	}
	var ol syscall.Overlapped
	_, _, _ = procUnlockFileEx.Call(
		l.file.Fd(),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	_ = l.file.Close()
}
