// Package stdlib 定义 Tynel 内置标准库（@tynel/*）的公共声明与导出映射。
//
// 它独立于项目文件根目录，由编译器随自身分发：前端借助这里的虚拟 .d.ts
// 声明进行完整 TypeScript 类型检查，依赖图、能力检查与降低阶段据此识别并绑定
// 编译期常量与 Native ABI 原语。
package stdlib

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/natives"
)

const (
	// Prefix 是全部编译器内置标准库模块说明符的保留前缀。
	Prefix = "@tynel/"
	// Name 是标准库契约的稳定名称。
	Name = "tynel-stdlib"
	// Version 是标准库公共 API 版本；破坏性变更时递增。
	Version = 1
	// DefaultTarget 是当前已验证的目标平台。
	DefaultTarget = natives.DefaultTarget
)

// VersionString 返回写进清单与版本输出的标准库版本标识。
func VersionString() string {
	return fmt.Sprintf("%s/%d", Name, Version)
}

//go:embed declarations/math.d.ts
var mathDeclaration []byte

//go:embed declarations/text.d.ts
var textDeclaration []byte

//go:embed declarations/process.d.ts
var processDeclaration []byte

//go:embed declarations/io.d.ts
var ioDeclaration []byte

//go:embed declarations/collections.d.ts
var collectionsDeclaration []byte

//go:embed declarations/path.d.ts
var pathDeclaration []byte

//go:embed declarations/fs.d.ts
var fsDeclaration []byte

//go:embed declarations/time.d.ts
var timeDeclaration []byte

//go:embed declarations/test.d.ts
var testDeclaration []byte

//go:embed declarations/bytes.d.ts
var bytesDeclaration []byte

//go:embed declarations/crypto.d.ts
var cryptoDeclaration []byte

//go:embed declarations/json.d.ts
var jsonDeclaration []byte

//go:embed declarations/async.d.ts
var asyncDeclaration []byte

//go:embed declarations/encoding.d.ts
var encodingDeclaration []byte

//go:embed declarations/regex.d.ts
var regexDeclaration []byte

//go:embed declarations/net.d.ts
var netDeclaration []byte

//go:embed declarations/sync.d.ts
var syncDeclaration []byte

//go:embed declarations/app.d.ts
var appDeclaration []byte

//go:embed declarations/gfx.d.ts
var gfxDeclaration []byte

//go:embed declarations/font.d.ts
var fontDeclaration []byte

// ExportKind 区分标准库导出的绑定形式。
type ExportKind string

const (
	// ExportConstant 是纯编译期常量，直接按数字位模式或字符串字面量内联，不占用运行时全局变量。
	ExportConstant ExportKind = "constant"
	// ExportNative 是指向 Native ABI 的原生绑定函数。
	ExportNative ExportKind = "native"
	// ExportType 是只存在于类型空间的标准库抽象类型（如 List<T>、ParsedPath、FsResult<T>）。
	ExportType ExportKind = "type"
)

// Export 描述一个标准库模块中的单个命名导出。
type Export struct {
	Name        string
	Kind        ExportKind
	TypeKind    frontend.Kind
	Bits        string // 仅 ExportConstant（number）使用
	StringValue string // 仅 ExportConstant（string）使用
	NativeID    string // 仅 ExportNative 使用
	TypeOnly    bool
}

// Module 描述一个注册的内置标准库模块。
type Module struct {
	Specifier   string
	VirtualPath string
	Declaration []byte
	SHA256      string
	Exports     map[string]Export
}

// Export 按导出名查找成员。
func (m *Module) Export(name string) (Export, bool) {
	if m == nil {
		return Export{}, false
	}
	e, ok := m.Exports[name]
	return e, ok
}

var catalog = buildCatalog()

