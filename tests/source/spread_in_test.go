package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS75ArrayAndTupleSpreadNodeDiff 验证 S7.5 数组展开与元组展开：
// 单段/多段/空数组/嵌套展开、浅拷贝引用隔离、从左到右求值顺序、元素向上转型到联合数组、
// 定长元组展开进数组与元组字面量，并与 Node.js 实时差分对齐。
func TestS75ArrayAndTupleSpreadNodeDiff(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
function logNum(tag: string, v: number): number {
  console.log(tag);
  return v;
}

function logArr(tag: string, xs: number[]): number[] {
  console.log(tag);
  return xs;
}

function run(): void {
  const a: number[] = [1, 2];
  const b: number[] = [3, 4];
  const empty: number[] = [];

  // 1. 单段拷贝与引用隔离
  const copy: number[] = [...a];
  copy[0] = 99;
  console.log(a[0]);
  console.log(copy[0]);
  console.log(copy[1]);

  // 2. 多段、空数组与嵌套展开
  const merged: number[] = [0, ...a, ...empty, 10, ...[20, ...b], 30];
  let sum = 0;
  for (const x of merged) {
    sum += x;
  }
  console.log(merged.length);
  console.log(sum);

  // 3. 严格从左到右求值顺序
  const ordered: number[] = [
    logNum("e1", 1),
    ...logArr("s1", [2, 3]),
    logNum("e2", 4),
    ...logArr("s2", [5]),
  ];
  console.log(ordered.length);
  console.log(ordered[0] + ordered[1] + ordered[2] + ordered[3] + ordered[4]);

  // 4. 元素向上转型到联合数组
  const nums: number[] = [7, 8];
  const strs: string[] = ["hi"];
  const mixed: (number | string)[] = [...nums, ...strs, 9];
  console.log(mixed.length);
  for (const item of mixed) {
    if (typeof item === "number") {
      console.log("n:" + ` + "`${item}`" + `);
    } else {
      console.log("s:" + item);
    }
  }

  // 5. 定长元组展开到数组与元组字面量
  const pair: [number, string] = [42, "ok"];
  const tupExtended: [number, string, boolean] = [...pair, true];
  console.log(tupExtended[0]);
  console.log(tupExtended[1]);
  console.log(tupExtended[2]);

  const numPair: [number, number] = [11, 22];
  const fromTuple: number[] = [5, ...numPair, 33];
  console.log(fromTuple[0] + fromTuple[1] + fromTuple[2] + fromTuple[3]);

  const mixedFromTuple: (number | string)[] = [...pair, "end"];
  console.log(mixedFromTuple.length);
}

run();
`
	bin := buildInlineSource(t, root, h, "s75-array-spread", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s75-array-spread 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"1",
		"99",
		"2",
		"8",
		"70",
		"e1",
		"s1",
		"e2",
		"s2",
		"5",
		"15",
		"4",
		"n:7",
		"n:8",
		"s:hi",
		"n:9",
		"42",
		"ok",
		"true",
		"71",
		"3",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "array-spread.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS75ObjectSpreadNodeDiff 验证 S7.5 对象浅拷贝与覆盖展开：
// 浅拷贝引用隔离、右侧覆写左侧、多段展开、被覆写键副作用保留、可选属性条件覆写与联合目标匹配，
// 并与 Node.js 实时差分对齐。
func TestS75ObjectSpreadNodeDiff(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
interface Point {
  x: number;
  y: number;
}

interface Config {
  host: string;
  port: number;
  tag?: string;
}

interface Patch {
  port?: number;
  tag?: string;
}

interface NodeA {
  kind: "a";
  val: number;
}

interface NodeB {
  kind: "b";
  text: string;
}

type AstNode = NodeA | NodeB;

function logN(label: string, n: number): number {
  console.log(label);
  return n;
}

function logObj(label: string, p: Point): Point {
  console.log(label);
  return p;
}

function run(): void {
  // 1. 浅拷贝与顶层字段隔离
  const p1: Point = { x: 1, y: 2 };
  const p2: Point = { ...p1 };
  p2.x = 100;
  console.log(p1.x);
  console.log(p2.x);
  console.log(p2.y);

  // 2. 右侧覆写左侧 & 保留被覆写展开源的求值副作用
  const pOther: Point = { x: 7, y: 8 };
  const p3: Point = {
    ...logObj("spread-p1", p1),
    ...logObj("spread-pOther", pOther),
    y: logN("override-y-2", 20),
  };
  console.log(p3.x);
  console.log(p3.y);

  // 3. 可选属性条件覆写（缺失不抹掉前值，非空则覆盖）
  const baseCfg: Config = { host: "localhost", port: 8080, tag: "v1" };
  const emptyPatch: Patch = {};
  const setPatch: Patch = { port: 9090, tag: "v2" };

  const cfg1: Config = { ...baseCfg, ...emptyPatch };
  const cfg2: Config = { ...baseCfg, ...setPatch };
  console.log(cfg1.host + ":" + ` + "`${cfg1.port}`" + ` + ":" + (cfg1.tag ?? "none"));
  console.log(cfg2.host + ":" + ` + "`${cfg2.port}`" + ` + ":" + (cfg2.tag ?? "none"));

  // 4. 省略目标可选属性自动补 undefined
  const minBase = { host: "127.0.0.1", port: 3000 };
  const cfg3: Config = { ...minBase };
  console.log(cfg3.host + ":" + ` + "`${cfg3.port}`" + ` + ":" + (cfg3.tag ?? "missing"));

  // 5. 展开对象赋值到判别联合目标
  const rawA = { val: 77 };
  const n1: AstNode = { ...rawA, kind: "a" };
  if (n1.kind === "a") {
    console.log("nodeA:" + ` + "`${n1.val}`" + `);
  }
}

run();
`
	bin := buildInlineSource(t, root, h, "s75-object-spread", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s75-object-spread 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"1",
		"100",
		"2",
		"spread-p1",
		"spread-pOther",
		"override-y-2",
		"7",
		"20",
		"localhost:8080:v1",
		"localhost:9090:v2",
		"127.0.0.1:3000:missing",
		"nodeA:77",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "object-spread.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS75CallSpreadNodeDiff 验证 S7.5 调用点展开：
// 直接调用 rest、rest 浅拷贝隔离、间接闭包调用、类构造器/实例方法/静态方法/super(...) 与 super.m(...)、
// 定长元组展开进固定参数与跨固定+rest 参数，并与 Node.js 实时差分对齐。
func TestS75CallSpreadNodeDiff(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
function sum(prefix: number, ...xs: number[]): number {
  let acc = prefix;
  for (const x of xs) {
    acc += x;
  }
  return acc;
}

function mutateRest(...xs: number[]): number {
  if (xs.length > 0) {
    xs[0] = 999;
  }
  return xs.length > 0 ? xs[0] : -1;
}

function add3(a: number, b: number, c: number): number {
  return a * 100 + b * 10 + c;
}

class BaseCalc {
  readonly total: number;
  constructor(...nums: number[]) {
    let s = 0;
    for (const n of nums) {
      s += n;
    }
    this.total = s;
  }
  combine(label: string, ...nums: number[]): string {
    let s = this.total;
    for (const n of nums) {
      s += n;
    }
    return label + "=" + ` + "`${s}`" + `;
  }
  static joinAll(...parts: string[]): string {
    let out = "";
    for (const p of parts) {
      out += p;
    }
    return out;
  }
}

class SubCalc extends BaseCalc {
  constructor(extra: number, ...nums: number[]) {
    super(extra, ...nums);
  }
  combine(label: string, ...nums: number[]): string {
    return "sub:" + super.combine(label, ...nums);
  }
}

function run(): void {
  const a: number[] = [2, 3];
  const b: number[] = [4, 5];
  const empty: number[] = [];

  // 1. 直接调用 rest 展开与多段混排
  console.log(sum(10, ...a));
  console.log(sum(1, ...a, 10, ...b, ...empty, 20));

  // 2. rest 实参浅拷贝隔离
  console.log(mutateRest(...a));
  console.log(a[0]);

  // 3. 间接函数值与闭包
  const factor = 2;
  const scaled = (base: number, ...rest: number[]): number => {
    let s = base;
    for (const v of rest) {
      s += v * factor;
    }
    return s;
  };
  console.log(scaled(5, ...a, ...b));

  // 4. 定长元组展开进固定参数与跨固定+rest 参数
  const triple: [number, number, number] = [1, 2, 3];
  const pair: [number, number] = [4, 5];
  console.log(add3(...triple));
  console.log(add3(9, ...pair));
  console.log(sum(...triple));

  // 5. 类构造器、super(...)、实例方法、super.m(...) 与静态方法
  const sc = new SubCalc(10, ...a, ...b);
  console.log(sc.total);
  console.log(sc.combine("res", ...a));
  const tags: string[] = ["[", "ok", "]"];
  console.log(BaseCalc.joinAll(...tags, "!"));
}

run();
`
	bin := buildInlineSource(t, root, h, "s75-call-spread", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s75-call-spread 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"15",
		"45",
		"999",
		"2",
		"33",
		"123",
		"945",
		"6",
		"24",
		"sub:res=29",
		"[ok]!",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "call-spread.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS75InNarrowingNodeDiff 验证 S7.5 `"prop" in obj` 属性存在性与控制流缩窄：
// 非判别对象联合、三成员对象联合、单对象必填/缺失/可选属性、右侧单次求值，并与 Node.js 实时差分对齐。
func TestS75InNarrowingNodeDiff(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
interface Circle {
  radius: number;
}

interface Rect {
  width: number;
  height: number;
}

interface Labelled {
  label?: string;
  id: number;
}

type Shape = Circle | Rect | Labelled;

function describe(s: Shape): string {
  if ("radius" in s) {
    return "circle:" + ` + "`${s.radius}`" + `;
  }
  if ("width" in s) {
    return "rect:" + ` + "`${s.width * s.height}`" + `;
  }
  if ("label" in s) {
    return "labelled:" + ` + "`${s.id}`" + ` + ":" + (s.label ?? "none");
  }
  return "plain:" + ` + "`${s.id}`" + `;
}

function makeCircle(): Shape {
  console.log("eval-rhs");
  return { radius: 9 };
}

function run(): void {
  const c: Shape = { radius: 5 };
  const r: Shape = { width: 3, height: 4 };
  const l1: Shape = { id: 1, label: "hero" };
  const l2: Shape = { id: 2 };

  console.log(describe(c));
  console.log(describe(r));
  console.log(describe(l1));
  console.log(describe(l2));

  // 单对象必填、缺失与可选属性
  const single: Labelled = { id: 7 };
  const single2: Labelled = { id: 8, label: "yes" };
  console.log("id" in single);
  console.log("missing" in single);
  console.log("label" in single);
  console.log("label" in single2);

  // 右侧仅求值一次
  console.log("radius" in makeCircle());
}

run();
`
	bin := buildInlineSource(t, root, h, "s75-in-narrowing", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s75-in-narrowing 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"circle:5",
		"rect:12",
		"labelled:1:hero",
		"plain:2",
		"true",
		"false",
		"false",
		"true",
		"eval-rhs",
		"true",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "in-narrowing.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS75CrossModuleSpreadAndIn 验证跨模块数组/对象/调用点展开与 in 缩窄。
func TestS75CrossModuleSpreadAndIn(t *testing.T) {
	root := repoRoot(t)
	proj := t.TempDir()

	libTS := `
export interface Cat {
  meow: string;
}

export interface Dog {
  bark: number;
}

export type Pet = Cat | Dog;

export function speak(p: Pet): string {
  if ("meow" in p) {
    return "cat:" + p.meow;
  }
  return "dog:" + ` + "`${p.bark}`" + `;
}

export function sumAll(base: number, ...xs: number[]): number {
  let s = base;
  for (const x of xs) {
    s += x;
  }
  return s;
}

export class Bag {
  readonly items: number[];
  constructor(...xs: number[]) {
    this.items = [...xs];
  }
  total(): number {
    return sumAll(0, ...this.items);
  }
}
`
	mainTS := `
import type { Cat, Dog, Pet } from "./lib.ts";
import { speak, sumAll, Bag } from "./lib.ts";

function run(): void {
  const baseCat: Cat = { meow: "miao" };
  const loudCat: Cat = { ...baseCat, meow: "MIAO!" };
  const dog: Dog = { bark: 3 };
  const pets: Pet[] = [baseCat, loudCat, dog];
  for (const p of pets) {
    console.log(speak(p));
  }

  const nums: number[] = [10, 20];
  const more: number[] = [...nums, 30];
  console.log(sumAll(5, ...more));

  const bag = new Bag(1, ...nums, 4);
  console.log(bag.total());
}

run();
`
	if err := os.WriteFile(filepath.Join(proj, "lib.ts"), []byte(libTS), 0o600); err != nil {
		t.Fatalf("写入 lib.ts 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(mainTS), 0o600); err != nil {
		t.Fatalf("写入 main.ts 失败：%v", err)
	}

	bin := buildMultiModuleCLI(t, root, proj, "main.ts", "s75-cross-spread")
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s75-cross-spread 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"cat:miao",
		"cat:MIAO!",
		"dog:3",
		"65",
		"35",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("跨模块输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS75SpreadAndInGCStress 在 GOGC=1 GOMAXPROCS=1 下高频执行数组展开、对象展开、
// rest 展开调用与 in 缩窄，验证 100% Go GC 可见且输出与 Node.js 一致。
func TestS75SpreadAndInGCStress(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
interface A { a: number; tag?: string; }
interface B { b: number; }
type Item = A | B;

function fold(...xs: number[]): number {
  let s = 0;
  for (const x of xs) {
    s += x;
  }
  return s;
}

function run(): void {
  let acc = 0;
  const seed: number[] = [1, 2, 3];
  const baseA: A = { a: 5, tag: "t" };
  for (let i = 0; i < 600; i++) {
    const arr: number[] = [...seed, i % 7];
    acc += fold(...arr, 1);
    let obj: A = { a: i % 13 };
    if (i % 2 === 0) {
      obj = { ...baseA, a: i % 11 };
    }
    const item: Item = i % 3 === 0 ? { b: i % 5 } : obj;
    if ("a" in item) {
      acc += item.a;
      if ("tag" in item) {
        acc += (item.tag ?? "").length;
      }
    } else {
      acc += item.b;
    }
  }
  console.log(acc);
}

run();
`
	bin := buildInlineSource(t, root, h, "s75-gc-stress", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=1"})
	if code != 0 {
		t.Fatalf("s75-gc-stress 退出 %d，stderr=%s", code, stderr)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "s75-gc.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("GOGC=1 与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS75NegativeRejects 验证 S7.5 负向边界：
// 源码错误（退出 1）：标量上使用 in、数组展开非数组、元组展开类型不匹配；
// 能力限制（退出 3）：动态键 in、in 用于数组、动态数组展开进非 rest 参数、展开进 console.log 与标准库原生调用。
func TestS75NegativeRejects(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	sourceCases := []struct {
		name string
		src  string
	}{
		{"in-on-number", `function f(x: number): boolean { return "a" in x; } console.log(f(1));`},
		{"spread-number-in-array", `const x: number = 1; const a: number[] = [...x]; console.log(a.length);`},
		{"tuple-spread-type-mismatch", `function f(a: number, b: number): number { return a + b; } const t: [number, string] = [1, "x"]; console.log(f(...t));`},
		{"dynamic-array-spread-fixed-params", `function f(a: number, b: number): number { return a + b; } const xs: number[] = [1, 2]; console.log(f(...xs));`},
	}
	for _, tc := range sourceCases {
		t.Run("src-"+tc.name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), tc.name+".ts")
			if err := os.WriteFile(f, []byte(tc.src), 0o600); err != nil {
				t.Fatalf("写入源码失败：%v", err)
			}
			res, err := h.Analyze(f, "check", toolchain.Exec{})
			if err != nil {
				t.Fatalf("前端失败：%v", err)
			}
			if res.ExitCode() != 1 {
				t.Fatalf("期望源码错误退出 1，实际 %d：diag=%+v cap=%+v", res.ExitCode(), res.Diagnostics, res.Capability)
			}
		})
	}

	capCases := []struct {
		name string
		src  string
		want string
	}{
		{
			"dynamic-key-in",
			`interface A { x: number; } function f(k: string, a: A): boolean { return k in a; } console.log(f("x", { x: 1 }));`,
			"cap.unsupported-syntax",
		},
		{
			"in-on-array",
			`function f(xs: number[]): boolean { return "length" in xs; } console.log(f([1]));`,
			"cap.bad-type",
		},
		{
			"spread-in-console-log",
			`const xs: [number] = [1]; console.log(...xs);`,
			"cap.unsupported-syntax",
		},
		{
			"spread-in-stdlib-call",
			`import { abs } from "@tynel/math"; const xs: [number] = [-3]; console.log(abs(...xs));`,
			"cap.unsupported-syntax",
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
}
