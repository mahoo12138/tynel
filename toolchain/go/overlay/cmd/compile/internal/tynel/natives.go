//go:build tynelgc

package tynel

import (
	"fmt"
	"strings"
)

// nativeSupportMap 将稳定 Native ABI ID 映射到固定支持函数名。
var nativeSupportMap = map[string]string{
	"tynel.math.abs":   "tynelMathAbs",
	"tynel.math.acos":  "tynelMathAcos",
	"tynel.math.asin":  "tynelMathAsin",
	"tynel.math.atan":  "tynelMathAtan",
	"tynel.math.atan2": "tynelMathAtan2",
	"tynel.math.ceil":  "tynelMathCeil",
	"tynel.math.cos":   "tynelMathCos",
	"tynel.math.exp":   "tynelMathExp",
	"tynel.math.floor": "tynelMathFloor",
	"tynel.math.hypot": "tynelMathHypot",
	"tynel.math.log":   "tynelMathLog",
	"tynel.math.log10": "tynelMathLog10",
	"tynel.math.log2":  "tynelMathLog2",
	"tynel.math.max":   "tynelMathMax",
	"tynel.math.min":   "tynelMathMin",
	"tynel.math.pow":   "tynelMathPow",
	"tynel.math.round": "tynelMathRound",
	"tynel.math.sign":  "tynelMathSign",
	"tynel.math.sin":   "tynelMathSin",
	"tynel.math.sqrt":  "tynelMathSqrt",
	"tynel.math.tan":   "tynelMathTan",
	"tynel.math.trunc": "tynelMathTrunc",

	"tynel.text.char_at":            "tynelTextCharAt",
	"tynel.text.char_code_at":       "tynelTextCharCodeAt",
	"tynel.text.ends_with":          "tynelTextEndsWith",
	"tynel.text.ends_with_at":       "tynelTextEndsWithAt",
	"tynel.text.format_bool":        "tynelTextFormatBool",
	"tynel.text.format_number":      "tynelTextFormatNumber",
	"tynel.text.from_char_code":     "tynelTextFromCharCode",
	"tynel.text.includes":           "tynelTextIncludes",
	"tynel.text.includes_from":      "tynelTextIncludesFrom",
	"tynel.text.index_of":           "tynelTextIndexOf",
	"tynel.text.index_of_from":      "tynelTextIndexOfFrom",
	"tynel.text.join":               "tynelTextJoin",
	"tynel.text.last_index_of":      "tynelTextLastIndexOf",
	"tynel.text.last_index_of_from": "tynelTextLastIndexOfFrom",
	"tynel.text.pad_end":            "tynelTextPadEnd",
	"tynel.text.pad_start":          "tynelTextPadStart",
	"tynel.text.repeat":             "tynelTextRepeat",
	"tynel.text.replace":            "tynelTextReplace",
	"tynel.text.replace_all":        "tynelTextReplaceAll",
	"tynel.text.sb_append":          "tynelTextSbAppend",
	"tynel.text.sb_append_char":     "tynelTextSbAppendChar",
	"tynel.text.sb_clear":           "tynelTextSbClear",
	"tynel.text.sb_len":             "tynelTextSbLen",
	"tynel.text.sb_new":             "tynelTextSbNew",
	"tynel.text.sb_to_string":       "tynelTextSbToString",
	"tynel.text.sb_with_capacity":   "tynelTextSbWithCapacity",
	"tynel.text.slice":              "tynelTextSlice",
	"tynel.text.slice_from":         "tynelTextSliceFrom",
	"tynel.text.split":              "tynelTextSplit",
	"tynel.text.split_n":            "tynelTextSplitN",
	"tynel.text.starts_with":        "tynelTextStartsWith",
	"tynel.text.starts_with_at":     "tynelTextStartsWithAt",
	"tynel.text.substring":          "tynelTextSubstring",
	"tynel.text.substring_from":     "tynelTextSubstringFrom",
	"tynel.text.to_lower_case":      "tynelTextToLowerCase",
	"tynel.text.to_upper_case":      "tynelTextToUpperCase",
	"tynel.text.trim":               "tynelTextTrim",
	"tynel.text.trim_end":           "tynelTextTrimEnd",
	"tynel.text.trim_start":         "tynelTextTrimStart",
	"tynel.text.utf8_byte_len":      "tynelTextUtf8ByteLen",

	"tynel.process.arg_count": "tynelProcessArgCount",
	"tynel.process.arg_at":    "tynelProcessArgAt",
	"tynel.process.args":      "tynelProcessArgs",
	"tynel.process.env_keys":  "tynelProcessEnvKeys",
	"tynel.process.exit":      "tynelProcessExit",

	"tynel.io.write_stdout":      "tynelIOWriteStdout",
	"tynel.io.write_stdout_line": "tynelIOWriteStdoutLine",
	"tynel.io.write_stderr":      "tynelIOWriteStderr",
	"tynel.io.write_stderr_line": "tynelIOWriteStderrLine",

	"tynel.collections.array_range": "tynelCollectionsArrayRange",

	"tynel.path.basename":             "tynelPathBasename",
	"tynel.path.basename_without_ext": "tynelPathBasenameWithoutExt",
	"tynel.path.dirname":              "tynelPathDirname",
	"tynel.path.extname":              "tynelPathExtname",
	"tynel.path.is_absolute":          "tynelPathIsAbsolute",
	"tynel.path.join":                 "tynelPathJoin",
	"tynel.path.join_all":             "tynelPathJoinAll",
	"tynel.path.normalize":            "tynelPathNormalize",
	"tynel.path.relative":             "tynelPathRelative",
	"tynel.path.resolve_from":         "tynelPathResolveFrom",

	"tynel.time.monotonic_ms": "tynelTimeMonotonicMs",
	"tynel.time.monotonic_ns": "tynelTimeMonotonicNs",
	"tynel.time.now_unix_ms":  "tynelTimeNowUnixMs",
	"tynel.time.now_unix_sec": "tynelTimeNowUnixSec",
	"tynel.time.sleep_ms":     "tynelTimeSleepMs",

	"tynel.test.assert":                  "tynelTestAssert",
	"tynel.test.assert_approx":           "tynelTestAssertApprox",
	"tynel.test.assert_equal_bool":       "tynelTestAssertEqualBool",
	"tynel.test.assert_equal_number":     "tynelTestAssertEqualNumber",
	"tynel.test.assert_equal_string":     "tynelTestAssertEqualString",
	"tynel.test.assert_false":            "tynelTestAssertFalse",
	"tynel.test.assert_not_equal_number": "tynelTestAssertNotEqualNumber",
	"tynel.test.assert_not_equal_string": "tynelTestAssertNotEqualString",
	"tynel.test.assert_true":             "tynelTestAssertTrue",
	"tynel.test.fail":                    "tynelTestFail",

	"tynel.bytes.bytes_append":          "tynelBytesAppend",
	"tynel.bytes.bytes_concat":          "tynelBytesConcat",
	"tynel.bytes.bytes_ensure_capacity": "tynelBytesEnsureCapacity",
	"tynel.bytes.bytes_equal":           "tynelBytesEqual",
	"tynel.bytes.bytes_from_utf8":       "tynelBytesFromUtf8",
	"tynel.bytes.bytes_get":             "tynelBytesGet",
	"tynel.bytes.bytes_len":             "tynelBytesLen",
	"tynel.bytes.bytes_new":             "tynelBytesNew",
	"tynel.bytes.bytes_read_f32_le":     "tynelBytesReadF32LE",
	"tynel.bytes.bytes_read_u16_le":     "tynelBytesReadU16LE",
	"tynel.bytes.bytes_read_u32_be":     "tynelBytesReadU32BE",
	"tynel.bytes.bytes_read_u32_le":     "tynelBytesReadU32LE",
	"tynel.bytes.bytes_reset":           "tynelBytesReset",
	"tynel.bytes.bytes_set":             "tynelBytesSet",
	"tynel.bytes.bytes_slice":           "tynelBytesSlice",
	"tynel.bytes.bytes_to_hex":          "tynelBytesToHex",
	"tynel.bytes.bytes_write_f32_le":    "tynelBytesWriteF32LE",
	"tynel.bytes.bytes_write_u16_le":    "tynelBytesWriteU16LE",
	"tynel.bytes.bytes_write_u32_be":    "tynelBytesWriteU32BE",
	"tynel.bytes.bytes_write_u32_le":    "tynelBytesWriteU32LE",

	"tynel.crypto.sha256_bytes":      "tynelCryptoSha256Bytes",
	"tynel.crypto.sha256_hex":        "tynelCryptoSha256Hex",
	"tynel.crypto.sha256_string_hex": "tynelCryptoSha256StringHex",

	"tynel.async.sleep":        "tynelAsyncSleep",
	"tynel.async.yield_now":    "tynelAsyncYieldNow",
	"tynel.async.runtime_gc":   "tynelAsyncRuntimeGC",
	"tynel.async.with_timeout": "tynelAsyncWithTimeout",

	"tynel.encoding.base64_encode":        "tynelEncodingBase64Encode",
	"tynel.encoding.base64_url_encode":    "tynelEncodingBase64UrlEncode",
	"tynel.encoding.hex_encode":           "tynelEncodingHexEncode",
	"tynel.encoding.utf8_encode":          "tynelEncodingUtf8Encode",
	"tynel.encoding.url_encode_component": "tynelEncodingUrlEncodeComponent",
	"tynel.encoding.url_encode_query":     "tynelEncodingUrlEncodeQuery",

	"tynel.regex.escape": "tynelRegexEscape",

	"tynel.app.backend_name":                "tynelAppBackendName",
	"tynel.app.is_main_thread":              "tynelAppIsMainThread",
	"tynel.app.quit":                        "tynelAppQuit",
	"tynel.app.create_window":               "tynelAppCreateWindow",
	"tynel.app.window_set_title":            "tynelAppWindowSetTitle",
	"tynel.app.window_resize":               "tynelAppWindowResize",
	"tynel.app.window_show":                 "tynelAppWindowShow",
	"tynel.app.window_hide":                 "tynelAppWindowHide",
	"tynel.app.window_close":                "tynelAppWindowClose",
	"tynel.app.window_width":                "tynelAppWindowWidth",
	"tynel.app.window_height":               "tynelAppWindowHeight",
	"tynel.app.window_scale":                "tynelAppWindowScale",
	"tynel.app.window_request_frame":        "tynelAppWindowRequestFrame",
	"tynel.app.window_is_frame_loop_active": "tynelAppWindowIsFrameLoopActive",
	"tynel.app.window_native_layer":         "tynelAppWindowNativeLayer",
	"tynel.app.poll_event_count":            "tynelAppPollEventCount",
	"tynel.app.poll_event_kind":             "tynelAppPollEventKind",
	"tynel.app.poll_event_window_id":        "tynelAppPollEventWindowID",
	"tynel.app.poll_event_x":                "tynelAppPollEventX",
	"tynel.app.poll_event_y":                "tynelAppPollEventY",
	"tynel.app.poll_event_delta_x":          "tynelAppPollEventDeltaX",
	"tynel.app.poll_event_delta_y":          "tynelAppPollEventDeltaY",
	"tynel.app.poll_event_width":            "tynelAppPollEventWidth",
	"tynel.app.poll_event_height":           "tynelAppPollEventHeight",
	"tynel.app.poll_event_scale":            "tynelAppPollEventScale",
	"tynel.app.poll_event_button":           "tynelAppPollEventButton",
	"tynel.app.poll_event_key_code":         "tynelAppPollEventKeyCode",
	"tynel.app.poll_event_modifiers":        "tynelAppPollEventModifiers",
	"tynel.app.poll_event_text":             "tynelAppPollEventText",
	"tynel.app.clipboard_read_text":         "tynelAppClipboardReadText",
	"tynel.app.clipboard_write_text":        "tynelAppClipboardWriteText",

	"tynel.gfx.create_renderer":      "tynelGfxCreateRenderer",
	"tynel.gfx.destroy_renderer":     "tynelGfxDestroyRenderer",
	"tynel.gfx.renderer_backend":     "tynelGfxRendererBackend",
	"tynel.gfx.present_layer":        "tynelGfxPresentLayer",
	"tynel.gfx.render_offscreen":     "tynelGfxRenderOffscreen",
	"tynel.gfx.last_draw_call_count": "tynelGfxLastDrawCallCount",
	"tynel.gfx.last_instance_count":  "tynelGfxLastInstanceCount",
	"tynel.gfx.last_frame_time_us":   "tynelGfxLastFrameTimeUs",
	"tynel.gfx.pack_rgba":            "tynelGfxPackRgba",
	"tynel.app.window_set_ime_rect":       "tynelAppWindowSetImeRect",
	"tynel.app.poll_event_preedit_start":  "tynelAppPollEventPreeditStart",
	"tynel.app.poll_event_preedit_end":    "tynelAppPollEventPreeditEnd",
	"tynel.font.layout_text":              "tynelFontLayoutText",
	"tynel.font.layout_destroy":           "tynelFontLayoutDestroy",
	"tynel.font.layout_backend":           "tynelFontLayoutBackend",
	"tynel.font.layout_width":             "tynelFontLayoutWidth",
	"tynel.font.layout_height":            "tynelFontLayoutHeight",
	"tynel.font.layout_line_count":        "tynelFontLayoutLineCount",
	"tynel.font.layout_hit_test":          "tynelFontLayoutHitTest",
	"tynel.font.layout_caret_x":           "tynelFontLayoutCaretX",
	"tynel.font.layout_caret_y":           "tynelFontLayoutCaretY",
	"tynel.font.layout_caret_height":      "tynelFontLayoutCaretHeight",
	"tynel.font.layout_selection_count":   "tynelFontLayoutSelectionCount",
	"tynel.font.layout_selection_x":       "tynelFontLayoutSelectionX",
	"tynel.font.layout_selection_y":       "tynelFontLayoutSelectionY",
	"tynel.font.layout_selection_width":   "tynelFontLayoutSelectionWidth",
	"tynel.font.layout_selection_height":  "tynelFontLayoutSelectionHeight",
	"tynel.font.layout_emit_glyphs":       "tynelFontLayoutEmitGlyphs",
	"tynel.font.atlas_r8_count":           "tynelFontAtlasR8Count",
	"tynel.font.atlas_color_count":        "tynelFontAtlasColorCount",
	"tynel.font.atlas_revision":           "tynelFontAtlasRevision",
}

