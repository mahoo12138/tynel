package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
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
	if snap.Name != natives.Name || snap.Version != natives.Version || len(snap.Bindings) != len(natives.All()) {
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

func TestStdlibMathAndTextMultiFileCLI(t *testing.T) {
	root := realRepoRoot(t)
	dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "stdlib-text-multi-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	writeSource(t, filepath.Join(dir, "textutil.ts"),
		"import { trim as tTrim, sliceFrom, charCodeAt } from \"@tynel/text\";\n"+
			"import { floor } from \"@tynel/math\";\n"+
			"export function normHead(s: string): string {\n"+
			"  return sliceFrom(tTrim(s), floor(1.9));\n"+
			"}\n"+
			"export function codeAt(s: string, i: number): number {\n"+
			"  return charCodeAt(s, i);\n"+
			"}\n",
	)
	writeSource(t, filepath.Join(dir, "main.ts"),
		"import { startsWith, endsWithAt, repeat, fromCharCode } from \"@tynel/text\";\n"+
			"import { abs } from \"@tynel/math\";\n"+
			"import { normHead, codeAt } from \"./textutil.ts\";\n"+
			"const h = normHead(\"  a😀世界  \");\n"+
			"console.log(h);\n"+
			"console.log(codeAt(h, 0));\n"+
			"console.log(startsWith(h, fromCharCode(0xd83d)));\n"+
			"console.log(endsWithAt(\"abcde\", \"cd\", 4));\n"+
			"console.log(repeat(\"x\", abs(-3)));\n",
	)

	var out, errOut bytes.Buffer
	if code := run([]string{"dump", "graph", "--root", dir, "main.ts"}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("dump graph 失败（%d）：%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"@tynel/math"`) || !strings.Contains(out.String(), `"@tynel/text"`) {
		t.Fatalf("graph 应同时包含 @tynel/math 与 @tynel/text：%s", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"dump", "nir", "--root", dir, "main.ts"}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("dump nir 失败（%d）：%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"tynel.text.trim"`) || !strings.Contains(out.String(), `"tynel.math.floor"`) {
		t.Fatalf("dump nir 缺少预期的原生调用：%s", out.String())
	}

	output := filepath.Join(dir, "app")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"build", "main.ts", "--root", dir, "-o", output}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("build 失败（%d）：%s", code, errOut.String())
	}
	wantOut := "😀世界\n55357\ntrue\ntrue\nxxx\n"
	if got := runBuilt(t, output); got != wantOut {
		t.Fatalf("运行产物输出 %q，期望 %q", got, wantOut)
	}
}

func assertRuntimeExit6(t *testing.T, root, prefix, src string, args ...string) {
	t.Helper()
	dir, err := os.MkdirTemp(filepath.Join(root, ".work"), prefix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	writeSource(t, filepath.Join(dir, "main.ts"), src)

	output := filepath.Join(dir, "app")
	var out, errOut bytes.Buffer
	if code := run([]string{"build", "main.ts", "--root", dir, "-o", output}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("build 失败（%d）：%s", code, errOut.String())
	}

	var runOut, runErr bytes.Buffer
	cmd := exec.Command(output, args...)
	cmd.Stdout = &runOut
	cmd.Stderr = &runErr
	err = cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 6 {
		t.Fatalf("期望退出状态 6，实际 err=%v stderr=%s", err, runErr.String())
	}
	if !strings.Contains(runErr.String(), "tynel: 数据错误：") {
		t.Fatalf("stderr 应包含 Tynel 数据错误提示，实际：%q", runErr.String())
	}
}

func TestTextRepeatDataErrorExits6(t *testing.T) {
	root := realRepoRoot(t)
	cases := []struct {
		name string
		src  string
	}{
		{"negative count", "import { repeat } from \"@tynel/text\";\nconsole.log(repeat(\"x\", -1));\n"},
		{"infinite count", "import { repeat } from \"@tynel/text\";\nconsole.log(repeat(\"x\", 1 / 0));\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertRuntimeExit6(t, root, "text-repeat-err-", tc.src)
		})
	}
}

