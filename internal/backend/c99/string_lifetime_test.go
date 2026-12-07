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
)

func TestC99001StringLiteralStaticLifetimeAndASan(t *testing.T) {
	str := func(s string) *nir.Expr { e := nir.String(s); return &e }

	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{
			{
				Name:   "greeting",
				Params: []nir.Param{},
				Result: nir.TypeString,
				Body:   []nir.Stmt{{Op: nir.OpReturn, Value: str("hello")}},
			},
			{
				Name:   "empty",
				Params: []nir.Param{},
				Result: nir.TypeString,
				Body:   []nir.Stmt{{Op: nir.OpReturn, Value: str("")}},
			},
			{
				Name:   "nested",
				Params: []nir.Param{},
				Result: nir.TypeString,
				Body: []nir.Stmt{
					{
						Op: nir.OpReturn,
						Value: &nir.Expr{
							Op:    nir.OpConcat,
							Left:  &nir.Expr{Op: nir.OpCall, Function: "greeting"},
							Right: str(" world"),
						},
					},
				},
			},
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{Op: nir.OpLet, Name: "a", Value: &nir.Expr{Op: nir.OpCall, Function: "greeting"}},
					{Op: nir.OpLet, Name: "b", Value: str("hello")},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpLocal, Name: "a"}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpCall, Function: "empty"}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpCall, Function: "nested"}},
					{Op: nir.OpPrint, Value: &nir.Expr{Op: nir.OpCompare, Operator: "===", Left: &nir.Expr{Op: nir.OpLocal, Name: "a"}, Right: &nir.Expr{Op: nir.OpLocal, Name: "b"}}},
					{Op: nir.OpReturn},
				},
			},
		},
	}

	cSrc, err := EmitC99(mod)
	if err != nil {
		t.Fatalf("EmitC99 failed: %v", err)
	}

	// 1. 不允许生成函数体块级 compound literal `(const uint16_t[])`
	if strings.Contains(cSrc, "(const uint16_t[])") {
		t.Fatalf("生成的 C99 代码仍包含块级 compound literal 字符串字面量，存在悬空指针风险")
	}
	// 2. 相同字面量 "hello" 应去重为单个文件级 static const 符号
	if got := strings.Count(cSrc, "static const uint16_t tynel_str_lit_"); got != 2 {
		t.Fatalf("期望 2 个去重后的文件级字符串常量（\"hello\" 与 \" world\"），实际 %d 个", got)
	}

	ccPath, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("找不到本机 C 编译器 cc")
	}
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "str_lifetime.c")
	if err := os.WriteFile(srcFile, []byte(cSrc), 0o600); err != nil {
		t.Fatalf("写入临时 C 文件失败：%v", err)
	}

	wantOut := "hello\n\nhello world\ntrue\n"

	// 3. 在 -O0 与 -O2 以及 AddressSanitizer（含 stack-use-after-return 检测）下均应运行正确
	modes := []struct {
		name  string
		flags []string
		env   []string
	}{
		{name: "O0", flags: []string{"-std=c99", "-O0"}},
		{name: "O2", flags: []string{"-std=c99", "-O2"}},
		{
			name:  "ASan",
			flags: []string{"-std=c99", "-O0", "-fsanitize=address", "-fno-omit-frame-pointer"},
			env:   []string{"ASAN_OPTIONS=detect_stack_use_after_return=1"},
		},
	}

	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && m.name == "ASan" {
				t.Skip("Windows MinGW 工具链未提供 libasan")
			}
			bin := filepath.Join(dir, "app_"+m.name)
			args := append(append([]string{}, m.flags...), "-o", bin, srcFile, "-lm")
			if out, err := exec.Command(ccPath, args...).CombinedOutput(); err != nil {
				t.Fatalf("cc %v 编译失败：%v\n%s", m.flags, err, out)
			}
			cmd := exec.Command(bin)
			if len(m.env) > 0 {
				cmd.Env = append(os.Environ(), m.env...)
			}
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			if err := cmd.Run(); err != nil {
				t.Fatalf("运行失败（%s）：%v\nstderr=%s", m.name, err, stderr.String())
			}
			if stdout.String() != wantOut {
				t.Fatalf("%s stdout = %q, want %q", m.name, stdout.String(), wantOut)
			}
		})
	}
}
