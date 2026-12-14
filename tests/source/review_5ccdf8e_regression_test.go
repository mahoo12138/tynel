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
		for _, backend := range []string{"gofork", "c99"} {
			cmd := exec.Command(tynel, "run", "--root", dir, entry)
			if backend == "c99" {
				cmd.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
			}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("[%s] run 失败: %v\n%s", backend, err, string(out))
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
  const r1 = inc();
  let bonus = 20;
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
		runAllModes(t, dir, entry, "42\n15\n23\n")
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