func TestStdlibProcessAndIOMultiFileCLI(t *testing.T) {
	root := realRepoRoot(t)
	dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "stdlib-proc-io-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	writeSource(t, filepath.Join(dir, "cli.ts"),
		"import { argCount, argAt, exit as procExit } from \"@tynel/process\";\n"+
			"import { writeStdout, writeStdoutLine, writeStderr, writeStderrLine } from \"@tynel/io\";\n"+
			"import { trim, slice } from \"@tynel/text\";\n"+
			"export function reportArgs(exitStatus: number): void {\n"+
			"  const n = argCount();\n"+
			"  writeStdout(\"n=\");\n"+
			"  console.log(n);\n"+
			"  for (let i = 0; i < n; i++) {\n"+
			"    writeStdoutLine(trim(argAt(i)));\n"+
			"  }\n"+
			"  if (n > 0) {\n"+
			"    writeStderr(\"first=\");\n"+
			"    writeStderrLine(slice(argAt(0), 0, 5));\n"+
			"    procExit(exitStatus);\n"+
			"  }\n"+
			"}\n",
	)
	writeSource(t, filepath.Join(dir, "main.ts"),
		"import { reportArgs } from \"./cli.ts\";\n"+
			"import { abs } from \"@tynel/math\";\n"+
			"reportArgs(abs(-42));\n",
	)

	// 1. dump graph / nir 均包含全部四个标准库模块与对应 Native ID
	var out, errOut bytes.Buffer
	if code := run([]string{"dump", "graph", "--root", dir, "main.ts"}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("dump graph 失败（%d）：%s", code, errOut.String())
	}
	for _, mod := range []string{"@tynel/math", "@tynel/text", "@tynel/process", "@tynel/io"} {
		if !strings.Contains(out.String(), `"`+mod+`"`) {
			t.Fatalf("graph 缺少 %s：%s", mod, out.String())
		}
	}

	// 2. tynel run -- <args...> 透传用户参数（包含形如 -flag 与中文/emoji 的参数）并保留退出码 42
	out.Reset()
	errOut.Reset()
	runCode := run([]string{"run", "--root", dir, "main.ts", "--", "  alpha ", "--flag", "-v", "中文😀"}, &out, &errOut)
	if runCode != 42 {
		t.Fatalf("tynel run 期望退出 42，实际 %d；stdout=%q stderr=%q", runCode, out.String(), errOut.String())
	}
	wantStdout := "n=4\nalpha\n--flag\n-v\n中文😀\n"
	if out.String() != wantStdout {
		t.Fatalf("tynel run stdout=%q，期望 %q", out.String(), wantStdout)
	}
	if !strings.Contains(errOut.String(), "first=  alp\n") {
		t.Fatalf("tynel run stderr 应含标准错误写入，实际 %q", errOut.String())
	}

	// 3. 构建产物的独立运行精确分离 stdout / stderr 与 0/42 退出码
	output := filepath.Join(dir, "app")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"build", "main.ts", "--root", dir, "-o", output}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("build 失败（%d）：%s", code, errOut.String())
	}

	var binOut, binErr bytes.Buffer
	cmd := exec.Command(output)
	cmd.Stdout = &binOut
	cmd.Stderr = &binErr
	if err := cmd.Run(); err != nil {
		t.Fatalf("无参执行应正常退出 0：%v；stderr=%s", err, binErr.String())
	}
	if binOut.String() != "n=0\n" || binErr.Len() != 0 {
		t.Fatalf("无参执行输出异常：stdout=%q stderr=%q", binOut.String(), binErr.String())
	}

	// 4. check 不接受 -- 透传标记，明确按用法错误退出 2
	out.Reset()
	errOut.Reset()
	if code := run([]string{"check", "--root", dir, "main.ts", "--", "x"}, &out, &errOut); code != diagnostic.ExitUsage {
		t.Fatalf("check 传入 -- 期望退出 2，实际 %d；stderr=%s", code, errOut.String())
	}
}

