package main

import (
	"fmt"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// GrammarFormSpec 定义单个多上下文 AST Kind 下的具体语法形式规格。
type GrammarFormSpec struct {
	ID              string
	Form            string
	Context         string
	Status          string // supported | planned | deferred | rejected | not-targeted
	Lowering        string // 可选覆盖（默认继承父节点 Lowering，若 Status 非 supported 则为 rejected）
	BlockingLayer   string // adapter | sema | capability | lowering | backend
	DiagCode        string
	NIRRequires     []string
	NIRAlternatives []string
	NIRTypes        []string
	NIRFeature      string
	Notes           string
}

// kindFormSpecs 显式拆分存在多上下文支持/拒绝边界的 AST Kind，
// 将原本藏在 prose Notes 里的条件支持与局部拒绝转化为可机读的独立 Grammar Form。
var kindFormSpecs = map[string][]GrammarFormSpec{
	"ComputedPropertyName": {
		{
			ID: "computed-prop.well-known-symbol", Form: "well-known-symbol-protocol", Context: "内置协议键 [Symbol.iterator/asyncIterator/dispose/asyncDispose]",
			Status: "supported", NIRRequires: []string{nir.OpCall},
			Notes: "类方法与接口协议键静态解析为固定协议槽位",
		},
		{
			ID: "computed-prop.dynamic-key", Form: "dynamic-computed-property", Context: "任意动态计算属性名 [expr]",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "动态属性名破坏静态对象形状契约，在适配层/能力层显式拒绝",
		},
	},
	"Parameter": {
		{
			ID: "param.required", Form: "required-parameter", Context: "普通必填参数",
			Status: "supported", NIRRequires: []string{nir.OpParam},
		},
		{
			ID: "param.optional-default-rest", Form: "optional-default-rest-parameter", Context: "非泛型函数的尾部可选、默认与 ...rest 剩余参数",
			Status: "supported", NIRRequires: []string{nir.OpParam},
		},
		{
			ID: "param.destructured", Form: "destructured-parameter", Context: "对象/数组解构参数",
			Status: "supported", NIRRequires: []string{nir.OpParam, nir.OpLet},
		},
		{
			ID: "param.ctor-property", Form: "constructor-parameter-property", Context: "类构造器参数属性（public/private/protected/readonly）",
			Status: "supported", NIRRequires: []string{nir.OpParam, nir.OpSetField}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "param.generic-optional-default-rest", Form: "generic-optional-default-rest-parameter", Context: "泛型函数/方法中的可选、默认与剩余参数",
			Status: "supported", NIRRequires: []string{nir.OpParam, nir.OpArray, nir.OpWrap},
			Notes: "Stage 28 Wave 3 落地：泛型函数与类方法支持可选、默认与 ...rest 剩余参数及显式类型实参单态化",
		},
	},
	"MethodDeclaration": {
		{
			ID: "method-decl.class-instance", Form: "class-instance-method", Context: "类实例方法（含重载、abstract、override）",
			Status: "supported", NIRRequires: []string{nir.OpCall, nir.OpFunc}, NIRTypes: []string{nir.TypeKindObject, nir.TypeKindFunction},
		},
		{
			ID: "method-decl.class-static", Form: "class-static-method", Context: "类静态方法",
			Status: "supported", NIRRequires: []string{nir.OpCall, nir.OpFunc}, NIRTypes: []string{nir.TypeKindObject, nir.TypeKindFunction},
		},
		{
			ID: "method-decl.class-private", Form: "class-private-method", Context: "类 #private 私有方法",
			Status: "supported", NIRRequires: []string{nir.OpCall, nir.OpFunc}, NIRTypes: []string{nir.TypeKindObject, nir.TypeKindFunction},
		},
		{
			ID: "method-decl.class-generic", Form: "class-generic-method", Context: "类泛型方法（单态化）",
			Status: "supported", NIRRequires: []string{nir.OpCall, nir.OpFunc}, NIRTypes: []string{nir.TypeKindObject, nir.TypeKindFunction},
		},
		{
			ID: "method-decl.class-async", Form: "class-async-method", Context: "类 async 异步方法",
			Status: "supported", NIRRequires: []string{nir.OpCall, nir.OpAwait}, NIRTypes: []string{nir.TypeKindObject, nir.TypeKindPromise}, NIRFeature: "async",
			Notes: "GoFork 完整支持；C99 后端不支持 async/Promise，构建前显式拒绝",
		},
		{
			ID: "method-decl.class-generator", Form: "class-generator-method", Context: "类同步生成器方法 *m()",
			Status: "supported", NIRRequires: []string{nir.OpCall, nir.OpObject, nir.OpWhile}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "method-decl.object-literal", Form: "object-literal-method", Context: "对象字面量方法 { m() {} }",
			Status: "supported", NIRRequires: []string{nir.OpObject, nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
			Notes: "Stage 28 S28.2 支持对象字面量同步/异步方法及 this 绑定",
		},
	},
	"GetAccessor": {
		{
			ID: "get-accessor.class-instance", Form: "class-instance-getter", Context: "类实例 getter（get x()）",
			Status: "supported", NIRRequires: []string{nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "get-accessor.class-static", Form: "class-static-getter", Context: "类静态 getter（static get x()）",
			Status: "supported", NIRRequires: []string{nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "get-accessor.class-private", Form: "class-private-getter", Context: "类私有 getter（get #x()）",
			Status: "supported", NIRRequires: []string{nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "get-accessor.object-literal", Form: "object-literal-getter", Context: "对象字面量 getter（{ get x() {} }）",
			Status: "supported", NIRRequires: []string{nir.OpObject, nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
			Notes: "Stage 28 S28.2 支持对象字面量 getter 访问器与 this 绑定",
		},
	},
	"SetAccessor": {
		{
			ID: "set-accessor.class-instance", Form: "class-instance-setter", Context: "类实例 setter（set x(v)）",
			Status: "supported", NIRRequires: []string{nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "set-accessor.class-static", Form: "class-static-setter", Context: "类静态 setter（static set x(v)）",
			Status: "supported", NIRRequires: []string{nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "set-accessor.class-private", Form: "class-private-setter", Context: "类私有 setter（set #x(v)）",
			Status: "supported", NIRRequires: []string{nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "set-accessor.object-literal", Form: "object-literal-setter", Context: "对象字面量 setter（{ set x(v) {} }）",
			Status: "supported", NIRRequires: []string{nir.OpObject, nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
			Notes: "Stage 28 S28.2 支持对象字面量 setter 访问器与 this 绑定",
		},
	},
	"TypePredicate": {
		{
			ID: "type-predicate.param-is", Form: "param-type-guard", Context: "参数类型守卫（x is T）",
			Status: "supported", Lowering: "erased",
		},
		{
			ID: "type-predicate.asserts-param", Form: "asserts-param", Context: "参数断言函数（asserts x / asserts x is T）",
			Status: "supported", Lowering: "erased",
		},
		{
			ID: "type-predicate.asserts-this", Form: "asserts-this", Context: "接收者类型谓词（asserts this / this is T）",
			Status: "supported", Lowering: "erased",
			Notes: "Stage 28 Wave 3 落地：支持 this is T、asserts this 与 asserts this is T 接收者流敏感缩窄",
		},
	},
	"TypeOperator": {
		{
			ID: "type-operator.keyof-readonly", Form: "keyof-and-readonly", Context: "keyof T 与 readonly T[]/元组修饰",
			Status: "supported", Lowering: "erased",
		},
		{
			ID: "type-operator.unique-symbol", Form: "unique-symbol", Context: "unique symbol 类型操作符",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.bad-type",
			Notes: "通用 unique symbol 随 SymbolKeyword 延期",
		},
	},
	"ArrayLiteralExpression": {
		{
			ID: "array-lit.homogeneous-and-tuple", Form: "homogeneous-array-and-tuple", Context: "同质数组、定长元组与展开 [...xs]",
			Status: "supported", NIRAlternatives: []string{nir.OpArray, nir.OpTuple}, NIRTypes: []string{nir.TypeKindArray, nir.TypeKindTuple},
		},
		{
			ID: "array-lit.sparse-elision", Form: "sparse-array-elision", Context: "稀疏数组空槽（[1, , 2]）",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "稀疏数组空槽破坏连续定型数组语义，显式拒绝",
		},
	},
	"ObjectLiteralExpression": {
		{
			ID: "object-lit.static-shorthand-spread", Form: "static-shorthand-spread-object", Context: "静态属性 { a: 1 }、简写属性 { a } 与展开 { ...base }",
			Status: "supported", NIRRequires: []string{nir.OpObject}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "object-lit.method-or-accessor", Form: "object-literal-method-or-accessor", Context: "对象字面量内联方法或访问器（{ m() {}, get x() {}, set x(v) {} }）",
			Status: "supported", NIRAlternatives: []string{nir.OpAlloc, nir.OpSetField, nir.OpClosure, nir.OpInvoke},
			Notes: "Stage 28 S28.2 支持对象字面量内联同步/异步方法与 get/set 访问器（含 this 绑定与闭包捕获）",
		},
	},
	"ElementAccessExpression": {
		{
			ID: "elem-access.array-tuple-optional", Form: "array-tuple-and-optional-index", Context: "数组索引、元组常量索引与可选索引 ?.[]",
			Status: "supported", NIRAlternatives: []string{nir.OpIndex, nir.OpSetIndex, nir.OpSelect},
		},
		{
			ID: "elem-access.string-index", Form: "string-index-access", Context: "字符串下标访问（str[i] 与 str?.[i]）",
			Status: "supported", NIRAlternatives: []string{nir.OpNative, nir.OpSelect},
			Notes: "Stage 28 S28.1 复用 tynel.text.char_at 降级字符串下标与可选下标访问",
		},
	},
	"FunctionExpression": {
		{
			ID: "func-expr.standard-and-async", Form: "standard-and-async-function-expr", Context: "普通与 async 函数表达式（含闭包捕获）",
			Status: "supported", NIRAlternatives: []string{nir.OpFunc, nir.OpClosure}, NIRTypes: []string{nir.TypeKindFunction}, NIRFeature: "closures",
		},
		{
			ID: "func-expr.generator", Form: "generator-function-expr", Context: "生成器函数表达式（function*() {} / async function*() {}）",
			Status: "supported", NIRAlternatives: []string{nir.OpFunc, nir.OpClosure}, NIRTypes: []string{nir.TypeKindFunction}, NIRFeature: "closures",
			Notes: "Stage 29 S29.2 支持同步与异步生成器函数表达式（含闭包捕获、yield/yield*、.next() 与 for...of / for await...of）",
		},
	},
	"PrefixUnaryExpression": {
		{
			ID: "prefix-unary.value-ops", Form: "logical-numeric-bitwise-unary", Context: "值位置一元运算符（!、-、+、~）",
			Status: "supported", NIRAlternatives: []string{nir.OpUnary, nir.OpNot},
		},
		{
			ID: "prefix-unary.stmt-inc-dec", Form: "statement-or-for-update-inc-dec", Context: "独立语句与 for 更新位置的 ++x / --x",
			Status: "supported", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex},
		},
		{
			ID: "prefix-unary.value-inc-dec", Form: "value-position-inc-dec", Context: "表达式值位置的 ++x / --x",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.inc-dec",
			Notes: "禁止在表达式求值中混入自增自减副作用",
		},
	},
	"PostfixUnaryExpression": {
		{
			ID: "postfix-unary.stmt-inc-dec", Form: "statement-or-for-update-inc-dec", Context: "独立语句与 for 更新位置的 x++ / x--",
			Status: "supported", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex},
		},
		{
			ID: "postfix-unary.value-inc-dec", Form: "value-position-inc-dec", Context: "表达式值位置的 x++ / x--",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.inc-dec",
			Notes: "禁止在表达式求值中混入自增自减副作用",
		},
	},
	"SpreadElement": {
		{
			ID: "spread.array-tuple-and-call", Form: "array-tuple-and-regular-call-spread", Context: "数组/元组字面量、普通函数与泛型函数调用点展开",
			Status: "supported", NIRAlternatives: []string{nir.OpArray, nir.OpTuple, nir.OpCall},
			Notes: "Stage 28 Wave 3 扩展支持泛型函数与泛型类方法调用点 ...args 展开与类型推断",
		},
		{
			ID: "spread.generic-or-stdlib-call", Form: "generic-or-stdlib-call-spread", Context: "泛型函数与标准库原生调用点定长元组展开",
			Status: "supported", NIRAlternatives: []string{nir.OpCall, nir.OpNative},
			Notes: "Stage 28.3 落地泛型调用点展开；Stage 30.2 补齐 @tynel/* 普通与泛型标准库原生调用点定长元组展开（GoFork + C99 全支持）",
		},
	},
	"OmittedExpression": {
		{
			ID: "omitted.array-destructuring-hole", Form: "array-destructuring-hole", Context: "数组解构空槽（const [, b] = arr）",
			Status: "supported",
		},
		{
			ID: "omitted.sparse-array-hole", Form: "sparse-array-literal-hole", Context: "数组字面量稀疏空槽（[1, , 2]）",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "稀疏数组字面量空槽显式拒绝",
		},
	},
	"VariableStatement": {
		{
			ID: "var-stmt.module-const", Form: "module-const", Context: "模块顶层 const 声明",
			Status: "supported", NIRRequires: []string{nir.OpSetGlobal},
		},
		{
			ID: "var-stmt.block-const-let-using", Form: "block-const-let-using", Context: "块级 const / let / using / await using 声明",
			Status: "supported", NIRRequires: []string{nir.OpLet},
		},
		{
			ID: "var-stmt.module-let", Form: "module-let", Context: "模块顶层可变 let 声明",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.module-let",
			Notes: "禁止模块级可变全局变量，统一报 cap.module-let",
		},
		{
			ID: "var-stmt.var-decl", Form: "var-declaration", Context: "旧式函数作用域 var 声明",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "永久拒绝 var，仅支持块级 const / let",
		},
		{
			ID: "var-stmt.multi-declarator", Form: "multi-declarator-statement", Context: "单语句多变量声明（const a = 1, b = 2）",
			Status: "supported", NIRAlternatives: []string{nir.OpLet, nir.OpSetGlobal},
			Notes: "Stage 28 S28.1 放行普通变量语句的多声明项",
		},
	},
	"IfStatement": {
		{
			ID: "if-stmt.function-block", Form: "function-or-block-if", Context: "函数/块内 if / else 语句",
			Status: "supported", NIRRequires: []string{nir.OpIf},
		},
		{
			ID: "if-stmt.module-top-level", Form: "module-top-level-if", Context: "模块顶层 if 语句",
			Status: "supported", NIRRequires: []string{nir.OpIf},
			Notes: "Stage 29 S29.1 支持模块顶层 if/else 语句与块级局部变量及 TDZ 检查",
		},
	},
	"ForStatement": {
		{
			ID: "for-stmt.bounded-loop", Form: "bounded-for-loop", Context: "函数内带条件的标准 for (init; cond; update)",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpLet, nir.OpSet},
		},
		{
			ID: "for-stmt.omitted-cond", Form: "for-omitted-condition", Context: "省略任意子句的 for 循环（含 for (;;)）",
			Status: "supported", NIRRequires: []string{nir.OpWhile},
			Notes: "Stage 28 S28.1 支持省略 init/cond/update 任意组合，无条件时降级为恒真 OpWhile",
		},
		{
			ID: "for-stmt.module-top-level", Form: "module-top-level-for", Context: "模块顶层 for 循环",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpLet, nir.OpSet},
			Notes: "Stage 29 S29.1 支持模块顶层 for 循环（含循环局部 let 与标签）",
		},
	},
	"ForInStatement": {
		{
			ID: "for-in.static-object-class", Form: "static-object-or-class-for-in", Context: "函数内静态对象/接口/交叉对象/类实例 for...in",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpArray, nir.OpIndex, nir.OpString},
		},
		{
			ID: "for-in.array", Form: "array-for-in", Context: "数组上的 for...in",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "数组遍历请使用 for...of 或下标循环",
		},
		{
			ID: "for-in.module-top-level", Form: "module-top-level-for-in", Context: "模块顶层 for...in",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpArray, nir.OpIndex, nir.OpString},
			Notes: "Stage 29 S29.1 支持模块顶层静态对象/类实例 for...in",
		},
	},
	"ForOfStatement": {
		{
			ID: "for-of.sync-iterable", Form: "sync-iterable-for-of", Context: "函数内数组、Generator 与 [Symbol.iterator]() 类",
			Status: "supported", NIRRequires: []string{nir.OpWhile}, NIRAlternatives: []string{nir.OpIndex, nir.OpCall},
		},
		{
			ID: "for-of.async-iterable", Form: "for-await-of", Context: "async 函数内 for await...of（AsyncGenerator/[Symbol.asyncIterator]()/Promise[]）",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpAwait}, NIRTypes: []string{nir.TypeKindPromise}, NIRFeature: "async",
			Notes: "GoFork 完整支持；C99 不支持 async/Promise，构建前显式拒绝",
		},
		{
			ID: "for-of.destructured-target", Form: "destructured-loop-variable-for-of", Context: "解构循环变量 for (const [k, v] of ...) / for (const { a, b } of ...) 及 for await...of 解构",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpLet}, NIRAlternatives: []string{nir.OpIndex, nir.OpField, nir.OpCall},
			Notes: "Stage 25.3 落地：零 NIR/ABI 改动支持数组、Generator、AsyncGenerator 与自定义迭代协议的解构循环变量（含 let 闭包捕获、嵌套、默认值与 rest）",
		},
		{
			ID: "for-of.module-top-level", Form: "module-top-level-for-of", Context: "模块顶层 for...of",
			Status: "supported", NIRRequires: []string{nir.OpWhile}, NIRAlternatives: []string{nir.OpIndex, nir.OpCall},
			Notes: "Stage 29 S29.1 支持模块顶层 for...of 循环",
		},
	},
	"SwitchStatement": {
		{
			ID: "switch-stmt.exhaustive-and-empty-group", Form: "exhaustive-and-empty-case-group", Context: "判别联合/枚举穷尽检查与空 case 合并",
			Status: "supported", NIRRequires: []string{nir.OpIf, nir.OpCompare, nir.OpWhile, nir.OpBreak},
		},
		{
			ID: "switch-stmt.non-empty-fallthrough", Form: "non-empty-case-fallthrough", Context: "非空 case 隐式穿透",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.switch-fallthrough",
			Notes: "禁止非空 case 隐式穿透，统一报 cap.switch-fallthrough",
		},
	},
	"LabeledStatement": {
		{
			ID: "labeled-stmt.loop-or-switch", Form: "loop-and-switch-label", Context: "循环与 switch 语句标签",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpBreak, nir.OpContinue},
		},
		{
			ID: "labeled-stmt.block-or-if", Form: "block-or-if-label", Context: "普通语句块或 if 标签",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpBreak},
			Notes: "Stage 29 S29.1 支持语句块与 if 标签（1-shot OpWhile 零 NIR 改动降低，continue 非循环标签仍拒绝）",
		},
	},
	"FunctionDeclaration": {
		{
			ID: "func-decl.top-level", Form: "top-level-function-decl", Context: "模块顶层具名函数（含泛型、重载、async、function*）",
			Status: "supported", NIRRequires: []string{nir.OpCall, nir.OpReturn},
		},
		{
			ID: "func-decl.nested", Form: "nested-function-decl", Context: "块内嵌套 function 声明（含词法提升、自递归/互递归与闭包捕获）",
			Status: "supported", NIRAlternatives: []string{nir.OpFunc, nir.OpClosure}, NIRTypes: []string{nir.TypeKindFunction}, NIRFeature: "closures",
			Notes: "Stage 28 S28.2 复用闭包提升与堆单元回填支持块内嵌套函数声明",
		},
	},
	"ClassDeclaration": {
		{
			ID: "class-decl.top-level", Form: "top-level-class-decl", Context: "模块顶层类声明（含泛型、继承、抽象类、访问器、#private、static 块）",
			Status: "supported", NIRRequires: []string{nir.OpAlloc, nir.OpObject, nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "class-decl.local-block", Form: "local-block-class-decl", Context: "函数/块内局部 class 声明",
			Status: "supported", NIRAlternatives: []string{nir.OpClass, nir.OpConstruct, nir.OpAlloc}, NIRTypes: []string{nir.TypeKindObject, nir.TypeKindConstructor},
			Notes: "Stage 28 S28.2 复用 Stage 23 一等类值基础设施支持块内局部 class 声明",
		},
	},
	"EnumDeclaration": {
		{
			ID: "enum-decl.top-level-deterministic", Form: "top-level-deterministic-enum", Context: "顶层确定性数字/字符串 enum",
			Status: "supported", NIRAlternatives: []string{nir.OpNumber, nir.OpString},
		},
		{
			ID: "enum-decl.const-or-computed", Form: "const-enum-or-computed-member", Context: "const enum、编译期常量折叠或运行时计算成员",
			Status: "supported", NIRAlternatives: []string{nir.OpNumber, nir.OpString, nir.OpGlobal, nir.OpLet},
		},
		{
			ID: "enum-decl.local-block", Form: "local-block-enum", Context: "函数/块内局部 enum 与 const enum 声明",
			Status: "supported", NIRAlternatives: []string{nir.OpNumber, nir.OpString, nir.OpLet},
		},
	},
	"ExportAssignment": {
		{
			ID: "export-assign.esm-default", Form: "esm-export-default", Context: "ESM 默认导出（export default expr）",
			Status: "supported",
		},
		{
			ID: "export-assign.cjs-equals", Form: "cjs-export-equals", Context: "CommonJS 导出赋值（export = expr）",
			Status: "not-targeted", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "CommonJS 导出语法永久不纳入目标",
		},
	},
	"UnknownKeyword": {
		{
			ID: "unknown.type-space-and-satisfies", Form: "type-space-and-satisfies-unknown", Context: "类型空间约束与 satisfies unknown",
			Status: "supported", Lowering: "erased",
		},
		{
			ID: "unknown.runtime-slot", Form: "unbounded-runtime-unknown-slot", Context: "无界运行时值槽位（let x: unknown）",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.unknown-runtime",
			Notes: "无界运行时 unknown 需静态具体类型或判别联合承载",
		},
	},
	"ThisKeyword": {
		{
			ID: "this.class-member", Form: "class-member-this", Context: "类构造器、字段初始化与方法内 this",
			Status: "supported", NIRRequires: []string{nir.OpParam},
		},
		{
			ID: "this.outside-class", Form: "standalone-function-this", Context: "类外普通函数中的动态 this",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "动态调用点绑定的函数 this 不纳入静态编译模型",
		},
	},
	"TupleType": {
		{
			ID: "tuple-type.fixed-and-variadic", Form: "fixed-and-variadic-tuple-type", Context: "非空定长元组与可变参数元组 [A, ...B]",
			Status: "supported", Lowering: "erased", NIRTypes: []string{nir.TypeKindTuple},
		},
		{
			ID: "tuple-type.empty", Form: "empty-tuple-type", Context: "空元组类型 []",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.bad-type",
			Notes: "空元组无可执行布局，按 cap.bad-type 拒绝",
		},
	},
	"LiteralType": {
		{
			ID: "literal-type.primitive-and-null", Form: "primitive-and-null-literal-type", Context: "字符串、数字、布尔与 null 字面量类型",
			Status: "supported", Lowering: "erased",
		},
		{
			ID: "literal-type.bigint", Form: "bigint-literal-type", Context: "BigInt 字面量类型（如 123n）",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.bad-type",
			Notes: "BigInt 标量与字面量类型暂未实现，按 cap.bad-type 拒绝",
		},
	},
	"YieldExpression": {
		{
			ID: "yield-expr.value-and-delegate", Form: "yield-and-yield-star", Context: "同步/异步生成器内的 yield 与 yield* 委托",
			Status: "supported", NIRRequires: []string{nir.OpObject, nir.OpSetField, nir.OpWhile},
		},
		{
			ID: "yield-expr.next-arg", Form: "generator-next-bidirectional-arg", Context: "Generator.next(arg) 双向传参恢复 yield 值",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.arg-count",
			Notes: "双向传参 Generator.next(arg) 按 cap.arg-count 拒绝",
		},
	},
	"SatisfiesExpression": {
		{
			ID: "satisfies-expr.typed-and-unknown", Form: "satisfies-concrete-or-unknown", Context: "expr satisfies T（具体类型或 unknown 约束）",
			Status: "supported", Lowering: "erased",
		},
		{
			ID: "satisfies-expr.any", Form: "satisfies-any", Context: "expr satisfies any",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.any",
			Notes: "satisfies any 触碰零 any 红线，按 cap.any 拒绝",
		},
	},
	"DoStatement": {
		{
			ID: "do-stmt.function-block", Form: "function-or-block-do-while", Context: "函数/块内 do...while 循环",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpIf, nir.OpBreak},
		},
		{
			ID: "do-stmt.module-top-level", Form: "module-top-level-do-while", Context: "模块顶层 do...while 语句",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpIf, nir.OpBreak},
			Notes: "Stage 29 S29.1 支持模块顶层 do...while 语句",
		},
	},
	"WhileStatement": {
		{
			ID: "while-stmt.function-block", Form: "function-or-block-while", Context: "函数/块内 while 循环",
			Status: "supported", NIRRequires: []string{nir.OpWhile},
		},
		{
			ID: "while-stmt.module-top-level", Form: "module-top-level-while", Context: "模块顶层 while 语句",
			Status: "supported", NIRRequires: []string{nir.OpWhile},
			Notes: "Stage 29 S29.1 支持模块顶层 while 语句",
		},
	},
	"ThrowStatement": {
		{
			ID: "throw-stmt.error-instance", Form: "throw-error-or-subclass", Context: "抛出内置 Error 及用户子类实例",
			Status: "supported", NIRRequires: []string{nir.OpThrow}, NIRTypes: []string{nir.TypeKindError}, NIRFeature: "exceptions",
		},
		{
			ID: "throw-stmt.non-error", Form: "throw-non-error-value", Context: "抛出非 Error 任意值（string/number/普通对象）",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.throw-non-error",
			Notes: "仅允许抛出 Error 及子类实例，非 Error 值报 cap.throw-non-error",
		},
	},
	"VariableDeclaration": {
		{
			ID: "var-decl.initialized", Form: "initialized-variable-decl", Context: "带初始化表达式的单变量与解构声明",
			Status: "supported", NIRAlternatives: []string{nir.OpLet, nir.OpSetGlobal},
		},
		{
			ID: "var-decl.uninitialized-local", Form: "uninitialized-local-var-decl", Context: "未初始化局部变量声明（let x: T;）",
			Status: "supported", NIRRequires: []string{nir.OpLet},
			Notes: "Stage 28 S28.1 通过双检查器必然赋值分析 + 零值初始化支持未初始化 let",
		},
	},
	"VariableDeclarationList": {
		{
			ID: "var-decl-list.single-and-using", Form: "single-or-multi-using-decl-list", Context: "单声明项 const/let 与多声明项 using/await using",
			Status: "supported",
		},
		{
			ID: "var-decl-list.multi-non-using", Form: "multi-non-using-decl-list", Context: "普通语句或 for 初始化中的多声明项（let a = 1, b = 2）",
			Status: "supported", NIRRequires: []string{nir.OpLet},
			Notes: "Stage 28 S28.1 支持普通变量语句与 for 初始化中的多声明项",
		},
	},
	"ModuleDeclaration": {
		{
			ID: "module-decl.namespace-and-ambient-types", Form: "namespace-and-ambient-type-module", Context: "namespace 与纯类型 declare module/global/namespace",
			Status: "supported",
		},
		{
			ID: "module-decl.ambient-value", Form: "non-dts-ambient-value-module", Context: "非 .d.ts 文件中的 declare namespace/module 环境值声明",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.unsupported-declaration",
			Notes: "非 .d.ts 环境值声明无运行时实现，按 cap.unsupported-declaration 拒绝",
		},
	},
	"ImportDeclaration": {
		{
			ID: "import-decl.esm-and-type", Form: "esm-value-and-type-import", Context: "相对 .ts/.d.ts、@tynel/* 与本地包的命名/默认/命名空间/类型/副作用导入",
			Status: "supported",
		},
		{
			ID: "import-decl.ambient-dts-value", Form: "ambient-dts-runtime-value-import", Context: "从 .d.ts 声明文件导入运行时值",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.ambient-value-import",
			Notes: ".d.ts 仅提供编译期类型，运行时值导入按 cap.ambient-value-import 拒绝",
		},
	},
	"NamespaceImport": {
		{
			ID: "namespace-import.static-member", Form: "namespace-static-member-access", Context: "import * as ns 的静态成员访问（ns.member）",
			Status: "supported",
		},
		{
			ID: "namespace-import.first-class-value", Form: "namespace-first-class-runtime-value", Context: "命名空间标识符作为一等运行时对象传递",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "命名空间为编译期模块绑定，禁止作为运行时对象传递",
		},
	},
	"EnumMember": {
		{
			ID: "enum-member.deterministic", Form: "deterministic-enum-member", Context: "确定性数字/字符串字面量枚举成员",
			Status: "supported", NIRAlternatives: []string{nir.OpNumber, nir.OpString},
		},
		{
			ID: "enum-member.computed", Form: "computed-enum-member", Context: "编译期常量折叠或运行时计算表达式初始化的枚举成员",
			Status: "supported", NIRAlternatives: []string{nir.OpNumber, nir.OpString, nir.OpGlobal, nir.OpLet},
		},
	},
	"ObjectKeyword": {
		{
			ID: "object-kw.type-space", Form: "type-space-object-constraint", Context: "类型空间非原始类型约束 object",
			Status: "supported", Lowering: "erased",
		},
		{
			ID: "object-kw.runtime-slot", Form: "unbounded-runtime-object-slot", Context: "无静态形状的运行时 object 值槽位",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.bad-type",
			Notes: "运行时对象值槽位需静态具体对象形状，按 cap.bad-type 拒绝",
		},
	},
	"PlusPlusToken": {
		{
			ID: "plus-plus.stmt-inc", Form: "statement-or-for-update-plus-plus", Context: "独立语句与 for 更新位置的 ++",
			Status: "supported", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex},
		},
		{
			ID: "plus-plus.value-inc", Form: "value-position-plus-plus", Context: "表达式值位置的 ++",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.inc-dec",
			Notes: "表达式值位置的自增按 cap.inc-dec 拒绝",
		},
	},
	"MinusMinusToken": {
		{
			ID: "minus-minus.stmt-dec", Form: "statement-or-for-update-minus-minus", Context: "独立语句与 for 更新位置的 --",
			Status: "supported", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex},
		},
		{
			ID: "minus-minus.value-dec", Form: "value-position-minus-minus", Context: "表达式值位置的 --",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.inc-dec",
			Notes: "表达式值位置的自减按 cap.inc-dec 拒绝",
		},
	},
	"MetaProperty": {
		{
			ID: "meta-prop.new-target", Form: "new-target-in-constructor", Context: "类构造器内的 new.target 元属性",
			Status: "supported", NIRRequires: []string{nir.OpClass}, NIRTypes: []string{nir.TypeKindConstructor},
			Notes: "Stage 23 落地：类构造器内 new.target 返回实际构造器运行时值（支持派生类继承链透传）",
		},
		{
			ID: "meta-prop.import-meta-or-outside-ctor", Form: "import-meta-or-outside-constructor", Context: "构造器外函数内的 new.target 与 import.meta.url/filename/dirname",
			Status: "supported", NIRAlternatives: []string{nir.OpUndefined, nir.OpString},
			Notes: "Stage 30.1 落地：构造器外函数/方法内 new.target 折叠为 undefined；import.meta.url/filename/dirname 静态折叠为模块路径常量",
		},
	},
	"RegularExpressionLiteral": {
		{
			ID: "regex-literal.re2-flags", Form: "re2-regex-literal-with-ims-flags", Context: "线性时间 RE2 正则字面量（/pattern/ 及无状态 i/m/s 标志，支持 .test()、.source 与 RegExp 类型传递）",
			Status: "supported", NIRRequires: []string{nir.OpNative, nir.OpField},
			Notes: "Stage 25.2 落地：零 NIR/ABI 改动桥接 @tynel/regex（GoFork 与 C99 双后端全支持）",
		},
		{
			ID: "regex-literal.unsupported-flags", Form: "stateful-or-non-re2-regex-flags", Context: "有状态或非 RE2 标志（g/y/u/v/d 及重复标志）",
			Status: "rejected", BlockingLayer: "capability", DiagCode: "cap.unsupported-regex-flag",
			Notes: "线性时间无状态 RE2 模型显式拒绝有状态或非 RE2 标志（非法正则语法报 cap.invalid-regex）",
		},
	},
}

