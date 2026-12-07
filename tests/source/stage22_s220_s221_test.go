package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func runTynelDualBackendAndSema(t *testing.T, tynel, proj, entry, want string) {
	t.Helper()
	// 1. Default checker + GoFork backend
	runGo := exec.Command(tynel, "run", "--root", proj, entry)
	outGo, err := runGo.CombinedOutput()
	if err != nil {
		t.Fatalf("tynel run (gofork) 失败：%v\n%s", err, string(outGo))
	}
	if string(outGo) != want {
		t.Fatalf("GoFork 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outGo), want)
	}

	// 2. C99 backend differential check
	c99Bin := filepath.Join(t.TempDir(), toolchain.HostBinaryRelPath("app_c99"))
	bldC99 := exec.Command(tynel, "build", "--root", proj, "-o", c99Bin, entry)
	bldC99.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
	if outBld, err := bldC99.CombinedOutput(); err != nil {
		t.Fatalf("tynel build (c99) 失败：%v\n%s", err, string(outBld))
	}
	outC99, err := exec.Command(c99Bin).CombinedOutput()
	if err != nil {
		t.Fatalf("c99 二进制运行失败：%v\n%s", err, string(outC99))
	}
	if string(outC99) != want {
		t.Fatalf("C99 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outC99), want)
	}

	// 3. TYNEL_CHECKER=sema independent semantic check
	chkSema := exec.Command(tynel, "check", "--root", proj, entry)
	chkSema.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
	if outSema, err := chkSema.CombinedOutput(); err != nil {
		t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(outSema))
	}
}

// TestS220ImportAttributesRejected 验证 ES2025 导入/导出属性 (with { ... }) 被能力检查显式拒绝，不再静默忽略。
func TestS220ImportAttributesRejected(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	cases := []struct {
		name  string
		files map[string]string
		entry string
	}{
		{
			name: "import-with-attributes",
			files: map[string]string{
				"m.ts":    "export const x = 1;\n",
				"main.ts": "import { x } from \"./m.ts\" with { type: \"json\" };\nconsole.log(x);\n",
			},
			entry: "main.ts",
		},
		{
			name: "export-with-attributes",
			files: map[string]string{
				"m.ts":      "export const x = 1;\n",
				"barrel.ts": "export { x } from \"./m.ts\" with { type: \"json\" };\n",
				"main.ts":   "import { x } from \"./barrel.ts\";\nconsole.log(x);\n",
			},
			entry: "main.ts",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proj := t.TempDir()
			for f, content := range tc.files {
				if err := os.WriteFile(filepath.Join(proj, f), []byte(content), 0o600); err != nil {
					t.Fatalf("写入 %s 失败：%v", f, err)
				}
			}
			cmd := exec.Command(tynel, "check", "--root", proj, tc.entry)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("期望拒绝导入/导出属性，实际通过：%s", string(out))
			}
			exitErr, ok := err.(*exec.ExitError)
			if !ok || exitErr.ExitCode() != 3 {
				t.Fatalf("期望退出码 3 (Capability)，实际 %v，输出：%s", err, string(out))
			}
			if !strings.Contains(string(out), "cap.unsupported-syntax") {
				t.Fatalf("期望诊断码 cap.unsupported-syntax，实际：%s", string(out))
			}
		})
	}
}

// TestS221ShorthandPropertyAssignment 验证 S22.1a 对象属性简写 { x, y }：
// - 基本简写、与普通属性混用、可选属性目标形状
// - 与对象展开 {...base, x} 与覆盖 { x, ...override } 组合
// - 与判别联合类型组合
// - 跨模块导入标识符简写 { FACTOR }
// - GoFork / C99 双后端一致 + TYNEL_CHECKER=sema 通过
func TestS221ShorthandPropertyAssignment(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)
	proj := t.TempDir()

	files := map[string]string{
		"leaf.ts": `
export const FACTOR = 10;
export const TAG = "leaf";
`,
		"main.ts": `
import { FACTOR, TAG } from "./leaf.ts";

interface Point {
  x: number;
  y: number;
}

interface Config {
  host: string;
  port?: number;
}

type Event =
  | { kind: "add"; delta: number }
  | { kind: "label"; text: string };

function makePoint(x: number, y: number): Point {
  return { x, y };
}

function makeConfig(host: string): Config {
  return { host };
}

function makeEvent(delta: number): Event {
  const kind: "add" = "add";
  return { kind, delta };
}

function evalEvent(e: Event): string {
  if (e.kind === "add") {
    return "add:" + (e.delta === 7 ? "7" : "other");
  }
  return "label:" + e.text;
}

function run(): void {
  const x = 3;
  const y = 4;
  const p = makePoint(x, y);
  console.log(p.x + p.y);

  const mixed = { x, z: 20 };
  console.log(mixed.x + mixed.z);

  const cfg = makeConfig("127.0.0.1");
  console.log(cfg.host);
  console.log(cfg.port ?? 8080);

  const base = { a: 1, b: 2 };
  const b = 99;
  const merged = { ...base, b };
  console.log(merged.a + merged.b);

  const ev = makeEvent(7);
  console.log(evalEvent(ev));

  const cross = { FACTOR, TAG };
  console.log(cross.FACTOR);
  console.log(cross.TAG);
}

run();
`,
	}
	for f, content := range files {
		if err := os.WriteFile(filepath.Join(proj, f), []byte(content), 0o600); err != nil {
			t.Fatalf("写入 %s 失败：%v", f, err)
		}
	}

	want := strings.Join([]string{
		"7",
		"23",
		"127.0.0.1",
		"8080",
		"100",
		"add:7",
		"10",
		"leaf",
	}, "\n") + "\n"

	runTynelDualBackendAndSema(t, tynel, proj, "main.ts", want)
}

