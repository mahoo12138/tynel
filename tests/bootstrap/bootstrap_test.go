// Package bootstraptest 是 Stage 6B（S6B.13）的纯 Tynel 自举试金石差分测试套件。
//
// 它使用真实 ./bin/tynel 将两组纯 Tynel 编写的编译器核心子系统（NIR Schema 4
// 校验与符号分析器、迷你 TS 词法/递归下降分析与美化打印器）编译为原生二进制，
// 再对仓库真实夹具执行 Go 参考实现 vs 纯 Tynel 原生产物的逐项差分与激进 GC 压测。
package bootstraptest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/toolchain"
	rtjson "github.com/Mahoo12138/tynel/runtime/json"
	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

const cmdTimeout = 180 * time.Second

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("定位仓库根失败：%v", err)
	}
	return root
}

func ensureTynelBin(t *testing.T, root string) string {
	t.Helper()
	bin := filepath.Join(root, "bin", toolchain.HostBinaryRelPath("tynel"))
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("缺少 %s，请先执行 go build -o ./bin/tynel ./cmd/tynel：%v", bin, err)
	}
	return bin
}

func buildNativeTouchstone(t *testing.T, root, bin, srcRel, outName string) string {
	t.Helper()
	outPath := filepath.Join(t.TempDir(), toolchain.HostBinaryRelPath(outName))
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "build", srcRel, "-o", outPath)
	cmd.Dir = root
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("原生编译纯 Tynel 试金石 %s 失败：%v\nstdout=%s\nstderr=%s",
			srcRel, err, stdout.String(), stderr.String())
	}
	return outPath
}

type nirCheckerReport struct {
	OK              bool     `json:"ok"`
	SchemaVersion   int      `json:"schemaVersion"`
	Entry           string   `json:"entry"`
	TypeCount       int      `json:"typeCount"`
	GlobalCount     int      `json:"globalCount"`
	FuncCount       int      `json:"funcCount"`
	StmtCount       int      `json:"stmtCount"`
	CanonicalSha256 string   `json:"canonicalSha256"`
	Errors          []string `json:"errors"`
}

func canonicalJSONSHA256(t *testing.T, raw string) string {
	t.Helper()
	ok, val, errStr, _, _, _ := rtjson.Parse(tynelrt.StringFromUTF8(raw))
	if !ok {
		t.Fatalf("Go rtjson.Parse 失败：%s", errStr.ToUTF8())
	}
	sok, out, serr, _, _, _ := rtjson.Stringify(val)
	if !sok {
		t.Fatalf("Go rtjson.Stringify 失败：%s", serr.ToUTF8())
	}
	sum := sha256.Sum256([]byte(out.ToUTF8()))
	return hex.EncodeToString(sum[:])
}

