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

	// 消除 ABI 包装后缀与 try/catch/finally 内部闭包生成的 .funcN 后缀以便统一归类。
	base := sym
	for _, suffix := range []string{".abi0", ".abiinternal"} {
		base = strings.TrimSuffix(base, suffix)
	}
	base = stripClosureFuncSuffix(base)

	switch {
	case base == "main.__init":
		return "<module-init>", KindUser
	case base == "main._tynel_entry_main":
		return "main", KindUser
	case strings.HasPrefix(base, "main.m"):
		if name, ok := trimModulePrefix(strings.TrimPrefix(base, "main.m")); ok {
			if clsName, ok := formatClassSymbol(name); ok {
				return clsName, KindUser
			}
			return name, KindUser
		}
	}

	if strings.HasPrefix(base, "main.tynel") ||
		strings.HasPrefix(base, "main._tynel_coll_") ||
		strings.HasPrefix(base, "main._tynel_obj_") ||
		strings.HasPrefix(base, "main._tynel_json_") ||
		strings.HasPrefix(base, "main._tynel_opt_") ||
		strings.HasPrefix(base, "main._tynel_err_") ||
		strings.Contains(base, "github.com/Mahoo12138/tynel/runtime/") {
		return sym, KindTynelRuntime
	}

	if strings.HasPrefix(base, "main.") {
		rest := strings.TrimPrefix(base, "main.")
		// 过滤 Go 包初始化任务、类型描述符、汇编符号及明确来自 .go 支持文件的包装。
		if rest == "init" || strings.HasPrefix(rest, ".") || strings.HasPrefix(rest, "type:") || strings.HasPrefix(rest, "go:") {
			return sym, KindGoRuntime
		}
		if clsName, ok := formatClassSymbol(rest); ok {
			return clsName, KindUser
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

func stripClosureFuncSuffix(s string) string {
	for {
		idx := strings.LastIndex(s, ".func")
		if idx <= 0 {
			return s
		}
		suffix := s[idx+5:]
		if suffix == "" {
			return s
		}
		allDigits := true
		for i := 0; i < len(suffix); i++ {
			if suffix[i] < '0' || suffix[i] > '9' {
				allDigits = false
				break
			}
		}
		if !allDigits {
			return s
		}
		s = s[:idx]
	}
}

// formatClassSymbol 将 Stage 7 类合成符号 `$cls$<id>$<ClassName>$...` 还原为可读的 TypeScript 成员名。
func formatClassSymbol(name string) (string, bool) {
	if !strings.HasPrefix(name, "$cls$") {
		return "", false
	}
	parts := strings.Split(strings.TrimPrefix(name, "$cls$"), "$")
	if len(parts) < 3 || parts[1] == "" {
		return "", false
	}
	className := parts[1]
	switch parts[2] {
	case "ctor", "init":
		return className + ".constructor", true
	case "static", "vcall":
		if len(parts) >= 4 && parts[3] != "" {
			return className + "." + parts[3], true
		}
		return className, true
	default:
		return className + "." + parts[2], true
	}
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
