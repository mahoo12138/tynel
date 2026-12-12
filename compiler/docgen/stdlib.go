package docgen

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

// BuildStdlib 从 compiler/stdlib 与 compiler/natives 构建全部内置标准库或单个 @tynel/* 模块文档。
func BuildStdlib(specifier string) (Document, error) {
	var targetMods []*stdlib.Module
	title := "Tynel 标准库 API 参考"
	if specifier == "" {
		targetMods = stdlib.Modules()
	} else {
		mod, ok := stdlib.Lookup(specifier)
		if !ok {
			all := stdlib.Modules()
			names := make([]string, 0, len(all))
			for _, m := range all {
				names = append(names, m.Specifier)
			}
			return Document{}, diagnostic.New(diagnostic.Source, "doc.unknown-stdlib",
				"未知的内置标准库模块 %q；可用模块：%s", specifier, strings.Join(names, ", "))
		}
		targetMods = []*stdlib.Module{mod}
		title = "Tynel 标准库模块 " + mod.Specifier
	}

	doc := Document{
		SchemaVersion: SchemaVersion,
		Kind:          "stdlib",
		Title:         title,
		StdlibVersion: stdlib.VersionString(),
		NativeABI:     natives.VersionString(),
		Digest:        stdlib.Digest(),
		Modules:       make([]Module, 0, len(targetMods)),
	}
	for _, mod := range targetMods {
		doc.Modules = append(doc.Modules, extractStdlibModule(mod))
	}
	Finalize(&doc)
	return doc, nil
}

func extractStdlibModule(mod *stdlib.Module) Module {
	decls := parseStdlibDecls(string(mod.Declaration))
	exportNames := make([]string, 0, len(mod.Exports))
	for name := range mod.Exports {
		exportNames = append(exportNames, name)
	}
	sort.Strings(exportNames)

	symbols := make([]Symbol, 0, len(exportNames))
	for _, name := range exportNames {
		exp := mod.Exports[name]
		parsed := decls[name]

		switch exp.Kind {
		case stdlib.ExportNative:
			binding, _ := natives.Lookup(exp.NativeID)
			sig := parsed.signature
			if sig == "" {
				sig = fmt.Sprintf("export declare function %s(): unknown", name)
			}
			symbols = append(symbols, Symbol{
				Name:       name,
				Kind:       KindFunction,
				Signature:  sig,
				Summary:    binding.Doc,
				TypeParams: parsed.typeParams,
				Params:     parsed.params,
				Returns:    parsed.returns,
				NativeID:   binding.ID,
				Effect:     string(binding.Effect),
				Targets:    append([]string(nil), binding.Targets...),
			})

		case stdlib.ExportConstant:
			constVal := formatStdlibConstValue(exp)
			sig := parsed.signature
			if sig == "" {
				sig = fmt.Sprintf("export declare const %s: %s", name, exp.TypeKind)
			}
			symbols = append(symbols, Symbol{
				Name:       name,
				Kind:       KindConstant,
				Signature:  sig,
				Summary:    stdlibConstSummary(mod.Specifier, name, constVal),
				ValueType:  parsed.valueType,
				ConstValue: constVal,
			})

		case stdlib.ExportType:
			var sig string
			if mod.Specifier == "@tynel/collections" && name == "List" {
				sig = "export interface List<T>"
			} else if mod.Specifier == "@tynel/text" && name == "StringBuilder" {
				sig = "export interface StringBuilder"
			} else if mod.Specifier == "@tynel/bytes" && name == "Bytes" {
				sig = "export interface Bytes"
			} else if mod.Specifier == "@tynel/json" && name == "JsonValue" {
				sig = "export type JsonValue = JsonNull | JsonBool | JsonNumber | JsonString | JsonArray | JsonObject"
			} else {
				sig = buildStdlibInterfaceSignature(name, parsed.typeParams, parsed.fields)
			}
			fields := append([]FieldDoc(nil), parsed.fields...)
			if meta, ok := stdlibTypeFieldDocs[mod.Specifier+"#"+name]; ok {
				for i := range fields {
					if desc, has := meta[fields[i].Name]; has {
						fields[i].Description = desc
					}
				}
			}
			symbols = append(symbols, Symbol{
				Name:       name,
				Kind:       KindInterface,
				Signature:  sig,
				Summary:    stdlibTypeSummary(mod.Specifier, name),
				TypeParams: parsed.typeParams,
				Fields:     fields,
				TypeOnly:   true,
			})
		}
	}

	summary := stdlibModuleSummaries[mod.Specifier]
	if summary == "" {
		summary = firstLeadingCommentLine(string(mod.Declaration))
	}
	return Module{
		Name:    mod.Specifier,
		Kind:    "stdlib",
		Summary: summary,
		SHA256:  mod.SHA256,
		Symbols: symbols,
	}
}