// TestS221EmptyStatement 验证 S22.1b 空语句 ; 在顶层、块内、if/while/for 中的无副作用处理。
func TestS221EmptyStatement(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)
	proj := t.TempDir()

	src := `
;
const topVal = 42;
;;

function run(): void {
  ;
  let count = 0;
  for (let i = 0; i < 3; i++) ;
  if (topVal === 42) { ; }
  else {
    count = 999;
  }
  while (count < 3) {
    ;
    count++;
  }
  console.log(topVal);
  console.log(count);
}

run();
;
`
	if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(src), 0o600); err != nil {
		t.Fatalf("写入 main.ts 失败：%v", err)
	}

	want := "42\n3\n"
	runTynelDualBackendAndSema(t, tynel, proj, "main.ts", want)
}

// TestS221NamespaceExport 验证 S22.1c 模块命名空间再导出 (export * as ns from "./m.ts")：
// - 直接导入 { leaf } 并访问 leaf.add / leaf.OFFSET
// - 标准库命名空间再导出 export * as math from "@tynel/math"
// - 链式命名空间访问 import * as barrel from "./barrel.ts"; barrel.leaf.add(...)
// - 二次具名重命名再导出 export { leaf as renamedLeaf } from "./barrel.ts"
// - GoFork / C99 双后端一致 + TYNEL_CHECKER=sema 通过
func TestS221NamespaceExport(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	t.Run("user-modules-dual-backend", func(t *testing.T) {
		proj := t.TempDir()
		files := map[string]string{
			"leaf.ts": `
export const OFFSET = 100;
export function add(a: number, b: number): number {
  return a + b + OFFSET;
}
`,
			"barrel.ts": `
export * as leaf from "./leaf.ts";
`,
			"rebarrel.ts": `
export { leaf as renamedLeaf } from "./barrel.ts";
`,
			"main.ts": `
import { leaf } from "./barrel.ts";
import * as barrel from "./barrel.ts";
import { renamedLeaf } from "./rebarrel.ts";

function run(): void {
  console.log(leaf.OFFSET);
  console.log(leaf.add(2, 3));
  console.log(barrel.leaf.add(4, 5));
  console.log(renamedLeaf.add(10, 20));
}

run();
`,
		}
		for f, content := range files {
			if err := os.WriteFile(filepath.Join(proj, f), []byte(content), 0o600); err != nil {
				t.Fatalf("写入 %s 失败：%v", f, err)
			}
		}

		want := strings.Join([]string{
			"100",
			"105",
			"109",
			"130",
		}, "\n") + "\n"

		runTynelDualBackendAndSema(t, tynel, proj, "main.ts", want)
	})

	t.Run("stdlib-reexport-gofork-and-sema", func(t *testing.T) {
		proj := t.TempDir()
		files := map[string]string{
			"barrel.ts": `
export * as math from "@tynel/math";
`,
			"main.ts": `
import { math } from "./barrel.ts";
import * as barrel from "./barrel.ts";

function run(): void {
  console.log(math.abs(-7));
  console.log(barrel.math.abs(-12));
}

run();
`,
		}
		for f, content := range files {
			if err := os.WriteFile(filepath.Join(proj, f), []byte(content), 0o600); err != nil {
				t.Fatalf("写入 %s 失败：%v", f, err)
			}
		}

		want := "7\n12\n"
		runGo := exec.Command(tynel, "run", "--root", proj, "main.ts")
		outGo, err := runGo.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run (gofork) 失败：%v\n%s", err, string(outGo))
		}
		if string(outGo) != want {
			t.Fatalf("GoFork 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outGo), want)
		}

		chkSema := exec.Command(tynel, "check", "--root", proj, "main.ts")
		chkSema.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if outSema, err := chkSema.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(outSema))
		}
	})
}
