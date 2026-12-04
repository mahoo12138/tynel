package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS192Channel(t *testing.T) {
	root := repoRoot(t)
	tynel := filepath.Join(root, "bin", "tynel")
	testdataDir := filepath.Join(root, "tests", "source", "testdata")

	t.Run("sema-check", func(t *testing.T) {
		chk := exec.Command(tynel, "check", "--root", testdataDir, "s192_channel.ts")
		chk.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(out))
		}
	})

	t.Run("gofork-run", func(t *testing.T) {
		run := exec.Command(tynel, "run", "--root", testdataDir, "s192_channel.ts")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run 失败：%v\n%s", err, string(out))
		}
		want := strings.Join([]string{
			"cap:2:len0:0",
			"trysend:ok:len2:2",
			"drain:10:20:eof",
			"send-closed:Error",
			"trysend-closed:Error",
			"empty:open-empty",
			"unbuf:6:abc",
			"pipe:150",
			"wake-send:Error",
			"bad-cap:RangeError",
		}, "\n") + "\n"
		if string(out) != want {
			t.Fatalf("输出不匹配:\ngot:\n%s\nwant:\n%s", string(out), want)
		}
	})
}
