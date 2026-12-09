package stdlib

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/natives"
)

// TestStage24PublicAPIContractAudit 门禁标准库公共 API 契约（Stage 24.6）：
// 1. 17 个 @tynel/* 模块、15 项常量、333 项 Native ABI v1 绑定与 60 项公共类型完整注册；
// 2. 每个模块声明文件零 Go 内部类型泄漏；
// 3. docs/stdlib/api-contracts.md 覆盖全部模块，防止文档与代码漂移。
func TestStage24PublicAPIContractAudit(t *testing.T) {
	mods := Modules()
	if len(mods) != 17 {
		t.Fatalf("标准库模块数 = %d，期望 17", len(mods))
	}

	contractPath := filepath.Join("..", "..", "docs", "stdlib", "api-contracts.md")
	contractBytes, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatalf("读取标准库 API 契约文档 %s 失败：%v", contractPath, err)
	}
	contractDoc := string(contractBytes)

	forbiddenLeaks := []string{
		"interface{}",
		"unsafe.Pointer",
		"uintptr",
		"sync.Mutex",
		"context.Context",
	}

	totalNatives := 0
	totalConstants := 0
	totalTypes := 0
	for _, m := range mods {
		if !strings.Contains(contractDoc, "`"+m.Specifier+"`") {
			t.Errorf("docs/stdlib/api-contracts.md 未登记标准库模块 %s", m.Specifier)
		}
		decl := strings.TrimSpace(string(m.Declaration))
		if decl == "" {
			t.Errorf("模块 %s 缺少公共 .d.ts 声明", m.Specifier)
		}
		for _, leak := range forbiddenLeaks {
			if strings.Contains(decl, leak) {
				t.Errorf("模块 %s 的 .d.ts 泄漏了宿主内部类型 %q", m.Specifier, leak)
			}
		}
		for _, exp := range m.Exports {
			switch exp.Kind {
			case ExportNative:
				totalNatives++
				if _, ok := natives.Lookup(exp.NativeID); !ok {
					t.Errorf("模块 %s 导出 %s 引用了未注册的 NativeID %q", m.Specifier, exp.Name, exp.NativeID)
				}
			case ExportConstant:
				totalConstants++
			case ExportType:
				totalTypes++
			}
		}
	}
	if totalNatives != 333 {
		t.Fatalf("标准库 Native ABI 绑定总数 = %d，期望 333", totalNatives)
	}
	if totalConstants != 15 {
		t.Fatalf("标准库编译期常量总数 = %d，期望 15", totalConstants)
	}
	if totalTypes != 60 {
		t.Fatalf("标准库公共导出类型总数 = %d，期望 60", totalTypes)
	}
}
