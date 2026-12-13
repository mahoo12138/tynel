package main

import (
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// NodeSpec 描述单个上游 TypeScript 7.0.2 AST Kind 在 Tynel 六层编译流水线中的审计基线。
//
// 后端覆盖状态（GoFork / C99）不手写，而是由生成器按 NIRRequires / NIRAlternatives / NIRTypes / NIRFeature
// 与 internal/backend/gofork.FeatureMatrix()、internal/backend/c99.FeatureMatrix() 实时交叉计算得出：
//   - NIRRequires：执行该语法路径必须具备的 NIR 操作码，缺一即判定为 unsupported；
//   - NIRAlternatives：不同上下文或操作数形态对应的备选 lowering 路径，只要存在可用路径且同时存在不可用路径即判定为 limited。
type NodeSpec struct {
	Status          string   // supported | rejected | planned | deferred | not-targeted | erased | lexical | internal
	Parser          string   // extracted | erased | passthrough | rejected-at-adapter | lexical | ignored | internal
	SEMA            string   // checked | type-erased | rejected | passthrough | unhandled | n/a
	Capability      string   // allowed | conditional | rejected | erased | n/a
	DiagCode        string   // 明确拒绝时的诊断码（如 cap.unsupported-syntax / cap.type-escape / cap.bad-operator）
	Lowering        string   // lowered | erased | rejected | n/a
	NIRRequires     []string // 必填 NIR 操作码（全部支持才可用，任一 unsupported 则整体 unsupported）
	NIRAlternatives []string // 备选 NIR lowering 路径（不同语法形态走不同操作码）
	NIRTypes        []string // 必填 NIR 复合类型种类
	NIRFeature      string   // 必填后端高层特性键（如 async / exceptions / closures）
	Notes           string   // 精确边界说明（区分已支持写法与仍被拒绝的子类写法）
}

// parseTreeSpecs 必须覆盖上游 TypeScript 7.0.2 从 KindQualifiedName 到 KindSourceFile 的全部 141 个语法树 AST 节点。
// 任何上游新增或重命名节点若未在此登记，生成器与自动化测试将直接失败。
var parseTreeSpecs = map[string]NodeSpec{
	// --- Names (2) ---
	"QualifiedName": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "命名空间限定类型名（如 A.B.T）由前端解析并在类型空间展开；非命名空间限定值路径按语义规则处理",
	},
	"ComputedPropertyName": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "conditional", DiagCode: "cap.unsupported-syntax", Lowering: "lowered",
		NIRRequires: []string{nir.OpCall},
		Notes:       "仅支持内置协议键 [Symbol.iterator]、[Symbol.asyncIterator]、[Symbol.dispose]、[Symbol.asyncDispose]；任意动态计算属性名在适配层/能力层拒绝",
	},

	// --- Signature elements (3) ---
	"TypeParameter": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "支持泛型函数/接口/别名/类/方法的类型参数、extends 约束、默认类型参数与 in/out 型变标注，单态化后在 NIR 擦除",
	},
	"Parameter": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpParam},
		Notes:       "支持必填参数、尾部可选参数、默认参数、尾部剩余参数 ...args、参数解构与构造器参数属性；泛型函数可选/默认/剩余参数按 cap.unsupported-parameter 拒绝",
	},
	"Decorator": {
		Status: "deferred", Parser: "extracted", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "Stage 18 S18.7 评估延期至独立 RFC；类/方法/字段/访问器/参数装饰器均由适配层显式保留并在能力层按 cap.unsupported-syntax 拒绝",
	},

	// --- TypeMember (11) ---
	"PropertySignature": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "接口与对象字面量类型中的属性签名（含 readonly 与可选 ?）由 SEMA 与类型表校验，编译期擦除",
	},
	"PropertyDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpField, nir.OpSetField, nir.OpGlobal, nir.OpSetGlobal}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "支持类实例字段、静态字段、readonly、private/protected/public 及 #private 私有字段",
	},
	"MethodSignature": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "接口/对象类型中的方法签名按函数属性类型进入 SEMA 与类型表，编译期擦除",
	},
	"MethodDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpCall, nir.OpFunc}, NIRTypes: []string{nir.TypeKindObject, nir.TypeKindFunction},
		Notes: "支持实例/静态方法、泛型方法、重载、abstract/override、async、生成器方法及 #private 私有方法；对象字面量方法仍拒绝",
	},
	"ClassStaticBlockDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpSetGlobal, nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "ES2022 class static { ... } 按类声明顺序并入模块 __init 静态初始化链，支持 #private 静态成员与局部控制流（S22.4 已完成）",
	},
	"Constructor": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpAlloc, nir.OpCall, nir.OpSetField}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "支持类构造器、参数属性、派生类 super(...) 调用与 Error 子类构造器",
	},
	"GetAccessor": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "支持类实例/静态 getter 及私有 get #x()；对象字面量 getter 仍按 cap.unsupported-syntax 拒绝",
	},
	"SetAccessor": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "支持类实例/静态 setter 及私有 set #x(v)；无 setter 的只读访问器写入报 cap.assign-immutable",
	},
	"CallSignature": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpCall}, NIRTypes: []string{nir.TypeKindFunction},
		Notes: "Stage 28 Wave 3 落地：可调用接口与对象类型字面量签名 { (x: T): R }（含泛型别名）坍缩为函数类型并支持一等调用",
	},
	"ConstructSignature": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpConstruct}, NIRTypes: []string{nir.TypeKindConstructor},
		Notes: "Stage 23 落地：构造器接口签名 { new (...): T } 与重载签名由前端提取、SEMA 校验并降级为 NIR Schema 7 TypeKindConstructor",
	},
	"IndexSignature": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.bad-type", Lowering: "rejected",
		Notes: "动态索引签名 { [k: string]: V } 与静态对象布局冲突，推荐改用 @tynel/collections 的 Map<K, V>",
	},

	// --- Type (24) ---
	"TypePredicate": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "支持 x is T、asserts x、asserts x is T 以及 Stage 28 Wave 3 落地的 this is T、asserts this 与 asserts this is T",
	},
	"TypeReference": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "支持命名类型、泛型实例化、递归类型表引用与标准工具类型",
	},
	"FunctionType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRTypes: []string{nir.TypeKindFunction},
		Notes:    "一等函数类型 (a: T) => R，NIR 映射为 TypeKindFunction",
	},
	"ConstructorType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpConstruct}, NIRTypes: []string{nir.TypeKindConstructor},
		Notes: "Stage 23 落地：一等构造器类型 new (...args) => T 与 abstract new (...args) => T，严格区分于 FunctionType",
	},
	"TypeQuery": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "Stage 22 S22.3 落地：typeFromNode 显式解析 typeof x（含常量、函数、跨模块导出与 keyof/ReturnType 等组合），编译期擦除",
	},
	"TypeLiteral": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		NIRTypes: []string{nir.TypeKindObject},
		Notes:    "内联静态对象类型 { a: number; b?: string }",
	},
	"ArrayType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		NIRTypes: []string{nir.TypeKindArray},
		Notes:    "同质数组类型 T[]",
	},
	"TupleType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		NIRTypes: []string{nir.TypeKindTuple},
		Notes:    "定长元组与可变参数元组 [A, ...B]；空元组 [] 按 cap.bad-type 拒绝",
	},
	"OptionalType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRTypes: []string{nir.TypeKindTuple},
		Notes:    "Stage 22 S22.3 落地：元组可选位置 [number, string?] 映射为 T | undefined 并在省略尾部元素时由 Lowering 自动补齐 undefined（零 NIR 扩展）",
	},
	"RestType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "可变参数元组中的 ...T 展开类型元素，由 SEMA 编译期展平",
	},
	"UnionType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRTypes: []string{nir.TypeKindUnion},
		Notes:    "多成员联合、可空联合与判别联合，NIR 映射为带标签 TypeKindUnion",
	},
	"IntersectionType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRTypes: []string{nir.TypeKindObject},
		Notes:    "静态对象交叉类型 A & B 在 SEMA/Lower 展平为静态对象，冲突属性报 sema.intersection-conflict",
	},
	"ConditionalType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "支持 T extends U ? X : Y、联合分布求值、递归条件类型与步数预算（10,000 步）",
	},
	"InferType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "支持条件类型与模板字面量中的 infer 模式匹配及型变感知合并（S21-C 加固）",
	},
	"ParenthesizedType": {
		Status: "supported", Parser: "erased", SEMA: "type-erased", Capability: "erased", Lowering: "erased",
		Notes: "类型分组括号 (T) 在 typeFromNode 中直接解包",
	},
	"ThisType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "Stage 22 S22.3 落地：typeFromNode 显式解析类/接口多态 this 类型注解，支持继承链与链式方法调用",
	},
	"TypeOperator": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "支持 keyof T 与 readonly T[]/元组修饰；unique symbol 尚未支持",
	},
	"IndexedAccessType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "支持 T[K] 对象/数组/元组/键联合索引访问类型编译期求值",
	},
	"MappedType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "支持 { [K in keyof T]: ... }、±readonly/±? 与 Key Remapping as",
	},
	"LiteralType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "支持字符串、数字、布尔与 null 字面量类型；BigInt 字面量类型未支持",
	},
	"NamedTupleMember": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		NIRTypes: []string{nir.TypeKindTuple},
		Notes:    "Stage 22 S22.3 落地：typeFromNode 显式解包具名元组标签（含 [x: T]、可选 [y?: U] 与定长展开 [...tail: V]），编译期擦除标签",
	},
	"TemplateLiteralType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "支持模板字面量类型与内置字符串变换，笛卡尔积上限 128",
	},
	"TemplateLiteralTypeSpan": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "TemplateLiteralType 的插值片段子节点",
	},
	"ImportType": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "Stage 28 Wave 3 落地：支持内联 import(\"./mod\").Foo 类型引用，自动纳入模块类型依赖图并结构化解析",
	},

	// --- Binding patterns (3) ---
	"ObjectBindingPattern": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpLet, nir.OpField, nir.OpObject}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "支持变量与参数对象解构（含重命名、默认值与 ...rest 剩余对象构造）",
	},
	"ArrayBindingPattern": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpLet, nir.OpIndex, nir.OpArray}, NIRTypes: []string{nir.TypeKindArray, nir.TypeKindTuple},
		Notes: "支持数组与元组解构（含空槽跳过、默认值与 ...rest 剩余切片）",
	},
	"BindingElement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpLet},
		Notes:       "对象/数组解构中的单个绑定项",
	},

	// --- Expression (30) ---
	"ArrayLiteralExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpArray, nir.OpTuple}, NIRTypes: []string{nir.TypeKindArray, nir.TypeKindTuple},
		Notes: "支持同质数组、定长元组及展开 [...xs]；稀疏空槽 [1,,2] 按 cap.unsupported-syntax 拒绝",
	},
	"ObjectLiteralExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpObject}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "支持静态属性 name: value、简写属性 { x }（Stage 22 S22.1a）与对象展开 {...a}；字面量方法与字面量访问器仍拒绝",
	},
	"PropertyAccessExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpField, nir.OpStrlen, nir.OpLen, nir.OpSelect},
		Notes:           "支持对象/类/私有字段/Error/枚举/命名空间属性、string/array.length 与可选链 ?.",
	},
	"ElementAccessExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpIndex, nir.OpSetIndex, nir.OpSelect},
		Notes:           "支持数组索引读写（越界退出码 6）、元组常量索引与可选索引 ?.[]；字符串索引 s[i] 仍拒绝",
	},
	"CallExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpCall, nir.OpInvoke, nir.OpNative, nir.OpPrint, nir.OpPromiseResolve, nir.OpPromiseReject, nir.OpPromiseAll, nir.OpPromiseRace, nir.OpPromiseAllSettled},
		Notes:           "支持直接调用、泛型调用、闭包间接调用、方法/super/可选调用 ?.()、console.log、Promise 组合器与 @tynel/* 原生调用",
	},
	"NewExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpAlloc, nir.OpCall, nir.OpNewError}, NIRTypes: []string{nir.TypeKindObject, nir.TypeKindError},
		Notes: "支持用户类/泛型类/Error 子类及内置 Error/TypeError/RangeError/SyntaxError/ReferenceError 构造",
	},
	"TaggedTemplateExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpCall, nir.OpArray}, NIRTypes: []string{nir.TypeKindArray},
		Notes: "标签模板 tag`...${x}...` 按静态 cooked string[] 与插值实参降低为函数/方法调用，支持 TemplateStringsArray（S22.4 已完成）",
	},
	"TypeAssertionExpression": {
		Status: "rejected", Parser: "passthrough", SEMA: "rejected", Capability: "rejected", DiagCode: "cap.type-escape", Lowering: "rejected",
		Notes: "尖括号类型断言 <T>x 永久按 cap.type-escape 拒绝，保持零不安全类型逃逸红线",
	},
	"ParenthesizedExpression": {
		Status: "supported", Parser: "erased", SEMA: "passthrough", Capability: "erased", Lowering: "erased",
		Notes: "括号表达式在适配层 bodyNode 中直接解包，不占骨架层级",
	},
	"FunctionExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpFunc, nir.OpClosure}, NIRTypes: []string{nir.TypeKindFunction}, NIRFeature: "closures",
		Notes: "支持匿名/具名、async 与生成器（function* / async function*）函数表达式及词法闭包捕获（Stage 29 S29.2 补齐生成器函数表达式）",
	},
	"ArrowFunction": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpFunc, nir.OpClosure}, NIRTypes: []string{nir.TypeKindFunction}, NIRFeature: "closures",
		Notes: "支持表达式体、块体、void、async 箭头函数与可变 let 堆装箱闭包捕获",
	},
	"DeleteExpression": {
		Status: "not-targeted", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "delete obj.prop 破坏静态对象形状契约，不纳入 Tynel 语言目标",
	},
	"TypeOfExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpIs, nir.OpString},
		Notes:       "支持静态类型与联合缩窄上的 typeof 表达式（含 switch (typeof x)）",
	},
	"VoidExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpDiscard, nir.OpUndefined},
		Notes:       "一元 void expr 对操作数求值并丢弃结果，产生 undefined（联合/typeof/void return）（S22.4 已完成）",
	},
	"AwaitExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpAwait}, NIRTypes: []string{nir.TypeKindPromise}, NIRFeature: "async",
		Notes: "支持 async 函数/方法/箭头函数/异步生成器及模块顶层 await，GoFork 与 C99 双后端均支持",
	},
	"PrefixUnaryExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpUnary, nir.OpNot, nir.OpBinary, nir.OpSet},
		Notes:           "支持 !、-、+、~，以及独立语句/for 更新位置的 ++/--；值位置 ++/-- 按 cap.inc-dec 拒绝",
	},
	"PostfixUnaryExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "conditional", DiagCode: "cap.inc-dec", Lowering: "lowered",
		NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex},
		Notes: "仅支持独立语句与 for 更新位置的 x++/x--；表达式值位置按 cap.inc-dec 拒绝",
	},
	"BinaryExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpBinary, nir.OpConcat, nir.OpCompare, nir.OpShort, nir.OpSelect, nir.OpSet, nir.OpSetField, nir.OpSetIndex, nir.OpIs},
		Notes:           "支持算术/位运算/比较/短路/??/in/instanceof、独立赋值及逻辑复合赋值（||=、&&=、??=）；**、**=、==、!=、逗号运算符与值位置赋值见对应运算符 Token 条目",
	},
	"ConditionalExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpSelect},
		Notes:       "三元条件表达式 cond ? a : b，未选中分支不求值",
	},
	"TemplateExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpConcat}, NIRAlternatives: []string{nir.OpString, nir.OpToString},
		Notes: "模板字符串插值（含字符串与数值/布尔 OpToString 转换），GoFork 与 C99 双后端全支持",
	},
	"YieldExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpObject, nir.OpSetField, nir.OpWhile},
		Notes:       "支持同步/异步生成器内的 yield 与 yield* 委托；Generator.next(arg) 双向传参仍按 cap.arg-count 拒绝",
	},
	"SpreadElement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpArray, nir.OpTuple, nir.OpCall},
		Notes:           "支持数组字面量、元组字面量与普通函数调用点展开；泛型函数/标准库原生调用点展开仍拒绝",
	},
	"ClassExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpClass, nir.OpConstruct}, NIRTypes: []string{nir.TypeKindConstructor},
		Notes: "Stage 23 落地：支持表达式位置类定义、闭包捕获（含可变 let 堆装箱）、静态初始化块及循环求值动态唯一类 ID（ADR 0010）",
	},
	"OmittedExpression": {
		Status: "supported", Parser: "extracted", SEMA: "passthrough", Capability: "conditional", DiagCode: "cap.unsupported-syntax", Lowering: "lowered",
		Notes: "数组解构空槽 [, b] 已支持；数组字面量稀疏空槽 [1, , 2] 按 cap.unsupported-syntax 拒绝",
	},
	"ExpressionWithTypeArguments": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "用于类 extends Base<T> 与 implements Iface<T> 继承子句",
	},
	"AsExpression": {
		Status: "rejected", Parser: "passthrough", SEMA: "rejected", Capability: "rejected", DiagCode: "cap.type-escape", Lowering: "rejected",
		Notes: "x as T 类型断言永久按 cap.type-escape 拒绝（保持零不安全类型逃逸红线）",
	},
	"NonNullExpression": {
		Status: "rejected", Parser: "passthrough", SEMA: "rejected", Capability: "rejected", DiagCode: "cap.type-escape", Lowering: "rejected",
		Notes: "非空断言 x! 永久按 cap.type-escape 拒绝，请改用控制流缩窄或 ??",
	},
	"MetaProperty": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "conditional", DiagCode: "cap.unsupported-syntax", Lowering: "lowered",
		NIRRequires: []string{nir.OpClass}, NIRTypes: []string{nir.TypeKindConstructor},
		Notes: "Stage 23 落地：支持类构造器内的 new.target 元属性；构造器外 new.target 与 import.meta 仍按 cap.unsupported-syntax 拒绝",
	},
	"SyntheticExpression": {
		Status: "internal", Parser: "internal", SEMA: "n/a", Capability: "n/a", Lowering: "n/a",
		Notes: "上游 Checker 内部合成表达式，不出现在源码解析树中",
	},
	"SatisfiesExpression": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "Stage 17 S17.1 落地：SEMA 独立约束校验，保留原精确类型，NIR 零开销擦除；satisfies any 报 cap.any",
	},

	// --- Misc (2) ---
	"TemplateSpan": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpConcat},
		Notes:       "TemplateExpression 中的 ${expr}tail 子节点",
	},
	"SemicolonClassElement": {
		Status: "supported", Parser: "erased", SEMA: "n/a", Capability: "erased", Lowering: "erased",
		Notes: "类体内的多余空分号成员在 declareClass 中安全忽略",
	},

	// --- Element / Statements & Declarations (42) ---
	"Block": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		Notes: "词法作用域语句块（含块级 using/await using LIFO 释放）",
	},
	"EmptyStatement": {
		Status: "supported", Parser: "extracted", SEMA: "passthrough", Capability: "allowed", Lowering: "erased",
		Notes: "Stage 22 S22.1b 落地：顶层、块内及循环体中的独立空语句 `;` 作为无操作在 Lowering 阶段安全擦除",
	},
	"VariableStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpLet, nir.OpSetGlobal},
		Notes:           "支持模块级 const、块内 const/let/using/await using；模块级 let 报 cap.module-let，var 报 cap.unsupported-syntax，单语句多声明仍拒绝",
	},
	"ExpressionStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpDiscard, nir.OpSet, nir.OpSetField, nir.OpSetIndex, nir.OpPrint},
		Notes:           "支持副作用调用、独立赋值/复合赋值/自增自减与丢弃结果表达式",
	},
	"IfStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpIf},
		Notes:       "支持函数/块内 if/else 与完整流敏感类型缩窄；模块顶层 if 仍按 cap.unsupported-syntax 拒绝",
	},
	"DoStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpWhile, nir.OpIf, nir.OpBreak},
		Notes:       "支持函数内 do...while 与必然赋值分析；模块顶层拒绝",
	},
	"WhileStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpWhile},
		Notes:       "支持函数内 while 与循环不变式缩窄失效；模块顶层拒绝",
	},
	"ForStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpWhile, nir.OpLet, nir.OpSet},
		Notes:       "支持经典 for (let i = ...; cond; update)；省略条件无限循环 for(;;) 与模块顶层 for 仍拒绝",
	},
	"ForInStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpWhile, nir.OpArray, nir.OpIndex, nir.OpString},
		Notes:       "Stage 18 S18.7 落地：支持静态对象/接口/交叉对象/类实例键枚举（跳过 #private）；数组与模块级 for...in 拒绝",
	},
	"ForOfStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpWhile}, NIRAlternatives: []string{nir.OpIndex, nir.OpCall},
		Notes: "支持数组、Generator、[Symbol.iterator]() 类及 for await...of（含 Stage 25.3 解构循环变量）；模块顶层仍拒绝",
	},
	"ContinueStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpContinue},
		Notes:       "支持普通与带标签 continue（含穿透 try/finally 与 using 释放）",
	},
	"BreakStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpBreak},
		Notes:       "支持循环/switch 与带标签 break（含穿透 try/finally 与 using 释放）",
	},
	"ReturnStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpReturn},
		Notes:       "支持带值与 void return，含 try/finally 与 using 清理穿透",
	},
	"WithStatement": {
		Status: "not-targeted", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JavaScript 非严格模式 with 语句永久不纳入目标",
	},
	"SwitchStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpIf, nir.OpCompare, nir.OpWhile, nir.OpBreak},
		Notes:       "支持判别联合与枚举穷尽性检查、空 case 合并；非空穿透按 cap.switch-fallthrough 拒绝",
	},
	"LabeledStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpWhile, nir.OpBreak, nir.OpContinue},
		Notes:       "支持循环与 switch 标签；普通语句块与 if 标签按 cap.unsupported-syntax 拒绝",
	},
	"ThrowStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpThrow}, NIRTypes: []string{nir.TypeKindError}, NIRFeature: "exceptions",
		Notes: "支持抛出 Error 及内置/用户子类，未捕获退出码 8；throw 非 Error 值按 cap.throw-non-error 拒绝",
	},
	"TryStatement": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpTry}, NIRTypes: []string{nir.TypeKindError}, NIRFeature: "exceptions",
		Notes: "支持 try/catch、try/finally 与 try/catch/finally（含跨闭包/跨模块/异步栈展开）",
	},
	"DebuggerStatement": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "debugger 语句尚未对接 tynel debug 断点，当前按 cap.unsupported-syntax 拒绝",
	},
	"VariableDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpLet, nir.OpSetGlobal},
		Notes:           "支持单变量初始化与对象/数组/元组解构；未初始化局部变量在能力层拒绝",
	},
	"VariableDeclarationList": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		Notes: "区分 const、let、var、using 与 await using；普通语句一次仅支持一个声明（using 支持多声明 LIFO）",
	},
	"FunctionDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpCall, nir.OpReturn},
		Notes:       "支持顶层具名函数、泛型函数、重载、async 与 function*/async function*；嵌套函数声明仍拒绝（请改用箭头函数/函数表达式）",
	},
	"ClassDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpAlloc, nir.OpObject, nir.OpCall}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "支持顶层类、泛型类、继承、抽象类、访问器、私有成员与 Error 子类；局部类声明按 cap.unsupported-syntax 拒绝",
	},
	"InterfaceDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "支持结构接口、泛型接口、递归接口与继承合并，编译期擦除",
	},
	"TypeAliasDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "支持类型别名、泛型别名与全部高级类型级计算，编译期擦除",
	},
	"EnumDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpNumber, nir.OpString},
		Notes:           "支持顶层确定性数字/字符串 enum；const enum、计算成员、反向映射与局部 enum 拒绝",
	},
	"ModuleDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		Notes: "Stage 18 S18.3 落地：支持 namespace（含嵌套与同名合并，$ns$ 确定性降级）及纯类型 declare module/global/namespace；非 .d.ts 环境值声明拒绝",
	},
	"ModuleBlock": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		Notes: "namespace 与 declare module 的主体容器",
	},
	"CaseBlock": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		Notes: "SwitchStatement 的分支列表容器",
	},
	"NamespaceExportDeclaration": {
		Status: "not-targeted", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "UMD 全局导出 `export as namespace Foo` 属于浏览器脚本全局形态，不纳入目标",
	},
	"ImportEqualsDeclaration": {
		Status: "not-targeted", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "CommonJS `import x = require(...)` 与旧式命名空间别名不纳入目标，请使用 ESM import",
	},
	"ImportDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		Notes: "支持相对 .ts/.d.ts、@tynel/* 与本地包的命名/默认/命名空间/类型/副作用导入；从 .d.ts 导入值按 cap.ambient-value-import 拒绝",
	},
	"ImportClause": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "ImportDeclaration 的默认/命名/命名空间绑定子句",
	},
	"NamespaceImport": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		Notes: "支持 import * as ns from ... 并通过 ns.member 静态解析；命名空间不能作为一等运行时对象传递",
	},
	"NamedImports": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "具名导入列表 { a, b as c }",
	},
	"ImportSpecifier": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "单个具名导入项（含内联 type 修饰符）",
	},
	"ExportAssignment": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "conditional", DiagCode: "cap.unsupported-syntax", Lowering: "lowered",
		Notes: "支持 ESM export default expr；CommonJS export = expr 按 cap.unsupported-syntax 拒绝",
	},
	"ExportDeclaration": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "支持具名导出、具名再导出、export type、export * from 与 export * as ns from（Stage 22 S22.1c，含冲突检测）",
	},
	"NamedExports": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "具名导出列表 { a, b as c }",
	},
	"NamespaceExport": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "Stage 22 S22.1c 落地：聚合命名空间再导出 `export * as ns from \"./m.ts\"`（含 @tynel/* 标准库再导出与 import * as barrel 链式访问）",
	},
	"ExportSpecifier": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "erased",
		Notes: "单个具名导出项（含内联 type 修饰符）",
	},
	"MissingDeclaration": {
		Status: "internal", Parser: "internal", SEMA: "n/a", Capability: "n/a", Lowering: "n/a",
		Notes: "上游语法错误恢复占位节点，语法阶段已报源码错误",
	},

	// --- Module references (1) ---
	"ExternalModuleReference": {
		Status: "not-targeted", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "仅用于 CommonJS import x = require(\"...\")，不纳入目标",
	},

	// --- JSX (12) ---
	"JsxElement": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX 语法保留给独立 UI/跨端 RFC，当前全量拒绝",
	},
	"JsxSelfClosingElement": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX 自闭合元素，延期至独立 RFC",
	},
	"JsxOpeningElement": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX 开始标签，延期至独立 RFC",
	},
	"JsxClosingElement": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX 闭合标签，延期至独立 RFC",
	},
	"JsxFragment": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX Fragment <>...</>，延期至独立 RFC",
	},
	"JsxOpeningFragment": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX Fragment 开始标记，延期至独立 RFC",
	},
	"JsxClosingFragment": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX Fragment 闭合标记，延期至独立 RFC",
	},
	"JsxAttribute": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX 属性节点，延期至独立 RFC",
	},
	"JsxAttributes": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX 属性列表，延期至独立 RFC",
	},
	"JsxSpreadAttribute": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX 展开属性 {...props}，延期至独立 RFC",
	},
	"JsxExpression": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX 内嵌表达式 {expr}，延期至独立 RFC",
	},
	"JsxNamespacedName": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX/TSX 命名空间标签 ns:tag，延期至独立 RFC",
	},

	// --- Clauses (4) ---
	"CaseClause": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpIf, nir.OpCompare},
		Notes:       "switch case 分支子句",
	},
	"DefaultClause": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		Notes: "switch default 分支子句",
	},
	"HeritageClause": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		Notes: "类 extends 单继承与 implements 接口约束子句",
	},
	"CatchClause": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpTry}, NIRTypes: []string{nir.TypeKindError}, NIRFeature: "exceptions",
		Notes: "try/catch 的 catch 子句（含可选绑定变量）",
	},

	// --- Import attributes (2) ---
	"ImportAttributes": {
		Status: "deferred", Parser: "extracted", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "Stage 22 S22.0 显式拒绝：适配层保留 ES2025 `with { ... }` / `assert { ... }` 导入属性并在能力层按 cap.unsupported-syntax 报错",
	},
	"ImportAttribute": {
		Status: "deferred", Parser: "extracted", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "ImportAttributes 的单个键值项，随 ImportAttributes 按 cap.unsupported-syntax 显式拒绝",
	},

	// --- Property assignments (3) ---
	"PropertyAssignment": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpObject}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "对象字面量 name: value 字段初始化",
	},
	"ShorthandPropertyAssignment": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpObject}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "Stage 22 S22.1a 落地：对象字面量简写属性 `{ x, y }`（含跨模块符号绑定、对象展开与判别联合上下文）",
	},
	"SpreadAssignment": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpObject, nir.OpField}, NIRTypes: []string{nir.TypeKindObject},
		Notes: "对象字面量属性展开 {...a, ...b}",
	},

	// --- Enum (1) ---
	"EnumMember": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpNumber, nir.OpString},
		Notes:           "确定性数字/字符串枚举成员；运行时计算成员按 cap.unsupported-syntax 拒绝",
	},

	// --- Top-level nodes (1) ---
	"SourceFile": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		Notes: "顶层 .ts / .d.ts 编译单元根，由适配层转换为 frontend.Facts 与模块依赖图",
	},
}

// semanticTokenSpecs 显式追踪具有独立语言/运算符语义的 Token（字面量、运算符、赋值、特殊关键字），
// 避免隐藏在 BinaryExpression / PrefixUnaryExpression / Literal 下的具体子特性漏审。
var semanticTokenSpecs = map[string]NodeSpec{
	// Literals
	"NumericLiteral": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpNumber}, Notes: "IEEE 754 binary64 位模式精确保存",
	},
	"BigIntLiteral": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.bad-type", Lowering: "rejected",
		Notes: "BigInt 字面量 123n 暂未实现，类型枚举已预留 KindBigInt",
	},
	"StringLiteral": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpString}, Notes: "UTF-16 code unit 字符串字面量",
	},
	"RegularExpressionLiteral": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "conditional", DiagCode: "cap.unsupported-regex-flag", Lowering: "lowered",
		NIRRequires: []string{nir.OpNative, nir.OpField},
		Notes:       "Stage 25.2 落地：线性时间 RE2 正则字面量 /pattern/flags（支持无状态 i/m/s 标志、.test()、.source 与 RegExp 参数传递，零 NIR/ABI 改动桥接 @tynel/regex）；非 RE2 标志（如 g/y/u/v/d）与非法语法在能力层按 cap.unsupported-regex-flag / cap.invalid-regex 拒绝",
	},
	"NoSubstitutionTemplateLiteral": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpString}, Notes: "无插值模板字符串字面量",
	},
	"JsxText": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX 文本节点，随 JSX 延期至独立 RFC",
	},
	"JsxTextAllWhiteSpaces": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "JSX 空白文本节点，随 JSX 延期至独立 RFC",
	},
	"Identifier": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpLocal, nir.OpParam, nir.OpGlobal, nir.OpFunc}, Notes: "变量、参数、函数、跨模块导入与标准库常量引用",
	},
	"PrivateIdentifier": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpField, nir.OpSetField, nir.OpCall}, Notes: "Stage 18 S18.1：类私有标识符 #name 按类 ID 词法隔离编码",
	},

	// Operators with notable boundaries or gaps
	"AsteriskAsteriskToken": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpNative},
		Notes:       "Stage 22 S22.2b 落地：幂运算符 `**` 复用内置 ECMA-262 原语 `tynel.math.pow`（nir.OpNative，零 NIR 扩展），GoFork 与 C99 双后端均支持",
	},
	"EqualsEqualsToken": {
		Status: "rejected", Parser: "extracted", SEMA: "checked", Capability: "rejected", DiagCode: "cap.bad-operator", Lowering: "rejected",
		Notes: "宽松相等 `==` 明确按 cap.bad-operator 拒绝，强制使用 `===`",
	},
	"ExclamationEqualsToken": {
		Status: "rejected", Parser: "extracted", SEMA: "checked", Capability: "rejected", DiagCode: "cap.bad-operator", Lowering: "rejected",
		Notes: "宽松不等 `!=` 明确按 cap.bad-operator 拒绝，强制使用 `!==`",
	},
	"AsteriskAsteriskEqualsToken": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpNative}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex},
		Notes: "Stage 22 S22.2b 落地：幂复合赋值 `**=` 复用 `tynel.math.pow`（支持局部/闭包/字段/静态字段/数组/访问器/for 更新，零 NIR 扩展），GoFork 与 C99 双后端均支持",
	},
	"BarBarEqualsToken": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpIf, nir.OpNot}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex},
		Notes: "Stage 22 S22.2a 落地：严格 boolean 短路逻辑或赋值 `||=`（左值接收者与下标只求值一次，短路时不求值右侧且不调用 setter）",
	},
	"AmpersandAmpersandEqualsToken": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpIf}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex},
		Notes: "Stage 22 S22.2a 落地：严格 boolean 短路逻辑与赋值 `&&=`（左值接收者与下标只求值一次，短路时不求值右侧且不调用 setter）",
	},
	"QuestionQuestionEqualsToken": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpIf, nir.OpIs, nir.OpShort}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex},
		Notes: "Stage 22 S22.2a 落地：空值合并赋值 `??=`（支持 T | null / T | undefined / T | null | undefined 及非空目标，短路时不求值右侧且不调用 setter）",
	},

	// Supported core operators
	"PlusToken":                             {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRAlternatives: []string{nir.OpBinary, nir.OpConcat}, Notes: "number 加法与 string 拼接（拒绝隐式跨类型拼接）"},
	"MinusToken":                            {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRAlternatives: []string{nir.OpBinary, nir.OpUnary}, Notes: "二元减法与一元取负"},
	"AsteriskToken":                         {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, Notes: "乘法与生成器 * 标记"},
	"SlashToken":                            {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, Notes: "IEEE 754 binary64 除法"},
	"PercentToken":                          {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, Notes: "binary64 取余 fmod"},
	"LessThanLessThanToken":                 {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, Notes: "32 位左移 <<"},
	"GreaterThanGreaterThanToken":           {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, Notes: "32 位算术右移 >>"},
	"GreaterThanGreaterThanGreaterThanToken": {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, Notes: "32 位无符号右移 >>>"},
	"AmpersandToken":                        {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, Notes: "32 位按位与 & 与交叉类型符号"},
	"BarToken":                              {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, Notes: "32 位按位或 | 与联合类型符号"},
	"CaretToken":                            {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, Notes: "32 位按位异或 ^"},
	"TildeToken":                            {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpUnary}, Notes: "32 位按位取反 ~"},
	"ExclamationToken":                      {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpNot}, Notes: "严格 boolean 逻辑非 !"},
	"AmpersandAmpersandToken":               {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpShort}, Notes: "短路逻辑与 &&"},
	"BarBarToken":                           {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpShort}, Notes: "短路逻辑或 ||"},
	"QuestionQuestionToken":                 {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpSelect, nir.OpIs}, Notes: "空值合并 ??"},
	"QuestionDotToken":                      {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpSelect, nir.OpIs}, Notes: "可选链 ?. / ?.[] / ?.()"},
	"LessThanToken":                         {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpCompare}, Notes: "有序比较 <"},
	"GreaterThanToken":                      {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpCompare}, Notes: "有序比较 >"},
	"LessThanEqualsToken":                   {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpCompare}, Notes: "有序比较 <="},
	"GreaterThanEqualsToken":                {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpCompare}, Notes: "有序比较 >="},
	"EqualsEqualsEqualsToken":               {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpCompare}, Notes: "严格相等 ==="},
	"ExclamationEqualsEqualsToken":          {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpCompare}, Notes: "严格不等 !=="},
	"PlusPlusToken":                         {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "conditional", DiagCode: "cap.inc-dec", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "仅独立语句与 for 更新支持 ++"},
	"MinusMinusToken":                       {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "conditional", DiagCode: "cap.inc-dec", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "仅独立语句与 for 更新支持 --"},
	"EqualsToken":                           {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "独立语句赋值 ="},
	"PlusEqualsToken":                       {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRAlternatives: []string{nir.OpBinary, nir.OpConcat, nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "支持 number 与 string 复合赋值 +="},
	"MinusEqualsToken":                      {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "数值复合赋值 -="},
	"AsteriskEqualsToken":                   {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "数值复合赋值 *="},
	"SlashEqualsToken":                      {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "数值复合赋值 /="},
	"PercentEqualsToken":                    {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "数值复合赋值 %="},
	"LessThanLessThanEqualsToken":           {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "位运算复合赋值 <<="},
	"GreaterThanGreaterThanEqualsToken":     {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "位运算复合赋值 >>="},
	"GreaterThanGreaterThanGreaterThanEqualsToken": {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "位运算复合赋值 >>>="},
	"AmpersandEqualsToken":                  {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "位运算复合赋值 &="},
	"BarEqualsToken":                        {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "位运算复合赋值 |="},
	"CaretEqualsToken":                      {Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered", NIRRequires: []string{nir.OpBinary}, NIRAlternatives: []string{nir.OpSet, nir.OpSetField, nir.OpSetIndex}, Notes: "位运算复合赋值 ^="},

	// Key language keywords with standalone semantics or explicit rejection
	"AnyKeyword": {
		Status: "rejected", Parser: "extracted", SEMA: "rejected", Capability: "rejected", DiagCode: "cap.any", Lowering: "rejected",
		Notes: "Tynel 永久禁止 any 类型逃逸（cap.any）",
	},
	"UnknownKeyword": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "conditional", DiagCode: "cap.unknown-runtime", Lowering: "erased",
		Notes: "Stage 17 S17.1：类型空间与 satisfies 约束完整支持；无界运行时槽位按 cap.unknown-runtime 拒绝",
	},
	"VarKeyword": {
		Status: "rejected", Parser: "extracted", SEMA: "checked", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "var 声明明确拒绝，仅支持块级作用域 const / let",
	},
	"TrueKeyword": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpBool}, Notes: "布尔字面量 true",
	},
	"FalseKeyword": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpBool}, Notes: "布尔字面量 false",
	},
	"NullKeyword": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpNull}, Notes: "空值字面量与类型 null",
	},
	"UndefinedKeyword": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpUndefined}, Notes: "空值字面量与类型 undefined",
	},
	"ThisKeyword": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpParam}, Notes: "类构造器、字段初始化与方法内 this 引用；类外按 cap.unsupported-syntax 拒绝",
	},
	"SuperKeyword": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRRequires: []string{nir.OpCall}, Notes: "派生类构造器 super(...) 与父类方法调用 super.m(...)",
	},
	"BigIntKeyword": {
		Status: "deferred", Parser: "extracted", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.bad-type", Lowering: "rejected",
		Notes: "bigint 标量类型已预留 KindBigInt，尚未实现",
	},
	"SymbolKeyword": {
		Status: "deferred", Parser: "extracted", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.bad-type", Lowering: "rejected",
		Notes: "除内置 Symbol.iterator/asyncIterator/dispose/asyncDispose 协议外，通用 symbol 类型尚未实现",
	},
	"ObjectKeyword": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "conditional", DiagCode: "cap.bad-type", Lowering: "erased",
		Notes: "非原始类型约束 object 在类型空间由 SEMA 支持，运行时值槽位需静态形状对象",
	},
	"AccessorKeyword": {
		Status: "supported", Parser: "extracted", SEMA: "checked", Capability: "allowed", Lowering: "lowered",
		NIRAlternatives: []string{nir.OpCall, nir.OpField, nir.OpSetField, nir.OpGlobal, nir.OpSetGlobal},
		Notes: "Stage 29 S29.2 落地：TS 4.9 auto-accessor（实例/静态/私有 #x/abstract/override 及类表达式）由前端脱糖为隐藏私有 backing 字段与合成 getter/setter，GoFork 与 C99 双后端均支持",
	},
	"DeferKeyword": {
		Status: "deferred", Parser: "passthrough", SEMA: "unhandled", Capability: "rejected", DiagCode: "cap.unsupported-syntax", Lowering: "rejected",
		Notes: "TS 5.9/7.0 `import defer * as ns` 延迟求值导入尚未支持",
	},
	"IntrinsicKeyword": {
		Status: "supported", Parser: "erased", SEMA: "checked", Capability: "erased", Lowering: "erased",
		Notes: "内置字符串变换类型（Uppercase/Lowercase/Capitalize/Uncapitalize）由 SEMA 独立求值",
	},
}
