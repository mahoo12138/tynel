package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS187ForInAndDecorators(t *testing.T) {
	root := repoRoot(t)
	tynel := filepath.Join(root, "bin", "tynel")
	testdataDir := filepath.Join(root, "tests", "source", "testdata")

	t.Run("for-in-gofork-and-sema", func(t *testing.T) {
		chk := exec.Command(tynel, "check", "--root", testdataDir, "s187_for_in.ts")
		chk.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(out))
		}
		run := exec.Command(tynel, "run", "--root", testdataDir, "s187_for_in.ts")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run 失败：%v\n%s", err, string(out))
		}
		want := strings.Join([]string{
			"obj:x,y,z",
			"opt-omit:host,tls",
			"opt-set:host,port,tls",
			"inter:name,age",
			"class:id,role:hidden-base:99",
			"once:a:1",
			"labeled:p-r;p-s",
			"cap:mutated-first",
			"cap:second",
			"empty:0",
			"dummy:ok",
		}, "\n") + "\n"
		if string(out) != want {
			t.Fatalf("输出不匹配:\ngot:\n%s\nwant:\n%s", string(out), want)
		}
	})

	t.Run("negative-for-in-and-decorators", func(t *testing.T) {
		proj := t.TempDir()
		cases := []struct {
			file     string
			src      string
			wantExit int
			wantCode string
		}{
			{
				file:     "for_in_array.ts",
				src:      "function f(xs: number[]): void { for (const k in xs) { console.log(k); } }\nf([1, 2]);\n",
				wantExit: 3,
				wantCode: "cap.unsupported-syntax",
			},
			{
				file:     "for_in_module.ts",
				src:      "const o = { a: 1 };\nfor (const k in o) { console.log(k); }\n",
				wantExit: 3,
				wantCode: "cap.unsupported-syntax",
			},
			{
				file:     "dec_class.ts",
				src:      "function seal(target: unknown, ctx: unknown): void {}\n@seal\nclass Box { x = 1; }\nconsole.log(new Box().x);\n",
				wantExit: 3,
				wantCode: "cap.unsupported-syntax",
			},
			{
				file:     "dec_method.ts",
				src:      "function log(target: unknown, ctx: unknown): void {}\nclass Box {\n  @log\n  ping(): number { return 1; }\n}\nconsole.log(new Box().ping());\n",
				wantExit: 3,
				wantCode: "cap.unsupported-syntax",
			},
			{
				file:     "dec_field.ts",
				src:      "function tag(target: unknown, ctx: unknown): void {}\nclass Box {\n  @tag\n  x: number = 1;\n}\nconsole.log(new Box().x);\n",
				wantExit: 3,
				wantCode: "cap.unsupported-syntax",
			},
			{
				file:     "dec_accessor.ts",
				src:      "function tag(target: unknown, ctx: unknown): void {}\nclass Box {\n  @tag\n  get v(): number { return 1; }\n}\nconsole.log(new Box().v);\n",
				wantExit: 3,
				wantCode: "cap.unsupported-syntax",
			},
		}
		for _, tc := range cases {
			t.Run(tc.file, func(t *testing.T) {
				if err := os.WriteFile(filepath.Join(proj, tc.file), []byte(tc.src), 0o600); err != nil {
					t.Fatalf("写入源码失败：%v", err)
				}
				cmd := exec.Command(tynel, "check", "--root", proj, tc.file)
				out, err := cmd.CombinedOutput()
				if err == nil {
					t.Fatalf("期望拒绝，实际通过：%s", string(out))
				}
				exitErr, ok := err.(*exec.ExitError)
				if !ok || exitErr.ExitCode() != tc.wantExit {
					t.Fatalf("期望退出码 %d，实际 %v，输出：%s", tc.wantExit, err, string(out))
				}
				if !strings.Contains(string(out), tc.wantCode) {
					t.Fatalf("期望诊断码 %s，实际：%s", tc.wantCode, string(out))
				}
			})
		}
	})
}