// objectNativeSupportMap 记录由后端生成对象参数/结果包装器的支持函数。
var objectNativeSupportMap = map[string]string{
	"tynel.path.parse":              "tynelPathParse",
	"tynel.path.format":             "tynelPathFormat",
	"tynel.fs.append_text_file":     "tynelFsAppendTextFile",
	"tynel.fs.copy_file":            "tynelFsCopyFile",
	"tynel.fs.cwd":                  "tynelFsCwd",
	"tynel.fs.exists":               "tynelFsExists",
	"tynel.fs.mkdir":                "tynelFsMkdir",
	"tynel.fs.mkdir_all":            "tynelFsMkdirAll",
	"tynel.fs.read_dir":             "tynelFsReadDir",
	"tynel.fs.read_text_file":       "tynelFsReadTextFile",
	"tynel.fs.remove":               "tynelFsRemove",
	"tynel.fs.remove_all":           "tynelFsRemoveAll",
	"tynel.fs.rename":               "tynelFsRename",
	"tynel.fs.stat":                 "tynelFsStat",
	"tynel.fs.write_text_file":      "tynelFsWriteTextFile",
	"tynel.text.parse_int_radix":      "tynelTextParseIntRadix",
	"tynel.text.parse_number":         "tynelTextParseNumber",
	"tynel.text.utf16_offset_to_utf8": "tynelTextUtf16OffsetToUtf8",
	"tynel.text.utf8_offset_to_utf16": "tynelTextUtf8OffsetToUtf16",
	"tynel.time.format_utc_iso":       "tynelTimeFormatUtcIso",
	"tynel.time.from_utc_date_time":   "tynelTimeFromUtcDateTime",
	"tynel.time.parse_utc_iso":        "tynelTimeParseUtcIso",
	"tynel.time.to_utc_date_time":     "tynelTimeToUtcDateTime",
	"tynel.bytes.bytes_from_hex":      "tynelBytesFromHex",
	"tynel.bytes.bytes_to_utf8":       "tynelBytesToUtf8",
	"tynel.fs.make_temp_dir":          "tynelFsMakeTempDir",
	"tynel.fs.read_bytes_file":        "tynelFsReadBytesFile",
	"tynel.fs.realpath":               "tynelFsRealpath",
	"tynel.fs.symlink_target":         "tynelFsSymlinkTarget",
	"tynel.fs.write_bytes_file":       "tynelFsWriteBytesFile",
	"tynel.json.parse":                "tynelJsonParse",
	"tynel.json.stringify":            "tynelJsonStringify",
	"tynel.json.stringify_pretty":     "tynelJsonStringifyPretty",
	"tynel.io.read_stdin_all":         "tynelIOReadStdinAll",
	"tynel.io.read_stdin_line":        "tynelIOReadStdinLine",
	"tynel.io.read_stdin_bytes":       "tynelIOReadStdinBytes",
	"tynel.process.get_env":               "tynelProcessGetEnv",
	"tynel.process.cwd":                   "tynelProcessCwd",
	"tynel.process.exec":                  "tynelProcessExec",
	"tynel.encoding.base64_decode":        "tynelEncodingBase64Decode",
	"tynel.encoding.base64_url_decode":    "tynelEncodingBase64UrlDecode",
	"tynel.encoding.hex_decode":           "tynelEncodingHexDecode",
	"tynel.encoding.utf8_decode":          "tynelEncodingUtf8Decode",
	"tynel.encoding.url_decode_component": "tynelEncodingUrlDecodeComponent",
	"tynel.encoding.url_decode_query":     "tynelEncodingUrlDecodeQuery",
	"tynel.encoding.query_parse":          "tynelEncodingQueryParse",
	"tynel.encoding.query_stringify":      "tynelEncodingQueryStringify",
	"tynel.regex.compile":                 "tynelRegexCompile",
	"tynel.regex.compile_with_flags":      "tynelRegexCompileWithFlags",
	"tynel.regex.pattern":                 "tynelRegexPattern",
	"tynel.regex.test":                    "tynelRegexTest",
	"tynel.regex.find":                    "tynelRegexFind",
	"tynel.regex.find_all":                "tynelRegexFindAll",
	"tynel.regex.replace":                 "tynelRegexReplace",
	"tynel.regex.replace_all":             "tynelRegexReplaceAll",
	"tynel.regex.split":                   "tynelRegexSplit",
}

