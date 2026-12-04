package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS201CrossFeatureIntegrationConformance(t *testing.T) {
	root := repoRoot(t)
	tynel := filepath.Join(root, "bin", "tynel")
	testdataDir := filepath.Join(root, "tests", "source", "testdata")

	want := strings.Join([]string{
		"cfg:s201:concurrency,tag",
		"pipe:jobs:f:65:5:1:t",
		"sel:0:all-done:t:f:ok",
	}, "\n") + "\n"

	t.Run("sema-check", func(t *testing.T) {
		chk := exec.Command(tynel, "check", "--root", testdataDir, "s201_integration_conformance.ts")
		chk.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chk.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(out))
		}
	})

	t.Run("gofork-run", func(t *testing.T) {
		run := exec.Command(tynel, "run", "--root", testdataDir, "s201_integration_conformance.ts")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run 失败：%v\n%s", err, string(out))
		}
		if string(out) != want {
			t.Fatalf("输出不匹配:\ngot:\n%s\nwant:\n%s", string(out), want)
		}
	})

	t.Run("gogc1-stress-run", func(t *testing.T) {
		run := exec.Command(tynel, "run", "--root", testdataDir, "s201_integration_conformance.ts")
		run.Env = append(os.Environ(), "GOGC=1")
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("GOGC=1 tynel run 失败：%v\n%s", err, string(out))
		}
		if string(out) != want {
			t.Fatalf("GOGC=1 输出不匹配:\ngot:\n%s\nwant:\n%s", string(out), want)
		}
	})
}
