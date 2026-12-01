package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS73ClassCoreAndNodeDiff 验证 S7.3 核心类语义：构造器、参数属性、字段初始化顺序、
// 裸 return、实例方法、静态可变/只读字段、静态方法、this 闭包捕获、递归类、implements 接口
// 与构造器 throw 展开，并与 Node.js 做实时差分对照。
func TestS73ClassCoreAndNodeDiff(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
interface Accumulator {
  readonly label: string;
  add(n: number): number;
  value(): number;
}

class Counter implements Accumulator {
  static readonly kind: string = "counter";
  static created: number = 0;
  private total: number = 0;
  readonly base: number = 3;
  readonly scaled: number = this.base * 10;

  constructor(public readonly label: string, private readonly step: number = 1, skipInit: boolean = false) {
    Counter.created++;
    if (skipInit) {
      return;
    }
    this.total = this.step;
  }

  add(n: number): number {
    this.total += n * this.step;
    return this.total;
  }

  value(): number {
    return this.total;
  }

  makeAdder(): (x: number) => number {
    return (x: number): number => this.add(x);
  }

  static bumpCreated(delta: number): number {
    this.created += delta;
    return this.created;
  }

  static make(label: string): Counter {
    return new Counter(label, 2);
  }
}

class ListNode {
  value: number;
  next: ListNode | null = null;

  constructor(value: number, next: ListNode | null = null) {
    this.value = value;
    this.next = next;
  }

  sum(): number {
    if (this.next === null) {
      return this.value;
    }
    return this.value + this.next.sum();
  }
}

class Guarded {
  readonly ok: boolean;
  constructor(n: number) {
    if (n < 0) {
      throw new RangeError(` + "`negative:${n}`" + `);
    }
    this.ok = true;
  }
}

function readLabel(a: Counter): string {
  return ` + "`${a.label}:${a.value()}`" + `;
}

function run(): void {
  const c1 = new Counter("alpha", 3);
  console.log(Counter.kind);
  console.log(c1.label);
  console.log(c1.scaled);
  console.log(c1.value());
  console.log(c1.add(4));
  console.log(readLabel(c1));

  const addFn = c1.makeAdder();
  console.log(addFn(2));
  console.log(c1.value());

  const c2 = new Counter("beta", 5, true);
  console.log(c2.scaled);
  console.log(c2.value());

  const c3 = Counter.make("gamma");
  console.log(c3.scaled);
  console.log(c3.value());
  console.log(Counter.created);
  console.log(Counter.bumpCreated(10));
  console.log(Counter.created);

  const list = new ListNode(10, new ListNode(20, new ListNode(30)));
  console.log(list.sum());

  try {
    const g = new Guarded(-1);
    console.log(g.ok);
  } catch (e) {
    console.log(e.name + ":" + e.message);
  }
  const g2 = new Guarded(5);
  console.log(g2.ok);
}

run();
`
	bin := buildInlineSource(t, root, h, "s73-class-core", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s73-class-core 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"counter",
		"alpha",
		"30",
		"3",
		"15",
		"alpha:15",
		"21",
		"21",
		"30",
		"0",
		"30",
		"2",
		"3",
		"13",
		"13",
		"60",
		"RangeError:negative:-1",
		"true",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "class-core.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS73CrossModuleExportClass 验证跨模块 export class、命名导入与命名空间导入、
// 静态成员访问及跨模块实例方法调用。
func TestS73CrossModuleExportClass(t *testing.T) {
	root := repoRoot(t)
	proj := t.TempDir()

	lexerTS := `
export class Scanner {
  static totalScans: number = 0;
  private pos: number = 0;

  constructor(private readonly text: string) {
    Scanner.totalScans++;
  }

  hasMore(): boolean {
    return this.pos < this.text.length;
  }

  remaining(): number {
    return this.text.length - this.pos;
  }

  advance(step: number = 1): number {
    this.pos += step;
    if (this.pos > this.text.length) {
      this.pos = this.text.length;
    }
    return this.pos;
  }

  static resetCount(): void {
    this.totalScans = 0;
  }
}
`
	mainTS := `
import { Scanner } from "./lexer.ts";
import * as lex from "./lexer.ts";

function run(): void {
  const s1 = new Scanner("hello");
  console.log(s1.hasMore());
  console.log(s1.advance(2));
  console.log(s1.remaining());

  const s2 = new lex.Scanner("world!");
  console.log(s2.remaining());
  console.log(Scanner.totalScans);
  console.log(lex.Scanner.totalScans);
  Scanner.resetCount();
  console.log(lex.Scanner.totalScans);
}

run();
`
	if err := os.WriteFile(filepath.Join(proj, "lexer.ts"), []byte(lexerTS), 0o600); err != nil {
		t.Fatalf("写入 lexer.ts 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(mainTS), 0o600); err != nil {
		t.Fatalf("写入 main.ts 失败：%v", err)
	}

	bin := buildMultiModuleCLI(t, root, proj, "main.ts", "s73-cross-class")
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s73-cross-class 退出 %d，stderr=%s", code, stderr)
	}
	want := "true\n2\n3\n6\n2\n2\n0\n"
	if stdout != want {
		t.Fatalf("跨模块 class 输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS73ClassGCStress 在 GOGC=1 下高频分配类实例并调用方法与闭包，验证 GC 指针可见性。
func TestS73ClassGCStress(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
class Pair {
  constructor(public readonly a: string, public b: number) {}
  score(): number {
    return this.a.length + this.b;
  }
}

function run(): void {
  let sum = 0;
  for (let i = 0; i < 2000; i++) {
    const p = new Pair(` + "`item-${i}`" + `, i % 7);
    sum += p.score();
  }
  console.log(sum);
}

run();
`
	bin := buildInlineSource(t, root, h, "s73-class-gc", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=1"})
	if code != 0 {
		t.Fatalf("s73-class-gc 退出 %d，stderr=%s", code, stderr)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "class-gc.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("GOGC=1 与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS73ClassSourceAndCapabilityRejects 验证 S7.3 全部负向边界：
// 源码错误（退出 1）：省略 new、访问 private/protected、修改 readonly、不满足 implements；
// 能力限制（退出 3）：未绑定实例方法逃逸（cap.unbound-method）、extends、泛型类、abstract、get/set。
func TestS73ClassSourceAndCapabilityRejects(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	sourceCases := []struct {
		name string
		src  string
	}{
		{"missing-new", `class A { x: number = 1; } function run(): void { const a = A(); console.log(a); } run();`},
		{"private-field", `class A { private x: number = 1; } function run(): void { const a = new A(); console.log(a.x); } run();`},
		{"protected-field", `class A { protected x: number = 1; } function run(): void { const a = new A(); console.log(a.x); } run();`},
		{"readonly-field", `class A { readonly x: number = 1; } function run(): void { const a = new A(); a.x = 2; } run();`},
		{"static-readonly", `class A { static readonly x: number = 1; } function run(): void { A.x = 2; } run();`},
		{"bad-implements", `interface I { x: number; } class A implements I { y: number = 1; } function run(): void { const a = new A(); console.log(a.y); } run();`},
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
			"unbound-instance-method",
			`class A { x: number = 1; get(): number { return this.x; } } function run(): void { const a = new A(); const f = a.get; console.log(f()); } run();`,
			"cap.unbound-method",
		},
		{
			"extends-class",
			`class A { x: number = 1; } class B extends A { y: number = 2; } function run(): void { const b = new B(); console.log(b.y); } run();`,
			"cap.unsupported-syntax",
		},
		{
			"generic-class",
			`class Box<T> { constructor(public v: T) {} } function run(): void { const b = new Box<number>(1); console.log(b.v); } run();`,
			"cap.unsupported-syntax",
		},
		{
			"abstract-class",
			`abstract class Base { x: number = 1; } function run(): void { console.log(1); } run();`,
			"cap.unsupported-syntax",
		},
		{
			"getter-accessor",
			`class A { private _x: number = 1; get x(): number { return this._x; } } function run(): void { const a = new A(); console.log(a.x); } run();`,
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
