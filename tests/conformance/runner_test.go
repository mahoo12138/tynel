package conformance

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/pipeline"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

const runTimeout = 30 * time.Second

func locateRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("定位仓库根失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(toolchain.LockPath))); err != nil {
		t.Fatalf("仓库根 %s 缺少锁文件: %v", root, err)
	}
	return root
}

func suiteRoot(repoRoot string) string {
	return filepath.Join(repoRoot, "tests", "conformance")
}

// TestConformanceManifestAndCoverage 验证全部 13 个语言域均有可执行一致性用例，
// 且每条用例都完整声明了编译结果、运行结果/诊断码、退出码、适用后端、Node 参考策略与规范引用。
func TestConformanceManifestAndCoverage(t *testing.T) {
	root := locateRepoRoot(t)
	cases, err := discoverCases(suiteRoot(root))
	if err != nil {
		t.Fatalf("扫描一致性用例失败: %v", err)
	}
	if len(cases) == 0 {
		t.Fatal("未发现任何一致性测试用例")
	}

	seenID := make(map[string]bool, len(cases))
	byCat := make(map[string]int, len(RequiredCategories))
	for _, c := range cases {
		if err := validateCase(root, c); err != nil {
			t.Errorf("用例契约校验失败: %v", err)
		}
		if seenID[c.ID] {
			t.Errorf("重复的一致性用例 ID: %s", c.ID)
		}
		seenID[c.ID] = true
		byCat[c.Category]++
	}
	for _, cat := range RequiredCategories {
		if byCat[cat] == 0 {
			t.Errorf("必需的语言域目录 tests/conformance/%s 缺少一致性测试用例", cat)
		}
	}
}

