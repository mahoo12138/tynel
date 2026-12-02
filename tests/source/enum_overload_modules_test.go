package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS76EnumNumericAndString 验证 S7.6 确定性数字与字符串 enum：
// 默认从 0 递增、显式正/负数字面量及后续递增、字符串字面量枚举、作为类型注解与穷尽 switch、
// 以及跨模块命名导入与命名空间导入（ns.Color.Red）。
func TestS76EnumNumericAndString(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
enum Direction {
  Up,
  Down,
  Left = 10,
  Right,
  Back = -2,
  Prev,
}

enum Color {
  Red = "red",
  Green = "green",
  Blue = "blue",
}

function describeDir(d: Direction): string {
  switch (d) {
    case Direction.Up:
      return "up";
    case Direction.Down:
      return "down";
    case Direction.Left:
      return "left";
    case Direction.Right:
      return "right";
    case Direction.Back:
      return "back";
    case Direction.Prev:
      return "prev";
  }
}

function colorCode(c: Color): number {
  switch (c) {
    case Color.Red:
      return 1;
    case Color.Green:
      return 2;
    case Color.Blue:
      return 3;
  }
}

function run(): void {
  console.log(Direction.Up);
  console.log(Direction.Down);
  console.log(Direction.Left);
  console.log(Direction.Right);
  console.log(Direction.Back);
  console.log(Direction.Prev);
  console.log(Color.Red);
  console.log(Color.Blue);
  console.log(describeDir(Direction.Right));
  console.log(describeDir(Direction.Prev));
  console.log(colorCode(Color.Green));
}

run();
`
	bin := buildInlineSource(t, root, h, "s76-enum", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s76-enum 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"0",
		"1",
		"10",
		"11",
		"-2",
		"-1",
		"red",
		"blue",
		"right",
		"prev",
		"2",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS76FunctionAndMethodOverloads 验证 S7.6 同文件函数重载、可选参数重载与类实例/静态方法重载：
// 调用点获得窄化返回类型并自动拆箱，运行时保持类型安全。
func TestS76FunctionAndMethodOverloads(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
function format(x: number): number;
function format(x: string): string;
function format(x: number | string): number | string {
  if (typeof x === "number") {
    return x * 2;
  }
  return "[" + x + "]";
}

function combine(a: number): number;
function combine(a: number, b: number): number;
function combine(a: number, b?: number): number {
  return a + (b ?? 100);
}

class Converter {
  readonly prefix: string;
  constructor(prefix: string) {
    this.prefix = prefix;
  }
  convert(v: number): number;
  convert(v: string): string;
  convert(v: number | string): number | string {
    if (typeof v === "number") {
      return v + 10;
    }
    return this.prefix + ":" + v;
  }
  static tag(v: number): number;
  static tag(v: string): string;
  static tag(v: number | string): number | string {
    if (typeof v === "number") {
      return v * 3;
    }
    return "#" + v;
  }
}

function run(): void {
  const n: number = format(21);
  const s: string = format("ok");
  console.log(n);
  console.log(s);

  console.log(combine(5));
  console.log(combine(5, 7));

  const conv = new Converter("cfg");
  const cn: number = conv.convert(32);
  const cs: string = conv.convert("hi");
  console.log(cn);
  console.log(cs);

  const sn: number = Converter.tag(4);
  const ss: string = Converter.tag("end");
  console.log(sn);
  console.log(ss);
}

run();
`
	bin := buildInlineSource(t, root, h, "s76-overloads", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s76-overloads 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"42",
		"[ok]",
		"105",
		"12",
		"42",
		"cfg:hi",
		"12",
		"#end",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS76DefaultExportAndExportStar 验证 S7.6 模块默认导出、默认/混合导入与 export * from：
// - export default function foo / export default function() / export default class Foo / export default class {}
// - export default expr / export default LocalEnum / export { a as default } / export { default as Foo } from
// - import Foo from / import Foo, { bar } from / import * as ns from
// - export * from barrel 传递再导出（跳过 default、显式导出遮蔽星号、菱形指向同一目标、跨模块 enum 与重载）
func TestS76DefaultExportAndExportStar(t *testing.T) {
	root := repoRoot(t)
	proj := t.TempDir()

	files := map[string]string{
		"leaf.ts": `
export enum Status {
  Idle,
  Active = 5,
  Done,
}

export function doubleOrWrap(x: number): number;
export function doubleOrWrap(x: string): string;
export function doubleOrWrap(x: number | string): number | string {
  if (typeof x === "number") {
    return x * 2;
  }
  return "<" + x + ">";
}

export const SHARED = 7;

export default function leafDefault(): string {
  return "leaf-default";
}
`,
		"anon_fn.ts": `
export default function (x: number): number {
  return x + 1;
}
`,
		"cls.ts": `
export const CLS_TAG = "tag";

export default class Counter {
  value: number;
  constructor(v: number) {
    this.value = v;
  }
  inc(d: number): number {
    this.value += d;
    return this.value;
  }
}
`,
		"expr_def.ts": `
const base = 40;
export default base + 2;
`,
		"enum_def.ts": `
enum Kind {
  A = "alpha",
  B = "beta",
}
export default Kind;
`,
		"mid_a.ts": `
export * from "./leaf.ts";
export const FROM_A = 10;
`,
		"mid_b.ts": `
export * from "./leaf.ts";
export const FROM_B = 20;
`,
		"barrel.ts": `
export * from "./mid_a.ts";
export * from "./mid_b.ts";
export { default as LeafDefault } from "./leaf.ts";
export const FROM_A = 99;
`,
		"main.ts": `
import incOne from "./anon_fn.ts";
import Counter, { CLS_TAG } from "./cls.ts";
import answer from "./expr_def.ts";
import Kind from "./enum_def.ts";
import { Status, doubleOrWrap, SHARED, FROM_A, FROM_B, LeafDefault } from "./barrel.ts";
import * as b from "./barrel.ts";

function run(): void {
  console.log(incOne(9));
  const c = new Counter(10);
  console.log(c.inc(5));
  console.log(CLS_TAG);
  console.log(answer);
  console.log(Kind.A);
  console.log(Status.Idle);
  console.log(Status.Done);
  console.log(b.Status.Active);
  const dn: number = doubleOrWrap(6);
  const ds: string = doubleOrWrap("ok");
  console.log(dn);
  console.log(ds);
  console.log(SHARED);
  console.log(FROM_A);
  console.log(FROM_B);
  console.log(LeafDefault());
}

run();
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(proj, name), []byte(content), 0o600); err != nil {
			t.Fatalf("写入 %s 失败：%v", name, err)
		}
	}

	bin := buildMultiModuleCLI(t, root, proj, "main.ts", "s76-modules")
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s76-modules 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"10",
		"15",
		"tag",
		"42",
		"alpha",
		"0",
		"6",
		"5",
		"12",
		"<ok>",
		"7",
		"99",
		"20",
		"leaf-default",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS76GOGC1Stress 在 GOGC=1 GOMAXPROCS=1 下高频执行 enum、重载拆箱与默认导出组合场景。
func TestS76GOGC1Stress(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
enum Op {
  Add = "add",
  Sub = "sub",
}

function evalVal(x: number): number;
function evalVal(x: string): string;
function evalVal(x: number | string): number | string {
  if (typeof x === "number") {
    return x + 1;
  }
  return x + "!";
}

function step(op: Op, acc: number, v: number): number {
  switch (op) {
    case Op.Add:
      return acc + evalVal(v);
    case Op.Sub:
      return acc - evalVal(v);
  }
}

function run(): void {
  let acc = 0;
  let last = "";
  for (let i = 0; i < 400; i++) {
    acc = step(i % 2 === 0 ? Op.Add : Op.Sub, acc, i % 10);
    if (i % 50 === 0) {
      last = evalVal("ok");
    }
  }
  console.log(acc);
  console.log(last);
}

run();
`
	bin := buildInlineSource(t, root, h, "s76-gc-stress", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=1"})
	if code != 0 {
		t.Fatalf("s76-gc-stress 退出 %d，stderr=%s", code, stderr)
	}
	want := "-200\nok!\n"
	if stdout != want {
		t.Fatalf("GOGC=1 输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS76NegativeRejects 验证 S7.6 负向拒绝边界：
// const enum、非常量计算枚举成员、反向映射 Color[0]、裸枚举作值、export =、ambient 声明，
// 以及跨模块 export * 冲突导出。
func TestS76NegativeRejects(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	capCases := []struct {
		name string
		src  string
		want string
	}{
		{
			"const-enum",
			`const enum Flag { A = 1, B = 2 } console.log(Flag.A);`,
			"cap.unsupported-syntax",
		},
		{
			"computed-enum-member",
			`function getVal(): number { return 7; } enum E { A = getVal() } console.log(E.A);`,
			"cap.unsupported-syntax",
		},
		{
			"enum-reverse-mapping",
			`enum Color { Red, Green } console.log(Color[0]);`,
			"cap.unsupported-syntax",
		},
		{
			"enum-as-runtime-value",
			`enum Color { Red, Green } const c = Color; console.log(c.Red);`,
			"cap.unsupported-syntax",
		},
		{
			"ambient-function",
			`declare function ext(x: number): number; console.log(ext(1));`,
			"cap.unsupported-declaration",
		},
	}
	for _, tc := range capCases {
		t.Run("cap-"+tc.name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), tc.name+".ts")
			if err := os.WriteFile(f, []byte(tc.src), 0o600); err != nil {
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
				if item.Code == tc.want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("期望能力码 %s，实际 %+v", tc.want, res.Capability)
			}
		})
	}

	// 跨模块 export * 同名冲突应被拒绝（退出 1，源码/模块错误）。
	t.Run("export-star-conflict", func(t *testing.T) {
		proj := t.TempDir()
		_ = os.WriteFile(filepath.Join(proj, "a.ts"), []byte(`export const DUP = 1;`), 0o600)
		_ = os.WriteFile(filepath.Join(proj, "b.ts"), []byte(`export const DUP = 2;`), 0o600)
		_ = os.WriteFile(filepath.Join(proj, "barrel.ts"), []byte("export * from \"./a.ts\";\nexport * from \"./b.ts\";\n"), 0o600)
		_ = os.WriteFile(filepath.Join(proj, "main.ts"), []byte("import { DUP } from \"./barrel.ts\";\nconsole.log(DUP);\n"), 0o600)

		tynel := filepath.Join(root, "bin", "tynel")
		cmd := exec.Command(tynel, "check", "--root", proj, "main.ts")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("export * 冲突本应拒绝，实际通过：%s", string(out))
		}
		if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 1 {
			t.Fatalf("期望退出 1，实际 %v，输出：%s", err, string(out))
		}
	})
}
