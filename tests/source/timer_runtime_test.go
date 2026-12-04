package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS196TimerTickerAndRuntimeStats(t *testing.T) {
	root := repoRoot(t)
	tynel := filepath.Join(root, "bin", "tynel")
	testdataDir := filepath.Join(root, "tests", "source", "testdata")

	t.Run("sema-check", func(t *testing.T) {
		chk := exec.Command(tynel, "check", "--root", testdataDir, "s196_timer_runtime.ts")
		chk.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(out))
		}
	})

	t.Run("gofork-run", func(t *testing.T) {
		run := exec.Command(tynel, "run", "--root", testdataDir, "s196_timer_runtime.ts")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run 失败：%v\n%s", err, string(out))
		}
		want := strings.Join([]string{
			"timer:t:f:t:f",
			"ticker:3:f",
			"ticker-err:RangeError",
			"stats:ok",
		}, "\n") + "\n"
		if string(out) != want {
			t.Fatalf("输出不匹配:\ngot:\n%s\nwant:\n%s", string(out), want)
		}
	})
}
