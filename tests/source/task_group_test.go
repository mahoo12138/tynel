package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS191TaskAndTaskGroup(t *testing.T) {
	root := repoRoot(t)
	tynel := filepath.Join(root, "bin", "tynel")
	testdataDir := filepath.Join(root, "tests", "source", "testdata")

	t.Run("sema-check", func(t *testing.T) {
		chk := exec.Command(tynel, "check", "--root", testdataDir, "s191_task_group.ts")
		chk.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(out))
		}
	})

	t.Run("gofork-run", func(t *testing.T) {
		run := exec.Command(tynel, "run", "--root", testdataDir, "s191_task_group.ts")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run 失败：%v\n%s", err, string(out))
		}
		want := strings.Join([]string{
			"t1:42:done:ok",
			"t2:AbortError:stop-t2:canc",
			"t3:AbortError:parent-stop:canc",
			"g1:6",
			"g2:child-fail:sib-aborted:tok-canc",
			"g3:aborted",
			"bad-limit:RangeError",
			"closed-spawn:Error",
		}, "\n") + "\n"
		if string(out) != want {
			t.Fatalf("输出不匹配:\ngot:\n%s\nwant:\n%s", string(out), want)
		}
	})
}