// jsonFactoryNatives 列出由 Go Fork 直接构造 JsonValue 判别联合的 6 项工厂原语。
var jsonFactoryNatives = []string{
	"tynel.json.null",
	"tynel.json.bool",
	"tynel.json.number",
	"tynel.json.string",
	"tynel.json.array",
	"tynel.json.object",
}

func isJsonFactoryNative(id string) bool {
	for _, item := range jsonFactoryNatives {
		if item == id {
			return true
		}
	}
	return false
}

func resultTypesFromSingle(t *irType) []*irType {
	if t == nil {
		return nil
	}
	return []*irType{t}
}

func newBridgeHelperFunc(baseName string, paramTypes, resultTypes []*irType, pos irPos) *irFunc {
	sym := irLookupLocalSym(baseName)
	for seq := 2; sym.Def != nil; seq++ {
		sym = irLookupLocalSym(fmt.Sprintf("%s$%d", baseName, seq))
	}
	paramFields := make([]*irField, len(paramTypes))
	for i, pt := range paramTypes {
		paramFields[i] = irNewField(pos, irLookupLocalSym(fmt.Sprintf("p%d", i)), pt)
	}
	resultFields := make([]*irField, len(resultTypes))
	for i, rt := range resultTypes {
		resultFields[i] = irNewField(pos, nil, rt)
	}
	return irCreateFunc(pos, sym, irNewSignature(paramFields, resultFields))
}

