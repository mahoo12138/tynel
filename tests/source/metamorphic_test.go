package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/backend/c99"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS133MetamorphicEquivalenceGoForkAndC99 通过四类语义等价变换（死代码插入、
// for/while 等价重写、常量提取与代数恒等变换），验证原程序与变换后程序在
// Go Fork 与 C99 双后端下的输出和退出码完全一致。
func TestS133MetamorphicEquivalenceGoForkAndC99(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	srcDir := t.TempDir()
	outDir := t.TempDir()

	pairs := []struct {
		name        string
		base        string
		transformed string
	}{
		{
			name: "dead_code_insertion",
			base: `function compute(n: number): number {
  let acc = 0;
  for (let i = 1; i <= n; i++) {
    acc += i * i;
  }
  return acc;
}
console.log(compute(12));
`,
			transformed: `function compute(n: number): number {
  let acc = 0;
  if (false) {
    acc = -99999;
    console.log("never");
  }
  for (let i = 1; i <= n; i++) {
    const unused = i * 3 + 7;
    if (unused < 0 && false) {
      return -1;
    }
    acc += i * i;
  }
  return acc;
}
console.log(compute(12));
`,
		},
		{
			name: "for_to_while_loop_rewrite",
			base: `function sumFiltered(limit: number): number {
  let total = 0;
  for (let i = 0; i < limit; i++) {
    if (i % 3 === 0) {
      continue;
    }
    if (i > 15) {
      break;
    }
    total += i;
  }
  return total;
}
console.log(sumFiltered(25));
`,
			transformed: `function sumFiltered(limit: number): number {
  let total = 0;
  let i = 0;
  while (i < limit) {
    const cur = i;
    i += 1;
    if (cur % 3 === 0) {
      continue;
    }
    if (cur > 15) {
      break;
    }
    total += cur;
  }
  return total;
}
console.log(sumFiltered(25));
`,
		},
		{
			name: "constant_hoisting_and_extraction",
			base: `function poly(x: number): number {
  return (2 * 3 + 1) * x * x + (10 - 4) * x + (5 + 6);
}
console.log(poly(0));
console.log(poly(3));
console.log(poly(-4));
`,
			transformed: `const COEFF_A = 7;
const COEFF_B = 6;
const COEFF_C = 11;
function square(v: number): number {
  return v * v;
}
function poly(x: number): number {
  const x2 = square(x);
  return COEFF_A * x2 + COEFF_B * x + COEFF_C;
}
console.log(poly(0));
console.log(poly(3));
console.log(poly(-4));
`,
		},
		{
			name: "algebraic_and_boolean_identities",
			base: `function evalAll(a: number, b: number, p: boolean, q: boolean): number {
  const cond = !(p && q);
  const pick = cond ? (a + b) : (a - b);
  return (pick | 0) + (a | 0);
}
console.log(evalAll(19, 7, true, false));
console.log(evalAll(19, 7, true, true));
console.log(evalAll(-5, 12, false, false));
`,
			transformed: `function evalAll(a: number, b: number, p: boolean, q: boolean): number {
  const cond = (!p) || (!q);
  const pick = !cond ? ((a - b) * 1 + 0) : ((a + b) * 1 + 0);
  const roundtrip = ((a ^ b) ^ b);
  return (pick | 0) + roundtrip;
}
console.log(evalAll(19, 7, true, false));
console.log(evalAll(19, 7, true, true));
console.log(evalAll(-5, 12, false, false));
`,
		},
	}

	compileAndRun := func(t *testing.T, label, src, backendName string) string {
		t.Helper()
		srcPath := filepath.Join(srcDir, label+".ts")
		if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
			t.Fatalf("写入 %s 失败：%v", label, err)
		}
		res, err := h.Analyze(srcPath, "build", toolchain.Exec{})
		if err != nil {
			t.Fatalf("%s 前端分析失败：%v", label, err)
		}
		if code := res.ExitCode(); code != 0 {
			t.Fatalf("%s 分析退出 %d：diag=%+v cap=%+v", label, code, res.Diagnostics, res.Capability)
		}
		nirBytes, err := nir.EncodeBytes(res.NIR)
		if err != nil {
			t.Fatalf("%s NIR 编码失败：%v", label, err)
		}
		rec, err := build.Run(build.Options{
			Root:        root,
			InputData:   nirBytes,
			Output:      toolchain.HostBinaryRelPath(filepath.Join(outDir, label+"_"+backendName)),
			BackendName: backendName,
		}, toolchain.Exec{})
		if err != nil {
			t.Fatalf("%s (%s) 构建失败：%v", label, backendName, err)
		}
		stdout, stderr, exitCode := runArtifactStreams(t, rec.Output.Path)
		if exitCode != 0 || stderr != "" {
			t.Fatalf("%s (%s) 运行异常：exit=%d stderr=%q", label, backendName, exitCode, stderr)
		}
		return stdout
	}

	for _, tc := range pairs {
		t.Run(tc.name, func(t *testing.T) {
			goBase := compileAndRun(t, tc.name+"_base", tc.base, "gofork")
			goTrans := compileAndRun(t, tc.name+"_trans", tc.transformed, "gofork")
			cBase := compileAndRun(t, tc.name+"_base", tc.base, "c99")
			cTrans := compileAndRun(t, tc.name+"_trans", tc.transformed, "c99")

			if goBase != goTrans {
				t.Fatalf("gofork 语义等价变换前后输出不一致：\nbase:\n%q\ntrans:\n%q", goBase, goTrans)
			}
			if cBase != cTrans {
				t.Fatalf("c99 语义等价变换前后输出不一致：\nbase:\n%q\ntrans:\n%q", cBase, cTrans)
			}
			if goBase != cBase {
				t.Fatalf("gofork 与 c99 基准输出不一致：\ngofork:\n%q\nc99:\n%q", goBase, cBase)
			}
		})
	}
}

