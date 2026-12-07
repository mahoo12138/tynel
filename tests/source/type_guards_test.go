package sourcetest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/sema"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestS92TypeGuardsAndNarrowing(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	src := `interface Dog {
  kind: "dog";
  bark: number;
}

interface Cat {
  kind: "cat";
  meow: number;
}

interface Bird {
  kind: "bird";
  chirp: number;
}

type Pet = Dog | Cat | Bird;

function isDog(p: Pet): p is Dog {
  return p.kind === "dog";
}

function isCat(p: Pet): p is Cat {
  return p.kind === "cat";
}

function isString(v: string | number | boolean): v is string {
  return typeof v === "string";
}

function isNumber(v: string | number | boolean): v is number {
  return typeof v === "number";
}

class Box {
  value: number;
  constructor(v: number) {
    this.value = v;
  }
}

function isBox(b: Box | null): b is Box {
  return b !== null;
}

class Classifier {
  isDogMethod(p: Pet): p is Dog {
    return p.kind === "dog";
  }
}

function scorePet(p: Pet): number {
  if (isDog(p)) {
    return p.bark * 2;
  }
  if (!isCat(p)) {
    return p.chirp + 100;
  }
  return p.meow * 3;
}

function scoreTernary(p: Pet): number {
  return isDog(p) ? p.bark : (isCat(p) ? p.meow : p.chirp);
}

function checkLoudDog(p: Pet): boolean {
  return isDog(p) && p.bark > 5;
}

function describeScalar(v: string | number | boolean): number {
  if (isString(v)) {
    return v.length;
  }
  if (isNumber(v)) {
    return v + 10;
  }
  return v ? 1 : 0;
}

function unbox(b: Box | null): number {
  return isBox(b) ? b.value : -1;
}

const d: Pet = { kind: "dog", bark: 7 };
const c: Pet = { kind: "cat", meow: 9 };
const b: Pet = { kind: "bird", chirp: 4 };
console.log(scorePet(d));
console.log(scorePet(c));
console.log(scorePet(b));
console.log(scoreTernary(d) + scoreTernary(c) + scoreTernary(b));
console.log(checkLoudDog(d));
console.log(checkLoudDog(c));

console.log(describeScalar("tynel"));
console.log(describeScalar(32));
console.log(describeScalar(true));

console.log(unbox(new Box(55)));
console.log(unbox(null));

const cls = new Classifier();
console.log(cls.isDogMethod(d) ? d.bark : 0);

function runStress(): number {
  let total = 0;
  for (let i = 0; i < 60; i++) {
    const item: Pet = i % 3 === 0
      ? { kind: "dog", bark: i }
      : (i % 3 === 1 ? { kind: "cat", meow: i } : { kind: "bird", chirp: i });
    total += scorePet(item);
  }
  return total;
}
console.log(runStress());
`

	srcPath := filepath.Join(dir, "guards.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入 guards.ts 失败：%v", err)
	}

	// 1. 验证前端 Facts 提取了 TypePredicate，且独立 sema.Check 零告警通过
	factsRes, err := h.Analyze(srcPath, "facts", toolchain.Exec{})
	if err != nil {
		t.Fatalf("提取 facts 失败：%v", err)
	}
	if factsRes.Facts == nil {
		t.Fatal("facts 为空")
	}
	foundIsDog := false
	foundMethod := false
	for _, decl := range factsRes.Facts.Declarations {
		if decl.Name == "isDog" && decl.TypePredicate != nil {
			if decl.TypePredicate.Kind != "identifier" || decl.TypePredicate.ParameterName != "p" || decl.TypePredicate.ParameterIndex != 0 {
				t.Fatalf("isDog TypePredicate 不符预期：%+v", decl.TypePredicate)
			}
			foundIsDog = true
		}
		if decl.Name == "isDogMethod" && decl.TypePredicate != nil {
			if decl.TypePredicate.Kind != "identifier" || decl.TypePredicate.ParameterName != "p" || decl.TypePredicate.ParameterIndex != 0 {
				t.Fatalf("isDogMethod TypePredicate 不符预期：%+v", decl.TypePredicate)
			}
			foundMethod = true
		}
	}
	if !foundIsDog {
		t.Fatal("未在 Facts 中发现函数 isDog 的 TypePredicate")
	}
	if !foundMethod {
		t.Fatal("未在 Facts 中发现方法 isDogMethod 的 TypePredicate")
	}

	snap, err := source.Read(srcPath, source.DefaultLimits())
	if err != nil {
		t.Fatalf("加载源码快照失败：%v", err)
	}
	if findings := sema.Check(snap, factsRes.Facts); len(findings) != 0 {
		t.Fatalf("独立 sema.Check 对合法类型守卫程序报错：%+v", findings)
	}

	// 2. 全链路编译为原生可执行文件并在激进 GC 下运行验证输出
	buildRes, err := h.Analyze(srcPath, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("前端 build 分析失败：%v", err)
	}
	if code := buildRes.ExitCode(); code != 0 {
		t.Fatalf("应能编译，实际退出码 %d：diag=%+v cap=%+v", code, buildRes.Diagnostics, buildRes.Capability)
	}
	data, err := nir.EncodeBytes(buildRes.NIR)
	if err != nil {
		t.Fatalf("NIR 编码失败：%v", err)
	}
	exePath := filepath.Join(outDir, "guards")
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
		t.Fatalf("运行失败：%v\nstderr=%s", err, stderr.String())
	}

	// 循环总和计算：i=0..59
	//   i%3==0 (20 项: 0,3,...,57, sum=570): 2*i -> 1140
	//   i%3==1 (20 项: 1,4,...,58, sum=590): 3*i -> 1770
	//   i%3==2 (20 项: 2,5,...,59, sum=610): i+100 -> 2610
	//   total = 1140 + 1770 + 2610 = 5520
	want := strings.Join([]string{
		"14",
		"27",
		"104",
		"20",
		"true",
		"false",
		"5",
		"42",
		"1",
		"55",
		"-1",
		"7",
		"5520",
	}, "\n") + "\n"
	if got := stdout.String(); got != want {
		t.Fatalf("输出不匹配：\ngot:\n%s\nwant:\n%s", got, want)
	}

	// 3. asserts 断言函数类型谓词（Phase 3A 已完整支持）：验证前端 check 正常通过
	assertsSrc := `function assertNum(x: number | string): asserts x is number {
  if (typeof x !== "number") {
    throw new Error("not number");
  }
}
const v: number | string = 1;
assertNum(v);
console.log(v);
`
	assertsPath := filepath.Join(dir, "asserts.ts")
	if err := os.WriteFile(assertsPath, []byte(assertsSrc), 0o600); err != nil {
		t.Fatalf("写入 asserts.ts 失败：%v", err)
	}
	resAsserts, err := h.Analyze(assertsPath, "check", toolchain.Exec{})
	if err != nil {
		t.Fatalf("分析 asserts.ts 失败：%v", err)
	}
	if code := resAsserts.ExitCode(); code != 0 {
		t.Fatalf("asserts 类型谓词应通过 check（退出 0），实际退出 %d：diag=%+v cap=%+v", code, resAsserts.Diagnostics, resAsserts.Capability)
	}
}