type parsedStdlibDecl struct {
	signature  string
	typeParams []string
	params     []ParamDoc
	returns    string
	valueType  string
	fields     []FieldDoc
}

func parseStdlibDecls(src string) map[string]parsedStdlibDecl {
	out := make(map[string]parsedStdlibDecl)
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")

	for i := 0; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "export declare const ") {
			rest := strings.TrimPrefix(trimmed, "export declare const ")
			rest = strings.TrimSuffix(rest, ";")
			if colon := strings.IndexByte(rest, ':'); colon > 0 {
				name := strings.TrimSpace(rest[:colon])
				valType := strings.TrimSpace(rest[colon+1:])
				out[name] = parsedStdlibDecl{
					signature: fmt.Sprintf("export declare const %s: %s", name, valType),
					valueType: valType,
				}
			}
			continue
		}

		if strings.HasPrefix(trimmed, "export declare function ") {
			rest := strings.TrimPrefix(trimmed, "export declare function ")
			rest = strings.TrimSuffix(rest, ";")
			openParen := strings.IndexByte(rest, '(')
			closeParen := -1
			if openParen >= 0 {
				closeParen = matchParen(rest, openParen)
			}
			if openParen > 0 && closeParen > openParen {
				namePart := strings.TrimSpace(rest[:openParen])
				name := namePart
				var typeParams []string
				if lt := strings.IndexByte(namePart, '<'); lt >= 0 {
					name = strings.TrimSpace(namePart[:lt])
					typeParams = extractHeaderTypeParams(namePart)
				}
				rawParams := rest[openParen+1 : closeParen]
				params := parseParamList(rawParams)
				retType := "void"
				afterParen := strings.TrimSpace(rest[closeParen+1:])
				if strings.HasPrefix(afterParen, ":") {
					retType = strings.TrimSpace(afterParen[1:])
				}
				out[name] = parsedStdlibDecl{
					signature:  "export declare function " + rest,
					typeParams: typeParams,
					params:     params,
					returns:    retType,
				}
			}
			continue
		}

		if strings.HasPrefix(trimmed, "export interface ") {
			rest := strings.TrimPrefix(trimmed, "export interface ")
			openBrace := strings.IndexByte(rest, '{')
			if openBrace < 0 {
				continue
			}
			namePart := strings.TrimSpace(rest[:openBrace])
			name := namePart
			var typeParams []string
			if lt := strings.IndexByte(namePart, '<'); lt >= 0 {
				name = strings.TrimSpace(namePart[:lt])
				typeParams = extractHeaderTypeParams(namePart)
			}
			var fields []FieldDoc
			for j := i + 1; j < len(lines); j++ {
				line := strings.TrimSpace(lines[j])
				if strings.HasPrefix(line, "}") {
					i = j
					break
				}
				if line == "" || strings.HasPrefix(line, "//") {
					continue
				}
				line = strings.TrimSuffix(line, ";")
				readonly := false
				if strings.HasPrefix(line, "readonly ") {
					readonly = true
					line = strings.TrimSpace(strings.TrimPrefix(line, "readonly "))
				}
				if strings.HasPrefix(line, "[") {
					continue
				}
				colon := strings.IndexByte(line, ':')
				if colon <= 0 {
					continue
				}
				fName := strings.TrimSpace(line[:colon])
				optional := strings.HasSuffix(fName, "?")
				fName = strings.TrimSuffix(fName, "?")
				fType := strings.TrimSpace(line[colon+1:])
				fields = append(fields, FieldDoc{
					Name:     fName,
					Type:     fType,
					Readonly: readonly,
					Optional: optional,
				})
			}
			out[name] = parsedStdlibDecl{
				typeParams: typeParams,
				fields:     fields,
			}
		}
	}
	return out
}

