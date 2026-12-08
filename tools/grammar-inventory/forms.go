package main

import (
	"fmt"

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
			ID: "param.generic-optional-default-rest", Form: "generic-optional-default-rest-parameter", Context: "泛型函数中的可选、默认或剩余参数",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-parameter",
			Notes: "泛型单态化暂未开放可选/默认/剩余参数组合，按 cap.unsupported-parameter 拒绝",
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
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "对象字面量方法仍按 cap.unsupported-syntax 拒绝（推荐使用字段函数属性或 class）",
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
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "对象字面量 getter 按 cap.unsupported-syntax 拒绝",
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
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "对象字面量 setter 按 cap.unsupported-syntax 拒绝",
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
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "asserts this 与 this is T 尚未支持，按 cap.unsupported-syntax 拒绝",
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
			ID: "object-lit.method-or-accessor", Form: "object-literal-method-or-accessor", Context: "对象字面量内联方法或访问器（{ m() {}, get x() {} }）",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "对象字面量内联方法与访问器按 cap.unsupported-syntax 拒绝",
		},
	},
	"ElementAccessExpression": {
		{
			ID: "elem-access.array-tuple-optional", Form: "array-tuple-and-optional-index", Context: "数组索引、元组常量索引与可选索引 ?.[]",
			Status: "supported", NIRAlternatives: []string{nir.OpIndex, nir.OpSetIndex, nir.OpSelect},
		},
		{
			ID: "elem-access.string-index", Form: "string-index-access", Context: "字符串下标访问（str[i]）",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "字符串下标访问暂拒绝，请使用 @tynel/text 的 charAt/charCodeAt",
		},
	},
	"FunctionExpression": {
		{
			ID: "func-expr.standard-and-async", Form: "standard-and-async-function-expr", Context: "普通与 async 函数表达式（含闭包捕获）",
			Status: "supported", NIRAlternatives: []string{nir.OpFunc, nir.OpClosure}, NIRTypes: []string{nir.TypeKindFunction}, NIRFeature: "closures",
		},
		{
			ID: "func-expr.generator", Form: "generator-function-expr", Context: "生成器函数表达式（function*() {}）",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "仅支持顶层 function* 声明与类生成器方法，生成器函数表达式拒绝",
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
			ID: "spread.array-tuple-and-call", Form: "array-tuple-and-regular-call-spread", Context: "数组/元组字面量与普通函数调用点展开",
			Status: "supported", NIRAlternatives: []string{nir.OpArray, nir.OpTuple, nir.OpCall},
		},
		{
			ID: "spread.generic-or-stdlib-call", Form: "generic-or-stdlib-call-spread", Context: "泛型函数或标准库原生调用点展开",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "泛型实参推导与原生 ABI 绑定暂不支持调用点展开",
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
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "除 using 外普通变量语句一次仅支持一个声明项",
		},
	},
	"IfStatement": {
		{
			ID: "if-stmt.function-block", Form: "function-or-block-if", Context: "函数/块内 if / else 语句",
			Status: "supported", NIRRequires: []string{nir.OpIf},
		},
		{
			ID: "if-stmt.module-top-level", Form: "module-top-level-if", Context: "模块顶层 if 语句",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "模块顶层控制流暂限制在函数体与 static 块内",
		},
	},
	"ForStatement": {
		{
			ID: "for-stmt.bounded-loop", Form: "bounded-for-loop", Context: "函数内带条件的标准 for (init; cond; update)",
			Status: "supported", NIRRequires: []string{nir.OpWhile, nir.OpLet, nir.OpSet},
		},
		{
			ID: "for-stmt.omitted-cond", Form: "for-omitted-condition", Context: "省略条件的无限循环 for (;;)",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "省略条件子句的 for(;;) 暂拒绝（请使用 while (true)）",
		},
		{
			ID: "for-stmt.module-top-level", Form: "module-top-level-for", Context: "模块顶层 for 循环",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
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
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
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
			ID: "for-of.destructured-target", Form: "destructured-loop-variable-for-of", Context: "解构循环变量 for (const [k, v] of ...)",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
		},
		{
			ID: "for-of.module-top-level", Form: "module-top-level-for-of", Context: "模块顶层 for...of",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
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
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
		},
	},
	"FunctionDeclaration": {
		{
			ID: "func-decl.top-level", Form: "top-level-function-decl", Context: "模块顶层具名函数（含泛型、重载、async、function*）",
			Status: "supported", NIRRequires: []string{nir.OpCall, nir.OpReturn},
		},
		{
			ID: "func-decl.nested", Form: "nested-function-decl", Context: "块内嵌套 function 声明",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "块内局部函数请使用箭头函数或函数表达式",
		},
	},
	"ClassDeclaration": {
		{
			ID: "class-decl.top-level", Form: "top-level-class-decl", Context: "模块顶层类声明（含泛型、继承、抽象类、访问器、#private、static 块）",
			Status: "supported", NIRRequires: []string{nir.OpAlloc, nir.OpObject, nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		},
		{
			ID: "class-decl.local-block", Form: "local-block-class-decl", Context: "函数/块内局部 class 声明",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
			Notes: "局部类声明随 RFC 0009 一等类值模型统筹评估",
		},
	},
	"EnumDeclaration": {
		{
			ID: "enum-decl.top-level-deterministic", Form: "top-level-deterministic-enum", Context: "顶层确定性数字/字符串 enum",
			Status: "supported", NIRAlternatives: []string{nir.OpNumber, nir.OpString},
		},
		{
			ID: "enum-decl.const-or-computed", Form: "const-enum-or-computed-member", Context: "const enum、运行时计算成员或数字反向映射",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
		},
		{
			ID: "enum-decl.local-block", Form: "local-block-enum", Context: "函数/块内局部 enum 声明",
			Status: "deferred", BlockingLayer: "capability", DiagCode: "cap.unsupported-syntax",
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
