//go:build tynelgc

// 本文件属于 gc 包：它通过 overlay 接入 Go 编译器源码树，不新建包，也不修改
// 已准备的 SDK 副本。
//
// 它在 Go 编译器内部把 NIR 构造成高层 IR 节点。
//
// 它只在环境变量 TYNEL_NIR 指向一份 NIR 文件、且当前编译目标是 main 包时生效。
// 用户算法不落成 Go 源码：函数签名、参数、算术、调用和返回都由这里直接建成
// ir.Func，随后交给编译器原有的 typecheck、walk、SSA 和链接流程。
//
// 这里只读取 NIR 的必要字段。格式与语义校验由仓库里的 compiler/nir 完成，
// 编译器内部不重复实现一套完整校验；传进来的内容不合法时直接报错退出。
package gc

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/ir"
	"cmd/compile/internal/typecheck"
	"cmd/compile/internal/types"
	"cmd/internal/src"
	"go/constant"
)

// 固定支持文件提供的函数名。
const (
	supportPrintFloat  = "tynelPrintFloat64"
	supportPrintBool   = "tynelPrintBool"
	supportPrintString = "tynelPrintString"
	supportBits        = "tynelNumberFromBits"

	supportStringType     = "tynelString"
	supportStringFromUTF8 = "tynelStringFromUTF8"
	supportStringConcat   = "tynelStringConcat"
	supportStringLen      = "tynelStringLen"
	supportStringEqual    = "tynelStringEqual"

	supportIndexToInt = "tynelIndexToInt"
	supportBounds     = "tynelCheckBounds"
	supportCheckTag   = "tynelCheckUnionTag"

	supportCollCap       = "tynelCollectionCap"
	supportCollCount     = "tynelCollectionCount"
	supportCollIndex     = "tynelCheckCollectionIndex"
	supportCollLast      = "tynelCheckCollectionLastIndex"
	supportCollConcatLen = "tynelCheckCollectionConcatLen"
	supportCollSliceFrom = "tynelCollectionSliceStart"
	supportCollSliceTo   = "tynelCollectionSliceEnd"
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
	"tynel.text.from_char_code":     "tynelTextFromCharCode",
	"tynel.text.includes":           "tynelTextIncludes",
	"tynel.text.includes_from":      "tynelTextIncludesFrom",
	"tynel.text.index_of":           "tynelTextIndexOf",
	"tynel.text.index_of_from":      "tynelTextIndexOfFrom",
	"tynel.text.last_index_of":      "tynelTextLastIndexOf",
	"tynel.text.last_index_of_from": "tynelTextLastIndexOfFrom",
	"tynel.text.repeat":             "tynelTextRepeat",
	"tynel.text.slice":              "tynelTextSlice",
	"tynel.text.slice_from":         "tynelTextSliceFrom",
	"tynel.text.starts_with":        "tynelTextStartsWith",
	"tynel.text.starts_with_at":     "tynelTextStartsWithAt",
	"tynel.text.substring":          "tynelTextSubstring",
	"tynel.text.substring_from":     "tynelTextSubstringFrom",
	"tynel.text.trim":               "tynelTextTrim",
	"tynel.text.trim_end":           "tynelTextTrimEnd",
	"tynel.text.trim_start":         "tynelTextTrimStart",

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
}

// objectNativeSupportMap 记录由 bridge 生成对象参数/结果包装器的支持函数。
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
	"tynel.time.format_utc_iso":     "tynelTimeFormatUtcIso",
	"tynel.time.from_utc_date_time": "tynelTimeFromUtcDateTime",
	"tynel.time.parse_utc_iso":      "tynelTimeParseUtcIso",
	"tynel.time.to_utc_date_time":   "tynelTimeToUtcDateTime",
}

// NIR schema 3 的内置类型 ID。桥接包只实现当前后端能表示的类型。
const (
	typeNumber    = 1
	typeBool      = 2
	typeVoid      = 3
	typeString    = 4
	typeNull      = 5
	typeUndefined = 6
)

var binaryOps = map[string]ir.Op{
	"+": ir.OADD,
	"-": ir.OSUB,
	"*": ir.OMUL,
	"/": ir.ODIV,
}

var compareOps = map[string]ir.Op{
	"<":   ir.OLT,
	"<=":  ir.OLE,
	">":   ir.OGT,
	">=":  ir.OGE,
	"===": ir.OEQ,
	"!==": ir.ONE,
}

// Inject 在包加载完成后把 NIR 中的函数加入编译目标。没有设置 TYNEL_NIR 或
// 当前不是 main 包时什么也不做，普通构建因此不受影响。
func tynelInject(target *ir.Package) {
	path := os.Getenv("TYNEL_NIR")
	if path == "" {
		return
	}
	if debug := os.Getenv("TYNEL_DEBUG"); debug != "" {
		fmt.Fprintf(os.Stderr, "tynel bridge: pkgpath=%q pkgname=%q nir=%q\n", base.Ctxt.Pkgpath, types.LocalPkg.Name, path)
	}
	if types.LocalPkg.Name != "main" {
		return
	}
	if err := inject(target, path); err != nil {
		// 输入不合法按普通编译错误上报，不用内部故障的措辞。
		base.ErrorfAt(base.AutogeneratedPos, 0, "tynel bridge: %v", err)
		base.ExitIfErrors()
	}
}

func inject(target *ir.Package, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取 NIR %s 失败：%w", path, err)
	}
	var m module
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("解析 NIR %s 失败：%w", path, err)
	}
	if m.SchemaVersion != 1 && m.SchemaVersion != 2 && m.SchemaVersion != 3 {
		return fmt.Errorf("NIR schemaVersion 为 %d，只接受 1、2 或 3", m.SchemaVersion)
	}
	if len(m.Functions) == 0 {
		return fmt.Errorf("NIR 没有函数")
	}

	pos := base.AutogeneratedPos

	support, err := loadSupport(m.Types)
	if err != nil {
		return err
	}

	// 先建全部签名：函数体里的调用可能指向后面才声明的函数。
	funcs := make(map[string]*ir.Func, len(m.Functions))
	for _, f := range m.Functions {
		if _, dup := funcs[f.Name]; dup {
			return fmt.Errorf("NIR 函数 %q 重复", f.Name)
		}
		sym := types.LocalPkg.Lookup(f.Name)
		if sym.Def != nil {
			return fmt.Errorf("NIR 函数 %q 与包内已有声明冲突", f.Name)
		}
		sig, err := signature(f, pos, support)
		if err != nil {
			return err
		}
		fn := ir.NewFunc(pos, pos, sym, sig)
		fn.DeclareParams(true)
		sym.Def = fn.Nname
		funcs[f.Name] = fn
	}

	// bridge/go/run 不经 compiler/nir 验证，入口的最基本规则在这里兜底：
	// 存在、没有参数、返回 void。完整语义校验仍只在 compiler/nir。
	if m.Entry == "" {
		return fmt.Errorf("NIR 缺少 entry 字段")
	}
	entry, ok := funcs[m.Entry]
	if !ok {
		return fmt.Errorf("NIR 入口函数 %q 不存在", m.Entry)
	}
	if sig := entry.Type(); len(sig.Params()) != 0 || len(sig.Results()) != 0 {
		return fmt.Errorf("NIR 入口函数 %q 必须没有参数且返回 void", m.Entry)
	}

	for _, f := range m.Functions {
		if err := buildBody(funcs[f.Name], f, funcs, support, pos); err != nil {
			return err
		}
	}

	for _, f := range m.Functions {
		fn := funcs[f.Name]
		ir.WithFunc(fn, func() { typecheck.Stmts(fn.Body) })
		fn.Nname.Defn = fn
		target.Funcs = append(target.Funcs, fn)
	}
	for _, fn := range support.collOrder {
		ir.WithFunc(fn, func() { typecheck.Stmts(fn.Body) })
		fn.Nname.Defn = fn
		target.Funcs = append(target.Funcs, fn)
	}

	// Go 可执行程序从 main.main 开始。NIR 入口不叫 main 时生成一个包装
	// 函数转发调用，entry 字段因此真正决定程序从哪里开始。
	if m.Entry != "main" {
		if err := injectMain(target, entry, m.Entry, pos); err != nil {
			return err
		}
	}
	return nil
}

// injectMain 生成 main.main：没有参数、没有返回，函数体只有对 NIR 入口的
// 一次调用。它和用户函数一样直接建成 ir.Func，不生成 Go 源码。
func injectMain(target *ir.Package, entry *ir.Func, entryName string, pos src.XPos) error {
	sym := types.LocalPkg.Lookup("main")
	if sym.Def != nil {
		return fmt.Errorf("NIR 入口是 %q，但包内已有 main 声明，无法生成入口包装", entryName)
	}
	fn := ir.NewFunc(pos, pos, sym, types.NewSignature(nil, nil, nil))
	fn.DeclareParams(true)
	sym.Def = fn.Nname
	fn.Body = []ir.Node{ir.NewCallExpr(pos, ir.OCALL, entry.Nname, nil)}
	ir.WithFunc(fn, func() { typecheck.Stmts(fn.Body) })
	fn.Nname.Defn = fn
	target.Funcs = append(target.Funcs, fn)
	return nil
}

// supportSymbols 是固定支持文件里的类型和函数。签名与打印目标都从这里取，
// bridge 不假设 Go 类型的内存布局，只使用支持文件声明的名字。
type supportSymbols struct {
	printFloat    *ir.Name
	printBool     *ir.Name
	printString   *ir.Name
	bits          *ir.Name
	fromUTF8      *ir.Name
	concat        *ir.Name
	length        *ir.Name
	equal         *ir.Name
	indexToInt    *ir.Name
	bounds        *ir.Name
	checkTag      *ir.Name
	collCap       *ir.Name
	collCount     *ir.Name
	collIndex     *ir.Name
	collLast      *ir.Name
	collConcatLen *ir.Name
	collSliceFrom *ir.Name
	collSliceTo   *ir.Name
	natives       map[string]*ir.Name
	objectNatives map[string]*ir.Name
	stringType    *types.Type
	defs          map[int]typeDef
	objects       map[int]*objectInfo
	byPointer     map[*types.Type]*objectInfo
	tuples        map[int]*tupleInfo
	tupleByPtr    map[*types.Type]*tupleInfo
	unions        map[int]*unionInfo
	unionByPtr    map[*types.Type]*unionInfo
	lists         map[int]*listInfo
	listByElem    map[int]*listInfo
	collFuncs     map[string]*ir.Func
	collOrder     []*ir.Func
	funcTypes     map[int]*types.Type
	building      map[int]bool
}

// listInfo 是动态列表 List<T> 在 Go 类型系统里的引用包装：指向含 Go 切片
// 字段 items 的堆结构体指针，保持元素指针与引用身份对 GC 可见。
type listInfo struct {
	id         int
	elemID     int
	structType *types.Type
	ptrType    *types.Type
	sliceType  *types.Type
	elemType   *types.Type
	itemsField *types.Sym
}

// objectInfo 是一个对象形状在 Go 类型系统里的布局。字段按 NIR 类型表里的
// 顺序排列；对象值用指针表示，=== 因此就是指针身份比较。
type objectInfo struct {
	id         int
	structType *types.Type
	ptrType    *types.Type
	fields     map[string]*types.Sym
	fieldTypes map[string]*types.Type
}

