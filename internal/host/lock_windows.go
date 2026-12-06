//go:build windows

package host

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

var (
	kernel32DLL   = syscall.NewLazyDLL("kernel32.dll")
	procLockEx    = kernel32DLL.NewProc("LockFileEx")
	procUnlockEx  = kernel32DLL.NewProc("UnlockFileEx")
	inProcLocksMu sync.Mutex
	inProcLocks   = make(map[string]*sync.Mutex)
)

const lockfileExclusiveLock = 0x00000002

func getInProcLock(path string) *sync.Mutex {
	inProcLocksMu.Lock()
	defer inProcLocksMu.Unlock()
	m, ok := inProcLocks[path]
	if !ok {
		m = &sync.Mutex{}
		inProcLocks[path] = m
	}
	return m
}

// acquireBuildLock 获取跨进程与进程内互斥锁，串行化前端宿主的构建与替换。
func acquireBuildLock(lockPath string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "host.lock-failed", "无法创建锁目录 %s", filepath.Dir(lockPath)).WithDetail(err.Error())
	}

	absPath, err := filepath.Abs(lockPath)
	if err != nil {
		absPath = lockPath
	}
	mu := getInProcLock(absPath)
	mu.Lock()

	f, err := os.OpenFile(absPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		mu.Unlock()
		return nil, diagnostic.New(diagnostic.Environment, "host.lock-failed", "无法打开前端宿主构建锁 %s", lockPath).WithDetail(err.Error())
	}

	var ol syscall.Overlapped
	r1, _, e1 := procLockEx.Call(
		f.Fd(),
		uintptr(lockfileExclusiveLock),
		0,
		1,
		0,
		uintptr(unsafe.Pointer(&ol)),
	)
	if r1 == 0 {
		_ = f.Close()
		mu.Unlock()
		return nil, diagnostic.New(diagnostic.Environment, "host.lock-failed", "无法获取前端宿主构建锁 %s", lockPath).WithDetail(e1.Error())
	}

	released := false
	return func() {
		if released {
			return
		}
		released = true
		var uol syscall.Overlapped
		_, _, _ = procUnlockEx.Call(
			f.Fd(),
			0,
			1,
			0,
			uintptr(unsafe.Pointer(&uol)),
		)
		_ = f.Close()
		mu.Unlock()
	}, nil
}