// objectNativeHelper 为返回或接受复合 NIR 对象（@tynel/path.parse / format、@tynel/fs
// 的 FsStatus / FsResult<T>、@tynel/time 的 UtcDateTime / TimeResult<T>）的原生绑定
// 生成静态类型 Go IR 包装函数，按 NIR info.fields 构造非空结果结构体，不依赖
// support.go 与 NIR 间的匿名结构体字段排序同步，亦无 any 装箱。
func (s *supportSymbols) objectNativeHelper(nativeID string, paramObjTypeID, resultObjTypeID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("%s#%d#%d", nativeID, paramObjTypeID, resultObjTypeID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	supportSym, ok := s.objectNatives[nativeID]
	if !ok {
		return nil, fmt.Errorf("未知的对象原生绑定 %q", nativeID)
	}
	var paramInfo, info *objectInfo
	if paramObjTypeID != 0 {
		var err error
		paramInfo, err = s.object(paramObjTypeID)
		if err != nil {
			return nil, fmt.Errorf("原生绑定 %q 的参数对象类型：%w", nativeID, err)
		}
	}
	if resultObjTypeID != 0 {
		var err error
		info, err = s.object(resultObjTypeID)
		if err != nil {
			return nil, fmt.Errorf("原生绑定 %q 的返回对象类型：%w", nativeID, err)
		}
	}

	strType := s.stringType
	boolType := irTypeBool()
	floatType := irTypeFloat64()
	strSliceType := irNewSlice(strType)
	bytesPtrType := irNewPtr(s.bytesType)

	var paramTypes []*irType
	var resultType *irType
	switch nativeID {
	case "tynel.path.parse":
		paramTypes, resultType = []*irType{strType}, info.ptrType
	case "tynel.path.format":
		paramTypes, resultType = []*irType{paramInfo.ptrType}, strType
	case "tynel.fs.cwd":
		resultType = info.ptrType
	case "tynel.fs.read_text_file", "tynel.fs.read_bytes_file", "tynel.fs.exists", "tynel.fs.stat", "tynel.fs.read_dir",
		"tynel.fs.mkdir", "tynel.fs.mkdir_all", "tynel.fs.remove", "tynel.fs.remove_all",
		"tynel.fs.realpath", "tynel.fs.symlink_target":
		paramTypes, resultType = []*irType{strType}, info.ptrType
	case "tynel.fs.write_text_file", "tynel.fs.append_text_file", "tynel.fs.rename", "tynel.fs.copy_file", "tynel.fs.make_temp_dir":
		paramTypes, resultType = []*irType{strType, strType}, info.ptrType
	case "tynel.fs.write_bytes_file":
		paramTypes, resultType = []*irType{strType, bytesPtrType}, info.ptrType
	case "tynel.bytes.bytes_to_utf8", "tynel.encoding.utf8_decode":
		paramTypes, resultType = []*irType{bytesPtrType}, info.ptrType
	case "tynel.bytes.bytes_from_hex", "tynel.encoding.base64_decode", "tynel.encoding.base64_url_decode", "tynel.encoding.hex_decode",
		"tynel.encoding.url_decode_component", "tynel.encoding.url_decode_query", "tynel.encoding.query_parse",
		"tynel.regex.compile":
		paramTypes, resultType = []*irType{strType}, info.ptrType
	case "tynel.regex.compile_with_flags":
		paramTypes, resultType = []*irType{strType, strType}, info.ptrType
	case "tynel.regex.pattern":
		paramTypes, resultType = []*irType{paramInfo.ptrType}, strType
	case "tynel.regex.test":
		paramTypes, resultType = []*irType{paramInfo.ptrType, strType}, boolType
	case "tynel.regex.find":
		paramTypes, resultType = []*irType{paramInfo.ptrType, strType}, info.ptrType
	case "tynel.regex.find_all":
		paramTypes, resultType = []*irType{paramInfo.ptrType, strType, floatType}, irNewSlice(info.ptrType)
	case "tynel.regex.replace", "tynel.regex.replace_all":
		paramTypes, resultType = []*irType{paramInfo.ptrType, strType, strType}, strType
	case "tynel.regex.split":
		paramTypes, resultType = []*irType{paramInfo.ptrType, strType, floatType}, strSliceType
	case "tynel.encoding.query_stringify":
		paramTypes, resultType = []*irType{irNewSlice(paramInfo.ptrType)}, strType
	case "tynel.time.to_utc_date_time", "tynel.time.format_utc_iso":
		paramTypes, resultType = []*irType{floatType}, info.ptrType
	case "tynel.time.parse_utc_iso", "tynel.text.parse_number":
		paramTypes, resultType = []*irType{strType}, info.ptrType
	case "tynel.text.parse_int_radix", "tynel.text.utf8_offset_to_utf16", "tynel.text.utf16_offset_to_utf8":
		paramTypes, resultType = []*irType{strType, floatType}, info.ptrType
	case "tynel.time.from_utc_date_time", "tynel.process.exec":
		paramTypes, resultType = []*irType{paramInfo.ptrType}, info.ptrType
	case "tynel.io.read_stdin_all", "tynel.io.read_stdin_line", "tynel.io.read_stdin_bytes", "tynel.process.cwd":
		resultType = info.ptrType
	default:
		return nil, fmt.Errorf("未支持的对象原生包装 %q", nativeID)
	}

	shortOp := strings.NewReplacer(".", "_", "-", "_").Replace(nativeID)
	baseName := fmt.Sprintf("_tynel_wrap_%s$p%d$r%d", shortOp, paramObjTypeID, resultObjTypeID)
	fn := newBridgeHelperFunc(baseName, paramTypes, resultTypesFromSingle(resultType), pos)

	localSeq := 0
	newLocal := func(name string, t *irType) *irName {
		localSeq++
		lsym := irNewLocalSym(fmt.Sprintf("_%s_%d", name, localSeq))
		return irNewLocal(fn, pos, lsym, t)
	}
	dotField := func(obj irNode, oi *objectInfo, name string) (irNode, error) {
		fsym, ok := oi.fields[name]
		if !ok {
			return nil, fmt.Errorf("%s 目标对象缺少字段 %q", nativeID, name)
		}
		return irNewSelector(pos, obj, fsym), nil
	}
	assignFields := func(obj irNode, oi *objectInfo, pairs []struct {
		name string
		val  irNode
	}) ([]irNode, error) {
		stmts := make([]irNode, 0, len(pairs))
		for _, pair := range pairs {
			sel, err := dotField(obj, oi, pair.name)
			if err != nil {
				return nil, err
			}
			stmts = append(stmts, irNewAssign(pos, sel, pair.val))
		}
		return stmts, nil
	}
	paramArgs := make([]irNode, len(paramTypes))
	for i := range paramTypes {
		paramArgs[i] = fn.Dcl[i]
	}

	var body []irNode
	if nativeID == "tynel.path.format" {
		args := make([]irNode, 0, 5)
		for _, fname := range []string{"root", "dir", "base", "ext", "name"} {
			sel, err := dotField(fn.Dcl[0], paramInfo, fname)
			if err != nil {
				return nil, err
			}
			args = append(args, sel)
		}
		body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, supportSym, args)}),
		}
	} else if nativeID == "tynel.encoding.query_stringify" {
		entries := fn.Dcl[0]
		n := newLocal("n", irTypeInt())
		keys := newLocal("keys", strSliceType)
		vals := newLocal("vals", strSliceType)
		idx := newLocal("i", irTypeInt())
		item := newLocal("item", paramInfo.ptrType)
		kSel, err := dotField(item, paramInfo, "key")
		if err != nil {
			return nil, err
		}
		vSel, err := dotField(item, paramInfo, "value")
		if err != nil {
			return nil, err
		}
		body = []irNode{
			irNewAssign(pos, n, irNewLen(pos, entries)),
			irNewAssign(pos, keys, irNewMakeSlice(pos, strSliceType, n)),
			irNewAssign(pos, vals, irNewMakeSlice(pos, strSliceType, n)),
			irNewAssign(pos, idx, irLitInt(pos, 0)),
			irNewFor(pos, []irNode{
				irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, idx, n)), []irNode{irNewBreak(pos, nil)}, nil),
				irNewAssign(pos, item, irNewIndex(pos, entries, idx)),
				irNewAssign(pos, irNewIndex(pos, keys, idx), kSel),
				irNewAssign(pos, irNewIndex(pos, vals, idx), vSel),
				irNewAssign(pos, idx, irNewBinary(pos, irOpAdd, idx, irLitInt(pos, 1))),
			}, nil),
			irNewReturn(pos, []irNode{irNewCall(pos, supportSym, []irNode{keys, vals})}),
		}
	} else if nativeID == "tynel.regex.pattern" || nativeID == "tynel.regex.test" ||
		nativeID == "tynel.regex.replace" || nativeID == "tynel.regex.replace_all" ||
		nativeID == "tynel.regex.split" {
		patSel, err := dotField(fn.Dcl[0], paramInfo, "_pattern")
		if err != nil {
			return nil, err
		}
		callArgs := make([]irNode, len(paramArgs))
		callArgs[0] = patSel
		copy(callArgs[1:], paramArgs[1:])
		body = []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, supportSym, callArgs)}),
		}
	} else if nativeID == "tynel.regex.find_all" {
		patSel, err := dotField(fn.Dcl[0], paramInfo, "_pattern")
		if err != nil {
			return nil, err
		}
		floatSliceType := irNewSlice(floatType)
		intSliceType := irNewSlice(irTypeInt())
		matchSliceType := irNewSlice(info.ptrType)
		textsV := newLocal("rtexts", strSliceType)
		startsV := newLocal("rstarts", floatSliceType)
		endsV := newLocal("rends", floatSliceType)
		flatV := newLocal("rflat", strSliceType)
		lensV := newLocal("rlens", intSliceType)
		n := newLocal("rn", irTypeInt())
		out := newLocal("rout", matchSliceType)
		idx := newLocal("ri", irTypeInt())
		gOff := newLocal("rgoff", irTypeInt())
		gLen := newLocal("rglen", irTypeInt())
		grps := newLocal("rgrps", strSliceType)
		gJ := newLocal("rgj", irTypeInt())
		mItem := newLocal("rm", info.ptrType)
		mAssigns, err := assignFields(mItem, info, []struct {
			name string
			val  irNode
		}{
			{"matched", irLitBool(pos, true)},
			{"text", irNewIndex(pos, textsV, idx)},
			{"start", irNewIndex(pos, startsV, idx)},
			{"end", irNewIndex(pos, endsV, idx)},
			{"groups", grps},
		})
		if err != nil {
			return nil, err
		}
		innerLoop := []irNode{
			irNewAssign(pos, gLen, irNewIndex(pos, lensV, idx)),
			irNewAssign(pos, grps, irNewMakeSlice(pos, strSliceType, gLen)),
			irNewAssign(pos, gJ, irLitInt(pos, 0)),
			irNewFor(pos, []irNode{
				irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, gJ, gLen)), []irNode{irNewBreak(pos, nil)}, nil),
				irNewAssign(pos, irNewIndex(pos, grps, gJ), irNewIndex(pos, flatV, irNewBinary(pos, irOpAdd, gOff, gJ))),
				irNewAssign(pos, gJ, irNewBinary(pos, irOpAdd, gJ, irLitInt(pos, 1))),
			}, nil),
			irNewAssign(pos, gOff, irNewBinary(pos, irOpAdd, gOff, gLen)),
			irNewAssign(pos, mItem, irNewAlloc(pos, info.structType)),
		}
		innerLoop = append(innerLoop, mAssigns...)
		innerLoop = append(innerLoop,
			irNewAssign(pos, irNewIndex(pos, out, idx), mItem),
			irNewAssign(pos, idx, irNewBinary(pos, irOpAdd, idx, irLitInt(pos, 1))),
		)
		body = []irNode{
			irNewAssignMulti(pos, []irNode{textsV, startsV, endsV, flatV, lensV}, irNewCall(pos, supportSym, []irNode{patSel, fn.Dcl[1], fn.Dcl[2]})),
			irNewAssign(pos, n, irNewLen(pos, textsV)),
			irNewAssign(pos, out, irNewMakeSlice(pos, matchSliceType, n)),
			irNewAssign(pos, idx, irLitInt(pos, 0)),
			irNewAssign(pos, gOff, irLitInt(pos, 0)),
			irNewFor(pos, append([]irNode{
				irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, idx, n)), []irNode{irNewBreak(pos, nil)}, nil),
			}, innerLoop...), nil),
			irNewReturn(pos, []irNode{out}),
		}
	} else {
		callArgs := paramArgs
		if nativeID == "tynel.time.from_utc_date_time" {
			callArgs = make([]irNode, 0, 7)
			for _, fname := range []string{"year", "month", "day", "hour", "minute", "second", "millisecond"} {
				sel, err := dotField(fn.Dcl[0], paramInfo, fname)
				if err != nil {
					return nil, err
				}
				callArgs = append(callArgs, sel)
			}
		} else if nativeID == "tynel.process.exec" {
			callArgs = make([]irNode, 0, 7)
			for _, fname := range []string{"program", "args", "cwd", "env", "clearEnv", "stdin", "timeoutMs"} {
				sel, err := dotField(fn.Dcl[0], paramInfo, fname)
				if err != nil {
					return nil, err
				}
				callArgs = append(callArgs, sel)
			}
		} else if nativeID == "tynel.regex.find" {
			patSel, err := dotField(fn.Dcl[0], paramInfo, "_pattern")
			if err != nil {
				return nil, err
			}
			callArgs = []irNode{patSel, fn.Dcl[1]}
		}

		type retSlot struct {
			name string
			typ  *irType
		}
		var slots []retSlot
		switch nativeID {
		case "tynel.path.parse":
			slots = []retSlot{
				{"root", strType}, {"dir", strType}, {"base", strType}, {"ext", strType}, {"name", strType},
			}
		case "tynel.fs.read_text_file", "tynel.fs.cwd", "tynel.fs.realpath", "tynel.fs.symlink_target", "tynel.fs.make_temp_dir":
			slots = []retSlot{{"ok", boolType}, {"val", strType}, {"code", strType}, {"err", strType}}
		case "tynel.fs.read_bytes_file":
			slots = []retSlot{{"ok", boolType}, {"val", bytesPtrType}, {"code", strType}, {"err", strType}}
		case "tynel.fs.exists":
			slots = []retSlot{{"ok", boolType}, {"val", boolType}, {"code", strType}, {"err", strType}}
		case "tynel.fs.read_dir":
			slots = []retSlot{{"ok", boolType}, {"val", strSliceType}, {"code", strType}, {"err", strType}}
		case "tynel.fs.stat":
			slots = []retSlot{
				{"ok", boolType}, {"isFile", boolType}, {"isDir", boolType}, {"size", floatType},
				{"code", strType}, {"err", strType},
			}
		case "tynel.time.format_utc_iso", "tynel.bytes.bytes_to_utf8", "tynel.process.cwd",
			"tynel.encoding.utf8_decode", "tynel.encoding.url_decode_component", "tynel.encoding.url_decode_query":
			slots = []retSlot{{"ok", boolType}, {"val", strType}, {"err", strType}}
		case "tynel.io.read_stdin_all", "tynel.io.read_stdin_line":
			slots = []retSlot{{"ok", boolType}, {"val", strType}, {"eof", boolType}, {"err", strType}}
		case "tynel.io.read_stdin_bytes":
			slots = []retSlot{{"ok", boolType}, {"val", bytesPtrType}, {"eof", boolType}, {"err", strType}}
		case "tynel.process.exec":
			slots = []retSlot{{"ok", boolType}, {"exitCode", floatType}, {"stdout", strType}, {"stderr", strType}, {"timedOut", boolType}, {"errorMessage", strType}}
		case "tynel.bytes.bytes_from_hex", "tynel.encoding.base64_decode", "tynel.encoding.base64_url_decode", "tynel.encoding.hex_decode":
			slots = []retSlot{{"ok", boolType}, {"val", bytesPtrType}, {"err", strType}}
		case "tynel.encoding.query_parse":
			slots = []retSlot{{"ok", boolType}, {"keys", strSliceType}, {"vals", strSliceType}, {"err", strType}}
		case "tynel.regex.compile", "tynel.regex.compile_with_flags":
			slots = []retSlot{{"ok", boolType}, {"pat", strType}, {"err", strType}}
		case "tynel.regex.find":
			slots = []retSlot{{"matched", boolType}, {"text", strType}, {"start", floatType}, {"end", floatType}, {"groups", strSliceType}}
		case "tynel.time.parse_utc_iso", "tynel.time.from_utc_date_time",
			"tynel.text.parse_number", "tynel.text.parse_int_radix",
			"tynel.text.utf8_offset_to_utf16", "tynel.text.utf16_offset_to_utf8":
			slots = []retSlot{{"ok", boolType}, {"val", floatType}, {"err", strType}}
		case "tynel.time.to_utc_date_time":
			slots = []retSlot{
				{"ok", boolType},
				{"year", floatType}, {"month", floatType}, {"day", floatType},
				{"hour", floatType}, {"minute", floatType}, {"second", floatType},
				{"millisecond", floatType}, {"weekday", floatType},
				{"err", strType},
			}
		default: // FsStatus
			slots = []retSlot{{"ok", boolType}, {"code", strType}, {"err", strType}}
		}
		vars := make([]*irName, len(slots))
		lhs := make([]irNode, len(slots))
		for i, sl := range slots {
			v := newLocal(sl.name, sl.typ)
			vars[i] = v
			lhs[i] = v
		}
		call := irNewCall(pos, supportSym, callArgs)
		body = append(body, irNewAssignMulti(pos, lhs, call))

		res := newLocal("res", info.ptrType)
		body = append(body, irNewAssign(pos, res, irNewAlloc(pos, info.structType)))

		switch nativeID {
		case "tynel.path.parse":
			assigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"root", vars[0]}, {"dir", vars[1]}, {"base", vars[2]}, {"ext", vars[3]}, {"name", vars[4]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, assigns...)
		case "tynel.fs.stat":
			valType, ok := info.fieldTypes["value"]
			if !ok {
				return nil, fmt.Errorf("%s 目标对象缺少 field value", nativeID)
			}
			statInfo, ok := s.byPointer[valType]
			if !ok {
				return nil, fmt.Errorf("%s 的 value 字段不是已知对象类型", nativeID)
			}
			st := newLocal("stat", statInfo.ptrType)
			body = append(body, irNewAssign(pos, st, irNewAlloc(pos, statInfo.structType)))
			statAssigns, err := assignFields(st, statInfo, []struct {
				name string
				val  irNode
			}{
				{"isFile", vars[1]}, {"isDir", vars[2]}, {"size", vars[3]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, statAssigns...)
			resAssigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"ok", vars[0]}, {"value", st}, {"code", vars[4]}, {"error", vars[5]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, resAssigns...)
		case "tynel.fs.read_text_file", "tynel.fs.read_bytes_file", "tynel.fs.cwd", "tynel.fs.exists", "tynel.fs.read_dir",
			"tynel.fs.realpath", "tynel.fs.symlink_target", "tynel.fs.make_temp_dir":
			assigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"ok", vars[0]}, {"value", vars[1]}, {"code", vars[2]}, {"error", vars[3]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, assigns...)
		case "tynel.io.read_stdin_all", "tynel.io.read_stdin_line", "tynel.io.read_stdin_bytes":
			assigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"ok", vars[0]}, {"value", vars[1]}, {"eof", vars[2]}, {"error", vars[3]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, assigns...)
		case "tynel.process.exec":
			assigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"ok", vars[0]}, {"exitCode", vars[1]}, {"stdout", vars[2]}, {"stderr", vars[3]}, {"timedOut", vars[4]}, {"errorMessage", vars[5]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, assigns...)
		case "tynel.time.format_utc_iso", "tynel.time.parse_utc_iso", "tynel.time.from_utc_date_time",
			"tynel.text.parse_number", "tynel.text.parse_int_radix",
			"tynel.text.utf8_offset_to_utf16", "tynel.text.utf16_offset_to_utf8",
			"tynel.bytes.bytes_to_utf8", "tynel.bytes.bytes_from_hex", "tynel.process.cwd",
			"tynel.encoding.base64_decode", "tynel.encoding.base64_url_decode", "tynel.encoding.hex_decode",
			"tynel.encoding.utf8_decode", "tynel.encoding.url_decode_component", "tynel.encoding.url_decode_query":
			assigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"ok", vars[0]}, {"value", vars[1]}, {"error", vars[2]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, assigns...)
		case "tynel.encoding.query_parse":
			valType, ok := info.fieldTypes["value"]
			if !ok || !irIsSliceType(valType) {
				return nil, fmt.Errorf("%s 目标对象缺少数组字段 value", nativeID)
			}
			entryInfo, ok := s.byPointer[valType.Elem()]
			if !ok {
				return nil, fmt.Errorf("%s 的 value 元素不是已知对象类型", nativeID)
			}
			n := newLocal("qn", irTypeInt())
			entries := newLocal("qentries", valType)
			idx := newLocal("qi", irTypeInt())
			entry := newLocal("qitem", entryInfo.ptrType)
			kSel, err := dotField(entry, entryInfo, "key")
			if err != nil {
				return nil, err
			}
			vSel, err := dotField(entry, entryInfo, "value")
			if err != nil {
				return nil, err
			}
			body = append(body,
				irNewAssign(pos, n, irNewLen(pos, vars[1])),
				irNewAssign(pos, entries, irNewMakeSlice(pos, valType, n)),
				irNewAssign(pos, idx, irLitInt(pos, 0)),
				irNewFor(pos, []irNode{
					irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, idx, n)), []irNode{irNewBreak(pos, nil)}, nil),
					irNewAssign(pos, entry, irNewAlloc(pos, entryInfo.structType)),
					irNewAssign(pos, kSel, irNewIndex(pos, vars[1], idx)),
					irNewAssign(pos, vSel, irNewIndex(pos, vars[2], idx)),
					irNewAssign(pos, irNewIndex(pos, entries, idx), entry),
					irNewAssign(pos, idx, irNewBinary(pos, irOpAdd, idx, irLitInt(pos, 1))),
				}, nil),
			)
			resAssigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"ok", vars[0]}, {"value", entries}, {"error", vars[3]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, resAssigns...)
		case "tynel.regex.compile", "tynel.regex.compile_with_flags":
			valType, ok := info.fieldTypes["value"]
			if !ok {
				return nil, fmt.Errorf("%s 目标对象缺少 field value", nativeID)
			}
			reInfo, ok := s.byPointer[valType]
			if !ok {
				return nil, fmt.Errorf("%s 的 value 字段不是已知对象类型", nativeID)
			}
			reObj := newLocal("re", reInfo.ptrType)
			body = append(body, irNewAssign(pos, reObj, irNewAlloc(pos, reInfo.structType)))
			reAssigns, err := assignFields(reObj, reInfo, []struct {
				name string
				val  irNode
			}{
				{"_regexBrand", irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "regex")})},
				{"_pattern", vars[1]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, reAssigns...)
			resAssigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"ok", vars[0]}, {"value", reObj}, {"error", vars[2]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, resAssigns...)
		case "tynel.regex.find":
			assigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"matched", vars[0]}, {"text", vars[1]}, {"start", vars[2]}, {"end", vars[3]}, {"groups", vars[4]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, assigns...)
		case "tynel.time.to_utc_date_time":
			valType, ok := info.fieldTypes["value"]
			if !ok {
				return nil, fmt.Errorf("%s 目标对象缺少 field value", nativeID)
			}
			dtInfo, ok := s.byPointer[valType]
			if !ok {
				return nil, fmt.Errorf("%s 的 value 字段不是已知对象类型", nativeID)
			}
			dt := newLocal("dt", dtInfo.ptrType)
			body = append(body, irNewAssign(pos, dt, irNewAlloc(pos, dtInfo.structType)))
			dtAssigns, err := assignFields(dt, dtInfo, []struct {
				name string
				val  irNode
			}{
				{"year", vars[1]}, {"month", vars[2]}, {"day", vars[3]},
				{"hour", vars[4]}, {"minute", vars[5]}, {"second", vars[6]},
				{"millisecond", vars[7]}, {"weekday", vars[8]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, dtAssigns...)
			resAssigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"ok", vars[0]}, {"value", dt}, {"error", vars[9]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, resAssigns...)
		default:
			assigns, err := assignFields(res, info, []struct {
				name string
				val  irNode
			}{
				{"ok", vars[0]}, {"code", vars[1]}, {"error", vars[2]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, assigns...)
		}
		body = append(body, irNewReturn(pos, []irNode{res}))
	}

	fn.Body = body
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)
	return fn, nil
}

