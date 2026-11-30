package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

func TestCrossModuleConstInFunctionsCLI(t *testing.T) {
	root := realRepoRoot(t)
	dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "module-const-multi-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	writeSource(t, filepath.Join(dir, "config.ts"),
		"export type Box = { count: number; tag: string };\n"+
			"function makeBox(): Box {\n"+
			"  console.log(\"init-dep\");\n"+
			"  return { count: 10, tag: \"shared\" };\n"+
			"}\n"+
			"const SECRET = 7;\n"+
			"export const BOX: Box = makeBox();\n"+
			"export const RATE = 3;\n"+
			"export function getSecretPlusRate(): number {\n"+
			"  return SECRET + RATE;\n"+
			"}\n"+
			"export function bumpBox(n: number): number {\n"+
			"  BOX.count += n;\n"+
			"  return BOX.count;\n"+
			"}\n",
	)
	writeSource(t, filepath.Join(dir, "main.ts"),
		"import { BOX, RATE, getSecretPlusRate, bumpBox } from \"./config.ts\";\n"+
			"function readRemote(x: number): number {\n"+
			"  return x * RATE + BOX.count;\n"+
			"}\n"+
			"const arrowRead = (n: number): number => n + RATE + BOX.count;\n"+
			"console.log(getSecretPlusRate());\n"+
			"console.log(readRemote(2));\n"+
			"console.log(bumpBox(5));\n"+
			"console.log(BOX.count);\n"+
			"console.log(arrowRead(1));\n",
	)

	var out, errOut bytes.Buffer
	if code := run([]string{"dump", "nir", "--root", dir, "main.ts"}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("dump nir 失败（%d）：%s", code, errOut.String())
	}
	nirJSON := out.String()
	for _, needle := range []string{`"globals"`, `"setGlobal"`, `"global"`} {
		if !strings.Contains(nirJSON, needle) {
			t.Fatalf("dump nir 缺少 %s：%s", needle, nirJSON)
		}
	}

	output := filepath.Join(dir, "app")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"build", "main.ts", "--root", dir, "-o", output}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("build 失败（%d）：%s", code, errOut.String())
	}

	var runOut, runErr bytes.Buffer
	cmd := exec.Command(output)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	cmd.Stdout = &runOut
	cmd.Stderr = &runErr
	if err := cmd.Run(); err != nil {
		t.Fatalf("跨模块常量产物执行失败：%v\nstderr=%s", err, runErr.String())
	}
	const want = "init-dep\n10\n16\n15\n15\n19\n"
	if got := runOut.String(); got != want {
		t.Fatalf("跨模块常量输出 %q，期望 %q", got, want)
	}
}

func TestCrossModuleConstNegativeCLI(t *testing.T) {
	root := realRepoRoot(t)

	t.Run("reassign imported const in function fails as source error", func(t *testing.T) {
		dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "module-const-assign-imp-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		writeSource(t, filepath.Join(dir, "cfg.ts"), "export const LIMIT = 10;\n")
		writeSource(t, filepath.Join(dir, "main.ts"),
			"import { LIMIT } from \"./cfg.ts\";\n"+
				"function bad(): void {\n"+
				"  LIMIT = 20;\n"+
				"}\n"+
				"bad();\n"+
				"console.log(LIMIT);\n",
		)
		var out, errOut bytes.Buffer
		code := run([]string{"check", "--root", dir, "main.ts"}, &out, &errOut)
		if code != diagnostic.ExitSource {
			t.Fatalf("重赋值导入 const 应退出 1，实际 %d；stderr=%s", code, errOut.String())
		}
	})

	t.Run("module-level let in dep still fails with cap.module-let", func(t *testing.T) {
		dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "module-let-dep-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		writeSource(t, filepath.Join(dir, "dep.ts"), "export let x = 1;\n")
		writeSource(t, filepath.Join(dir, "main.ts"), "import { x } from \"./dep.ts\";\nconsole.log(x);\n")
		var out, errOut bytes.Buffer
		code := run([]string{"--diagnostics=json", "check", "--root", dir, "main.ts"}, &out, &errOut)
		if code != diagnostic.ExitCapability {
			t.Fatalf("依赖模块中的顶层 let 应退出 3，实际 %d；stderr=%s", code, errOut.String())
		}
		env := decodeEnvelope(t, errOut.Bytes())
		if len(env.Diagnostics) == 0 || env.Diagnostics[0].Code != "cap.module-let" {
			t.Fatalf("期望 cap.module-let，实际 %+v", env.Diagnostics)
		}
	})

	t.Run("TDZ in dep module fails with cap.const-tdz", func(t *testing.T) {
		dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "module-const-tdz-dep-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		writeSource(t, filepath.Join(dir, "dep.ts"),
			"function readLate(): number { return LATE; }\n"+
				"export const EARLY = readLate();\n"+
				"const LATE = 9;\n",
		)
		writeSource(t, filepath.Join(dir, "main.ts"), "import { EARLY } from \"./dep.ts\";\nconsole.log(EARLY);\n")
		var out, errOut bytes.Buffer
		code := run([]string{"--diagnostics=json", "check", "--root", dir, "main.ts"}, &out, &errOut)
		if code != diagnostic.ExitCapability {
			t.Fatalf("依赖模块中的 TDZ 应退出 3，实际 %d；stderr=%s", code, errOut.String())
		}
		env := decodeEnvelope(t, errOut.Bytes())
		if len(env.Diagnostics) == 0 || env.Diagnostics[0].Code != "cap.const-tdz" {
			t.Fatalf("期望 cap.const-tdz，实际 %+v", env.Diagnostics)
		}
	})
}