// TestConformanceSuite 执行全部语言级 2×2 一致性测试（双 Checker × 双 Backend）：
//  1. 按 checkerModes 分别执行默认检查器（default）与独立语义检查器（TYNEL_CHECKER=sema），
//     保留各模式产出的独立 NIR 并经 nir.DecodeBytes + nir.Verify 双重校验；
//  2. 对每个 (checkerMode, backend) 组合独立构建并执行（共 2×2 = 4 条全链路，
//     或校验 unsupported 后端在构建前以退出码 3 显式拒绝）；
//  3. 强制断言全部 2×2 受支持单元的退出码、标准输出与副作用顺序逐字节强一致；
//  4. 若宿主存在 Node.js，仅对 nodeReference.mode 为 exact/spelling 的用例执行参考对照，
//     对 mode=diverges 的用例以 Tynel 规范为准。
func TestConformanceSuite(t *testing.T) {
	root := locateRepoRoot(t)
	cases, err := discoverCases(suiteRoot(root))
	if err != nil {
		t.Fatalf("扫描一致性用例失败: %v", err)
	}

	h, err := host.Ensure(root, toolchain.Exec{}, nil)
	if err != nil {
		t.Fatalf("前端宿主不可用: %v", err)
	}
	nodeBin, _ := exec.LookPath("node")

	type cellOutcome struct {
		mode    string
		backend string
		exit    int
		stdout  string
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.ID, func(t *testing.T) {
			if err := validateCase(root, tc); err != nil {
				t.Fatalf("用例契约非法: %v", err)
			}
			entryPath := filepath.Join(tc.Dir, filepath.FromSlash(tc.Entry))

			// 1. 按声明的 checkerModes 分别产出并校验各模式自己的 NIR（不再丢弃 sema NIR）。
			multiFile := countTSFiles(tc.Dir) > 1
			nirByMode := make(map[string][]byte, len(tc.CheckerModes))
			for _, mode := range tc.CheckerModes {
				if multiFile {
					nirBytes := dumpMergedNIRWithMode(t, root, tc.Dir, tc.Entry, mode)
					mod, err := nir.DecodeBytes(nirBytes, nir.DefaultLimits())
					if err != nil {
						t.Fatalf("[%s] 多文件 NIR 解码失败: %v", mode, err)
					}
					if err := nir.Verify(mod); err != nil {
						t.Fatalf("[%s] 多文件 NIR 校验失败: %v", mode, err)
					}
					nirByMode[mode] = nirBytes
					continue
				}
				res := analyzeWithMode(t, h, entryPath, mode, tc.Compile == "ok")
				if tc.Compile != "ok" {
					assertCompileFailure(t, tc, mode, res)
					continue
				}
				if code := res.ExitCode(); code != 0 {
					t.Fatalf("[%s] 期望编译成功，实际退出 %d：diag=%+v cap=%+v", mode, code, res.Diagnostics, res.Capability)
				}
				if res.NIR == nil {
					t.Fatalf("[%s] 前端未返回 NIR", mode)
				}
				if err := nir.Verify(res.NIR); err != nil {
					t.Fatalf("[%s] NIR 校验失败: %v", mode, err)
				}
				encoded, err := nir.EncodeBytes(res.NIR)
				if err != nil {
					t.Fatalf("[%s] NIR 编码失败: %v", mode, err)
				}
				nirByMode[mode] = encoded
			}
			if tc.Compile != "ok" {
				return
			}

			// 2. 完整 2×2 执行矩阵：(checkerMode ∈ checkerModes) × (backend ∈ {gofork, c99})
			outDir := t.TempDir()
			safeName := strings.ReplaceAll(tc.ID, "/", "_")
			var outcomes []cellOutcome

			for _, mode := range tc.CheckerModes {
				modeNIR := nirByMode[mode]
				for _, backendName := range []string{"gofork", "c99"} {
					cellLabel := mode + "/" + backendName
					binRel := toolchain.HostBinaryRelPath(filepath.Join(outDir, safeName+"_"+mode+"_"+backendName))
					if tc.Backends[backendName] == "supported" {
						rec, err := build.Run(build.Options{
							Root:        root,
							InputData:   modeNIR,
							Output:      binRel,
							BackendName: backendName,
						}, toolchain.Exec{})
						if err != nil {
							t.Fatalf("[%s] 构建失败: %v", cellLabel, err)
						}
						out, code := runNative(t, rec.Output.Path, tc.Env)
						if code != tc.ExpectedExitCode {
							t.Fatalf("[%s] 退出码=%d，期望 %d；stdout=%q", cellLabel, code, tc.ExpectedExitCode, out)
						}
						if tc.ExpectedStdout != "" && out != tc.ExpectedStdout {
							t.Fatalf("[%s] 输出不匹配：\ngot:  %q\nwant: %q", cellLabel, out, tc.ExpectedStdout)
						}
						if err := verifyEffectsOrder(out, tc.ExpectedEffects); err != nil {
							t.Fatalf("[%s] %v", cellLabel, err)
						}
						outcomes = append(outcomes, cellOutcome{
							mode:    mode,
							backend: backendName,
							exit:    code,
							stdout:  out,
						})
					} else {
						_, err := build.Run(build.Options{
							Root:        root,
							InputData:   modeNIR,
							Output:      binRel + "_reject",
							BackendName: backendName,
						}, toolchain.Exec{})
						if err == nil {
							t.Fatalf("[%s] 声明为 unsupported，但构建未拒绝", cellLabel)
						}
						if gotExit := diagnostic.ExitCode(err); gotExit != diagnostic.ExitCapability {
							t.Fatalf("[%s] 拒绝退出码=%d，期望 %d（err=%v）", cellLabel, gotExit, diagnostic.ExitCapability, err)
						}
						wantDiag := tc.BackendRejectDiag[backendName]
						if !strings.Contains(err.Error(), wantDiag) {
							t.Fatalf("[%s] 拒绝诊断=%q，期望包含 %q", cellLabel, err.Error(), wantDiag)
						}
					}
				}
			}

			// 3. 2×2 四向强一致断言：所有受支持单元必须产出完全一致的退出码与标准输出。
			if len(outcomes) > 1 {
				ref := outcomes[0]
				for _, cur := range outcomes[1:] {
					if cur.exit != ref.exit || cur.stdout != ref.stdout {
						t.Fatalf("2×2 矩阵差分不一致：[%s/%s](exit=%d) != [%s/%s](exit=%d)\nref stdout: %q\ncur stdout: %q",
							ref.mode, ref.backend, ref.exit, cur.mode, cur.backend, cur.exit, ref.stdout, cur.stdout)
					}
				}
			}

			// 4. Node.js 参考对照（仅在适用语义且本机存在 node 时执行；diverges 由 Tynel 规范裁决）
			if nodeBin != "" && (tc.NodeReference.Mode == "exact" || tc.NodeReference.Mode == "spelling") {
				nodeOut, ok := tryRunNode(t, nodeBin, entryPath)
				if ok {
					want := tc.ExpectedStdout
					if tc.NodeReference.Mode == "spelling" {
						want = normalizeSpelling(want)
					}
					if nodeOut != want {
						t.Fatalf("Node.js 参考输出不匹配（mode=%s）：\nnode: %q\nwant: %q",
							tc.NodeReference.Mode, nodeOut, want)
					}
				}
			}
		})
	}
}

