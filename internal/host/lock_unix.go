//go:build !windows

package host

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

var (
	inProcLocksMu sync.Mutex
	inProcLocks   = make(map[string]*sync.Mutex)
)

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

	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			_ = f.Close()
			mu.Unlock()
			return nil, diagnostic.New(diagnostic.Environment, "host.lock-failed", "无法获取前端宿主构建锁 %s", lockPath).WithDetail(err.Error())
		}
		break
	}

	released := false
	return func() {
		if released {
			return
		}
		released = true
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
		mu.Unlock()
	}, nil
}
