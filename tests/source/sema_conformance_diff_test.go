package sourcetest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS114SemaConformanceAndDifferential 验证 Tynel 独立语义层（TYNEL_CHECKER=sema，
// 完全关闭 tsgo 语义诊断）与参考实现（TYNEL_CHECKER=default）在正向 Conformance、
// 负向差分拒绝以及 Tynel 有意更严格规则上的语义一致性。
func TestS114SemaConformanceAndDifferential(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()

	// 1. 正向 Conformance 矩阵：sema 与 default 双轨均必须接受（退出码 0）
	positiveCases := []struct {
		name string
		src  string
	}{
		{
			name: "structural_subtyping_and_optional",
			src: `interface Named { name: string; tag?: string; }
function greet(n: Named): string { return n.name; }
const user: Named = { name: "tynel" };
console.log(greet(user));
`,
		},
		{
			name: "discriminated_union_and_exhaustive_switch",
			src: `interface Circle { kind: "circle"; r: number; }
interface Square { kind: "square"; s: number; }
type Shape = Circle | Square;
function area(sh: Shape): number {
  switch (sh.kind) {
    case "circle": return 3 * sh.r * sh.r;
    case "square": return sh.s * sh.s;
  }
}
console.log(area({ kind: "square", s: 4 }));
`,
		},
		{
			name: "user_type_guard_and_flow_narrowing",
			src: `interface Dog { kind: "dog"; bark: number; }
interface Cat { kind: "cat"; meow: number; }
type Pet = Dog | Cat;
function isDog(p: Pet): p is Dog { return p.kind === "dog"; }
function sound(p: Pet): number {
  if (isDog(p)) { return p.bark; }
  return p.meow;
}
console.log(sound({ kind: "dog", bark: 3 }));
`,
		},
		{
			name: "utility_types_and_index_access",
			src: `interface Config { host: string; port: number; debug: boolean; }
type Endpoint = Pick<Config, "host" | "port">;
type HostType = Config["host"];
function fmt(e: Readonly<Endpoint>): HostType { return e.host; }
console.log(fmt({ host: "localhost", port: 8080 }));
`,
		},
		{
			name: "class_inheritance_super_and_try_finally",
			src: `class Base {
  n: number;
  constructor(n: number) { this.n = n; }
  val(): number { return this.n; }
}
class Sub extends Base {
  constructor(n: number) { super(n); }
  val(): number { return super.val() + 1; }
}
function run(): number {
  let out: number = 0;
  try {
    out = new Sub(5).val();
  } finally {
    out = out + 1;
  }
  return out;
}
console.log(run());
`,
		},
		{
			name: "flow_narrowing_safe_reassign",
			src: `interface Dog { kind: "dog"; bark: number; }
interface Cat { kind: "cat"; meow: number; }
type Pet = Dog | Cat;
function isDog(p: Pet): p is Dog { return p.kind === "dog"; }
function run(p: Pet): number {
  let cur: Pet = p;
  if (isDog(cur)) {
    const d2: Dog = { kind: "dog", bark: 9 };
    cur = d2;
    return cur.bark;
  }
  return 0;
}
console.log(run({ kind: "dog", bark: 1 }));
`,
		},
		{
			name: "async_await_promise",
			src: `async function compute(n: number): Promise<number> {
  return n * 2;
}
async function runAsync(): Promise<void> {
  const v = await compute(21);
  console.log(v);
}
runAsync();
`,
		},
	}

	for _, tc := range positiveCases {
		t.Run("conformance_positive/"+tc.name, func(t *testing.T) {
			p := filepath.Join(dir, "pos_"+tc.name+".ts")
			if err := os.WriteFile(p, []byte(tc.src), 0o600); err != nil {
				t.Fatalf("write %s: %v", p, err)
			}
			for _, mode := range []string{"sema", "default"} {
				t.Setenv("TYNEL_CHECKER", mode)
				res, err := h.Analyze(p, "check", toolchain.Exec{})
				if err != nil {
					t.Fatalf("mode=%s internal error: %v", mode, err)
				}
				if code := res.ExitCode(); code != 0 {
					t.Fatalf("mode=%s expected exit 0, got %d: diag=%+v cap=%+v", mode, code, res.Diagnostics, res.Capability)
				}
			}
		})
	}

	// 2. 负向差分矩阵：sema 与 default 双轨均必须拒绝（退出码 1），且 sema 产出明确 sema.* 诊断
	diffNegCases := []struct {
		name     string
		src      string
		wantCode string
	}{
		{
			name: "type_mismatch_assignment",
			src: `const n: number = "bad";
console.log(n);
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "immutable_const_reassign",
			src: `function f(): number { const x: number = 1; x = 2; return x; }
console.log(f());
`,
			wantCode: "sema.immutable-assign",
		},
		{
			name: "readonly_property_mutation",
			src: `interface P { x: number; }
function f(p: Readonly<P>): void { p.x = 2; }
f({ x: 1 });
`,
			wantCode: "sema.readonly-assign",
		},
		{
			name: "missing_return_on_branch",
			src: `function f(b: boolean): number { if (b) { return 1; } }
console.log(f(true));
`,
			wantCode: "sema.missing-return",
		},
		{
			name: "generic_constraint_mismatch",
			src: `function idOf<T extends { id: number }>(v: T): number { return v.id; }
console.log(idOf({ name: "x" }));
`,
			wantCode: "sema.generic-constraint",
		},
		{
			name: "abstract_class_new",
			src: `abstract class A { abstract f(): number; }
const a = new A();
console.log(a);
`,
			wantCode: "sema.abstract-instantiation",
		},
		{
			name: "non_callable_number",
			src: `const v: number = 1;
console.log(v());
`,
			wantCode: "sema.not-callable",
		},
		{
			name: "fn_value_arg_mismatch",
			src: `const f: (x: number) => number = (x: number): number => x;
console.log(f("bad"));
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "arithmetic_mismatch",
			src: `function f(): number { return "a" - 1; }
console.log(f());
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "array_string_index",
			src: `function f(xs: number[]): number { return xs["bad"]; }
console.log(f([1]));
`,
			wantCode: "sema.type-mismatch",
		},
		{
			name: "flow_narrowing_invalidated_after_reassign",
			src: `interface Dog { kind: "dog"; bark: number; }
interface Cat { kind: "cat"; meow: number; }
type Pet = Dog | Cat;
function isDog(p: Pet): p is Dog { return p.kind === "dog"; }
function bad(p: Pet): number {
  let cur: Pet = p;
  if (isDog(cur)) {
    const c: Cat = { kind: "cat", meow: 2 };
    cur = c;
    return cur.bark;
  }
  return 0;
}
console.log(bad({ kind: "dog", bark: 1 }));
`,
			wantCode: "sema.unknown-property",
		},
		{
			name: "stdlib_unknown_export",
			src: `import { doesNotExist } from "@tynel/math";
console.log(doesNotExist);
`,
			wantCode: "sema.unknown-export",
		},
		{
			name: "unresolved_ident",
			src: `function f(): number { return nope(1); }
console.log(f());
`,
			wantCode: "sema.unresolved-identifier",
		},
	}

	for _, tc := range diffNegCases {
		t.Run("differential_negative/"+tc.name, func(t *testing.T) {
			p := filepath.Join(dir, "neg_"+tc.name+".ts")
			if err := os.WriteFile(p, []byte(tc.src), 0o600); err != nil {
				t.Fatalf("write %s: %v", p, err)
			}
			// 1. 参考模式（default / tsgo）必须报错退出 1
			t.Setenv("TYNEL_CHECKER", "default")
			refRes, err := h.Analyze(p, "check", toolchain.Exec{})
			if err != nil {
				t.Fatalf("default internal error: %v", err)
			}
			if refRes.ExitCode() != 1 {
				t.Fatalf("default expected exit 1, got %d: diag=%+v", refRes.ExitCode(), refRes.Diagnostics)
			}
			// 2. 独立语义模式（sema / SyntaxOnly=true）必须独立报错退出 1 且命中预期 sema.* 码
			t.Setenv("TYNEL_CHECKER", "sema")
			semaRes, err := h.Analyze(p, "check", toolchain.Exec{})
			if err != nil {
				t.Fatalf("sema internal error: %v", err)
			}
			if semaRes.ExitCode() != 1 {
				t.Fatalf("sema expected exit 1, got %d: diag=%+v cap=%+v", semaRes.ExitCode(), semaRes.Diagnostics, semaRes.Capability)
			}
			matched := false
			for _, d := range semaRes.Diagnostics {
				if strings.Contains(d.Message, tc.wantCode) {
					matched = true
					break
				}
			}
			if !matched {
				t.Fatalf("sema expected code %q, got %+v", tc.wantCode, semaRes.Diagnostics)
			}
		})
	}
}