func countTSFiles(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".ts") {
			n++
		}
	}
	return n
}

func dumpMergedNIRWithMode(t *testing.T, repoRoot, projectRoot, entry, mode string) []byte {
	t.Helper()
	tynel := filepath.Join(repoRoot, "bin", toolchain.HostBinaryRelPath("tynel"))
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, tynel, "dump", "nir", "--root", projectRoot, entry)
	cmd.Dir = repoRoot
	env := os.Environ()
	if mode == "sema" {
		env = append(env, "TYNEL_CHECKER=sema")
	} else {
		env = append(env, "TYNEL_CHECKER=")
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("[%s] 多文件 dump nir 失败: %v\nstderr=%s", mode, err, stderr.String())
	}
	return stdout.Bytes()
}

func analyzeWithMode(t *testing.T, h *host.Host, entryPath, mode string, needNIR bool) *pipeline.Result {
	t.Helper()
	if mode == "sema" {
		t.Setenv("TYNEL_CHECKER", "sema")
	} else {
		t.Setenv("TYNEL_CHECKER", "")
	}
	action := "check"
	if needNIR {
		action = "build"
	}
	res, err := h.Analyze(entryPath, action, toolchain.Exec{})
	if err != nil {
		t.Fatalf("[%s] 前端调用失败: %v", mode, err)
	}
	return res
}

func assertCompileFailure(t *testing.T, tc CaseSpec, mode string, res *pipeline.Result) {
	t.Helper()
	if got := res.ExitCode(); got != tc.ExpectedExitCode {
		t.Fatalf("[%s] 期望退出码 %d，实际 %d；diag=%+v cap=%+v",
			mode, tc.ExpectedExitCode, got, res.Diagnostics, res.Capability)
	}
	wants := strings.Split(tc.ExpectedDiagCode, "|")
	for _, want := range wants {
		want = strings.TrimSpace(want)
		if want == "" {
			continue
		}
		for _, f := range res.Capability {
			if f.Code == want || strings.Contains(f.Code, want) {
				return
			}
		}
		for _, d := range res.Diagnostics {
			codeStr := strconv.Itoa(int(d.Code))
			if codeStr == want || "TS"+codeStr == want || strings.Contains(d.Message, want) {
				return
			}
		}
	}
	t.Fatalf("[%s] 未命中预期诊断码 %q；actual diag=%+v cap=%+v",
		mode, tc.ExpectedDiagCode, res.Diagnostics, res.Capability)
}

func runNative(t *testing.T, binPath string, extraEnv []string) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("运行 %s 超时（>%s）", binPath, runTimeout)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("执行 %s 失败: %v", binPath, err)
		}
		return stdout.String(), exitErr.ExitCode()
	}
	return stdout.String(), 0
}

func tryRunNode(t *testing.T, nodeBin, entryPath string) (string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, nodeBin, "--experimental-strip-types", entryPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX") {
			t.Logf("Node strip-only 不支持该语法，跳过 Node 对照")
			return "", false
		}
		t.Fatalf("Node 运行 %s 失败: %v\n%s", entryPath, err, stderr.String())
	}
	return stdout.String(), true
}

func normalizeSpelling(out string) string {
	out = strings.ReplaceAll(out, "-Infinity", "-Inf")
	out = strings.ReplaceAll(out, "+Infinity", "+Inf")
	out = strings.ReplaceAll(out, "-Inf", "-Infinity")
	out = strings.ReplaceAll(out, "+Inf", "Infinity")
	return out
}