type jsonUnionLayout struct {
	union   *unionInfo
	nullTag int
	nullObj *objectInfo
	nullSym *irSym
	boolTag int
	boolObj *objectInfo
	boolSym *irSym
	numTag  int
	numObj  *objectInfo
	numSym  *irSym
	strTag  int
	strObj  *objectInfo
	strSym  *irSym
	arrTag  int
	arrObj  *objectInfo
	arrSym  *irSym
	arrList *listInfo
	objTag  int
	objObj  *objectInfo
	objSym  *irSym
	objMap  *mapInfo
}

func (s *supportSymbols) resolveJsonUnion(unionID typeID) (*jsonUnionLayout, error) {
	uInfo, err := s.union(unionID)
	if err != nil {
		return nil, fmt.Errorf("JsonValue 联合类型：%w", err)
	}
	if len(uInfo.members) != 6 {
		return nil, fmt.Errorf("JsonValue 联合 %d 需要 6 个成员，实际 %d 个", unionID, len(uInfo.members))
	}
	l := &jsonUnionLayout{union: uInfo}
	for _, mid := range uInfo.members {
		obj, err := s.object(mid)
		if err != nil {
			return nil, fmt.Errorf("JsonValue 成员 %d：%w", mid, err)
		}
		tag := uInfo.tags[mid]
		psym := uInfo.payloadField[mid]
		switch len(obj.fields) {
		case 1:
			l.nullTag, l.nullObj, l.nullSym = tag, obj, psym
		case 2:
			if vt, ok := obj.fieldTypes["value"]; ok {
				switch vt {
				case irTypeBool():
					l.boolTag, l.boolObj, l.boolSym = tag, obj, psym
				case irTypeFloat64():
					l.numTag, l.numObj, l.numSym = tag, obj, psym
				case s.stringType:
					l.strTag, l.strObj, l.strSym = tag, obj, psym
				}
			} else if _, ok := obj.fieldTypes["items"]; ok {
				li, err := s.listForElem(unionID)
				if err != nil {
					return nil, fmt.Errorf("JsonArray.items：%w", err)
				}
				l.arrTag, l.arrObj, l.arrSym, l.arrList = tag, obj, psym, li
			} else if _, ok := obj.fieldTypes["entries"]; ok {
				mi, err := s.mapForKeyElem(typeString, unionID)
				if err != nil {
					return nil, fmt.Errorf("JsonObject.entries：%w", err)
				}
				l.objTag, l.objObj, l.objSym, l.objMap = tag, obj, psym, mi
			}
		}
	}
	if l.nullObj == nil || l.boolObj == nil || l.numObj == nil || l.strObj == nil || l.arrObj == nil || l.objObj == nil {
		return nil, fmt.Errorf("JsonValue 联合 %d 缺少必需分支布局", unionID)
	}
	return l, nil
}