func parseParamList(raw string) []ParamDoc {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	items := splitTopLevel(raw, ',')
	params := make([]ParamDoc, 0, len(items))
	for _, item := range items {
		part := strings.TrimSpace(item)
		if part == "" {
			continue
		}
		colon := indexTopLevel(part, ':')
		if colon <= 0 {
			params = append(params, ParamDoc{Name: part, Type: "unknown"})
			continue
		}
		pName := strings.TrimSpace(part[:colon])
		optional := strings.HasSuffix(pName, "?")
		pName = strings.TrimSuffix(pName, "?")
		pType := strings.TrimSpace(part[colon+1:])
		params = append(params, ParamDoc{
			Name:     pName,
			Type:     pType,
			Optional: optional,
		})
	}
	return params
}

func matchParen(s string, openIdx int) int {
	depth := 0
	for i := openIdx; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// splitTopLevel 在括号与尖括号深度为 0 时按分隔符拆分字符串。
func splitTopLevel(s string, sep byte) []string {
	var parts []string
	paren, angle, brace, bracket := 0, 0, 0, 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case '<':
			angle++
		case '>':
			if i > 0 && s[i-1] == '=' {
				// 跳过箭头函数 `=>` 的 `>`
			} else if angle > 0 {
				angle--
			}
		case '{':
			brace++
		case '}':
			if brace > 0 {
				brace--
			}
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		default:
			if s[i] == sep && paren == 0 && angle == 0 && brace == 0 && bracket == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func indexTopLevel(s string, target byte) int {
	paren, angle, brace, bracket := 0, 0, 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case '<':
			angle++
		case '>':
			if i > 0 && s[i-1] == '=' {
			} else if angle > 0 {
				angle--
			}
		case '{':
			brace++
		case '}':
			if brace > 0 {
				brace--
			}
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		}
		if s[i] == target && paren == 0 && angle == 0 && brace == 0 && bracket == 0 {
			return i
		}
	}
	return -1
}

func buildStdlibInterfaceSignature(name string, typeParams []string, fields []FieldDoc) string {
	head := fmt.Sprintf("export interface %s%s", name, formatTypeParams(typeParams))
	if len(fields) == 0 {
		return head + " {}"
	}
	var sb strings.Builder
	sb.WriteString(head)
	sb.WriteString(" {\n")
	for _, f := range fields {
		sb.WriteString("  ")
		if f.Readonly {
			sb.WriteString("readonly ")
		}
		sb.WriteString(f.Name)
		if f.Optional {
			sb.WriteString("?")
		}
		sb.WriteString(": ")
		sb.WriteString(f.Type)
		sb.WriteString(";\n")
	}
	sb.WriteByte('}')
	return sb.String()
}

func formatStdlibConstValue(exp stdlib.Export) string {
	if exp.StringValue != "" {
		return strconv.Quote(exp.StringValue)
	}
	if strings.HasPrefix(exp.Bits, "0x") {
		if bits, err := strconv.ParseUint(strings.TrimPrefix(exp.Bits, "0x"), 16, 64); err == nil {
			val := math.Float64frombits(bits)
			return strconv.FormatFloat(val, 'g', -1, 64)
		}
	}
	return exp.Bits
}

func firstLeadingCommentLine(src string) string {
	for _, line := range strings.Split(src, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "//") {
			return strings.TrimSpace(strings.TrimPrefix(t, "//"))
		}
		if t != "" {
			break
		}
	}
	return ""
}

func stdlibConstSummary(spec, name, val string) string {
	if m, ok := stdlibConstSummaries[spec+"#"+name]; ok {
		return m
	}
	return fmt.Sprintf("编译期常量，值为 %s", val)
}

func stdlibTypeSummary(spec, name string) string {
	if m, ok := stdlibTypeSummaries[spec+"#"+name]; ok {
		return m
	}
	return "标准库导出只读类型契约"
}

