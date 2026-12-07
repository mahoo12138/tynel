package sourcetest

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/sema"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestGenericsProtocolsAndGenericClassesEndToEnd(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	src := `// 1. 强结构协议约束（F-Bounded Polymorphism）
interface Comparable<T> {
  compareTo(other: T): number;
}

class Score implements Comparable<Score> {
  value: number;
  constructor(value: number) {
    this.value = value;
  }
  compareTo(other: Score): number {
    return this.value - other.value;
  }
}

class Version implements Comparable<Version> {
  major: number;
  minor: number;
  constructor(major: number, minor: number) {
    this.major = major;
    this.minor = minor;
  }
  compareTo(other: Version): number {
    if (this.major !== other.major) {
      return this.major - other.major;
    }
    return this.minor - other.minor;
  }
}

function max<T extends Comparable<T>>(a: T, b: T): T {
  return a.compareTo(b) > 0 ? a : b;
}

// 2. 泛型类 + 泛型方法 + 上下文类型推导
class Box<T> {
  value: T;
  constructor(value: T) {
    this.value = value;
  }
  get(): T {
    return this.value;
  }
  map<U>(fn: (x: T) => U): Box<U> {
    return new Box<U>(fn(this.value));
  }
}

// 3. 泛型静态方法 + 协议约束
class Algorithms {
  static pickMax<T extends Comparable<T>>(a: T, b: T): T {
    return a.compareTo(b) >= 0 ? a : b;
  }
}

// 4. 泛型参数变型标注（in / out）
interface Producer<out T> {
  produce(): T;
}

interface Consumer<in T> {
  consume(item: T): number;
}

class NumberProducer implements Producer<number> {
  n: number;
  constructor(n: number) {
    this.n = n;
  }
  produce(): number {
    return this.n;
  }
}

// 5. 可变参数元组类型
type Push<T extends unknown[], U> = [...T, U];
type Concat<A extends unknown[], B extends unknown[]> = [...A, ...B];
type Triple = Push<[number, string], boolean>;
type Merged = Concat<[number], [string, number]>;

// 6. 函数重载
function formatVal(x: number): string;
function formatVal(x: string): string;
function formatVal(x: number | string): string {
  if (typeof x === "number") {
    return x > 0 ? "pos" : "nonpos";
  }
  return "str:" + x;
}

const s1 = new Score(10);
const s2 = new Score(25);
const bestScore = max(s1, s2);

const v1 = new Version(1, 9);
const v2 = new Version(2, 1);
const bestVer = Algorithms.pickMax(v1, v2);

const numBox = new Box<number>(21);
const doubledBox = numBox.map((x) => x * 2);
const labelBox = doubledBox.map((n) => (n === 42 ? "answer" : "other"));

const prod = new NumberProducer(77);
const t3: Triple = [1, "ok", true];
const m3: Merged = [5, "hi", 9];

