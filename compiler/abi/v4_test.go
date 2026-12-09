package abi

import (
	"strings"
	"testing"
)

func TestRuntimeABIV4SnapshotAndCHeader(t *testing.T) {
	if VersionV4String() != "tynel-runtime-abi/4" {
		t.Fatalf("VersionV4String() = %q, want tynel-runtime-abi/4", VersionV4String())
	}
	v4 := CurrentV4()
	if v4.NIRContract != "tynel-nir/7" {
		t.Fatalf("NIRContract = %q, want tynel-nir/7", v4.NIRContract)
	}
	if v4.Version != 4 || v4.SchemaVersion != 4 {
		t.Fatalf("Version/SchemaVersion = %d/%d, want 4/4", v4.Version, v4.SchemaVersion)
	}
	wantKinds := map[string]bool{
		"list":          false,
		"map":           false,
		"set":           false,
		"bytes":         false,
		"stringBuilder": false,
	}
	for _, l := range v4.Layouts {
		if _, ok := wantKinds[l.Kind]; ok {
			wantKinds[l.Kind] = true
		}
	}
	for k, ok := range wantKinds {
		if !ok {
			t.Fatalf("ABI v4 布局缺少容器定义 %q", k)
		}
	}
	if !FrozenV4 {
		t.Fatal("FrozenV4 应为 true（Stage 24 冻结基线）")
	}
	enc1, err := EncodeV4()
	if err != nil {
		t.Fatalf("EncodeV4() failed: %v", err)
	}
	enc2, err := EncodeV4()
	if err != nil {
		t.Fatalf("second EncodeV4() failed: %v", err)
	}
	if string(enc1) != string(enc2) {
		t.Fatal("EncodeV4() 输出不具备确定性")
	}
	hdr := EmitCHeaderV4()
	for _, want := range []string{
		"TYNEL_ABI_VERSION 4",
		"typedef struct TynelList",
		"typedef struct TynelMap",
		"typedef struct TynelSet",
		"typedef struct TynelBytes",
		"typedef struct TynelStringBuilder",
		"void* payload;",
	} {
		if !strings.Contains(hdr, want) {
			t.Errorf("EmitCHeaderV4() missing %q", want)
		}
	}
}