var stdlibModuleSummaries = map[string]string{
	"@tynel/app":         "零 cgo 原生桌面应用与窗口系统底座（Tier 1: darwin/arm64 AppKit/CFRunLoop/CADisplayLink，含无头确定性后端）。",
	"@tynel/async":       "不暴露 goroutine 或 Go channel 的受控异步调度、超时、取消令牌、Deferred<T> 与受限并发原语。",
	"@tynel/gfx":         "零 cgo 原生 GPU 批处理渲染与紧凑 Display List 协议（Tier 1: darwin/arm64 Metal + CPU 参考光栅器）。",
	"@tynel/font":        "零 cgo 原生文本排版、CoreText 系统字体回退、UTF-16 光标/选区计算与双格式字形图集（Tier 1: darwin/arm64）。",
	"@tynel/bytes":       "GC 可见可变字节缓冲 Bytes 及 UTF-8/Hex/U32 二进制编解码原语。",
	"@tynel/collections": "动态可变引用列表 List<T> 与不可变同质数组辅助操作集合。",
	"@tynel/crypto":      "纯 Go 实现的 SHA-256 摘要计算原语（零 CGO，全目标可用）。",
	"@tynel/encoding":    "纯 Go 编解码标准库：Base64（标准/URL-safe）、Hex、UTF-8、RFC 3986 Percent 与 QueryString 原语。",
	"@tynel/regex":       "基于 RE2 语义的线性时间正则表达式引擎，零灾难性回溯（ReDoS），返回 UTF-16 码元偏移。",
	"@tynel/net":         "纯 Go 异步网络标准库：DNS 解析、TCP 监听与连接、TLS 客户端握手及后续 HTTP 协议支持。",
	"@tynel/fs":          "显式结果编码的 UTF-8 文件与目录系统操作接口（失败通过 FsStatus / FsResult 返回而不抛异常）。",
	"@tynel/io":          "UTF-8 标准输出与标准错误流写入原语。",
	"@tynel/json":        "零反射、严格 RFC 8259 的 JSON 判别联合 AST 解析与确定性序列化原语。",
	"@tynel/math":        "IEEE 754 binary64 数学常量与初等数学函数契约。",
	"@tynel/path":        "纯词法 POSIX 路径规范化、拼接、拆解与相对路径计算。",
	"@tynel/process":     "读取用户命令行参数与受控进程退出码原语。",
	"@tynel/sync":        "纯 Go 并发通信与同步标准库：类型安全通道 Channel<T>、零 reflect 多路选择 Select、Mutex/RWMutex/WaitGroup/Once/Semaphore/Cond 与顺序一致原子原语 AtomicInt/AtomicBool。",
	"@tynel/test":        "原生测试运行器使用的类型安全断言原语（失败以专用退出码 7 终止用例）。",
	"@tynel/text":        "按 ECMA-262 UTF-16 code unit 语义实现的字符串切片、查找与修剪原语。",
	"@tynel/time":        "单调时钟、Unix 时间戳及 [0000..9999] 公历 UTC 与 ISO-8601 解析/格式化原语。",
}

var stdlibConstSummaries = map[string]string{
	"@tynel/math#PI":         "圆周率 π 的 IEEE 754 binary64 近似值。",
	"@tynel/math#E":          "自然对数底数 e 的 IEEE 754 binary64 近似值。",
	"@tynel/math#LN2":        "2 的自然对数 ln(2)。",
	"@tynel/math#LN10":       "10 的自然对数 ln(10)。",
	"@tynel/math#LOG2E":      "以 2 为底 e 的对数 log2(e)。",
	"@tynel/math#LOG10E":     "以 10 为底 e 的对数 log10(e)。",
	"@tynel/math#SQRT1_2":    "1/2 的平方根 sqrt(0.5)。",
	"@tynel/math#SQRT2":      "2 的平方根 sqrt(2)。",
	"@tynel/path#SEP":        "POSIX 路径段分隔符（\"/\"）。",
	"@tynel/path#DELIMITER":  "POSIX PATH 环境变量列表分隔符（\":\"）。",
	"@tynel/time#MILLISECOND": "1 毫秒对应的毫秒数常量（1）。",
	"@tynel/time#SECOND":     "1 秒对应的毫秒数常量（1000）。",
	"@tynel/time#MINUTE":     "1 分钟对应的毫秒数常量（60000）。",
	"@tynel/time#HOUR":       "1 小时对应的毫秒数常量（3600000）。",
	"@tynel/time#DAY":        "1 天（24 小时）对应的毫秒数常量（86400000）。",
}

