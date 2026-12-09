package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

// TestReleaseManifestCompleteness 验证统一 Release Manifest 完整采集全部 9 类必需维度，
// 且与 compiler/nir、compiler/abi、compiler/stdlib、后端 FeatureMatrix 实时一致。
func TestReleaseManifestCompleteness(t *testing.T) {
	root := repoRoot(t)
	m, err := BuildManifest(root, BuildOptions{})
	if err != nil {
		t.Fatalf("BuildManifest failed: %v", err)
	}
	if err := VerifyGitSHA(root, m); err != nil {
		t.Fatalf("VerifyGitSHA failed: %v", err)
	}
	if m.SchemaVersion != 1 {
		t.Fatalf("expected schemaVersion 1, got %d", m.SchemaVersion)
	}
	if m.Compiler.Version == "" || m.Compiler.Stage == "" || len(m.Compiler.GitSHA) != 40 {
		t.Fatalf("incomplete compiler info: %+v", m.Compiler)
	}
	if m.LanguageSpec.Version == "" || m.LanguageSpec.GrammarSummary.TotalUpstreamKinds != 351 {
		t.Fatalf("unexpected languageSpec: %+v", m.LanguageSpec)
	}
	if m.Frontend.Name != "typescript-go" || m.Frontend.Version != "typescript/v7.0.2" || len(m.Frontend.Commit) != 40 {
		t.Fatalf("unexpected frontend info: %+v", m.Frontend)
	}
	if m.NIR.SchemaVersion != nir.SchemaVersion || m.NIR.ContractVersion != nir.ContractVersion {
		t.Fatalf("NIR mismatch: got (%d, %s), want (%d, %s)",
			m.NIR.SchemaVersion, m.NIR.ContractVersion, nir.SchemaVersion, nir.ContractVersion)
	}
	if m.RuntimeABI.Latest != abi.VersionV4String() || m.RuntimeABI.NativeBindings <= 0 || m.RuntimeABI.NativeDigest == "" {
		t.Fatalf("unexpected runtimeAbi: %+v", m.RuntimeABI)
	}
	if m.StandardLibrary.Version != stdlib.VersionString() || m.StandardLibrary.Digest != stdlib.Digest() || m.StandardLibrary.ModuleCount != len(stdlib.Modules()) {
		t.Fatalf("stdlib mismatch: %+v", m.StandardLibrary)
	}
	if m.Toolchain.Version == "" || m.Toolchain.PatchSetSHA256 == "" || m.Toolchain.RuntimeSHA256 == "" {
		t.Fatalf("incomplete toolchain info: %+v", m.Toolchain)
	}
	if len(m.Backends) != 2 {
		t.Fatalf("expected 2 backends (c99, gofork), got %d", len(m.Backends))
	}
	for _, b := range m.Backends {
		if b.FeatureMatrix == nil || b.FeatureSummary.TypeKinds.Total == 0 || b.FeatureSummary.StmtOps.Total == 0 || b.FeatureSummary.ExprOps.Total == 0 {
			t.Fatalf("backend %s missing FeatureMatrix: %+v", b.Name, b)
		}
		if b.NIRContract != nir.ContractVersion {
			t.Fatalf("backend %s NIRContract=%q, want %q", b.Name, b.NIRContract, nir.ContractVersion)
		}
	}
	if gf := findBackend(m, "gofork"); gf == nil || gf.ABIVersion != abi.VersionV4String() {
		t.Fatalf("gofork backend mismatch: %+v", gf)
	}
	if cb := findBackend(m, "c99"); cb == nil || cb.ABIVersion != abi.VersionV4String() {
		t.Fatalf("c99 backend mismatch: %+v", cb)
	}
	if len(m.Validation.CIWorkflows) == 0 || len(m.Validation.AcceptanceReports) == 0 || m.Validation.LatestADR == "" {
		t.Fatalf("incomplete validation info: %+v", m.Validation)
	}
}

// TestReleaseManifestNoDrift 验证已提交的 docs/release-manifest.json 以及全部 5 份受管文档
// （README.md、LANGUAGE.md、ROADMAP.md、compatibility.md、release-v1-freeze.md）与当前源码零漂移。
func TestReleaseManifestNoDrift(t *testing.T) {
	root := repoRoot(t)
	m, err := BuildManifest(root, BuildOptions{})
	if err != nil {
		t.Fatalf("BuildManifest failed: %v", err)
	}
	if err := VerifyGitSHA(root, m); err != nil {
		t.Fatalf("VerifyGitSHA failed: %v", err)
	}
	wantJSON, err := FormatJSON(m)
	if err != nil {
		t.Fatalf("FormatJSON failed: %v", err)
	}
	gotJSON, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(manifestOutRelPath)))
	if err != nil {
		t.Fatalf("read %s: %v", manifestOutRelPath, err)
	}
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Fatalf("%s 与当前源码存在漂移，请运行 `go run ./tools/release-manifest` 同步", manifestOutRelPath)
	}
	if err := SyncDocs(root, m, true); err != nil {
		t.Fatalf("受管文档存在漂移: %v", err)
	}
}

// TestReleaseManifestDriftDetection 验证受管文档被人工改漂移后，SyncDocs(checkOnly=true) 能够可靠拦截。
func TestReleaseManifestDriftDetection(t *testing.T) {
	root := repoRoot(t)
	m, err := BuildManifest(root, BuildOptions{})
	if err != nil {
		t.Fatalf("BuildManifest failed: %v", err)
	}
	tmp := t.TempDir()
	for _, target := range managedDocs {
		src := filepath.Join(root, filepath.FromSlash(target.relPath))
		dst := filepath.Join(tmp, filepath.FromSlash(target.relPath))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := SyncDocs(tmp, m, true); err != nil {
		t.Fatalf("expected clean copy to pass check, got: %v", err)
	}
	readmePath := filepath.Join(tmp, "README.md")
	raw, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	mutated := strings.Replace(string(raw), "Schema 7", "Schema 6", 1)
	if mutated == string(raw) {
		t.Fatal("expected README.md to contain Schema 7")
	}
	if err := os.WriteFile(readmePath, []byte(mutated), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SyncDocs(tmp, m, true); err == nil {
		t.Fatal("expected SyncDocs checkOnly to detect drift in README.md")
	} else if !strings.Contains(err.Error(), "README.md") {
		t.Fatalf("unexpected drift error: %v", err)
	}
}
