package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

func TestCrossModuleRecursiveAndGenericTypesCLI(t *testing.T) {
	root := realRepoRoot(t)
	dir, err := os.MkdirTemp(filepath.Join(root, ".work"), "recursive-multi-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	writeSource(t, filepath.Join(dir, "types.ts"),
		"export interface ListNode {\n"+
			"  value: number;\n"+
			"  next?: ListNode;\n"+
			"}\n"+
			"export interface TreeNode<T> {\n"+
			"  value: T;\n"+
			"  left?: TreeNode<T>;\n"+
			"  right?: TreeNode<T>;\n"+
			"}\n"+
			"export interface Box<T> {\n"+
			"  value: T;\n"+
			"}\n"+
			"export type Maybe<T> = T | undefined;\n"+
			"export function makePair(a: number, b: number): ListNode {\n"+
			"  return { value: a, next: { value: b } };\n"+
			"}\n"+
			"export function sumTreeNum(t: TreeNode<number> | undefined): number {\n"+
			"  if (t === undefined) {\n"+
			"    return 0;\n"+
			"  }\n"+
			"  return t.value + sumTreeNum(t.left) + sumTreeNum(t.right);\n"+
			"}\n",
	)
	writeSource(t, filepath.Join(dir, "main.ts"),
		"import type { ListNode, TreeNode, Box, Maybe } from \"./types.ts\";\n"+
			"import { makePair, sumTreeNum } from \"./types.ts\";\n"+
			"function sumList(head: Maybe<ListNode>): number {\n"+
			"  let cur: Maybe<ListNode> = head;\n"+
			"  let total = 0;\n"+
			"  while (cur !== undefined) {\n"+
			"    total += cur.value;\n"+
			"    cur = cur.next;\n"+
			"  }\n"+
			"  return total;\n"+
			"}\n"+
			"const pair: ListNode = makePair(10, 32);\n"+
			"const tree: TreeNode<number> = { value: 5, left: { value: 3 }, right: { value: 7 } };\n"+
			"const box: Box<ListNode> = { value: pair };\n"+
			"console.log(sumList(box.value));\n"+
			"console.log(sumTreeNum(tree));\n",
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
		t.Fatalf("跨模块递归类型产物执行失败：%v\nstderr=%s", err, runErr.String())
	}
	const want = "42\n15\n"
	if got := runOut.String(); got != want {
		t.Fatalf("跨模块递归类型输出 %q，期望 %q", got, want)
	}
}
