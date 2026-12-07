package release

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func write(t *testing.T, root, rel, content string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func writeJSON(t *testing.T, root, rel string, v any) {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, rel, string(append(data, '\n')), 0o644)
}

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func buildFixture(t *testing.T) (string, *Manifest) {
	t.Helper()
	root := t.TempDir()
	for _, rel := range RequiredFiles {
		mode := os.FileMode(0o644)
		if strings.HasPrefix(rel, "bin/") || strings.HasSuffix(rel, "compile") || strings.HasSuffix(rel, "consumer") || strings.HasSuffix(rel, "toolexec") {
			mode = 0o755
		}
		write(t, root, rel, "content of "+rel+"\n", mode)
	}

	patchRel := "toolchain/go/patches/0001-gc-tynel-inject.patch"
	patchBody := "--- a/x\n+++ b/x\n"
	write(t, root, patchRel, patchBody, 0o644)

	fm := &toolchain.ForkManifest{
		SchemaVersion:    toolchain.ForkManifestSchemaVersion,
		ToolchainVersion: toolchain.ToolchainVersion,
		UpstreamGo: toolchain.ForkUpstreamGo{
			Version:      "go1.27.3",
			SourceTag:    "go1.27.3",
			SourceCommit: "2aae1000ea1d4b28923b96db28acf4e3b99d6aff",
		},
		BuildTags: []string{"tynelgc"},
		Patches: []toolchain.ForkPatch{{
			ID:               "0001-gc-tynel-inject",
			File:             patchRel,
			Subsystem:        "compile",
			TargetFiles:      []string{"src/cmd/compile/internal/gc/main.go"},
			Strip:            1,
			BaseDir:          "src",
			Reason:           "hook",
			Tests:            []string{"./bridge/go/check"},
			UpstreamStrategy: "carry",
			SHA256:           shaHex(patchBody),
		}},
		Overlays: []toolchain.ForkOverlay{
			{Source: "toolchain/go/overlay/cmd/compile/internal/tynel/goir_adapter.go", Target: "src/cmd/compile/internal/tynel/goir_adapter.go", Subsystem: "compile", Reason: "adapter"},
			{Source: "toolchain/go/overlay/cmd/compile/internal/tynel/inject.go", Target: "src/cmd/compile/internal/tynel/inject.go", Subsystem: "compile", Reason: "inject"},
			{Source: "toolchain/go/overlay/cmd/compile/internal/tynel/pos.go", Target: "src/cmd/compile/internal/tynel/pos.go", Subsystem: "compile", Reason: "pos"},
		},
	}
	writeJSON(t, root, toolchain.ForkManifestPath, fm)
	patchSetSHA, err := fm.PatchSetDigest()
	if err != nil {
		t.Fatal(err)
	}

	lock := toolchain.Lock{SchemaVersion: toolchain.LockSchemaVersion}
	lock.Go.Version = "go1.27.3"
	lock.Go.SourceTag = "go1.27.3"
	lock.Go.SourceCommit = "2aae1000ea1d4b28923b96db28acf4e3b99d6aff"
	lock.Go.License = "BSD-3-Clause"
	lock.Targets.Host = "darwin/arm64"
	lock.Targets.Primary = "darwin/arm64"
	lock.Fork = toolchain.LockFork{
		ToolchainVersion: toolchain.ToolchainVersion,
		Manifest:         toolchain.ForkManifestPath,
		PatchSetSHA256:   patchSetSHA,
		Patches: []toolchain.LockPatch{{
			ID:     "0001-gc-tynel-inject",
			Path:   patchRel,
			SHA256: shaHex(patchBody),
		}},
	}
	writeJSON(t, root, toolchain.LockPath, lock)

	compileSHA := shaHex("content of .work/bridge/compile\n")
	toolexecSHA := shaHex("content of .work/bridge/toolexec\n")
	manifestBytes, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(toolchain.ForkManifestPath)))
	if err != nil {
		t.Fatal(err)
	}
	st := toolchain.ForkStamp{
		SchemaVersion:    toolchain.ForkStampSchemaVersion,
		BuildMode:        toolchain.ForkBuildModeOverlay,
		ToolchainVersion: toolchain.ToolchainVersion,
		UpstreamVersion:  "go1.27.3",
		UpstreamCommit:   "2aae1000ea1d4b28923b96db28acf4e3b99d6aff",
		CompilerSHA256:   compileSHA,
		ToolexecSHA256:   toolexecSHA,
		PatchSetSHA256:   patchSetSHA,
		BuiltAt:          "2026-11-26T00:00:00+08:00",
		Sources: map[string]string{
			toolchain.ForkManifestPath: shaHex(string(manifestBytes)),
		},
	}
	writeJSON(t, root, toolchain.ForkStampPath, st)
	write(t, root, "LICENSES/go.LICENSE", "go license\n", 0o644)

	m := Manifest{
		Name:        "tynel-test-darwin-arm64",
		Version:     "dev",
		Commit:      "abcdef0",
		Target:      "darwin/arm64",
		GeneratedAt: "2026-11-26T00:00:00+08:00",
	}
	collected, err := Collect(root, m)
	if err != nil {
		t.Fatal(err)
	}
	if err := Write(root, collected); err != nil {
		t.Fatal(err)
	}
	return root, collected
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) {
		t.Fatalf("错误不是诊断：%v", err)
	}
	if d.Code != code {
		t.Fatalf("错误码为 %q，期望 %q：%v", d.Code, code, err)
	}
	if d.Category != diagnostic.Environment {
		t.Fatalf("类别为 %v，期望环境缺失", d.Category)
	}
	if got := d.ExitCode(); got != diagnostic.ExitEnvironment {
		t.Fatalf("退出状态为 %d，期望 %d", got, diagnostic.ExitEnvironment)
	}
}

