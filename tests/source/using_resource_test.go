package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS186ExplicitResourceManagement(t *testing.T) {
	root := repoRoot(t)
	tynel := filepath.Join(root, "bin", "tynel")
	testdataDir := filepath.Join(root, "tests", "source", "testdata")

	t.Run("sync-using-lifo", func(t *testing.T) {
		chk := exec.Command(tynel, "check", "--root", testdataDir, "s186_sync_using.ts")
		chk.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(out))
		}
		run := exec.Command(tynel, "run", "--root", testdataDir, "s186_sync_using.ts")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run 失败：%v\n%s", err, string(out))
		}
		want := strings.Join([]string{
			"open:A", "open:B", "body:AB", "close:B", "close:A",
			"open:X", "open:Y", "multi:XY", "close:Y", "close:X",
			"open:RET", "close:RET", "val:RET",
			"open:U1", "open:U2", "err:U1U2", "close:U2", "close:U1", "caught:fail",
			"open:L0", "close:L0", "open:L1", "close:L1",
			"open:P", "open:YES", "ok:P:YES", "close:YES", "sub-close:P",
		}, "\n") + "\n"
		if string(out) != want {
			t.Fatalf("输出不匹配:\ngot:\n%s\nwant:\n%s", string(out), want)
		}
	})

	t.Run("await-using-async-dispose", func(t *testing.T) {
		chk := exec.Command(tynel, "check", "--root", testdataDir, "s186_await_using.ts")
		chk.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(out))
		}
		run := exec.Command(tynel, "run", "--root", testdataDir, "s186_await_using.ts")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run 失败：%v\n%s", err, string(out))
		}
		want := strings.Join([]string{
			"sopen:S1", "aopen:A1", "sopen:FB1", "mixed:S1+A1+FB1",
			"sclose:FB1", "aclose:A1", "sclose:S1", "done:S1+A1+FB1",
			"aopen:E1", "before-throw:E1", "aclose:E1", "acaught:RangeError:async-fail",
		}, "\n") + "\n"
		if string(out) != want {
			t.Fatalf("输出不匹配:\ngot:\n%s\nwant:\n%s", string(out), want)
		}
	})

	t.Run("negative-rejections", func(t *testing.T) {
		proj := t.TempDir()
		cases := []struct {
			file     string
			src      string
			semaOnly bool
			wantExit int
			wantCode string
		}{
			{
				file:     "bad_await_using.ts",
				src:      "class R { async [Symbol.asyncDispose](): Promise<void> {} }\nfunction bad(): void { await using r = new R(); console.log(1); }\nbad();\n",
				semaOnly: true,
				wantExit: 1,
				wantCode: "sema.invalid-await",
			},
			{
				file:     "bad_reassign.ts",
				src:      "class R { [Symbol.dispose](): void {} }\nfunction bad(): void { using r = new R(); r = new R(); }\nbad();\n",
				semaOnly: true,
				wantExit: 1,
				wantCode: "sema.immutable-assign",
			},
			{
				file:     "bad_mod_using.ts",
				src:      "class R { [Symbol.dispose](): void {} }\nusing r = new R();\n",
				semaOnly: false,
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
				if tc.semaOnly {
					cmd.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
				}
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