// TestBootstrapNIRCheckerDifferential 验证纯 Tynel 编写的原生 NIR Schema 4
// 校验器在仓库真实 NIR 夹具与畸形 NIR 样本上与 Go 参考实现逐项一致。
func TestBootstrapNIRCheckerDifferential(t *testing.T) {
	root := repoRoot(t)
	bin := ensureTynelBin(t, root)
	checkerBin := buildNativeTouchstone(t, root, bin, "tests/bootstrap/nir_checker/main.ts", "nir-checker")

	fixtures := []string{
		"tests/source/testdata/add.ts",
		"tests/source/testdata/discriminated-ast-32.ts",
		"tests/source/testdata/closures-and-void-fn.ts",
		"tests/source/testdata/json.ts",
		"tests/source/testdata/io-process.ts",
	}

	tmpDir := t.TempDir()
	for _, rel := range fixtures {
		t.Run("valid/"+filepath.Base(rel), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
			defer cancel()
			dumpCmd := exec.CommandContext(ctx, bin, "dump", "nir", rel)
			dumpCmd.Dir = root
			nirBytes, err := dumpCmd.Output()
			if err != nil {
				t.Fatalf("dump nir %s 失败：%v", rel, err)
			}

			goMod, err := nir.DecodeBytes(nirBytes, nir.DefaultLimits())
			if err != nil {
				t.Fatalf("Go nir.DecodeBytes 失败：%v", err)
			}
			if err := nir.Verify(goMod); err != nil {
				t.Fatalf("Go nir.Verify 失败：%v", err)
			}

			nirFile := filepath.Join(tmpDir, filepath.Base(rel)+".nir.json")
			if err := os.WriteFile(nirFile, nirBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			runCmd := exec.CommandContext(ctx, checkerBin, nirFile)
			runCmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
			var stdout, stderr bytes.Buffer
			runCmd.Stdout = &stdout
			runCmd.Stderr = &stderr
			if err := runCmd.Run(); err != nil {
				t.Fatalf("纯 Tynel NIR 校验器执行失败：%v\nstderr=%s", err, stderr.String())
			}

			var rep nirCheckerReport
			if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
				t.Fatalf("解析纯 Tynel 输出 JSON 失败：%v\nraw=%s", err, stdout.String())
			}
			if !rep.OK || len(rep.Errors) != 0 {
				t.Fatalf("纯 Tynel 校验器应判定合法，实际：%+v", rep)
			}
			if rep.SchemaVersion != goMod.SchemaVersion {
				t.Errorf("schemaVersion 不一致：tynel=%d go=%d", rep.SchemaVersion, goMod.SchemaVersion)
			}
			if rep.Entry != goMod.Entry {
				t.Errorf("entry 不一致：tynel=%q go=%q", rep.Entry, goMod.Entry)
			}
			if rep.TypeCount != len(goMod.Types) {
				t.Errorf("typeCount 不一致：tynel=%d go=%d", rep.TypeCount, len(goMod.Types))
			}
			if rep.GlobalCount != len(goMod.Globals) {
				t.Errorf("globalCount 不一致：tynel=%d go=%d", rep.GlobalCount, len(goMod.Globals))
			}
			if rep.FuncCount != len(goMod.Functions) {
				t.Errorf("funcCount 不一致：tynel=%d go=%d", rep.FuncCount, len(goMod.Functions))
			}
			if rep.StmtCount <= 0 {
				t.Errorf("stmtCount 应大于 0，实际 %d", rep.StmtCount)
			}
			wantSHA := canonicalJSONSHA256(t, string(nirBytes))
			if rep.CanonicalSha256 != wantSHA {
				t.Errorf("canonicalSha256 不一致：tynel=%s go=%s", rep.CanonicalSha256, wantSHA)
			}
		})
	}

	badCases := []struct {
		name string
		raw  string
	}{
		{"bad-schema", `{"schemaVersion":99,"entry":"main","functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`},
		{"missing-entry", `{"schemaVersion":4,"entry":"nope","functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`},
		{"duplicate-func", `{"schemaVersion":4,"entry":"main","functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]},{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`},
		{"dangling-type-ref", `{"schemaVersion":4,"entry":"main","types":[{"id":10,"kind":"array","element":999}],"functions":[{"name":"main","params":[],"result":3,"body":[{"op":"return"}]}]}`},
	}
	for _, tc := range badCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			goMod, goDecErr := nir.DecodeBytes([]byte(tc.raw), nir.DefaultLimits())
			goValid := goDecErr == nil && nir.Verify(goMod) == nil
			if goValid {
				t.Fatalf("测试夹具 %s 本身被 Go 判定合法，请修正夹具", tc.name)
			}

			ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
			defer cancel()
			runCmd := exec.CommandContext(ctx, checkerBin)
			runCmd.Stdin = strings.NewReader(tc.raw)
			runCmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
			out, err := runCmd.Output()
			if err != nil {
				t.Fatalf("纯 Tynel 校验器异常退出：%v", err)
			}
			var rep nirCheckerReport
			if err := json.Unmarshal(out, &rep); err != nil {
				t.Fatalf("解析输出失败：%v\nraw=%s", err, string(out))
			}
			if rep.OK || len(rep.Errors) == 0 {
				t.Fatalf("畸形样本 %s 应被纯 Tynel 校验器拒绝，实际：%+v", tc.name, rep)
			}
		})
	}
}

type miniTSReport struct {
	OK           bool   `json:"ok"`
	Idempotent   bool   `json:"idempotent"`
	TokenCount   int    `json:"tokenCount"`
	StmtCount    int    `json:"stmtCount"`
	AstSha256    string `json:"astSha256"`
	PrettySha256 string `json:"prettySha256"`
	Error        string `json:"error"`
}

// TestBootstrapMiniTSParserAndPrettyPrinter 验证纯 Tynel 编写的迷你 TS 词法/
// 递归下降分析与美化打印器在正向（幂等往返）与负向（语法报错）用例上均稳定工作。
func TestBootstrapMiniTSParserAndPrettyPrinter(t *testing.T) {
	root := repoRoot(t)
	bin := ensureTynelBin(t, root)
	miniBin := buildNativeTouchstone(t, root, bin, "tests/bootstrap/mini_ts/main.ts", "mini-ts")

	sample := `// 迷你 TS 样本
function fib(n) {
  if (n < 2) {
    return n;
  } else {
    return fib(n - 1) + fib(n - 2);
  }
}
const base = 1 + 2 * 3 - -4;
let i = 0;
while (i < 3) {
  i = i + 1;
}
const msg = "tynel";
const flag = !(base === 0);
fib(6);
`
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, miniBin)
	cmd.Stdin = strings.NewReader(sample)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("mini-ts 正向执行失败：%v", err)
	}
	var rep miniTSReport
	if err := json.Unmarshal(out, &rep); err != nil {
		t.Fatalf("解析 mini-ts 输出失败：%v\nraw=%s", err, string(out))
	}
	if !rep.OK || !rep.Idempotent || rep.StmtCount != 7 || len(rep.AstSha256) != 64 || len(rep.PrettySha256) != 64 || rep.Error != "" {
		t.Fatalf("mini-ts 正向报告异常：%+v", rep)
	}

	for _, bad := range []string{`const s = "unterminated`, `function f(x) { return 1 + ; }`} {
		badCmd := exec.CommandContext(ctx, miniBin)
		badCmd.Stdin = strings.NewReader(bad)
		badOut, err := badCmd.Output()
		if err != nil {
			t.Fatalf("mini-ts 负向异常退出：%v", err)
		}
		var badRep miniTSReport
		if err := json.Unmarshal(badOut, &badRep); err != nil {
			t.Fatalf("解析 mini-ts 负向输出失败：%v", err)
		}
		if badRep.OK || badRep.Error == "" {
			t.Fatalf("mini-ts 应拒绝非法源码 %q，实际：%+v", bad, badRep)
		}
	}
}
