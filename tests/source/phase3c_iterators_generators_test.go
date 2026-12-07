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

func TestPhase3CIteratorsAndGeneratorsEndToEnd(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	src := `// 1. 顶层生成器函数 + for...of + break 后继续 next()
function* range(start: number, end: number): Generator<number, void, unknown> {
  for (let i = start; i < end; i++) {
    yield i;
  }
}

// 2. 泛型生成器函数
function* repeat<T>(item: T, count: number): Generator<T, void, unknown> {
  for (let i = 0; i < count; i++) {
    yield item;
  }
}

// 3. 手动实现静态迭代协议 [Symbol.iterator]() + Iterator.next()
class StepIterator {
  private cur: number;
  private end: number;
  private step: number;
  constructor(start: number, end: number, step: number) {
    this.cur = start;
    this.end = end;
    this.step = step;
  }
  next(): { done: boolean; value: number } {
    if (this.cur < this.end) {
      const val = this.cur;
      this.cur += this.step;
      return { done: false, value: val };
    }
    return { done: true, value: 0 };
  }
}

class StepRange {
  private start: number;
  private end: number;
  private step: number;
  constructor(start: number, end: number, step: number) {
    this.start = start;
    this.end = end;
    this.step = step;
  }
  [Symbol.iterator](): StepIterator {
    return new StepIterator(this.start, this.end, this.step);
  }
}

// 4. 类生成器方法与 *[Symbol.iterator]()
class PairBox {
  a: string;
  b: string;
  constructor(a: string, b: string) {
    this.a = a;
    this.b = b;
  }
  *[Symbol.iterator](): Generator<string, void, unknown> {
    yield this.a;
    yield this.b;
  }
  *reversed(): Generator<string, void, unknown> {
    yield this.b;
    yield this.a;
  }
}

// 5. yield* 委托数组、生成器与自定义可迭代对象
function* combined(): Generator<number, void, unknown> {
  yield 1;
  yield* [2, 3];
  yield* range(4, 6);
  yield* new StepRange(10, 30, 10);
}

function runAll(): void {
  // 测试 generator + break + next()
  const g = range(10, 15);
  let sum = 0;
  for (const x of g) {
    sum += x;
    if (x === 11) {
      break;
    }
  }
  console.log(sum); // 10 + 11 = 21

  const s1 = g.next();
  if (!s1.done) {
    console.log(s1.value); // 12
  }
  const s2 = g.next();
  if (!s2.done) {
    console.log(s2.value); // 13
  }
  const s3 = g.next();
  if (!s3.done) {
    console.log(s3.value); // 14
  }
  const s4 = g.next();
  console.log(s4.done); // true

  // 测试泛型生成器
  let words = "";
  for (const w of repeat<string>("hi", 3)) {
    words += w + ",";
  }
  console.log(words);

  // 测试自定义 [Symbol.iterator]() + next()
  let stepSum = 0;
  for (const n of new StepRange(2, 10, 2)) {
    stepSum += n;
  }
  console.log(stepSum); // 2+4+6+8 = 20

  // 测试 *[Symbol.iterator]() 与类生成器方法
  const pb = new PairBox("first", "second");
  for (const v of pb) {
    console.log(v);
  }
  for (const v of pb.reversed()) {
    console.log(v);
  }

  // 测试 yield* 组合委托
  let total = 0;
  for (const v of combined()) {
    total += v;
  }
  console.log(total); // 1 + 2 + 3 + 4 + 5 + 10 + 20 = 45
}

runAll();
`

	srcPath := filepath.Join(dir, "phase3c.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入 phase3c.ts 失败：%v", err)
	}

	// 1. 验证前端 Facts 提取、独立 sema.Check 与 capability.Check 零报错
	factsRes, err := h.Analyze(srcPath, "facts", toolchain.Exec{})
	if err != nil {
		t.Fatalf("提取 facts 失败：%#v", err)
	}
	if code := factsRes.ExitCode(); code != 0 {
		t.Fatalf("提取 facts 返回退出码 %d：diag=%+v cap=%+v", code, factsRes.Diagnostics, factsRes.Capability)
	}
	snap, err := source.Read(srcPath, source.DefaultLimits())
	if err != nil {
		t.Fatalf("读取源码快照失败：%v", err)
	}
	if findings := sema.Check(snap, factsRes.Facts); len(findings) != 0 {
		t.Fatalf("独立 sema.Check 对合法 Phase 3C 程序报错：%+v", findings)
	}
	if capFindings, err := capability.Check(snap, factsRes.Facts); err != nil {
		t.Fatalf("capability.Check 内部错误：%v", err)
	} else if len(capFindings) != 0 {
		t.Fatalf("capability.Check 对合法 Phase 3C 程序报错：%+v", capFindings)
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
	exePath := filepath.Join(outDir, "phase3c")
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
		"21",
		"12",
		"13",
		"14",
		"true",
		"hi,hi,hi,",
		"20",
		"first",
		"second",
		"second",
		"first",
		"45",
	}, "\n") + "\n"
	if stdout.String() != want {
		t.Fatalf("原生输出不匹配:\ngot:\n%s\nwant:\n%s", stdout.String(), want)
	}
}
