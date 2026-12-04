package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS183SingleFileNamespace 验证 Stage 18 S18.3 单文件 namespace：
// - 命名空间内 const、私有非导出辅助常量、函数、类（new 与 instanceof）、枚举
// - 嵌套 export namespace Inner、点分路径 namespace A.B、同名 namespace 合并
// - 纯类型 namespace 与纯类型 declare namespace（编译期擦除，零运行时代码）
// - 默认模式与 TYNEL_CHECKER=sema 独立语义检查模式均通过
func TestS183SingleFileNamespace(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
namespace MathUtil {
  const secret = 10;
  export const base = 5;
  export function add(a: number, b: number): number {
    return a + b + secret;
  }
  export class Box {
    value: number;
    constructor(v: number) {
      this.value = v;
    }
    get(): number {
      return this.value;
    }
  }
  export enum Kind {
    A = 1,
    B = 2,
  }
  export namespace Inner {
    export const factor = 3;
    export function mul(x: number): number {
      return x * factor;
    }
  }
}

namespace MathUtil {
  export function doubleBase(): number {
    return MathUtil.base * 2;
  }
}

namespace A.B {
  export const tag = "ab";
}

namespace PureTypes {
  export interface Pair {
    x: number;
    y: number;
  }
}

declare namespace AmbientTypes {
  export interface Tag {
    label: string;
  }
}

function run(): void {
  const p: PureTypes.Pair = { x: 1, y: 2 };
  const t: AmbientTypes.Tag = { label: "ok" };
  const box = new MathUtil.Box(42);
  console.log(MathUtil.add(1, 2));
  console.log(MathUtil.doubleBase());
  console.log(MathUtil.Inner.mul(4));
  console.log(box.get());
  console.log(box instanceof MathUtil.Box);
  console.log(MathUtil.Kind.B);
  console.log(A.B.tag);
  console.log(p.x + p.y);
  console.log(t.label);
}

run();
`
	bin := buildInlineSource(t, root, h, "s183-namespace-single", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s183-namespace-single 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"13",
		"10",
		"12",
		"42",
		"true",
		"2",
		"ab",
		"3",
		"ok",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}

	// 同时验证 TYNEL_CHECKER=sema 独立语义检查通过。
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "single.ts"), []byte(src), 0o600); err != nil {
		t.Fatalf("写入 single.ts 失败：%v", err)
	}
	tynel := filepath.Join(root, "bin", "tynel")
	cmd := exec.Command(tynel, "check", "--root", proj, "single.ts")
	cmd.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("TYNEL_CHECKER=sema check single.ts 失败：%v\n%s", err, string(out))
	}
}

// TestS183CrossModuleNamespaceAndAugmentation 验证 Stage 18 S18.3 跨模块 export namespace 与纯类型 declare module 增强：
// - import { Utils } / import { Utils as U } / import * as M
// - 跨模块嵌套命名空间成员调用、常量读取、类构造与 instanceof
// - declare module "./base_mod.ts" 纯类型模块增强（编译期擦除）
// - 默认模式与 TYNEL_CHECKER=sema 独立语义检查均通过
func TestS183CrossModuleNamespaceAndAugmentation(t *testing.T) {
	root := repoRoot(t)
	proj := t.TempDir()

	files := map[string]string{
		"utils.ts": `
export namespace Utils {
  export const VERSION = 7;
  export function inc(x: number): number {
    return x + 1;
  }
  export class Counter {
    n: number;
    constructor(n: number) {
      this.n = n;
    }
    read(): number {
      return this.n;
    }
  }
  export namespace Sub {
    export function dbl(x: number): number {
      return x * 2;
    }
  }
}
`,
		"base_mod.ts": `
export interface Config {
  host: string;
}
export function makeConfig(h: string): Config {
  return { host: h };
}
`,
		"main.ts": `
import { Utils } from "./utils.ts";
import { Utils as U } from "./utils.ts";
import * as M from "./utils.ts";
import { makeConfig } from "./base_mod.ts";

declare module "./base_mod.ts" {
  export interface ExtraMeta {
    env: string;
  }
}

function run(): void {
  const c = new Utils.Counter(10);
  const cfg = makeConfig("localhost");
  console.log(Utils.VERSION);
  console.log(Utils.inc(5));
  console.log(U.Sub.dbl(6));
  console.log(M.Utils.Sub.dbl(9));
  console.log(c.read());
  console.log(c instanceof U.Counter);
  console.log(cfg.host);
}

run();
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(proj, name), []byte(content), 0o600); err != nil {
			t.Fatalf("写入 %s 失败：%v", name, err)
		}
	}

	bin := buildMultiModuleCLI(t, root, proj, "main.ts", "s183-namespace-multi")
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s183-namespace-multi 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"7",
		"6",
		"12",
		"18",
		"10",
		"true",
		"localhost",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}

	tynel := filepath.Join(root, "bin", "tynel")
	cmd := exec.Command(tynel, "check", "--root", proj, "main.ts")
	cmd.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("TYNEL_CHECKER=sema check main.ts 失败：%v\n%s", err, string(out))
	}
}

// TestS183NamespaceNegativeRejects 验证 S18.3 负向拒绝边界：
// 非 .d.ts 文件中的 declare module 值增强与 declare namespace 环境值声明必须按 cap.unsupported-declaration 拒绝（退出码 3）。
func TestS183NamespaceNegativeRejects(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	// 1. 单文件 declare namespace 环境值声明应按 cap.unsupported-declaration 拒绝（退出 3）。
	t.Run("ambient-namespace-value", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "ambient-namespace-value.ts")
		src := `declare namespace Ext { export const x: number; } console.log(Ext.x);`
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入源码失败：%v", err)
		}
		res, err := h.Analyze(f, "check", toolchain.Exec{})
		if err != nil {
			t.Fatalf("前端失败：%v", err)
		}
		if res.ExitCode() != 3 {
			t.Fatalf("期望能力拒绝退出 3，实际 %d：diag=%+v cap=%+v", res.ExitCode(), res.Diagnostics, res.Capability)
		}
		found := false
		for _, item := range res.Capability {
			if item.Code == "cap.unsupported-declaration" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("期望能力码 cap.unsupported-declaration，实际 %+v", res.Capability)
		}
	})

	// 2. 跨模块 declare module 值增强应按 cap.unsupported-declaration 拒绝（退出 3）。
	t.Run("declare-module-value-augmentation", func(t *testing.T) {
		proj := t.TempDir()
		_ = os.WriteFile(filepath.Join(proj, "base.ts"), []byte(`export const x = 1;`), 0o600)
		_ = os.WriteFile(filepath.Join(proj, "main.ts"), []byte(
			"import { x } from \"./base.ts\";\ndeclare module \"./base.ts\" { export function injected(): number; }\nconsole.log(x);\n",
		), 0o600)

		tynel := filepath.Join(root, "bin", "tynel")
		cmd := exec.Command(tynel, "check", "--root", proj, "main.ts")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("declare module 值增强本应拒绝，实际通过：%s", string(out))
		}
		exitErr, ok := err.(*exec.ExitError)
		if !ok || exitErr.ExitCode() != 3 {
			t.Fatalf("期望能力拒绝退出 3，实际 %v，输出：%s", err, string(out))
		}
		if !strings.Contains(string(out), "cap.unsupported-declaration") {
			t.Fatalf("期望输出包含 cap.unsupported-declaration，实际：%s", string(out))
		}
	})
}