// TestS133C99OptimizationLevelO0VsO2 验证同一份 NIR 经 C99 后端生成源码后，
// 在 -O0 与 -O2（以及 -O3）编译优化级别下执行结果完全一致。
func TestS133C99OptimizationLevelO0VsO2(t *testing.T) {
	var ccPath string
	for _, name := range []string{"cc", "gcc", "clang"} {
		if p, err := exec.LookPath(name); err == nil {
			ccPath = p
			break
		}
	}
	if ccPath == "" {
		t.Skip("本机未找到 cc/gcc/clang 编译器")
	}
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()

	src := `interface Box {
  val: number;
}

function makeAdder(delta: number): (x: number) => number {
  let acc = delta;
  return (x: number): number => {
    acc += x;
    return acc;
  };
}

function riskyLoop(n: number): number {
  let total = 0;
  const box: Box = { val: 1 };
  for (let i = 0; i < n; i++) {
    try {
      box.val = (box.val * 3 + i) & 1023;
      if (i % 4 === 3) {
        throw new RangeError("step");
      }
      total += box.val;
    } catch (e) {
      total += e.message.length;
    } finally {
      total += 1;
    }
  }
  return total;
}

const add = makeAdder(5);
console.log(add(10));
console.log(add(20));
console.log(riskyLoop(16));
console.log(-0);
console.log(0.1 + 0.2);
`
	srcPath := filepath.Join(dir, "opt_test.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入源码失败：%v", err)
	}
	res, err := h.Analyze(srcPath, "build", toolchain.Exec{})
	if err != nil || res.ExitCode() != 0 {
		t.Fatalf("前端分析失败：err=%v exit=%d diag=%+v", err, res.ExitCode(), res.Diagnostics)
	}
	cSrc, err := c99.EmitC99(res.NIR)
	if err != nil {
		t.Fatalf("EmitC99 失败：%v", err)
	}
	cFile := filepath.Join(dir, "module.c")
	if err := os.WriteFile(cFile, []byte(cSrc), 0o600); err != nil {
		t.Fatalf("写入 C99 源码失败：%v", err)
	}

	levels := []string{"-O0", "-O2", "-O3"}
	var baseline string
	for i, opt := range levels {
		bin := filepath.Join(dir, toolchain.HostBinaryRelPath("bin_"+opt[1:]))
		cmd := exec.Command(ccPath, "-std=c99", "-pedantic-errors", opt, "-o", bin, cFile, "-lm")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("cc %s 编译失败：%v\n%s", opt, err, string(out))
		}
		stdout, stderr, code := runArtifactStreams(t, bin)
		if code != 0 || stderr != "" {
			t.Fatalf("cc %s 运行异常：exit=%d stderr=%q", opt, code, stderr)
		}
		if i == 0 {
			baseline = stdout
		} else if stdout != baseline {
			t.Fatalf("C99 %s 与 -O0 输出不一致：\n-O0:\n%q\n%s:\n%q", opt, baseline, opt, stdout)
		}
	}
}