func (s *supportSymbols) jsonFactoryHelper(nativeID string, unionTypeID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("%s#u%d", nativeID, unionTypeID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	layout, err := s.resolveJsonUnion(unionTypeID)
	if err != nil {
		return nil, err
	}
	var paramTypes []*irType
	var obj *objectInfo
	var tag int
	var psym *irSym
	var kindStr, valField string
	switch nativeID {
	case "tynel.json.null":
		obj, tag, psym, kindStr = layout.nullObj, layout.nullTag, layout.nullSym, "null"
	case "tynel.json.bool":
		paramTypes = []*irType{irTypeBool()}
		obj, tag, psym, kindStr, valField = layout.boolObj, layout.boolTag, layout.boolSym, "boolean", "value"
	case "tynel.json.number":
		paramTypes = []*irType{irTypeFloat64()}
		obj, tag, psym, kindStr, valField = layout.numObj, layout.numTag, layout.numSym, "number", "value"
	case "tynel.json.string":
		paramTypes = []*irType{s.stringType}
		obj, tag, psym, kindStr, valField = layout.strObj, layout.strTag, layout.strSym, "string", "value"
	case "tynel.json.array":
		paramTypes = []*irType{layout.arrList.ptrType}
		obj, tag, psym, kindStr, valField = layout.arrObj, layout.arrTag, layout.arrSym, "array", "items"
	case "tynel.json.object":
		paramTypes = []*irType{layout.objMap.ptrType}
		obj, tag, psym, kindStr, valField = layout.objObj, layout.objTag, layout.objSym, "object", "entries"
	default:
		return nil, fmt.Errorf("未知的 JSON 工厂绑定 %q", nativeID)
	}
	shortOp := strings.NewReplacer(".", "_").Replace(nativeID)
	fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_wrap_%s$u%d", shortOp, unionTypeID), paramTypes, []*irType{layout.union.ptrType}, pos)
	branch := irNewLocal(fn, pos, irNewLocalSym("_branch"), obj.ptrType)
	u := irNewLocal(fn, pos, irNewLocalSym("_u"), layout.union.ptrType)
	body := []irNode{
		irNewAssign(pos, branch, irNewAlloc(pos, obj.structType)),
		irNewAssign(pos, irNewSelector(pos, branch, obj.fields["kind"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, kindStr)})),
	}
	if valField != "" {
		body = append(body, irNewAssign(pos, irNewSelector(pos, branch, obj.fields[valField]), fn.Dcl[0]))
	}
	body = append(body,
		irNewAssign(pos, u, irNewAlloc(pos, layout.union.structType)),
		irNewAssign(pos, irNewSelector(pos, u, layout.union.tagField), irLitInt32(pos, tag)),
		irNewAssign(pos, irNewSelector(pos, u, psym), branch),
		irNewReturn(pos, []irNode{u}),
	)
	fn.Body = body
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)
	return fn, nil
}

func (s *supportSymbols) jsonFromRtHelper(layout *jsonUnionLayout, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("_json_from_rt#u%d", layout.union.id)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	rtPtr := irNewPtr(s.jsonValueType)
	fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_json_from_rt$u%d", layout.union.id), []*irType{rtPtr}, []*irType{layout.union.ptrType}, pos)
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)

	mapNewFn, err := s.collectionHelper(nil, "tynel.collections.map_new", []typeID{typeString, typeID(layout.union.id)}, 0, pos)
	if err != nil {
		return nil, err
	}
	mapSetFn, err := s.collectionHelper(nil, "tynel.collections.map_set", []typeID{typeString, typeID(layout.union.id)}, 0, pos)
	if err != nil {
		return nil, err
	}

	localSeq := 0
	newLocal := func(name string, t *irType) *irName {
		localSeq++
		return irNewLocal(fn, pos, irNewLocalSym(fmt.Sprintf("_%s_%d", name, localSeq)), t)
	}
	makeBranch := func(obj *objectInfo, tag int, psym *irSym, kindStr, valField string, valNode irNode) []irNode {
		br := newLocal("br", obj.ptrType)
		u := newLocal("u", layout.union.ptrType)
		stmts := []irNode{
			irNewAssign(pos, br, irNewAlloc(pos, obj.structType)),
			irNewAssign(pos, irNewSelector(pos, br, obj.fields["kind"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, kindStr)})),
		}
		if valField != "" {
			stmts = append(stmts, irNewAssign(pos, irNewSelector(pos, br, obj.fields[valField]), valNode))
		}
		stmts = append(stmts,
			irNewAssign(pos, u, irNewAlloc(pos, layout.union.structType)),
			irNewAssign(pos, irNewSelector(pos, u, layout.union.tagField), irLitInt32(pos, tag)),
			irNewAssign(pos, irNewSelector(pos, u, psym), br),
			irNewReturn(pos, []irNode{u}),
		)
		return stmts
	}

	v := fn.Dcl[0]
	kind := newLocal("kind", irTypeInt32())

	// Array branch
	arrN := newLocal("an", irTypeInt())
	arrItems := newLocal("aitems", layout.arrList.sliceType)
	arrI := newLocal("ai", irTypeInt())
	arrLst := newLocal("alst", layout.arrList.ptrType)
	arrBody := []irNode{
		irNewAssign(pos, arrN, irNewCall(pos, s.jsonArrLen, []irNode{v})),
		irNewAssign(pos, arrItems, irNewMakeSlice(pos, layout.arrList.sliceType, arrN)),
		irNewAssign(pos, arrI, irLitInt(pos, 0)),
		irNewFor(pos, []irNode{
			irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, arrI, arrN)), []irNode{irNewBreak(pos, nil)}, nil),
			irNewAssign(pos, irNewIndex(pos, arrItems, arrI), irNewCall(pos, fn.Nname, []irNode{irNewCall(pos, s.jsonArrGet, []irNode{v, arrI})})),
			irNewAssign(pos, arrI, irNewBinary(pos, irOpAdd, arrI, irLitInt(pos, 1))),
		}, nil),
		irNewAssign(pos, arrLst, irNewAlloc(pos, layout.arrList.structType)),
		irNewAssign(pos, irNewSelector(pos, arrLst, layout.arrList.itemsField), arrItems),
	}
	arrBody = append(arrBody, makeBranch(layout.arrObj, layout.arrTag, layout.arrSym, "array", "items", arrLst)...)

	// Object branch
	objN := newLocal("on", irTypeInt())
	objI := newLocal("oi", irTypeInt())
	objMap := newLocal("omap", layout.objMap.ptrType)
	objBody := []irNode{
		irNewAssign(pos, objMap, irNewCall(pos, mapNewFn.Nname, nil)),
		irNewAssign(pos, objN, irNewCall(pos, s.jsonObjLen, []irNode{v})),
		irNewAssign(pos, objI, irLitInt(pos, 0)),
		irNewFor(pos, []irNode{
			irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, objI, objN)), []irNode{irNewBreak(pos, nil)}, nil),
			irNewCall(pos, mapSetFn.Nname, []irNode{
				objMap,
				irNewCall(pos, s.jsonObjKey, []irNode{v, objI}),
				irNewCall(pos, fn.Nname, []irNode{irNewCall(pos, s.jsonObjVal, []irNode{v, objI})}),
			}),
			irNewAssign(pos, objI, irNewBinary(pos, irOpAdd, objI, irLitInt(pos, 1))),
		}, nil),
	}
	objBody = append(objBody, makeBranch(layout.objObj, layout.objTag, layout.objSym, "object", "entries", objMap)...)

	fn.Body = []irNode{
		irNewAssign(pos, kind, irNewCall(pos, s.jsonKind, []irNode{v})),
		irNewIf(pos, irNewBinary(pos, irOpEQ, kind, irLitInt32(pos, 1)), makeBranch(layout.boolObj, layout.boolTag, layout.boolSym, "boolean", "value", irNewCall(pos, s.jsonBool, []irNode{v})), nil),
		irNewIf(pos, irNewBinary(pos, irOpEQ, kind, irLitInt32(pos, 2)), makeBranch(layout.numObj, layout.numTag, layout.numSym, "number", "value", irNewCall(pos, s.jsonNum, []irNode{v})), nil),
		irNewIf(pos, irNewBinary(pos, irOpEQ, kind, irLitInt32(pos, 3)), makeBranch(layout.strObj, layout.strTag, layout.strSym, "string", "value", irNewCall(pos, s.jsonStr, []irNode{v})), nil),
		irNewIf(pos, irNewBinary(pos, irOpEQ, kind, irLitInt32(pos, 4)), arrBody, nil),
		irNewIf(pos, irNewBinary(pos, irOpEQ, kind, irLitInt32(pos, 5)), objBody, nil),
	}
	fn.Body = append(fn.Body, makeBranch(layout.nullObj, layout.nullTag, layout.nullSym, "null", "", nil)...)
	return fn, nil
}

