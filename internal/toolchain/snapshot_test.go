package toolchain

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolchainGoldenSnapshot(t *testing.T) {
	root, ok := FindRoot(".")
	if !ok {
		t.Fatal("无法从测试目录定位仓库根")
	}
	got, err := EncodeSnapshot(root)
	if err != nil {
		t.Fatalf("生成工具链快照失败：%v", err)
	}
	goldenPath := filepath.Join("testdata", "toolchain.golden.json")
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("读取黄金快照 %s 失败：%v", goldenPath, err)
	}

	// 若当前在 source-bootstrap 模式下运行全量测试，验证 buildMode 字段合法后
	// 将其归一回 overlay 再比对确定性黄金快照；日常 overlay 模式下要求逐字节相等。
	var snap Snapshot
	if err := json.Unmarshal(got, &snap); err != nil {
		t.Fatalf("快照 JSON 非法：%v", err)
	}
	if snap.BuildMode == "source-bootstrap" {
		snap.BuildMode = ForkBuildModeOverlay
		normalized, err := json.MarshalIndent(snap, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		got = append(normalized, '\n')
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("工具链快照与黄金文件 %s 不一致：\n--- got ---\n%s\n--- want ---\n%s", goldenPath, got, want)
	}
	if strings.Contains(string(got), root) {
		t.Errorf("工具链快照不应包含宿主仓库绝对路径 %s", root)
	}
}

func TestBuildSnapshotUnbuiltAndRuntimeHashSkipsTests(t *testing.T) {
	root, _, _ := newForkFixture(t)
	writeFile(t, filepath.Join(root, filepath.FromSlash(SupportDir), "support.go"), "package main\n")
	writeFile(t, filepath.Join(root, filepath.FromSlash(RuntimeDir), "tynelrt", "string.go"), "package tynelrt\n")

	snap1, err := BuildSnapshot(root)
	if err != nil {
		t.Fatalf("BuildSnapshot 失败：%v", err)
	}
	if snap1.Version != ToolchainVersion || snap1.BuildMode != BuildModeUnbuilt {
		t.Fatalf("未构筑前快照状态不对：version=%q buildMode=%q", snap1.Version, snap1.BuildMode)
	}

	// 新增 runtime/*_test.go 不应改变 runtime.sha256。
	writeFile(t, filepath.Join(root, filepath.FromSlash(RuntimeDir), "tynelrt", "extra_test.go"), "package tynelrt\n")
	snap2, err := BuildSnapshot(root)
	if err != nil {
		t.Fatalf("新增测试文件后 BuildSnapshot 失败：%v", err)
	}
	if snap2.Runtime.SHA256 != snap1.Runtime.SHA256 {
		t.Errorf("runtime/*_test.go 变化改变了 runtime.sha256：%s != %s", snap2.Runtime.SHA256, snap1.Runtime.SHA256)
	}

	// 修改 runtime 生产文件必须改变 runtime.sha256。
	writeFile(t, filepath.Join(root, filepath.FromSlash(RuntimeDir), "tynelrt", "string.go"), "package tynelrt\n// changed\n")
	snap3, err := BuildSnapshot(root)
	if err != nil {
		t.Fatalf("修改生产源码后 BuildSnapshot 失败：%v", err)
	}
	if snap3.Runtime.SHA256 == snap1.Runtime.SHA256 {
		t.Error("runtime 生产源码变化没有改变 runtime.sha256")
	}

	// 锁文件与清单漂移必须拒绝生成快照。
	writeFile(t, filepath.Join(root, "toolchain", "go", "patches", "0001-gc-hook.patch"), samplePatch1+"\n# drift\n")
	_, err = BuildSnapshot(root)
	wantDiagCode(t, err, "fork.patch-mismatch")
}
