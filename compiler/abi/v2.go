package abi

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	// VersionV2 是与 Go 内部布局解耦的 Runtime ABI v2 版本号。
	VersionV2 = 2
	// TestAssertExit 是测试断言失败退出码。
	TestAssertExit = 7
	// UncaughtExceptionExit 是未捕获语言异常退出码。
	UncaughtExceptionExit = 8
)

// VersionV2String 返回写进构建记录与跨后端契约的 ABI v2 版本标识。
func VersionV2String() string { return fmt.Sprintf("%s/%d", Name, VersionV2) }

// AllocatorContract 描述与具体 GC/堆解耦的内存分配器抽象边界。
type AllocatorContract struct {
	ObjectHeader         string            `json:"objectHeader"`
	AllocOperations      []string          `json:"allocOperations"`
	PointerVisibility    string            `json:"pointerVisibility"`
	HiddenPointers       string            `json:"hiddenPointers"`
	PluggableGCs         []string          `json:"pluggableGcs"`
	ImplementationStatus map[string]string `json:"implementationStatus,omitempty"`
}

// SnapshotV2 是 Runtime ABI v2 的后端中立机器可读快照，零 Go 内部类型泄漏。
type SnapshotV2 struct {
	SchemaVersion int               `json:"schemaVersion"`
	Name          string            `json:"name"`
	Version       int               `json:"version"`
	NIRContract   string            `json:"nirContract"`
	Targets       []string          `json:"targets"`
	Layouts       []Layout          `json:"valueLayouts"`
	Allocator     AllocatorContract `json:"allocator"`
	Exits         []Exit            `json:"errorExits"`
	CrossModule   string            `json:"crossModule"`
}

// CurrentV2 返回后端中立的 Runtime ABI v2 规范快照。
func CurrentV2() SnapshotV2 {
	return SnapshotV2{
		SchemaVersion: 2,
		Name:          Name,
		Version:       VersionV2,
		NIRContract:   "tynel-nir/6-frozen",
		Targets:       []string{"darwin/arm64", "darwin/amd64", "linux/amd64", "linux/arm64", "windows/amd64"},
		Layouts: []Layout{
			{
				Kind:           "number",
				Representation: "double (IEEE 754 binary64)",
				Notes:          "保留 -0、NaN、+Inf、-Inf 位模式。",
			},
			{
				Kind:           "boolean",
				Representation: "uint8_t (0 | 1)",
				Notes:          "显式 8 位布尔值，不以浮点 0/1 替代。",
			},
			{
				Kind:           "string",
				Representation: "struct TynelString { const uint16_t* data; int32_t length; }",
				Fields: []Field{
					{Name: "data", Type: "const uint16_t*"},
					{Name: "length", Type: "int32_t"},
				},
				Pointers: []string{"data"},
				Notes:    "UTF-16 code unit 存储，跨后端一致的 length 语义。",
			},
			{
				Kind:           "object",
				Representation: "TynelObjectHeader + 按属性名排序的定长字段",
				Fields: []Field{
					{Name: "header", Type: "TynelObjectHeader"},
					{Name: "fields", Type: "sorted fixed fields"},
				},
				Pointers: []string{"全部引用类型字段"},
				Notes:    "按分配地址比较身份，与具体后端结构体对齐规则解耦。",
			},
			{
				Kind:           "array",
				Representation: "struct TynelSlice { void* data; int32_t length; int32_t capacity; }",
				Fields: []Field{
					{Name: "data", Type: "void*"},
					{Name: "length", Type: "int32_t"},
					{Name: "capacity", Type: "int32_t"},
				},
				Pointers: []string{"data"},
				Notes:    "显式长度与容量，越界读写触发退出码 6。",
			},
			{
				Kind:           "tuple",
				Representation: "TynelObjectHeader + 按位置排列的定长元素",
				Fields: []Field{
					{Name: "header", Type: "TynelObjectHeader"},
					{Name: "elements", Type: "positional fixed fields"},
				},
				Pointers: []string{"全部引用类型元素"},
			},
			{
				Kind:           "union",
				Representation: "struct TynelUnion { int32_t tag; payload union }",
				Fields: []Field{
					{Name: "tag", Type: "int32_t"},
					{Name: "payload", Type: "tagged member storage"},
				},
				Pointers: []string{"当前活跃成员中的指针字段"},
				Notes:    "null 与 undefined 仅占标签；拆箱标签不符触发退出码 6。",
			},
			{
				Kind:           "function",
				Representation: "struct TynelClosure { TynelFnPtr code; void* env; }",
				Fields: []Field{
					{Name: "code", Type: "void (*)(void)"},
					{Name: "env", Type: "void*"},
				},
				Pointers: []string{"env"},
				Notes:    "无捕获顶层函数 env 为 NULL；闭包环境由分配器托管。",
			},
			{
				Kind:           "error",
				Representation: "struct TynelError { TynelObjectHeader header; int32_t class_id; TynelString name; TynelString message; TynelString stack; }",
				Fields: []Field{
					{Name: "header", Type: "TynelObjectHeader"},
					{Name: "class_id", Type: "int32_t"},
					{Name: "name", Type: "TynelString"},
					{Name: "message", Type: "TynelString"},
					{Name: "stack", Type: "TynelString"},
				},
				Pointers: []string{"name.data", "message.data", "stack.data"},
				Notes:    "未捕获异常统一触发退出码 8。",
			},
			{
				Kind:           "promise",
				Representation: "struct TynelPromise { TynelObjectHeader header; int32_t state; void* value; TynelError* err; }",
				Fields: []Field{
					{Name: "header", Type: "TynelObjectHeader"},
					{Name: "state", Type: "int32_t"},
					{Name: "value", Type: "void*"},
					{Name: "err", Type: "TynelError*"},
				},
				Pointers: []string{"value", "err"},
				Notes:    "状态 0=pending, 1=fulfilled, 2=rejected。",
			},
		},
		Allocator: AllocatorContract{
			ObjectHeader:      "struct TynelObjectHeader { uint32_t type_id; uint32_t gc_flags; }",
			AllocOperations:   []string{"tynel_alloc(size, type_id)", "tynel_arena_alloc(arena, size)", "tynel_arena_destroy(arena)"},
			PointerVisibility: "全部堆对象与切片缓冲中的引用字段均须对活跃 GC 可见。",
			HiddenPointers:    "严禁将存活对象地址编码进 uintptr_t、double 或整数位域。",
			PluggableGCs:      []string{"gofork-gc", "c99-arena", "future-precise-gc"},
			ImplementationStatus: map[string]string{
				"gofork-gc":         "implemented",
				"c99-arena":         "implemented (process-scoped arena; short-lived programs)",
				"future-precise-gc": "planned",
			},
		},
		Exits: []Exit{
			{Code: 0, Meaning: "成功"},
			{Code: 1, Meaning: "源码错误"},
			{Code: 2, Meaning: "命令行用法错误"},
			{Code: 3, Meaning: "能力限制"},
			{Code: 4, Meaning: "环境缺失"},
			{Code: 5, Meaning: "内部故障"},
			{Code: DataErrorExit, Meaning: "运行时数据错误（索引越界、联合标签不符）"},
			{Code: TestAssertExit, Meaning: "测试断言失败"},
			{Code: UncaughtExceptionExit, Meaning: "未捕获语言异常"},
		},
		CrossModule: "全部模块合并至同一份 NIR Schema 6 与同一张类型表；所有后端共享一致的值布局、错误码与退出语义。",
	}
}