func (s *supportSymbols) jsonToRtHelper(layout *jsonUnionLayout, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("_json_to_rt#u%d", layout.union.id)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	rtPtr := irNewPtr(s.jsonValueType)
	fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_json_to_rt$u%d", layout.union.id), []*irType{layout.union.ptrType, irTypeInt()}, []*irType{rtPtr, irTypeBool()}, pos)
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)

	localSeq := 0
	newLocal := func(name string, t *irType) *irName {
		localSeq++
		return irNewLocal(fn, pos, irNewLocalSym(fmt.Sprintf("_%s_%d", name, localSeq)), t)
	}
	u := fn.Dcl[0]
	depth := fn.Dcl[1]
	tag := newLocal("tag", irTypeInt32())
	nextDepth := newLocal("nd", irTypeInt())

	// Array conversion
	aXS := newLocal("axs", layout.arrList.sliceType)
	aN := newLocal("an", irTypeInt())
	aOut := newLocal("aout", rtPtr)
	aI := newLocal("ai", irTypeInt())
	aElem := newLocal("ae", rtPtr)
	aOk := newLocal("aok", irTypeBool())
	arrBody := []irNode{
		irNewAssign(pos, aXS, irNewSelector(pos, irNewSelector(pos, irNewSelector(pos, u, layout.arrSym), layout.arrObj.fields["items"]), layout.arrList.itemsField)),
		irNewAssign(pos, aN, irNewLen(pos, aXS)),
		irNewAssign(pos, aOut, irNewCall(pos, s.jsonMakeArray, []irNode{aN})),
		irNewAssign(pos, aI, irLitInt(pos, 0)),
		irNewFor(pos, []irNode{
			irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, aI, aN)), []irNode{irNewBreak(pos, nil)}, nil),
			irNewAssignMulti(pos, []irNode{aElem, aOk}, irNewCall(pos, fn.Nname, []irNode{irNewIndex(pos, aXS, aI), nextDepth})),
			irNewIf(pos, irNewNot(pos, aOk), []irNode{irNewReturn(pos, []irNode{irNewCall(pos, s.jsonMakeNull, nil), irLitBool(pos, false)})}, nil),
			irNewCall(pos, s.jsonArraySet, []irNode{aOut, aI, aElem}),
			irNewAssign(pos, aI, irNewBinary(pos, irOpAdd, aI, irLitInt(pos, 1))),
		}, nil),
		irNewReturn(pos, []irNode{aOut, irLitBool(pos, true)}),
	}

	// Object conversion
	oMap := newLocal("omap", layout.objMap.ptrType)
	oOut := newLocal("oout", rtPtr)
	oN := newLocal("on", irTypeInt())
	oI := newLocal("oi", irTypeInt())
	oDst := newLocal("odst", irTypeInt())
	oElem := newLocal("oe", rtPtr)
	oOk := newLocal("ook", irTypeBool())
	objBody := []irNode{
		irNewAssign(pos, oMap, irNewSelector(pos, irNewSelector(pos, u, layout.objSym), layout.objObj.fields["entries"])),
		irNewAssign(pos, oOut, irNewCall(pos, s.jsonMakeObject, []irNode{irNewSelector(pos, oMap, layout.objMap.sizeField)})),
		irNewAssign(pos, oN, irNewLen(pos, irNewSelector(pos, oMap, layout.objMap.keysField))),
		irNewAssign(pos, oI, irLitInt(pos, 0)),
		irNewAssign(pos, oDst, irLitInt(pos, 0)),
		irNewFor(pos, []irNode{
			irNewIf(pos, irNewNot(pos, irNewBinary(pos, irOpLT, oI, oN)), []irNode{irNewBreak(pos, nil)}, nil),
			irNewIf(pos, irNewIndex(pos, irNewSelector(pos, oMap, layout.objMap.aliveField), oI), []irNode{
				irNewAssignMulti(pos, []irNode{oElem, oOk}, irNewCall(pos, fn.Nname, []irNode{irNewIndex(pos, irNewSelector(pos, oMap, layout.objMap.valsField), oI), nextDepth})),
				irNewIf(pos, irNewNot(pos, oOk), []irNode{irNewReturn(pos, []irNode{irNewCall(pos, s.jsonMakeNull, nil), irLitBool(pos, false)})}, nil),
				irNewCall(pos, s.jsonObjectSet, []irNode{oOut, oDst, irNewIndex(pos, irNewSelector(pos, oMap, layout.objMap.keysField), oI), oElem}),
				irNewAssign(pos, oDst, irNewBinary(pos, irOpAdd, oDst, irLitInt(pos, 1))),
			}, nil),
			irNewAssign(pos, oI, irNewBinary(pos, irOpAdd, oI, irLitInt(pos, 1))),
		}, nil),
		irNewReturn(pos, []irNode{oOut, irLitBool(pos, true)}),
	}

	fn.Body = []irNode{
		irNewIf(pos, irNewBinary(pos, irOpGT, depth, irLitInt(pos, 1024)), []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.jsonMakeNull, nil), irLitBool(pos, false)}),
		}, nil),
		irNewAssign(pos, nextDepth, irNewBinary(pos, irOpAdd, depth, irLitInt(pos, 1))),
		irNewAssign(pos, tag, irNewSelector(pos, u, layout.union.tagField)),
		irNewIf(pos, irNewBinary(pos, irOpEQ, tag, irLitInt32(pos, layout.boolTag)), []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.jsonMakeBool, []irNode{irNewSelector(pos, irNewSelector(pos, u, layout.boolSym), layout.boolObj.fields["value"])}), irLitBool(pos, true)}),
		}, nil),
		irNewIf(pos, irNewBinary(pos, irOpEQ, tag, irLitInt32(pos, layout.numTag)), []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.jsonMakeNumber, []irNode{irNewSelector(pos, irNewSelector(pos, u, layout.numSym), layout.numObj.fields["value"])}), irLitBool(pos, true)}),
		}, nil),
		irNewIf(pos, irNewBinary(pos, irOpEQ, tag, irLitInt32(pos, layout.strTag)), []irNode{
			irNewReturn(pos, []irNode{irNewCall(pos, s.jsonMakeString, []irNode{irNewSelector(pos, irNewSelector(pos, u, layout.strSym), layout.strObj.fields["value"])}), irLitBool(pos, true)}),
		}, nil),
		irNewIf(pos, irNewBinary(pos, irOpEQ, tag, irLitInt32(pos, layout.arrTag)), arrBody, nil),
		irNewIf(pos, irNewBinary(pos, irOpEQ, tag, irLitInt32(pos, layout.objTag)), objBody, nil),
		irNewReturn(pos, []irNode{irNewCall(pos, s.jsonMakeNull, nil), irLitBool(pos, true)}),
	}
	return fn, nil
}

