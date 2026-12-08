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
	if cRec.RuntimeABI != abi.VersionV3String() {
		t.Fatalf("c99 RuntimeABI=%q，期望 %q", cRec.RuntimeABI, abi.VersionV3String())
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

// TestS202C99ExplicitRejectionOfStage19Concurrency 验证 Stage 19 异步与 @tynel/sync
// 并发原语在 C99 差分后端按受控能力诊断显式拒绝，杜绝静默误编译。
func TestS202C99ExplicitRejectionOfStage19Concurrency(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	srcDir := t.TempDir()
	outDir := t.TempDir()

	cases := []struct {
		name     string
		src      string
		wantCode string
	}{
		{
			name: "sync-native-abi",
			src: `import { atomicIntLoad, atomicIntNew } from "@tynel/sync";
const a = atomicIntNew(1);
console.log(atomicIntLoad(a));
`,
			wantCode: "backend.unsupported-nir-op",
		},
		{
			name: "collections-list-type",
			src: `import { listLen, listNew } from "@tynel/collections";
const xs = listNew<number>();
console.log(listLen(xs));
`,
			wantCode: "backend.unsupported-nir-type",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(srcDir, tc.name+".ts")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0o600); err != nil {
				t.Fatalf("写入源码失败：%v", err)
			}
			res, err := h.Analyze(srcPath, "build", toolchain.Exec{})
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
			_, err = build.Run(build.Options{
				Root:        root,
				InputData:   nirBytes,
				Output:      toolchain.HostBinaryRelPath(filepath.Join(outDir, tc.name+"_c99")),
				BackendName: "c99",
			}, toolchain.Exec{})
			if err == nil {
				t.Fatalf("C99 后端应对 %s 显式拒绝，但构建成功了", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantCode) {
				t.Fatalf("期望错误包含 %s，实际：%v", tc.wantCode, err)
			}
		})
	}
}
