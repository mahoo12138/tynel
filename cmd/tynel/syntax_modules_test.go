package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

func TestReexportAndNamespaceImportsCLI(t *testing.T) {
	root := realRepoRoot(t)
	dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "s6b6-modules-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	writeSource(t, filepath.Join(dir, "types.ts"),
		"export interface Token {\n"+
			"  kind: string;\n"+
			"  line: number;\n"+
			"}\n",
	)
	writeSource(t, filepath.Join(dir, "leaf.ts"),
		"import type { Token } from \"./types.ts\";\n"+
			"export const BASE = 10;\n"+
			"function formatTok(t: Token, prefix: string = \"tok\"): string {\n"+
			"  return `${prefix}:${t.kind}@${t.line}`;\n"+
			"}\n"+
			"export { formatTok as fmt };\n",
	)
	writeSource(t, filepath.Join(dir, "barrel.ts"),
		"export type { Token } from \"./types.ts\";\n"+
			"export { BASE as OFFSET, fmt as renderToken } from \"./leaf.ts\";\n"+
			"export { abs } from \"@tynel/math\";\n",
	)
	writeSource(t, filepath.Join(dir, "main.ts"),
		"import type { Token } from \"./barrel.ts\";\n"+
			"import { OFFSET, renderToken, abs } from \"./barrel.ts\";\n"+
			"import * as mod from \"./barrel.ts\";\n"+
			"import * as leaf from \"./leaf.ts\";\n"+
			"const t: Token = { kind: \"ident\", line: 4 };\n"+
			"console.log(OFFSET);\n"+
			"console.log(renderToken(t));\n"+
			"console.log(mod.renderToken(t, \"ns\"));\n"+
			"console.log(mod.OFFSET + leaf.BASE);\n"+
			"console.log(abs(-5) + mod.abs(-3));\n",
	)

	output := filepath.Join(dir, "app")
	var out, errOut bytes.Buffer
	if code := run([]string{"build", "main.ts", "--root", dir, "-o", output}, &out, &errOut); code != diagnostic.ExitOK {
		t.Fatalf("build 失败（%d）：%s", code, errOut.String())
	}

	var runOut, runErr bytes.Buffer
	cmd := exec.Command(output)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	cmd.Stdout = &runOut
	cmd.Stderr = &runErr
	if err := cmd.Run(); err != nil {
		t.Fatalf("跨模块再导出与命名空间产物执行失败：%v\nstderr=%s", err, runErr.String())
	}
	const want = "10\ntok:ident@4\nns:ident@4\n20\n8\n"
	if got := runOut.String(); got != want {
		t.Fatalf("跨模块输出 %q，期望 %q", got, want)
	}
}

func TestReexportCycleRejectedCLI(t *testing.T) {
	root := realRepoRoot(t)
	dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "s6b6-reexport-cycle-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	writeSource(t, filepath.Join(dir, "a.ts"), "export { x } from \"./b.ts\";\n")
	writeSource(t, filepath.Join(dir, "b.ts"), "export { x } from \"./a.ts\";\n")
	writeSource(t, filepath.Join(dir, "main.ts"), "import { x } from \"./a.ts\";\nconsole.log(x);\n")

	var out, errOut bytes.Buffer
	code := run([]string{"check", "--root", dir, "main.ts"}, &out, &errOut)
	if code == diagnostic.ExitOK {
		t.Fatalf("循环再导出不应通过 check；stdout=%s", out.String())
	}
}
