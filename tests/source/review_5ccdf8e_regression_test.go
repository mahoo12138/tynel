package sourcetest

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReview5ccdf8eRegressions(t *testing.T) {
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

	writeSingle := func(t *testing.T, src string) (string, string) {
		t.Helper()
		dir := t.TempDir()
		if realDir, err := filepath.EvalSymlinks(dir); err == nil {
			dir = realDir
		}
		entry := filepath.Join(dir, "main.ts")
		if err := os.WriteFile(entry, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir, entry
	}

	// Cases 01-03: 嵌套函数传递提升 + 捕获后声明 const/let
	t.Run("case01_03_nested_hoist_transitive_and_late_captures", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function run(): number {
  const r = first();
  function first(): number {
    return second() + 1;
  }
  function second(): number {
    return 41;
  }
  return r;
}

function withLateConst(): number {
  const f = helper;
  const k = 10;
  function helper(): number {
    return k + 5;
  }
  return f();
}

function withLateLet(): number {
  let n = 0;
  let bonus = 20;
  const r1 = inc();
  function inc(): number {
    n = n + 1;
    return n + bonus;
  }
  const r2 = inc();
  return r1 + r2;
}

console.log(run());
console.log(withLateConst());
console.log(withLateLet());
`)
		runAllModes(t, dir, entry, "42\n15\n43\n")
	})

	// Cases 04-06: 对象字面量 get/set 访问器声明顺序无关 + 与普通对象混用
	t.Run("case04_06_obj_lit_accessor_order_and_plain_mix", func(t *testing.T) {
		dir, entry := writeSingle(t, `
type Box = { x: number };

function readBox(b: Box): number {
  return b.x;
}

function writeBox(b: Box, v: number): void {
  b.x = v;
}

function run(): void {
  let backed = 10;
  const acc: Box = {
    get x(): number { return backed; },
    set x(v: number) { backed = v * 2; },
  };
  const plain: Box = { x: 7 };

  console.log(readBox(acc));
  console.log(readBox(plain));
  writeBox(acc, 5);
  writeBox(plain, 9);
  console.log(readBox(acc));
  console.log(readBox(plain));
}
run();
`)
		runAllModes(t, dir, entry, "10\n7\n10\n9\n")
	})

	// P1 #2: getter 字面量直传可选属性结构类型、解构触发 getter、展开快照不复制隐藏 getter
	t.Run("case04_06_obj_lit_getter_call_arg_destructure_spread", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function readOpt(b: { x: number; y?: number }): number {
  return b.x;
}

function run(): void {
  console.log(readOpt({ get x(): number { return 42; } }));

  let calls = 0;
  const acc = {
    get x(): number {
      calls++;
      return 40 + calls;
    },
    y: 7,
  };

  const { x } = acc;
  console.log(x);
  console.log(calls);

  const copy = { ...acc };
  console.log(calls);
  console.log(copy.x);
  console.log(copy.x);
  console.log(calls);

  const { y, ...rest } = acc;
  console.log(y);
  console.log(calls);
  console.log(rest.x);
  console.log(rest.x);
  console.log(calls);
}
run();
`)
		runAllModes(t, dir, entry, "42\n41\n1\n2\n42\n42\n2\n7\n3\n43\n43\n3\n")
	})

	// Cases 07-08: 对象字面量访问器的复合赋值、逻辑复合赋值和自增自减
	t.Run("case07_08_obj_lit_accessor_compound_logical_incdec", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function run(): void {
  let reads = 0;
  let writes = 0;
  let val = 5;
  const counter = {
    get x(): number {
      reads++;
      return val;
    },
    set x(v: number) {
      writes++;
      val = v;
    },
  };

  counter.x += 3;
  counter.x++;
  counter.x--;

  let flag = false;
  let flagWrites = 0;
  const box = {
    get ok(): boolean { return flag; },
    set ok(v: boolean) {
      flagWrites++;
      flag = v;
    },
  };
  box.ok ||= true;
  box.ok ||= false;
  box.ok &&= false;

  console.log(val);
  console.log(reads);
  console.log(writes);
  console.log(flag);
  console.log(flagWrites);
}
run();
`)
		runAllModes(t, dir, entry, "8\n3\n3\nfalse\n2\n")
	})

	// Case 09: 带方法/访问器的对象字面量中普通属性初始值读取外层 this
	t.Run("case09_obj_lit_prop_init_outer_this", func(t *testing.T) {
		dir, entry := writeSingle(t, `
class Host {
  tag: number;
  constructor(tag: number) {
    this.tag = tag;
  }
  make() {
    return {
      copied: this.tag,
      read(): number {
        return this.copied + 1;
      },
    };
  }
}

const h = new Host(41);
const o = h.make();
console.log(o.copied);
console.log(o.read());
`)
		runAllModes(t, dir, entry, "41\n42\n")
	})

	// Cases 10-12: 复合赋值右侧副作用前保留左侧旧值（普通变量、装箱变量、静态字段）
	t.Run("case10_12_compound_assign_lhs_saved_before_rhs", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function plainVar(): number {
  let x = 1;
  function bump(): number {
    x = 100;
    return 2;
  }
  x += bump();
  return x;
}

function ternaryRhs(): number {
  let x = 1;
  function bump(): number {
    x = 100;
    return 2;
  }
  x += true ? bump() : 0;
  return x;
}

class Holder {
  static s: number = 1;
}
function staticField(): number {
  function bump(): number {
    Holder.s = 100;
    return 2;
  }
  Holder.s += bump();
  return Holder.s;
}

console.log(plainVar());
console.log(ternaryRhs());
console.log(staticField());
`)
		runAllModes(t, dir, entry, "3\n3\n3\n")
	})

	// Case 13: for 循环更新表达式不受循环体内同名局部遮蔽影响
	t.Run("case13_for_update_not_shadowed_by_body_local", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function sum(): number {
  let step = 1;
  let total = 0;
  for (let i = 0; i < 4; i += step) {
    let step = 100;
    total += i + step;
    if (i === 1) {
      continue;
    }
  }
  return total;
}
console.log(sum());
`)
		runAllModes(t, dir, entry, "406\n")
	})

	// Case 14: 未初始化 let 通过闭包读取的必然赋值检查（拒绝未赋值调用，允许先赋值后调用）
	t.Run("case14_closure_definite_assignment_reject_before_init", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function bad(): number {
  let x: number;
  const g = (): number => x;
  const r = g();
  x = 7;
  return r;
}
console.log(bad());
`)
		expectCheckFailAllModes(t, dir, entry, "sema.definite-assignment")
	})

	t.Run("case14_closure_definite_assignment_allow_after_init", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function good(): number {
  let x: number;
  const g = (): number => x;
  x = 7;
  return g();
}
console.log(good());
`)
		runAllModes(t, dir, entry, "7\n")
	})

	// P1 #1: 先调用提升的嵌套函数、后初始化其读取的 const 必须拒绝
	t.Run("case14_hoisted_nested_fn_before_const_init", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function bad(): number {
  const r = helper();
  const k = 42;
  function helper(): number {
    return k;
  }
  return r;
}
console.log(bad());
`)
		expectCheckFailAllModes(t, dir, entry, "sema.definite-assignment")
	})

	// P1 #1: 通过别名调用闭包读取未初始化变量必须拒绝
	t.Run("case14_closure_alias_before_init", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function bad(): number {
  let x: number;
  const g = (): number => x;
  const a = g;
  const r = a();
  x = 7;
  return r;
}
console.log(bad());
`)
		expectCheckFailAllModes(t, dir, entry, "sema.definite-assignment")
	})

	// P1 #1: 闭包变量改绑为不捕获外部变量的函数后不应误报
	t.Run("case14_closure_rebind_clears_stale_reads", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function good(): number {
  let x: number;
  let f = (): number => x;
  f = (): number => 1;
  const r = f();
  x = 9;
  return r + x;
}
console.log(good());
`)
		runAllModes(t, dir, entry, "10\n")
	})

	// P1 #1: 闭包内读取自身未初始化局部变量应在函数体内直接报错
	t.Run("case14_closure_own_unassigned_local", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function bad(): void {
  const f = (): number => {
    let y: number;
    return y;
  };
  console.log(1);
}
bad();
`)
		for _, mode := range []string{"default", "sema", "dual"} {
			chk := exec.Command(tynel, "check", "--root", dir, entry)
			if mode != "default" {
				chk.Env = append(os.Environ(), "TYNEL_CHECKER="+mode)
			}
			out, err := chk.CombinedOutput()
			if err == nil {
				t.Fatalf("[%s] 预期 check 失败，但实际通过:\n%s", mode, string(out))
			}
			s := string(out)
			if mode == "sema" {
				if !strings.Contains(s, "sema.definite-assignment") {
					t.Fatalf("[%s] 预期诊断包含 sema.definite-assignment，实际:\n%s", mode, s)
				}
			} else if !strings.Contains(s, "TS2454") && !strings.Contains(s, "sema.definite-assignment") {
				t.Fatalf("[%s] 预期诊断包含 TS2454 或 sema.definite-assignment，实际:\n%s", mode, s)
			}
		}
	})

	// Case 15: 局部计算 enum 在箭头函数闭包内读取
	t.Run("case15_local_computed_enum_captured_in_arrow", func(t *testing.T) {
		dir, entry := writeSingle(t, `
function compute(n: number): number {
  enum E {
    X = n * 3,
  }
  const f = (): number => E.X + 1;
  return f();
}
console.log(compute(7));
`)
		runAllModes(t, dir, entry, "22\n")
	})

	// Case 16: JSON 导入只读契约
	t.Run("case16_json_import_readonly", func(t *testing.T) {
		dir := t.TempDir()
		if realDir, err := filepath.EvalSymlinks(dir); err == nil {
			dir = realDir
		}
		if err := os.WriteFile(filepath.Join(dir, "cfg.json"), []byte(`{"port": 8080, "nested": {"host": "localhost"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		entry := filepath.Join(dir, "main.ts")
		if err := os.WriteFile(entry, []byte(`
import cfg from "./cfg.json" with { type: "json" };
cfg.port = 99;
console.log(cfg.port);
`), 0o644); err != nil {
			t.Fatal(err)
		}
		expectCheckFailAllModes(t, dir, entry, "sema.readonly-assign")
	})

	// P2 #3: JSON 深只读（数组自增、别名写入、传给可变参数拒绝；同名局部变量与只读参数放行）
	t.Run("case16_json_import_deep_readonly_enforcement", func(t *testing.T) {
		writeJSONCase := func(t *testing.T, tsSrc string) (string, string) {
			t.Helper()
			dir := t.TempDir()
			if realDir, err := filepath.EvalSymlinks(dir); err == nil {
				dir = realDir
			}
			if err := os.WriteFile(filepath.Join(dir, "cfg.json"), []byte(`{"port": 8080, "items": [1, 2, 3], "nested": {"host": "localhost"}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			entry := filepath.Join(dir, "main.ts")
			if err := os.WriteFile(entry, []byte(tsSrc), 0o644); err != nil {
				t.Fatal(err)
			}
			return dir, entry
		}

		t.Run("array_elem_inc", func(t *testing.T) {
			dir, entry := writeJSONCase(t, `
import cfg from "./cfg.json" with { type: "json" };
cfg.items[0]++;
console.log(cfg.items[0]);
`)
			expectCheckFailAllModes(t, dir, entry, "sema.readonly-assign")
		})

		t.Run("alias_object_write", func(t *testing.T) {
			dir, entry := writeJSONCase(t, `
import cfg from "./cfg.json" with { type: "json" };
const a = cfg;
a.port = 99;
console.log(a.port);
`)
			expectCheckFailAllModes(t, dir, entry, "sema.readonly-assign")
		})

		t.Run("alias_array_write", func(t *testing.T) {
			dir, entry := writeJSONCase(t, `
import cfg from "./cfg.json" with { type: "json" };
const arr = cfg.items;
arr[0] = 99;
console.log(arr[0]);
`)
			expectCheckFailAllModes(t, dir, entry, "sema.readonly-assign")
		})

		t.Run("pass_to_mutable_param", func(t *testing.T) {
			dir, entry := writeJSONCase(t, `
import cfg from "./cfg.json" with { type: "json" };
function mutate(x: { port: number }): void {
  x.port = 99;
}
mutate(cfg);
console.log(cfg.port);
`)
			expectCheckFailAllModes(t, dir, entry, "sema.readonly-assign")
		})

		t.Run("pass_array_to_mutable_param", func(t *testing.T) {
			dir, entry := writeJSONCase(t, `
import cfg from "./cfg.json" with { type: "json" };
function mutateArr(xs: number[]): void {
  xs[0] = 99;
}
mutateArr(cfg.items);
console.log(cfg.items[0]);
`)
			expectCheckFailAllModes(t, dir, entry, "sema.readonly-assign")
		})

		t.Run("readonly_param_and_shadowed_local_allowed", func(t *testing.T) {
			dir, entry := writeJSONCase(t, `
import cfg from "./cfg.json" with { type: "json" };
function readHost(x: { readonly host: string }): string {
  return x.host;
}
function localShadow(): number {
  const cfg = { port: 1 };
  cfg.port = 2;
  return cfg.port;
}
console.log(readHost(cfg.nested));
console.log(localShadow());
`)
			runAllModes(t, dir, entry, "localhost\n2\n")
		})
	})

	// Case 17: import.meta.url 对空格和 # 进行 URI 编码，filename/dirname 保持原始路径
	t.Run("case17_import_meta_url_percent_encoding", func(t *testing.T) {
		dir := t.TempDir()
		if realDir, err := filepath.EvalSymlinks(dir); err == nil {
			dir = realDir
		}
		sub := filepath.Join(dir, "dir with #space")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		entry := filepath.Join(sub, "a #b.ts")
		if err := os.WriteFile(entry, []byte(`
console.log(import.meta.url);
console.log(import.meta.filename);
console.log(import.meta.dirname);
`), 0o644); err != nil {
			t.Fatal(err)
		}
		slash := filepath.ToSlash(entry)
		if !strings.HasPrefix(slash, "/") {
			slash = "/" + slash
		}
		wantURL := (&url.URL{Scheme: "file", Path: slash}).String()
		if !strings.Contains(wantURL, "%20") || !strings.Contains(wantURL, "%23") {
			t.Fatalf("预期编码后 URL 包含 %%20 与 %%23，实际: %s", wantURL)
		}
		want := wantURL + "\n" + entry + "\n" + sub + "\n"
		runAllModes(t, dir, entry, want)
	})

	// Case 18: C99 后端在 Linux glibc 下显式定义 _XOPEN_SOURCE 700 以暴露 realpath
	t.Run("case18_c99_linux_xopen_source_header", func(t *testing.T) {
		c99Src, err := os.ReadFile(filepath.Join(root, "internal/backend/c99/c99.go"))
		if err != nil {
			t.Fatal(err)
		}
		text := string(c99Src)
		if !strings.Contains(text, "#ifdef __linux__") || !strings.Contains(text, "#define _XOPEN_SOURCE 700") {
			t.Fatalf("C99 后端源码未包含 Linux _XOPEN_SOURCE 700 宏定义")
		}
	})
}
