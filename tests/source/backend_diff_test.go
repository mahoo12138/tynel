package sourcetest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/backend/c99"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestS103DifferentialGoForkVsC99Backend(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	// 内置后端（含 c99）已由 internal/build.Run 显式注册，无需依赖测试包导入副作用。
	_ = c99.BackendName

	cases := []struct {
		name string
		src  string
	}{
		{
			name: "arithmetic_and_recursion",
			src: `function fib(n: number): number {
  if (n <= 1) {
    return n;
  }
  return fib(n - 1) + fib(n - 2);
}

function sumEven(limit: number): number {
  let acc = 0;
  for (let i = 0; i < limit; i++) {
    if (i % 2 !== 0) {
      continue;
    }
    acc += i;
  }
  return acc;
}

console.log(fib(10));
console.log(sumEven(20));
console.log(-0);
console.log((10 & 6) | 1);
console.log(1 << 4);
`,
		},
		{
			name: "objects_arrays_strings_unions",
			src: `interface Point {
  x: number;
  y: number;
}

function move(p: Point, dx: number, dy: number): number {
  p.x += dx;
  p.y += dy;
  return p.x * 10 + p.y;
}

function unwrapOr(v: number | null, fallback: number): number {
  if (v === null) {
    return fallback;
  }
  return v + 1;
}

const pt: Point = { x: 2, y: 3 };
console.log(move(pt, 5, 4));
const xs: number[] = [3, 6, 9];
xs[1] = 12;
console.log(xs.length);
console.log(xs[0] + xs[1] + xs[2]);
console.log(unwrapOr(41, 0));
console.log(unwrapOr(null, 99));
const greeting: string = "Hello, " + "世界😀";
console.log(greeting);
console.log(greeting.length);
console.log(greeting === "Hello, 世界😀");
`,
		},
		{
			name: "string_literal_return_lifetime",
			src: `function greeting(): string {
  return "hello";
}

function empty(): string {
  return "";
}

function nested(): string {
  return greeting() + " world";
}

console.log(greeting());
console.log(empty());
console.log(nested());
`,
		},
		{
			name: "floating_point_formatting_semantics",
			src: `console.log(0.1);
console.log(0.2);
console.log(0.1 + 0.2);
console.log(1e-7);
console.log(1e21);
console.log(-0);
console.log(1 / 0);
console.log(-1 / 0);
console.log(0 / 0);
console.log(9007199254740991);
console.log(9007199254740992);
`,
		},
		{
			name: "first_class_functions_and_closures",
			src: `function apply(fn: (x: number) => number, v: number): number {
  return fn(v);
}

function double(x: number): number {
  return x * 2;
}

function makeCounter(start: number): () => number {
  let count = start;
  return (): number => {
    count += 1;
    return count;
  };
}

console.log(apply(double, 21));
const c = makeCounter(10);
console.log(c());
console.log(c());
`,
		},
		{
			name: "exceptions_try_catch_finally",
			src: `class AppError extends Error {
  code: number;
  constructor(msg: string, code: number) {
    super(msg);
    this.name = "AppError";
    this.code = code;
  }
}

function risky(flag: number): number {
  try {
    if (flag === 1) {
      throw new TypeError("bad type");
    }
    if (flag === 2) {
      throw new AppError("custom fail", 404);
    }
    return 77;
  } catch (e) {
    if (e instanceof AppError) {
      console.log(e.name + ":" + e.message);
      return e.code;
    }
    if (e instanceof TypeError) {
      console.log(e.name + ":" + e.message);
      return -1;
    }
    throw e;
  } finally {
    console.log("finally:" + (flag === 0 ? "ok" : "err"));
  }
}

console.log(risky(0));
console.log(risky(1));
console.log(risky(2));
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".ts")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0o600); err != nil {
				t.Fatalf("写入源码失败：%v", err)
			}
			res, err := h.Analyze(srcPath, "build", toolchain.Exec{})
			if err != nil {
				t.Fatalf("前端分析失败：%v", err)
			}
			if code := res.ExitCode(); code != 0 {
				t.Fatalf("期望退出 0，实际 %d：diag=%+v cap=%+v", code, res.Diagnostics, res.Capability)
			}
			nirBytes, err := nir.EncodeBytes(res.NIR)
			if err != nil {
				t.Fatalf("NIR 编码失败：%v", err)
			}

			// 1. Go Fork 后端构建与运行
			goRec, err := build.Run(build.Options{
				Root:        root,
				InputData:   nirBytes,
				Output:      toolchain.HostBinaryRelPath(filepath.Join(outDir, tc.name+"_gofork")),
				BackendName: "gofork",
			}, toolchain.Exec{})
			if err != nil {
				t.Fatalf("gofork 构建失败：%v", err)
			}
			goOut, goCode := runArtifact(t, goRec.Output.Path)

			// 2. 非 Go C99 后端构建与运行
			cRec, err := build.Run(build.Options{
				Root:        root,
				InputData:   nirBytes,
				Output:      toolchain.HostBinaryRelPath(filepath.Join(outDir, tc.name+"_c99")),
				BackendName: "c99",
			}, toolchain.Exec{})
			if err != nil {
				t.Fatalf("c99 构建失败：%v", err)
			}
			if cRec.RuntimeABI != abi.VersionV2String() {
				t.Fatalf("c99 构建记录 RuntimeABI=%q，期望 %q", cRec.RuntimeABI, abi.VersionV2String())
			}
			cOut, cCode := runArtifact(t, cRec.Output.Path)

			if goCode != 0 || cCode != 0 {
				t.Fatalf("退出码异常：gofork=%d c99=%d", goCode, cCode)
			}
			if goOut != cOut {
				t.Fatalf("双后端输出不一致：\ngofork:\n%q\nc99:\n%q", goOut, cOut)
			}
		})
	}
}
