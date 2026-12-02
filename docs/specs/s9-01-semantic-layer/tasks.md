# S9.1 任务清单：Tynel 自有语义层 `compiler/sema` 核心引擎

- [ ] M1：实现 `compiler/sema/types.go`（类型规范化、交叉合并、`AssignableTo` 协归纳结构子类型判定、`NarrowType`/`ExcludeType`）
- [ ] M2：实现 `compiler/sema/check.go`（基于 `frontend.Facts` 的模块级语义校验器：声明、调用、赋值、属性访问、返回类型与控制流返回路径检查）
- [ ] M3：编写 `compiler/sema/sema_test.go`（覆盖结构子类型、递归类型、交叉冲突、联合缩窄、函数逆变/协变、调用/赋值/返回正负向诊断）
- [ ] M4：运行 `go test -v -count=1 ./compiler/sema` 与 `./compiler/...` 回归，编写验收报告并本地提交 S9.1
