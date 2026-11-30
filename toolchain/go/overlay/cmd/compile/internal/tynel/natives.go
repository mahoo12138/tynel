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

	"tynel.bytes.bytes_append":      "tynelBytesAppend",
	"tynel.bytes.bytes_concat":      "tynelBytesConcat",
	"tynel.bytes.bytes_equal":       "tynelBytesEqual",
	"tynel.bytes.bytes_from_utf8":   "tynelBytesFromUtf8",
	"tynel.bytes.bytes_get":         "tynelBytesGet",
	"tynel.bytes.bytes_len":         "tynelBytesLen",
	"tynel.bytes.bytes_new":         "tynelBytesNew",
	"tynel.bytes.bytes_read_u32_be": "tynelBytesReadU32BE",
	"tynel.bytes.bytes_read_u32_le": "tynelBytesReadU32LE",
	"tynel.bytes.bytes_set":         "tynelBytesSet",
	"tynel.bytes.bytes_slice":       "tynelBytesSlice",
	"tynel.bytes.bytes_to_hex":      "tynelBytesToHex",
	"tynel.bytes.bytes_write_u32_be": "tynelBytesWriteU32BE",
	"tynel.bytes.bytes_write_u32_le": "tynelBytesWriteU32LE",

	"tynel.crypto.sha256_bytes":      "tynelCryptoSha256Bytes",
	"tynel.crypto.sha256_hex":        "tynelCryptoSha256Hex",
	"tynel.crypto.sha256_string_hex": "tynelCryptoSha256StringHex",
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
	case "tynel.bytes.bytes_to_utf8":
		paramTypes, resultType = []*irType{bytesPtrType}, info.ptrType
	case "tynel.bytes.bytes_from_hex":
		paramTypes, resultType = []*irType{strType}, info.ptrType
	case "tynel.time.to_utc_date_time", "tynel.time.format_utc_iso":
		paramTypes, resultType = []*irType{floatType}, info.ptrType
	case "tynel.time.parse_utc_iso", "tynel.text.parse_number":
		paramTypes, resultType = []*irType{strType}, info.ptrType
	case "tynel.text.parse_int_radix", "tynel.text.utf8_offset_to_utf16", "tynel.text.utf16_offset_to_utf8":
		paramTypes, resultType = []*irType{strType, floatType}, info.ptrType
	case "tynel.time.from_utc_date_time":
		paramTypes, resultType = []*irType{paramInfo.ptrType}, info.ptrType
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
		case "tynel.time.format_utc_iso", "tynel.bytes.bytes_to_utf8":
			slots = []retSlot{{"ok", boolType}, {"val", strType}, {"err", strType}}
		case "tynel.bytes.bytes_from_hex":
			slots = []retSlot{{"ok", boolType}, {"val", bytesPtrType}, {"err", strType}}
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
		case "tynel.time.format_utc_iso", "tynel.time.parse_utc_iso", "tynel.time.from_utc_date_time",
			"tynel.text.parse_number", "tynel.text.parse_int_radix",
			"tynel.text.utf8_offset_to_utf16", "tynel.text.utf16_offset_to_utf8",
			"tynel.bytes.bytes_to_utf8", "tynel.bytes.bytes_from_hex":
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