func buildCatalog() map[string]*Module {
	mathConsts := []struct {
		name  string
		value float64
	}{
		{"PI", math.Pi},
		{"E", math.E},
		{"LN2", math.Ln2},
		{"LN10", math.Ln10},
		{"LOG2E", math.Log2E},
		{"LOG10E", math.Log10E},
		{"SQRT1_2", 1 / math.Sqrt2},
		{"SQRT2", math.Sqrt2},
	}
	mathFuncs := []string{
		"abs", "floor", "ceil", "trunc", "round", "sign",
		"sqrt", "sin", "cos", "tan", "asin", "acos", "atan",
		"exp", "log", "log2", "log10",
		"min", "max", "pow", "atan2", "hypot",
	}

	exports := make(map[string]Export, len(mathConsts)+len(mathFuncs))
	for _, c := range mathConsts {
		exports[c.name] = Export{
			Name:     c.name,
			Kind:     ExportConstant,
			TypeKind: frontend.KindNumber,
			Bits:     fmt.Sprintf("0x%016x", math.Float64bits(c.value)),
		}
	}
	for _, name := range mathFuncs {
		exports[name] = Export{
			Name:     name,
			Kind:     ExportNative,
			TypeKind: frontend.KindFunction,
			NativeID: "tynel.math." + name,
		}
	}

	mathMod := &Module{
		Specifier:   "@tynel/math",
		VirtualPath: "/__tynel__/stdlib/math.d.ts",
		Declaration: append([]byte{}, mathDeclaration...),
		Exports:     exports,
	}
	mathMod.SHA256 = hashModule(mathMod)

	textMod := buildNativeModule("@tynel/text", "/__tynel__/stdlib/text.d.ts", textDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"slice", "tynel.text.slice"},
		{"sliceFrom", "tynel.text.slice_from"},
		{"substring", "tynel.text.substring"},
		{"substringFrom", "tynel.text.substring_from"},
		{"indexOf", "tynel.text.index_of"},
		{"indexOfFrom", "tynel.text.index_of_from"},
		{"lastIndexOf", "tynel.text.last_index_of"},
		{"lastIndexOfFrom", "tynel.text.last_index_of_from"},
		{"includes", "tynel.text.includes"},
		{"includesFrom", "tynel.text.includes_from"},
		{"startsWith", "tynel.text.starts_with"},
		{"startsWithAt", "tynel.text.starts_with_at"},
		{"endsWith", "tynel.text.ends_with"},
		{"endsWithAt", "tynel.text.ends_with_at"},
		{"trim", "tynel.text.trim"},
		{"trimStart", "tynel.text.trim_start"},
		{"trimEnd", "tynel.text.trim_end"},
		{"charAt", "tynel.text.char_at"},
		{"charCodeAt", "tynel.text.char_code_at"},
		{"fromCharCode", "tynel.text.from_char_code"},
		{"repeat", "tynel.text.repeat"},
		{"formatNumber", "tynel.text.format_number"},
		{"formatBool", "tynel.text.format_bool"},
		{"parseNumber", "tynel.text.parse_number"},
		{"parseIntRadix", "tynel.text.parse_int_radix"},
		{"split", "tynel.text.split"},
		{"splitN", "tynel.text.split_n"},
		{"join", "tynel.text.join"},
		{"replace", "tynel.text.replace"},
		{"replaceAll", "tynel.text.replace_all"},
		{"toLowerCase", "tynel.text.to_lower_case"},
		{"toUpperCase", "tynel.text.to_upper_case"},
		{"padStart", "tynel.text.pad_start"},
		{"padEnd", "tynel.text.pad_end"},
		{"sbNew", "tynel.text.sb_new"},
		{"sbWithCapacity", "tynel.text.sb_with_capacity"},
		{"sbAppend", "tynel.text.sb_append"},
		{"sbAppendChar", "tynel.text.sb_append_char"},
		{"sbLen", "tynel.text.sb_len"},
		{"sbClear", "tynel.text.sb_clear"},
		{"sbToString", "tynel.text.sb_to_string"},
		{"utf8ByteLen", "tynel.text.utf8_byte_len"},
		{"utf8OffsetToUtf16", "tynel.text.utf8_offset_to_utf16"},
		{"utf16OffsetToUtf8", "tynel.text.utf16_offset_to_utf8"},
	})
	for _, typeName := range []string{"TextResult", "StringBuilder"} {
		textMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	textMod.SHA256 = hashModule(textMod)

	processMod := buildNativeModule("@tynel/process", "/__tynel__/stdlib/process.d.ts", processDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"argCount", "tynel.process.arg_count"},
		{"argAt", "tynel.process.arg_at"},
		{"args", "tynel.process.args"},
		{"getEnv", "tynel.process.get_env"},
		{"envKeys", "tynel.process.env_keys"},
		{"cwd", "tynel.process.cwd"},
		{"exec", "tynel.process.exec"},
		{"exit", "tynel.process.exit"},
	})
	for _, typeName := range []string{"ProcessResult", "ExecOptions", "ExecResult"} {
		processMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	processMod.SHA256 = hashModule(processMod)

	ioMod := buildNativeModule("@tynel/io", "/__tynel__/stdlib/io.d.ts", ioDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"writeStdout", "tynel.io.write_stdout"},
		{"writeStdoutLine", "tynel.io.write_stdout_line"},
		{"writeStderr", "tynel.io.write_stderr"},
		{"writeStderrLine", "tynel.io.write_stderr_line"},
		{"readStdinAll", "tynel.io.read_stdin_all"},
		{"readStdinLine", "tynel.io.read_stdin_line"},
		{"readStdinBytes", "tynel.io.read_stdin_bytes"},
	})
	ioMod.Exports["IoResult"] = Export{
		Name:     "IoResult",
		Kind:     ExportType,
		TypeOnly: true,
	}
	ioMod.SHA256 = hashModule(ioMod)

	collectionsMod := buildNativeModule("@tynel/collections", "/__tynel__/stdlib/collections.d.ts", collectionsDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"listNew", "tynel.collections.list_new"},
		{"listWithCapacity", "tynel.collections.list_with_capacity"},
		{"listFromArray", "tynel.collections.list_from_array"},
		{"listLen", "tynel.collections.list_len"},
		{"listCap", "tynel.collections.list_cap"},
		{"listGet", "tynel.collections.list_get"},
		{"listSet", "tynel.collections.list_set"},
		{"listPush", "tynel.collections.list_push"},
		{"listPop", "tynel.collections.list_pop"},
		{"listClear", "tynel.collections.list_clear"},
		{"listToArray", "tynel.collections.list_to_array"},
		{"listReverse", "tynel.collections.list_reverse"},
		{"listSlice", "tynel.collections.list_slice"},
		{"listExtend", "tynel.collections.list_extend"},
		{"listSort", "tynel.collections.list_sort"},
		{"mapNew", "tynel.collections.map_new"},
		{"mapSet", "tynel.collections.map_set"},
		{"mapGet", "tynel.collections.map_get"},
		{"mapHas", "tynel.collections.map_has"},
		{"mapDelete", "tynel.collections.map_delete"},
		{"mapSize", "tynel.collections.map_size"},
		{"mapClear", "tynel.collections.map_clear"},
		{"mapKeys", "tynel.collections.map_keys"},
		{"mapValues", "tynel.collections.map_values"},
		{"setNew", "tynel.collections.set_new"},
		{"setAdd", "tynel.collections.set_add"},
		{"setHas", "tynel.collections.set_has"},
		{"setDelete", "tynel.collections.set_delete"},
		{"setSize", "tynel.collections.set_size"},
		{"setClear", "tynel.collections.set_clear"},
		{"setValues", "tynel.collections.set_values"},
		{"arrayFilled", "tynel.collections.array_filled"},
		{"arrayRange", "tynel.collections.array_range"},
		{"arrayAppend", "tynel.collections.array_append"},
		{"arrayConcat", "tynel.collections.array_concat"},
		{"arraySlice", "tynel.collections.array_slice"},
		{"arraySliceFrom", "tynel.collections.array_slice_from"},
		{"arraySort", "tynel.collections.array_sort"},
	})
	for _, typeName := range []string{"List", "Map", "Set"} {
		collectionsMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	collectionsMod.SHA256 = hashModule(collectionsMod)

	pathMod := buildNativeModule("@tynel/path", "/__tynel__/stdlib/path.d.ts", pathDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"join", "tynel.path.join"},
		{"joinAll", "tynel.path.join_all"},
		{"normalize", "tynel.path.normalize"},
		{"isAbsolute", "tynel.path.is_absolute"},
		{"dirname", "tynel.path.dirname"},
		{"basename", "tynel.path.basename"},
		{"basenameWithoutExt", "tynel.path.basename_without_ext"},
		{"extname", "tynel.path.extname"},
		{"relative", "tynel.path.relative"},
		{"resolveFrom", "tynel.path.resolve_from"},
		{"parse", "tynel.path.parse"},
		{"format", "tynel.path.format"},
	})
	pathMod.Exports["SEP"] = Export{
		Name:        "SEP",
		Kind:        ExportConstant,
		TypeKind:    frontend.KindString,
		StringValue: "/",
	}
	pathMod.Exports["DELIMITER"] = Export{
		Name:        "DELIMITER",
		Kind:        ExportConstant,
		TypeKind:    frontend.KindString,
		StringValue: ":",
	}
	pathMod.Exports["ParsedPath"] = Export{
		Name:     "ParsedPath",
		Kind:     ExportType,
		TypeOnly: true,
	}
	pathMod.SHA256 = hashModule(pathMod)

	fsMod := buildNativeModule("@tynel/fs", "/__tynel__/stdlib/fs.d.ts", fsDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"readTextFile", "tynel.fs.read_text_file"},
		{"writeTextFile", "tynel.fs.write_text_file"},
		{"appendTextFile", "tynel.fs.append_text_file"},
		{"readBytesFile", "tynel.fs.read_bytes_file"},
		{"writeBytesFile", "tynel.fs.write_bytes_file"},
		{"exists", "tynel.fs.exists"},
		{"stat", "tynel.fs.stat"},
		{"readDir", "tynel.fs.read_dir"},
		{"mkdir", "tynel.fs.mkdir"},
		{"mkdirAll", "tynel.fs.mkdir_all"},
		{"remove", "tynel.fs.remove"},
		{"removeAll", "tynel.fs.remove_all"},
		{"rename", "tynel.fs.rename"},
		{"copyFile", "tynel.fs.copy_file"},
		{"realpath", "tynel.fs.realpath"},
		{"symlinkTarget", "tynel.fs.symlink_target"},
		{"makeTempDir", "tynel.fs.make_temp_dir"},
		{"cwd", "tynel.fs.cwd"},
	})
	for _, typeName := range []string{"FsStatus", "FsStat", "FsResult"} {
		fsMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	fsMod.SHA256 = hashModule(fsMod)

	timeMod := buildNativeModule("@tynel/time", "/__tynel__/stdlib/time.d.ts", timeDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"nowUnixMs", "tynel.time.now_unix_ms"},
		{"nowUnixSec", "tynel.time.now_unix_sec"},
		{"monotonicMs", "tynel.time.monotonic_ms"},
		{"monotonicNs", "tynel.time.monotonic_ns"},
		{"sleepMs", "tynel.time.sleep_ms"},
		{"toUtcDateTime", "tynel.time.to_utc_date_time"},
		{"fromUtcDateTime", "tynel.time.from_utc_date_time"},
		{"formatUtcIso", "tynel.time.format_utc_iso"},
		{"parseUtcIso", "tynel.time.parse_utc_iso"},
	})
	for _, c := range []struct {
		name  string
		value float64
	}{
		{"MILLISECOND", 1},
		{"SECOND", 1000},
		{"MINUTE", 60000},
		{"HOUR", 3600000},
		{"DAY", 86400000},
	} {
		timeMod.Exports[c.name] = Export{
			Name:     c.name,
			Kind:     ExportConstant,
			TypeKind: frontend.KindNumber,
			Bits:     fmt.Sprintf("0x%016x", math.Float64bits(c.value)),
		}
	}
	for _, typeName := range []string{"UtcDateTime", "TimeResult"} {
		timeMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	timeMod.SHA256 = hashModule(timeMod)

	testMod := buildNativeModule("@tynel/test", "/__tynel__/stdlib/test.d.ts", testDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"fail", "tynel.test.fail"},
		{"assert", "tynel.test.assert"},
		{"assertTrue", "tynel.test.assert_true"},
		{"assertFalse", "tynel.test.assert_false"},
		{"assertEqualNumber", "tynel.test.assert_equal_number"},
		{"assertNotEqualNumber", "tynel.test.assert_not_equal_number"},
		{"assertApprox", "tynel.test.assert_approx"},
		{"assertEqualString", "tynel.test.assert_equal_string"},
		{"assertNotEqualString", "tynel.test.assert_not_equal_string"},
		{"assertEqualBool", "tynel.test.assert_equal_bool"},
	})

	bytesMod := buildNativeModule("@tynel/bytes", "/__tynel__/stdlib/bytes.d.ts", bytesDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"bytesNew", "tynel.bytes.bytes_new"},
		{"bytesFromUtf8", "tynel.bytes.bytes_from_utf8"},
		{"bytesToUtf8", "tynel.bytes.bytes_to_utf8"},
		{"bytesFromHex", "tynel.bytes.bytes_from_hex"},
		{"bytesToHex", "tynel.bytes.bytes_to_hex"},
		{"bytesLen", "tynel.bytes.bytes_len"},
		{"bytesGet", "tynel.bytes.bytes_get"},
		{"bytesSet", "tynel.bytes.bytes_set"},
		{"bytesSlice", "tynel.bytes.bytes_slice"},
		{"bytesAppend", "tynel.bytes.bytes_append"},
		{"bytesConcat", "tynel.bytes.bytes_concat"},
		{"bytesEqual", "tynel.bytes.bytes_equal"},
		{"bytesReadU32LE", "tynel.bytes.bytes_read_u32_le"},
		{"bytesWriteU32LE", "tynel.bytes.bytes_write_u32_le"},
		{"bytesReadU32BE", "tynel.bytes.bytes_read_u32_be"},
		{"bytesWriteU32BE", "tynel.bytes.bytes_write_u32_be"},
		{"bytesReadU16LE", "tynel.bytes.bytes_read_u16_le"},
		{"bytesWriteU16LE", "tynel.bytes.bytes_write_u16_le"},
		{"bytesReadF32LE", "tynel.bytes.bytes_read_f32_le"},
		{"bytesWriteF32LE", "tynel.bytes.bytes_write_f32_le"},
		{"bytesEnsureCapacity", "tynel.bytes.bytes_ensure_capacity"},
		{"bytesReset", "tynel.bytes.bytes_reset"},
	})
	for _, typeName := range []string{"BytesResult", "Bytes"} {
		bytesMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	bytesMod.SHA256 = hashModule(bytesMod)

	cryptoMod := buildNativeModule("@tynel/crypto", "/__tynel__/stdlib/crypto.d.ts", cryptoDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"sha256Hex", "tynel.crypto.sha256_hex"},
		{"sha256StringHex", "tynel.crypto.sha256_string_hex"},
		{"sha256Bytes", "tynel.crypto.sha256_bytes"},
	})

	jsonMod := buildNativeModule("@tynel/json", "/__tynel__/stdlib/json.d.ts", jsonDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"jsonNull", "tynel.json.null"},
		{"jsonBool", "tynel.json.bool"},
		{"jsonNumber", "tynel.json.number"},
		{"jsonString", "tynel.json.string"},
		{"jsonArray", "tynel.json.array"},
		{"jsonObject", "tynel.json.object"},
		{"parseJson", "tynel.json.parse"},
		{"stringifyJson", "tynel.json.stringify"},
		{"stringifyJsonPretty", "tynel.json.stringify_pretty"},
	})
	for _, typeName := range []string{"JsonNull", "JsonBool", "JsonNumber", "JsonString", "JsonArray", "JsonObject", "JsonValue", "JsonResult"} {
		jsonMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	jsonMod.SHA256 = hashModule(jsonMod)

	asyncMod := buildNativeModule("@tynel/async", "/__tynel__/stdlib/async.d.ts", asyncDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"sleep", "tynel.async.sleep"},
		{"sleepCancellable", "tynel.async.sleep_cancellable"},
		{"yieldNow", "tynel.async.yield_now"},
		{"withTimeout", "tynel.async.with_timeout"},
		{"cancelSourceNew", "tynel.async.cancel_source_new"},
		{"cancelSourceToken", "tynel.async.cancel_source_token"},
		{"cancelSourceCancel", "tynel.async.cancel_source_cancel"},
		{"cancelTokenIsCancelled", "tynel.async.cancel_token_is_cancelled"},
		{"cancelTokenReason", "tynel.async.cancel_token_reason"},
		{"cancelTokenThrowIfCancelled", "tynel.async.cancel_token_throw_if_cancelled"},
		{"deferredNew", "tynel.async.deferred_new"},
		{"deferredPromise", "tynel.async.deferred_promise"},
		{"deferredResolve", "tynel.async.deferred_resolve"},
		{"deferredReject", "tynel.async.deferred_reject"},
		{"mapConcurrent", "tynel.async.map_concurrent"},
		{"taskSpawn", "tynel.async.task_spawn"},
		{"taskSpawnWithToken", "tynel.async.task_spawn_with_token"},
		{"taskAwait", "tynel.async.task_await"},
		{"taskCancel", "tynel.async.task_cancel"},
		{"taskIsDone", "tynel.async.task_is_done"},
		{"taskIsCancelled", "tynel.async.task_is_cancelled"},
		{"taskGroupNew", "tynel.async.task_group_new"},
		{"taskGroupWithToken", "tynel.async.task_group_with_token"},
		{"taskGroupToken", "tynel.async.task_group_token"},
		{"taskGroupCancel", "tynel.async.task_group_cancel"},
		{"taskGroupSpawn", "tynel.async.task_group_spawn"},
		{"taskGroupWait", "tynel.async.task_group_wait"},
		{"timerNew", "tynel.async.timer_new"},
		{"timerWait", "tynel.async.timer_wait"},
		{"timerReset", "tynel.async.timer_reset"},
		{"timerStop", "tynel.async.timer_stop"},
		{"timerDestroy", "tynel.async.timer_destroy"},
		{"tickerNew", "tynel.async.ticker_new"},
		{"tickerNext", "tynel.async.ticker_next"},
		{"tickerStop", "tynel.async.ticker_stop"},
		{"tickerDestroy", "tynel.async.ticker_destroy"},
		{"runtimeStats", "tynel.async.runtime_stats"},
		{"runtimeGc", "tynel.async.runtime_gc"},
	})
	for _, typeName := range []string{"CancellationSource", "CancellationToken", "Deferred", "Task", "TaskGroup", "Timer", "Ticker", "RuntimeStats"} {
		asyncMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	asyncMod.SHA256 = hashModule(asyncMod)

	encodingMod := buildNativeModule("@tynel/encoding", "/__tynel__/stdlib/encoding.d.ts", encodingDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"base64Encode", "tynel.encoding.base64_encode"},
		{"base64Decode", "tynel.encoding.base64_decode"},
		{"base64UrlEncode", "tynel.encoding.base64_url_encode"},
		{"base64UrlDecode", "tynel.encoding.base64_url_decode"},
		{"hexEncode", "tynel.encoding.hex_encode"},
		{"hexDecode", "tynel.encoding.hex_decode"},
		{"utf8Encode", "tynel.encoding.utf8_encode"},
		{"utf8Decode", "tynel.encoding.utf8_decode"},
		{"urlEncodeComponent", "tynel.encoding.url_encode_component"},
		{"urlDecodeComponent", "tynel.encoding.url_decode_component"},
		{"urlEncodeQuery", "tynel.encoding.url_encode_query"},
		{"urlDecodeQuery", "tynel.encoding.url_decode_query"},
		{"queryParse", "tynel.encoding.query_parse"},
		{"queryStringify", "tynel.encoding.query_stringify"},
	})
	for _, typeName := range []string{"EncodingResult", "QueryEntry"} {
		encodingMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	encodingMod.SHA256 = hashModule(encodingMod)

	regexMod := buildNativeModule("@tynel/regex", "/__tynel__/stdlib/regex.d.ts", regexDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"regexCompile", "tynel.regex.compile"},
		{"regexCompileWithFlags", "tynel.regex.compile_with_flags"},
		{"regexPattern", "tynel.regex.pattern"},
		{"regexTest", "tynel.regex.test"},
		{"regexFind", "tynel.regex.find"},
		{"regexFindAll", "tynel.regex.find_all"},
		{"regexReplace", "tynel.regex.replace"},
		{"regexReplaceAll", "tynel.regex.replace_all"},
		{"regexSplit", "tynel.regex.split"},
		{"regexEscape", "tynel.regex.escape"},
	})
	for _, typeName := range []string{"Regex", "RegexResult", "RegexMatch"} {
		regexMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	regexMod.SHA256 = hashModule(regexMod)

	netMod := buildNativeModule("@tynel/net", "/__tynel__/stdlib/net.d.ts", netDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"dnsLookup", "tynel.net.dns_lookup"},
		{"tcpListen", "tynel.net.tcp_listen"},
		{"tcpAccept", "tynel.net.tcp_accept"},
		{"tcpListenerClose", "tynel.net.tcp_listener_close"},
		{"tcpConnect", "tynel.net.tcp_connect"},
		{"tlsConnect", "tynel.net.tls_connect"},
		{"tcpRead", "tynel.net.tcp_read"},
		{"tcpWrite", "tynel.net.tcp_write"},
		{"tcpClose", "tynel.net.tcp_close"},
		{"httpFetch", "tynel.net.http_fetch"},
		{"httpGet", "tynel.net.http_get"},
		{"httpPost", "tynel.net.http_post"},
		{"httpServe", "tynel.net.http_serve"},
		{"httpServerClose", "tynel.net.http_server_close"},
	})
	for _, typeName := range []string{
		"TcpListener", "TcpConn", "NetResult", "NetStatus", "NetReadResult",
		"HttpHeader", "HttpRequestOptions", "HttpResponse", "HttpServerRequest", "HttpServerResponse", "HttpServer",
	} {
		netMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	netMod.SHA256 = hashModule(netMod)

	syncMod := buildNativeModule("@tynel/sync", "/__tynel__/stdlib/sync.d.ts", syncDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"channelNew", "tynel.sync.channel_new"},
		{"channelSend", "tynel.sync.channel_send"},
		{"channelTrySend", "tynel.sync.channel_try_send"},
		{"channelRecv", "tynel.sync.channel_recv"},
		{"channelTryRecv", "tynel.sync.channel_try_recv"},
		{"channelClose", "tynel.sync.channel_close"},
		{"channelDestroy", "tynel.sync.channel_destroy"},
		{"channelIsClosed", "tynel.sync.channel_is_closed"},
		{"channelLen", "tynel.sync.channel_len"},
		{"channelCap", "tynel.sync.channel_cap"},
		{"selectRecv", "tynel.sync.select_recv"},
		{"selectSend", "tynel.sync.select_send"},
		{"selectTimeout", "tynel.sync.select_timeout"},
		{"selectWait", "tynel.sync.select_wait"},
		{"selectTry", "tynel.sync.select_try"},
		{"mutexNew", "tynel.sync.mutex_new"},
		{"mutexLock", "tynel.sync.mutex_lock"},
		{"mutexTryLock", "tynel.sync.mutex_try_lock"},
		{"mutexUnlock", "tynel.sync.mutex_unlock"},
		{"mutexDestroy", "tynel.sync.mutex_destroy"},
		{"rwMutexNew", "tynel.sync.rw_mutex_new"},
		{"rwMutexRLock", "tynel.sync.rw_mutex_r_lock"},
		{"rwMutexTryRLock", "tynel.sync.rw_mutex_try_r_lock"},
		{"rwMutexRUnlock", "tynel.sync.rw_mutex_r_unlock"},
		{"rwMutexLock", "tynel.sync.rw_mutex_lock"},
		{"rwMutexTryLock", "tynel.sync.rw_mutex_try_lock"},
		{"rwMutexUnlock", "tynel.sync.rw_mutex_unlock"},
		{"rwMutexDestroy", "tynel.sync.rw_mutex_destroy"},
		{"waitGroupNew", "tynel.sync.wait_group_new"},
		{"waitGroupAdd", "tynel.sync.wait_group_add"},
		{"waitGroupDone", "tynel.sync.wait_group_done"},
		{"waitGroupWait", "tynel.sync.wait_group_wait"},
		{"waitGroupDestroy", "tynel.sync.wait_group_destroy"},
		{"onceNew", "tynel.sync.once_new"},
		{"onceDo", "tynel.sync.once_do"},
		{"onceIsDone", "tynel.sync.once_is_done"},
		{"onceDestroy", "tynel.sync.once_destroy"},
		{"semaphoreNew", "tynel.sync.semaphore_new"},
		{"semaphoreAcquire", "tynel.sync.semaphore_acquire"},
		{"semaphoreTryAcquire", "tynel.sync.semaphore_try_acquire"},
		{"semaphoreRelease", "tynel.sync.semaphore_release"},
		{"semaphoreAvailable", "tynel.sync.semaphore_available"},
		{"semaphoreDestroy", "tynel.sync.semaphore_destroy"},
		{"condNew", "tynel.sync.cond_new"},
		{"condWait", "tynel.sync.cond_wait"},
		{"condSignal", "tynel.sync.cond_signal"},
		{"condBroadcast", "tynel.sync.cond_broadcast"},
		{"condDestroy", "tynel.sync.cond_destroy"},
		{"atomicIntNew", "tynel.sync.atomic_int_new"},
		{"atomicIntLoad", "tynel.sync.atomic_int_load"},
		{"atomicIntStore", "tynel.sync.atomic_int_store"},
		{"atomicIntAdd", "tynel.sync.atomic_int_add"},
		{"atomicIntSwap", "tynel.sync.atomic_int_swap"},
		{"atomicIntCompareAndSwap", "tynel.sync.atomic_int_cas"},
		{"atomicIntDestroy", "tynel.sync.atomic_int_destroy"},
		{"atomicBoolNew", "tynel.sync.atomic_bool_new"},
		{"atomicBoolLoad", "tynel.sync.atomic_bool_load"},
		{"atomicBoolStore", "tynel.sync.atomic_bool_store"},
		{"atomicBoolSwap", "tynel.sync.atomic_bool_swap"},
		{"atomicBoolCompareAndSwap", "tynel.sync.atomic_bool_cas"},
		{"atomicBoolDestroy", "tynel.sync.atomic_bool_destroy"},
	})
	for _, typeName := range []string{"Channel", "ChannelRecv", "SelectCase", "Mutex", "RWMutex", "WaitGroup", "Once", "Semaphore", "Cond", "AtomicInt", "AtomicBool"} {
		syncMod.Exports[typeName] = Export{
			Name:     typeName,
			Kind:     ExportType,
			TypeOnly: true,
		}
	}
	syncMod.SHA256 = hashModule(syncMod)

	appMod := buildNativeModule("@tynel/app", "/__tynel__/stdlib/app.d.ts", appDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"appBackendName", "tynel.app.backend_name"},
		{"appIsMainThread", "tynel.app.is_main_thread"},
		{"appQuit", "tynel.app.quit"},
		{"appCreateWindow", "tynel.app.create_window"},
		{"appWindowSetTitle", "tynel.app.window_set_title"},
		{"appWindowResize", "tynel.app.window_resize"},
		{"appWindowShow", "tynel.app.window_show"},
		{"appWindowHide", "tynel.app.window_hide"},
		{"appWindowClose", "tynel.app.window_close"},
		{"appWindowWidth", "tynel.app.window_width"},
		{"appWindowHeight", "tynel.app.window_height"},
		{"appWindowScale", "tynel.app.window_scale"},
		{"appWindowRequestFrame", "tynel.app.window_request_frame"},
		{"appWindowIsFrameLoopActive", "tynel.app.window_is_frame_loop_active"},
		{"appWindowNativeLayer", "tynel.app.window_native_layer"},
		{"appWindowSetImeRect", "tynel.app.window_set_ime_rect"},
		{"appPollEventCount", "tynel.app.poll_event_count"},
		{"appPollEventKind", "tynel.app.poll_event_kind"},
		{"appPollEventWindowId", "tynel.app.poll_event_window_id"},
		{"appPollEventX", "tynel.app.poll_event_x"},
		{"appPollEventY", "tynel.app.poll_event_y"},
		{"appPollEventDeltaX", "tynel.app.poll_event_delta_x"},
		{"appPollEventDeltaY", "tynel.app.poll_event_delta_y"},
		{"appPollEventWidth", "tynel.app.poll_event_width"},
		{"appPollEventHeight", "tynel.app.poll_event_height"},
		{"appPollEventScale", "tynel.app.poll_event_scale"},
		{"appPollEventButton", "tynel.app.poll_event_button"},
		{"appPollEventKeyCode", "tynel.app.poll_event_key_code"},
		{"appPollEventModifiers", "tynel.app.poll_event_modifiers"},
		{"appPollEventText", "tynel.app.poll_event_text"},
		{"appPollEventPreeditStart", "tynel.app.poll_event_preedit_start"},
		{"appPollEventPreeditEnd", "tynel.app.poll_event_preedit_end"},
		{"appClipboardReadText", "tynel.app.clipboard_read_text"},
		{"appClipboardWriteText", "tynel.app.clipboard_write_text"},
	})
	for _, c := range []struct {
		name  string
		value float64
	}{
		{"EVENT_NONE", 0},
		{"EVENT_WINDOW_RESIZE", 1},
		{"EVENT_WINDOW_CLOSE", 2},
		{"EVENT_WINDOW_FOCUS", 3},
		{"EVENT_WINDOW_BLUR", 4},
		{"EVENT_WINDOW_SCALE_CHANGED", 5},
		{"EVENT_MOUSE_DOWN", 10},
		{"EVENT_MOUSE_UP", 11},
		{"EVENT_MOUSE_MOVE", 12},
		{"EVENT_SCROLL", 13},
		{"EVENT_KEY_DOWN", 20},
		{"EVENT_KEY_UP", 21},
		{"EVENT_TEXT_INPUT", 22},
		{"EVENT_IME_PREEDIT", 23},
		{"EVENT_IME_COMMIT", 24},
		{"EVENT_FRAME_TICK", 30},
		{"EVENT_APP_QUIT", 40},
	} {
		appMod.Exports[c.name] = Export{
			Name:     c.name,
			Kind:     ExportConstant,
			TypeKind: frontend.KindNumber,
			Bits:     fmt.Sprintf("0x%016x", math.Float64bits(c.value)),
		}
	}
	appMod.SHA256 = hashModule(appMod)

	gfxMod := buildNativeModule("@tynel/gfx", "/__tynel__/stdlib/gfx.d.ts", gfxDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"gfxCreateRenderer", "tynel.gfx.create_renderer"},
		{"gfxDestroyRenderer", "tynel.gfx.destroy_renderer"},
		{"gfxRendererBackend", "tynel.gfx.renderer_backend"},
		{"gfxPresentLayer", "tynel.gfx.present_layer"},
		{"gfxRenderOffscreen", "tynel.gfx.render_offscreen"},
		{"gfxLastDrawCallCount", "tynel.gfx.last_draw_call_count"},
		{"gfxLastInstanceCount", "tynel.gfx.last_instance_count"},
		{"gfxLastFrameTimeUs", "tynel.gfx.last_frame_time_us"},
		{"gfxPackRgba", "tynel.gfx.pack_rgba"},
	})
	for _, c := range []struct {
		name  string
		value float64
	}{
		{"DL_MAGIC", 0x4C445954},
		{"DL_VERSION", 1},
		{"DL_HEADER_SIZE", 16},
		{"OP_PUSH_CLIP", 1},
		{"OP_POP_CLIP", 2},
		{"OP_QUAD", 3},
		{"OP_SHADOW", 4},
		{"OP_GRADIENT", 5},
		{"OP_GLYPH_RUN", 6},
		{"OP_IMAGE", 7},
		{"CORNER_CIRCULAR", 0},
		{"CORNER_SQUIRCLE", 1},
		{"GRADIENT_LINEAR", 0},
	} {
		gfxMod.Exports[c.name] = Export{
			Name:     c.name,
			Kind:     ExportConstant,
			TypeKind: frontend.KindNumber,
			Bits:     fmt.Sprintf("0x%016x", math.Float64bits(c.value)),
		}
	}
	gfxMod.SHA256 = hashModule(gfxMod)

	fontMod := buildNativeModule("@tynel/font", "/__tynel__/stdlib/font.d.ts", fontDeclaration, []struct {
		name     string
		nativeID string
	}{
		{"fontLayoutText", "tynel.font.layout_text"},
		{"fontLayoutDestroy", "tynel.font.layout_destroy"},
		{"fontLayoutBackend", "tynel.font.layout_backend"},
		{"fontLayoutWidth", "tynel.font.layout_width"},
		{"fontLayoutHeight", "tynel.font.layout_height"},
		{"fontLayoutLineCount", "tynel.font.layout_line_count"},
		{"fontLayoutHitTest", "tynel.font.layout_hit_test"},
		{"fontLayoutCaretX", "tynel.font.layout_caret_x"},
		{"fontLayoutCaretY", "tynel.font.layout_caret_y"},
		{"fontLayoutCaretHeight", "tynel.font.layout_caret_height"},
		{"fontLayoutSelectionCount", "tynel.font.layout_selection_count"},
		{"fontLayoutSelectionX", "tynel.font.layout_selection_x"},
		{"fontLayoutSelectionY", "tynel.font.layout_selection_y"},
		{"fontLayoutSelectionWidth", "tynel.font.layout_selection_width"},
		{"fontLayoutSelectionHeight", "tynel.font.layout_selection_height"},
		{"fontLayoutEmitGlyphs", "tynel.font.layout_emit_glyphs"},
		{"fontAtlasR8Count", "tynel.font.atlas_r8_count"},
		{"fontAtlasColorCount", "tynel.font.atlas_color_count"},
		{"fontAtlasRevision", "tynel.font.atlas_revision"},
	})

	return map[string]*Module{
		mathMod.Specifier:        mathMod,
		textMod.Specifier:        textMod,
		processMod.Specifier:     processMod,
		ioMod.Specifier:          ioMod,
		collectionsMod.Specifier: collectionsMod,
		pathMod.Specifier:        pathMod,
		fsMod.Specifier:          fsMod,
		timeMod.Specifier:        timeMod,
		testMod.Specifier:        testMod,
		bytesMod.Specifier:       bytesMod,
		cryptoMod.Specifier:      cryptoMod,
		jsonMod.Specifier:        jsonMod,
		asyncMod.Specifier:       asyncMod,
		encodingMod.Specifier:    encodingMod,
		regexMod.Specifier:       regexMod,
		netMod.Specifier:         netMod,
		syncMod.Specifier:        syncMod,
		appMod.Specifier:         appMod,
		gfxMod.Specifier:         gfxMod,
		fontMod.Specifier:        fontMod,
	}
}

