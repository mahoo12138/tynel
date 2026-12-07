package sourcetest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/capability"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/sema"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestPhase3BAccessorsAndGenericBaseEndToEnd(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	src := `// 1. 实例 getter/setter、复合赋值与自增自减
class Counter {
  private _value: number;
  constructor(initial: number) {
    this._value = initial;
  }
  get value(): number {
    return this._value;
  }
  set value(v: number) {
    this._value = v;
  }
  get doubled(): number {
    return this._value * 2;
  }
}

// 2. 静态 getter/setter、复合赋值与自增
class AppConfig {
  private static _port: number = 8000;
  static get port(): number {
    return AppConfig._port;
  }
  static set port(p: number) {
    AppConfig._port = p;
  }
}

// 3. 派生类覆写 getter
class BaseItem {
  protected name: string;
  constructor(name: string) {
    this.name = name;
  }
  get label(): string {
    return "base:" + this.name;
  }
}

class NamedItem extends BaseItem {
  private kind: string;
  constructor(name: string, kind: string) {
    super(name);
    this.kind = kind;
  }
  get label(): string {
    return this.kind + ":" + this.name;
  }
}

// 4. 泛型基类与具体子类 / 泛型子类继承
class Box<T> {
  private _item: T;
  constructor(item: T) {
    this._item = item;
  }
  get(): T {
    return this._item;
  }
  set(v: T): void {
    this._item = v;
  }
  get current(): T {
    return this._item;
  }
  set current(v: T) {
    this._item = v;
  }
}

class IntBox extends Box<number> {
  step: number;
  constructor(initial: number, step: number) {
    super(initial);
    this.step = step;
  }
  next(): number {
    return super.get() + this.step;
  }
}

class TaggedBox<T> extends Box<T> {
  tag: string;
  constructor(item: T, tag: string) {
    super(item);
    this.tag = tag;
  }
  getTag(): string {
    return this.tag;
  }
}

function runAll(): void {
  const c = new Counter(10);
  console.log(c.value);
  console.log(c.doubled);
  c.value = 15;
  c.value += 5;
  c.value++;
  console.log(c.value);
  console.log(c.doubled);

  console.log(AppConfig.port);
  AppConfig.port = 9000;
  AppConfig.port += 80;
  AppConfig.port++;
  console.log(AppConfig.port);

  const item = new NamedItem("alpha", "svc");
  console.log(item.label);

  const ib = new IntBox(100, 7);
  console.log(ib.get());
  console.log(ib.next());
  ib.current = 200;
  ib.current += 5;
  console.log(ib.current);
  console.log(ib.next());

  const tb = new TaggedBox<string>("hello", "greeting");
  console.log(tb.get());
  console.log(tb.getTag());
  tb.set("world");
  console.log(tb.current);
}

runAll();
`

	srcPath := filepath.Join(dir, "phase3b.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入 phase3b.ts 失败：%v", err)
	}

	// 1. 验证前端 Facts 提取、独立 sema.Check 与 capability.Check 零报错
	factsRes, err := h.Analyze(srcPath, "facts", toolchain.Exec{})
	if err != nil {
		t.Fatalf("提取 facts 失败：%v", err)
	}
	if code := factsRes.ExitCode(); code != 0 {
		t.Fatalf("提取 facts 返回退出码 %d：diag=%+v cap=%+v", code, factsRes.Diagnostics, factsRes.Capability)
	}
	snap, err := source.Read(srcPath, source.DefaultLimits())
	if err != nil {
		t.Fatalf("读取源码快照失败：%v", err)
	}
	if findings := sema.Check(snap, factsRes.Facts); len(findings) != 0 {
		t.Fatalf("独立 sema.Check 对合法 Phase 3B 程序报错：%+v", findings)
	}
	if capFindings, err := capability.Check(snap, factsRes.Facts); err != nil {
		t.Fatalf("capability.Check 内部错误：%v", err)
	} else if len(capFindings) != 0 {
		t.Fatalf("capability.Check 对合法 Phase 3B 程序报错：%+v", capFindings)
	}

	// 2. 验证完整原生编译与运行
	buildRes, err := h.Analyze(srcPath, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("前端 build 分析失败：%v", err)
	}
	if code := buildRes.ExitCode(); code != 0 {
		t.Fatalf("应能编译，实际退出码 %d：diag=%+v cap=%+v", code, buildRes.Diagnostics, buildRes.Capability)
	}
	if buildRes.NIR.SchemaVersion != nir.SchemaVersion {
		t.Fatalf("NIR SchemaVersion = %d，期望 %d", buildRes.NIR.SchemaVersion, nir.SchemaVersion)
	}
	data, err := nir.EncodeBytes(buildRes.NIR)
	if err != nil {
		t.Fatalf("NIR 编码失败：%v", err)
	}
	exePath := filepath.Join(outDir, "phase3b")
	record, err := build.Run(build.Options{
		Root:      root,
		InputData: data,
		Output:    toolchain.HostBinaryRelPath(exePath),
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("原生编译失败：%v", err)
	}

	cmd := exec.Command(record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("原生运行失败：%v\nstderr=%s", err, stderr.String())
	}

	want := strings.Join([]string{
		"10",
		"20",
		"21",
		"42",
		"8000",
		"9081",
		"svc:alpha",
		"100",
		"107",
		"205",
		"212",
		"hello",
		"greeting",
		"world",
	}, "\n") + "\n"
	if stdout.String() != want {
		t.Fatalf("原生输出不匹配:\ngot:\n%s\nwant:\n%s", stdout.String(), want)
	}
}

func TestPhase3BReadonlyGetterWriteRejected(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()

	src := `class Meter {
  private _val: number = 1;
  get val(): number {
    return this._val;
  }
}

function mutate(): void {
  const m = new Meter();
  m.val = 2;
}
`
	srcPath := filepath.Join(dir, "readonly_getter.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入 readonly_getter.ts 失败：%v", err)
	}

	// 验证独立 sema 模式与 tsgo 模式均拒绝写入只读 getter
	res, err := h.Analyze(srcPath, "check", toolchain.Exec{})
	if err != nil {
		t.Fatalf("check 失败：%v", err)
	}
	if res.ExitCode() == 0 {
		t.Fatalf("写入无 setter 的只读 getter 应报错，实际退出码 0")
	}
}