var stdlibTypeSummaries = map[string]string{
	"@tynel/async#CancellationSource": "受控协作式取消源，用于派生只读取消令牌并幂等触发取消。",
	"@tynel/async#CancellationToken":  "只读协作式取消令牌，供异步任务查询取消状态与原因。",
	"@tynel/async#Deferred":           "类型安全的显式延迟落定容器，持有可由外部 resolve/reject 的 Promise<T>。",
	"@tynel/async#Task":               "独立可取消、可等待落定的异步任务句柄。",
	"@tynel/async#TaskGroup":          "支持有界并发与 fail-fast 取消传播的结构化并发任务组句柄。",
	"@tynel/async#Timer":              "可停止、可重置的一次性异步定时器句柄。",
	"@tynel/async#Ticker":             "可停止的异步周期触发器句柄。",
	"@tynel/async#RuntimeStats":       "运行时活跃并发任务数、逻辑 CPU 数、GC 次数与堆内存统计快照。",
	"@tynel/sync#Channel":             "类型安全的有界或无缓冲异步通道句柄。",
	"@tynel/sync#ChannelRecv":         "通道接收结果对象（显式区分成功值、空与已关闭状态）。",
	"@tynel/sync#SelectCase":          "异构通道多路选择分支句柄（配合 selectRecv/selectSend/selectTimeout 与 selectWait/selectTry 使用）。",
	"@tynel/sync#Mutex":               "FIFO 异步互斥锁句柄（未锁定时解锁抛受控 Error）。",
	"@tynel/sync#RWMutex":             "写者优先的异步读写锁句柄。",
	"@tynel/sync#WaitGroup":           "异步并发任务计数等待组句柄。",
	"@tynel/sync#Once":                "并发安全的单次执行控制句柄。",
	"@tynel/sync#Semaphore":           "带容量上限的加权 FIFO 计数信号量句柄。",
	"@tynel/sync#Cond":                "绑定至 Mutex 的异步条件变量句柄。",
	"@tynel/sync#AtomicInt":           "顺序一致的安全整数（±(2^53-1)）无锁原子变量句柄。",
	"@tynel/sync#AtomicBool":          "顺序一致的布尔无锁原子变量句柄。",
	"@tynel/bytes#Bytes":        "带独立引用身份的 GC 可见可变字节缓冲（仅存在于编译器类型空间，通过 bytes* 原语操作）。",
	"@tynel/bytes#BytesResult":  "带泛型返回值与显式错误描述的字节编解码结果对象。",
	"@tynel/collections#List":   "带独立引用身份的可变容量泛型动态列表（仅存在于编译器类型空间，通过列表原语操作）。",
	"@tynel/encoding#EncodingResult": "带泛型返回值与显式错误描述的编解码结果对象。",
	"@tynel/encoding#QueryEntry":     "URL 查询字符串解析与序列化使用的有序键值对。",
	"@tynel/regex#Regex":             "编译后的不可变线性时间正则表达式句柄。",
	"@tynel/regex#RegexResult":       "带泛型返回值与显式错误描述的正则编译结果对象。",
	"@tynel/regex#RegexMatch":        "包含匹配状态、文本、UTF-16 起止偏移与捕获组数组的匹配结果对象。",
	"@tynel/net#TcpListener":         "异步 TCP 监听器不可变句柄（含绑定地址）。",
	"@tynel/net#TcpConn":             "异步 TCP/TLS 连接不可变句柄（含本端与远端地址）。",
	"@tynel/net#NetResult":           "带泛型返回值与显式错误描述的网络操作结果对象。",
	"@tynel/net#NetStatus":           "无返回值的网络操作状态对象。",
	"@tynel/net#NetReadResult":       "异步连接读取结果对象（显式区分 EOF 与错误）。",
	"@tynel/net#HttpHeader":          "HTTP 请求或响应头部键值对。",
	"@tynel/net#HttpRequestOptions":  "通用异步 HTTP 请求参数对象。",
	"@tynel/net#HttpResponse":        "异步 HTTP 客户端响应对象（含状态码、有序头部与正文）。",
	"@tynel/net#HttpServerRequest":   "异步 HTTP 服务端入站请求对象。",
	"@tynel/net#HttpServerResponse":  "异步 HTTP 服务端响应对象。",
	"@tynel/net#HttpServer":          "异步 HTTP 服务器不可变句柄（含绑定地址）。",
	"@tynel/path#ParsedPath":    "POSIX 路径拆解结果对象。",
	"@tynel/fs#FsStatus":        "无返回值文件系统操作的显式成功/错误状态对象。",
	"@tynel/fs#FsStat":          "文件或目录的基础元数据快照。",
	"@tynel/fs#FsResult":        "带泛型返回值与显式错误码的文件系统操作结果对象。",
	"@tynel/json#JsonNull":      "JSON null 判别分支（kind === \"null\"）。",
	"@tynel/json#JsonBool":      "JSON boolean 判别分支（kind === \"boolean\"）。",
	"@tynel/json#JsonNumber":    "JSON number 判别分支（kind === \"number\"）。",
	"@tynel/json#JsonString":    "JSON string 判别分支（kind === \"string\"）。",
	"@tynel/json#JsonArray":     "JSON array 判别分支（kind === \"array\"，持有 List<JsonValue>）。",
	"@tynel/json#JsonObject":    "JSON object 判别分支（kind === \"object\"，持有 Map<string, JsonValue>）。",
	"@tynel/json#JsonValue":     "严格类型化的 JSON 6 成员判别联合 AST 类型。",
	"@tynel/json#JsonResult":    "带泛型返回值与精确偏移/行列错误诊断的 JSON 解析与序列化结果对象。",
	"@tynel/text#StringBuilder": "带独立引用身份的可变 UTF-16 字符串构造器（仅存在于编译器类型空间，通过 sb* 原语操作）。",
	"@tynel/text#TextResult":    "带泛型返回值与显式错误描述的文本解析与偏移映射结果对象。",
	"@tynel/time#UtcDateTime":   "公历 UTC 日期时间分量分解结果。",
	"@tynel/time#TimeResult":    "带泛型返回值与显式错误描述的时间解析/格式化结果对象。",
}

