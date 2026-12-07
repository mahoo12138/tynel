package host

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

type buildWritingRunner struct {
	delay   time.Duration
	calls   atomic.Int32
	payload string
}

func (r *buildWritingRunner) LookPath(name string) (string, error) { return name, nil }

func (r *buildWritingRunner) Run(name string, args ...string) (toolchain.Output, error) {
	return r.RunEnv(nil, name, args...)
}

func (r *buildWritingRunner) RunEnv(_ []string, _ string, args ...string) (toolchain.Output, error) {
	n := r.calls.Add(1)
	if r.delay > 0 {
		time.Sleep(r.delay)
	}
	var outPath string
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-o" {
			outPath = args[i+1]
			break
		}
	}
	if outPath == "" {
		return toolchain.Output{ExitCode: 1, Stderr: "missing -o flag"}, nil
	}
	content := r.payload
	if content == "" {
		content = fmt.Sprintf("built-host-%d", n)
	}
	if err := os.WriteFile(outPath, []byte(content), 0o755); err != nil {
		return toolchain.Output{ExitCode: 1, Stderr: err.Error()}, nil
	}
	return toolchain.Output{ExitCode: 0}, nil
}

// TestEnsureColdStartBuildsAtomically 验证冷启动（无宿主二进制与目录）时，
// Ensure 先构建到临时路径、原子替换宿主与戳记、不残留临时文件，且二次调用直接复用。
func TestEnsureColdStartBuildsAtomically(t *testing.T) {
	root := newRoot(t)
	runner := &buildWritingRunner{payload: "cold-start-binary"}

	h1, err := Ensure(root, runner, nil)
	if err != nil {
		t.Fatalf("冷启动 Ensure 失败：%v", err)
	}
	if runner.calls.Load() != 1 {
		t.Fatalf("冷启动应构建 1 次，实际 %d 次", runner.calls.Load())
	}
	data, err := os.ReadFile(h1.Path)
	if err != nil || string(data) != "cold-start-binary" {
		t.Fatalf("宿主二进制内容不符：got=%q err=%v", string(data), err)
	}

	entries, err := os.ReadDir(filepath.Dir(h1.Path))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("构建完成后不应残留临时文件：%s", e.Name())
		}
	}

	h2, err := Ensure(root, runner, nil)
	if err != nil {
		t.Fatalf("热启动 Ensure 失败：%v", err)
	}
	if h2.Path != h1.Path {
		t.Errorf("两次返回路径不一致：%q vs %q", h1.Path, h2.Path)
	}
	if runner.calls.Load() != 1 {
		t.Errorf("二次调用应复用已构建宿主，实际构建 %d 次", runner.calls.Load())
	}
}

// TestEnsureConcurrentBuildsOnce 验证多个并发调用方同时触发冷启动重建时，
// 互斥锁与二次戳记校验确保实际仅构建一次且所有调用方均获得一致可用的宿主。
func TestEnsureConcurrentBuildsOnce(t *testing.T) {
	root := newRoot(t)
	runner := &buildWritingRunner{
		delay:   60 * time.Millisecond,
		payload: "concurrent-host-binary",
	}

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	paths := make(chan string, workers)

	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			h, err := Ensure(root, runner, nil)
			if err != nil {
				errs <- err
				return
			}
			paths <- h.Path
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	close(paths)

	for err := range errs {
		t.Fatalf("并发 Ensure 失败：%v", err)
	}
	if got := runner.calls.Load(); got != 1 {
		t.Fatalf("并发冷启动应仅构建 1 次，实际构建 %d 次", got)
	}

	wantPath := filepath.Join(root, filepath.FromSlash(toolchain.HostBinaryRelPath(BinaryPath)))
	count := 0
	for p := range paths {
		count++
		if p != wantPath {
			t.Errorf("返回宿主路径=%q，期望 %q", p, wantPath)
		}
	}
	if count != workers {
		t.Fatalf("成功返回数=%d，期望 %d", count, workers)
	}
}

// TestEnsureCrossProcessLock 验证跨进程构建锁在两个独立操作系统进程之间真实互斥。
func TestEnsureCrossProcessLock(t *testing.T) {
	root := newRoot(t)
	lockPath := filepath.Join(root, filepath.FromSlash(LockPath))
	readyFile := filepath.Join(root, "lock-ready")
	releaseFile := filepath.Join(root, "lock-release")

	cmd := exec.Command(os.Args[0], "-test.run=TestHelperHoldBuildLock")
	cmd.Env = append(os.Environ(),
		"TYNEL_TEST_HOLD_LOCK=1",
		"TYNEL_TEST_LOCK_PATH="+lockPath,
		"TYNEL_TEST_READY_FILE="+readyFile,
		"TYNEL_TEST_RELEASE_FILE="+releaseFile,
	)
	if err := cmd.Start(); err != nil {
		t.Fatalf("启动持锁子进程失败：%v", err)
	}
	defer func() {
		_ = os.WriteFile(releaseFile, []byte("go"), 0o644)
		_ = cmd.Wait()
	}()

	// 等待子进程确认持锁。
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(readyFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("等待子进程持锁超时")
		}
		time.Sleep(15 * time.Millisecond)
	}

	acquired := make(chan time.Time, 1)
	go func() {
		unlock, err := acquireBuildLock(lockPath)
		if err != nil {
			return
		}
		acquired <- time.Now()
		unlock()
	}()

	select {
	case <-acquired:
		t.Fatal("子进程持锁期间，父进程不应提前拿到跨进程锁")
	case <-time.After(120 * time.Millisecond):
	}

	releaseAt := time.Now()
	if err := os.WriteFile(releaseFile, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case gotAt := <-acquired:
		if gotAt.Before(releaseAt) {
			t.Fatalf("父进程拿锁时间早于释放信号")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("子进程释放后，父进程等待跨进程锁超时")
	}
}

func TestHelperHoldBuildLock(t *testing.T) {
	if os.Getenv("TYNEL_TEST_HOLD_LOCK") != "1" {
		return
	}
	lockPath := os.Getenv("TYNEL_TEST_LOCK_PATH")
	readyFile := os.Getenv("TYNEL_TEST_READY_FILE")
	releaseFile := os.Getenv("TYNEL_TEST_RELEASE_FILE")

	unlock, err := acquireBuildLock(lockPath)
	if err != nil {
		t.Fatalf("子进程加锁失败：%v", err)
	}
	defer unlock()

	if err := os.WriteFile(readyFile, []byte("locked"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(releaseFile); err == nil {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
}
