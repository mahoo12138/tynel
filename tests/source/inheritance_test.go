package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS74InheritanceVirtualAndSuperNodeDiff 验证 S7.4 核心继承体系：
// 三级单继承、super(...) 初始化顺序、super.method(...) 静态祖先分派、方法覆写与受控虚分派、
// abstract class / abstract 方法、省略构造器透传、引用身份 ===、instanceof 窄化（继承树与联合），
// 并与 Node.js 实时差分对齐。
func TestS74InheritanceVirtualAndSuperNodeDiff(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
abstract class Shape {
  readonly kind: string;
  constructor(kind: string) {
    this.kind = kind;
  }
  abstract area(): number;
  describe(): string {
    return this.kind + ":" + ` + "`${this.area()}`" + `;
  }
}

class Rect extends Shape {
  readonly tag: string = "rect-tag";
  constructor(public readonly w: number, public readonly h: number) {
    super("rect");
  }
  area(): number {
    return this.w * this.h;
  }
}

class Square extends Rect {
  readonly extra: number = this.w + 1;
  constructor(side: number) {
    super(side, side);
  }
  describe(): string {
    return "sq[" + super.describe() + "]";
  }
}

class UnitSquare extends Square {
  // 省略 constructor，透传父类构造器
}

function inspectShape(s: Shape): string {
  if (s instanceof Square) {
    return "isSquare:" + s.describe() + ":" + ` + "`${s.extra}`" + `;
  }
  if (s instanceof Rect) {
    return "isRect:" + s.tag + ":" + s.describe();
  }
  return s.describe();
}

function inspectUnion(v: Shape | string): string {
  if (v instanceof Rect) {
    return "unionRect:" + ` + "`${v.area()}`" + `;
  }
  if (v instanceof Shape) {
    return "unionShape:" + v.describe();
  }
  return "unionStr:" + v;
}

function run(): void {
  const r = new Rect(3, 4);
  const sq = new Square(5);
  const u = new UnitSquare(2);

  const shapes: Shape[] = [r, sq, u];
  for (const s of shapes) {
    console.log(s.describe());
    console.log(inspectShape(s));
  }

  const refBase: Shape = sq;
  console.log(refBase === sq);
  console.log(sq instanceof Shape);
  console.log(sq instanceof Rect);
  console.log(sq instanceof Square);
  console.log(r instanceof Square);
  console.log(u instanceof UnitSquare);
  console.log(u instanceof Square);
  console.log(u instanceof Shape);

  console.log(inspectUnion(r));
  console.log(inspectUnion(sq));
  console.log(inspectUnion("hello"));
}

run();
`
	bin := buildInlineSource(t, root, h, "s74-inheritance-core", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s74-inheritance-core 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"rect:12",
		"isRect:rect-tag:rect:12",
		"sq[rect:25]",
		"isSquare:sq[rect:25]:6",
		"sq[rect:4]",
		"isSquare:sq[rect:4]:3",
		"true",
		"true",
		"true",
		"true",
		"false",
		"true",
		"true",
		"true",
		"unionRect:12",
		"unionRect:25",
		"unionStr:hello",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "inheritance-core.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut, ok := tryRunNodeStripOnly(t, node, f); ok && nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS74CustomErrorSubclassAndNodeDiff 验证 class MyError extends Error 与多级 Error 子类、
// 自定义字段/方法、this.name 设置、throw/catch 中的 instanceof 逐级窄化及内置 Error 子类 instanceof，
// 并与 Node.js 实时差分对齐。
func TestS74CustomErrorSubclassAndNodeDiff(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
class AppError extends Error {
  readonly code: number;
  constructor(message: string, code: number) {
    super(message);
    this.name = "AppError";
    this.code = code;
  }
  summary(): string {
    return this.name + "[" + ` + "`${this.code}`" + ` + "]:" + this.message;
  }
}

class ValidationError extends AppError {
  readonly field: string;
  constructor(field: string, message: string) {
    super(message, 422);
    this.name = "ValidationError";
    this.field = field;
  }
  summary(): string {
    return super.summary() + "@" + this.field;
  }
}

function trigger(kind: number): void {
  if (kind === 1) {
    throw new ValidationError("email", "invalid format");
  }
  if (kind === 2) {
    throw new AppError("db down", 503);
  }
  if (kind === 3) {
    throw new TypeError("bad type");
  }
  throw new Error("generic");
}

function classify(kind: number): string {
  try {
    trigger(kind);
    return "ok";
  } catch (e) {
    if (e instanceof ValidationError) {
      return "V:" + e.field + ":" + e.summary() + ":" + ` + "`${e instanceof AppError}`" + ` + ":" + ` + "`${e instanceof Error}`" + `;
    }
    if (e instanceof AppError) {
      return "A:" + e.summary() + ":" + ` + "`${e instanceof ValidationError}`" + ` + ":" + ` + "`${e instanceof Error}`" + `;
    }
    if (e instanceof TypeError) {
      return "T:" + e.name + ":" + e.message + ":" + ` + "`${e instanceof Error}`" + `;
    }
    if (e instanceof Error) {
      return "E:" + e.name + ":" + e.message + ":" + ` + "`${e instanceof AppError}`" + `;
    }
    return "other";
  }
}

function run(): void {
  console.log(classify(1));
  console.log(classify(2));
  console.log(classify(3));
  console.log(classify(4));
}

run();
`
	bin := buildInlineSource(t, root, h, "s74-custom-error", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s74-custom-error 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"V:email:ValidationError[422]:invalid format@email:true:true",
		"A:AppError[503]:db down:false:true",
		"T:TypeError:bad type:true",
		"E:Error:generic:false",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "custom-error.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut := runNode(t, node, f); nodeOut != stdout {
			t.Fatalf("与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS74UncaughtCustomErrorExit8 验证未捕获自定义 Error 子类逃逸时以退出码 8 终止并打印诊断。
func TestS74UncaughtCustomErrorExit8(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
class FatalError extends Error {
  constructor(msg: string, public readonly code: number) {
    super(msg);
    this.name = "FatalError";
  }
}

function boom(): void {
  throw new FatalError("cannot recover", 99);
}

boom();
`
	bin := buildInlineSource(t, root, h, "s74-uncaught-custom-err", src)
	_, stderr, code := runBinaryFull(t, bin, nil)
	if code != 8 {
		t.Fatalf("未捕获自定义 Error 期望退出 8，实际 %d，stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "Uncaught") || !strings.Contains(stderr, "cannot recover") {
		t.Fatalf("未捕获自定义 Error stderr 缺少关键信息：%s", stderr)
	}
}

// TestS74CrossModuleInheritance 验证跨模块 export abstract class、跨模块 export class extends Error、
// 跨模块 super(...) 与虚分派、instanceof 窄化。
func TestS74CrossModuleInheritance(t *testing.T) {
	root := repoRoot(t)
	proj := t.TempDir()

	baseTS := `
export abstract class Vehicle {
  constructor(public readonly brand: string) {}
  abstract maxSpeed(): number;
  label(): string {
    return this.brand + "@" + ` + "`${this.maxSpeed()}`" + `;
  }
}

export class DomainError extends Error {
  constructor(message: string, public readonly domain: string) {
    super(message);
    this.name = "DomainError";
  }
}
`
	mainTS := `
import { Vehicle, DomainError } from "./base.ts";

class Bike extends Vehicle {
  constructor(brand: string, private readonly gears: number) {
    super(brand);
  }
  maxSpeed(): number {
    return 20 + this.gears * 2;
  }
}

class NotFoundError extends DomainError {
  constructor(public readonly id: string) {
    super("missing:" + id, "catalog");
    this.name = "NotFoundError";
  }
}

function run(): void {
  const v: Vehicle = new Bike("Trek", 10);
  console.log(v.label());
  console.log(v instanceof Vehicle);
  console.log(v instanceof Bike);

  try {
    throw new NotFoundError("sku-7");
  } catch (e) {
    if (e instanceof NotFoundError) {
      console.log(e.domain + ":" + e.id + ":" + e.message);
    }
    console.log(e instanceof DomainError);
    console.log(e instanceof Error);
  }
}

run();
`
	if err := os.WriteFile(filepath.Join(proj, "base.ts"), []byte(baseTS), 0o600); err != nil {
		t.Fatalf("写入 base.ts 失败：%v", err)
	}
	if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(mainTS), 0o600); err != nil {
		t.Fatalf("写入 main.ts 失败：%v", err)
	}

	bin := buildMultiModuleCLI(t, root, proj, "main.ts", "s74-cross-inherit")
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s74-cross-inherit 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"Trek@40",
		"true",
		"true",
		"catalog:sku-7:missing:sku-7",
		"true",
		"true",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("跨模块继承输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS74InheritanceGCStress 在 GOGC=1 GOMAXPROCS=1 下高频分配继承树对象与自定义 Error 子类，
// 验证统一结构体指针与 Error payload 100% 对 Go GC 可见。
func TestS74InheritanceGCStress(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
class TreeNode {
  constructor(public readonly tag: string) {}
  weight(): number {
    return this.tag.length;
  }
}

class LeafNode extends TreeNode {
  constructor(tag: string, public readonly value: number) {
    super(tag);
  }
  weight(): number {
    return super.weight() + this.value;
  }
}

class StepError extends Error {
  constructor(msg: string, public readonly step: number) {
    super(msg);
    this.name = "StepError";
  }
}

function run(): void {
  let total = 0;
  for (let i = 0; i < 1000; i++) {
    const n: TreeNode = i % 2 === 0 ? new LeafNode(` + "`leaf-${i}`" + `, i % 5) : new TreeNode(` + "`node-${i}`" + `);
    total += n.weight();
    if (n instanceof LeafNode) {
      total += n.value;
    }
    if (i % 10 === 0) {
      try {
        throw new StepError(` + "`err-${i}`" + `, i);
      } catch (e) {
        if (e instanceof StepError) {
          total += e.step % 11;
        }
      }
    }
  }
  console.log(total);
}

run();
`
	bin := buildInlineSource(t, root, h, "s74-inherit-gc", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=1"})
	if code != 0 {
		t.Fatalf("s74-inherit-gc 退出 %d，stderr=%s", code, stderr)
	}
	if node, err := exec.LookPath("node"); err == nil {
		f := filepath.Join(t.TempDir(), "inherit-gc.ts")
		if err := os.WriteFile(f, []byte(src), 0o600); err != nil {
			t.Fatalf("写入差分文件失败：%v", err)
		}
		if nodeOut, ok := tryRunNodeStripOnly(t, node, f); ok && nodeOut != stdout {
			t.Fatalf("GOGC=1 与 Node.js 输出不一致：\ntynel:\n%s\nnode:\n%s", stdout, nodeOut)
		}
	}
}

// TestS74InheritanceNegativeRejects 验证 S7.4 负向边界：
// 源码错误（退出 1）：实例化 abstract class、未实现抽象方法、super() 前访问 this、派生类漏写 super()；
// 能力限制（退出 3）：extends 内置非 Error 类、非类/非 Error 的 instanceof 右侧。
func TestS74InheritanceNegativeRejects(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	sourceCases := []struct {
		name string
		src  string
	}{
		{"new-abstract", `abstract class Base { abstract f(): number; } function run(): void { const b = new Base(); console.log(b.f()); } run();`},
		{"missing-abstract-impl", `abstract class Base { abstract f(): number; } class Sub extends Base {} function run(): void { const s = new Sub(); console.log(s.f()); } run();`},
		{"this-before-super", `class Base { x: number = 1; } class Sub extends Base { y: number; constructor() { this.y = 2; super(); } } function run(): void { const s = new Sub(); console.log(s.y); } run();`},
		{"missing-super-call", `class Base { x: number = 1; } class Sub extends Base { y: number = 2; constructor() {} } function run(): void { const s = new Sub(); console.log(s.y); } run();`},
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
			"extends-builtin-array",
			`class MyArr extends Array<number> {} function run(): void { console.log(1); } run();`,
			"cap.unsupported-syntax",
		},
		{
			"instanceof-non-class-fn",
			`function Foo(): void {} function run(): void { const e = new Error("x"); console.log(e instanceof Foo); } run();`,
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