// buildNodeForms 针对多上下文 AST Kind 计算每个具体 Grammar Form 的双后端状态，
// 并返回聚合后的节点级状态（当同时包含 supported 与非 supported 形式时聚合为 partial）。
func buildNodeForms(kindName string, baseSpec NodeSpec, gfMatrix, c99Matrix *backend.FeatureMatrix) ([]GrammarForm, string, error) {
	specs, ok := kindFormSpecs[kindName]
	if !ok || len(specs) == 0 {
		return nil, baseSpec.Status, nil
	}

	forms := make([]GrammarForm, 0, len(specs))
	hasSupported := false
	hasNonSupported := false
	for _, fs := range specs {
		lowering := fs.Lowering
		if lowering == "" {
			if fs.Status == "supported" {
				lowering = baseSpec.Lowering
			} else {
				lowering = "rejected"
			}
		}
		tmpSpec := NodeSpec{
			Status:          fs.Status,
			Lowering:        lowering,
			NIRRequires:     fs.NIRRequires,
			NIRAlternatives: fs.NIRAlternatives,
			NIRTypes:        fs.NIRTypes,
			NIRFeature:      fs.NIRFeature,
		}
		gf, err := computeBackendStatus("gofork", gfMatrix, tmpSpec)
		if err != nil {
			return nil, "", fmt.Errorf("form %s: %w", fs.ID, err)
		}
		c99, err := computeBackendStatus("c99", c99Matrix, tmpSpec)
		if err != nil {
			return nil, "", fmt.Errorf("form %s: %w", fs.ID, err)
		}
		forms = append(forms, GrammarForm{
			ID:              fs.ID,
			Form:            fs.Form,
			Context:         fs.Context,
			Status:          fs.Status,
			BlockingLayer:   fs.BlockingLayer,
			DiagCode:        fs.DiagCode,
			NIRRequires:     fs.NIRRequires,
			NIRAlternatives: fs.NIRAlternatives,
			NIRTypes:        fs.NIRTypes,
			NIRFeature:      fs.NIRFeature,
			GoFork:          gf,
			C99:             c99,
			Notes:           fs.Notes,
		})
		if fs.Status == "supported" {
			hasSupported = true
		} else {
			hasNonSupported = true
		}
	}

	aggStatus := baseSpec.Status
	if hasSupported && hasNonSupported {
		aggStatus = "partial"
	}
	return forms, aggStatus, nil
}