func buildNativeModule(specifier, virtualPath string, declaration []byte, specs []struct {
	name     string
	nativeID string
}) *Module {
	exports := make(map[string]Export, len(specs))
	for _, item := range specs {
		exports[item.name] = Export{
			Name:     item.name,
			Kind:     ExportNative,
			TypeKind: frontend.KindFunction,
			NativeID: item.nativeID,
		}
	}
	mod := &Module{
		Specifier:   specifier,
		VirtualPath: virtualPath,
		Declaration: append([]byte{}, declaration...),
		Exports:     exports,
	}
	mod.SHA256 = hashModule(mod)
	return mod
}

func hashModule(m *Module) string {
	h := sha256.New()
	h.Write([]byte(m.Specifier))
	h.Write([]byte{0})
	h.Write([]byte(m.VirtualPath))
	h.Write([]byte{0})
	h.Write(m.Declaration)
	h.Write([]byte{0})
	keys := make([]string, 0, len(m.Exports))
	for k := range m.Exports {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		exp := m.Exports[k]
		if exp.StringValue != "" {
			fmt.Fprintf(h, "%s:%s:%s:%s:%s:%t:str=%q\n", exp.Name, exp.Kind, exp.TypeKind, exp.Bits, exp.NativeID, exp.TypeOnly, exp.StringValue)
		} else {
			fmt.Fprintf(h, "%s:%s:%s:%s:%s:%t\n", exp.Name, exp.Kind, exp.TypeKind, exp.Bits, exp.NativeID, exp.TypeOnly)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// IsSpecifier 报告模块说明符是否落在内置 @tynel/* 命名空间下。
func IsSpecifier(specifier string) bool {
	return strings.HasPrefix(specifier, Prefix)
}

// Lookup 按标准库说明符查找已注册模块。
func Lookup(specifier string) (*Module, bool) {
	m, ok := catalog[specifier]
	return m, ok
}

// LookupExport 按模块说明符与导出名查找导出项。
func LookupExport(specifier, exported string) (*Module, Export, bool) {
	m, ok := catalog[specifier]
	if !ok {
		return nil, Export{}, false
	}
	exp, ok := m.Exports[exported]
	if !ok {
		return nil, Export{}, false
	}
	return m, exp, true
}

// Modules 按说明符升序返回全部已注册的标准库模块。
func Modules() []*Module {
	keys := make([]string, 0, len(catalog))
	for k := range catalog {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]*Module, 0, len(keys))
	for _, k := range keys {
		out = append(out, catalog[k])
	}
	return out
}

// Digest 计算全部内置标准库声明与 Native ABI 绑定的联合 SHA256 摘要。
func Digest() string {
	h := sha256.New()
	for _, mod := range Modules() {
		h.Write([]byte(mod.Specifier))
		h.Write([]byte{0})
		h.Write([]byte(mod.SHA256))
		h.Write([]byte{'\n'})
	}
	h.Write([]byte("natives\x00"))
	h.Write([]byte(natives.Digest()))
	return hex.EncodeToString(h.Sum(nil))
}

// ExportSummary 是标准库清单中单个导出的机器可读摘要。
type ExportSummary struct {
	Name     string     `json:"name"`
	Kind     ExportKind `json:"kind"`
	TypeKind string     `json:"typeKind,omitempty"`
	NativeID string     `json:"nativeId,omitempty"`
	TypeOnly bool       `json:"typeOnly,omitempty"`
}

// ModuleSummary 是标准库清单中单个模块的机器可读摘要。
type ModuleSummary struct {
	Specifier   string          `json:"specifier"`
	VirtualPath string          `json:"virtualPath"`
	SHA256      string          `json:"sha256"`
	Targets     []string        `json:"targets"`
	Exports     []ExportSummary `json:"exports"`
}

// Snapshot 是 Tynel 标准库的机器可读契约快照（由 tynel dump stdlib 输出）。
type Snapshot struct {
	SchemaVersion int             `json:"schemaVersion"`
	Name          string          `json:"name"`
	Version       int             `json:"version"`
	Target        string          `json:"target"`
	RuntimeABI    string          `json:"runtimeABI"`
	NativeABI     string          `json:"nativeABI"`
	NativeDigest  string          `json:"nativeDigest"`
	Digest        string          `json:"digest"`
	Modules       []ModuleSummary `json:"modules"`
}

// Current 返回当前内置标准库的机器可读快照，按模块与导出名升序排列。
func Current() Snapshot {
	mods := Modules()
	summaries := make([]ModuleSummary, 0, len(mods))
	for _, mod := range mods {
		names := make([]string, 0, len(mod.Exports))
		for name := range mod.Exports {
			names = append(names, name)
		}
		sort.Strings(names)
		exports := make([]ExportSummary, 0, len(names))
		for _, name := range names {
			exp := mod.Exports[name]
			exports = append(exports, ExportSummary{
				Name:     exp.Name,
				Kind:     exp.Kind,
				TypeKind: string(exp.TypeKind),
				NativeID: exp.NativeID,
				TypeOnly: exp.TypeOnly,
			})
		}
		summaries = append(summaries, ModuleSummary{
			Specifier:   mod.Specifier,
			VirtualPath: mod.VirtualPath,
			SHA256:      mod.SHA256,
			Targets:     natives.SupportedTargetNames(),
			Exports:     exports,
		})
	}
	return Snapshot{
		SchemaVersion: 1,
		Name:          Name,
		Version:       Version,
		Target:        DefaultTarget,
		RuntimeABI:    abi.VersionString(),
		NativeABI:     natives.VersionString(),
		NativeDigest:  natives.Digest(),
		Digest:        Digest(),
		Modules:       summaries,
	}
}

// Encode 返回稳定的缩进 JSON（末尾换行），不转义 `<` 与 `>`。
func Encode() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(Current()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