var stdlibTypeFieldDocs = map[string]map[string]string{
	"@tynel/path#ParsedPath": {
		"root": "根路径前缀（绝对路径为 \"/\"，相对路径为空串）",
		"dir":  "不含末段文件名的所在目录路径",
		"base": "含扩展名的末段文件名",
		"ext":  "含前导点号的扩展名",
		"name": "不含扩展名的文件名",
	},
	"@tynel/fs#FsStatus": {
		"ok":    "操作是否成功",
		"code":  "稳定错误分类码（成功时为空串）",
		"error": "人类可读错误描述（成功时为空串）",
	},
	"@tynel/fs#FsStat": {
		"isFile": "是否为普通文件",
		"isDir":  "是否为目录",
		"size":   "文件大小（字节）",
	},
	"@tynel/fs#FsResult": {
		"ok":    "操作是否成功",
		"value": "成功时的结果值（失败时为零值）",
		"code":  "稳定错误分类码（成功时为空串）",
		"error": "人类可读错误描述（成功时为空串）",
	},
	"@tynel/time#UtcDateTime": {
		"year":        "公历年份（0..9999）",
		"month":       "月份（1..12）",
		"day":         "日期（1..31）",
		"hour":        "小时（0..23）",
		"minute":      "分钟（0..59）",
		"second":      "秒（0..59）",
		"millisecond": "毫秒（0..999）",
		"weekday":     "星期（0 表示星期日，6 表示星期六）",
	},
	"@tynel/bytes#BytesResult": {
		"ok":    "操作是否成功",
		"value": "成功时的结果值",
		"error": "失败时的错误原因（成功时为空串）",
	},
	"@tynel/text#TextResult": {
		"ok":    "操作是否成功",
		"value": "成功时的结果值",
		"error": "失败时的错误原因（成功时为空串）",
	},
	"@tynel/time#TimeResult": {
		"ok":    "操作是否成功",
		"value": "成功时的结果值",
		"error": "失败时的错误原因（成功时为空串）",
	},
}
