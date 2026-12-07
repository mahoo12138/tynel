package sourcetest

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func runArtifactStreams(t *testing.T, binPath string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(binPath)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exitCode = ee.ExitCode()
		} else {
			t.Fatalf("运行产物 %s 失败：%v", binPath, err)
		}
	}
	return outBuf.String(), errBuf.String(), exitCode
}

// TestS132ExtendedBackendDiffGoForkVsC99 对比 Go Fork 与 C99 双后端在
// stdout、stderr、退出码（0 / 6 / 8）、未捕获异常、数组越界、IEEE 754 浮点边界、
// UTF-16 代理对边界与异常控制流穿透下的一致性。
func TestS132ExtendedBackendDiffGoForkVsC99(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	srcDir := t.TempDir()
	outDir := t.TempDir()

	cases := []struct {
		name               string
		src                string
		wantExit           int
		wantStderrContains string
		requireEmptyStderr bool
	}{
		{
			name:               "exit0_ieee754_and_bitwise_boundaries",
			wantExit:           0,
			requireEmptyStderr: true,
			src: `const negZero = -0;
const posZero = 0;
console.log(negZero);
console.log(posZero);
console.log(negZero === posZero);
const inf = 1 / 0;
const ninf = -1 / 0;
const nan = 0 / 0;
console.log(inf);
console.log(ninf);
console.log(nan);
console.log(nan === nan);
console.log(nan !== nan);
console.log(-7 % 3);
console.log(7 % -3);
console.log(-1 >>> 0);
console.log(1 << 31);
console.log((-1) >> 31);
console.log(~0);
console.log((2147483647 + 1) | 0);
console.log(5e-324);
console.log(1.7976931348623157e+308);
`,
		},
		{
			name:               "exit0_utf16_surrogate_pairs_and_unicode",
			wantExit:           0,
			requireEmptyStderr: true,
			src: `const emoji = "😀";
const mixed = "A" + emoji + "中" + "🚀" + "Z";
console.log(emoji);
console.log(emoji.length);
console.log(mixed);
console.log(mixed.length);
console.log("" === "");
console.log(("".length));
console.log(mixed === "A😀中🚀Z");
console.log(mixed !== "A😀中🚀z");

function echo(s: string): string {
  return s + "!" + emoji;
}
console.log(echo("你好"));
console.log(echo("你好").length);
`,
		},
		{
			name:               "exit0_exception_control_flow_penetration",
			wantExit:           0,
			requireEmptyStderr: true,
			src: `function earlyReturnWithFinally(v: number): number {
  try {
    if (v > 0) {
      return v * 10;
    }
    throw new Error("non-positive");
  } catch (e) {
    console.log("caught:" + e.message);
    return -1;
  } finally {
    console.log("fin:" + (v > 0 ? "pos" : "neg"));
  }
}

function loopBreakContinueFinally(): number {
  let sum = 0;
  for (let i = 0; i < 6; i++) {
    try {
      if (i === 2) {
        continue;
      }
      if (i === 5) {
        break;
      }
      sum += i;
    } finally {
      sum += 100;
    }
  }
  return sum;
}

function nestedRethrow(): string {
  try {
    try {
      throw new TypeError("inner-type");
    } catch (e) {
      console.log("inner:" + e.name);
      throw e;
    } finally {
      console.log("inner-fin");
    }
  } catch (outer) {
    return outer.name + ":" + outer.message;
  }
}

console.log(earlyReturnWithFinally(3));
console.log(earlyReturnWithFinally(0));
console.log(loopBreakContinueFinally());
console.log(nestedRethrow());
`,
		},
		{
			name:     "exit6_array_oob_high",
			wantExit: abi.DataErrorExit,
			src: `console.log("before-oob");
const xs: number[] = [10, 20, 30];
console.log(xs[3]);
console.log("unreachable");
`,
		},
		{
			name:     "exit6_array_oob_negative_write",
			wantExit: abi.DataErrorExit,
			src: `console.log("before-neg-write");
const xs: number[] = [1, 2];
xs[-1] = 99;
console.log("unreachable");
`,
		},
		{
			name:               "exit8_uncaught_builtin_error",
			wantExit:           abi.UncaughtExceptionExit,
			wantStderrContains: "Uncaught RangeError: boom range",
			src: `function fail(): void {
  console.log("before-throw");
  throw new RangeError("boom range");
}
fail();
`,
		},
		{
			name:               "exit8_uncaught_after_finally",
			wantExit:           abi.UncaughtExceptionExit,
			wantStderrContains: "Uncaught Error: fatal-after-fin",
			src: `function failWithFinally(): void {
  try {
    console.log("try-body");
    throw new Error("fatal-after-fin");
  } finally {
    console.log("finally-ran");
  }
}
failWithFinally();
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(srcDir, tc.name+".ts")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0o600); err != nil {
				t.Fatalf("写入源码失败：%v", err)
			}
			res, err := h.Analyze(srcPath, "build", toolchain.Exec{})
			if err != nil {
				t.Fatalf("前端分析失败：%v", err)
			}
			if code := res.ExitCode(); code != 0 {
				t.Fatalf("分析阶段期望退出 0，实际 %d：diag=%+v cap=%+v", code, res.Diagnostics, res.Capability)
			}
			nirBytes, err := nir.EncodeBytes(res.NIR)
			if err != nil {
				t.Fatalf("NIR 编码失败：%v", err)
			}

			goRec, err := build.Run(build.Options{
				Root:        root,
				InputData:   nirBytes,
				Output:      toolchain.HostBinaryRelPath(filepath.Join(outDir, tc.name+"_gofork")),
				BackendName: "gofork",
			}, toolchain.Exec{})
			if err != nil {
				t.Fatalf("gofork 构建失败：%v", err)
			}
			cRec, err := build.Run(build.Options{
				Root:        root,
				InputData:   nirBytes,
				Output:      toolchain.HostBinaryRelPath(filepath.Join(outDir, tc.name+"_c99")),
				BackendName: "c99",
			}, toolchain.Exec{})
			if err != nil {
				t.Fatalf("c99 构建失败：%v", err)
			}

			goOut, goErr, goCode := runArtifactStreams(t, goRec.Output.Path)
			cOut, cErr, cCode := runArtifactStreams(t, cRec.Output.Path)

			if goCode != tc.wantExit || cCode != tc.wantExit {
				t.Fatalf("退出码不匹配：want=%d gofork=%d c99=%d\ngofork stderr: %q\nc99 stderr: %q",
					tc.wantExit, goCode, cCode, goErr, cErr)
			}
			if goOut != cOut {
				t.Fatalf("双后端 stdout 不一致：\ngofork:\n%q\nc99:\n%q", goOut, cOut)
			}
			if tc.requireEmptyStderr {
				if goErr != "" || cErr != "" {
					t.Fatalf("期望 stderr 为空：gofork=%q c99=%q", goErr, cErr)
				}
			}
			if tc.wantStderrContains != "" {
				if !strings.Contains(goErr, tc.wantStderrContains) {
					t.Errorf("gofork stderr %q 未包含 %q", goErr, tc.wantStderrContains)
				}
				if !strings.Contains(cErr, tc.wantStderrContains) {
					t.Errorf("c99 stderr %q 未包含 %q", cErr, tc.wantStderrContains)
				}
			}
		})
	}
}
