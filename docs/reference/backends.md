# Tynel 原生后端实现规范

本文档描述各具体后端如何将 [NIR Schema 6](nir-spec-v6.md) 映射为原生可执行产物，并将后端实现细节与通用 NIR 语言语义边界分离。

## 1. Go Fork 后端（`gofork`，默认内置）

- **契约**：`tynel-runtime-abi/1` 与 `tynel-nir/6-frozen`
- **NIR 映射**：通过 `bridge/go` 与 `-toolexec` 桥接将 NIR 节点直接降为 Go 编译器前端 IR；复合值映射为 Go 强类型指针、切片、映射与结构体，禁止 `uintptr` / `unsafe.Pointer` 隐藏指针，保证 Go GC 在 `GOGC=1` 下 100% 可见。
- **特性支持**：完整支持 NIR v6 全部类型、控制流、闭包、异常（`try`/`throw`）、集合与 `Promise`/`async`。
- **目标平台**：`darwin/arm64`、`darwin/amd64`、`linux/amd64`、`linux/arm64`、`windows/amd64`（构建前由 `backend.ValidateTarget` 校验）。

## 2. C99 原生后端（`c99`，零 Go Runtime 内置）

- **契约**：`tynel-runtime-abi/2`（嵌入 `abi.EmitCHeader()`）与 `tynel-nir/6-frozen`
- **编译器方言与工具链**：严格生成 ISO C99 代码，使用 `-std=c99 -pedantic-errors -O2 -lm` 编译，不使用 `__typeof__` 等编译器扩展。非宿主目标仅在配置 `TYNEL_C99_CC_<GOOS>_<GOARCH>` 或 macOS `clang -arch` 可用时构建，否则构建前返回 `build.unsupported-target`。
- **符号与字面量布局**：标识符经严格单射 `mangle()` 编码（`_e` / `_z` / `_u<hex>q`）；UTF-16 字符串字面量提升为文件级 `static const uint16_t` 常量池。
- **内存模型**：使用进程级分块 Arena（`TynelArena` + `TynelAllocator`）承载对象、数组、元组、联合盒值与字符串拼接，退出时通过 `tynel_runtime_shutdown` / `atexit` 统一释放；明确声明 `gc: unsupported` 与 `arena-short-lived: supported`。
- **特性边界**：构建前通过 `backend.CheckModuleSupport` 校验 `FeatureMatrix`；支持基础标量、控制流、对象、数组、元组、联合、字符串、一等函数与闭包（`OpFunc`/`OpClosure`/`OpInvoke`/`OpAlloc`，统一 `TynelClosure` 与静态 thunk/环境结构体）以及异常控制流（`OpTry`/`OpThrow`/`OpNewError`/`OpErrorClassID`/`OpErrorAttach`/`OpErrorSetName`/`OpErrorUnwrap`，基于 `<setjmp.h>` 与 `TynelError`，未捕获异常触发退出码 `8`），明确在编译前拒绝 `async`/`Promise`、Native ABI 与集合类型。
