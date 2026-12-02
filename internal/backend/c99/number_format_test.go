package c99

import (
	"bytes"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func expectedTynelNumber(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	case v == 0 && math.Signbit(v):
		return "-0"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func TestC99002NumberFormattingMatchesGoRuntime(t *testing.T) {
	values := []float64{
		0,
		math.Copysign(0, -1), // -0
		1,
		-1,
		0.1,
		0.2,
		0.1 + 0.2,
		-0.1,
		0.0001,     // 1e-4 (fixed boundary)
		0.00009999, // < 1e-4 (scientific boundary)
		1e-5,
		1e-7,
		999999, // < 1e6 (fixed boundary)
		100000,
		1000000, // 1e6 (scientific boundary)
		1e21,
		123.456,
		-12345.6789,
		9007199254740991, // 2^53 - 1
		9007199254740992, // 2^53
		math.MaxFloat64,
		math.SmallestNonzeroFloat64,
		math.Inf(1),
		math.Inf(-1),
		math.NaN(),
	}

	stmts := make([]nir.Stmt, 0, len(values)+1)
	var wantLines []string
	for _, v := range values {
		e := nir.Number(v)
		stmts = append(stmts, nir.Stmt{Op: nir.OpPrint, Value: &e})
		wantLines = append(wantLines, expectedTynelNumber(v))
	}
	stmts = append(stmts, nir.Stmt{Op: nir.OpReturn})

	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body:   stmts,
		}},
	}
	nirBytes, err := nir.EncodeBytes(mod)
	if err != nil {
		t.Fatalf("EncodeBytes failed: %v", err)
	}

	be := New()
	prep, err := be.Prepare("")
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	dir := t.TempDir()
	snapPath := filepath.Join(dir, "nums.nir.json")
	outPath := filepath.Join(dir, "nums_c99")
	if err := os.WriteFile(snapPath, nirBytes, 0o600); err != nil {
		t.Fatalf("write snapshot failed: %v", err)
	}
	if _, err := be.Build(context.Background(), prep, backend.Request{
		SnapshotPath: snapPath,
		OutputPath:   outPath,
	}); err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	var stdout, stderr bytes.Buffer
	cmd := exec.Command(outPath)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run failed: %v\nstderr=%s", err, stderr.String())
	}

	gotLines := strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n")
	if len(gotLines) != len(wantLines) {
		t.Fatalf("output line count = %d, want %d\ngot:\n%s", len(gotLines), len(wantLines), stdout.String())
	}
	for i := range wantLines {
		if gotLines[i] != wantLines[i] {
			t.Errorf("value[%d] (%v): c99=%q, want=%q", i, values[i], gotLines[i], wantLines[i])
		}
	}
}
