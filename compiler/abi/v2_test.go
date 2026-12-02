package abi

import (
	"bytes"
	"strings"
	"testing"
)

func TestRuntimeABIV2ContractAndZeroGoLeakage(t *testing.T) {
	v2 := CurrentV2()
	if VersionV2String() != "tynel-runtime-abi/2" {
		t.Fatalf("VersionV2String() = %q", VersionV2String())
	}
	if v2.NIRContract != "tynel-nir/6-frozen" {
		t.Fatalf("NIRContract = %q, want tynel-nir/6-frozen", v2.NIRContract)
	}
	if len(v2.Layouts) != 10 {
		t.Fatalf("expected 10 ABI v2 layouts, got %d", len(v2.Layouts))
	}
	if len(v2.Exits) != 9 {
		t.Fatalf("expected 9 exit codes (0..8), got %d", len(v2.Exits))
	}

	// 验证编码确定性，且不包含任何 Go 专属内部类型名。
	a, err := EncodeV2()
	if err != nil {
		t.Fatalf("EncodeV2 failed: %v", err)
	}
	b, err := EncodeV2()
	if err != nil {
		t.Fatalf("EncodeV2 second call failed: %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("EncodeV2 output is not deterministic")
	}

	raw := string(a)
	for _, forbidden := range []string{"float64", "interface{}", "reflect.", "unsafe.Pointer", "Go 切片"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("ABI v2 snapshot leaked Go-specific detail %q", forbidden)
		}
	}

	// 验证 C99 头文件包含核心 ABI v2 结构体与退出码宏。
	hdr := EmitCHeader()
	for _, want := range []string{
		"TYNEL_ABI_VERSION 2",
		"TYNEL_EXIT_DATA_ERROR 6",
		"TYNEL_EXIT_TEST_ASSERT 7",
		"TYNEL_EXIT_UNCAUGHT_EXCEPTION 8",
		"struct TynelObjectHeader",
		"struct TynelString",
		"struct TynelSlice",
		"struct TynelClosure",
		"struct TynelError",
		"struct TynelPromise",
	} {
		if !strings.Contains(hdr, want) {
			t.Errorf("EmitCHeader() missing %q", want)
		}
	}
}
