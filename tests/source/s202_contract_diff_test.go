package sourcetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS202GoForkVsC99Stage17To18Differential 验证 Stage 17-18 同步语言特性
// （satisfies、unknown 类型空间、namespace、#private、using、[Symbol.dispose]、for...in）
// 在同一份 NIR Schema 6 下经 Go Fork 与 C99 双后端编译运行的输出、stderr 与退出码完全一致。
func TestS202GoForkVsC99Stage17To18Differential(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	srcDir := t.TempDir()
	outDir := t.TempDir()

	src := `type Top = unknown;

interface Spec {
  readonly label: string;
  readonly weight: number;
}

namespace Audit {
  export class Resource {
    readonly #secret: string;
    readonly name: string;
    active: boolean;

    constructor(name: string, secret: string) {
      this.name = name;
      this.#secret = secret;
      this.active = true;
    }

    peek(): string {
      return this.name + ":" + this.#secret;
    }

    [Symbol.dispose](): void {
      this.active = false;
      console.log("dispose:" + this.name);
    }
  }
}

function run(): void {
  const cfg = {
    label: "s202",
    weight: 7,
  } satisfies Spec;
  const _top = cfg satisfies Top;

  let keys = "";
  for (const k in cfg) {
    if (keys.length > 0) {
      keys = keys + ",";
    }
    keys = keys + k;
  }
  console.log("cfg:" + cfg.label + ":" + keys);

  {
    using a = new Audit.Resource("first", "s1");
    using b = new Audit.Resource("second", "s2");
    console.log("peek:" + a.peek() + "|" + b.peek());
    let pubFields = "";
    for (const f in a) {
      if (pubFields.length > 0) {
        pubFields = pubFields + ",";
      }
      pubFields = pubFields + f;
    }
    console.log("fields:" + pubFields);
  }
  console.log("after-using");
}

run();
`
	srcPath := filepath.Join(srcDir, "s202_sync_diff.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入源码失败：%v", err)
	}

	res, err := h.Analyze(srcPath, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("前端分析失败：%v", err)
	}
	if code := res.ExitCode(); code != 0 {
		t.Fatalf("分析阶段期望退出 0，实际 %d：diag=%+v cap=%+v", code, res.Diagnostics, res.Capability)
	}
	if res.NIR.SchemaVersion != nir.SchemaVersion {
		t.Fatalf("NIR SchemaVersion=%d，期望冻结版本 %d", res.NIR.SchemaVersion, nir.SchemaVersion)
	}
	if err := nir.Verify(res.NIR); err != nil {
		t.Fatalf("nir.Verify 失败：%v", err)
	}
	nirBytes, err := nir.EncodeBytes(res.NIR)
	if err != nil {
		t.Fatalf("NIR 编码失败：%v", err)
	}

	goRec, err := build.Run(build.Options{
		Root:        root,
		InputData:   nirBytes,
		Output:      toolchain.HostBinaryRelPath(filepath.Join(outDir, "s202_gofork")),
		BackendName: "gofork",
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("gofork 构建失败：%v", err)
	}
	cRec, err := build.Run(build.Options{
		Root:        root,
		InputData:   nirBytes,
		Output:      toolchain.HostBinaryRelPath(filepath.Join(outDir, "s202_c99")),
		BackendName: "c99",
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("c99 构建失败：%v", err)
	}
	if cRec.RuntimeABI != abi.VersionV4String() {
		t.Fatalf("c99 RuntimeABI=%q，期望 %q", cRec.RuntimeABI, abi.VersionV4String())
	}

	goOut, goErr, goCode := runArtifactStreams(t, goRec.Output.Path)
	cOut, cErr, cCode := runArtifactStreams(t, cRec.Output.Path)

	wantOut := strings.Join([]string{
		"cfg:s202:label,weight",
		"peek:first:s1|second:s2",
		"fields:name,active",
		"dispose:second",
		"dispose:first",
		"after-using",
	}, "\n") + "\n"

	if goCode != 0 || cCode != 0 {
		t.Fatalf("退出码异常：gofork=%d c99=%d\ngofork stderr=%q\nc99 stderr=%q", goCode, cCode, goErr, cErr)
	}
	if goErr != "" || cErr != "" {
		t.Fatalf("期望 stderr 为空：gofork=%q c99=%q", goErr, cErr)
	}
	if goOut != wantOut || cOut != wantOut {
		t.Fatalf("双后端输出不符：\nwant:\n%q\ngofork:\n%q\nc99:\n%q", wantOut, goOut, cOut)
	}
}

// TestS202C99ExplicitRejectionOfStage19Concurrency 验证 C99 后端对未知/未实现 NIR 操作仍显式拒绝，
// 同时验证 @tynel/net 已在 C99 后端具备完整异步能力（不再被拒绝）。
func TestS202C99ExplicitRejectionOfStage19Concurrency(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	srcDir := t.TempDir()
	outDir := t.TempDir()

	// 1. 验证 @tynel/net 现已在 C99 后端正常构建运行（Phase 4b-3 已完成 333/333 Native ABI v1 覆盖）
	netSrc := `import { dnsLookup } from "@tynel/net";
async function run(): Promise<void> {
  const r = await dnsLookup("localhost");
  console.log(r.ok);
}
run();
`
	netPath := filepath.Join(srcDir, "net_ok.ts")
	if err := os.WriteFile(netPath, []byte(netSrc), 0o600); err != nil {
		t.Fatalf("写入源码失败：%v", err)
	}
	res, err := h.Analyze(netPath, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("前端分析失败：%v", err)
	}
	if code := res.ExitCode(); code != 0 {
		t.Fatalf("分析阶段期望退出 0，实际 %d：diag=%+v cap=%+v", code, res.Diagnostics, res.Capability)
	}
	nirBytes, err := nir.EncodeBytes(res.NIR)
	if err != nil {
		t.Fatalf("NIR 编码失败：%v", err)
	}
	cRec, err := build.Run(build.Options{
		Root:        root,
		InputData:   nirBytes,
		Output:      toolchain.HostBinaryRelPath(filepath.Join(outDir, "net_ok_c99")),
		BackendName: "c99",
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("C99 后端构建 @tynel/net 失败：%v", err)
	}
	cOut, cErr, cCode := runArtifactStreams(t, cRec.Output.Path)
	if cCode != 0 || cErr != "" || cOut != "true\n" {
		t.Fatalf("C99 @tynel/net 运行结果不符：code=%d stdout=%q stderr=%q", cCode, cOut, cErr)
	}

	// 2. 验证 C99 仍未支持的 NIR 类型（TypeKindIntersect）在构建前被显式拒绝（backend.unsupported-nir-type）
	badMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: 8, Kind: nir.TypeKindObject, Name: "A", Properties: []nir.TypeProperty{{Name: "a", Type: nir.TypeNumber}}},
			{ID: 9, Kind: nir.TypeKindObject, Name: "B", Properties: []nir.TypeProperty{{Name: "b", Type: nir.TypeString}}},
			{ID: 10, Kind: nir.TypeKindIntersect, Members: []int{8, 9}},
		},
		Entry: "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				{Op: nir.OpReturn},
			},
		}},
	}
	badBytes, err := nir.EncodeBytes(badMod)
	if err != nil {
		t.Fatalf("badMod 编码失败：%v", err)
	}
	_, err = build.Run(build.Options{
		Root:        root,
		InputData:   badBytes,
		Output:      toolchain.HostBinaryRelPath(filepath.Join(outDir, "bad_type_c99")),
		BackendName: "c99",
	}, toolchain.Exec{})
	if err == nil || !strings.Contains(err.Error(), "backend.unsupported-nir-type") {
		t.Fatalf("期望错误包含 backend.unsupported-nir-type，实际：%v", err)
	}
}