// closureNoteExemptions 标注少量 Notes 中包含“拒绝”字样但属于类型检查语义错误或后端差异
// （而非语法形态级未拆分限制）的纯 supported 节点。
var closureNoteExemptions = map[string]bool{
	"PlusToken":                   true, // “拒绝隐式跨类型拼接”为类型规则而非未拆分语法限制
	"AwaitExpression":             true, // “C99 后端构建前显式拒绝”为后端能力差异（已由 C99=unsupported 表达）
	"TemplateExpression":          true, // “C99 后端显式拒绝”为后端能力差异（已由 C99=limited 表达）
	"AsteriskAsteriskToken":       true, // “C99 后端构建前按 OpNative 显式拒绝”为后端能力差异
	"AsteriskAsteriskEqualsToken": true, // “C99 后端...显式拒绝”为后端能力差异
}

// validateFormClosure 执行 GrammarForm 闭包审计，防止已知局部语法限制仍被父级 supported 状态掩盖：
//  1. 任何父级状态为 supported 且未拆分 GrammarForm 的节点，不得声明 conditional 能力或非空 DiagCode；
//  2. 任何父级状态为 supported 且未拆分 GrammarForm 的节点（除显式后端/类型规则豁免外），
//     其 Notes 不得包含未拆分的拒绝/受限标记（cap.、拒绝、未支持、暂不、尚未支持、不能作为、仅支持）；
//  3. 任何已拆分 GrammarForm 的节点，若同时存在 supported 与非 supported Form，父级状态必须收敛为 partial。
func validateFormClosure(nodes []NodeEntry) error {
	restrictionMarkers := []string{"cap.", "拒绝", "未支持", "暂不", "尚未支持", "不能作为", "仅支持"}
	for _, n := range nodes {
		if len(n.Forms) > 0 {
			hasSup, hasNonSup := false, false
			for _, f := range n.Forms {
				if f.Status == "supported" {
					hasSup = true
				} else {
					hasNonSup = true
				}
			}
			if hasSup && hasNonSup && n.Status != "partial" {
				return fmt.Errorf("Form 闭包检查失败：节点 %s 同时包含 supported 与非 supported Form，但父级状态仍为 %q（必须为 partial）", n.Name, n.Status)
			}
			continue
		}

		if n.Status != "supported" {
			continue
		}
		if n.Layers.Capability == "conditional" || n.Layers.DiagCode != "" {
			return fmt.Errorf("Form 闭包检查失败：supported 节点 %s 声明了 conditional/diagCode（cap=%q, diag=%q），必须拆分 GrammarForm 并收敛为 partial",
				n.Name, n.Layers.Capability, n.Layers.DiagCode)
		}
		if closureNoteExemptions[n.Name] {
			continue
		}
		for _, marker := range restrictionMarkers {
			if strings.Contains(n.Notes, marker) {
				return fmt.Errorf("Form 闭包检查失败：supported 节点 %s 未拆分 GrammarForm，但 Notes 包含局部限制标记 %q：%s",
					n.Name, marker, n.Notes)
			}
		}
	}
	return nil
}
