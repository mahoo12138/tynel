// Package debuginfo 提供纯 Go、零第三方依赖的原生产物（Mach-O / ELF / PE）调试信息分析、
// DWARF 源码行与符号检查、崩溃调用栈还原及最小 DAP（Debug Adapter Protocol）服务。
package debuginfo

import "strings"

// SymbolKind 区分可执行文件中符号的所属层级。
type SymbolKind string

const (
	KindUser         SymbolKind = "user"
	KindTynelRuntime SymbolKind = "runtime"
	KindGoRuntime    SymbolKind = "go-runtime"
)

// ClassifySymbol 将底层 Go / 链接器符号名与可选源码文件名归类为 user / runtime / go-runtime，
// 并还原面向 TypeScript 开发者的可读函数名。
func ClassifySymbol(symbol, file string) (tynelName string, kind SymbolKind) {
	sym := strings.TrimSpace(symbol)
	cleanFile := strings.ReplaceAll(strings.TrimSpace(file), "\\", "/")

	// 消除 ABI 包装后缀以便统一归类。
	base := sym
	for _, suffix := range []string{".abi0", ".abiinternal"} {
		base = strings.TrimSuffix(base, suffix)
	}

	switch {
	case base == "main.__init":
		return "<module-init>", KindUser
	case base == "main._tynel_entry_main":
		return "main", KindUser
	case strings.HasPrefix(base, "main.m"):
		if name, ok := trimModulePrefix(strings.TrimPrefix(base, "main.m")); ok {
			return name, KindUser
		}
	}

	if strings.HasPrefix(base, "main.tynel") ||
		strings.Contains(base, "github.com/Mahoo12138/tynel/runtime/") {
		return sym, KindTynelRuntime
	}

	if strings.HasPrefix(base, "main.") {
		rest := strings.TrimPrefix(base, "main.")
		// 过滤 Go 包初始化任务、类型描述符、汇编符号及明确来自 .go 支持文件的包装。
		if rest == "init" || strings.HasPrefix(rest, ".") || strings.HasPrefix(rest, "type:") || strings.HasPrefix(rest, "go:") {
			return sym, KindGoRuntime
		}
		if strings.HasSuffix(cleanFile, ".go") && !strings.HasSuffix(cleanFile, ".ts") {
			if strings.Contains(cleanFile, "bridge/go/support/") {
				return sym, KindTynelRuntime
			}
			return sym, KindGoRuntime
		}
		if rest == "main" {
			// 纯 .ts 源码直接定义的 main 或单文件 NIR 入口属于用户层；来自支持文件的包装归运行时。
			if cleanFile == "" || strings.HasSuffix(cleanFile, ".ts") {
				return "main", KindUser
			}
			return sym, KindGoRuntime
		}
		return rest, KindUser
	}

	return sym, KindGoRuntime
}

func trimModulePrefix(afterM string) (string, bool) {
	idx := strings.IndexByte(afterM, '$')
	if idx <= 0 {
		return "", false
	}
	for i := 0; i < idx; i++ {
		if afterM[i] < '0' || afterM[i] > '9' {
			return "", false
		}
	}
	name := afterM[idx+1:]
	if name == "" {
		return "", false
	}
	return name, true
}
