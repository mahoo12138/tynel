# 控制流、异常与并发

Tynel 要求所有表达式与语句保持确定的从左到右副作用求值顺序，并在编译期验证有值函数的完整返回路径。

## 分支与循环

- **条件与匹配**：`if / else if / else`、`switch / case / default` 与三元式 `cond ? a : b`。
- **循环结构**：支持 `while`、`do...while`、经典 `for`、`for...of`、`for await...of` 与 `for...in`。
- **解构循环变量**：自 Stage 25 起，`for...of` 与 `for await...of` 完整支持数组与对象解构（含嵌套、默认值、rest 与闭包捕获）：

```ts
function sumPairs(pairs: [string, number][]): number {
  let total = 0;
  for (const [label, value] of pairs) {
    if (label.length > 0) {
      total += value;
    }
  }
  return total;
}
```

- **循环标签**：`outer: for (...)` 配合 `break outer` 与 `continue outer`，跳转前自动补齐目标循环的更新表达式或下标递增。
- **模块顶层约束**：模块顶层用于声明与入口调用；控制流语句（如 `if`、`while`、`for`）应写在函数体内（且不要将用户函数命名为保留名 `main`）。

## 结构化异常与确定性清理

- 支持 `try / catch / finally / throw` 异常传播与栈展开。
- 支持 `using` 声明，在作用域正常退出或异常展开时按 LIFO 顺序确定性释放资源句柄。

## 异步与结构化并发

Tynel 依托 Go Runtime 调度底座，但以 TypeScript 原生语法与标准库契约向上暴露并发能力，绝不泄露 `go` / `chan` / `defer` 语法：

- **`async / await` 与 `Promise`**：支持异步函数、异步生成器（`AsyncGenerator`）与 `for await...of`。
- **`@tynel/async`**：提供 `Task`、`TaskGroup`（结构化等待与取消传播）。
- **`@tynel/sync`**：提供强类型 `Channel<T>`、`Select` 多路复用、`Mutex` 等 6 类同步原语及原子操作，遵循形式化的 happens-before 并发内存模型。
- **`@tynel/time`**：提供 `sleepMs`、`Timer` 与 `Ticker` 定时器原语。
