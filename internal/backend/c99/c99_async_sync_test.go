package c99

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestC99Phase4bAsyncSyncConformanceASan(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("abs failed: %v", err)
	}
	h, err := host.Ensure(root, toolchain.Exec{}, nil)
	if err != nil {
		t.Fatalf("host.Ensure failed: %v", err)
	}
	entry := filepath.Join(root, "tests", "conformance", "concurrency", "async-sync-parity", "main.ts")
	res, err := h.Analyze(entry, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	if res.NIR == nil {
		t.Fatalf("Analyze returned nil NIR: diag=%+v cap=%+v", res.Diagnostics, res.Capability)
	}
	if err := nir.Verify(res.NIR); err != nil {
		t.Fatalf("nir.Verify failed: %v", err)
	}
	cSrc, err := EmitC99(res.NIR)
	if err != nil {
		t.Fatalf("EmitC99 failed: %v", err)
	}
	ccPath, err := lookupHostCC()
	if err != nil {
		t.Skip("找不到本机 C 编译器")
	}
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "async_sync_test.c")
	binFile := filepath.Join(dir, "async_sync_test")
	if err := os.WriteFile(srcFile, []byte(cSrc), 0o600); err != nil {
		t.Fatalf("write C file failed: %v", err)
	}
	compileArgs := []string{"-std=c99", "-pedantic-errors", "-O2", "-g"}
	if runtime.GOOS != "windows" {
		compileArgs = append(compileArgs, "-pthread", "-fsanitize=address")
	}
	compileArgs = append(compileArgs, "-o", binFile, srcFile, "-lm")
	if out, err := exec.Command(ccPath, compileArgs...).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, out)
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(binFile)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("C99 ASan run failed: %v\nstdout=%q\nstderr=%s", err, stdout.String(), stderr.String())
	}

	want := strings.Join([]string{
		"cancel=7|true|false|true|stop-now|true|true",
		"deferred=99|boom",
		"tasks=42|true|true|true|30|false|false|true|10,40",
		"time=true|false|true|false|true|false|true",
		"atomic=17|17|false|true|30|true|false|true|true",
		"sync=true|false|true|false|7|false|true|1|true|1|false|2|true",
		"chan=2|true|true|false|2|100|0:200|0:true:77|1:true|true",
	}, "\n") + "\n"
	if stdout.String() != want {
		t.Fatalf("stdout =\n%q\nwant:\n%q", stdout.String(), want)
	}
}
