package tynelrt

import "testing"

func TestLockMainThreadAndChecker(t *testing.T) {
	RegisterMainThreadChecker(nil)
	defer RegisterMainThreadChecker(nil)

	LockMainThread()
	if !MainThreadLocked() {
		t.Fatal("LockMainThread 后 MainThreadLocked 应为 true")
	}
	if !IsMainThread() {
		t.Fatal("未注册平台检测器时 IsMainThread 应回退为 true")
	}

	// 幂等重复调用不应异常
	LockMainThread()

	// 验证平台检测器注入与恢复
	RegisterMainThreadChecker(func() bool { return false })
	if IsMainThread() {
		t.Fatal("注册返回 false 的平台检测器后 IsMainThread 应为 false")
	}
	RegisterMainThreadChecker(func() bool { return true })
	if !IsMainThread() {
		t.Fatal("注册返回 true 的平台检测器后 IsMainThread 应为 true")
	}
}
