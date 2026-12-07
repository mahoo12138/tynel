package c99

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/nir"
)

// TestS123C99ArenaStressAndASanUBSan 验证 C99 后端在多轮循环堆分配（跨多个 Arena chunk）、
// 字符串拼接返回、对象生命周期、try/finally 异常恢复与退出 Arena 回收下，通过 -O2 及 ASan+UBSan 零错误验收。
func TestS123C99ArenaStressAndASanUBSan(t *testing.T) {
	ccPath, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("找不到本机 C 编译器 cc")
	}

	num := func(v float64) *nir.Expr { e := nir.Number(v); return &e }
	str := func(s string) *nir.Expr { e := nir.String(s); return &e }
	loc := func(name string) *nir.Expr { return &nir.Expr{Op: nir.OpLocal, Name: name} }

	const (
		tObj = 8
		tErr = 9
	)
	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Types: []nir.TypeDef{
			{
				ID:   tObj,
				Kind: nir.TypeKindObject,
				Name: "Box",
				Properties: []nir.TypeProperty{
					{Name: "tag", Type: nir.TypeString},
					{Name: "count", Type: nir.TypeNumber},
				},
			},
			{
				ID:   tErr,
				Kind: nir.TypeKindError,
			},
		},
		Functions: []nir.Function{
			{
				Name:   "makePairTag",
				Params: []nir.Param{{Name: "prefix", Type: nir.TypeString}, {Name: "suffix", Type: nir.TypeString}},
				Result: nir.TypeString,
				Body: []nir.Stmt{
					{
						Op: nir.OpReturn,
						Value: &nir.Expr{
							Op:    nir.OpConcat,
							Left:  &nir.Expr{Op: nir.OpParam, Name: "prefix"},
							Right: &nir.Expr{Op: nir.OpParam, Name: "suffix"},
						},
					},
				},
			},
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{Op: nir.OpLet, Name: "i", Mutable: true, Value: num(0)},
					{Op: nir.OpLet, Name: "acc", Mutable: true, Value: num(0)},
					{Op: nir.OpLet, Name: "caught", Mutable: true, Value: num(0)},
					{Op: nir.OpLet, Name: "last", Mutable: true, Value: str("")},
					{
						Op: nir.OpWhile,
						ID: 1,
						Cond: &nir.Expr{
							Op:       nir.OpCompare,
							Operator: "<",
							Left:     loc("i"),
							Right:    num(2000),
						},
						Body: []nir.Stmt{
							{
								Op:   nir.OpSet,
								Name: "last",
								Value: &nir.Expr{
									Op:       nir.OpCall,
									Function: "makePairTag",
									Args:     []nir.Expr{*str("tynel-arena-stress-chunk-"), *str("payload-0123456789abcdef")},
								},
							},
							{
								Op:   nir.OpObject,
								Name: "box",
								Type: tObj,
								Fields: []nir.ObjectField{
									{Name: "tag", Value: *loc("last")},
									{Name: "count", Value: *loc("i")},
								},
							},
							{
								Op:   nir.OpSet,
								Name: "acc",
								Value: &nir.Expr{
									Op:       nir.OpBinary,
									Operator: "+",
									Left:     loc("acc"),
									Right:    &nir.Expr{Op: nir.OpField, Name: "count", Operand: loc("box")},
								},
							},
							// 每 500 轮执行一次 try/catch/finally 验证高频异常栈展开无内存/UB 问题
							{
								Op: nir.OpIf,
								Cond: &nir.Expr{
									Op:       nir.OpCompare,
									Operator: "===",
									Left:     &nir.Expr{Op: nir.OpBinary, Operator: "%", Left: loc("i"), Right: num(500)},
									Right:    num(0),
								},
								Then: []nir.Stmt{
									{
										Op: nir.OpTry,
										Body: []nir.Stmt{
											{Op: nir.OpThrow, Value: &nir.Expr{Op: nir.OpNewError, Type: tErr, Operand: str("periodic")}},
										},
										HasCatch:  true,
										CatchName: "e",
										Type:      tErr,
										Catch: []nir.Stmt{
											{
												Op:    nir.OpSet,
												Name:  "caught",
												Value: &nir.Expr{Op: nir.OpBinary, Operator: "+", Left: loc("caught"), Right: num(1)},
											},
										},
									},
								},
							},
							{
								Op:   nir.OpSet,
								Name: "i",
								Value: &nir.Expr{
									Op:       nir.OpBinary,
									Operator: "+",
									Left:     loc("i"),
									Right:    num(1),
								},
							},
						},
					},
					{Op: nir.OpPrint, Value: loc("acc")},
					{Op: nir.OpPrint, Value: loc("caught")},
					{Op: nir.OpPrint, Value: loc("last")},
					{Op: nir.OpReturn},
				},
			},
		},
	}

	if err := nir.Verify(mod); err != nil {
		t.Fatalf("NIR Verify failed: %v", err)
	}
	cSrc, err := EmitC99(mod)
	if err != nil {
		t.Fatalf("EmitC99 failed: %v", err)
	}

	dir := t.TempDir()
	srcFile := filepath.Join(dir, "arena_stress.c")
	if err := os.WriteFile(srcFile, []byte(cSrc), 0o600); err != nil {
		t.Fatalf("write C source: %v", err)
	}

	wantOut := "1.999e+06\n4\ntynel-arena-stress-chunk-payload-0123456789abcdef\n"

	modes := []struct {
		name  string
		flags []string
		env   []string
	}{
		{name: "O2", flags: []string{"-std=c99", "-pedantic-errors", "-O2"}},
		{
			name:  "ASan_UBSan",
			flags: []string{"-std=c99", "-pedantic-errors", "-O1", "-fsanitize=address,undefined", "-fno-omit-frame-pointer"},
			env:   []string{"ASAN_OPTIONS=detect_stack_use_after_return=1", "UBSAN_OPTIONS=print_stacktrace=1:halt_on_error=1"},
		},
	}

	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && m.name == "ASan_UBSan" {
				t.Skip("Windows MinGW 工具链未提供 libasan/libubsan")
			}
			bin := filepath.Join(dir, "arena_stress_"+m.name)
			args := append(append([]string{}, m.flags...), "-o", bin, srcFile, "-lm")
			if out, err := exec.Command(ccPath, args...).CombinedOutput(); err != nil {
				t.Fatalf("cc %v failed: %v\n%s", m.flags, err, out)
			}
			cmd := exec.Command(bin)
			if len(m.env) > 0 {
				cmd.Env = append(os.Environ(), m.env...)
			}
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("run %s failed: %v\nstderr=%s", m.name, err, stderr.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("%s unexpected stderr:\n%s", m.name, stderr.String())
			}
			if stdout.String() != wantOut {
				t.Fatalf("%s stdout = %q, want %q", m.name, stdout.String(), wantOut)
			}
		})
	}
}
