package c99

import (
	"bytes"
	"context"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

func TestC99004MangleInjectiveAndEdgeCases(t *testing.T) {
	// 1. 经典碰撞对必须产出不同编码
	pairs := [][2]string{
		{"a-b", "a_x2d_b"},
		{"a-b", "a_u2dqb"},
		{"a_b", "a_zb"},
		{"a_zb", "a_zzb"},
		{"", "_e"},
		{"_", "_z"},
		{"__", "_z_z"},
		{"a__b", "a_z_zb"},
		{"foo$bar", "foo_u24qbar"},
		{"中文", "_u4e2dq_u6587q"},
		{"0abc", "1abc"},
		{"int", "return"},
		{"_A", "__A"},
	}
	for _, p := range pairs {
		ma, mb := mangle(p[0]), mangle(p[1])
		if ma == mb {
			t.Errorf("mangle collision: mangle(%q) == mangle(%q) == %q", p[0], p[1], ma)
		}
	}

	// 2. 属性测试：随机生成大量含 ASCII、下划线、特殊符号和 Unicode 的名称，验证无碰撞且均为合法 C99 标识符后缀
	rng := rand.New(rand.NewSource(20261202))
	alphabet := []rune("abcxyzABC0129_-$.:/@ \t_zuex中文😀")
	seen := make(map[string]string, 5000)
	for i := 0; i < 5000; i++ {
		n := rng.Intn(16)
		var sb strings.Builder
		for j := 0; j < n; j++ {
			sb.WriteRune(alphabet[rng.Intn(len(alphabet))])
		}
		raw := sb.String()
		enc := mangle(raw)
		if prev, ok := seen[enc]; ok && prev != raw {
			t.Fatalf("random mangle collision: %q and %q both encoded to %q", prev, raw, enc)
		}
		seen[enc] = raw
		if strings.Contains(enc, "__") {
			t.Fatalf("mangle(%q) = %q should not contain double underscore", raw, enc)
		}
		for _, r := range enc {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
				t.Fatalf("mangle(%q) = %q contains invalid C identifier rune %q", raw, enc, r)
			}
		}
	}
}

func TestC99004CollidingFieldAndLocalNamesCompileAndRun(t *testing.T) {
	// 构造含容易碰撞的属性名（"a-b"、"a_x2d_b"、"a_u2d_b"、"int"、"0"）与变量名的 NIR 模块
	const tObj = 8
	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Types: []nir.TypeDef{{
			ID:   tObj,
			Kind: nir.TypeKindObject,
			Name: "Colliding",
			Properties: []nir.TypeProperty{
				{Name: "a-b", Type: nir.TypeNumber},
				{Name: "a_x2d_b", Type: nir.TypeNumber},
				{Name: "a_u2d_b", Type: nir.TypeNumber},
				{Name: "int", Type: nir.TypeNumber},
				{Name: "0", Type: nir.TypeNumber},
			},
		}},
		Entry: "main",
		Functions: []nir.Function{{
			Name:   "main",
			Params: []nir.Param{},
			Result: nir.TypeVoid,
			Body: []nir.Stmt{
				{
					Op:   nir.OpObject,
					Name: "o",
					Type: tObj,
					Fields: []nir.ObjectField{
						{Name: "a-b", Value: nir.Number(1)},
						{Name: "a_x2d_b", Value: nir.Number(2)},
						{Name: "a_u2d_b", Value: nir.Number(3)},
						{Name: "int", Value: nir.Number(4)},
						{Name: "0", Value: nir.Number(5)},
					},
				},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "a-b", Operand: &nir.Expr{Op: nir.OpLocal, Name: "o"}}},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "a_x2d_b", Operand: &nir.Expr{Op: nir.OpLocal, Name: "o"}}},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "a_u2d_b", Operand: &nir.Expr{Op: nir.OpLocal, Name: "o"}}},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "int", Operand: &nir.Expr{Op: nir.OpLocal, Name: "o"}}},
				{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpField, Name: "0", Operand: &nir.Expr{Op: nir.OpLocal, Name: "o"}}},
				{Op: nir.OpReturn},
			},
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
	snapPath := filepath.Join(dir, "mangle.nir.json")
	outPath := filepath.Join(dir, "mangle_app")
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
	if want := "1\n2\n3\n4\n5\n"; stdout.String() != want {
		t.Fatalf("stdout = %q, want %q", stdout.String(), want)
	}
}