func TestProcessDataErrorsExit6(t *testing.T) {
	root := realRepoRoot(t)
	cases := []struct {
		name string
		src  string
		args []string
	}{
		{"argAt out of bounds empty", "import { argAt } from \"@tynel/process\";\nconsole.log(argAt(0));\n", nil},
		{"argAt negative index", "import { argAt } from \"@tynel/process\";\nconsole.log(argAt(-1));\n", []string{"ok"}},
		{"exit non-integer", "import { exit } from \"@tynel/process\";\nexit(1.5);\n", nil},
		{"exit negative", "import { exit } from \"@tynel/process\";\nexit(-1);\n", nil},
		{"exit above 255", "import { exit } from \"@tynel/process\";\nexit(256);\n", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertRuntimeExit6(t, root, "process-data-err-", tc.src, tc.args...)
		})
	}
}

func TestStdlibCollectionsMultiFileCLI(t *testing.T) {
	root := realRepoRoot(t)
	dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "stdlib-collections-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	writeSource(t, filepath.Join(dir, "bag.ts"),
		"import { type List, listNew, listPush, listLen, listToArray, arrayAppend } from \"@tynel/collections\";\n"+
			"import { trim } from \"@tynel/text\";\n"+
			"export function newBag(): List<string> {\n"+
			"  return listNew<string>();\n"+
			"}\n"+
			"export function addTag(bag: List<string>, raw: string): number {\n"+
			"  return listPush(bag, trim(raw));\n"+
			"}\n"+
			"export function snapshotWith(bag: List<string>, extra: string): string[] {\n"+
			"  return arrayAppend(listToArray(bag), extra);\n"+
			"}\n"+
			"export function bagSize(bag: List<string>): number {\n"+
			"  return listLen(bag);\n"+
			"}\n",
	)
	writeSource(t, filepath.Join(dir, "main.ts"),
		"import { type List, listGet, listPop } from \"@tynel/collections\";\n"+
			"import { writeStdoutLine } from \"@tynel/io\";\n"+
			"import { newBag, addTag, snapshotWith, bagSize } from \"./bag.ts\";\n"+
			"const b: List<string> = newBag();\n"+
			"addTag(b, \"  first \");\n"+
			"addTag(b, \"second\");\n"+
			"const snap = snapshotWith(b, \"third\");\n"+
			"writeStdoutLine(listPop(b));\n"+
			"console.log(bagSize(b));\n"+
			"console.log(listGet(b, 0));\n"+
			"console.log(snap.length);\n"+
			"console.log(snap[2]);\n",
	)

	var out, errOut bytes.Buffer
	if code := run([]string{"dump", "graph", "--root", dir, "main.ts"}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("dump graph 失败（%d）：%s", code, errOut.String())
	}
	for _, mod := range []string{"@tynel/collections", "@tynel/text", "@tynel/io"} {
		if !strings.Contains(out.String(), `"`+mod+`"`) {
			t.Fatalf("graph 缺少 %s：%s", mod, out.String())
		}
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"dump", "nir", "--root", dir, "main.ts"}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("dump nir 失败（%d）：%s", code, errOut.String())
	}
	for _, needle := range []string{`"tynel.collections.list_new"`, `"tynel.collections.list_push"`, `"typeArgs"`} {
		if !strings.Contains(out.String(), needle) {
			t.Fatalf("dump nir 缺少 %s：%s", needle, out.String())
		}
	}

	output := filepath.Join(dir, "app")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"build", "main.ts", "--root", dir, "-o", output}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("build 失败（%d）：%s", code, errOut.String())
	}
	wantOut := "second\n1\nfirst\n3\nthird\n"
	if got := runBuilt(t, output); got != wantOut {
		t.Fatalf("运行产物输出 %q，期望 %q", got, wantOut)
	}

	t.Run("value import of type-only List fails with module.type-import", func(t *testing.T) {
		badDir, err := os.MkdirTemp(filepath.Join(root, ".work"), "stdlib-typeonly-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(badDir) })
		writeSource(t, filepath.Join(badDir, "dep.ts"), "export const ok = 1;\n")
		writeSource(t, filepath.Join(badDir, "main.ts"),
			"import { List, listNew } from \"@tynel/collections\";\n"+
				"import { ok } from \"./dep.ts\";\n"+
				"const xs: List<number> = listNew();\n"+
				"console.log(ok);\n",
		)
		var bOut, bErr bytes.Buffer
		code := run([]string{"--diagnostics=json", "check", "--root", badDir, "main.ts"}, &bOut, &bErr)
		if code != diagnostic.ExitSource {
			t.Fatalf("退出 %d，期望 1；stderr=%s", code, bErr.String())
		}
		env := decodeEnvelope(t, bErr.Bytes())
		if len(env.Diagnostics) == 0 || env.Diagnostics[0].Code != "module.type-import" {
			t.Fatalf("诊断应为 module.type-import：%+v", env.Diagnostics)
		}
	})
}