// tupleInfo 是一个元组在 Go 类型系统里的布局：位置 i 对应字段 f<i>，值用
// 指针表示。索引在 NIR 里已经限定为编译期整数，bridge 直接选字段。
type tupleInfo struct {
	id         int
	structType *types.Type
	ptrType    *types.Type
	fields     []*types.Sym
	fieldTypes []*types.Type
}

// unionInfo 是带标签联合的布局：tag 加每个非空值成员的位置字段。空值成员
// 只占标签，不占 payload。
type unionInfo struct {
	id           int
	structType   *types.Type
	ptrType      *types.Type
	tagField     *types.Sym
	members      []typeID
	tags         map[typeID]int
	payloadField map[typeID]*types.Sym
	payloadType  map[typeID]*types.Type
}

func loadSupport(defs []typeDef) (*supportSymbols, error) {
	lookup := func(name string) (*ir.Name, error) {
		def, _ := types.LocalPkg.Lookup(name).Def.(*ir.Name)
		if def == nil {
			return nil, fmt.Errorf("缺少固定支持声明 %s", name)
		}
		return def, nil
	}
	s := &supportSymbols{
		defs:          make(map[int]typeDef, len(defs)),
		objects:       make(map[int]*objectInfo),
		byPointer:     make(map[*types.Type]*objectInfo),
		tuples:        make(map[int]*tupleInfo),
		tupleByPtr:    make(map[*types.Type]*tupleInfo),
		unions:        make(map[int]*unionInfo),
		unionByPtr:    make(map[*types.Type]*unionInfo),
		lists:         make(map[int]*listInfo),
		listByElem:    make(map[int]*listInfo),
		collFuncs:     make(map[string]*ir.Func),
		funcTypes:     make(map[int]*types.Type),
		building:      make(map[int]bool),
		natives:       make(map[string]*ir.Name, len(nativeSupportMap)),
		objectNatives: make(map[string]*ir.Name, len(objectNativeSupportMap)),
	}
	for _, def := range defs {
		s.defs[def.ID] = def
	}
	var err error
	for _, item := range []struct {
		name string
		dst  **ir.Name
	}{
		{supportPrintFloat, &s.printFloat},
		{supportPrintBool, &s.printBool},
		{supportPrintString, &s.printString},
		{supportBits, &s.bits},
		{supportStringFromUTF8, &s.fromUTF8},
		{supportStringConcat, &s.concat},
		{supportStringLen, &s.length},
		{supportStringEqual, &s.equal},
		{supportIndexToInt, &s.indexToInt},
		{supportBounds, &s.bounds},
		{supportCheckTag, &s.checkTag},
		{supportCollCap, &s.collCap},
		{supportCollCount, &s.collCount},
		{supportCollIndex, &s.collIndex},
		{supportCollLast, &s.collLast},
		{supportCollConcatLen, &s.collConcatLen},
		{supportCollSliceFrom, &s.collSliceFrom},
		{supportCollSliceTo, &s.collSliceTo},
	} {
		if *item.dst, err = lookup(item.name); err != nil {
			return nil, err
		}
	}
	for id, fnName := range nativeSupportMap {
		fn, err := lookup(fnName)
		if err != nil {
			return nil, err
		}
		s.natives[id] = fn
	}
	for id, fnName := range objectNativeSupportMap {
		fn, err := lookup(fnName)
		if err != nil {
			return nil, err
		}
		s.objectNatives[id] = fn
	}
	typeName, err := lookup(supportStringType)
	if err != nil {
		return nil, err
	}
	s.stringType = typeName.Type()
	if s.stringType == nil || s.stringType.Kind() != types.TSTRUCT {
		return nil, fmt.Errorf("固定支持类型 %s 不是结构体", supportStringType)
	}
	for _, def := range defs {
		switch def.Kind {
		case "object":
			if _, err := s.object(typeID(def.ID)); err != nil {
				return nil, err
			}
		case "list":
			if _, err := s.list(typeID(def.ID)); err != nil {
				return nil, err
			}
		case "tuple":
			if _, err := s.tuple(typeID(def.ID)); err != nil {
				return nil, err
			}
		case "union":
			if _, err := s.union(typeID(def.ID)); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}

// object 为一个 NIR object 类型构造 Go 结构体和指针类型。字段类型可以是
// 标量、string 或另一个对象；递归对象目前直接拒绝，避免在 Go 类型尚未完成
// 时建立自引用。
func (s *supportSymbols) object(id typeID) (*objectInfo, error) {
	if info, ok := s.objects[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "object" {
		return nil, fmt.Errorf("类型 id %d 不是 object 类型", id)
	}
	if s.building[int(id)] {
		return nil, fmt.Errorf("递归对象类型 id %d 还没有实现", id)
	}
	s.building[int(id)] = true
	defer delete(s.building, int(id))

	info := &objectInfo{
		id:         def.ID,
		fields:     make(map[string]*types.Sym, len(def.Properties)),
		fieldTypes: make(map[string]*types.Type, len(def.Properties)),
	}
	fields := make([]*types.Field, 0, len(def.Properties))
	for _, prop := range def.Properties {
		fieldType, err := s.typeFor(prop.Type)
		if err != nil {
			return nil, fmt.Errorf("对象类型 id %d 的属性 %q：%w", id, prop.Name, err)
		}
		sym := types.LocalPkg.Lookup(prop.Name)
		fields = append(fields, types.NewField(base.AutogeneratedPos, sym, fieldType))
		info.fields[prop.Name] = sym
		info.fieldTypes[prop.Name] = fieldType
	}
	info.structType = types.NewStruct(fields)
	info.ptrType = types.NewPtr(info.structType)
	s.objects[int(id)] = info
	s.byPointer[info.ptrType] = info
	return info, nil
}

// typeFor 把 NIR 类型 ID 映射成 Go 类型。对象和元组变成指针，数组变成 Go
// 切片；切片头对 GC 可见，元素中的指针保持可见。
func (s *supportSymbols) typeFor(id typeID) (*types.Type, error) {
	switch int(id) {
	case typeNumber:
		return types.Types[types.TFLOAT64], nil
	case typeBool:
		return types.Types[types.TBOOL], nil
	case typeString:
		return s.stringType, nil
	}
	if int(id) < 8 {
		return nil, fmt.Errorf("类型 id %d 不是值类型", id)
	}
	def, ok := s.defs[int(id)]
	if !ok {
		return nil, fmt.Errorf("类型 id %d 不存在", id)
	}
	switch def.Kind {
	case "object":
		info, err := s.object(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	case "array":
		element, err := s.typeFor(def.Element)
		if err != nil {
			return nil, fmt.Errorf("数组类型 id %d 的元素：%w", id, err)
		}
		return types.NewSlice(element), nil
	case "list":
		info, err := s.list(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	case "tuple":
		info, err := s.tuple(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	case "union":
		info, err := s.union(id)
		if err != nil {
			return nil, err
		}
		return info.ptrType, nil
	case "function":
		return s.functionType(id, def)
	}
	return nil, fmt.Errorf("类型 id %d 的 kind %q 还没有 Go 表示", id, def.Kind)
}

// list 为动态列表 List<T> 构造 Go 指针包装类型，底层元素 ID 相同者复用同一布局。
func (s *supportSymbols) list(id typeID) (*listInfo, error) {
	if info, ok := s.lists[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "list" {
		return nil, fmt.Errorf("类型 id %d 不是 list 类型", id)
	}
	if s.building[int(id)] {
		return nil, fmt.Errorf("递归列表类型 id %d 还没有实现", id)
	}
	s.building[int(id)] = true
	defer delete(s.building, int(id))

	if existing, ok := s.listByElem[int(def.Element)]; ok {
		s.lists[int(id)] = existing
		return existing, nil
	}
	elemType, err := s.typeFor(def.Element)
	if err != nil {
		return nil, fmt.Errorf("列表类型 id %d 的元素：%w", id, err)
	}
	itemsSym := types.LocalPkg.Lookup("items")
	sliceType := types.NewSlice(elemType)
	structType := types.NewStruct([]*types.Field{types.NewField(base.AutogeneratedPos, itemsSym, sliceType)})
	ptrType := types.NewPtr(structType)
	info := &listInfo{
		id:         def.ID,
		elemID:     int(def.Element),
		structType: structType,
		ptrType:    ptrType,
		sliceType:  sliceType,
		elemType:   elemType,
		itemsField: itemsSym,
	}
	s.lists[int(id)] = info
	s.listByElem[int(def.Element)] = info
	return info, nil
}

func (s *supportSymbols) listForElem(elemID typeID) (*listInfo, error) {
	if info, ok := s.listByElem[int(elemID)]; ok {
		return info, nil
	}
	return nil, fmt.Errorf("元素类型 %d 缺少对应的 list 类型定义", elemID)
}

// collectionHelper 为多态 @tynel/collections 原生绑定生成或复用对应具体元素的
// 静态类型 Go IR 辅助函数，保持元素指针与切片头对 GC 可见，不经过 any 装箱。
func (s *supportSymbols) collectionHelper(nativeID string, elemID typeID, pos src.XPos) (*ir.Func, error) {
	key := fmt.Sprintf("%s#%d", nativeID, elemID)
	if fn, ok := s.collFuncs[key]; ok {
		return fn, nil
	}
	elemType, err := goType(elemID, s)
	if err != nil {
		return nil, fmt.Errorf("集合绑定 %q 的元素类型：%w", nativeID, err)
	}
	sliceType := types.NewSlice(elemType)
	floatType := types.Types[types.TFLOAT64]
	intType := types.Types[types.TINT]

	var info *listInfo
	if strings.HasPrefix(nativeID, "tynel.collections.list_") {
		if info, err = s.listForElem(elemID); err != nil {
			return nil, fmt.Errorf("集合绑定 %q：%w", nativeID, err)
		}
	}

	var paramTypes []*types.Type
	var resultType *types.Type
	switch nativeID {
	case "tynel.collections.list_new":
		resultType = info.ptrType
	case "tynel.collections.list_with_capacity":
		paramTypes, resultType = []*types.Type{floatType}, info.ptrType
	case "tynel.collections.list_from_array":
		paramTypes, resultType = []*types.Type{sliceType}, info.ptrType
	case "tynel.collections.list_len", "tynel.collections.list_cap":
		paramTypes, resultType = []*types.Type{info.ptrType}, floatType
	case "tynel.collections.list_get":
		paramTypes, resultType = []*types.Type{info.ptrType, floatType}, elemType
	case "tynel.collections.list_set":
		paramTypes = []*types.Type{info.ptrType, floatType, elemType}
	case "tynel.collections.list_push":
		paramTypes, resultType = []*types.Type{info.ptrType, elemType}, floatType
	case "tynel.collections.list_pop":
		paramTypes, resultType = []*types.Type{info.ptrType}, elemType
	case "tynel.collections.list_clear":
		paramTypes = []*types.Type{info.ptrType}
	case "tynel.collections.list_to_array":
		paramTypes, resultType = []*types.Type{info.ptrType}, sliceType
	case "tynel.collections.array_filled":
		paramTypes, resultType = []*types.Type{floatType, elemType}, sliceType
	case "tynel.collections.array_append":
		paramTypes, resultType = []*types.Type{sliceType, elemType}, sliceType
	case "tynel.collections.array_concat":
		paramTypes, resultType = []*types.Type{sliceType, sliceType}, sliceType
	case "tynel.collections.array_slice":
		paramTypes, resultType = []*types.Type{sliceType, floatType, floatType}, sliceType
	case "tynel.collections.array_slice_from":
		paramTypes, resultType = []*types.Type{sliceType, floatType}, sliceType
	default:
		return nil, fmt.Errorf("未知的集合原生绑定 %q", nativeID)
	}

	shortOp := strings.TrimPrefix(nativeID, "tynel.collections.")
	baseName := fmt.Sprintf("_tynel_coll_%s$t%d", shortOp, elemID)
	fn := newBridgeHelperFunc(baseName, paramTypes, resultTypesFromSingle(resultType), pos)

	localSeq := 0
	newLocal := func(name string, t *types.Type) *ir.Name {
		localSeq++
		lsym := &types.Sym{Name: fmt.Sprintf("_%s_%d", name, localSeq), Pkg: types.LocalPkg}
		return fn.NewLocal(pos, lsym, t)
	}
	intLit := func(v int64) ir.Node {
		return ir.NewBasicLit(pos, intType, constant.MakeInt64(v))
	}
	itemsSel := func(lst ir.Node) ir.Node {
		return ir.NewSelectorExpr(pos, ir.ODOT, lst, info.itemsField)
	}
	makeSlice := func(lenNode ir.Node, capNode ...ir.Node) ir.Node {
		args := []ir.Node{ir.TypeNode(sliceType), lenNode}
		args = append(args, capNode...)
		return ir.NewCallExpr(pos, ir.OMAKE, nil, args)
	}
	copyInto := func(dst, src ir.Node) ir.Node {
		copied := newLocal("copied", intType)
		return ir.NewAssignStmt(pos, copied, ir.NewBinaryExpr(pos, ir.OCOPY, dst, src))
	}
	toFloat := func(n ir.Node) ir.Node {
		return ir.NewConvExpr(pos, ir.OCONV, floatType, n)
	}

	var body []ir.Node
	switch nativeID {
	case "tynel.collections.list_new":
		lst := newLocal("lst", info.ptrType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, lst, ir.NewUnaryExpr(pos, ir.ONEW, ir.TypeNode(info.structType))),
			ir.NewReturnStmt(pos, []ir.Node{lst}),
		}
	case "tynel.collections.list_with_capacity":
		c := newLocal("cap", intType)
		lst := newLocal("lst", info.ptrType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, c, ir.NewCallExpr(pos, ir.OCALL, s.collCap, []ir.Node{fn.Dcl[0]})),
			ir.NewAssignStmt(pos, lst, ir.NewUnaryExpr(pos, ir.ONEW, ir.TypeNode(info.structType))),
			ir.NewAssignStmt(pos, itemsSel(lst), makeSlice(intLit(0), c)),
			ir.NewReturnStmt(pos, []ir.Node{lst}),
		}
	case "tynel.collections.list_from_array":
		n := newLocal("n", intType)
		dst := newLocal("dst", sliceType)
		lst := newLocal("lst", info.ptrType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, n, ir.NewUnaryExpr(pos, ir.OLEN, fn.Dcl[0])),
			ir.NewAssignStmt(pos, dst, makeSlice(n)),
			copyInto(dst, fn.Dcl[0]),
			ir.NewAssignStmt(pos, lst, ir.NewUnaryExpr(pos, ir.ONEW, ir.TypeNode(info.structType))),
			ir.NewAssignStmt(pos, itemsSel(lst), dst),
			ir.NewReturnStmt(pos, []ir.Node{lst}),
		}
	case "tynel.collections.list_len":
		body = []ir.Node{
			ir.NewReturnStmt(pos, []ir.Node{toFloat(ir.NewUnaryExpr(pos, ir.OLEN, itemsSel(fn.Dcl[0])))}),
		}
	case "tynel.collections.list_cap":
		body = []ir.Node{
			ir.NewReturnStmt(pos, []ir.Node{toFloat(ir.NewUnaryExpr(pos, ir.OCAP, itemsSel(fn.Dcl[0])))}),
		}
	case "tynel.collections.list_get":
		idx := newLocal("idx", intType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, idx, ir.NewCallExpr(pos, ir.OCALL, s.collIndex, []ir.Node{
				fn.Dcl[1], ir.NewUnaryExpr(pos, ir.OLEN, itemsSel(fn.Dcl[0])),
			})),
			ir.NewReturnStmt(pos, []ir.Node{ir.NewIndexExpr(pos, itemsSel(fn.Dcl[0]), idx)}),
		}
	case "tynel.collections.list_set":
		idx := newLocal("idx", intType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, idx, ir.NewCallExpr(pos, ir.OCALL, s.collIndex, []ir.Node{
				fn.Dcl[1], ir.NewUnaryExpr(pos, ir.OLEN, itemsSel(fn.Dcl[0])),
			})),
			ir.NewAssignStmt(pos, ir.NewIndexExpr(pos, itemsSel(fn.Dcl[0]), idx), fn.Dcl[2]),
			ir.NewReturnStmt(pos, nil),
		}
	case "tynel.collections.list_push":
		body = []ir.Node{
			ir.NewAssignStmt(pos, itemsSel(fn.Dcl[0]), ir.NewCallExpr(pos, ir.OAPPEND, nil, []ir.Node{
				itemsSel(fn.Dcl[0]), fn.Dcl[1],
			})),
			ir.NewReturnStmt(pos, []ir.Node{toFloat(ir.NewUnaryExpr(pos, ir.OLEN, itemsSel(fn.Dcl[0])))}),
		}
	case "tynel.collections.list_pop":
		n := newLocal("n", intType)
		last := newLocal("last", intType)
		val := newLocal("val", elemType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, n, ir.NewUnaryExpr(pos, ir.OLEN, itemsSel(fn.Dcl[0]))),
			ir.NewAssignStmt(pos, last, ir.NewCallExpr(pos, ir.OCALL, s.collLast, []ir.Node{n})),
			ir.NewAssignStmt(pos, val, ir.NewIndexExpr(pos, itemsSel(fn.Dcl[0]), last)),
			ir.NewUnaryExpr(pos, ir.OCLEAR, ir.NewSliceExpr(pos, ir.OSLICE, itemsSel(fn.Dcl[0]), last, n, nil)),
			ir.NewAssignStmt(pos, itemsSel(fn.Dcl[0]), ir.NewSliceExpr(pos, ir.OSLICE, itemsSel(fn.Dcl[0]), nil, last, nil)),
			ir.NewReturnStmt(pos, []ir.Node{val}),
		}
	case "tynel.collections.list_clear":
		body = []ir.Node{
			ir.NewUnaryExpr(pos, ir.OCLEAR, itemsSel(fn.Dcl[0])),
			ir.NewAssignStmt(pos, itemsSel(fn.Dcl[0]), ir.NewSliceExpr(pos, ir.OSLICE, itemsSel(fn.Dcl[0]), nil, intLit(0), nil)),
			ir.NewReturnStmt(pos, nil),
		}
	case "tynel.collections.list_to_array":
		n := newLocal("n", intType)
		dst := newLocal("dst", sliceType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, n, ir.NewUnaryExpr(pos, ir.OLEN, itemsSel(fn.Dcl[0]))),
			ir.NewAssignStmt(pos, dst, makeSlice(n)),
			copyInto(dst, itemsSel(fn.Dcl[0])),
			ir.NewReturnStmt(pos, []ir.Node{dst}),
		}
	case "tynel.collections.array_filled":
		n := newLocal("n", intType)
		dst := newLocal("dst", sliceType)
		i := newLocal("i", intType)
		loopBody := []ir.Node{
			ir.NewIfStmt(pos, ir.NewUnaryExpr(pos, ir.ONOT, ir.NewBinaryExpr(pos, ir.OLT, i, n)),
				[]ir.Node{ir.NewBranchStmt(pos, ir.OBREAK, nil)}, nil),
			ir.NewAssignStmt(pos, ir.NewIndexExpr(pos, dst, i), fn.Dcl[1]),
			ir.NewAssignStmt(pos, i, ir.NewBinaryExpr(pos, ir.OADD, i, intLit(1))),
		}
		body = []ir.Node{
			ir.NewAssignStmt(pos, n, ir.NewCallExpr(pos, ir.OCALL, s.collCount, []ir.Node{fn.Dcl[0]})),
			ir.NewAssignStmt(pos, dst, makeSlice(n)),
			ir.NewAssignStmt(pos, i, intLit(0)),
			ir.NewForStmt(pos, nil, nil, nil, loopBody, false),
			ir.NewReturnStmt(pos, []ir.Node{dst}),
		}
	case "tynel.collections.array_append":
		n := newLocal("n", intType)
		total := newLocal("total", intType)
		dst := newLocal("dst", sliceType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, n, ir.NewUnaryExpr(pos, ir.OLEN, fn.Dcl[0])),
			ir.NewAssignStmt(pos, total, ir.NewCallExpr(pos, ir.OCALL, s.collConcatLen, []ir.Node{n, intLit(1)})),
			ir.NewAssignStmt(pos, dst, makeSlice(total)),
			copyInto(dst, fn.Dcl[0]),
			ir.NewAssignStmt(pos, ir.NewIndexExpr(pos, dst, n), fn.Dcl[1]),
			ir.NewReturnStmt(pos, []ir.Node{dst}),
		}
	case "tynel.collections.array_concat":
		ln := newLocal("ln", intType)
		total := newLocal("total", intType)
		dst := newLocal("dst", sliceType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, ln, ir.NewUnaryExpr(pos, ir.OLEN, fn.Dcl[0])),
			ir.NewAssignStmt(pos, total, ir.NewCallExpr(pos, ir.OCALL, s.collConcatLen, []ir.Node{
				ln, ir.NewUnaryExpr(pos, ir.OLEN, fn.Dcl[1]),
			})),
			ir.NewAssignStmt(pos, dst, makeSlice(total)),
			copyInto(dst, fn.Dcl[0]),
			copyInto(ir.NewSliceExpr(pos, ir.OSLICE, dst, ln, nil, nil), fn.Dcl[1]),
			ir.NewReturnStmt(pos, []ir.Node{dst}),
		}
	case "tynel.collections.array_slice":
		n := newLocal("n", intType)
		from := newLocal("from", intType)
		to := newLocal("to", intType)
		dst := newLocal("dst", sliceType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, n, ir.NewUnaryExpr(pos, ir.OLEN, fn.Dcl[0])),
			ir.NewAssignStmt(pos, from, ir.NewCallExpr(pos, ir.OCALL, s.collSliceFrom, []ir.Node{n, fn.Dcl[1]})),
			ir.NewAssignStmt(pos, to, ir.NewCallExpr(pos, ir.OCALL, s.collSliceTo, []ir.Node{n, from, fn.Dcl[2]})),
			ir.NewAssignStmt(pos, dst, makeSlice(ir.NewBinaryExpr(pos, ir.OSUB, to, from))),
			copyInto(dst, ir.NewSliceExpr(pos, ir.OSLICE, fn.Dcl[0], from, to, nil)),
			ir.NewReturnStmt(pos, []ir.Node{dst}),
		}
	case "tynel.collections.array_slice_from":
		n := newLocal("n", intType)
		from := newLocal("from", intType)
		dst := newLocal("dst", sliceType)
		body = []ir.Node{
			ir.NewAssignStmt(pos, n, ir.NewUnaryExpr(pos, ir.OLEN, fn.Dcl[0])),
			ir.NewAssignStmt(pos, from, ir.NewCallExpr(pos, ir.OCALL, s.collSliceFrom, []ir.Node{n, fn.Dcl[1]})),
			ir.NewAssignStmt(pos, dst, makeSlice(ir.NewBinaryExpr(pos, ir.OSUB, n, from))),
			copyInto(dst, ir.NewSliceExpr(pos, ir.OSLICE, fn.Dcl[0], from, n, nil)),
			ir.NewReturnStmt(pos, []ir.Node{dst}),
		}
	}

	fn.Body = body
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)
	return fn, nil
}