// EncodeV2 返回确定性的 ABI v2 缩进 JSON 快照。
func EncodeV2() ([]byte, error) {
	data, err := json.MarshalIndent(CurrentV2(), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// EmitCHeader 确定性导出与 Runtime ABI v2 一致的 C99 头文件，供非 Go 原生后端复用。
func EmitCHeader() string {
	var b strings.Builder
	b.WriteString("/* Generated by Tynel compiler/abi — tynel-runtime-abi/2 (NIR Schema 6) */\n")
	b.WriteString("#ifndef TYNEL_RUNTIME_ABI_V2_H\n")
	b.WriteString("#define TYNEL_RUNTIME_ABI_V2_H\n\n")
	b.WriteString("#include <stdint.h>\n")
	b.WriteString("#include <stddef.h>\n\n")
	b.WriteString("#define TYNEL_ABI_VERSION 2\n")
	b.WriteString("#define TYNEL_EXIT_DATA_ERROR 6\n")
	b.WriteString("#define TYNEL_EXIT_TEST_ASSERT 7\n")
	b.WriteString("#define TYNEL_EXIT_UNCAUGHT_EXCEPTION 8\n\n")
	b.WriteString("typedef struct TynelObjectHeader {\n")
	b.WriteString("  uint32_t type_id;\n")
	b.WriteString("  uint32_t gc_flags;\n")
	b.WriteString("} TynelObjectHeader;\n\n")
	b.WriteString("typedef struct TynelString {\n")
	b.WriteString("  const uint16_t* data;\n")
	b.WriteString("  int32_t length;\n")
	b.WriteString("} TynelString;\n\n")
	b.WriteString("typedef struct TynelSlice {\n")
	b.WriteString("  void* data;\n")
	b.WriteString("  int32_t length;\n")
	b.WriteString("  int32_t capacity;\n")
	b.WriteString("} TynelSlice;\n\n")
	b.WriteString("typedef void (*TynelFnPtr)(void);\n")
	b.WriteString("typedef struct TynelClosure {\n")
	b.WriteString("  TynelFnPtr code;\n")
	b.WriteString("  void* env;\n")
	b.WriteString("} TynelClosure;\n\n")
	b.WriteString("typedef struct TynelError {\n")
	b.WriteString("  TynelObjectHeader header;\n")
	b.WriteString("  int32_t class_id;\n")
	b.WriteString("  TynelString name;\n")
	b.WriteString("  TynelString message;\n")
	b.WriteString("  TynelString stack;\n")
	b.WriteString("} TynelError;\n\n")
	b.WriteString("typedef struct TynelPromise {\n")
	b.WriteString("  TynelObjectHeader header;\n")
	b.WriteString("  int32_t state;\n")
	b.WriteString("  void* value;\n")
	b.WriteString("  TynelError* err;\n")
	b.WriteString("} TynelPromise;\n\n")
	b.WriteString("typedef struct TynelAllocator {\n")
	b.WriteString("  void* ctx;\n")
	b.WriteString("  void* (*alloc_obj)(void* ctx, size_t size, uint32_t type_id);\n")
	b.WriteString("  void* (*alloc_raw)(void* ctx, size_t size);\n")
	b.WriteString("  void (*destroy)(void* ctx);\n")
	b.WriteString("} TynelAllocator;\n\n")
	b.WriteString("#endif /* TYNEL_RUNTIME_ABI_V2_H */\n")
	return b.String()
}
