package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReview98a5d22Regressions(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	runAllModes := func(t *testing.T, dir, entry, want string) {
		t.Helper()
		for _, mode := range []string{"default", "sema", "dual"} {
			chk := exec.Command(tynel, "check", "--root", dir, entry)
			if mode != "default" {
				chk.Env = append(os.Environ(), "TYNEL_CHECKER="+mode)
			}
			if out, err := chk.CombinedOutput(); err != nil {
				t.Fatalf("[%s] check 失败: %v\n%s", mode, err, string(out))
			}
		}
		outDir := t.TempDir()
		for _, backend := range []string{"gofork", "c99"} {
			binPath := filepath.Join(outDir, "app_"+backend)
			buildCmd := exec.Command(tynel, "build", "--root", dir, "-o", binPath, entry)
			if backend == "c99" {
				buildCmd.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
			}
			if bout, err := buildCmd.CombinedOutput(); err != nil {
				t.Fatalf("[%s] build 失败: %v\n%s", backend, err, string(bout))
			}
			runCmd := exec.Command(binPath)
			out, err := runCmd.CombinedOutput()
			if err != nil {
				t.Fatalf("[%s] 运行失败: %v\n%s", backend, err, string(out))
			}
			if string(out) != want {
				t.Fatalf("[%s] 输出不匹配:\ngot:\n%s\nwant:\n%s", backend, string(out), want)
			}
		}
	}

	expectCheckFailAllModes := func(t *testing.T, dir, entry, wantCode string) {
		t.Helper()
		for _, mode := range []string{"default", "sema", "dual"} {
			chk := exec.Command(tynel, "check", "--root", dir, entry)
			if mode != "default" {
				chk.Env = append(os.Environ(), "TYNEL_CHECKER="+mode)
			}
			out, err := chk.CombinedOutput()
			if err == nil {
				t.Fatalf("[%s] 预期 check 失败（含 %s），但实际通过:\n%s", mode, wantCode, string(out))
			}
			if wantCode != "" && !strings.Contains(string(out), wantCode) {
				t.Fatalf("[%s] 预期诊断包含 %q，实际输出:\n%s", mode, wantCode, string(out))
			}
		}
	}

	writeFiles := func(t *testing.T, files map[string]string) string {
		t.Helper()
		dir := t.TempDir()
		if realDir, err := filepath.EvalSymlinks(dir); err == nil {
			dir = realDir
		}
		for name, content := range files {
			p := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}

	// 1. P1: 对象展开按源对象枚举顺序执行 getter（含 NIR 重放）
	t.Run("SpreadGetterOrderAndNIRReplay", func(t *testing.T) {
		dir := writeFiles(t, map[string]string{
			"main.ts": `
function run(): void {
  let v = 0;
  const obj = {
    get z(): number { v = v * 10 + 1; return v; },
    get a(): number { v = v * 10 + 2; return v; },
  };
  const copy = { ...obj };
  console.log(v);
  console.log(copy.z);
  console.log(copy.a);
}
run();
`,
		})
		want := "12\n1\n12\n"
		runAllModes(t, dir, "main.ts", want)

		nirPath := filepath.Join(t.TempDir(), "getter_order.nir.json")
		dumpCmd := exec.Command(tynel, "dump", "nir", "--root", dir, "main.ts")
		nirBytes, err := dumpCmd.Output()
		if err != nil {
			t.Fatalf("dump nir 失败: %v", err)
		}
		if err := os.WriteFile(nirPath, nirBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		outDir := t.TempDir()
		for _, backend := range []string{"gofork", "c99"} {
			binPath := filepath.Join(outDir, "nir_"+backend)
			buildCmd := exec.Command(tynel, "build-ir", nirPath, "-o", binPath)
			if backend == "c99" {
				buildCmd.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
			}
			if bout, err := buildCmd.CombinedOutput(); err != nil {
				t.Fatalf("build-ir [%s] 失败: %v\n%s", backend, err, string(bout))
			}
			out, err := exec.Command(binPath).CombinedOutput()
			if err != nil {
				t.Fatalf("build-ir [%s] 运行失败: %v\n%s", backend, err, string(out))
			}
			if string(out) != want {
				t.Fatalf("build-ir [%s] 输出不匹配:\ngot:\n%s\nwant:\n%s", backend, string(out), want)
			}
		}
	})

	// 1b. P1: 对象展开丢弃字段仍须执行 getter 保留副作用
	t.Run("SpreadGetterDiscardedProperty", func(t *testing.T) {
		dir := writeFiles(t, map[string]string{
			"main.ts": `
function run(): void {
  let hits = 0;
  const obj = {
    get x(): number { hits++; return 42; },
    y: 1,
  };
  const copy: { y: number } = { ...obj };
  console.log(hits);
  console.log(copy.y);
}
run();
`,
		})
		runAllModes(t, dir, "main.ts", "1\n1\n")
	})

	// 1c. 相关 lowering: 普通字段名 $get_x 不应被当作隐藏访问器槽位跳过或与 getter x 冲突
	t.Run("SpreadDollarGetFieldAndCollision", func(t *testing.T) {
		dirPrefix := writeFiles(t, map[string]string{
			"main.ts": `
const src = { $get_x: 42, y: 1 };
const dst = { ...src };
console.log(dst.$get_x);
`,
		})
		runAllModes(t, dirPrefix, "main.ts", "42\n")

		dirCollision := writeFiles(t, map[string]string{
			"main.ts": `
const src = {
  $get_x: 17,
  get x(): number { return 42; },
};
console.log(src.$get_x);
console.log(src.x);
`,
		})
		runAllModes(t, dirCollision, "main.ts", "17\n42\n")
	})

	// 2. P1: 闭包分析循环出口与条件表达式合并 + 提升函数 CFG 必然赋值分析
	t.Run("ClosureLoopAndConditionalMerge", func(t *testing.T) {
		dirLoop := writeFiles(t, map[string]string{
			"main.ts": `
function run(): number {
  let x: number;
  let f = (): number => 1;
  for (let i = 0; i < 1; i++) {
    f = (): number => x;
  }
  const r = f();
  x = 7;
  return r;
}
console.log(run());
`,
		})
		expectCheckFailAllModes(t, dirLoop, "main.ts", "sema.definite-assignment")

		dirDoLoop := writeFiles(t, map[string]string{
			"main.ts": `
function run(): number {
  let x: number;
  let f = (): number => 1;
  do {
    f = (): number => x;
  } while (false);
  const r = f();
  x = 7;
  return r;
}
console.log(run());
`,
		})
		expectCheckFailAllModes(t, dirDoLoop, "main.ts", "sema.definite-assignment")

		dirCond := writeFiles(t, map[string]string{
			"main.ts": `
function run(flag: boolean): number {
  let x: number;
  const f = (): number => x;
  const g = flag ? f : (): number => 1;
  const r = g();
  x = 7;
  return r;
}
console.log(run(true));
`,
		})
		expectCheckFailAllModes(t, dirCond, "main.ts", "sema.definite-assignment")

		dirHoistOK := writeFiles(t, map[string]string{
			"main.ts": `
function run(): number {
  let x: number;
  const r = f();
  function f(): number {
    x = 5;
    return x;
  }
  return r;
}
console.log(run());
`,
		})
		runAllModes(t, dirHoistOK, "main.ts", "5\n")

		dirHoistBad := writeFiles(t, map[string]string{
			"main.ts": `
function run(flag: boolean): number {
  let x: number;
  const r = f();
  function f(): number {
    if (flag) {
      x = 5;
    }
    return x;
  }
  return r;
}
console.log(run(false));
`,
		})
		expectCheckFailAllModes(t, dirHoistBad, "main.ts", "sema.definite-assignment")
	})

	// 3. P1: 模块顶层对象与数组解构不 panic，const 解构端到端可用，let 解构正常报能力诊断
	t.Run("TopLevelDestructuring", func(t *testing.T) {
		dirObj := writeFiles(t, map[string]string{
			"main.ts": "const { x } = { x: 42 };\nconsole.log(x);\n",
		})
		runAllModes(t, dirObj, "main.ts", "42\n")

		dirArr := writeFiles(t, map[string]string{
			"main.ts": "const [x] = [42];\nconsole.log(x);\n",
		})
		runAllModes(t, dirArr, "main.ts", "42\n")

		dirLet := writeFiles(t, map[string]string{
			"main.ts": "let { x } = { x: 42 };\nconsole.log(x);\n",
		})
		expectCheckFailAllModes(t, dirLet, "main.ts", "cap.module-let")
	})

	// 4. P2: JSON 深只读在 return、联合参数与浅展开边界保持只读约束
	t.Run("JSONDeepReadonlyBoundaries", func(t *testing.T) {
		cfg := `{"ports":[80]}`

		dirRet := writeFiles(t, map[string]string{
			"cfg.json": cfg,
			"main.ts": `
import cfg from "./cfg.json" with { type: "json" };
function get(): number[] {
  return cfg.ports;
}
const out = get();
out[0] = 123;
console.log(cfg.ports[0]);
`,
		})
		expectCheckFailAllModes(t, dirRet, "main.ts", "sema.readonly-assign")

		dirUnion := writeFiles(t, map[string]string{
			"cfg.json": cfg,
			"main.ts": `
import cfg from "./cfg.json" with { type: "json" };
function set(x: number[] | string): void {
  if (typeof x !== "string") {
    x[0] = 123;
  }
}
set(cfg.ports);
console.log(cfg.ports[0]);
`,
		})
		expectCheckFailAllModes(t, dirUnion, "main.ts", "sema.readonly-assign")

		dirSpread := writeFiles(t, map[string]string{
			"cfg.json": cfg,
			"main.ts": `
import cfg from "./cfg.json" with { type: "json" };
const copy = { ...cfg };
copy.ports[0] = 123;
console.log(cfg.ports[0]);
`,
		})
		expectCheckFailAllModes(t, dirSpread, "main.ts", "sema.readonly-assign")
	})
}