func TestCollectAndVerify(t *testing.T) {
	root, m := buildFixture(t)
	// RequiredFiles + 0001-gc-tynel-inject.patch + LICENSES/go.LICENSE
	if len(m.Files) != len(RequiredFiles)+2 {
		t.Fatalf("文件数为 %d，期望 %d", len(m.Files), len(RequiredFiles)+2)
	}
	if m.Files[0].Path != ".work/bridge/compile" {
		t.Errorf("清单应按路径排序，实际第一项 %q", m.Files[0].Path)
	}
	if m.Toolchain.Version != toolchain.ToolchainVersion || m.Toolchain.BuildMode != toolchain.ForkBuildModeOverlay {
		t.Errorf("toolchain 身份不对：%+v", m.Toolchain)
	}
	if _, err := os.Stat(filepath.Join(root, ManifestName)); err != nil {
		t.Fatalf("清单不存在：%v", err)
	}
	if err := Verify(root); err != nil {
		t.Fatalf("Verify 失败：%v", err)
	}
}

func TestVerifyRejectsMissingFile(t *testing.T) {
	root, _ := buildFixture(t)
	if err := os.Remove(filepath.Join(root, "bridge", "go", "support", "support.go")); err != nil {
		t.Fatal(err)
	}
	err := Verify(root)
	wantCode(t, err, "release.missing")
	if !strings.Contains(err.Error(), "support.go") {
		t.Errorf("错误应指出缺失文件：%v", err)
	}
}

func TestVerifyRejectsChangedFile(t *testing.T) {
	root, _ := buildFixture(t)
	write(t, root, "bridge/go/support/support.go", "tampered\n", 0o644)
	err := Verify(root)
	wantCode(t, err, "release.mismatch")
	if !strings.Contains(err.Error(), "support.go") {
		t.Errorf("错误应指出不匹配文件：%v", err)
	}
}

func TestVerifyRejectsModeChange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不支持 POSIX 执行权限位变更")
	}
	root, _ := buildFixture(t)
	if err := os.Chmod(filepath.Join(root, "bin", "tynel"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Verify(root), "release.mismatch")
}

func TestManifestRejectsUnsafePaths(t *testing.T) {
	root, m := buildFixture(t)
	m.Files = append(m.Files, FileSpec{Path: "../escape", SHA256: strings.Repeat("a", 64), Bytes: 1, Mode: "0644"})
	if err := Write(root, m); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Verify(root), "release.invalid")
}

func TestManifestRequiresEveryRequiredFile(t *testing.T) {
	root, m := buildFixture(t)
	filtered := m.Files[:0]
	for _, f := range m.Files {
		if f.Path != "go.mod" {
			filtered = append(filtered, f)
		}
	}
	m.Files = filtered
	if err := Write(root, m); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Verify(root), "release.invalid")
}

func TestVerifyIfSealedIgnoresDevelopmentTree(t *testing.T) {
	if err := VerifyIfSealed(t.TempDir()); err != nil {
		t.Fatalf("没有 release.json 不应校验：%v", err)
	}
}

