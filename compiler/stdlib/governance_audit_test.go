package stdlib

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/natives"
)

// TestS143StdlibStabilityAndZeroGoLeakage 审计 tynel-stdlib/1 全部 16 个内置模块的
// 版本标识、确定性摘要、Native ABI 绑定完整性，并确保所有公共 .d.ts 声明零 Go 内部类型泄漏。
func TestS143StdlibStabilityAndZeroGoLeakage(t *testing.T) {
	if got := VersionString(); got != "tynel-stdlib/1" {
		t.Fatalf("Stdlib VersionString = %q, want tynel-stdlib/1", got)
	}

	d1, d2 := Digest(), Digest()
	if len(d1) != 64 || d1 != d2 {
		t.Fatalf("Stdlib Digest 非确定性或长度非法：%q vs %q", d1, d2)
	}

	nd1, nd2 := natives.Digest(), natives.Digest()
	if len(nd1) != 64 || nd1 != nd2 {
		t.Fatalf("Native ABI Digest 非确定性或长度非法：%q vs %q", nd1, nd2)
	}

	enc1, err := Encode()
	if err != nil {
		t.Fatalf("Encode 失败：%v", err)
	}
	enc2, err := Encode()
	if err != nil {
		t.Fatalf("二次 Encode 失败：%v", err)
	}
	if !bytes.Equal(enc1, enc2) {
		t.Fatalf("Stdlib 契约编码非确定性")
	}

	mods := Modules()
	if len(mods) != 17 {
		t.Fatalf("期望 17 个内置标准库模块，实际 %d", len(mods))
	}

	forbiddenGoTokens := []string{
		"io.Reader",
		"io.Writer",
		"os.File",
		"context.Context",
		"goroutine",
		"interface{}",
		"go.runtime",
		"syscall.",
		"chan ",
	}

	seen := make(map[string]bool, len(mods))
	for _, mod := range mods {
		if !strings.HasPrefix(mod.Specifier, "@tynel/") {
			t.Errorf("标准库模块 %q 未使用 @tynel/ 命名空间", mod.Specifier)
		}
		if seen[mod.Specifier] {
			t.Errorf("重复的标准库模块声明：%q", mod.Specifier)
		}
		seen[mod.Specifier] = true

		if len(mod.SHA256) != 64 {
			t.Errorf("模块 %q 缺少合法 SHA-256 摘要：%q", mod.Specifier, mod.SHA256)
		}
		decl := string(mod.Declaration)
		for _, tok := range forbiddenGoTokens {
			if strings.Contains(decl, tok) {
				t.Errorf("模块 %q 的公共声明泄漏了 Go 内部概念 %q", mod.Specifier, tok)
			}
		}

		for _, exp := range mod.Exports {
			if exp.Kind == ExportNative {
				if exp.NativeID == "" {
					t.Errorf("模块 %q 导出 %q 缺少 NativeID", mod.Specifier, exp.Name)
					continue
				}
				if _, ok := natives.Lookup(exp.NativeID); !ok {
					t.Errorf("模块 %q 导出 %q 引用了未注册的 NativeID %q", mod.Specifier, exp.Name, exp.NativeID)
				}
			}
		}
	}
}
