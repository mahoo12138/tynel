package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestDumpToolchainMatchesGoldenVersionAndToolchainCommand(t *testing.T) {
	root := realRepoRoot(t)

	var dumpOut, dumpErr bytes.Buffer
	if code := run([]string{"dump", "toolchain"}, &dumpOut, &dumpErr); code != diagnostic.ExitOK {
		t.Fatalf("dump toolchain 退出 %d，期望 0；stderr=%s", code, dumpErr.String())
	}
	if dumpErr.Len() != 0 {
		t.Fatalf("dump toolchain 不应写 stderr：%q", dumpErr.String())
	}

	var snap toolchain.Snapshot
	if err := json.Unmarshal(dumpOut.Bytes(), &snap); err != nil {
		t.Fatalf("dump toolchain 输出不是合法 JSON：%v\n%s", err, dumpOut.String())
	}
	if snap.Version != toolchain.ToolchainVersion || snap.Backend != toolchain.DefaultBackendName || snap.Target != "darwin/arm64" {
		t.Fatalf("dump toolchain 基础身份不符：%+v", snap)
	}

	goldenPath := filepath.Join(root, "internal", "toolchain", "testdata", "toolchain.golden.json")
	golden, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("读取黄金快照失败：%v", err)
	}
	gotBytes := dumpOut.Bytes()
	if snap.BuildMode == "source-bootstrap" {
		norm := snap
		norm.BuildMode = toolchain.ForkBuildModeOverlay
		raw, err := json.MarshalIndent(norm, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		gotBytes = append(raw, '\n')
	}
	if !bytes.Equal(gotBytes, golden) {
		t.Fatalf("tynel dump toolchain 与黄金快照 %s 不一致", goldenPath)
	}

	// 验证 version 与 toolchain 命令输出的工具链版本、构建模式、补丁集摘要与运行时摘要一致。
	var verOut, verErr bytes.Buffer
	if code := run([]string{"version"}, &verOut, &verErr); code != diagnostic.ExitOK {
		t.Fatalf("version 退出 %d，期望 0；stderr=%s", code, verErr.String())
	}
	var tcOut, tcErr bytes.Buffer
	if code := run([]string{"toolchain"}, &tcOut, &tcErr); code != diagnostic.ExitOK {
		t.Fatalf("toolchain 退出 %d，期望 0；stderr=%s", code, tcErr.String())
	}
	tokens := []string{
		snap.Version,
		"模式 " + snap.BuildMode,
		shortSHA(snap.Fork.PatchSetSHA256),
		shortSHA(snap.Runtime.SHA256),
		snap.UpstreamGo.Version,
		snap.Target,
	}
	for _, tok := range tokens {
		if !strings.Contains(verOut.String(), tok) {
			t.Errorf("version 输出缺少 %q：\n%s", tok, verOut.String())
		}
		if !strings.Contains(tcOut.String(), tok) {
			t.Errorf("toolchain 输出缺少 %q：\n%s", tok, tcOut.String())
		}
	}
	for _, route := range []string{"fork-compile", "toolexec"} {
		if !strings.Contains(tcOut.String(), route) {
			t.Errorf("toolchain 输出缺少 Fork 路由 %q：\n%s", route, tcOut.String())
		}
	}

	// 负向：dump toolchain 拒绝多余参数（退出 2）。
	var badOut, badErr bytes.Buffer
	if code := run([]string{"dump", "toolchain", "extra.ts"}, &badOut, &badErr); code != diagnostic.ExitUsage {
		t.Fatalf("dump toolchain 多余参数应退出 2，实际 %d；stderr=%s", code, badErr.String())
	}

	// 负向：不在项目目录内执行 dump toolchain 应按环境缺失退出 4。
	a := &app{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, runner: fakeRunner{}}
	if err := a.dump([]string{"toolchain"}); diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("非项目目录执行 dump toolchain 应退出 4，实际 %d（%v）", diagnostic.ExitCode(err), err)
	}
}
