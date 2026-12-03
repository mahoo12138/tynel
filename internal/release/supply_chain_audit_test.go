package release

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestS144ReleaseSupplyChainDeterminismAndIntegrity 验证密封发行清单在相同输入下
// 逐字节确定、VerifyIfSealed 自动生效，且补丁文件或核心二进制任意单字节篡改均被精确拒绝。
func TestS144ReleaseSupplyChainDeterminismAndIntegrity(t *testing.T) {
	root, first := buildFixture(t)

	// 1. 同一目录二次 Collect 产出严格一致的清单 JSON
	second, err := Collect(root, Manifest{
		Name:        first.Name,
		Version:     first.Version,
		Commit:      first.Commit,
		Target:      first.Target,
		GeneratedAt: first.GeneratedAt,
	})
	if err != nil {
		t.Fatalf("二次 Collect 失败：%v", err)
	}
	b1, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := json.Marshal(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("密封发行清单非确定性：\n%s\n!=\n%s", b1, b2)
	}

	// 2. 在未缓存的新目录上先篡改 Go Fork 补丁文件，验证 VerifyIfSealed 拒绝且不缓存失败结果
	patchPath := filepath.Join(root, "toolchain", "go", "patches", "0001-gc-tynel-inject.patch")
	origPatch, err := os.ReadFile(patchPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(patchPath, append(origPatch, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	wantCode(t, VerifyIfSealed(root), "release.mismatch")

	// 恢复补丁文件后 VerifyIfSealed 立即通过
	if err := os.WriteFile(patchPath, origPatch, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifyIfSealed(root); err != nil {
		t.Fatalf("恢复补丁文件后 VerifyIfSealed 仍失败：%v", err)
	}

	// 4. 篡改核心修改版编译器二进制必须被拒绝
	compPath := filepath.Join(root, ".work", "bridge", "compile")
	origComp, err := os.ReadFile(compPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(compPath, []byte("evil-binary\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Verify(root), "release.mismatch")

	// 恢复并验证删除许可证文件被拒绝
	if err := os.WriteFile(compPath, origComp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "LICENSES", "go.LICENSE")); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Verify(root), "release.missing")
}
