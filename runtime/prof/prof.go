// Package prof 提供按构建标签按需链接的 CPU 与内存性能分析适配器。
//
// 本包仅在使用 `-tags tynelprof` 编译的产物中接入固定支持入口；默认构建不
// 导入本包或标准库 `runtime/pprof`，以保持零运行时开销与零多余符号。
package prof

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// 支持的采样模式与环境变量名。
const (
	ModeCPU    = "cpu"
	ModeMem    = "mem"
	EnvOut     = "TYNEL_PROFILE_OUT"
	EnvMemRate = "TYNEL_MEM_PROFILE_RATE"
)

// Session 管理一次独立的 CPU 或堆内存采样会话，并在 Stop 时原子写盘。
type Session struct {
	mode        string
	outPath     string
	tmpPath     string
	tmpFile     *os.File
	prevMemRate int
	stopOnce    sync.Once
	stopErr     error
}

var (
	globalMu      sync.Mutex
	globalSession *Session
)

// Start 在 outPath 启动一次 CPU 或内存采样会话。产物先写入同目录临时文件，
// 待 Stop 完成后原子改名为 outPath。
func Start(mode, outPath string) (*Session, error) {
	if mode != ModeCPU && mode != ModeMem {
		return nil, fmt.Errorf("不支持的采样模式 %q；只支持 cpu 或 mem", mode)
	}
	outPath = strings.TrimSpace(outPath)
	if outPath == "" {
		return nil, fmt.Errorf("采样输出路径不能为空")
	}
	dir := filepath.Dir(outPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("无法创建采样输出目录 %s：%w", dir, err)
	}
	tmpFile, err := os.CreateTemp(dir, ".tynel-prof-*.pprof")
	if err != nil {
		return nil, fmt.Errorf("无法在 %s 创建临时采样文件：%w", dir, err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}

	s := &Session{
		mode:    mode,
		outPath: outPath,
		tmpPath: tmpPath,
		tmpFile: tmpFile,
	}

	switch mode {
	case ModeCPU:
		if err := pprof.StartCPUProfile(tmpFile); err != nil {
			cleanupTmp()
			return nil, fmt.Errorf("启动 CPU 采样失败：%w", err)
		}
	case ModeMem:
		s.prevMemRate = runtime.MemProfileRate
		rate := 1
		if raw := strings.TrimSpace(os.Getenv(EnvMemRate)); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 0 {
				cleanupTmp()
				return nil, fmt.Errorf("%s=%q 必须是非负整数", EnvMemRate, raw)
			}
			rate = parsed
		}
		runtime.MemProfileRate = rate
	}
	return s, nil
}

// Stop 结束本次采样并将标准 .pprof 数据原子写入目标路径。重复调用保持幂等。
func (s *Session) Stop() error {
	if s == nil {
		return nil
	}
	s.stopOnce.Do(func() {
		switch s.mode {
		case ModeCPU:
			pprof.StopCPUProfile()
		case ModeMem:
			defer func() {
				runtime.MemProfileRate = s.prevMemRate
			}()
			runtime.GC()
			if err := pprof.WriteHeapProfile(s.tmpFile); err != nil {
				_ = s.tmpFile.Close()
				_ = os.Remove(s.tmpPath)
				s.stopErr = fmt.Errorf("写入堆内存采样失败：%w", err)
				return
			}
		}
		if err := s.tmpFile.Sync(); err != nil {
			_ = s.tmpFile.Close()
			_ = os.Remove(s.tmpPath)
			s.stopErr = fmt.Errorf("刷新采样文件失败：%w", err)
			return
		}
		if err := s.tmpFile.Close(); err != nil {
			_ = os.Remove(s.tmpPath)
			s.stopErr = fmt.Errorf("关闭采样文件失败：%w", err)
			return
		}
		if err := os.Rename(s.tmpPath, s.outPath); err != nil {
			_ = os.Remove(s.tmpPath)
			s.stopErr = fmt.Errorf("发布采样文件 %s 失败：%w", s.outPath, err)
			return
		}
	})
	return s.stopErr
}

// Begin 根据 TYNEL_PROFILE_OUT（默认 ./<mode>.pprof）启动全局采样，
// 并登记受控退出钩子，确保提前退出时也能落盘采样数据。
func Begin(mode string) {
	outPath := strings.TrimSpace(os.Getenv(EnvOut))
	if outPath == "" {
		outPath = mode + ".pprof"
	}
	s, err := Start(mode, outPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tynel: 性能采样启动失败：%v\n", err)
		return
	}
	globalMu.Lock()
	globalSession = s
	globalMu.Unlock()
	tynelrt.RegisterExitHook(End)
}

// End 停止当前全局采样并写出 `.pprof` 文件。可安全重复调用。
func End() {
	globalMu.Lock()
	s := globalSession
	globalSession = nil
	globalMu.Unlock()
	if s == nil {
		return
	}
	if err := s.Stop(); err != nil {
		fmt.Fprintf(os.Stderr, "tynel: 性能采样保存失败：%v\n", err)
	}
}