func (s *supportSymbols) jsonObjectNativeHelper(nativeID string, paramUnionID, resultObjTypeID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("%s#u%d#r%d", nativeID, paramUnionID, resultObjTypeID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	supportSym, ok := s.objectNatives[nativeID]
	if !ok {
		return nil, fmt.Errorf("未知的 JSON 原生绑定 %q", nativeID)
	}
	info, err := s.object(resultObjTypeID)
	if err != nil {
		return nil, fmt.Errorf("原生绑定 %q 的返回对象类型：%w", nativeID, err)
	}
	rtPtr := irNewPtr(s.jsonValueType)
	shortOp := strings.NewReplacer(".", "_").Replace(nativeID)

	if nativeID == "tynel.json.parse" {
		valType, ok := info.fieldTypes["value"]
		if !ok {
			return nil, fmt.Errorf("tynel.json.parse 返回对象缺少 value 字段")
		}
		uInfo, ok := s.unionByPtr[valType]
		if !ok {
			return nil, fmt.Errorf("tynel.json.parse 的 value 字段不是已知联合类型")
		}
		layout, err := s.resolveJsonUnion(typeID(uInfo.id))
		if err != nil {
			return nil, err
		}
		fromRt, err := s.jsonFromRtHelper(layout, pos)
		if err != nil {
			return nil, err
		}
		fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_wrap_%s$r%d", shortOp, resultObjTypeID), []*irType{s.stringType}, []*irType{info.ptrType}, pos)
		okV := irNewLocal(fn, pos, irNewLocalSym("_ok"), irTypeBool())
		rtV := irNewLocal(fn, pos, irNewLocalSym("_rtv"), rtPtr)
		errV := irNewLocal(fn, pos, irNewLocalSym("_err"), s.stringType)
		offV := irNewLocal(fn, pos, irNewLocalSym("_off"), irTypeFloat64())
		lineV := irNewLocal(fn, pos, irNewLocalSym("_line"), irTypeFloat64())
		colV := irNewLocal(fn, pos, irNewLocalSym("_col"), irTypeFloat64())
		res := irNewLocal(fn, pos, irNewLocalSym("_res"), info.ptrType)
		fn.Body = []irNode{
			irNewAssignMulti(pos, []irNode{okV, rtV, errV, offV, lineV, colV}, irNewCall(pos, supportSym, []irNode{fn.Dcl[0]})),
			irNewAssign(pos, res, irNewAlloc(pos, info.structType)),
			irNewAssign(pos, irNewSelector(pos, res, info.fields["ok"]), okV),
			irNewAssign(pos, irNewSelector(pos, res, info.fields["value"]), irNewCall(pos, fromRt.Nname, []irNode{rtV})),
			irNewAssign(pos, irNewSelector(pos, res, info.fields["errorMessage"]), errV),
			irNewAssign(pos, irNewSelector(pos, res, info.fields["offset"]), offV),
			irNewAssign(pos, irNewSelector(pos, res, info.fields["line"]), lineV),
			irNewAssign(pos, irNewSelector(pos, res, info.fields["column"]), colV),
			irNewReturn(pos, []irNode{res}),
		}
		s.collFuncs[key] = fn
		s.collOrder = append(s.collOrder, fn)
		return fn, nil
	}

	layout, err := s.resolveJsonUnion(paramUnionID)
	if err != nil {
		return nil, err
	}
	toRt, err := s.jsonToRtHelper(layout, pos)
	if err != nil {
		return nil, err
	}
	paramTypes := []*irType{layout.union.ptrType}
	if nativeID == "tynel.json.stringify_pretty" {
		paramTypes = append(paramTypes, irTypeFloat64())
	}
	fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_wrap_%s$u%d$r%d", shortOp, paramUnionID, resultObjTypeID), paramTypes, []*irType{info.ptrType}, pos)
	rtV := irNewLocal(fn, pos, irNewLocalSym("_rtv"), rtPtr)
	convOk := irNewLocal(fn, pos, irNewLocalSym("_cok"), irTypeBool())
	res := irNewLocal(fn, pos, irNewLocalSym("_res"), info.ptrType)
	okV := irNewLocal(fn, pos, irNewLocalSym("_ok"), irTypeBool())
	valV := irNewLocal(fn, pos, irNewLocalSym("_val"), s.stringType)
	errV := irNewLocal(fn, pos, irNewLocalSym("_err"), s.stringType)
	offV := irNewLocal(fn, pos, irNewLocalSym("_off"), irTypeFloat64())
	lineV := irNewLocal(fn, pos, irNewLocalSym("_line"), irTypeFloat64())
	colV := irNewLocal(fn, pos, irNewLocalSym("_col"), irTypeFloat64())

	callArgs := []irNode{rtV}
	if nativeID == "tynel.json.stringify_pretty" {
		callArgs = append(callArgs, fn.Dcl[1])
	}
	depthFail := []irNode{
		irNewAssign(pos, res, irNewAlloc(pos, info.structType)),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["ok"]), irLitBool(pos, false)),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["value"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "")})),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["errorMessage"]), irNewCall(pos, s.fromUTF8, []irNode{irLitString(pos, "JSON 嵌套深度超过 1024 上限")})),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["offset"]), irLitFloat64(pos, 0)),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["line"]), irLitFloat64(pos, 0)),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["column"]), irLitFloat64(pos, 0)),
		irNewReturn(pos, []irNode{res}),
	}
	fn.Body = []irNode{
		irNewAssignMulti(pos, []irNode{rtV, convOk}, irNewCall(pos, toRt.Nname, []irNode{fn.Dcl[0], irLitInt(pos, 0)})),
		irNewIf(pos, irNewNot(pos, convOk), depthFail, nil),
		irNewAssignMulti(pos, []irNode{okV, valV, errV, offV, lineV, colV}, irNewCall(pos, supportSym, callArgs)),
		irNewAssign(pos, res, irNewAlloc(pos, info.structType)),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["ok"]), okV),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["value"]), valV),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["errorMessage"]), errV),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["offset"]), offV),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["line"]), lineV),
		irNewAssign(pos, irNewSelector(pos, res, info.fields["column"]), colV),
		irNewReturn(pos, []irNode{res}),
	}
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)
	return fn, nil
}

func (s *supportSymbols) optionalStringNativeHelper(nativeID string, resultUnionID typeID, pos irPos) (*irFunc, error) {
	key := fmt.Sprintf("%s#u%d", nativeID, resultUnionID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	supportSym, ok := s.objectNatives[nativeID]
	if !ok {
		return nil, fmt.Errorf("未知的可选字符串原生绑定 %q", nativeID)
	}
	uInfo, err := s.union(resultUnionID)
	if err != nil {
		return nil, fmt.Errorf("%s 返回联合类型：%w", nativeID, err)
	}
	strTag, hasStr := uInfo.tags[typeString]
	strSym, hasStrSym := uInfo.payloadField[typeString]
	undefTag, hasUndef := uInfo.tags[typeUndefined]
	if !hasStr || !hasStrSym || !hasUndef {
		return nil, fmt.Errorf("%s 返回联合 %d 缺少 string 或 undefined 成员", nativeID, resultUnionID)
	}
	shortOp := strings.NewReplacer(".", "_").Replace(nativeID)
	fn := newBridgeHelperFunc(fmt.Sprintf("_tynel_wrap_%s$u%d", shortOp, resultUnionID), []*irType{s.stringType}, []*irType{uInfo.ptrType}, pos)
	valV := irNewLocal(fn, pos, irNewLocalSym("_val"), s.stringType)
	okV := irNewLocal(fn, pos, irNewLocalSym("_ok"), irTypeBool())
	u := irNewLocal(fn, pos, irNewLocalSym("_u"), uInfo.ptrType)
	fn.Body = []irNode{
		irNewAssignMulti(pos, []irNode{valV, okV}, irNewCall(pos, supportSym, []irNode{fn.Dcl[0]})),
		irNewAssign(pos, u, irNewAlloc(pos, uInfo.structType)),
		irNewIf(pos, okV, []irNode{
			irNewAssign(pos, irNewSelector(pos, u, uInfo.tagField), irLitInt32(pos, strTag)),
			irNewAssign(pos, irNewSelector(pos, u, strSym), valV),
			irNewReturn(pos, []irNode{u}),
		}, nil),
		irNewAssign(pos, irNewSelector(pos, u, uInfo.tagField), irLitInt32(pos, undefTag)),
		irNewReturn(pos, []irNode{u}),
	}
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)
	return fn, nil
}
