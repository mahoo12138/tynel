package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

func TestDumpNativesCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"dump", "natives"}, &stdout, &stderr)
	if code != diagnostic.ExitOK {
		t.Fatalf("dump natives 退出 %d，期望 0；stderr=%s", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("dump natives 不应输出 stderr：%q", stderr.String())
	}
	var snap natives.Snapshot
	if err := json.Unmarshal(stdout.Bytes(), &snap); err != nil {
		t.Fatalf("dump natives 输出不是合法 JSON：%v\n%s", err, stdout.String())
	}
	if snap.Name != natives.Name || snap.Version != natives.Version || len(snap.Bindings) != 22 {
		t.Fatalf("Native ABI 快照内容不符：%+v", snap)
	}
}

func TestStdlibMathMultiFileCLI(t *testing.T) {
	root := realRepoRoot(t)
	dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "stdlib-multi-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	writeSource(t, filepath.Join(dir, "lib.ts"),
		"import { PI as HALF_TURN, hypot, round } from \"@tynel/math\";\n"+
			"export const RAD_TO_DEG: number = 180 / HALF_TURN;\n"+
			"export function legLen(a: number, b: number): number {\n"+
			"  return hypot(a, b);\n"+
			"}\n"+
			"export function ecmaRound(x: number): number {\n"+
			"  return round(x);\n"+
			"}\n",
	)
	writeSource(t, filepath.Join(dir, "main.ts"),
		"import { E, sin as mSin, cos, min, max, pow } from \"@tynel/math\";\n"+
			"import { RAD_TO_DEG, legLen, ecmaRound } from \"./lib.ts\";\n"+
			"function abs(x: number): number {\n"+
			"  return x + 100;\n"+
			"}\n"+
			"console.log(legLen(3, 4));\n"+
			"console.log(ecmaRound(-2.5));\n"+
			"console.log(mSin(0));\n"+
			"console.log(cos(0));\n"+
			"console.log(min(0, -0));\n"+
			"console.log(max(0, -0));\n"+
			"console.log(pow(2, 5));\n"+
			"console.log(abs(7));\n"+
			"console.log(E > 2 && RAD_TO_DEG > 57);\n",
	)

	// 1. dump graph 记录标准库身份
	var out, errOut bytes.Buffer
	if code := run([]string{"dump", "graph", "--root", dir, "main.ts"}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("dump graph 失败（%d）：%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"@tynel/math"`) {
		t.Fatalf("graph 应包含 @tynel/math：%s", out.String())
	}

	// 2. dump modules / init / nir 通过且含 native op
	for _, what := range []string{"modules", "init", "nir"} {
		out.Reset()
		errOut.Reset()
		if code := run([]string{"dump", what, "--root", dir, "main.ts"}, &out, &errOut); code != diagnostic.ExitOK {
			t.Fatalf("dump %s 失败（%d）：%s", what, code, errOut.String())
		}
		if what == "nir" && (!strings.Contains(out.String(), `"op": "native"`) || !strings.Contains(out.String(), `"tynel.math.hypot"`)) {
			t.Fatalf("dump nir 应包含 tynel.math.hypot 原生调用：%s", out.String())
		}
	}

	// 3. build 记录 NativeABI 与 StdlibSHA256，产出二进制结果准确
	output := filepath.Join(dir, "app")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"build", "main.ts", "--root", dir, "-o", output}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("build 失败（%d）：%s", code, errOut.String())
	}
	wantOut := "5\n-2\n0\n1\n-0\n0\n32\n107\ntrue\n"
	if got := runBuilt(t, output); got != wantOut {
		t.Fatalf("运行产物输出 %q，期望 %q", got, wantOut)
	}

	recBytes, err := os.ReadFile(output + ".build.json")
	if err != nil {
		t.Fatalf("读取 build.json 失败：%v", err)
	}
	var rec struct {
		NativeABI string `json:"nativeABI"`
		Identity  struct {
			Toolchain struct {
				StdlibSHA256 string `json:"stdlibSha256"`
			} `json:"toolchain"`
		} `json:"identity"`
	}
	if err := json.Unmarshal(recBytes, &rec); err != nil {
		t.Fatalf("解析 build.json 失败：%v\n%s", err, recBytes)
	}
	if rec.NativeABI != natives.VersionString() {
		t.Fatalf("build.json nativeABI=%q，期望 %q", rec.NativeABI, natives.VersionString())
	}
	if rec.Identity.Toolchain.StdlibSHA256 != stdlib.Digest() {
		t.Fatalf("build.json stdlibSha256=%q，期望 %q", rec.Identity.Toolchain.StdlibSHA256, stdlib.Digest())
	}
}

func TestStdlibNegativeMultiFileCLI(t *testing.T) {
	root := realRepoRoot(t)

	t.Run("unknown stdlib in dep fails with stdlib.unknown-module", func(t *testing.T) {
		dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "stdlib-bad-mod-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		writeSource(t, filepath.Join(dir, "lib.ts"), "import { abs } from \"@tynel/nope\";\nexport const v = 1;\n")
		writeSource(t, filepath.Join(dir, "main.ts"), "import { v } from \"./lib.ts\";\nconsole.log(v);\n")

		var out, errOut bytes.Buffer
		code := run([]string{"--diagnostics=json", "check", "--root", dir, "main.ts"}, &out, &errOut)
		if code != diagnostic.ExitSource {
			t.Fatalf("退出 %d，期望 1；stderr=%s", code, errOut.String())
		}
		env := decodeEnvelope(t, errOut.Bytes())
		if len(env.Diagnostics) == 0 || env.Diagnostics[0].Code != "stdlib.unknown-module" {
			t.Fatalf("诊断应为 stdlib.unknown-module：%+v", env.Diagnostics)
		}
	})

	t.Run("non-stdlib bare specifier keeps project.bare-module", func(t *testing.T) {
		dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "stdlib-bare-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		writeSource(t, filepath.Join(dir, "main.ts"), "import { x } from \"lodash\";\nconsole.log(x);\n")

		var out, errOut bytes.Buffer
		code := run([]string{"--diagnostics=json", "check", "--root", dir, "main.ts"}, &out, &errOut)
		if code != diagnostic.ExitSource {
			t.Fatalf("退出 %d，期望 1；stderr=%s", code, errOut.String())
		}
		env := decodeEnvelope(t, errOut.Bytes())
		if len(env.Diagnostics) == 0 || env.Diagnostics[0].Code != "project.bare-module" {
			t.Fatalf("普通裸模块应仍报 project.bare-module：%+v", env.Diagnostics)
		}
	})

	t.Run("native function as value fails with cap.unsupported-syntax", func(t *testing.T) {
		dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "stdlib-fnval-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		writeSource(t, filepath.Join(dir, "main.ts"), "import { sin } from \"@tynel/math\";\nconst f = sin;\nconsole.log(f(0));\n")

		var out, errOut bytes.Buffer
		code := run([]string{"--diagnostics=json", "check", "--root", dir, "main.ts"}, &out, &errOut)
		if code != diagnostic.ExitCapability {
			t.Fatalf("退出 %d，期望 3；stderr=%s", code, errOut.String())
		}
		env := decodeEnvelope(t, errOut.Bytes())
		if len(env.Diagnostics) == 0 || env.Diagnostics[0].Code != "cap.unsupported-syntax" {
			t.Fatalf("期望 cap.unsupported-syntax：%+v", env.Diagnostics)
		}
	})
}