func TestCollectionsDataErrorsExit6(t *testing.T) {
	root := realRepoRoot(t)
	cases := []struct {
		name string
		src  string
	}{
		{"listGet negative index", "import { listFromArray, listGet } from \"@tynel/collections\";\nconsole.log(listGet(listFromArray([1, 2]), -1));\n"},
		{"listGet out of bounds", "import { listFromArray, listGet } from \"@tynel/collections\";\nconsole.log(listGet(listFromArray([1, 2]), 2));\n"},
		{"listGet float index", "import { listFromArray, listGet } from \"@tynel/collections\";\nconsole.log(listGet(listFromArray([1, 2]), 0.5));\n"},
		{"listGet NaN index", "import { listFromArray, listGet } from \"@tynel/collections\";\nconsole.log(listGet(listFromArray([1, 2]), 0 / 0));\n"},
		{"listSet out of bounds", "import { listFromArray, listSet } from \"@tynel/collections\";\nconst xs = listFromArray([1, 2]);\nlistSet(xs, 2, 9);\n"},
		{"listSet float index", "import { listFromArray, listSet } from \"@tynel/collections\";\nconst xs = listFromArray([1, 2]);\nlistSet(xs, 1.2, 9);\n"},
		{"listPop empty list", "import { listNew, listPop } from \"@tynel/collections\";\nconsole.log(listPop(listNew<number>()));\n"},
		{"listWithCapacity negative", "import { listWithCapacity, listLen } from \"@tynel/collections\";\nconsole.log(listLen(listWithCapacity<number>(-1)));\n"},
		{"listWithCapacity float", "import { listWithCapacity, listLen } from \"@tynel/collections\";\nconsole.log(listLen(listWithCapacity<number>(2.5)));\n"},
		{"listWithCapacity oversized", "import { listWithCapacity, listLen } from \"@tynel/collections\";\nconsole.log(listLen(listWithCapacity<number>(67108865)));\n"},
		{"arrayFilled negative", "import { arrayFilled } from \"@tynel/collections\";\nconsole.log(arrayFilled(-1, 0).length);\n"},
		{"arrayFilled float", "import { arrayFilled } from \"@tynel/collections\";\nconsole.log(arrayFilled(1.5, 0).length);\n"},
		{"arrayFilled oversized", "import { arrayFilled } from \"@tynel/collections\";\nconsole.log(arrayFilled(67108865, 0).length);\n"},
		{"arrayRange non-integer", "import { arrayRange } from \"@tynel/collections\";\nconsole.log(arrayRange(0.5, 3).length);\n"},
		{"arrayRange NaN", "import { arrayRange } from \"@tynel/collections\";\nconsole.log(arrayRange(0, 0 / 0).length);\n"},
		{"arrayRange oversized", "import { arrayRange } from \"@tynel/collections\";\nconsole.log(arrayRange(0, 67108865).length);\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertRuntimeExit6(t, root, "collections-data-err-", tc.src)
		})
	}
}
