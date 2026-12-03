package tynelrt

import "sync"

// ResourceScope 提供确定性、并发安全、幂等的 LIFO 受控资源释放作用域，
// 用于在异常栈展开或受控退出路径下保证文件句柄、连接与定时器等资源按逆序完整释放。
type ResourceScope struct {
	mu       sync.Mutex
	closed   bool
	cleanups []func()
}

// NewResourceScope 创建一个新的资源释放作用域。
func NewResourceScope() *ResourceScope {
	return &ResourceScope{}
}

// Defer 注册一个资源释放回调；若作用域已关闭则立即安全执行该回调。
func (s *ResourceScope) Defer(fn func()) {
	if s == nil || fn == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		runCleanupSafely(fn)
		return
	}
	s.cleanups = append(s.cleanups, fn)
	s.mu.Unlock()
}

// Close 幂等地按 LIFO 顺序执行全部已注册释放回调；单个回调异常不阻断其余资源释放。
func (s *ResourceScope) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	list := s.cleanups
	s.cleanups = nil
	s.mu.Unlock()

	for i := len(list) - 1; i >= 0; i-- {
		runCleanupSafely(list[i])
	}
}
