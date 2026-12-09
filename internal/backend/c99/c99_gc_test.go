package c99

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func TestC99MarkSweepGCReclamationAndSurvivors(t *testing.T) {
	caps := Capabilities()
	if caps.Features.Features["gc"] != backend.SupportFull {
		t.Fatalf("gc feature = %q, want supported", caps.Features.Features["gc"])
	}
	if caps.Features.Features["dynamic-class-gc"] != backend.SupportFull {
		t.Fatalf("dynamic-class-gc feature = %q, want supported", caps.Features.Features["dynamic-class-gc"])
	}

	const (
		tNode   = 8
		tGetter = 9
	)
	num := func(v float64) *nir.Expr { e := nir.Number(v); return &e }
	str := func(s string) *nir.Expr { e := nir.String(s); return &e }

	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{
				ID:   tNode,
				Kind: nir.TypeKindObject,
				Name: "Node",
				Properties: []nir.TypeProperty{
					{Name: "id", Type: nir.TypeNumber},
					{Name: "tag", Type: nir.TypeString},
				},
			},
			{
				ID:     tGetter,
				Kind:   nir.TypeKindFunction,
				Params: []int{},
				Result: nir.TypeString,
			},
		},
		Globals: []nir.Global{
			{Name: "keeper", Type: tNode, Mutable: true},
		},
		Entry: "main",
		Functions: []nir.Function{
			{
				Name:   "readTag",
				Params: []nir.Param{{Name: "n", Type: tNode}},
				Result: nir.TypeString,
				Body: []nir.Stmt{
					{Op: nir.OpReturn, Value: &nir.Expr{Op: nir.OpField, Name: "tag", Operand: &nir.Expr{Op: nir.OpParam, Name: "n"}}},
				},
			},
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					// Global survivor + local survivor + closure survivor
					{Op: nir.OpLet, Name: "gTag", Value: &nir.Expr{Op: nir.OpConcat, Left: str("global-"), Right: str("survivor")}},
					{Op: nir.OpObject, Name: "gObj", Type: tNode, Fields: []nir.ObjectField{
						{Name: "id", Value: nir.Number(7)},
						{Name: "tag", Value: nir.Expr{Op: nir.OpLocal, Name: "gTag"}},
					}},
					{Op: nir.OpSetGlobal, Name: "keeper", Value: &nir.Expr{Op: nir.OpLocal, Name: "gObj"}},

					{Op: nir.OpLet, Name: "cTag", Value: &nir.Expr{Op: nir.OpConcat, Left: str("closure-"), Right: str("survivor")}},
					{Op: nir.OpObject, Name: "cObj", Type: tNode, Fields: []nir.ObjectField{
						{Name: "id", Value: nir.Number(9)},
						{Name: "tag", Value: nir.Expr{Op: nir.OpLocal, Name: "cTag"}},
					}},
					{Op: nir.OpClosure, Name: "getTag", Type: tGetter, Function: "readTag", Items: []nir.Expr{
						{Op: nir.OpLocal, Name: "cObj"},
					}},

					// Allocate 20,000 short-lived objects + concatenated strings in a loop
					{Op: nir.OpLet, Name: "i", Mutable: true, Value: num(0)},
					{Op: nir.OpLet, Name: "acc", Mutable: true, Value: num(0)},
					{
						Op:   nir.OpWhile,
						ID:   1,
						Cond: &nir.Expr{Op: nir.OpCompare, Operator: "<", Left: &nir.Expr{Op: nir.OpLocal, Name: "i"}, Right: num(20000)},
						Body: []nir.Stmt{
							{Op: nir.OpLet, Name: "tmpStr", Value: &nir.Expr{Op: nir.OpConcat, Left: str("ephemeral-prefix-"), Right: str("0123456789abcdef0123456789abcdef")}},
							{Op: nir.OpObject, Name: "tmpObj", Type: tNode, Fields: []nir.ObjectField{
								{Name: "id", Value: nir.Expr{Op: nir.OpLocal, Name: "i"}},
								{Name: "tag", Value: nir.Expr{Op: nir.OpLocal, Name: "tmpStr"}},
							}},
							{Op: nir.OpSet, Name: "acc", Value: &nir.Expr{
								Op:       nir.OpBinary,
								Operator: "+",
								Left:     &nir.Expr{Op: nir.OpLocal, Name: "acc"},
								Right:    &nir.Expr{Op: nir.OpStrlen, Operand: &nir.Expr{Op: nir.OpField, Name: "tag", Operand: &nir.Expr{Op: nir.OpLocal, Name: "tmpObj"}}},
							}},
							{Op: nir.OpSet, Name: "i", Value: &nir.Expr{Op: nir.OpBinary, Operator: "+", Left: &nir.Expr{Op: nir.OpLocal, Name: "i"}, Right: num(1)}},
						},
					},

					// Trigger explicit runtimeGc() native
					{Op: nir.OpDiscard, Value: &nir.Expr{Op: nir.OpNative, Function: "tynel.async.runtime_gc", Type: nir.TypeVoid}},

					// Verify all survivors are intact after repeated GC cycles
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLocal, Name: "acc"}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "tag", Operand: &nir.Expr{Op: nir.OpGlobal, Name: "keeper"}}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpInvoke, Callee: &nir.Expr{Op: nir.OpLocal, Name: "getTag"}, Type: nir.TypeString}},
					{Op: nir.OpReturn},
				},
			},
		},
	}

	cSrc, err := EmitC99(mod)
	if err != nil {
		t.Fatalf("EmitC99 failed: %v", err)
	}
	if !strings.Contains(cSrc, "tynel_gc_safepoint()") || !strings.Contains(cSrc, "tynel_async_runtime_gc()") {
		t.Fatal("generated C99 code should contain loop GC safepoint and runtime_gc hook")
	}

	// Inject a diagnostic print of GC telemetry right before tynel_runtime_shutdown() in main().
	probe := "  fn_main();\n  printf(\"GC_STATS %llu %zu %zu\\n\", (unsigned long long)tynel_gc.gc_count, tynel_gc.live_objects, tynel_gc.live_bytes);\n  tynel_runtime_shutdown();"
	probedSrc := strings.Replace(cSrc, "  fn_main();\n  tynel_runtime_shutdown();", probe, 1)
	if probedSrc == cSrc {
		t.Fatal("failed to inject GC telemetry probe into generated main()")
	}

	ccPath, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("找不到本机 C 编译器 cc")
	}
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "gc_stress.c")
	binFile := filepath.Join(dir, "gc_stress")
	if err := os.WriteFile(srcFile, []byte(probedSrc), 0o600); err != nil {
		t.Fatalf("write C file failed: %v", err)
	}
	compileArgs := []string{"-std=c99", "-pedantic-errors", "-O2"}
	if runtime.GOOS != "windows" {
		compileArgs = append(compileArgs, "-fsanitize=address")
	}
	compileArgs = append(compileArgs, "-o", binFile, srcFile, "-lm")
	if out, err := exec.Command(ccPath, compileArgs...).CombinedOutput(); err != nil {
		t.Fatalf("compile with ASan failed: %v\n%s", err, out)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(binFile)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run failed: %v\nstderr=%s", err, stderr.String())
	}

	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("unexpected stdout lines (%d):\n%s", len(lines), stdout.String())
	}
	// 20000 * len("ephemeral-prefix-0123456789abcdef0123456789abcdef") = 20000 * 49 = 980000
	if lines[0] != "980000" {
		t.Fatalf("acc = %q, want 980000", lines[0])
	}
	if lines[1] != "global-survivor" {
		t.Fatalf("global survivor = %q, want global-survivor", lines[1])
	}
	if lines[2] != "closure-survivor" {
		t.Fatalf("closure survivor = %q, want closure-survivor", lines[2])
	}
	parts := strings.Fields(lines[3])
	if len(parts) != 4 || parts[0] != "GC_STATS" {
		t.Fatalf("unexpected GC_STATS line: %q", lines[3])
	}
	gcCount, _ := strconv.ParseUint(parts[1], 10, 64)
	liveObjs, _ := strconv.ParseUint(parts[2], 10, 64)
	liveBytes, _ := strconv.ParseUint(parts[3], 10, 64)
	t.Logf("GC telemetry after 40,000+ loop allocations: gc_count=%d live_objects=%d live_bytes=%d", gcCount, liveObjs, liveBytes)
	if gcCount < 2 {
		t.Fatalf("expected >= 2 GC cycles (automatic safepoint + explicit runtime_gc), got %d", gcCount)
	}
	if liveObjs > 32 {
		t.Fatalf("expected active GC reclamation (live_objects <= 32), got %d", liveObjs)
	}
}
