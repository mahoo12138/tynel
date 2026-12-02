package c99

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/nir"
)

func TestC99005StrictISOC99PedanticErrors(t *testing.T) {
	const (
		tObj   = 8
		tUnion = 9
		tTuple = 10
		tArr   = 11
	)
	num := func(v float64) *nir.Expr { e := nir.Number(v); return &e }
	str := func(s string) *nir.Expr { e := nir.String(s); return &e }

	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{ID: tObj, Kind: nir.TypeKindObject, Name: "Pair", Properties: []nir.TypeProperty{{Name: "a", Type: nir.TypeNumber}}},
			{ID: tUnion, Kind: nir.TypeKindUnion, Members: []int{nir.TypeNumber, nir.TypeNull}},
			{ID: tTuple, Kind: nir.TypeKindTuple, Elements: []int{nir.TypeNumber, nir.TypeString}},
			{ID: tArr, Kind: nir.TypeKindArray, Element: nir.TypeNumber},
		},
		Entry: "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				{Op: nir.OpObject, Name: "o", Type: tObj, Fields: []nir.ObjectField{{Name: "a", Value: nir.Number(10)}}},
				{Op: nir.OpWrap, Name: "u", Type: tUnion, Value: &nir.Expr{Op: nir.OpField, Name: "a", Operand: &nir.Expr{Op: nir.OpLocal, Name: "o"}}},
				{Op: nir.OpUnwrap, Name: "v", Type: nir.TypeNumber, Value: &nir.Expr{Op: nir.OpLocal, Name: "u"}},
				{Op: nir.OpTuple, Name: "tp", Type: tTuple, Items: []nir.Expr{nir.Number(1), nir.String("ok")}},
				{Op: nir.OpIndex, Name: "ts", Type: nir.TypeString, Value: &nir.Expr{Op: nir.OpLocal, Name: "tp"}, Index: num(1)},
				{Op: nir.OpArray, Name: "arr", Type: tArr, Items: []nir.Expr{nir.Number(2), nir.Number(3)}},
				{Op: nir.OpIndex, Name: "a1", Type: nir.TypeNumber, Value: &nir.Expr{Op: nir.OpLocal, Name: "arr"}, Index: num(1)},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpBinary, Operator: "+", Left: &nir.Expr{Op: nir.OpLocal, Name: "v"}, Right: &nir.Expr{Op: nir.OpLocal, Name: "a1"}}},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpConcat, Left: &nir.Expr{Op: nir.OpLocal, Name: "ts"}, Right: str("!")}},
				{Op: nir.OpReturn},
			},
		}},
	}

	cSrc, err := EmitC99(mod)
	if err != nil {
		t.Fatalf("EmitC99 failed: %v", err)
	}
	if strings.Contains(cSrc, "__typeof__") || strings.Contains(cSrc, "typeof(") {
		t.Fatal("生成的严格 ISO C99 代码不应包含 __typeof__/typeof 编译器扩展")
	}

	ccPath, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("找不到本机 C 编译器 cc")
	}
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "strict.c")
	binFile := filepath.Join(dir, "strict_app")
	if err := os.WriteFile(srcFile, []byte(cSrc), 0o600); err != nil {
		t.Fatalf("写入临时文件失败：%v", err)
	}

	// 使用 -std=c99 -pedantic-errors 验证严格 ISO C99 合规性
	cmd := exec.Command(ccPath, "-std=c99", "-pedantic-errors", "-O2", "-o", binFile, srcFile, "-lm")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("严格 ISO C99 (-std=c99 -pedantic-errors) 编译失败：%v\n%s", err, out)
	}
	var stdout, stderr bytes.Buffer
	run := exec.Command(binFile)
	run.Stdout = &stdout
	run.Stderr = &stderr
	if err := run.Run(); err != nil {
		t.Fatalf("运行失败：%v\nstderr=%s", err, stderr.String())
	}
	if want := "13\nok!\n"; stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
}
