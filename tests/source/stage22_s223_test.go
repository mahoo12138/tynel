package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestS223IndependentSemaTypes 验证 S22.3 独立 SEMA 类型节点完备化（零 NIR 扩展）：
// - NamedTupleMember: [x: number, y: string]、具名可选 [x: number, y?: string]、泛型具名元组 [head: T, ...tail: U[]]
// - OptionalType: [number, string?] 省略尾部元素 [1]、显式传入 [1, "ok"]、展开 [...head]
// - TypeQuery: typeof val（对象、函数、跨模块常量）与高级类型组合 keyof typeof obj / ReturnType<typeof fn>
// - ThisType: 类方法与继承链中的多态 this 返回类型及链式调用
// - GoFork / C99 双后端一致 + TYNEL_CHECKER=sema 通过
func TestS223IndependentSemaTypes(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	t.Run("dual-backend-and-sema", func(t *testing.T) {
		proj := t.TempDir()
		files := map[string]string{
			"defs.ts": `
export const DEFAULT_CFG = { host: "127.0.0.1", port: 8080 };
export function compute(a: number, b: number): number {
  return a * 10 + b;
}
`,
			"main.ts": `
import { DEFAULT_CFG, compute } from "./defs.ts";

// 1. NamedTupleMember + OptionalType
type Point2D = [x: number, y: number];
type OptPair = [number, string?];
type NamedOptPair = [id: number, label?: string];
type GenericPair<A, B> = [first: A, second: B];
type Triple = [head: string, ...tail: [number, number]];

// 2. TypeQuery (typeof x)
type CfgType = typeof DEFAULT_CFG;
type CfgKey = keyof typeof DEFAULT_CFG;
type ComputeFn = typeof compute;
type ComputeRet = ReturnType<typeof compute>;

// 3. ThisType (多态 this 类型链式调用)
class Builder {
  total: number;
  constructor(init: number) {
    this.total = init;
  }
  add(n: number): this {
    this.total += n;
    return this;
  }
}

class SubBuilder extends Builder {
  mul(k: number): this {
    this.total *= k;
    return this;
  }
}

function formatKey(k: CfgKey): string {
  return k;
}

function run(): void {
  const pt: Point2D = [3, 4];
  console.log(pt[0] + pt[1]); // 7

  const p1: OptPair = [10, "hi"];
  const p2: OptPair = [20];
  console.log(p1[0]);
  console.log(p1[1] ?? "none");
  console.log(p2[0]);
  console.log(p2[1] ?? "empty");

  const n1: NamedOptPair = [5];
  const n2: NamedOptPair = [6, "tag"];
  console.log(n1[0]);
  console.log(n1[1] ?? "unset");
  console.log(n2[1] ?? "unset");

  const baseHead: [number] = [99];
  const spreadOpt: OptPair = [...baseHead];
  console.log(spreadOpt[0]);
  console.log(spreadOpt[1] ?? "padded");

  const gp: GenericPair<string, number> = ["ok", 42];
  console.log(gp[0]);
  console.log(gp[1]);

  const tr: Triple = ["tri", 1, 2];
  console.log(tr[0]);
  console.log(tr[1] + tr[2]); // 3

  const cfg: CfgType = { host: "localhost", port: 9090 };
  console.log(cfg.host);
  console.log(cfg.port);
  console.log(formatKey("host"));

  const fn: ComputeFn = compute;
  const r: ComputeRet = fn(4, 5);
  console.log(r); // 45

  const res = new SubBuilder(1).add(4).mul(3).add(2).total;
  console.log(res); // (1 + 4) * 3 + 2 = 17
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
			"10",
			"hi",
			"20",
			"empty",
			"5",
			"unset",
			"tag",
			"99",
			"padded",
			"ok",
			"42",
			"tri",
			"3",
			"localhost",
			"9090",
			"host",
			"45",
			"17",
		}, "\n") + "\n"

		runTynelDualBackendAndSema(t, tynel, proj, "main.ts", want)
	})

	t.Run("rejected-missing-required-tuple-elem", func(t *testing.T) {
		proj := t.TempDir()
		src := "type Req = [number, string];\nconst x: Req = [1];\nconsole.log(x[0]);\n"
		if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(src), 0o600); err != nil {
			t.Fatalf("写入 main.ts 失败：%v", err)
		}
		cmd := exec.Command(tynel, "check", "--root", proj, "main.ts")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("期望拒绝缺少必填元组元素，实际通过：%s", string(out))
		}
	})
}