func resultTypesFromSingle(t *types.Type) []*types.Type {
	if t == nil {
		return nil
	}
	return []*types.Type{t}
}

func newBridgeHelperFunc(baseName string, paramTypes, resultTypes []*types.Type, pos src.XPos) *ir.Func {
	sym := types.LocalPkg.Lookup(baseName)
	for seq := 2; sym.Def != nil; seq++ {
		sym = types.LocalPkg.Lookup(fmt.Sprintf("%s$%d", baseName, seq))
	}
	paramFields := make([]*types.Field, len(paramTypes))
	for i, pt := range paramTypes {
		paramFields[i] = types.NewField(pos, types.LocalPkg.Lookup(fmt.Sprintf("p%d", i)), pt)
	}
	resultFields := make([]*types.Field, len(resultTypes))
	for i, rt := range resultTypes {
		resultFields[i] = types.NewField(pos, nil, rt)
	}
	fn := ir.NewFunc(pos, pos, sym, types.NewSignature(nil, paramFields, resultFields))
	fn.DeclareParams(true)
	sym.Def = fn.Nname
	return fn
}

// objectNativeHelper 为返回或接受复合 NIR 对象（@tynel/path.parse / format、@tynel/fs
// 的 FsStatus / FsResult<T>、@tynel/time 的 UtcDateTime / TimeResult<T>）的原生绑定
// 生成静态类型 Go IR 包装函数，按 NIR info.fields 构造非空结果结构体，不依赖
// support.go 与 NIR 间的匿名结构体字段排序同步，亦无 any 装箱。
func (s *supportSymbols) objectNativeHelper(nativeID string, paramObjTypeID, resultObjTypeID typeID, pos src.XPos) (*ir.Func, error) {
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
	boolType := types.Types[types.TBOOL]
	floatType := types.Types[types.TFLOAT64]
	strSliceType := types.NewSlice(strType)

	var paramTypes []*types.Type
	var resultType *types.Type
	switch nativeID {
	case "tynel.path.parse":
		paramTypes, resultType = []*types.Type{strType}, info.ptrType
	case "tynel.path.format":
		paramTypes, resultType = []*types.Type{paramInfo.ptrType}, strType
	case "tynel.fs.cwd":
		resultType = info.ptrType
	case "tynel.fs.read_text_file", "tynel.fs.exists", "tynel.fs.stat", "tynel.fs.read_dir",
		"tynel.fs.mkdir", "tynel.fs.mkdir_all", "tynel.fs.remove", "tynel.fs.remove_all":
		paramTypes, resultType = []*types.Type{strType}, info.ptrType
	case "tynel.fs.write_text_file", "tynel.fs.append_text_file", "tynel.fs.rename", "tynel.fs.copy_file":
		paramTypes, resultType = []*types.Type{strType, strType}, info.ptrType
	case "tynel.time.to_utc_date_time", "tynel.time.format_utc_iso":
		paramTypes, resultType = []*types.Type{floatType}, info.ptrType
	case "tynel.time.parse_utc_iso":
		paramTypes, resultType = []*types.Type{strType}, info.ptrType
	case "tynel.time.from_utc_date_time":
		paramTypes, resultType = []*types.Type{paramInfo.ptrType}, info.ptrType
	default:
		return nil, fmt.Errorf("未支持的对象原生包装 %q", nativeID)
	}

	shortOp := strings.NewReplacer(".", "_", "-", "_").Replace(nativeID)
	baseName := fmt.Sprintf("_tynel_wrap_%s$p%d$r%d", shortOp, paramObjTypeID, resultObjTypeID)
	fn := newBridgeHelperFunc(baseName, paramTypes, resultTypesFromSingle(resultType), pos)

	localSeq := 0
	newLocal := func(name string, t *types.Type) *ir.Name {
		localSeq++
		lsym := &types.Sym{Name: fmt.Sprintf("_%s_%d", name, localSeq), Pkg: types.LocalPkg}
		return fn.NewLocal(pos, lsym, t)
	}
	dotField := func(obj ir.Node, oi *objectInfo, name string) (ir.Node, error) {
		fsym, ok := oi.fields[name]
		if !ok {
			return nil, fmt.Errorf("%s 目标对象缺少字段 %q", nativeID, name)
		}
		return ir.NewSelectorExpr(pos, ir.ODOT, obj, fsym), nil
	}
	assignFields := func(obj ir.Node, oi *objectInfo, pairs []struct {
		name string
		val  ir.Node
	}) ([]ir.Node, error) {
		stmts := make([]ir.Node, 0, len(pairs))
		for _, pair := range pairs {
			sel, err := dotField(obj, oi, pair.name)
			if err != nil {
				return nil, err
			}
			stmts = append(stmts, ir.NewAssignStmt(pos, sel, pair.val))
		}
		return stmts, nil
	}
	paramArgs := make([]ir.Node, len(paramTypes))
	for i := range paramTypes {
		paramArgs[i] = fn.Dcl[i]
	}

	var body []ir.Node
	if nativeID == "tynel.path.format" {
		args := make([]ir.Node, 0, 5)
		for _, fname := range []string{"root", "dir", "base", "ext", "name"} {
			sel, err := dotField(fn.Dcl[0], paramInfo, fname)
			if err != nil {
				return nil, err
			}
			args = append(args, sel)
		}
		body = []ir.Node{
			ir.NewReturnStmt(pos, []ir.Node{ir.NewCallExpr(pos, ir.OCALL, supportSym, args)}),
		}
	} else {
		callArgs := paramArgs
		if nativeID == "tynel.time.from_utc_date_time" {
			callArgs = make([]ir.Node, 0, 7)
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
			typ  *types.Type
		}
		var slots []retSlot
		switch nativeID {
		case "tynel.path.parse":
			slots = []retSlot{
				{"root", strType}, {"dir", strType}, {"base", strType}, {"ext", strType}, {"name", strType},
			}
		case "tynel.fs.read_text_file", "tynel.fs.cwd":
			slots = []retSlot{{"ok", boolType}, {"val", strType}, {"code", strType}, {"err", strType}}
		case "tynel.fs.exists":
			slots = []retSlot{{"ok", boolType}, {"val", boolType}, {"code", strType}, {"err", strType}}
		case "tynel.fs.read_dir":
			slots = []retSlot{{"ok", boolType}, {"val", strSliceType}, {"code", strType}, {"err", strType}}
		case "tynel.fs.stat":
			slots = []retSlot{
				{"ok", boolType}, {"isFile", boolType}, {"isDir", boolType}, {"size", floatType},
				{"code", strType}, {"err", strType},
			}
		case "tynel.time.format_utc_iso":
			slots = []retSlot{{"ok", boolType}, {"val", strType}, {"err", strType}}
		case "tynel.time.parse_utc_iso", "tynel.time.from_utc_date_time":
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
		vars := make([]*ir.Name, len(slots))
		lhs := make([]ir.Node, len(slots))
		for i, sl := range slots {
			v := newLocal(sl.name, sl.typ)
			vars[i] = v
			lhs[i] = v
		}
		call := ir.NewCallExpr(pos, ir.OCALL, supportSym, callArgs)
		body = append(body, ir.NewAssignListStmt(pos, ir.OAS2, lhs, []ir.Node{call}))

		res := newLocal("res", info.ptrType)
		body = append(body, ir.NewAssignStmt(pos, res, ir.NewUnaryExpr(pos, ir.ONEW, ir.TypeNode(info.structType))))

		switch nativeID {
		case "tynel.path.parse":
			assigns, err := assignFields(res, info, []struct {
				name string
				val  ir.Node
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
			body = append(body, ir.NewAssignStmt(pos, st, ir.NewUnaryExpr(pos, ir.ONEW, ir.TypeNode(statInfo.structType))))
			statAssigns, err := assignFields(st, statInfo, []struct {
				name string
				val  ir.Node
			}{
				{"isFile", vars[1]}, {"isDir", vars[2]}, {"size", vars[3]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, statAssigns...)
			resAssigns, err := assignFields(res, info, []struct {
				name string
				val  ir.Node
			}{
				{"ok", vars[0]}, {"value", st}, {"code", vars[4]}, {"error", vars[5]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, resAssigns...)
		case "tynel.fs.read_text_file", "tynel.fs.cwd", "tynel.fs.exists", "tynel.fs.read_dir":
			assigns, err := assignFields(res, info, []struct {
				name string
				val  ir.Node
			}{
				{"ok", vars[0]}, {"value", vars[1]}, {"code", vars[2]}, {"error", vars[3]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, assigns...)
		case "tynel.time.format_utc_iso", "tynel.time.parse_utc_iso", "tynel.time.from_utc_date_time":
			assigns, err := assignFields(res, info, []struct {
				name string
				val  ir.Node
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
			body = append(body, ir.NewAssignStmt(pos, dt, ir.NewUnaryExpr(pos, ir.ONEW, ir.TypeNode(dtInfo.structType))))
			dtAssigns, err := assignFields(dt, dtInfo, []struct {
				name string
				val  ir.Node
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
				val  ir.Node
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
				val  ir.Node
			}{
				{"ok", vars[0]}, {"code", vars[1]}, {"error", vars[2]},
			})
			if err != nil {
				return nil, err
			}
			body = append(body, assigns...)
		}
		body = append(body, ir.NewReturnStmt(pos, []ir.Node{res}))
	}

	fn.Body = body
	s.collFuncs[key] = fn
	s.collOrder = append(s.collOrder, fn)
	return fn, nil
}

// tuple 为定长元组构造 Go 结构体。字段名是位置名 f0、f1，索引越界在 NIR
// 验证阶段已经拒绝，bridge 只按位置选择字段。
func (s *supportSymbols) tuple(id typeID) (*tupleInfo, error) {
	if info, ok := s.tuples[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "tuple" {
		return nil, fmt.Errorf("类型 id %d 不是 tuple 类型", id)
	}
	if len(def.Elements) == 0 {
		return nil, fmt.Errorf("元组类型 id %d 没有元素", id)
	}
	if s.building[int(id)] {
		return nil, fmt.Errorf("递归元组类型 id %d 还没有实现", id)
	}
	s.building[int(id)] = true
	defer delete(s.building, int(id))

	info := &tupleInfo{id: def.ID}
	fields := make([]*types.Field, 0, len(def.Elements))
	for index, element := range def.Elements {
		fieldType, err := s.typeFor(element)
		if err != nil {
			return nil, fmt.Errorf("元组类型 id %d 的第 %d 个元素：%w", id, index+1, err)
		}
		sym := types.LocalPkg.Lookup(fmt.Sprintf("f%d", index))
		fields = append(fields, types.NewField(base.AutogeneratedPos, sym, fieldType))
		info.fields = append(info.fields, sym)
		info.fieldTypes = append(info.fieldTypes, fieldType)
	}
	info.structType = types.NewStruct(fields)
	info.ptrType = types.NewPtr(info.structType)
	s.tuples[int(id)] = info
	s.tupleByPtr[info.ptrType] = info
	return info, nil
}

// functionType 把 NIR 函数类型构造成 Go 签名。函数值直接使用 Go func 值，
// 这只是后端表示，不进入 NIR。
func (s *supportSymbols) functionType(id typeID, def typeDef) (*types.Type, error) {
	if t, ok := s.funcTypes[int(id)]; ok {
		return t, nil
	}
	if s.building[int(id)] {
		return nil, fmt.Errorf("递归函数类型 id %d 还没有实现", id)
	}
	s.building[int(id)] = true
	defer delete(s.building, int(id))

	params := make([]*types.Field, 0, len(def.Params))
	for _, pid := range def.Params {
		t, err := goType(pid, s)
		if err != nil {
			return nil, fmt.Errorf("函数类型 id %d 的参数：%w", id, err)
		}
		params = append(params, types.NewField(base.AutogeneratedPos, nil, t))
	}
	var results []*types.Field
	if def.Result != typeVoid {
		t, err := goType(def.Result, s)
		if err != nil {
			return nil, fmt.Errorf("函数类型 id %d 的返回值：%w", id, err)
		}
		results = append(results, types.NewField(base.AutogeneratedPos, nil, t))
	}
	sig := types.NewSignature(nil, params, results)
	s.funcTypes[int(id)] = sig
	return sig, nil
}

// union 为带标签联合构造 Go 结构体。空值成员只写标签，非空成员各有一个
// payload 字段；标签编号就是成员在类型表里的位置。
func (s *supportSymbols) union(id typeID) (*unionInfo, error) {
	if info, ok := s.unions[int(id)]; ok {
		return info, nil
	}
	def, ok := s.defs[int(id)]
	if !ok || def.Kind != "union" {
		return nil, fmt.Errorf("类型 id %d 不是 union 类型", id)
	}
	if len(def.Members) < 2 {
		return nil, fmt.Errorf("联合类型 id %d 少于两个成员", id)
	}
	if s.building[int(id)] {
		return nil, fmt.Errorf("递归联合类型 id %d 还没有实现", id)
	}
	s.building[int(id)] = true
	defer delete(s.building, int(id))

	info := &unionInfo{
		id:           def.ID,
		members:      def.Members,
		tags:         make(map[typeID]int, len(def.Members)),
		payloadField: make(map[typeID]*types.Sym),
		payloadType:  make(map[typeID]*types.Type),
	}
	tag := types.LocalPkg.Lookup("tag")
	info.tagField = tag
	fields := []*types.Field{types.NewField(base.AutogeneratedPos, tag, types.Types[types.TINT32])}
	for index, member := range def.Members {
		info.tags[member] = index
		if int(member) == typeNull || int(member) == typeUndefined {
			continue
		}
		fieldType, err := s.typeFor(member)
		if err != nil {
			return nil, fmt.Errorf("联合类型 id %d 的成员 %d：%w", id, member, err)
		}
		sym := types.LocalPkg.Lookup(fmt.Sprintf("v%d", index))
		fields = append(fields, types.NewField(base.AutogeneratedPos, sym, fieldType))
		info.payloadField[member] = sym
		info.payloadType[member] = fieldType
	}
	info.structType = types.NewStruct(fields)
	info.ptrType = types.NewPtr(info.structType)
	s.unions[int(id)] = info
	s.unionByPtr[info.ptrType] = info
	return info, nil
}

func signature(f function, pos src.XPos, support *supportSymbols) (*types.Type, error) {
	params := make([]*types.Field, 0, len(f.Params))
	for _, p := range f.Params {
		t, err := goType(p.Type, support)
		if err != nil {
			return nil, fmt.Errorf("函数 %q 的参数 %q：%w", f.Name, p.Name, err)
		}
		params = append(params, types.NewField(pos, nil, t))
	}
	var results []*types.Field
	if f.Result != typeVoid {
		t, err := goType(f.Result, support)
		if err != nil {
			return nil, fmt.Errorf("函数 %q 的返回类型：%w", f.Name, err)
		}
		results = append(results, types.NewField(pos, nil, t))
	}
	return types.NewSignature(nil, params, results), nil
}

// goType 把 NIR 类型 ID 映射成 Go 类型。bool 用一字节的 TBOOL，不借 float64
// 的 0 与 1 表示；string 用支持文件声明的 UTF-16 结构体。
func goType(t typeID, support *supportSymbols) (*types.Type, error) {
	switch int(t) {
	case typeNumber:
		return types.Types[types.TFLOAT64], nil
	case typeBool:
		return types.Types[types.TBOOL], nil
	case typeString:
		return support.stringType, nil
	}
	if int(t) >= 8 {
		return support.typeFor(t)
	}
	return nil, fmt.Errorf("类型 id %d 不支持", t)
}

// localScope 是 NIR 语句块在 bridge 里的名字表。NIR 允许子块遮蔽父块，
// 所以查找要沿父链走；Go 的局部变量名不能重复，重名时由 builder 改名。
type localScope struct {
	parent *localScope
	names  map[string]*ir.Name
}

func (s *localScope) child() *localScope {
	return &localScope{parent: s, names: make(map[string]*ir.Name)}
}

func (s *localScope) lookup(name string) (*ir.Name, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if n, ok := cur.names[name]; ok {
			return n, true
		}
	}
	return nil, false
}

func (s *localScope) define(name string, n *ir.Name) {
	s.names[name] = n
}

// bodyBuilder 把一次函数体的构造状态集中在一起：函数、被调函数表、支持函数、
// 参数表和已经用掉的 Go 局部变量名。
type bodyBuilder struct {
	fn          *ir.Func
	funcs       map[string]*ir.Func
	support     *supportSymbols
	pos         src.XPos
	params      map[string]*ir.Name
	used        map[string]bool
	discarded   int
	shadow      int
	jumpTargets map[int]bool // 被 break / continue 指向的循环 id
}

func buildBody(fn *ir.Func, f function, funcs map[string]*ir.Func, support *supportSymbols, pos src.XPos) error {
	b := &bodyBuilder{
		fn:          fn,
		funcs:       funcs,
		support:     support,
		pos:         pos,
		params:      make(map[string]*ir.Name, len(f.Params)),
		used:        make(map[string]bool),
		jumpTargets: make(map[int]bool),
	}
	collectJumpTargets(f.Body, b.jumpTargets)
	root := &localScope{names: make(map[string]*ir.Name)}
	for i, p := range f.Params {
		if i >= len(fn.Dcl) {
			return fmt.Errorf("函数 %q 的参数数量与声明不符", f.Name)
		}
		b.params[p.Name] = fn.Dcl[i]
		b.used[p.Name] = true
	}
	body, err := b.stmts(f.Body, root)
	if err != nil {
		return err
	}
	// 编译器把「没有函数体」当成外部声明：gc.compile 里 len(fn.Body)==0 时只
	// 生成声明、不生成代码。void 函数正常结束等价于一条空 return，补上它，
	// 空入口才会成为可执行函数。
	if len(body) == 0 {
		if f.Result != typeVoid {
			return fmt.Errorf("函数 %q 返回类型 id %d，但函数体为空", f.Name, f.Result)
		}
		body = append(body, ir.NewReturnStmt(pos, nil))
	}
	fn.Body = body
	return nil
}

func (b *bodyBuilder) stmts(stmts []stmt, sc *localScope) ([]ir.Node, error) {
	body := make([]ir.Node, 0, len(stmts))
	for _, s := range stmts {
		n, err := b.stmt(s, sc)
		if err != nil {
			return nil, err
		}
		if n != nil {
			body = append(body, n)
		}
		// return 之后的语句不可达。Go 编译器不接受不可达语句，NIR 保留它们
		// 是为了让验证器照样检查类型；生成阶段在这里停住。
		if stmtReturns(s) {
			break
		}
	}
	return body, nil
}

// stmtReturns 与 nir.BlockReturns 同构：return 直接结束，if 需要两臂都结束。
func stmtReturns(s stmt) bool {
	switch s.Op {
	case "return":
		return true
	case "if":
		return len(s.Then) > 0 && len(s.Else) > 0 &&
			stmtsReturn(s.Then) && stmtsReturn(s.Else)
	}
	return false
}

func stmtsReturn(stmts []stmt) bool {
	for _, s := range stmts {
		if stmtReturns(s) {
			return true
		}
	}
	return false
}

// collectJumpTargets 收集函数体里 break / continue 指向的循环 id。只有被跳转
// 指向的循环才加 Go 标签：Go 拒绝「定义了却没人用」的标签，而无标签跳转本身
// 只能命中最近一层循环。
func collectJumpTargets(stmts []stmt, out map[int]bool) {
	for _, s := range stmts {
		switch s.Op {
		case "break", "continue":
			out[s.Target] = true
		case "if":
			collectJumpTargets(s.Then, out)
			collectJumpTargets(s.Else, out)
		case "while":
			collectJumpTargets(s.CondPre, out)
			collectJumpTargets(s.Body, out)
		}
	}
}

// loopLabel 返回循环 id 对应的 Go 标签符号。循环 id 在同一函数内唯一，
// 标签因此不会重名。
func (b *bodyBuilder) loopLabel(id int) *types.Sym {
	return typecheck.Lookup(fmt.Sprintf("_tynel_loop%d", id))
}

func (b *bodyBuilder) stmt(s stmt, sc *localScope) (ir.Node, error) {
	switch s.Op {
	case "return":
		if s.Value == nil {
			return ir.NewReturnStmt(b.pos, nil), nil
		}
		v, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		return ir.NewReturnStmt(b.pos, []ir.Node{v}), nil
	case "let":
		if s.Value == nil {
			return nil, fmt.Errorf("let %q 缺少值", s.Name)
		}
		if _, exists := sc.names[s.Name]; exists {
			return nil, fmt.Errorf("局部值 %q 重复定义", s.Name)
		}
		v, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		// 局部值就是一个 Go 自动变量：声明在函数里，赋值一次，之后按名字读。
		// 类型跟着值走，bool 局部值不会被塞进 float64 槽位。
		typ, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, err
		}
		local := b.newLocal(s.Name, typ)
		sc.define(s.Name, local)
		return ir.NewAssignStmt(b.pos, local, v), nil
	case "object":
		if s.Name == "" {
			return nil, fmt.Errorf("object 缺少 name")
		}
		info, err := b.support.object(s.Type)
		if err != nil {
			return nil, err
		}
		local := b.newLocal(s.Name, info.ptrType)
		sc.define(s.Name, local)
		alloc := ir.NewUnaryExpr(b.pos, ir.ONEW, ir.TypeNode(info.structType))
		body := []ir.Node{ir.NewAssignStmt(b.pos, local, alloc)}
		for _, field := range s.Fields {
			sym, ok := info.fields[field.Name]
			if !ok {
				return nil, fmt.Errorf("对象类型 id %d 没有字段 %q", s.Type, field.Name)
			}
			value, err := b.expr(&field.Value, sc)
			if err != nil {
				return nil, err
			}
			selector := ir.NewSelectorExpr(b.pos, ir.ODOT, local, sym)
			body = append(body, ir.NewAssignStmt(b.pos, selector, value))
		}
		return ir.NewBlockStmt(b.pos, body), nil
	case "array", "tuple":
		if s.Name == "" {
			return nil, fmt.Errorf("%s 缺少 name", s.Op)
		}
		def, ok := b.support.defs[int(s.Type)]
		if !ok || def.Kind != s.Op {
			return nil, fmt.Errorf("%s 的类型 id %d 不是 %s", s.Op, s.Type, s.Op)
		}
		if s.Op == "array" {
			element, err := b.support.typeFor(def.Element)
			if err != nil {
				return nil, fmt.Errorf("数组类型 id %d：%w", s.Type, err)
			}
			sliceType := types.NewSlice(element)
			items := make([]ir.Node, 0, len(s.Items))
			for i := range s.Items {
				value, err := b.expr(&s.Items[i], sc)
				if err != nil {
					return nil, err
				}
				items = append(items, value)
			}
			literal := ir.NewCompLitExpr(b.pos, ir.OCOMPLIT, sliceType, items)
			local := b.newLocal(s.Name, sliceType)
			sc.define(s.Name, local)
			return ir.NewBlockStmt(b.pos, []ir.Node{ir.NewAssignStmt(b.pos, local, literal)}), nil
		}
		info, err := b.support.tuple(s.Type)
		if err != nil {
			return nil, err
		}
		if len(s.Items) != len(info.fields) {
			return nil, fmt.Errorf("元组类型 id %d 需要 %d 个元素，实际 %d 个", s.Type, len(info.fields), len(s.Items))
		}
		local := b.newLocal(s.Name, info.ptrType)
		sc.define(s.Name, local)
		alloc := ir.NewUnaryExpr(b.pos, ir.ONEW, ir.TypeNode(info.structType))
		body := []ir.Node{ir.NewAssignStmt(b.pos, local, alloc)}
		for i := range s.Items {
			value, err := b.expr(&s.Items[i], sc)
			if err != nil {
				return nil, err
			}
			selector := ir.NewSelectorExpr(b.pos, ir.ODOT, local, info.fields[i])
			body = append(body, ir.NewAssignStmt(b.pos, selector, value))
		}
		return ir.NewBlockStmt(b.pos, body), nil
	case "index":
		if s.Name == "" || s.Value == nil || s.Index == nil {
			return nil, fmt.Errorf("index 缺少 name、value 或 index")
		}
		baseType, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, err
		}
		resultType, err := b.support.typeFor(s.Type)
		if err != nil {
			return nil, fmt.Errorf("index 的结果类型：%w", err)
		}
		if baseType.Kind() == types.TSLICE {
			if baseType.Elem() != resultType {
				return nil, fmt.Errorf("index 的结果类型 %v 与数组元素 %v 不同", resultType, baseType.Elem())
			}
			return b.arrayIndex(s, sc, baseType)
		}
		info, ok := b.support.tupleByPtr[baseType]
		if !ok {
			return nil, fmt.Errorf("index 的对象既不是数组也不是元组")
		}
		slot, ok := bridgeIndex(s.Index)
		if !ok {
			return nil, fmt.Errorf("元组索引必须是编译期整数")
		}
		if slot >= len(info.fields) {
			return nil, fmt.Errorf("元组索引 %d 越界；长度是 %d", slot, len(info.fields))
		}
		if info.fieldTypes[slot] != resultType {
			return nil, fmt.Errorf("元组第 %d 个元素类型 %v 与 index 结果 %v 不同", slot, info.fieldTypes[slot], resultType)
		}
		base, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		local := b.newLocal(s.Name, resultType)
		sc.define(s.Name, local)
		selector := ir.NewSelectorExpr(b.pos, ir.ODOT, base, info.fields[slot])
		return ir.NewBlockStmt(b.pos, []ir.Node{ir.NewAssignStmt(b.pos, local, selector)}), nil
	case "wrap":
		if s.Name == "" || s.Value == nil {
			return nil, fmt.Errorf("wrap 缺少 name 或 value")
		}
		info, err := b.support.union(s.Type)
		if err != nil {
			return nil, err
		}
		member := typeID(0)
		var payload ir.Node
		switch s.Value.Op {
		case "null":
			member = typeNull
		case "undefined":
			member = typeUndefined
		default:
			valueType, err := b.exprType(s.Value, sc)
			if err != nil {
				return nil, err
			}
			for _, candidate := range info.members {
				if info.payloadType[candidate] == valueType {
					member = candidate
					break
				}
			}
			if member == 0 {
				return nil, fmt.Errorf("wrap 的值类型 %v 不是联合 %d 的成员", valueType, s.Type)
			}
			payload, err = b.expr(s.Value, sc)
			if err != nil {
				return nil, err
			}
		}
		tag, ok := info.tags[member]
		if !ok {
			return nil, fmt.Errorf("wrap 的成员类型 %d 不在联合 %d 里", member, s.Type)
		}
		local := b.newLocal(s.Name, info.ptrType)
		sc.define(s.Name, local)
		alloc := ir.NewUnaryExpr(b.pos, ir.ONEW, ir.TypeNode(info.structType))
		body := []ir.Node{ir.NewAssignStmt(b.pos, local, alloc)}
		body = append(body, ir.NewAssignStmt(b.pos,
			ir.NewSelectorExpr(b.pos, ir.ODOT, local, info.tagField),
			int32Literal(b.pos, tag),
		))
		if payload != nil {
			sym, ok := info.payloadField[member]
			if !ok {
				return nil, fmt.Errorf("联合 %d 的成员 %d 没有 payload 字段", s.Type, member)
			}
			body = append(body, ir.NewAssignStmt(b.pos,
				ir.NewSelectorExpr(b.pos, ir.ODOT, local, sym), payload))
		}
		return ir.NewBlockStmt(b.pos, body), nil
	case "unwrap":
		if s.Name == "" || s.Value == nil {
			return nil, fmt.Errorf("unwrap 缺少 name 或 value")
		}
		baseType, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, err
		}
		info, ok := b.support.unionByPtr[baseType]
		if !ok {
			return nil, fmt.Errorf("unwrap 的 value 不是联合类型")
		}
		member := typeID(s.Type)
		expected, ok := info.tags[member]
		if !ok {
			return nil, fmt.Errorf("unwrap 的目标类型 %d 不在联合 %d 里", member, info.id)
		}
		sym, ok := info.payloadField[member]
		if !ok {
			return nil, fmt.Errorf("unwrap 的目标类型 %d 没有 payload 字段", member)
		}
		fieldType := info.payloadType[member]
		base, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		unionLocal := b.newLocal("_tmp_union", info.ptrType)
		tagLocal := b.newLocal("_tmp_union_tag", types.Types[types.TINT32])
		local := b.newLocal(s.Name, fieldType)
		sc.define(s.Name, local)
		body := []ir.Node{
			ir.NewAssignStmt(b.pos, unionLocal, base),
			ir.NewAssignStmt(b.pos, tagLocal,
				ir.NewSelectorExpr(b.pos, ir.ODOT, unionLocal, info.tagField)),
			ir.NewCallExpr(b.pos, ir.OCALL, b.support.checkTag, []ir.Node{
				tagLocal, int32Literal(b.pos, expected),
			}),
			ir.NewAssignStmt(b.pos, local,
				ir.NewSelectorExpr(b.pos, ir.ODOT, unionLocal, sym)),
		}
		return ir.NewBlockStmt(b.pos, body), nil
	case "discard":
		v, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		if b.isVoidCall(s.Value) {
			// void 调用本身就是语句形状，直接放进函数体。
			return v, nil
		}
		// 数值或布尔表达式不能裸着当语句：一个光秃秃的变量名会让编译器报
		// "unexpected stmt"。赋给一个从不读取的临时变量，求值照做，
		// 结果丢掉；死存储由 SSA 清掉。
		typ, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, err
		}
		b.discarded++
		sym := &types.Sym{Name: fmt.Sprintf("_tynel_discard_%d", b.discarded), Pkg: types.LocalPkg}
		tmp := b.fn.NewLocal(b.pos, sym, typ)
		return ir.NewAssignStmt(b.pos, tmp, v), nil
	case "print":
		v, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		// print 不生成 Go 源码，而是调用固定支持函数；number 与 bool 各有
		// 一个目标，选择依据是值的类型，不是运行时的判断。
		typ, err := b.exprType(s.Value, sc)
		if err != nil {
			return nil, err
		}
		target := b.support.printFloat
		switch typ {
		case types.Types[types.TFLOAT64]:
		case types.Types[types.TBOOL]:
			target = b.support.printBool
		case b.support.stringType:
			target = b.support.printString
		default:
			return nil, fmt.Errorf("print 不支持类型 %v", typ)
		}
		return ir.NewCallExpr(b.pos, ir.OCALL, target, []ir.Node{v}), nil
	case "if":
		if s.Cond == nil {
			return nil, fmt.Errorf("if 缺少条件")
		}
		cond, err := b.expr(s.Cond, sc)
		if err != nil {
			return nil, err
		}
		then, err := b.stmts(s.Then, sc.child())
		if err != nil {
			return nil, err
		}
		var els []ir.Node
		if len(s.Else) > 0 {
			els, err = b.stmts(s.Else, sc.child())
			if err != nil {
				return nil, err
			}
		}
		return ir.NewIfStmt(b.pos, cond, then, els), nil
	case "short":
		if s.Name == "" || s.Left == nil || s.Value == nil {
			return nil, fmt.Errorf("short 缺少 name、left 或 value")
		}
		if s.Operator != "&&" && s.Operator != "||" {
			return nil, fmt.Errorf("short 的运算符 %q 不支持", s.Operator)
		}
		left, err := b.expr(s.Left, sc)
		if err != nil {
			return nil, err
		}
		// 结果先落在 bool 局部值里；右侧的准备工作与右值只在需要时执行，
		// 执行完再把结果写回同一个局部值。
		local := b.newLocal(s.Name, types.Types[types.TBOOL])
		sc.define(s.Name, local)
		rightScope := sc.child()
		right, err := b.stmts(s.Right, rightScope)
		if err != nil {
			return nil, err
		}
		value, err := b.expr(s.Value, rightScope)
		if err != nil {
			return nil, err
		}
		var cond ir.Node = local
		if s.Operator == "||" {
			cond = ir.NewUnaryExpr(b.pos, ir.ONOT, local)
		}
		rightBody := append(right, ir.NewAssignStmt(b.pos, local, value))
		return ir.NewBlockStmt(b.pos, []ir.Node{
			ir.NewAssignStmt(b.pos, local, left),
			ir.NewIfStmt(b.pos, cond, rightBody, nil),
		}), nil
	case "select":
		if s.Name == "" || s.Cond == nil || s.ThenValue == nil || s.ElseValue == nil {
			return nil, fmt.Errorf("select 缺少 name、cond、thenValue 或 elseValue")
		}
		cond, err := b.expr(s.Cond, sc)
		if err != nil {
			return nil, err
		}
		thenScope := sc.child()
		thenPre, err := b.stmts(s.Then, thenScope)
		if err != nil {
			return nil, err
		}
		thenValue, err := b.expr(s.ThenValue, thenScope)
		if err != nil {
			return nil, err
		}
		elseScope := sc.child()
		elsePre, err := b.stmts(s.Else, elseScope)
		if err != nil {
			return nil, err
		}
		elseValue, err := b.expr(s.ElseValue, elseScope)
		if err != nil {
			return nil, err
		}
		// 表达式节点的 Go 类型要等 typecheck 才补齐，这里以 NIR 的 result
		// 声明为准；验证器已经保证两条分支与它一致。
		typ, err := goType(s.Type, b.support)
		if err != nil {
			return nil, fmt.Errorf("select 的结果类型：%w", err)
		}
		local := b.newLocal(s.Name, typ)
		sc.define(s.Name, local)
		thenBody := append(thenPre, ir.NewAssignStmt(b.pos, local, thenValue))
		elseBody := append(elsePre, ir.NewAssignStmt(b.pos, local, elseValue))
		return ir.NewBlockStmt(b.pos, []ir.Node{
			ir.NewIfStmt(b.pos, cond, thenBody, elseBody),
		}), nil
	case "set":
		if s.Name == "" || s.Value == nil {
			return nil, fmt.Errorf("set 缺少 name 或 value")
		}
		local, ok := sc.lookup(s.Name)
		if !ok {
			return nil, fmt.Errorf("set 的目标 %q 不在作用域里", s.Name)
		}
		value, err := b.expr(s.Value, sc)
		if err != nil {
			return nil, err
		}
		return ir.NewAssignStmt(b.pos, local, value), nil
	case "while":
		if s.Cond == nil {
			return nil, fmt.Errorf("while 缺少 cond")
		}
		// Go 的 for 条件不能带准备语句。条件准备放进循环体开头，每轮重新
		// 执行；条件为假时用 break 退出。这样 side effect 与 NIR 的 CondPre
		// 一致，而不是只算一次。
		condScope := sc.child()
		condPre, err := b.stmts(s.CondPre, condScope)
		if err != nil {
			return nil, err
		}
		cond, err := b.expr(s.Cond, condScope)
		if err != nil {
			return nil, err
		}
		body, err := b.stmts(s.Body, sc.child())
		if err != nil {
			return nil, err
		}
		loopBody := append(condPre, ir.NewIfStmt(b.pos,
			ir.NewUnaryExpr(b.pos, ir.ONOT, cond),
			[]ir.Node{ir.NewBranchStmt(b.pos, ir.OBREAK, nil)},
			nil,
		))
		loopBody = append(loopBody, body...)
		loop := ir.NewForStmt(b.pos, nil, nil, nil, loopBody, false)
		if b.jumpTargets[s.ID] {
			loop.Label = b.loopLabel(s.ID)
		}
		return loop, nil
	case "break", "continue":
		op := ir.OBREAK
		if s.Op == "continue" {
			op = ir.OCONTINUE
		}
		var label *types.Sym
		if b.jumpTargets[s.Target] {
			label = b.loopLabel(s.Target)
		}
		return ir.NewBranchStmt(b.pos, op, label), nil
	default:
		return nil, fmt.Errorf("不支持的语句 op %q", s.Op)
	}
}

// arrayIndex 生成带运行时边界检查的数组读取。索引先由支持函数转成 int，
// 越界或非整数时以运行时数据错误退出；正常路径再用 Go 的索引表达式取值。
func (b *bodyBuilder) arrayIndex(s stmt, sc *localScope, sliceType *types.Type) (ir.Node, error) {
	base, err := b.expr(s.Value, sc)
	if err != nil {
		return nil, err
	}
	index, err := b.expr(s.Index, sc)
	if err != nil {
		return nil, err
	}
	baseLocal := b.newLocal("_tmp_index_base", sliceType)
	indexFloat := b.newLocal("_tmp_index_number", types.Types[types.TFLOAT64])
	indexInt := b.newLocal("_tmp_index_int", types.Types[types.TINT])
	length := b.newLocal("_tmp_index_len", types.Types[types.TINT])

	toInt := ir.NewCallExpr(b.pos, ir.OCALL, b.support.indexToInt, []ir.Node{indexFloat})
	lenExpr := ir.NewUnaryExpr(b.pos, ir.OLEN, baseLocal)
	zero := ir.NewBasicLit(b.pos, types.Types[types.TINT], constant.MakeInt64(0))
	negative := ir.NewBinaryExpr(b.pos, ir.OLT, indexInt, zero)
	tooLarge := ir.NewBinaryExpr(b.pos, ir.OGE, indexInt, length)
	report := func() ir.Node {
		return ir.NewCallExpr(b.pos, ir.OCALL, b.support.bounds, []ir.Node{indexInt, length})
	}
	elem := ir.NewIndexExpr(b.pos, baseLocal, indexInt)

	local := b.newLocal(s.Name, sliceType.Elem())
	sc.define(s.Name, local)
	return ir.NewBlockStmt(b.pos, []ir.Node{
		ir.NewAssignStmt(b.pos, baseLocal, base),
		ir.NewAssignStmt(b.pos, indexFloat, index),
		ir.NewAssignStmt(b.pos, indexInt, toInt),
		ir.NewAssignStmt(b.pos, length, lenExpr),
		ir.NewIfStmt(b.pos, negative, []ir.Node{report()}, nil),
		ir.NewIfStmt(b.pos, tooLarge, []ir.Node{report()}, nil),
		ir.NewAssignStmt(b.pos, local, elem),
	}), nil
}

// int32Literal 构造联合标签常量。
func int32Literal(pos src.XPos, v int) ir.Node {
	return ir.NewBasicLit(pos, types.Types[types.TINT32], constant.MakeInt64(int64(v)))
}

// bridgeIndex 取出元组索引要求的非负整数数字字面量。
func bridgeIndex(e *expr) (int, bool) {
	if e == nil || e.Op != "number" || e.Bits == "" {
		return 0, false
	}
	bits, err := parseBits(e.Bits)
	if err != nil {
		return 0, false
	}
	v := math.Float64frombits(bits)
	if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v < 0 || v > 1<<31-1 {
		return 0, false
	}
	return int(v), true
}

// newLocal 造一个 Go 自动变量。同名的局部值可能出现在不同的 NIR 块里，Go
// 的符号名不能重复，所以后出现的加后缀；NIR 里的名字仍按作用域解析。
func (b *bodyBuilder) newLocal(name string, typ *types.Type) *ir.Name {
	symName := name
	for b.used[symName] {
		b.shadow++
		symName = fmt.Sprintf("%s$%d", name, b.shadow)
	}
	b.used[symName] = true
	sym := &types.Sym{Name: symName, Pkg: types.LocalPkg}
	return b.fn.NewLocal(b.pos, sym, typ)
}

func (b *bodyBuilder) expr(e *expr, sc *localScope) (ir.Node, error) {
	if e == nil {
		return nil, fmt.Errorf("表达式为空")
	}
	switch e.Op {
	case "number":
		bits, err := parseBits(e.Bits)
		if err != nil {
			return nil, err
		}
		v := math.Float64frombits(bits)
		if needsBits(v) {
			// NaN、无穷和负零没有字面量形式：go/constant 会把负零归一成
			// 正零，也没有 NaN 和无穷的表示。改成调用按位构造的支持函数。
			lit := ir.NewBasicLit(b.pos, types.Types[types.TUINT64], constant.MakeUint64(bits))
			return ir.NewCallExpr(b.pos, ir.OCALL, b.support.bits, []ir.Node{lit}), nil
		}
		return ir.NewBasicLit(b.pos, types.Types[types.TFLOAT64], constant.MakeFloat64(v)), nil
	case "bool":
		value, ok := e.BoolValue()
		if !ok {
			return nil, fmt.Errorf("bool 缺少布尔 value")
		}
		return ir.NewBasicLit(b.pos, types.Types[types.TBOOL], constant.MakeBool(value)), nil
	case "string":
		value, ok := e.StringValue()
		if !ok {
			return nil, fmt.Errorf("string 缺少字符串 value")
		}
		lit := ir.NewBasicLit(b.pos, types.Types[types.TSTRING], constant.MakeString(value))
		return ir.NewCallExpr(b.pos, ir.OCALL, b.support.fromUTF8, []ir.Node{lit}), nil
	case "null", "undefined":
		return nil, fmt.Errorf("%s 只能作为联合构造的成员", e.Op)
	case "concat":
		x, err := b.expr(e.Left, sc)
		if err != nil {
			return nil, err
		}
		y, err := b.expr(e.Right, sc)
		if err != nil {
			return nil, err
		}
		return ir.NewCallExpr(b.pos, ir.OCALL, b.support.concat, []ir.Node{x, y}), nil
	case "strlen":
		x, err := b.expr(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		return ir.NewCallExpr(b.pos, ir.OCALL, b.support.length, []ir.Node{x}), nil
	case "len":
		x, err := b.expr(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		length := ir.NewUnaryExpr(b.pos, ir.OLEN, x)
		return ir.NewConvExpr(b.pos, ir.OCONV, types.Types[types.TFLOAT64], length), nil
	case "field":
		baseType, err := b.exprType(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		info, ok := b.support.byPointer[baseType]
		if !ok {
			return nil, fmt.Errorf("field 的对象不是已知对象类型")
		}
		sym, ok := info.fields[e.Name]
		if !ok {
			return nil, fmt.Errorf("对象类型 id %d 没有字段 %q", info.id, e.Name)
		}
		base, err := b.expr(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		return ir.NewSelectorExpr(b.pos, ir.ODOT, base, sym), nil
	case "is":
		if e.Operand == nil {
			return nil, fmt.Errorf("is 缺少操作数")
		}
		baseType, err := b.exprType(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		info, ok := b.support.unionByPtr[baseType]
		if !ok {
			return nil, fmt.Errorf("is 的操作数不是联合类型")
		}
		member := typeID(e.Type)
		expected, ok := info.tags[member]
		if !ok {
			return nil, fmt.Errorf("is 的目标类型 %d 不在联合 %d 里", member, info.id)
		}
		base, err := b.expr(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		tag := ir.NewSelectorExpr(b.pos, ir.ODOT, base, info.tagField)
		return ir.NewBinaryExpr(b.pos, ir.OEQ, tag, int32Literal(b.pos, expected)), nil
	case "not":
		if e.Operand == nil {
			return nil, fmt.Errorf("not 缺少操作数")
		}
		x, err := b.expr(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		return ir.NewUnaryExpr(b.pos, ir.ONOT, x), nil
	case "param":
		n, ok := b.params[e.Name]
		if !ok {
			return nil, fmt.Errorf("引用不存在的参数 %q", e.Name)
		}
		return n, nil
	case "local":
		n, ok := sc.lookup(e.Name)
		if !ok {
			return nil, fmt.Errorf("引用未定义的局部值 %q", e.Name)
		}
		return n, nil
	case "call":
		callee, ok := b.funcs[e.Function]
		if !ok {
			return nil, fmt.Errorf("调用不存在的函数 %q", e.Function)
		}
		args := make([]ir.Node, 0, len(e.Args))
		for i := range e.Args {
			a, err := b.expr(&e.Args[i], sc)
			if err != nil {
				return nil, err
			}
			args = append(args, a)
		}
		return ir.NewCallExpr(b.pos, ir.OCALL, callee.Nname, args), nil
	case "func":
		callee, ok := b.funcs[e.Function]
		if !ok {
			return nil, fmt.Errorf("func 引用了不存在的函数 %q", e.Function)
		}
		return callee.Nname, nil
	case "invoke":
		if e.Callee == nil {
			return nil, fmt.Errorf("invoke 缺少被调用者")
		}
		base, err := b.expr(e.Callee, sc)
		if err != nil {
			return nil, err
		}
		args := make([]ir.Node, 0, len(e.Args))
		for i := range e.Args {
			a, err := b.expr(&e.Args[i], sc)
			if err != nil {
				return nil, err
			}
			args = append(args, a)
		}
		return ir.NewCallExpr(b.pos, ir.OCALL, base, args), nil
	case "native":
		if len(e.TypeArgs) > 0 && strings.HasPrefix(e.Function, "tynel.collections.") {
			target, err := b.support.collectionHelper(e.Function, e.TypeArgs[0], b.pos)
			if err != nil {
				return nil, err
			}
			args := make([]ir.Node, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc)
				if err != nil {
					return nil, err
				}
				args = append(args, a)
			}
			return ir.NewCallExpr(b.pos, ir.OCALL, target.Nname, args), nil
		}
		if _, isObjWrap := objectNativeSupportMap[e.Function]; isObjWrap {
			var paramObjTypeID, resultObjTypeID typeID
			if e.Function == "tynel.path.format" || e.Function == "tynel.time.from_utc_date_time" {
				if len(e.Args) != 1 {
					return nil, fmt.Errorf("%s 缺少参数", e.Function)
				}
				argType, err := b.exprType(&e.Args[0], sc)
				if err != nil {
					return nil, err
				}
				info, ok := b.support.byPointer[argType]
				if !ok {
					return nil, fmt.Errorf("%s 参数不是已知对象类型", e.Function)
				}
				paramObjTypeID = typeID(info.id)
			}
			if e.Function != "tynel.path.format" {
				resultObjTypeID = e.Type
			}
			target, err := b.support.objectNativeHelper(e.Function, paramObjTypeID, resultObjTypeID, b.pos)
			if err != nil {
				return nil, err
			}
			args := make([]ir.Node, 0, len(e.Args))
			for i := range e.Args {
				a, err := b.expr(&e.Args[i], sc)
				if err != nil {
					return nil, err
				}
				args = append(args, a)
			}
			return ir.NewCallExpr(b.pos, ir.OCALL, target.Nname, args), nil
		}
		target, ok := b.support.natives[e.Function]
		if !ok {
			return nil, fmt.Errorf("未知的原生绑定 %q", e.Function)
		}
		args := make([]ir.Node, 0, len(e.Args))
		for i := range e.Args {
			a, err := b.expr(&e.Args[i], sc)
			if err != nil {
				return nil, err
			}
			args = append(args, a)
		}
		return ir.NewCallExpr(b.pos, ir.OCALL, target, args), nil
	case "binary":
		op, ok := binaryOps[e.Operator]
		if !ok {
			return nil, fmt.Errorf("不支持的运算符 %q", e.Operator)
		}
		x, err := b.expr(e.Left, sc)
		if err != nil {
			return nil, err
		}
		y, err := b.expr(e.Right, sc)
		if err != nil {
			return nil, err
		}
		return ir.NewBinaryExpr(b.pos, op, x, y), nil
	case "compare":
		leftType, err := b.exprType(e.Left, sc)
		if err != nil {
			return nil, err
		}
		x, err := b.expr(e.Left, sc)
		if err != nil {
			return nil, err
		}
		y, err := b.expr(e.Right, sc)
		if err != nil {
			return nil, err
		}
		if leftType == b.support.stringType {
			// 字符串按内容比较，不能直接用 Go 的结构体相等：结构体只比较
			// 指针和长度，内容不同但存储相同的情况必须逐 code unit 判断。
			if e.Operator != "===" && e.Operator != "!==" {
				return nil, fmt.Errorf("字符串不支持比较运算符 %q", e.Operator)
			}
			equal := ir.NewCallExpr(b.pos, ir.OCALL, b.support.equal, []ir.Node{x, y})
			if e.Operator == "!==" {
				return ir.NewUnaryExpr(b.pos, ir.ONOT, equal), nil
			}
			return equal, nil
		}
		op, ok := compareOps[e.Operator]
		if !ok {
			return nil, fmt.Errorf("不支持的比较运算符 %q", e.Operator)
		}
		return ir.NewBinaryExpr(b.pos, op, x, y), nil
	default:
		return nil, fmt.Errorf("不支持的表达式 op %q", e.Op)
	}
}

// exprType 返回一个 NIR 表达式在 Go 里的类型。局部值、参数和调用的类型
// 从已建好的声明上取；字面量与运算按操作符判断。它只服务于「分配什么类型的
// 局部变量」「调用哪个打印函数」，不重复验证器的工作。
func (b *bodyBuilder) exprType(e *expr, sc *localScope) (*types.Type, error) {
	switch e.Op {
	case "number", "binary", "strlen":
		return types.Types[types.TFLOAT64], nil
	case "bool", "not", "compare":
		return types.Types[types.TBOOL], nil
	case "string", "concat":
		return b.support.stringType, nil
	case "len":
		return types.Types[types.TFLOAT64], nil
	case "is":
		return types.Types[types.TBOOL], nil
	case "field":
		baseType, err := b.exprType(e.Operand, sc)
		if err != nil {
			return nil, err
		}
		info, ok := b.support.byPointer[baseType]
		if !ok {
			return nil, fmt.Errorf("field 的对象不是已知对象类型")
		}
		fieldType, ok := info.fieldTypes[e.Name]
		if !ok {
			return nil, fmt.Errorf("对象类型 id %d 没有字段 %q", info.id, e.Name)
		}
		return fieldType, nil
	case "param":
		n, ok := b.params[e.Name]
		if !ok {
			return nil, fmt.Errorf("引用不存在的参数 %q", e.Name)
		}
		return n.Type(), nil
	case "local":
		n, ok := sc.lookup(e.Name)
		if !ok {
			return nil, fmt.Errorf("引用未定义的局部值 %q", e.Name)
		}
		return n.Type(), nil
	case "call":
		callee, ok := b.funcs[e.Function]
		if !ok {
			return nil, fmt.Errorf("调用不存在的函数 %q", e.Function)
		}
		results := callee.Type().Results()
		if len(results) != 1 {
			return nil, fmt.Errorf("函数 %q 没有返回值，不能作为值使用", e.Function)
		}
		return results[0].Type, nil
	case "func":
		return b.support.typeFor(typeID(e.Type))
	case "invoke", "native":
		if e.Type == typeVoid {
			return nil, fmt.Errorf("void 调用没有值类型")
		}
		return b.support.typeFor(typeID(e.Type))
	}
	return nil, fmt.Errorf("无法确定表达式 op %q 的类型", e.Op)
}

// isVoidCall 报告一个 NIR 表达式是不是对 void 函数的直接调用。只有它可以直接
// 作为语句；其他表达式需要一个承接结果的位置。
func (b *bodyBuilder) isVoidCall(e *expr) bool {
	if e == nil {
		return false
	}
	if e.Op == "invoke" || e.Op == "native" {
		return e.Type == typeVoid
	}
	if e.Op != "call" {
		return false
	}
	callee, ok := b.funcs[e.Function]
	if !ok {
		return false
	}
	return len(callee.Type().Results()) == 0
}

func needsBits(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0) || (v == 0 && math.Signbit(v))
}

func parseBits(bits string) (uint64, error) {
	s := strings.TrimSpace(bits)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X")
	if len(s) != 16 {
		return 0, fmt.Errorf("bits %q 必须是 16 位十六进制", bits)
	}
	v, err := strconv.ParseUint(s, 16, 64)
	if err != nil {
		return 0, fmt.Errorf("bits %q 不是合法的十六进制：%w", bits, err)
	}
	return v, nil
}

// NIR 文件的必要字段。完整结构与校验在 compiler/nir，这里只读 bridge 用得上的部分。
type module struct {
	SchemaVersion int        `json:"schemaVersion"`
	Types         []typeDef  `json:"types"`
	Entry         string     `json:"entry"`
	Functions     []function `json:"functions"`
}

type typeDef struct {
	ID         int            `json:"id"`
	Kind       string         `json:"kind"`
	Name       string         `json:"name"`
	Properties []typeProperty `json:"properties"`
	Element    typeID         `json:"element"`
	Elements   []typeID       `json:"elements"`
	Members    []typeID       `json:"members"`
	Params     []typeID       `json:"params"`
	Result     typeID         `json:"result"`
}

type typeProperty struct {
	Name     string `json:"name"`
	Type     typeID `json:"type"`
	Optional bool   `json:"optional"`
}

// typeID 接受 schema 3 的整数 ID，也接受 schema 1/2 的字符串类型名。bridge
// 只做最小兼容；完整的版本与类型校验仍由 compiler/nir 负责。
type typeID int

func (t *typeID) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	switch text {
	case `"number"`:
		*t = typeNumber
		return nil
	case `"bool"`:
		*t = typeBool
		return nil
	case `"void"`:
		*t = typeVoid
		return nil
	}
	var value int
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("类型字段 %s 既不是类型 ID 也不是旧类型名", text)
	}
	*t = typeID(value)
	return nil
}

type function struct {
	Name   string  `json:"name"`
	Params []param `json:"params"`
	Result typeID  `json:"result"`
	Body   []stmt  `json:"body"`
}

type param struct {
	Name string `json:"name"`
	Type typeID `json:"type"`
}

type stmt struct {
	Op        string        `json:"op"`
	Name      string        `json:"name,omitempty"`
	Value     *expr         `json:"value"`
	Cond      *expr         `json:"cond"`
	Then      []stmt        `json:"then"`
	Else      []stmt        `json:"else"`
	Operator  string        `json:"operator"`
	Left      *expr         `json:"left"`
	Right     []stmt        `json:"right"`
	ThenValue *expr         `json:"thenValue"`
	ElseValue *expr         `json:"elseValue"`
	Type      typeID        `json:"type"`
	Fields    []objectField `json:"fields"`
	Items     []expr        `json:"items"`
	Index     *expr         `json:"index"`
	Mutable   bool          `json:"mutable"`
	CondPre   []stmt        `json:"condPre"`
	Body      []stmt        `json:"body"`
	ID        int           `json:"id"`
	Target    int           `json:"target"`
}

type objectField struct {
	Name  string `json:"name"`
	Value expr   `json:"value"`
}

type expr struct {
	Op       string          `json:"op"`
	Bits     string          `json:"bits"`
	Value    json.RawMessage `json:"value"`
	Name     string          `json:"name"`
	Function string          `json:"function"`
	Args     []expr          `json:"args"`
	TypeArgs []typeID        `json:"typeArgs"`
	Callee   *expr           `json:"callee"`
	Operator string          `json:"operator"`
	Left     *expr           `json:"left"`
	Right    *expr           `json:"right"`
	Operand  *expr           `json:"operand"`
	Type     typeID          `json:"type"`
}

// BoolValue 取出 bool 字面量；false 与缺字段靠 RawMessage 的长度区分。
func (e *expr) BoolValue() (bool, bool) {
	if e == nil || len(e.Value) == 0 {
		return false, false
	}
	var value bool
	if err := json.Unmarshal(e.Value, &value); err != nil {
		return false, false
	}
	return value, true
}

// StringValue 取出 string 字面量；空字符串同样是一个存在的值。
func (e *expr) StringValue() (string, bool) {
	if e == nil || len(e.Value) == 0 {
		return "", false
	}
	var value string
	if err := json.Unmarshal(e.Value, &value); err != nil {
		return "", false
	}
	return value, true
}
