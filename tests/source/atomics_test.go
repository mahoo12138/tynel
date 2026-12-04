package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS195Atomics(t *testing.T) {
	root := repoRoot(t)
	tynel := filepath.Join(root, "bin", "tynel")
	testdataDir := filepath.Join(root, "tests", "source", "testdata")

	t.Run("sema-check", func(t *testing.T) {
		chk := exec.Command(tynel, "check", "--root", testdataDir, "s195_atomics.ts")
		chk.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(out))
		}
	})

	t.Run("gofork-run", func(t *testing.T) {
		run := exec.Command(tynel, "run", "--root", testdataDir, "s195_atomics.ts")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run 失败：%v\n%s", err, string(out))
		}
		want := strings.Join([]string{
			"ai:10:25:t:f:200",
			"ai-frac:RangeError",
			"ai-ovf:RangeError:kept",
			"ab:4242:t:f:f:t",
		}, "\n") + "\n"
		if string(out) != want {
			t.Fatalf("输出不匹配:\ngot:\n%s\nwant:\n%s", string(out), want)
		}
	})
}
