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

func TestC99FirstClassConstructorsStaticInitAndInstanceOf(t *testing.T) {
	const (
		tInst    = 8
		tStatics = 9
		tCtor    = 10
	)
	num := func(v float64) *nir.Expr { e := nir.Number(v); return &e }

	// 构造 NIR Schema 7 模块，端到端验证：
	// 1. 静态类 Base（id=100）+ StaticInit 初始化静态字段 + OpField/OpSetField 读写静态字段
	// 2. 派生类 Derived（id=101, parent=Base）+ 闭包捕获 offset + OpConstruct 构造实例
	// 3. 动态 ClassExpression 工厂（id=0）循环两次求值产生不同类身份（=== 为 false，彼此 instanceof 为 false，对 Base 为 true）
	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{
			{
				ID:   tInst,
				Kind: nir.TypeKindObject,
				Name: "Box",
				Properties: []nir.TypeProperty{
					{Name: "$classDesc", Type: tCtor},
					{Name: "value", Type: nir.TypeNumber},
				},
			},
			{
				ID:   tStatics,
				Kind: nir.TypeKindObject,
				Name: "BoxStatics",
				Properties: []nir.TypeProperty{
					{Name: "count", Type: nir.TypeNumber},
				},
			},
			{
				ID:      tCtor,
				Kind:    nir.TypeKindConstructor,
				Statics: tStatics,
				Signatures: []nir.ConstructorSignature{{
					Params: []nir.ConstructorParam{{Type: nir.TypeNumber}},
					Result: tInst,
				}},
			},
		},
		Entry: "main",
		Functions: []nir.Function{
			{
				Name: "baseInit",
				Params: []nir.Param{
					{Name: "$self", Type: tCtor},
				},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{Op: nir.OpSetField, Object: &nir.Expr{Op: nir.OpParam, Name: "$self"}, Name: "count", Value: num(10)},
					{Op: nir.OpReturn},
				},
			},
			{
				Name: "boxCtor",
				Params: []nir.Param{
					{Name: "selfCtor", Type: tCtor},
					{Name: "offset", Type: nir.TypeNumber},
					{Name: "v", Type: nir.TypeNumber},
				},
				Result: tInst,
				Body: []nir.Stmt{
					{
						Op:   nir.OpObject,
						Name: "inst",
						Type: tInst,
						Fields: []nir.ObjectField{
							{Name: "$classDesc", Value: nir.Expr{Op: nir.OpParam, Name: "selfCtor"}},
							{Name: "value", Value: nir.Expr{
								Op:       nir.OpBinary,
								Operator: "+",
								Left:     &nir.Expr{Op: nir.OpParam, Name: "offset"},
								Right:    &nir.Expr{Op: nir.OpParam, Name: "v"},
							}},
						},
					},
					{Op: nir.OpReturn, Value: &nir.Expr{Op: nir.OpLocal, Name: "inst"}},
				},
			},
			{
				Name: "makeDynClass",
				Params: []nir.Param{
					{Name: "parent", Type: tCtor},
					{Name: "offset", Type: nir.TypeNumber},
				},
				Result: tCtor,
				Body: []nir.Stmt{
					// 先创建空壳动态类，再构造绑定自身 $classDesc 的闭包含义
					{
						Op:       nir.OpClass,
						Name:     "Dyn",
						Type:     tCtor,
						ID:       0,
						Parent:   &nir.Expr{Op: nir.OpParam, Name: "parent"},
						Function: "boxCtor",
						Items: []nir.Expr{
							{Op: nir.OpParam, Name: "parent"},
							{Op: nir.OpParam, Name: "offset"},
						},
					},
					{Op: nir.OpReturn, Value: &nir.Expr{Op: nir.OpLocal, Name: "Dyn"}},
				},
			},
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{
						Op:         nir.OpClass,
						Name:       "Base",
						Type:       tCtor,
						ID:         100,
						Function:   "baseCtor",
						StaticInit: "baseInit",
					},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "count", Operand: &nir.Expr{Op: nir.OpLocal, Name: "Base"}}},
					{Op: nir.OpSetField, Object: &nir.Expr{Op: nir.OpLocal, Name: "Base"}, Name: "count", Value: num(25)},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "count", Operand: &nir.Expr{Op: nir.OpLocal, Name: "Base"}}},
					{
						Op:       nir.OpClass,
						Name:     "Derived",
						Type:     tCtor,
						ID:       101,
						Parent:   &nir.Expr{Op: nir.OpLocal, Name: "Base"},
						Function: "boxCtor",
						Items: []nir.Expr{
							{Op: nir.OpLocal, Name: "Base"},
							nir.Number(100),
						},
					},
					{
						Op:   nir.OpLet,
						Name: "d1",
						Value: &nir.Expr{
							Op:        nir.OpConstruct,
							Callee:    &nir.Expr{Op: nir.OpLocal, Name: "Derived"},
							Signature: 0,
							Type:      tInst,
							Args:      []nir.Expr{nir.Number(7)},
						},
					},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "value", Operand: &nir.Expr{Op: nir.OpLocal, Name: "d1"}}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpInstanceOf, Left: &nir.Expr{Op: nir.OpLocal, Name: "d1"}, Right: &nir.Expr{Op: nir.OpLocal, Name: "Base"}}},
					{
						Op:   nir.OpLet,
						Name: "c1",
						Value: &nir.Expr{
							Op:       nir.OpCall,
							Function: "makeDynClass",
							Args: []nir.Expr{
								{Op: nir.OpLocal, Name: "Base"},
								nir.Number(10),
							},
						},
					},
					{
						Op:   nir.OpLet,
						Name: "c2",
						Value: &nir.Expr{
							Op:       nir.OpCall,
							Function: "makeDynClass",
							Args: []nir.Expr{
								{Op: nir.OpLocal, Name: "Base"},
								nir.Number(20),
							},
						},
					},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpCompare, Operator: "===", Left: &nir.Expr{Op: nir.OpLocal, Name: "c1"}, Right: &nir.Expr{Op: nir.OpLocal, Name: "c1"}}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpCompare, Operator: "===", Left: &nir.Expr{Op: nir.OpLocal, Name: "c1"}, Right: &nir.Expr{Op: nir.OpLocal, Name: "c2"}}},
					{
						Op:   nir.OpLet,
						Name: "x2",
						Value: &nir.Expr{
							Op:        nir.OpConstruct,
							Callee:    &nir.Expr{Op: nir.OpLocal, Name: "c2"},
							Signature: 0,
							Type:      tInst,
							Args:      []nir.Expr{nir.Number(5)},
						},
					},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "value", Operand: &nir.Expr{Op: nir.OpLocal, Name: "x2"}}},
					{Op: nir.OpReturn},
				},
			},
			{
				Name:   "baseCtor",
				Params: []nir.Param{{Name: "v", Type: nir.TypeNumber}},
				Result: tInst,
				Body: []nir.Stmt{
					{Op: nir.OpAlloc, Name: "o", Type: tInst},
					{Op: nir.OpSetField, Object: &nir.Expr{Op: nir.OpLocal, Name: "o"}, Name: "value", Value: &nir.Expr{Op: nir.OpParam, Name: "v"}},
					{Op: nir.OpReturn, Value: &nir.Expr{Op: nir.OpLocal, Name: "o"}},
				},
			},
		},
	}

	if err := nir.Verify(mod); err != nil {
		t.Fatalf("nir.Verify failed: %v", err)
	}
	cSrc, err := EmitC99(mod)
	if err != nil {
		t.Fatalf("EmitC99 failed: %v", err)
	}
	ccPath, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("找不到本机 C 编译器 cc")
	}
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "ctor.c")
	binFile := filepath.Join(dir, "ctor")
	if err := os.WriteFile(srcFile, []byte(cSrc), 0o600); err != nil {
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
	want := "10\n25\n107\ntrue\ntrue\nfalse\n25\n"
	if stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
}
