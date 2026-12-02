# Tynel Runtime ABI v2 规范（`tynel-runtime-abi/2`）

- **契约标识**：`tynel-runtime-abi/2`
- **关联 IR**：`tynel-nir/6-frozen`（[NIR Schema 6 规范](nir-spec-v6.md)）
- **兼容性**：与 `tynel-runtime-abi/1` 并存；`gofork` 后端继续完整支持 ABI v1，新建非 Go 后端与未来独立运行时遵循 ABI v2

## 1. 设计目标

Runtime ABI v2 将 Tynel 的值表示、对象头、集合缓冲、闭包、异常帧与内存管理接口彻底从 Go 编译器内部结构体布局中解耦：

1. **后端中立**：所有布局均以固定宽度标量（`double`、`uint8_t`、`int32_t`、`uint16_t`、`uint64_t`）和标准指针表达，不出现任何 Go 专属类型名（如 `[]T`、`interface{}`、`func`、`map[K]V`）。
2. **GC / 分配器可插拔**：通过 `TynelObjectHeader`（`type_id` + `gc_flags`）与显式 `TynelAllocator` 边界抽象，使 Go GC、保守/精确标记清除 GC 或 Arena 分配器均可无缝对接。
3. **跨后端一致退出语义**：固化进程退出码 `0`（成功）、`1`（源码错误）、`2`（用法错误）、`3`（能力限制）、`4`（环境缺失）、`5`（内部故障）、`6`（运行时数据错误：越界/标签不匹配）、`7`（测试断言失败）、`8`（未捕获语言异常）。

## 2. 标准值布局

| 逻辑类型 | C99 ABI v2 物理表示 | 关键字段 | 指针可见性 |
| --- | --- | --- | --- |
| `number` | `double` | IEEE 754 binary64（保留 `-0`、`NaN`、`±Inf` 位模式） | 无指针 |
| `boolean` | `uint8_t` | `0`（`false`）或 `1`（`true`） | 无指针 |
| `string` | `TynelString` | `const uint16_t* data; int32_t length;` | `data` |
| `object` | `TynelObject*` | `TynelObjectHeader header;` + 按属性名排序的定长字段 | 对象内全部指针字段 |
| `array` | `TynelSlice` | `void* data; int32_t length; int32_t capacity;` | `data` 与元素指针 |
| `tuple` | `TynelTuple*` | `TynelObjectHeader header;` + 按位置排列的定长字段 | 元组内全部指针字段 |
| `union` | `TynelUnion` | `int32_t tag;` + 定长 `payload` 联合体 | 活跃成员对应的指针字段 |
| `function` | `TynelClosure` | `void* code; void* env;` | `env` |
| `error` | `TynelError*` | `TynelObjectHeader header; int32_t class_id; TynelString name, message, stack;` | `name.data`、`message.data`、`stack.data` |
| `promise` | `TynelPromise*` | `TynelObjectHeader header; int32_t state; void* value; TynelError* err;` | `value`、`err` |

## 3. 内存管理与 GC 边界

- **对象头（`TynelObjectHeader`）**：每个堆分配对象以 `{ uint32_t type_id; uint32_t gc_flags; }` 开头，允许运行时与 GC 精确识别类型描述符与标记位。
- **禁止隐藏指针**：任何存活对象地址不得编码进 `uintptr_t`、`double` 或整数位域。
- **分配接口（`TynelAllocator`）**：运行时通过 `alloc(size, type_id)` 与 `realloc_slice(ptr, elem_size, new_cap)` 申请内存，不假设底层必须是 Go 堆。

## 4. C99 头文件自动化导出

`compiler/abi.EmitCHeader()` 从 `abi.CurrentV2()` 确定性生成 `<tynel_abi_v2.h>`，直接供 `internal/backend/c99` 与未来 LLVM / Cranelift 后端共享，保证规范文档、Go 契约结构与原生头文件三方永不漂移。
