package prof

import (
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func mustReadGzipPprof(t *testing.T, path string) []byte {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("打开采样文件 %s 失败：%v", path, err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("采样文件 %s 不是合法 gzip：%v", path, err)
	}
	defer zr.Close()
	raw, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("解压采样文件 %s 失败：%v", path, err)
	}
	if len(raw) == 0 {
		t.Fatalf("采样文件 %s 解压后为空", path)
	}
	return raw
}

func TestCPUProfileStartStopAndIdempotent(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "nested", "cpu.pprof")
	s, err := Start(ModeCPU, outPath)
	if err != nil {
		t.Fatalf("Start CPU 采样失败：%v", err)
	}
	var sum float64
	for i := 0; i < 200000; i++ {
		sum += float64(i) * 0.5
	}
	_ = sum
	if err := s.Stop(); err != nil {
		t.Fatalf("Stop CPU 采样失败：%v", err)
	}
	if err := s.Stop(); err != nil {
		t.Fatalf("重复 Stop 应幂等：%v", err)
	}
	raw := mustReadGzipPprof(t, outPath)
	if !strings.Contains(string(raw), "samples") {
		t.Errorf("CPU pprof 字符串表异常（长度 %d）", len(raw))
	}
}

func TestMemProfileCapturesAllocationsAndRestoresRate(t *testing.T) {
	beforeRate := runtime.MemProfileRate
	outPath := filepath.Join(t.TempDir(), "mem.pprof")
	s, err := Start(ModeMem, outPath)
	if err != nil {
		t.Fatalf("Start Mem 采样失败：%v", err)
	}
	if runtime.MemProfileRate != 1 {
		t.Fatalf("默认 MemProfileRate 应设为 1，实际 %d", runtime.MemProfileRate)
	}
	sink := make([][]byte, 0, 64)
	for i := 0; i < 64; i++ {
		sink = append(sink, make([]byte, 4096))
	}
	runtime.KeepAlive(sink)

	if err := s.Stop(); err != nil {
		t.Fatalf("Stop Mem 采样失败：%v", err)
	}
	if runtime.MemProfileRate != beforeRate {
		t.Fatalf("Stop 后应恢复原 MemProfileRate=%d，实际 %d", beforeRate, runtime.MemProfileRate)
	}
	raw := mustReadGzipPprof(t, outPath)
	if !strings.Contains(string(raw), "alloc_space") {
		t.Errorf("Mem pprof 应包含 alloc_space 样本类型")
	}
}

func TestStartRejectsInvalidModeAndEmptyPath(t *testing.T) {
	if _, err := Start("gpu", filepath.Join(t.TempDir(), "out.pprof")); err == nil {
		t.Fatal("未知采样模式应被拒绝")
	}
	if _, err := Start(ModeCPU, "   "); err == nil {
		t.Fatal("空输出路径应被拒绝")
	}
	t.Setenv(EnvMemRate, "bad-int")
	if _, err := Start(ModeMem, filepath.Join(t.TempDir(), "mem.pprof")); err == nil {
		t.Fatal("非法 TYNEL_MEM_PROFILE_RATE 应被拒绝")
	}
}
