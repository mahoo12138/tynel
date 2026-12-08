package abi

import (
	"strings"
	"testing"
)

func TestRuntimeABIV3SnapshotAndCHeader(t *testing.T) {
	if VersionV3String() != "tynel-runtime-abi/3" {
		t.Fatalf("VersionV3String() = %q, want tynel-runtime-abi/3", VersionV3String())
	}
	v3 := CurrentV3()
	if v3.NIRContract != "tynel-nir/7" {
		t.Fatalf("NIRContract = %q, want tynel-nir/7", v3.NIRContract)
	}
	if v3.Version != 3 || v3.SchemaVersion != 3 {
		t.Fatalf("Version/SchemaVersion = %d/%d, want 3/3", v3.Version, v3.SchemaVersion)
	}
	var hasMeta, hasCtor bool
	for _, l := range v3.Layouts {
		if l.Kind == "classMeta" {
			hasMeta = true
		}
		if l.Kind == "constructor" {
			hasCtor = true
		}
	}
	if !hasMeta || !hasCtor {
		t.Fatalf("ABI v3 布局必须包含 classMeta 与 constructor：hasMeta=%v hasCtor=%v", hasMeta, hasCtor)
	}
	if _, err := EncodeV3(); err != nil {
		t.Fatalf("EncodeV3() failed: %v", err)
	}
	hdr := EmitCHeaderV3()
	for _, want := range []string{"TYNEL_ABI_VERSION 3", "typedef struct TynelClassMeta", "typedef struct TynelConstructor", "TYNEL_CLASS_FLAG_ABSTRACT"} {
		if !strings.Contains(hdr, want) {
			t.Errorf("EmitCHeaderV3() missing %q", want)
		}
	}
}
