package sourcetest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestS94SemaIndependentChecker(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	// 1. 合法程序在 TYNEL_CHECKER=sema 与 TYNEL_CHECKER=dual 模式下均通过编译并产出一致原生结果
	okSrc := `interface Point { x: number; y: number; }
function distSq(p: Point): number {
  return p.x * p.x + p.y * p.y;
}
const pt: Point = { x: 3, y: 4 };
console.log(distSq(pt));
`
	okPath := filepath.Join(dir, "ok.ts")
	if err := os.WriteFile(okPath, []byte(okSrc), 0o600); err != nil {
		t.Fatalf("写入 ok.ts 失败：%v", err)
	}

	for _, mode := range []string{"sema", "dual"} {
		t.Run("ok_"+mode, func(t *testing.T) {
			t.Setenv("TYNEL_CHECKER", mode)
			res, err := h.Analyze(okPath, "build", toolchain.Exec{})
			if err != nil {
				t.Fatalf("mode=%s 分析失败：%v", mode, err)
			}
			if code := res.ExitCode(); code != 0 {
				t.Fatalf("mode=%s 期望退出 0，实际 %d：diag=%+v cap=%+v", mode, code, res.Diagnostics, res.Capability)
			}
			data, err := nir.EncodeBytes(res.NIR)
			if err != nil {
				t.Fatalf("NIR 编码失败：%v", err)
			}
			rec, err := build.Run(build.Options{
				Root:      root,
				InputData: data,
				Output:    toolchain.HostBinaryRelPath(filepath.Join(outDir, "ok_"+mode)),
			}, toolchain.Exec{})
			if err != nil {
				t.Fatalf("原生编译失败：%v", err)
			}
			out, code := runArtifact(t, rec.Output.Path)
			if code != 0 || out != "25\n" {
				t.Fatalf("mode=%s 运行输出 (%q, %d)，期望 (\"25\\n\", 0)", mode, out, code)
			}
		})
	}

	// 2. 脱离 tsgo 语义检查器（TYNEL_CHECKER=sema，SyntaxOnly=true）：
	//    验证 compiler/sema 独立拦截各类源码级语义错误并产出退出码 1 与 sema.* 诊断码。
	negCases := []struct {
		name     string
		src      string
		wantCode string
	}{
		{
			name: "arg_type_mismatch",
			src: `function add(a: number, b: number): number { return a + b; }
console.log(add(1, "bad"));
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "arg_count_mismatch",
			src: `function add(a: number, b: number): number { return a + b; }
console.log(add(1));
`,
			wantCode: "sema.arg-count",
		},
		{
			name: "immutable_const_assign",
			src: `function f(): number {
  const x: number = 1;
  x = 2;
  return x;
}
console.log(f());
`,
			wantCode: "sema.immutable-assign",
		},
		{
			name: "missing_return_path",
			src: `function f(flag: boolean): number {
  if (flag) {
    return 1;
  }
}
console.log(f(true));
`,
			wantCode: "sema.missing-return",
		},
		{
			name: "return_type_mismatch",
			src: `function f(): number {
  return "nope";
}
console.log(f());
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "generic_arg_mismatch",
			src: `function pair<T>(a: T, b: T): T { return a; }
console.log(pair(1, "bad"));
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "generic_constraint_violation",
			src: `function getId<T extends { id: number }>(item: T): number { return item.id; }
console.log(getId({ name: "no-id" }));
`,
			wantCode: "sema.generic-constraint",
		},
		{
			name: "readonly_property_write",
			src: `interface Point { x: number; y: number; }
function mutate(p: Readonly<Point>): void {
  p.x = 10;
}
mutate({ x: 1, y: 2 });
`,
			wantCode: "sema.readonly-assign",
		},
		{
			name: "class_method_arg_mismatch",
			src: `class Counter {
  val: number;
  constructor(v: number) { this.val = v; }
  add(n: number): number { return this.val + n; }
}
const c = new Counter(1);
console.log(c.add("bad"));
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "missing_abstract_method",
			src: `abstract class Shape {
  abstract area(): number;
}
class BadShape extends Shape {
  label(): string { return "bad"; }
}
const s = new BadShape();
console.log(s.label());
`,
			wantCode: "sema.missing-abstract-impl",
		},
		{
			name: "override_signature_mismatch",
			src: `class Base {
  greet(): string { return "hi"; }
}
class Sub extends Base {
  greet(): number { return 42; }
}
console.log(new Sub().greet());
`,
			wantCode: "sema.override-mismatch",
		},
		{
			name: "missing_super_call",
			src: `class Base {
  x: number;
  constructor(x: number) { this.x = x; }
}
class Sub extends Base {
  y: number;
  constructor(y: number) { this.y = y; }
}
console.log(new Sub(1).y);
`,
			wantCode: "sema.missing-super-call",
		},
		{
			name: "unknown_property_access",
			src: `interface Box { val: number; }
function read(b: Box): number { return b.missing; }
console.log(read({ val: 1 }));
`,
			wantCode: "sema.unknown-property",
		},
		{
			name: "literal_union_invalid_assign",
			src: `type Color = "red" | "green" | "blue";
const c: Color = "purple";
console.log(c);
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "optional_chain_unknown_prop",
			src: `interface Point { x: number; }
function read(p: Point | null): number | undefined { return p?.missing; }
console.log(read(null) ?? 0);
`,
			wantCode: "sema.unknown-property",
		},
		{
			name: "stdlib_unknown_module",
			src: `import { x } from "@tynel/nope";
console.log(x);
`,
			wantCode: "sema.unknown-module",
		},
		{
			name: "stdlib_unknown_export",
			src: `import { notDefined } from "@tynel/math";
console.log(notDefined);
`,
			wantCode: "sema.unknown-export",
		},
		{
			name: "stdlib_type_only_as_value",
			src: `import type { PI } from "@tynel/math";
console.log(PI);
`,
			wantCode: "sema.type-only-value",
		},
		{
			name: "stdlib_bad_arg",
			src: `import { sin } from "@tynel/math";
console.log(sin("1"));
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "stdlib_map_obj_key",
			src: `import { mapNew } from "@tynel/collections";
interface K { id: number; }
const m = mapNew<K, number>();
console.log(0);
`,
			wantCode: "sema.generic-constraint",
		},
		{
			name: "forged_opaque_list",
			src: `import { type List } from "@tynel/collections";
const xs: List<number> = {};
console.log(0);
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "opaque_handle_method_call",
			src: `import { listNew } from "@tynel/collections";
const xs = listNew<number>();
xs.push(1);
`,
			wantCode: "sema.unknown-property",
		},
		{
			name: "unresolved_identifier",
			src: `function f(): number { return missingFn(1); }
console.log(f());
`,
			wantCode: "sema.unresolved-identifier",
		},
		{
			name: "non_callable_value_call",
			src: `const x: number = 42;
console.log(x());
`,
			wantCode: "sema.not-callable",
		},
		{
			name: "fn_value_bad_arg",
			src: `const inc: (a: number) => number = (a: number): number => a + 1;
console.log(inc("bad"));
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "arithmetic_string_sub",
			src: `function f(): number { return "hello" - 1; }
console.log(f());
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "invalid_number_index",
			src: `function f(n: number): number { return n[0]; }
console.log(f(1));
`,
			wantCode: "sema.invalid-index",
		},
		{
			name: "array_string_index",
			src: `function f(xs: number[]): number { return xs["a"]; }
console.log(f([1]));
`,
			wantCode: "sema.type-mismatch",
		},
	}

	for _, tc := range negCases {
		t.Run("sema_only_"+tc.name, func(t *testing.T) {
			t.Setenv("TYNEL_CHECKER", "sema")
			p := filepath.Join(dir, tc.name+".ts")
			if err := os.WriteFile(p, []byte(tc.src), 0o600); err != nil {
				t.Fatalf("写入 %s 失败：%v", p, err)
			}
			res, err := h.Analyze(p, "check", toolchain.Exec{})
			if err != nil {
				t.Fatalf("%s 分析返回内部错误：%v", tc.name, err)
			}
			if code := res.ExitCode(); code != 1 {
				t.Fatalf("%s 在 TYNEL_CHECKER=sema 下期望源码错误退出 1，实际 %d：diag=%+v cap=%+v",
					tc.name, code, res.Diagnostics, res.Capability)
			}
			matched := false
			for _, d := range res.Diagnostics {
				if strings.Contains(d.Message, tc.wantCode) {
					matched = true
					break
				}
			}
			if !matched {
				t.Fatalf("%s 未找到预期 sema 诊断 %q：%+v", tc.name, tc.wantCode, res.Diagnostics)
			}
		})
	}

	// 3. 验证通过 CLI 子进程 `TYNEL_CHECKER=sema bin/tynel check` 同样生效
	cli := tynelBin(root)
	cmd := exec.Command(cli, "check", "--root", dir, "ok.ts")
	cmd.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		t.Fatalf("CLI TYNEL_CHECKER=sema check ok.ts 失败：%v\nstdout=%s\nstderr=%s", err, outBuf.String(), errBuf.String())
	}
}

func TestSemaIndependentFullLanguageFeatures(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	src := `type Color = "red" | "green" | "blue";
interface TreeNode<T> { value: T; left?: TreeNode<T>; right?: TreeNode<T>; }
interface Leaf { kind: "leaf"; v: number; }
interface Neg { kind: "neg"; inner: Expr; }
type Expr = Leaf | Neg;

function pair<T>(a: T, b: T): T { return b; }

function colorCode(c: Color): number {
  switch (c) {
    case "red": return 1;
    case "green": return 2;
    case "blue": return 3;
  }
}

function treeSum(n: TreeNode<number> | undefined): number {
  if (n === undefined) { return 0; }
  return n.value + treeSum(n.left) + treeSum(n.right);
}

function evalExpr(e: Expr): number {
  switch (e.kind) {
    case "leaf": return e.v;
    case "neg": return -evalExpr(e.inner);
  }
}

function alwaysOne(): number {
  do { return 1; } while (false);
}

function readMaybe(p: TreeNode<number> | null): number {
  return p?.value ?? 0;
}

const tree: TreeNode<number> = { value: 10, left: { value: 3 }, right: { value: 7 } };
console.log(pair(3, 4));
console.log(colorCode("green"));
console.log(treeSum(tree));
console.log(readMaybe(tree));
console.log(evalExpr({ kind: "neg", inner: { kind: "leaf", v: 9 } }));
console.log(alwaysOne());
`
	p := filepath.Join(dir, "full_features.ts")
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatalf("写入 full_features.ts 失败：%v", err)
	}
	t.Setenv("TYNEL_CHECKER", "sema")
	res, err := h.Analyze(p, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("分析失败：%v", err)
	}
	if code := res.ExitCode(); code != 0 {
		t.Fatalf("期望退出 0，实际 %d：diag=%+v cap=%+v", code, res.Diagnostics, res.Capability)
	}
	data, err := nir.EncodeBytes(res.NIR)
	if err != nil {
		t.Fatalf("NIR 编码失败：%v", err)
	}
	rec, err := build.Run(build.Options{
		Root:      root,
		InputData: data,
		Output:    toolchain.HostBinaryRelPath(filepath.Join(outDir, "full_features")),
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("原生编译失败：%v", err)
	}
	out, code := runArtifact(t, rec.Output.Path)
	const want = "4\n2\n20\n10\n-9\n1\n"
	if code != 0 || out != want {
		t.Fatalf("运行输出 (%q, %d)，期望 (%q, 0)", out, code, want)
	}
}
