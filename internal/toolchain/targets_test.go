package toolchain

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildAndEncodeTargetsSnapshotDeterminism(t *testing.T) {
	root, ok := FindRoot(".")
	if !ok {
		t.Fatal("无法从测试目录定位仓库根")
	}

	b1, err := EncodeTargetsSnapshot(root)
	if err != nil {
		t.Fatalf("EncodeTargetsSnapshot 失败：%v", err)
	}
	b2, err := EncodeTargetsSnapshot(root)
	if err != nil {
		t.Fatalf("二次 EncodeTargetsSnapshot 失败：%v", err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatal("重复编码目标矩阵快照结果不一致")
	}
	if strings.Contains(string(b1), root) {
		t.Errorf("目标矩阵快照不应包含宿主仓库绝对路径 %s", root)
	}

	snap, err := BuildTargetsSnapshot(root)
	if err != nil {
		t.Fatalf("BuildTargetsSnapshot 失败：%v", err)
	}
	if snap.Host != "darwin/arm64" || snap.Primary != "darwin/arm64" || len(snap.Deferred) != 0 {
		t.Fatalf("主目标与延迟列表异常：%+v", snap)
	}
	if len(snap.Targets) != 4 {
		t.Fatalf("目标总数应为 4，实际 %d", len(snap.Targets))
	}

	want := map[string]struct {
		tier     int
		status   string
		format   string
		runnable bool
	}{
		"darwin/arm64":  {1, "compile-and-run-verified", "macho", true},
		"linux/arm64":   {2, "cross-compile-verified", "elf", false},
		"linux/amd64":   {2, "cross-compile-verified", "elf", false},
		"windows/amd64": {2, "cross-compile-verified", "pe32+", false},
	}
	for _, got := range snap.Targets {
		w, ok := want[got.Name]
		if !ok {
			t.Errorf("出现未预期目标 %q", got.Name)
			continue
		}
		if got.Tier != w.tier || got.Status != w.status || got.BinaryFormat != w.format || got.HostRunnable != w.runnable || got.CGOEnabled != "0" {
			t.Errorf("目标 %s 字段不符：got=%+v want=%+v", got.Name, got, w)
		}
	}

	// 验证 lock 文件篡改 tier2 状态时能发现与 natives 契约不一致。
	badLockDir := t.TempDir()
	writeFile(t, filepath.Join(badLockDir, filepath.FromSlash(LockPath)), `{
  "schemaVersion": 2,
  "go": { "version": "go1.27.3" },
  "targets": {
    "host": "darwin/arm64",
    "primary": "darwin/arm64",
    "tier1": [{"name": "darwin/arm64", "status": "compile-and-run-verified", "binaryFormat": "macho", "cgoEnabled": "0"}],
    "tier2": [
      {"name": "linux/arm64", "status": "compile-and-run-verified", "binaryFormat": "elf", "cgoEnabled": "0"},
      {"name": "linux/amd64", "status": "cross-compile-verified", "binaryFormat": "elf", "cgoEnabled": "0"},
      {"name": "windows/amd64", "status": "cross-compile-verified", "binaryFormat": "pe32+", "cgoEnabled": "0"}
    ],
    "deferred": []
  },
  "fork": {
    "toolchainVersion": "tynel-toolchain/1",
    "manifest": "toolchain/go/patches/manifest.json",
    "patchSetSha256": "`+strings.Repeat("a", 64)+`",
    "patches": [{"id": "p", "path": "x", "sha256": "`+strings.Repeat("b", 64)+`"}]
  }
}`)
	snapCorrupt, err := BuildTargetsSnapshot(badLockDir)
	if err != nil {
		t.Fatalf("即使声明有误也应由 TargetMatrix 强制修正 Tier 2 状态再核对：%v", err)
	}
	for _, tgt := range snapCorrupt.Targets {
		if tgt.Tier == 2 && (tgt.HostRunnable || tgt.Status != "cross-compile-verified") {
			t.Fatalf("Tier 2 目标 %s 不应被标记为可实机运行：%+v", tgt.Name, tgt)
		}
	}
}