func TestMalformedManifestIsExplicit(t *testing.T) {
	root := t.TempDir()
	write(t, root, ManifestName, "{not json", 0o644)
	_, err := IsSealed(root)
	if err != nil {
		t.Fatal(err)
	}
	wantCode(t, Verify(root), "release.invalid")
}

func TestManifestRecordsStdlibAndToolchainAndRejectsLegacySchema(t *testing.T) {
	root, m := buildFixture(t)
	if m.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("schemaVersion 为 %d，期望 %d", m.SchemaVersion, CurrentSchemaVersion)
	}
	if m.Stdlib.Version != "tynel-stdlib/1" || len(m.Stdlib.Modules) != 17 {
		t.Fatalf("stdlib 身份不对：%+v", m.Stdlib)
	}
	if m.Toolchain.Version != toolchain.ToolchainVersion || m.Toolchain.PatchSetSHA256 == "" || m.Toolchain.RuntimeSHA256 == "" {
		t.Fatalf("toolchain 身份不对：%+v", m.Toolchain)
	}

	for _, oldVer := range []int{1, 2} {
		m.SchemaVersion = oldVer
		if err := Write(root, m); err != nil {
			t.Fatal(err)
		}
		wantCode(t, Verify(root), "release.invalid")
	}
}

func TestVerifyRejectsToolchainTampering(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(m *Manifest)
		code   string
	}{
		{
			name:   "version mismatch",
			mutate: func(m *Manifest) { m.Toolchain.Version = "tynel-toolchain/99" },
			code:   "release.toolchain-mismatch",
		},
		{
			name:   "buildMode mismatch",
			mutate: func(m *Manifest) { m.Toolchain.BuildMode = "source-bootstrap" },
			code:   "release.toolchain-mismatch",
		},
		{
			name:   "patchSetSha256 mismatch",
			mutate: func(m *Manifest) { m.Toolchain.PatchSetSHA256 = strings.Repeat("0", 64) },
			code:   "release.toolchain-mismatch",
		},
		{
			name:   "runtimeSha256 mismatch",
			mutate: func(m *Manifest) { m.Toolchain.RuntimeSHA256 = strings.Repeat("1", 64) },
			code:   "release.toolchain-mismatch",
		},
		{
			name:   "compilerSha256 mismatch",
			mutate: func(m *Manifest) { m.Toolchain.CompilerSHA256 = strings.Repeat("2", 64) },
			code:   "release.toolchain-mismatch",
		},
		{
			name:   "toolexecSha256 mismatch",
			mutate: func(m *Manifest) { m.Toolchain.ToolexecSHA256 = strings.Repeat("3", 64) },
			code:   "release.toolchain-mismatch",
		},
		{
			name:   "invalid buildMode",
			mutate: func(m *Manifest) { m.Toolchain.BuildMode = "unknown-mode" },
			code:   "release.invalid",
		},
		{
			name:   "invalid patchSetSha256 hex",
			mutate: func(m *Manifest) { m.Toolchain.PatchSetSHA256 = "not-hex" },
			code:   "release.invalid",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, m := buildFixture(t)
			tc.mutate(m)
			if err := Write(root, m); err != nil {
				t.Fatal(err)
			}
			wantCode(t, Verify(root), tc.code)
		})
	}
}

func TestVerifyRejectsStdlibDigestMismatch(t *testing.T) {
	root, m := buildFixture(t)
	m.Stdlib.Digest = strings.Repeat("0", 64)
	if err := Write(root, m); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Verify(root), "release.stdlib-mismatch")
}

func TestVerifyRejectsNativeDigestMismatch(t *testing.T) {
	root, m := buildFixture(t)
	m.Stdlib.NativeDigest = strings.Repeat("f", 64)
	if err := Write(root, m); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Verify(root), "release.stdlib-mismatch")
}

func TestVerifyRejectsStdlibModuleMismatch(t *testing.T) {
	root, m := buildFixture(t)
	m.Stdlib.Modules[0].SHA256 = strings.Repeat("a", 64)
	if err := Write(root, m); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Verify(root), "release.stdlib-mismatch")
}

func TestManifestRejectsInvalidStdlibMetadata(t *testing.T) {
	root, m := buildFixture(t)
	m.Stdlib.Modules = []StdlibModule{{Specifier: "bad/pkg", SHA256: strings.Repeat("b", 64)}}
	if err := Write(root, m); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Verify(root), "release.invalid")
}
