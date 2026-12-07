package bootstraptest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

func runBinary(t *testing.T, bin string, stdin string, env ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	if len(env) > 0 {
		cmd.Env = env
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			exitCode = ee.ExitCode()
		} else {
			t.Fatalf("执行 %s 失败：%v", bin, err)
		}
	}
	return outBuf.String(), errBuf.String(), exitCode
}

// TestS153BootstrapStage0ToStage1AndDualBackendVerification 端到端验证 Stage 15 自举闭环（15A–15D）：
//   - 15A（Stage 0）：可信 Go 种子编译器 ./bin/tynel
//   - 15B（Stage 1）：Stage 0 原生编译纯 Tynel 编译器核心 stage1_compiler/main.ts
//   - 15C（差分与三重校验）：Stage 1 产出 NIR Schema 6 通过 Go nir.Verify + 纯 Tynel nir-checker 双校验，
//     并经 Go Fork 与 C99 双后端构建运行，与 Stage 0 原生执行结果逐字节一致
//   - 15D（可重复 Bootstrap）：两次独立构建 Stage 1 具有完全一致的构建身份，且产出 NIR SHA-256 严格确定
func TestS153BootstrapStage0ToStage1AndDualBackendVerification(t *testing.T) {
	root := repoRoot(t)
	stage0Bin := ensureTynelBin(t, root)

	// 15B：用 Stage 0 编译 Stage 1 纯 Tynel 编译器与纯 Tynel NIR 校验器
	stage1Bin := buildNativeTouchstone(t, root, stage0Bin, "tests/bootstrap/stage1_compiler/main.ts", "stage1-compiler")
	nirCheckerBin := buildNativeTouchstone(t, root, stage0Bin, "tests/bootstrap/nir_checker/main.ts", "nir-checker")

	// 15D：独立二次构建 Stage 1，核对构建身份确定性
	stage1BinRepro := buildNativeTouchstone(t, root, stage0Bin, "tests/bootstrap/stage1_compiler/main.ts", "stage1-compiler-repro")
	readIdentityHash := func(binPath string) string {
		t.Helper()
		raw, err := os.ReadFile(binPath + ".build.json")
		if err != nil {
			t.Fatalf("读取构建记录失败：%v", err)
		}
		var rec struct {
			Identity struct {
				Hash           string `json:"hash"`
				ArtifactSHA256 string `json:"artifactSha256"`
			} `json:"identity"`
		}
		if err := json.Unmarshal(raw, &rec); err != nil {
			t.Fatalf("解析构建记录失败：%v", err)
		}
		if rec.Identity.Hash == "" {
			t.Fatalf("构建身份哈希为空")
		}
		return rec.Identity.Hash + ":" + rec.Identity.ArtifactSHA256
	}
	if id1, id2 := readIdentityHash(stage1Bin), readIdentityHash(stage1BinRepro); id1 != id2 {
		t.Fatalf("可重复 Bootstrap 构建身份不一致：%s != %s", id1, id2)
	}

	programs := []struct {
		name string
		src  string
	}{
		{
			name: "recursive_fib_and_arithmetic",
			src: `function fib(n: number): number {
  if (n <= 1) {
    return n;
  }
  return fib(n - 1) + fib(n - 2);
}

const a: number = fib(10);
const b: number = (a * 2 - 10) / 5;
console.log(a);
console.log(b);
console.log(-b);
`,
		},
		{
			name: "while_break_continue_control_flow",
			src: `function sumFiltered(limit: number): number {
  let total: number = 0;
  let i: number = 0;
  while (i < limit) {
    i = i + 1;
    if (i % 3 === 0) {
      continue;
    }
    if (i > 12) {
      break;
    }
    total = total + i;
  }
  return total;
}

console.log(sumFiltered(20));
`,
		},
		{
			name: "strings_booleans_and_comparisons",
			src: `function greet(who: string): string {
  return "hello, " + who;
}

const msg: string = greet("tynel-stage15");
const ok: boolean = msg === "hello, tynel-stage15";
console.log(msg);
console.log(ok);
console.log(!ok);
`,
		},
	}

	workParent := filepath.Join(root, ".work", "bootstrap-s15")
	if err := os.MkdirAll(workParent, 0o755); err != nil {
		t.Fatal(err)
	}
	workDir, err := os.MkdirTemp(workParent, "run-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(workDir) })

	for _, tc := range programs {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			// 1. Stage 0 基准编译与运行
			srcPath := filepath.Join(workDir, tc.name+".ts")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0o600); err != nil {
				t.Fatal(err)
			}
			relSrc, err := filepath.Rel(root, srcPath)
			if err != nil {
				t.Fatal(err)
			}
			relSrc = filepath.ToSlash(relSrc)
			stage0OutBin := filepath.Join(workDir, toolchain.HostBinaryRelPath(tc.name+"_stage0"))
			ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
			defer cancel()
			cmd := exec.CommandContext(ctx, stage0Bin, "build", relSrc, "-o", stage0OutBin)
			cmd.Dir = root
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("Stage 0 编译 %s 失败：%v\n%s", tc.name, err, string(out))
			}
			stage0Stdout, stage0Stderr, stage0Code := runBinary(t, stage0OutBin, "")
			if stage0Code != 0 || stage0Stderr != "" {
				t.Fatalf("Stage 0 运行异常：code=%d stderr=%q", stage0Code, stage0Stderr)
			}

			// 2. Stage 1 编译为 NIR Schema 6（在 GOGC=1 激进 GC 下运行两次验证确定性）
			nir1, err1, code1 := runBinary(t, stage1Bin, tc.src, "GOGC=1", "GOMAXPROCS=1")
			if code1 != 0 || err1 != "" {
				t.Fatalf("Stage 1 编译失败：code=%d stderr=%q", code1, err1)
			}
			nir2, err2, code2 := runBinary(t, stage1BinRepro, tc.src, "GOGC=1", "GOMAXPROCS=1")
			if code2 != 0 || err2 != "" {
				t.Fatalf("Stage 1 二次复现编译失败：code=%d stderr=%q", code2, err2)
			}
			sum1 := sha256.Sum256([]byte(nir1))
			sum2 := sha256.Sum256([]byte(nir2))
			if hex.EncodeToString(sum1[:]) != hex.EncodeToString(sum2[:]) {
				t.Fatalf("两次 Stage 1 产出的 NIR 摘要不一致")
			}

			// 3. 三重校验 A：Go nir.DecodeBytes + nir.Verify
			mod, err := nir.DecodeBytes([]byte(nir1), nir.DefaultLimits())
			if err != nil {
				t.Fatalf("Stage 1 产出的 NIR 无法被 Go 解码：%v\n%s", err, nir1)
			}
			if mod.SchemaVersion != nir.SchemaVersion {
				t.Fatalf("Stage 1 产出 schemaVersion=%d，期望 %d", mod.SchemaVersion, nir.SchemaVersion)
			}
			if err := nir.Verify(mod); err != nil {
				t.Fatalf("Stage 1 产出的 NIR 未通过 Go nir.Verify：%v\n%s", err, nir1)
			}

			// 4. 三重校验 B：纯 Tynel nir-checker 独立校验 Stage 1 产出的 NIR
			chkOut, chkErr, chkCode := runBinary(t, nirCheckerBin, nir1, "GOGC=1", "GOMAXPROCS=1")
			if chkCode != 0 || chkErr != "" {
				t.Fatalf("纯 Tynel nir-checker 执行失败：code=%d stderr=%q", chkCode, chkErr)
			}
			var rep nirCheckerReport
			if err := json.Unmarshal([]byte(chkOut), &rep); err != nil {
				t.Fatalf("解析 nir-checker 报告失败：%v\n%s", err, chkOut)
			}
			if !rep.OK || len(rep.Errors) != 0 {
				t.Fatalf("纯 Tynel nir-checker 拒绝了 Stage 1 产出的 NIR：%+v", rep)
			}

			// 5. 三重校验 C：将 Stage 1 产出的 NIR 经 Go Fork 与 C99 双后端编成原生可执行文件并运行差分
			for _, backendName := range []string{"gofork", "c99"} {
				rec, err := build.Run(build.Options{
					Root:        root,
					InputData:   []byte(nir1),
					Output:      filepath.Join(workDir, toolchain.HostBinaryRelPath(tc.name+"_stage1_"+backendName)),
					BackendName: backendName,
				}, toolchain.Exec{})
				if err != nil {
					t.Fatalf("Stage 1 NIR 经 %s 后端构建失败：%v", backendName, err)
				}
				gotOut, gotErr, gotCode := runBinary(t, rec.Output.Path, "")
				if gotCode != 0 || gotErr != "" {
					t.Fatalf("Stage 1 (%s) 原生产物运行异常：code=%d stderr=%q", backendName, gotCode, gotErr)
				}
				if gotOut != stage0Stdout {
					t.Fatalf("Stage 1 (%s) 与 Stage 0 输出不一致：\nstage0:\n%q\nstage1(%s):\n%q",
						backendName, stage0Stdout, backendName, gotOut)
				}
			}
		})
	}

	// 负向语义校验：Stage 1 必须显式拒绝未定义变量、重复函数、参数个数不匹配与循环外 break
	badCases := []struct {
		name       string
		src        string
		wantSubstr string
	}{
		{"undefined_ident", `console.log(missingVar);`, "undefined-ident:missingVar"},
		{"duplicate_func", `function f(): number { return 1; } function f(): number { return 2; }`, "duplicate-func:f"},
		{"arity_mismatch", `function f(x: number): number { return x; } console.log(f(1, 2));`, "arity-mismatch:f"},
		{"break_outside_loop", `break;`, "break-outside-loop"},
	}
	for _, tc := range badCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			_, stderr, code := runBinary(t, stage1Bin, tc.src, "GOGC=1", "GOMAXPROCS=1")
			if code != abi.UncaughtExceptionExit {
				t.Fatalf("Stage 1 应以退出码 %d 拒绝 %s，实际 %d (stderr=%q)", abi.UncaughtExceptionExit, tc.name, code, stderr)
			}
			if !strings.Contains(stderr, tc.wantSubstr) {
				t.Fatalf("Stage 1 错误输出 %q 未包含 %q", stderr, tc.wantSubstr)
			}
		})
	}
}