console.log(bestScore.value);
console.log(bestVer.major);
console.log(bestVer.minor);
console.log(numBox.get());
console.log(doubledBox.get());
console.log(labelBox.get());
console.log(prod.produce());
console.log(t3[0]);
console.log(t3[1]);
console.log(m3[2]);
console.log(formatVal(5));
console.log(formatVal("tynel"));
`

	srcPath := filepath.Join(dir, "generics_protocol.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入 generics_protocol.ts 失败：%v", err)
	}

	// 1. 验证前端 Facts 提取了协议方法、泛型类/方法参数、变型标注与可变元组，且独立 sema.Check 零报错
	factsRes, err := h.Analyze(srcPath, "facts", toolchain.Exec{})
	if err != nil {
		t.Fatalf("提取 facts 失败：%v", err)
	}
	if code := factsRes.ExitCode(); code != 0 {
		t.Fatalf("提取 facts 返回退出码 %d：diag=%+v cap=%+v", code, factsRes.Diagnostics, factsRes.Capability)
	}

	// 验证 Producer 的 out 变型标注和 Consumer 的 in 变型标注已提取到 Facts.Aliases
	aliasMap := make(map[string]frontend.Alias)
	for _, al := range factsRes.Facts.Aliases {
		aliasMap[al.Name] = al
	}
	if prodAlias, ok := aliasMap["Producer"]; !ok || len(prodAlias.TypeParamVariances) != 1 || prodAlias.TypeParamVariances[0] != "out" {
		t.Fatalf("Producer 应记录 out 变型标注，实际 %+v", prodAlias)
	}
	if consAlias, ok := aliasMap["Consumer"]; !ok || len(consAlias.TypeParamVariances) != 1 || consAlias.TypeParamVariances[0] != "in" {
		t.Fatalf("Consumer 应记录 in 变型标注，实际 %+v", consAlias)
	}

	// 验证独立 sema.Evaluator 能求值可变参数元组 Concat<[number], [string, number]> -> [number, string, number]
	eval := sema.NewEvaluator(factsRes.Facts)
	concatEval, err := eval.Evaluate(&frontend.Type{
		Kind: frontend.KindNamed,
		Name: "Concat",
		TypeArgs: []frontend.Type{
			{Kind: frontend.KindTuple, Elements: []frontend.Type{{Kind: frontend.KindNumber}}},
			{Kind: frontend.KindTuple, Elements: []frontend.Type{{Kind: frontend.KindString}, {Kind: frontend.KindNumber}}},
		},
	})
	if err != nil || concatEval == nil || concatEval.Kind != frontend.KindTuple || len(concatEval.Elements) != 3 {
		t.Fatalf("独立 sema.Evaluator 求值可变参数元组 Concat 失败: res=%+v err=%v", concatEval, err)
	}

	snap, err := source.Read(srcPath, source.DefaultLimits())
	if err != nil {
		t.Fatalf("读取源码快照失败：%v", err)
	}
	if findings := sema.Check(snap, factsRes.Facts); len(findings) != 0 {
		t.Fatalf("独立 sema.Check 对合法泛型协议程序报错：%+v", findings)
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
	exePath := filepath.Join(outDir, "generics_protocol")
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
		"25",
		"2",
		"1",
		"21",
		"42",
		"answer",
		"77",
		"1",
		"ok",
		"9",
		"pos",
		"str:tynel",
	}, "\n") + "\n"
	if got := stdout.String(); got != want {
		t.Fatalf("原生运行输出不匹配：\ngot:\n%s\nwant:\n%s", got, want)
	}

	// 3. 负面用例：不满足 Comparable<T> 协议约束的类必须被拒绝
	badProtoSrc := `interface Comparable<T> { compareTo(other: T): number; }
class Plain { value: number; constructor(v: number) { this.value = v; } }
function max<T extends Comparable<T>>(a: T, b: T): T { return a.compareTo(b) > 0 ? a : b; }
const r = max(new Plain(1), new Plain(2));
console.log(r.value);
`
	badProtoPath := filepath.Join(dir, "bad_protocol.ts")
	if err := os.WriteFile(badProtoPath, []byte(badProtoSrc), 0o600); err != nil {
		t.Fatalf("写入 bad_protocol.ts 失败：%v", err)
	}
	badProtoRes, err := h.Analyze(badProtoPath, "check", toolchain.Exec{})
	if err != nil {
		t.Fatalf("分析 bad_protocol.ts 失败：%v", err)
	}
	if badProtoRes.ExitCode() == 0 {
		t.Fatal("未实现 Comparable<T> 的类传入 max 应被拒绝，实际返回退出码 0")
	}

	// 4. 负面用例：多态递归单态化无限展开必须被递归深度预算拦截（不可死循环）
	boomSrc := `function boom<T>(x: T, n: number): number {
  if (n <= 0) {
    return 0;
  }
  return boom([x], n - 1);
}
console.log(boom(1, 30));
`
	boomPath := filepath.Join(dir, "generic_boom.ts")
	if err := os.WriteFile(boomPath, []byte(boomSrc), 0o600); err != nil {
		t.Fatalf("写入 generic_boom.ts 失败：%v", err)
	}
	boomRes, err := h.Analyze(boomPath, "build", toolchain.Exec{})
	if err != nil {
		// 预期被 lower.generic-recursion-limit 拦截（详情通过 io.WriterTo 输出在 Detail 中）
		msg := err.Error()
		if wt, ok := err.(io.WriterTo); ok {
			var buf bytes.Buffer
			_, _ = wt.WriteTo(&buf)
			msg = buf.String()
		}
		if !strings.Contains(msg, "generic-recursion-limit") {
			t.Fatalf("多态递归应报 lower.generic-recursion-limit，实际错误：%s", msg)
		}
	} else if boomRes.ExitCode() == 0 {
		t.Fatal("无限多态递归单态化应被递归预算拒绝，实际返回退出码 0")
	}
}
