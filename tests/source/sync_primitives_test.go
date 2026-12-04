package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS194SyncPrimitives(t *testing.T) {
	root := repoRoot(t)
	tynel := filepath.Join(root, "bin", "tynel")
	testdataDir := filepath.Join(root, "tests", "source", "testdata")

	t.Run("sema-check", func(t *testing.T) {
		chk := exec.Command(tynel, "check", "--root", testdataDir, "s194_sync_primitives.ts")
		chk.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(out))
		}
	})

	t.Run("gofork-run", func(t *testing.T) {
		run := exec.Command(tynel, "run", "--root", testdataDir, "s194_sync_primitives.ts")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run 失败：%v\n%s", err, string(out))
		}
		want := strings.Join([]string{
			"mutex:t:f:40",
			"mutex-err:Error",
			"rw:rr:f:f:77",
			"wg:60",
			"once:f:t:1",
			"sem:t:f:0:3",
			"cond:2",
			"cond-err:Error",
		}, "\n") + "\n"
		if string(out) != want {
			t.Fatalf("输出不匹配:\ngot:\n%s\nwant:\n%s", string(out), want)
		}
	})
}
