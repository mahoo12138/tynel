# TypeScript 7.0.2 Grammar Inventory（机器可审计六层覆盖矩阵）

> 本文档由 `go run ./tools/grammar-inventory` 自动生成，严禁手工修改；机器可读真源为 [grammar-inventory-ts702.json](grammar-inventory-ts702.json)。
> 上游语法基线：`microsoft/typescript-go` 标签 `typescript/v7.0.2`（提交 `2bd066d87f5b`，`kind_generated.go` SHA-256 `71938899d16c7326`）
> Schema 版本：`v2`（含细粒度 `GrammarForm` 层、上游语法产生式映射与可执行测试证据）；编译器契约：NIR Schema 6（`tynel-nir/6`），双后端覆盖由 `gofork.FeatureMatrix()` 与 `c99.FeatureMatrix()` 按 `requires` / `alternatives` 依赖关系实时交叉计算。
> **设计原则**：TypeScript 7.0.2 的 351 个 `ast.Kind` 只是上游节点清单，不应成为 Tynel 语法兼容性的最终度量单位；真正可审计的是具体 `GrammarForm`、上下文、语义约束、诊断码、上游语法产生式与双后端执行证据。

## 1. 审计总览

| 统计维度 | 数量 | 说明 |
| --- | ---: | --- |
| 上游 `ast.Kind` 总数 | 351 | `KindUnknown` (0) .. `KindNotEmittedTypeElement` (350) 全量盘点，零遗漏（上游节点清单，非最终度量单位） |
| 语法树 AST 节点（`parse-tree`） | 141 | `KindQualifiedName` .. `KindSourceFile`（15 个上游分组） |
| 词法 Token / 运算符 / 关键字（`token`） | 167 | 含字面量、运算符、赋值、关键字与 Trivia |
| JSDoc 节点（`jsdoc`） | 36 | 编译期擦除，供 `docgen` / `lsp` 消费 |
| 上游内部合成节点（`internal`） | 7 | `SyntaxList`、错误恢复与转换器内部节点 |
| 细粒度 Grammar Form 拆分数 | 110 | 覆盖 44 个多上下文 `ast.Kind`（`60` 项 `supported`、`50` 项受限/拒绝/延期） |
| 上游语法产生式映射数 | 111 | 覆盖 110/110 条 Form（`111` 条规范产生式，AST 核验 `41` 个 `typescript-go` 解析方法） |
| 可执行测试证据绑定数 | 144 | 覆盖 110/110 条 Form（`74` 正向、`53` 负向、`16` C99 差分、`61` 条用例级 subtest 绑定；AST 核验 28 个测试文件 / 49 个测试函数） |

### 1.1 语法树 AST 节点状态分布（141 个 `parse-tree` 节点）

| 状态 | 数量 | 含义 |
| --- | ---: | --- |
| `supported` | 69 | Grammar、SEMA、Capability、Lowering、NIR 与 GoFork 完整打通，无未拆分上下文限制 |
| `partial` | 39 | 多上下文 AST Kind：已拆分为独立 `GrammarForm`，同时包含 `supported` 与显式 `rejected`/`deferred`/`not-targeted` 语法形式 |
| `planned` | 0 | 已识别的真实语法缺口，纳入当前路线图收敛候选 |
| `deferred` | 23 | 技术方向或运行时模型待独立 RFC 评估（如 JSX、Decorators、动态索引/构造器类型） |
| `rejected` | 3 | 明确永久拒绝的安全/静态性红线（`as`、`<T>x`、`x!`） |
| `not-targeted` | 5 | 永久不纳入目标的 JS/CJS 历史语法（`with`、`delete`、`import = require`、`export as namespace`） |
| `internal` | 2 | 上游合成或错误恢复占位节点（`SyntheticExpression`、`MissingDeclaration`） |

## 2. 已审计的真实缺口台账（Planned & Deferred）

### 2.1 Planned 缺口

当前 `planned` 缺口已清零（0 项）。

### 2.2 Deferred 节点（待独立 RFC）

| AST Kind | 分组 | 诊断码 | 说明 |
| --- | --- | --- | --- |
| `BigIntLiteral` | `Core` | `cap.bad-type` | BigInt 字面量 123n 暂未实现，类型枚举已预留 KindBigInt |
| `JsxText` | `Core` | `cap.unsupported-syntax` | JSX 文本节点，随 JSX 延期至独立 RFC |
| `JsxTextAllWhiteSpaces` | `Core` | `cap.unsupported-syntax` | JSX 空白文本节点，随 JSX 延期至独立 RFC |
| `RegularExpressionLiteral` | `Core` | `cap.unsupported-syntax` | 正则字面量 /pat/flags 暂未接入语法层，当前由 @tynel/regex 线性正则引擎提供 |
| `AccessorKeyword` | `Contextual keywords` | `cap.unsupported-syntax` | TS 4.9 auto-accessor `accessor x: T` 尚未支持 |
| `SymbolKeyword` | `Contextual keywords` | `cap.bad-type` | 除内置 Symbol.iterator/asyncIterator/dispose/asyncDispose 协议外，通用 symbol 类型尚未实现 |
| `BigIntKeyword` | `Contextual keywords` | `cap.bad-type` | bigint 标量类型已预留 KindBigInt，尚未实现 |
| `DeferKeyword` | `Contextual keywords` | `cap.unsupported-syntax` | TS 5.9/7.0 `import defer * as ns` 延迟求值导入尚未支持 |
| `Decorator` | `Signature elements` | `cap.unsupported-syntax` | Stage 18 S18.7 评估延期至独立 RFC；类/方法/字段/访问器/参数装饰器均由适配层显式保留并在能力层按 cap.unsupported-syntax 拒绝 |
| `CallSignature` | `TypeMember` | `cap.bad-type` | 可调用对象接口签名 { (x: T): R } 尚未在 typeFromNode 中结构化提取，按不可执行对象类型拒绝（Stage 22 缺口） |
| `ConstructSignature` | `TypeMember` | `cap.bad-type` | 构造器类型签名 { new (...): T } 依赖一等类构造器值模型，当前拒绝（Stage 22/RFC 评估项） |
| `IndexSignature` | `TypeMember` | `cap.bad-type` | 动态索引签名 { [k: string]: V } 与静态对象布局冲突，推荐改用 @tynel/collections 的 Map<K, V> |
| `ConstructorType` | `Type` | `cap.bad-type` | new (...args) => T 构造器函数类型依赖一等类构造器值，当前未支持（Stage 22 缺口） |
| `ImportType` | `Type` | `cap.bad-type` | 内联 import("./mod").Foo 类型语法未在 typeFromNode 建模，推荐使用顶层 import type |
| `ClassExpression` | `Expression` | `cap.unsupported-syntax` | 类表达式 const C = class {} 按 cap.unsupported-syntax 拒绝；一等类值架构评估见 RFC docs/decisions/0009-first-class-classes-rfc.md |
| `MetaProperty` | `Expression` | `cap.unsupported-syntax` | import.meta 与 new.target 元属性尚未定义 Tynel 语义，当前按 cap.unsupported-syntax 拒绝 |
| `DebuggerStatement` | `Element` | `cap.unsupported-syntax` | debugger 语句尚未对接 tynel debug 断点，当前按 cap.unsupported-syntax 拒绝 |
| `JsxElement` | `JSX` | `cap.unsupported-syntax` | JSX/TSX 语法保留给独立 UI/跨端 RFC，当前全量拒绝 |
| `JsxSelfClosingElement` | `JSX` | `cap.unsupported-syntax` | JSX/TSX 自闭合元素，延期至独立 RFC |
| `JsxOpeningElement` | `JSX` | `cap.unsupported-syntax` | JSX/TSX 开始标签，延期至独立 RFC |
| `JsxClosingElement` | `JSX` | `cap.unsupported-syntax` | JSX/TSX 闭合标签，延期至独立 RFC |
| `JsxFragment` | `JSX` | `cap.unsupported-syntax` | JSX/TSX Fragment <>...</>，延期至独立 RFC |
| `JsxOpeningFragment` | `JSX` | `cap.unsupported-syntax` | JSX/TSX Fragment 开始标记，延期至独立 RFC |
| `JsxClosingFragment` | `JSX` | `cap.unsupported-syntax` | JSX/TSX Fragment 闭合标记，延期至独立 RFC |
| `JsxAttribute` | `JSX` | `cap.unsupported-syntax` | JSX/TSX 属性节点，延期至独立 RFC |
| `JsxAttributes` | `JSX` | `cap.unsupported-syntax` | JSX/TSX 属性列表，延期至独立 RFC |
| `JsxSpreadAttribute` | `JSX` | `cap.unsupported-syntax` | JSX/TSX 展开属性 {...props}，延期至独立 RFC |
| `JsxExpression` | `JSX` | `cap.unsupported-syntax` | JSX/TSX 内嵌表达式 {expr}，延期至独立 RFC |
| `JsxNamespacedName` | `JSX` | `cap.unsupported-syntax` | JSX/TSX 命名空间标签 ns:tag，延期至独立 RFC |
| `ImportAttributes` | `Import attributes` | `cap.unsupported-syntax` | Stage 22 S22.0 显式拒绝：适配层保留 ES2025 `with { ... }` / `assert { ... }` 导入属性并在能力层按 cap.unsupported-syntax 报错 |
| `ImportAttribute` | `Import attributes` | `cap.unsupported-syntax` | ImportAttributes 的单个键值项，随 ImportAttributes 按 cap.unsupported-syntax 显式拒绝 |

## 3. 多上下文 AST Kind 的 Grammar Form 细粒度矩阵（44 个 Kind / 110 条 Form）

| AST Kind | Form ID | 上游语法产生式（Production / Parser） | 上下文 | 状态 | 阻塞层 / 诊断码 | GoFork | C99 | 可执行测试证据 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `PlusPlusToken` | `plus-plus.stmt-inc` | `UpdateExpression : ++ Operand \| Operand ++ (Statement / ForUpdate)` (`parseUpdateExpression`) | 独立语句与 for 更新位置的 ++ | `supported` | — | `supported` | `supported` | `TestPrograms/compound-assign` (positive) |
| `PlusPlusToken` | `plus-plus.value-inc` | `UpdateExpression : ++ Operand \| Operand ++ (Value Position)` (`parseUpdateExpression`) | 表达式值位置的 ++ | `rejected` | `capability` (cap.inc-dec) | `unsupported` | `unsupported` | `TestErrors/assign-inc` (negative) |
| `MinusMinusToken` | `minus-minus.stmt-dec` | `UpdateExpression : -- Operand \| Operand -- (Statement / ForUpdate)` (`parseUpdateExpression`) | 独立语句与 for 更新位置的 -- | `supported` | — | `supported` | `supported` | `TestPrograms/compound-assign` (positive) |
| `MinusMinusToken` | `minus-minus.value-dec` | `UpdateExpression : -- Operand \| Operand -- (Value Position)` (`parseUpdateExpression`) | 表达式值位置的 -- | `rejected` | `capability` (cap.inc-dec) | `unsupported` | `unsupported` | `TestErrors/assign-inc` (negative) |
| `ThisKeyword` | `this.class-member` | `PrimaryExpression : this (Class Constructor / Field / Method)` (`parseKeywordExpression`) | 类构造器、字段初始化与方法内 this | `supported` | — | `supported` | `supported` | `TestS73ClassCoreAndNodeDiff` (positive), `TestS223IndependentSemaTypes` (diff-c99) |
| `ThisKeyword` | `this.outside-class` | `PrimaryExpression : this (Standalone Function / Dynamic Receiver)` (`parseKeywordExpression`) | 类外普通函数中的动态 this | `rejected` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors` (negative) |
| `ObjectKeyword` | `object-kw.type-space` | `PredefinedType : object (Type-Space Non-Primitive Constraint)` (`parseKeywordTypeNode`) | 类型空间非原始类型约束 object | `supported` | — | `erased` | `erased` | `TestObjectKeywordTypeSpaceAllowedAndRuntimeRejected/type-space-alias` (positive) |
| `ObjectKeyword` | `object-kw.runtime-slot` | `PredefinedType : object (Unbounded Runtime Value Slot)` (`parseKeywordTypeNode`) | 无静态形状的运行时 object 值槽位 | `rejected` | `capability` (cap.bad-type) | `unsupported` | `unsupported` | `TestObjectKeywordTypeSpaceAllowedAndRuntimeRejected/runtime-param-rejected` (negative) |
| `UnknownKeyword` | `unknown.type-space-and-satisfies` | `PredefinedType : unknown (Type-Space / Satisfies Constraint)` (`parseKeywordTypeNode`) | 类型空间约束与 satisfies unknown | `supported` | — | `erased` | `erased` | `TestUnknownTypeSpaceAllowedAndRuntimeRejected` (positive) |
| `UnknownKeyword` | `unknown.runtime-slot` | `PredefinedType : unknown (Unbounded Runtime Value Slot)` (`parseKeywordTypeNode`) | 无界运行时值槽位（let x: unknown） | `rejected` | `capability` (cap.unknown-runtime) | `unsupported` | `unsupported` | `TestUnknownTypeSpaceAllowedAndRuntimeRejected` (negative) |
| `ComputedPropertyName` | `computed-prop.well-known-symbol` | `ComputedPropertyName : [ AssignmentExpression ] (Well-Known Symbol Protocol)` (`parseComputedPropertyName`) | 内置协议键 [Symbol.iterator/asyncIterator/dispose/asyncDispose] | `supported` | — | `supported` | `supported` | `TestPhase3CIteratorsAndGeneratorsEndToEnd` (positive), `TestS186ExplicitResourceManagement` (positive) |
| `ComputedPropertyName` | `computed-prop.dynamic-key` | `ComputedPropertyName : [ AssignmentExpression ] (Dynamic Key)` (`parseComputedPropertyName`) | 任意动态计算属性名 [expr] | `rejected` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS73ClassSourceAndCapabilityRejects/cap-computed-method` (negative), `TestErrors/object-computed` (negative) |
| `Parameter` | `param.required` | `RequiredParameter : BindingIdentifier TypeAnnotation?` (`parseParameter`) | 普通必填参数 | `supported` | — | `supported` | `supported` | `TestPrograms/add` (positive), `TestS103DifferentialGoForkVsC99Backend/arithmetic_and_recursion` (diff-c99) |
| `Parameter` | `param.optional-default-rest` | `OptionalParameter : BindingIdentifier ? TypeAnnotation? \| BindingIdentifier TypeAnnotation? Initializer` (`parseParameter`); `RestParameter : ... BindingIdentifier TypeAnnotation?` (`parseParameter`) | 非泛型函数的尾部可选、默认与 ...rest 剩余参数 | `supported` | — | `supported` | `supported` | `TestPhase3ADestructuringRestAndAssertionsEndToEnd` (positive), `TestDefaultAndOptionalParametersAreChecked` (positive) |
| `Parameter` | `param.destructured` | `RequiredParameter : BindingPattern TypeAnnotation?` (`parseParameter`) | 对象/数组解构参数 | `supported` | — | `supported` | `supported` | `TestPhase3ADestructuringRestAndAssertionsEndToEnd` (positive) |
| `Parameter` | `param.ctor-property` | `ParameterProperty : AccessibilityModifier? readonly? BindingIdentifierOrPattern TypeAnnotation? Initializer?` (`parseParameter`) | 类构造器参数属性（public/private/protected/readonly） | `supported` | — | `supported` | `supported` | `TestS73ClassCoreAndNodeDiff` (positive) |
| `Parameter` | `param.generic-optional-default-rest` | `CallSignature : TypeParameters ( ParameterList[Optional/Default/Rest] )` (`parseParameter`) | 泛型函数中的可选、默认或剩余参数 | `deferred` | `capability` (cap.unsupported-parameter) | `unsupported` | `unsupported` | `TestErrors/optional-parameter` (negative) |
| `MethodDeclaration` | `method-decl.class-instance` | `ClassElement : MethodDefinition (Instance)` (`parseMethodDeclaration`) | 类实例方法（含重载、abstract、override） | `supported` | — | `supported` | `supported` | `TestS73ClassCoreAndNodeDiff` (positive), `TestS74InheritanceVirtualAndSuperNodeDiff` (positive) |
| `MethodDeclaration` | `method-decl.class-static` | `ClassElement : static MethodDefinition` (`parseMethodDeclaration`) | 类静态方法 | `supported` | — | `supported` | `supported` | `TestS73ClassCoreAndNodeDiff` (positive) |
| `MethodDeclaration` | `method-decl.class-private` | `MethodDefinition : PrivateIdentifier ( UniqueFormalParameters ) { FunctionBody }` (`parseMethodDeclaration`) | 类 #private 私有方法 | `supported` | — | `supported` | `supported` | `TestS202GoForkVsC99Stage17To18Differential` (positive), `TestS202GoForkVsC99Stage17To18Differential` (diff-c99) |
| `MethodDeclaration` | `method-decl.class-generic` | `MethodDeclaration : PropertyName TypeParameters ( ParameterList? ) TypeAnnotation? FunctionBody` (`parseMethodDeclaration`) | 类泛型方法（单态化） | `supported` | — | `supported` | `supported` | `TestGenericsProtocolsAndGenericClassesEndToEnd` (positive) |
| `MethodDeclaration` | `method-decl.class-async` | `AsyncMethod : async PropertyName ( UniqueFormalParameters ) { AsyncFunctionBody }` (`parseMethodDeclaration`) | 类 async 异步方法 | `supported` | — | `supported` | `unsupported` | `TestS81AsyncAwaitBasicAndNested` (positive) |
| `MethodDeclaration` | `method-decl.class-generator` | `GeneratorMethod : * PropertyName ( UniqueFormalParameters ) { GeneratorBody }` (`parseMethodDeclaration`) | 类同步生成器方法 *m() | `supported` | — | `supported` | `supported` | `TestPhase3CIteratorsAndGeneratorsEndToEnd` (positive) |
| `MethodDeclaration` | `method-decl.object-literal` | `PropertyDefinition : MethodDefinition (ObjectLiteral)` (`parseMethodDeclaration`) | 对象字面量方法 { m() {} } | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors` (negative) |
| `GetAccessor` | `get-accessor.class-instance` | `ClassElement : get ClassElementName ( ) { FunctionBody }` (`parseAccessorDeclaration`) | 类实例 getter（get x()） | `supported` | — | `supported` | `supported` | `TestPhase3BAccessorsAndGenericBaseEndToEnd` (positive) |
| `GetAccessor` | `get-accessor.class-static` | `ClassElement : static get ClassElementName ( ) { FunctionBody }` (`parseAccessorDeclaration`) | 类静态 getter（static get x()） | `supported` | — | `supported` | `supported` | `TestPhase3BAccessorsAndGenericBaseEndToEnd` (positive) |
| `GetAccessor` | `get-accessor.class-private` | `ClassElement : get PrivateIdentifier ( ) { FunctionBody }` (`parseAccessorDeclaration`) | 类私有 getter（get #x()） | `supported` | — | `supported` | `supported` | `TestS202GoForkVsC99Stage17To18Differential` (positive), `TestS202GoForkVsC99Stage17To18Differential` (diff-c99) |
| `GetAccessor` | `get-accessor.object-literal` | `PropertyDefinition : get PropertyName ( ) { FunctionBody }` (`parseAccessorDeclaration`) | 对象字面量 getter（{ get x() {} }） | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors` (negative) |
| `SetAccessor` | `set-accessor.class-instance` | `ClassElement : set ClassElementName ( PropertySetParameterList ) { FunctionBody }` (`parseAccessorDeclaration`) | 类实例 setter（set x(v)） | `supported` | — | `supported` | `supported` | `TestPhase3BAccessorsAndGenericBaseEndToEnd` (positive), `TestPhase3BReadonlyGetterWriteRejected` (boundary) |
| `SetAccessor` | `set-accessor.class-static` | `ClassElement : static set ClassElementName ( PropertySetParameterList ) { FunctionBody }` (`parseAccessorDeclaration`) | 类静态 setter（static set x(v)） | `supported` | — | `supported` | `supported` | `TestPhase3BAccessorsAndGenericBaseEndToEnd` (positive) |
| `SetAccessor` | `set-accessor.class-private` | `ClassElement : set PrivateIdentifier ( PropertySetParameterList ) { FunctionBody }` (`parseAccessorDeclaration`) | 类私有 setter（set #x(v)） | `supported` | — | `supported` | `supported` | `TestS202GoForkVsC99Stage17To18Differential` (positive), `TestS202GoForkVsC99Stage17To18Differential` (diff-c99) |
| `SetAccessor` | `set-accessor.object-literal` | `PropertyDefinition : set PropertyName ( PropertySetParameterList ) { FunctionBody }` (`parseAccessorDeclaration`) | 对象字面量 setter（{ set x(v) {} }） | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors` (negative) |
| `TypePredicate` | `type-predicate.param-is` | `TypePredicate : Identifier is Type` (`parseTypeOrTypePredicate`) | 参数类型守卫（x is T） | `supported` | — | `erased` | `erased` | `TestS92TypeGuardsAndNarrowing` (positive) |
| `TypePredicate` | `type-predicate.asserts-param` | `TypePredicate : asserts Identifier (is Type)?` (`parseAssertsTypePredicate`) | 参数断言函数（asserts x / asserts x is T） | `supported` | — | `erased` | `erased` | `TestPhase3ADestructuringRestAndAssertionsEndToEnd` (positive) |
| `TypePredicate` | `type-predicate.asserts-this` | `TypePredicate : asserts this (is Type)? \| this is Type` (`parseThisTypePredicate`) | 接收者类型谓词（asserts this / this is T） | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS92TypeGuardsAndNarrowing` (negative) |
| `TupleType` | `tuple-type.fixed-and-variadic` | `TupleType : [ TupleElementTypes ]` (`parseTupleType`) | 非空定长元组与可变参数元组 [A, ...B] | `supported` | — | `supported` | `supported` | `TestPrograms/array` (positive), `TestS223IndependentSemaTypes` (positive) |
| `TupleType` | `tuple-type.empty` | `TupleType : [ ]` (`parseTupleType`) | 空元组类型 [] | `rejected` | `capability` (cap.bad-type) | `unsupported` | `unsupported` | `TestErrors/tuple-empty` (negative) |
| `TypeOperator` | `type-operator.keyof-readonly` | `TypeOperator : keyof Type \| readonly Type` (`parseTypeOperator`) | keyof T 与 readonly T[]/元组修饰 | `supported` | — | `erased` | `erased` | `TestS93AdvancedTypesAndUtilities` (positive), `TestTypeLevelProgrammingEndToEnd` (positive) |
| `TypeOperator` | `type-operator.unique-symbol` | `TypeOperator : unique symbol` (`parseTypeOperator`) | unique symbol 类型操作符 | `deferred` | `capability` (cap.bad-type) | `unsupported` | `unsupported` | `TestErrors` (negative) |
| `LiteralType` | `literal-type.primitive-and-null` | `LiteralType : StringLiteral \| NumericLiteral \| BooleanLiteral \| NullLiteral` (`parseLiteralTypeNode`) | 字符串、数字、布尔与 null 字面量类型 | `supported` | — | `erased` | `erased` | `TestPrograms/literal-union-typeof` (positive) |
| `LiteralType` | `literal-type.bigint` | `LiteralType : -? BigIntLiteral` (`parseLiteralTypeNode`) | BigInt 字面量类型（如 123n） | `deferred` | `capability` (cap.bad-type) | `unsupported` | `unsupported` | `TestBigIntLiteralTypeRejected/bigint-param-rejected` (negative) |
| `ArrayLiteralExpression` | `array-lit.homogeneous-and-tuple` | `ArrayLiteral : [ ElementList ]` (`parseArrayLiteralExpression`) | 同质数组、定长元组与展开 [...xs] | `supported` | — | `supported` | `supported` | `TestS103DifferentialGoForkVsC99Backend/objects_arrays_strings_unions` (positive), `TestS103DifferentialGoForkVsC99Backend/objects_arrays_strings_unions` (diff-c99), `TestS75ArrayAndTupleSpreadNodeDiff` (positive) |
| `ArrayLiteralExpression` | `array-lit.sparse-elision` | `ArrayLiteral : [ Elision? ElementList , Elision ]` (`parseArrayLiteralExpression`) | 稀疏数组空槽（[1, , 2]） | `rejected` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS75NegativeRejects` (negative) |
| `ObjectLiteralExpression` | `object-lit.static-shorthand-spread` | `ObjectLiteral : { PropertyDefinitionList? } (IdentifierReference \| PropertyName : AssignmentExpression \| ... AssignmentExpression)` (`parseObjectLiteralExpression`) | 静态属性 { a: 1 }、简写属性 { a } 与展开 { ...base } | `supported` | — | `supported` | `supported` | `TestS221ShorthandPropertyAssignment` (positive), `TestS221ShorthandPropertyAssignment` (diff-c99), `TestS75ObjectSpreadNodeDiff` (positive) |
| `ObjectLiteralExpression` | `object-lit.method-or-accessor` | `ObjectLiteral : { MethodDefinition \| get/set Accessor }` (`parseObjectLiteralExpression`) | 对象字面量内联方法或访问器（{ m() {}, get x() {} }） | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors` (negative) |
| `ElementAccessExpression` | `elem-access.array-tuple-optional` | `MemberExpression : MemberExpression [ Expression ] \| OptionalChain : ?. [ Expression ]` (`parseElementAccessExpressionRest`) | 数组索引、元组常量索引与可选索引 ?.[] | `supported` | — | `supported` | `supported` | `TestS103DifferentialGoForkVsC99Backend/objects_arrays_strings_unions` (positive), `TestS103DifferentialGoForkVsC99Backend/objects_arrays_strings_unions` (diff-c99) |
| `ElementAccessExpression` | `elem-access.string-index` | `MemberExpression : StringExpression [ NumericExpression ]` (`parseElementAccessExpressionRest`) | 字符串下标访问（str[i]） | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors` (negative) |
| `FunctionExpression` | `func-expr.standard-and-async` | `FunctionExpression : async? function BindingIdentifier? ( FormalParameters ) { FunctionBody }` (`parseFunctionExpression`) | 普通与 async 函数表达式（含闭包捕获） | `supported` | — | `supported` | `supported` | `TestS103DifferentialGoForkVsC99Backend/first_class_functions_and_closures` (positive), `TestS103DifferentialGoForkVsC99Backend/first_class_functions_and_closures` (diff-c99) |
| `FunctionExpression` | `func-expr.generator` | `GeneratorExpression : async? function * BindingIdentifier? ( FormalParameters ) { GeneratorBody }` (`parseFunctionExpression`) | 生成器函数表达式（function*() {}） | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS185AsyncIteratorRejections` (negative) |
| `PrefixUnaryExpression` | `prefix-unary.value-ops` | `UnaryExpression : (+ \| - \| ~ \| !) UnaryExpression` (`parsePrefixUnaryExpression`) | 值位置一元运算符（!、-、+、~） | `supported` | — | `supported` | `supported` | `TestS103DifferentialGoForkVsC99Backend/arithmetic_and_recursion` (positive), `TestUnaryNumericOperators` (positive) |
| `PrefixUnaryExpression` | `prefix-unary.stmt-inc-dec` | `UpdateExpression : (++ \| --) UnaryExpression (Statement / ForUpdate)` (`parsePrefixUnaryExpression`) | 独立语句与 for 更新位置的 ++x / --x | `supported` | — | `supported` | `supported` | `TestPrograms/compound-assign` (positive) |
| `PrefixUnaryExpression` | `prefix-unary.value-inc-dec` | `UpdateExpression : (++ \| --) UnaryExpression (Value Position)` (`parsePrefixUnaryExpression`) | 表达式值位置的 ++x / --x | `rejected` | `capability` (cap.inc-dec) | `unsupported` | `unsupported` | `TestErrors/assign-inc` (negative) |
| `PostfixUnaryExpression` | `postfix-unary.stmt-inc-dec` | `UpdateExpression : LeftHandSideExpression (++ \| --) (Statement / ForUpdate)` (`parseUpdateExpression`) | 独立语句与 for 更新位置的 x++ / x-- | `supported` | — | `supported` | `supported` | `TestS103DifferentialGoForkVsC99Backend/arithmetic_and_recursion` (positive), `TestS103DifferentialGoForkVsC99Backend/arithmetic_and_recursion` (diff-c99) |
| `PostfixUnaryExpression` | `postfix-unary.value-inc-dec` | `UpdateExpression : LeftHandSideExpression (++ \| --) (Value Position)` (`parseUpdateExpression`) | 表达式值位置的 x++ / x-- | `rejected` | `capability` (cap.inc-dec) | `unsupported` | `unsupported` | `TestErrors/assign-inc` (negative) |
| `YieldExpression` | `yield-expr.value-and-delegate` | `YieldExpression : yield *? AssignmentExpression?` (`parseYieldExpression`) | 同步/异步生成器内的 yield 与 yield* 委托 | `supported` | — | `supported` | `supported` | `TestPhase3CIteratorsAndGeneratorsEndToEnd` (positive) |
| `YieldExpression` | `yield-expr.next-arg` | `YieldExpression : Generator.next(value) Bidirectional Resume` (`parseYieldExpression`) | Generator.next(arg) 双向传参恢复 yield 值 | `deferred` | `capability` (cap.arg-count) | `unsupported` | `unsupported` | `TestS185AsyncIteratorRejections` (negative) |
| `SpreadElement` | `spread.array-tuple-and-call` | `SpreadElement : ... AssignmentExpression (ArrayLiteral / Arguments)` (`parseSpreadElement`) | 数组/元组字面量与普通函数调用点展开 | `supported` | — | `supported` | `supported` | `TestS75ArrayAndTupleSpreadNodeDiff` (positive), `TestS75CallSpreadNodeDiff` (positive) |
| `SpreadElement` | `spread.generic-or-stdlib-call` | `Arguments : ( ... AssignmentExpression ) (Generic / Native Callee)` (`parseSpreadElement`) | 泛型函数或标准库原生调用点展开 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS75NegativeRejects/cap-spread-in-stdlib-call` (negative) |
| `OmittedExpression` | `omitted.array-destructuring-hole` | `ArrayBindingPattern : [ Elision BindingElementList? ]` (`parseArrayBindingElement`) | 数组解构空槽（const [, b] = arr） | `supported` | — | `supported` | `supported` | `TestPhase3ADestructuringRestAndAssertionsEndToEnd` (positive) |
| `OmittedExpression` | `omitted.sparse-array-hole` | `ElementList : Elision AssignmentExpression` (`parseArgumentOrArrayLiteralElement`) | 数组字面量稀疏空槽（[1, , 2]） | `rejected` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS75NegativeRejects` (negative) |
| `SatisfiesExpression` | `satisfies-expr.typed-and-unknown` | `SatisfiesExpression : Expression satisfies Type` (`parseBinaryExpressionRest`) | expr satisfies T（具体类型或 unknown 约束） | `supported` | — | `erased` | `erased` | `TestSatisfiesAndTypeEscapePolicy` (positive) |
| `SatisfiesExpression` | `satisfies-expr.any` | `SatisfiesExpression : Expression satisfies any` (`parseBinaryExpressionRest`) | expr satisfies any | `rejected` | `capability` (cap.any) | `unsupported` | `unsupported` | `TestSatisfiesAndTypeEscapePolicy` (negative) |
| `VariableStatement` | `var-stmt.module-const` | `LexicalDeclaration : const BindingList ; (Module Top-Level)` (`parseVariableStatement`) | 模块顶层 const 声明 | `supported` | — | `supported` | `supported` | `TestModuleConstReadInFunctionAndTDZ` (positive), `TestPrograms/module-const` (positive) |
| `VariableStatement` | `var-stmt.block-const-let-using` | `LexicalDeclaration : (const \| let \| using \| await using) BindingList ; (Block)` (`parseVariableStatement`) | 块级 const / let / using / await using 声明 | `supported` | — | `supported` | `supported` | `TestLocalLetAllowed` (positive), `TestS186ExplicitResourceManagement` (positive) |
| `VariableStatement` | `var-stmt.module-let` | `LexicalDeclaration : let BindingList ; (Module Top-Level)` (`parseVariableStatement`) | 模块顶层可变 let 声明 | `rejected` | `capability` (cap.module-let) | `unsupported` | `unsupported` | `TestModuleLetRejected` (negative), `TestErrors/module-let` (negative) |
| `VariableStatement` | `var-stmt.var-decl` | `VariableStatement : var VariableDeclarationList ;` (`parseVariableStatement`) | 旧式函数作用域 var 声明 | `rejected` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/let-var` (negative) |
| `VariableStatement` | `var-stmt.multi-declarator` | `BindingList : LexicalBinding , LexicalBinding` (`parseVariableStatement`) | 单语句多变量声明（const a = 1, b = 2） | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/for-multi` (negative) |
| `IfStatement` | `if-stmt.function-block` | `IfStatement : if ( Expression ) Statement (else Statement)? (Function / Block)` (`parseIfStatement`) | 函数/块内 if / else 语句 | `supported` | — | `supported` | `supported` | `TestIfAndLocalConst` (positive), `TestS103DifferentialGoForkVsC99Backend/arithmetic_and_recursion` (diff-c99) |
| `IfStatement` | `if-stmt.module-top-level` | `IfStatement : if ( Expression ) Statement (Module Top-Level)` (`parseIfStatement`) | 模块顶层 if 语句 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/module-if` (negative) |
| `DoStatement` | `do-stmt.function-block` | `DoWhileStatement : do Statement while ( Expression ) ; (Function / Block)` (`parseDoStatement`) | 函数/块内 do...while 循环 | `supported` | — | `supported` | `supported` | `TestPrograms/do-while` (positive) |
| `DoStatement` | `do-stmt.module-top-level` | `DoWhileStatement : do Statement while ( Expression ) ; (Module Top-Level)` (`parseDoStatement`) | 模块顶层 do...while 语句 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/do-while-module` (negative) |
| `WhileStatement` | `while-stmt.function-block` | `WhileStatement : while ( Expression ) Statement (Function / Block)` (`parseWhileStatement`) | 函数/块内 while 循环 | `supported` | — | `supported` | `supported` | `TestPrograms/sum` (positive), `TestPrograms/while-cond` (positive) |
| `WhileStatement` | `while-stmt.module-top-level` | `WhileStatement : while ( Expression ) Statement (Module Top-Level)` (`parseWhileStatement`) | 模块顶层 while 语句 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/while-module` (negative) |
| `ForStatement` | `for-stmt.bounded-loop` | `ForStatement : for ( LexicalDeclaration Expression ; Expression? ) Statement` (`parseForOrForInOrForOfStatement`) | 函数内带条件的标准 for (init; cond; update) | `supported` | — | `supported` | `supported` | `TestS103DifferentialGoForkVsC99Backend/arithmetic_and_recursion` (positive), `TestS103DifferentialGoForkVsC99Backend/arithmetic_and_recursion` (diff-c99) |
| `ForStatement` | `for-stmt.omitted-cond` | `ForStatement : for ( LexicalDeclaration? ; ; Expression? ) Statement` (`parseForOrForInOrForOfStatement`) | 省略条件的无限循环 for (;;) | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/for-no-condition` (negative) |
| `ForStatement` | `for-stmt.module-top-level` | `ForStatement : for ( ... ) Statement (Module Top-Level)` (`parseForOrForInOrForOfStatement`) | 模块顶层 for 循环 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/labeled-module` (negative) |
| `ForInStatement` | `for-in.static-object-class` | `ForInOfStatement : for ( ForDeclaration in Expression ) Statement (Static Object/Class)` (`parseForOrForInOrForOfStatement`) | 函数内静态对象/接口/交叉对象/类实例 for...in | `supported` | — | `supported` | `supported` | `TestS187ForInAndDecorators` (positive) |
| `ForInStatement` | `for-in.array` | `ForInOfStatement : for ( ForDeclaration in ArrayExpression ) Statement` (`parseForOrForInOrForOfStatement`) | 数组上的 for...in | `rejected` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS187ForInAndDecorators` (negative) |
| `ForInStatement` | `for-in.module-top-level` | `ForInOfStatement : for ( ForDeclaration in Expression ) Statement (Module Top-Level)` (`parseForOrForInOrForOfStatement`) | 模块顶层 for...in | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS187ForInAndDecorators` (negative) |
| `ForOfStatement` | `for-of.sync-iterable` | `ForInOfStatement : for ( ForDeclaration of AssignmentExpression ) Statement` (`parseForOrForInOrForOfStatement`) | 函数内数组、Generator 与 [Symbol.iterator]() 类 | `supported` | — | `supported` | `supported` | `TestPhase3CIteratorsAndGeneratorsEndToEnd` (positive) |
| `ForOfStatement` | `for-of.async-iterable` | `ForInOfStatement : for await ( ForDeclaration of AssignmentExpression ) Statement` (`parseForOrForInOrForOfStatement`) | async 函数内 for await...of（AsyncGenerator/[Symbol.asyncIterator]()/Promise[]） | `supported` | — | `supported` | `unsupported` | `TestS185AsyncIteratorsAndGeneratorsEndToEnd` (positive) |
| `ForOfStatement` | `for-of.destructured-target` | `ForDeclaration : LetOrConst BindingPattern (in ForOfStatement)` (`parseForOrForInOrForOfStatement`) | 解构循环变量 for (const [k, v] of ...) | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS185AsyncIteratorRejections` (negative) |
| `ForOfStatement` | `for-of.module-top-level` | `ForInOfStatement : for await? ( ForDeclaration of AssignmentExpression ) Statement (Module Top-Level)` (`parseForOrForInOrForOfStatement`) | 模块顶层 for...of | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS185AsyncIteratorRejections` (negative) |
| `SwitchStatement` | `switch-stmt.exhaustive-and-empty-group` | `SwitchStatement : switch ( Expression ) CaseBlock (Exhaustive / Empty Case Group)` (`parseSwitchStatement`) | 判别联合/枚举穷尽检查与空 case 合并 | `supported` | — | `supported` | `supported` | `TestS72BuiltinErrorSubtypesAndSwitch` (positive), `TestS132ExtendedBackendDiffGoForkVsC99` (diff-c99) |
| `SwitchStatement` | `switch-stmt.non-empty-fallthrough` | `CaseClause : case Expression : StatementList (Non-Empty Fallthrough)` (`parseSwitchStatement`) | 非空 case 隐式穿透 | `rejected` | `capability` (cap.switch-fallthrough) | `unsupported` | `unsupported` | `TestErrors/cap-switch-fallthrough` (negative) |
| `LabeledStatement` | `labeled-stmt.loop-or-switch` | `LabelledStatement : LabelIdentifier : (IterationStatement \| SwitchStatement)` (`parseExpressionOrLabeledStatement`) | 循环与 switch 语句标签 | `supported` | — | `supported` | `supported` | `TestS71ErrorsAndUnwinding` (positive), `TestPrograms/labeled-loop` (positive) |
| `LabeledStatement` | `labeled-stmt.block-or-if` | `LabelledStatement : LabelIdentifier : (BlockStatement \| IfStatement)` (`parseExpressionOrLabeledStatement`) | 普通语句块或 if 标签 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/labeled-block` (negative) |
| `ThrowStatement` | `throw-stmt.error-instance` | `ThrowStatement : throw ErrorExpression ;` (`parseThrowStatement`) | 抛出内置 Error 及用户子类实例 | `supported` | — | `supported` | `supported` | `TestS71ErrorsAndUnwinding` (positive), `TestS103DifferentialGoForkVsC99Backend/exceptions_try_catch_finally` (diff-c99) |
| `ThrowStatement` | `throw-stmt.non-error` | `ThrowStatement : throw NonErrorExpression ;` (`parseThrowStatement`) | 抛出非 Error 任意值（string/number/普通对象） | `rejected` | `capability` (cap.throw-non-error) | `unsupported` | `unsupported` | `TestS71CapabilityRejectsNonErrorThrow/throw-string` (negative) |
| `VariableDeclaration` | `var-decl.initialized` | `LexicalBinding : BindingIdentifierOrPattern TypeAnnotation? Initializer` (`parseVariableDeclaration`) | 带初始化表达式的单变量与解构声明 | `supported` | — | `supported` | `supported` | `TestPrograms/let` (positive), `TestPrograms/destructuring` (positive) |
| `VariableDeclaration` | `var-decl.uninitialized-local` | `LexicalBinding : BindingIdentifier TypeAnnotation? (No Initializer)` (`parseVariableDeclaration`) | 未初始化局部变量声明（let x: T;） | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/let-uninitialized` (negative) |
| `VariableDeclarationList` | `var-decl-list.single-and-using` | `BindingList : LexicalBinding \| UsingDeclarationList` (`parseVariableDeclarationList`) | 单声明项 const/let 与多声明项 using/await using | `supported` | — | `supported` | `supported` | `TestS186ExplicitResourceManagement` (positive) |
| `VariableDeclarationList` | `var-decl-list.multi-non-using` | `BindingList : BindingList , LexicalBinding (Non-Using)` (`parseVariableDeclarationList`) | 普通语句或 for 初始化中的多声明项（let a = 1, b = 2） | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/for-multi` (negative) |
| `FunctionDeclaration` | `func-decl.top-level` | `FunctionDeclaration : async? function *? BindingIdentifier TypeParameters? ( FormalParameters ) TypeAnnotation? { FunctionBody } (Module Top-Level)` (`parseFunctionDeclaration`) | 模块顶层具名函数（含泛型、重载、async、function*） | `supported` | — | `supported` | `supported` | `TestS76FunctionAndMethodOverloads` (positive), `TestS103DifferentialGoForkVsC99Backend/arithmetic_and_recursion` (diff-c99) |
| `FunctionDeclaration` | `func-decl.nested` | `HoistableDeclaration : FunctionDeclaration (Nested Block)` (`parseFunctionDeclaration`) | 块内嵌套 function 声明 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestFunctionDeclarationSkeletonRejected` (negative) |
| `ClassDeclaration` | `class-decl.top-level` | `ClassDeclaration : abstract? class BindingIdentifier TypeParameters? ClassHeritage { ClassBody } (Module Top-Level)` (`parseClassDeclaration`) | 模块顶层类声明（含泛型、继承、抽象类、访问器、#private、static 块） | `supported` | — | `supported` | `supported` | `TestS73ClassCoreAndNodeDiff` (positive), `TestS224ExpressionsAndStaticBlocks` (diff-c99) |
| `ClassDeclaration` | `class-decl.local-block` | `Declaration : ClassDeclaration (Local Block)` (`parseClassDeclaration`) | 函数/块内局部 class 声明 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS73ClassSourceAndCapabilityRejects/cap-class-expression` (negative) |
| `EnumDeclaration` | `enum-decl.top-level-deterministic` | `EnumDeclaration : enum BindingIdentifier { EnumBody? } (Top-Level Deterministic)` (`parseEnumDeclaration`) | 顶层确定性数字/字符串 enum | `supported` | — | `supported` | `supported` | `TestS76EnumNumericAndString` (positive) |
| `EnumDeclaration` | `enum-decl.const-or-computed` | `EnumDeclaration : const? enum BindingIdentifier { ComputedEnumMember }` (`parseEnumDeclaration`) | const enum、运行时计算成员或数字反向映射 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS76NegativeRejects/cap-const-enum` (negative), `TestS76NegativeRejects/cap-computed-enum-member` (negative) |
| `EnumDeclaration` | `enum-decl.local-block` | `Statement : EnumDeclaration (Local Block)` (`parseEnumDeclaration`) | 函数/块内局部 enum 声明 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS76NegativeRejects/cap-enum-as-runtime-value` (negative) |
| `ModuleDeclaration` | `module-decl.namespace-and-ambient-types` | `NamespaceDeclaration : namespace IdentifierPath { NamespaceBody } \| AmbientTypeModuleDeclaration` (`parseModuleDeclaration`) | namespace 与纯类型 declare module/global/namespace | `supported` | — | `supported` | `supported` | `TestS183SingleFileNamespace` (positive) |
| `ModuleDeclaration` | `module-decl.ambient-value` | `AmbientModuleDeclaration : declare (namespace \| module) ... (Non-.d.ts Value)` (`parseModuleDeclaration`) | 非 .d.ts 文件中的 declare namespace/module 环境值声明 | `rejected` | `capability` (cap.unsupported-declaration) | `unsupported` | `unsupported` | `TestS183NamespaceNegativeRejects/ambient-namespace-value` (negative) |
| `ImportDeclaration` | `import-decl.esm-and-type` | `ImportDeclaration : import type? ImportClause FromClause ; \| import ModuleSpecifier ;` (`parseImportDeclarationOrImportEqualsDeclaration`) | 相对 .ts/.d.ts、@tynel/* 与本地包的命名/默认/命名空间/类型/副作用导入 | `supported` | — | `supported` | `supported` | `TestS76DefaultExportAndExportStar` (positive) |
| `ImportDeclaration` | `import-decl.ambient-dts-value` | `ImportDeclaration : import ValueBinding from AmbientDtsModule ;` (`parseImportDeclarationOrImportEqualsDeclaration`) | 从 .d.ts 声明文件导入运行时值 | `rejected` | `capability` (cap.ambient-value-import) | `unsupported` | `unsupported` | `TestAmbientDtsTypeOnlyAllowedAndValueImportRejected` (negative) |
| `NamespaceImport` | `namespace-import.static-member` | `NameSpaceImport : * as ImportedBinding (Static Member Resolution)` (`parseNamespaceImport`) | import * as ns 的静态成员访问（ns.member） | `supported` | — | `supported` | `supported` | `TestPrograms/stdlib-namespace-usage` (positive) |
| `NamespaceImport` | `namespace-import.first-class-value` | `NameSpaceImport : * as ImportedBinding (First-Class Runtime Object)` (`parseNamespaceImport`) | 命名空间标识符作为一等运行时对象传递 | `rejected` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestErrors/cap-namespace-value` (negative) |
| `ExportAssignment` | `export-assign.esm-default` | `ExportDeclaration : export default AssignmentExpression ;` (`parseExportAssignment`) | ESM 默认导出（export default expr） | `supported` | — | `supported` | `supported` | `TestS76DefaultExportAndExportStar` (positive) |
| `ExportAssignment` | `export-assign.cjs-equals` | `ExportAssignment : export = Expression ;` (`parseExportAssignment`) | CommonJS 导出赋值（export = expr） | `not-targeted` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS76NegativeRejects` (negative) |
| `EnumMember` | `enum-member.deterministic` | `EnumMember : PropertyName ( = ConstantLiteralExpression )?` (`parseEnumMember`) | 确定性数字/字符串字面量枚举成员 | `supported` | — | `supported` | `supported` | `TestS76EnumNumericAndString` (positive) |
| `EnumMember` | `enum-member.computed` | `EnumMember : PropertyName = ComputedExpression` (`parseEnumMember`) | 运行时计算表达式初始化的枚举成员 | `deferred` | `capability` (cap.unsupported-syntax) | `unsupported` | `unsupported` | `TestS76NegativeRejects/cap-computed-enum-member` (negative) |

## 4. 完整语法树 AST 节点六层覆盖矩阵（141 项）

| ID | AST Node | 分组 | 状态 | Parser | SEMA | Capability | Lowering | NIR | GoFork | C99 | 边界说明 |
| ---: | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 167 | `QualifiedName` | Names | `supported` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | 命名空间限定类型名（如 A.B.T）由前端解析并在类型空间展开；非命名空间限定值路径按语义规则处理 |
| 168 | `ComputedPropertyName` | Names | `partial` | `extracted` | `checked` | `conditional (cap.unsupported-syntax)` | `lowered` | `call` | `supported` | `supported` | 仅支持内置协议键 [Symbol.iterator]、[Symbol.asyncIterator]、[Symbol.dispose]、[Symbol.asyncDispose]；任意动态计算属性名在适配层/能力层拒绝 |
| 169 | `TypeParameter` | Signature elements | `supported` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | 支持泛型函数/接口/别名/类/方法的类型参数、extends 约束、默认类型参数与 in/out 型变标注，单态化后在 NIR 擦除 |
| 170 | `Parameter` | Signature elements | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `param` | `supported` | `supported` | 支持必填参数、尾部可选参数、默认参数、尾部剩余参数 ...args、参数解构与构造器参数属性；泛型函数可选/默认/剩余参数按 cap.unsupported-parameter 拒绝 |
| 171 | `Decorator` | Signature elements | `deferred` | `extracted` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | Stage 18 S18.7 评估延期至独立 RFC；类/方法/字段/访问器/参数装饰器均由适配层显式保留并在能力层按 cap.unsupported-syntax 拒绝 |
| 172 | `PropertySignature` | TypeMember | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 接口与对象字面量类型中的属性签名（含 readonly 与可选 ?）由 SEMA 与类型表校验，编译期擦除 |
| 173 | `PropertyDeclaration` | TypeMember | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `field`, `setField`, `global`, `setGlobal` … | `supported` | `supported` | 支持类实例字段、静态字段、readonly、private/protected/public 及 #private 私有字段 |
| 174 | `MethodSignature` | TypeMember | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 接口/对象类型中的方法签名按函数属性类型进入 SEMA 与类型表，编译期擦除 |
| 175 | `MethodDeclaration` | TypeMember | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `call`, `func`, `object`, `function` | `supported` | `supported` | 支持实例/静态方法、泛型方法、重载、abstract/override、async、生成器方法及 #private 私有方法；对象字面量方法仍拒绝 |
| 176 | `ClassStaticBlockDeclaration` | TypeMember | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `setGlobal`, `call`, `object` | `supported` | `supported` | ES2022 class static { ... } 按类声明顺序并入模块 __init 静态初始化链，支持 #private 静态成员与局部控制流（S22.4 已完成） |
| 177 | `Constructor` | TypeMember | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `alloc`, `call`, `setField`, `object` | `supported` | `supported` | 支持类构造器、参数属性、派生类 super(...) 调用与 Error 子类构造器 |
| 178 | `GetAccessor` | TypeMember | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `call`, `object` | `supported` | `supported` | 支持类实例/静态 getter 及私有 get #x()；对象字面量 getter 仍按 cap.unsupported-syntax 拒绝 |
| 179 | `SetAccessor` | TypeMember | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `call`, `object` | `supported` | `supported` | 支持类实例/静态 setter 及私有 set #x(v)；无 setter 的只读访问器写入报 cap.assign-immutable |
| 180 | `CallSignature` | TypeMember | `deferred` | `passthrough` | `unhandled` | `rejected (cap.bad-type)` | `rejected` | — | `unsupported` | `unsupported` | 可调用对象接口签名 { (x: T): R } 尚未在 typeFromNode 中结构化提取，按不可执行对象类型拒绝（Stage 22 缺口） |
| 181 | `ConstructSignature` | TypeMember | `deferred` | `passthrough` | `unhandled` | `rejected (cap.bad-type)` | `rejected` | — | `unsupported` | `unsupported` | 构造器类型签名 { new (...): T } 依赖一等类构造器值模型，当前拒绝（Stage 22/RFC 评估项） |
| 182 | `IndexSignature` | TypeMember | `deferred` | `passthrough` | `unhandled` | `rejected (cap.bad-type)` | `rejected` | — | `unsupported` | `unsupported` | 动态索引签名 { [k: string]: V } 与静态对象布局冲突，推荐改用 @tynel/collections 的 Map<K, V> |
| 183 | `TypePredicate` | Type | `partial` | `extracted` | `checked` | `conditional (cap.unsupported-syntax)` | `erased` | `erased` | `erased` | `erased` | 支持 x is T、asserts x 与 asserts x is T；asserts this 按 cap.unsupported-syntax 拒绝 |
| 184 | `TypeReference` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 支持命名类型、泛型实例化、递归类型表引用与标准工具类型 |
| 185 | `FunctionType` | Type | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `function` | `supported` | `supported` | 一等函数类型 (a: T) => R，NIR 映射为 TypeKindFunction |
| 186 | `ConstructorType` | Type | `deferred` | `passthrough` | `unhandled` | `rejected (cap.bad-type)` | `rejected` | — | `unsupported` | `unsupported` | new (...args) => T 构造器函数类型依赖一等类构造器值，当前未支持（Stage 22 缺口） |
| 187 | `TypeQuery` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | Stage 22 S22.3 落地：typeFromNode 显式解析 typeof x（含常量、函数、跨模块导出与 keyof/ReturnType 等组合），编译期擦除 |
| 188 | `TypeLiteral` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `object` | `supported` | `supported` | 内联静态对象类型 { a: number; b?: string } |
| 189 | `ArrayType` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `array` | `supported` | `supported` | 同质数组类型 T[] |
| 190 | `TupleType` | Type | `partial` | `extracted` | `checked` | `erased` | `erased` | `tuple` | `supported` | `supported` | 定长元组与可变参数元组 [A, ...B]；空元组 [] 按 cap.bad-type 拒绝 |
| 191 | `OptionalType` | Type | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `tuple` | `supported` | `supported` | Stage 22 S22.3 落地：元组可选位置 [number, string?] 映射为 T \| undefined 并在省略尾部元素时由 Lowering 自动补齐 undefined（零 NIR 扩展） |
| 192 | `RestType` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 可变参数元组中的 ...T 展开类型元素，由 SEMA 编译期展平 |
| 193 | `UnionType` | Type | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `union` | `supported` | `supported` | 多成员联合、可空联合与判别联合，NIR 映射为带标签 TypeKindUnion |
| 194 | `IntersectionType` | Type | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `object` | `supported` | `supported` | 静态对象交叉类型 A & B 在 SEMA/Lower 展平为静态对象，冲突属性报 sema.intersection-conflict |
| 195 | `ConditionalType` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 支持 T extends U ? X : Y、联合分布求值、递归条件类型与步数预算（10,000 步） |
| 196 | `InferType` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 支持条件类型与模板字面量中的 infer 模式匹配及型变感知合并（S21-C 加固） |
| 197 | `ParenthesizedType` | Type | `supported` | `erased` | `type-erased` | `erased` | `erased` | `erased` | `erased` | `erased` | 类型分组括号 (T) 在 typeFromNode 中直接解包 |
| 198 | `ThisType` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | Stage 22 S22.3 落地：typeFromNode 显式解析类/接口多态 this 类型注解，支持继承链与链式方法调用 |
| 199 | `TypeOperator` | Type | `partial` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 支持 keyof T 与 readonly T[]/元组修饰；unique symbol 尚未支持 |
| 200 | `IndexedAccessType` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 支持 T[K] 对象/数组/元组/键联合索引访问类型编译期求值 |
| 201 | `MappedType` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 支持 { [K in keyof T]: ... }、±readonly/±? 与 Key Remapping as |
| 202 | `LiteralType` | Type | `partial` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 支持字符串、数字、布尔与 null 字面量类型；BigInt 字面量类型未支持 |
| 203 | `NamedTupleMember` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `tuple` | `supported` | `supported` | Stage 22 S22.3 落地：typeFromNode 显式解包具名元组标签（含 [x: T]、可选 [y?: U] 与定长展开 [...tail: V]），编译期擦除标签 |
| 204 | `TemplateLiteralType` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 支持模板字面量类型与内置字符串变换，笛卡尔积上限 128 |
| 205 | `TemplateLiteralTypeSpan` | Type | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | TemplateLiteralType 的插值片段子节点 |
| 206 | `ImportType` | Type | `deferred` | `passthrough` | `unhandled` | `rejected (cap.bad-type)` | `rejected` | — | `unsupported` | `unsupported` | 内联 import("./mod").Foo 类型语法未在 typeFromNode 建模，推荐使用顶层 import type |
| 207 | `ObjectBindingPattern` | Binding patterns | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `let`, `field`, `object`, `object` | `supported` | `supported` | 支持变量与参数对象解构（含重命名、默认值与 ...rest 剩余对象构造） |
| 208 | `ArrayBindingPattern` | Binding patterns | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `let`, `index`, `array`, `array` … | `supported` | `supported` | 支持数组与元组解构（含空槽跳过、默认值与 ...rest 剩余切片） |
| 209 | `BindingElement` | Binding patterns | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `let` | `supported` | `supported` | 对象/数组解构中的单个绑定项 |
| 210 | `ArrayLiteralExpression` | Expression | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `array`, `tuple`, `array`, `tuple` | `supported` | `supported` | 支持同质数组、定长元组及展开 [...xs]；稀疏空槽 [1,,2] 按 cap.unsupported-syntax 拒绝 |
| 211 | `ObjectLiteralExpression` | Expression | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `object`, `object` | `supported` | `supported` | 支持静态属性 name: value、简写属性 { x }（Stage 22 S22.1a）与对象展开 {...a}；字面量方法与字面量访问器仍拒绝 |
| 212 | `PropertyAccessExpression` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `field`, `strlen`, `len`, `select` | `supported` | `supported` | 支持对象/类/私有字段/Error/枚举/命名空间属性、string/array.length 与可选链 ?. |
| 213 | `ElementAccessExpression` | Expression | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `index`, `setIndex`, `select` | `supported` | `supported` | 支持数组索引读写（越界退出码 6）、元组常量索引与可选索引 ?.[]；字符串索引 s[i] 仍拒绝 |
| 214 | `CallExpression` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `call`, `invoke`, `native`, `print` … | `supported` | `limited` | 支持直接调用、泛型调用、闭包间接调用、方法/super/可选调用 ?.()、console.log、Promise 组合器与 @tynel/* 原生调用 |
| 215 | `NewExpression` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `alloc`, `call`, `newError`, `object` … | `supported` | `supported` | 支持用户类/泛型类/Error 子类及内置 Error/TypeError/RangeError/SyntaxError/ReferenceError 构造 |
| 216 | `TaggedTemplateExpression` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `call`, `array`, `array` | `supported` | `supported` | 标签模板 tag`...${x}...` 按静态 cooked string[] 与插值实参降低为函数/方法调用，支持 TemplateStringsArray（S22.4 已完成） |
| 217 | `TypeAssertionExpression` | Expression | `rejected` | `passthrough` | `rejected` | `rejected (cap.type-escape)` | `rejected` | — | `unsupported` | `unsupported` | 尖括号类型断言 <T>x 永久按 cap.type-escape 拒绝，保持零不安全类型逃逸红线 |
| 218 | `ParenthesizedExpression` | Expression | `supported` | `erased` | `passthrough` | `erased` | `erased` | `erased` | `erased` | `erased` | 括号表达式在适配层 bodyNode 中直接解包，不占骨架层级 |
| 219 | `FunctionExpression` | Expression | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `func`, `closure`, `function` | `supported` | `supported` | 支持匿名/async 函数表达式与词法闭包捕获；生成器函数表达式 function*(){} 按 cap.unsupported-syntax 拒绝 |
| 220 | `ArrowFunction` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `func`, `closure`, `function` | `supported` | `supported` | 支持表达式体、块体、void、async 箭头函数与可变 let 堆装箱闭包捕获 |
| 221 | `DeleteExpression` | Expression | `not-targeted` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | delete obj.prop 破坏静态对象形状契约，不纳入 Tynel 语言目标 |
| 222 | `TypeOfExpression` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `is`, `string` | `supported` | `supported` | 支持静态类型与联合缩窄上的 typeof 表达式（含 switch (typeof x)） |
| 223 | `VoidExpression` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `discard`, `undefined` | `supported` | `supported` | 一元 void expr 对操作数求值并丢弃结果，产生 undefined（联合/typeof/void return）（S22.4 已完成） |
| 224 | `AwaitExpression` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `await`, `promise` | `supported` | `unsupported` | 支持 async 函数/方法/箭头函数/异步生成器及模块顶层 await；C99 后端构建前显式拒绝 |
| 225 | `PrefixUnaryExpression` | Expression | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `unary`, `not`, `binary`, `set` | `supported` | `supported` | 支持 !、-、+、~，以及独立语句/for 更新位置的 ++/--；值位置 ++/-- 按 cap.inc-dec 拒绝 |
| 226 | `PostfixUnaryExpression` | Expression | `partial` | `extracted` | `checked` | `conditional (cap.inc-dec)` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 仅支持独立语句与 for 更新位置的 x++/x--；表达式值位置按 cap.inc-dec 拒绝 |
| 227 | `BinaryExpression` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `concat`, `compare`, `short` … | `supported` | `supported` | 支持算术/位运算/比较/短路/??/in/instanceof、独立赋值及逻辑复合赋值（\|\|=、&&=、??=）；**、**=、==、!=、逗号运算符与值位置赋值见对应运算符 Token 条目 |
| 228 | `ConditionalExpression` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `select` | `supported` | `supported` | 三元条件表达式 cond ? a : b，未选中分支不求值 |
| 229 | `TemplateExpression` | Expression | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `concat`, `string`, `toString` | `supported` | `limited` | 模板字符串插值，GoFork 全支持；纯字符串插值在 C99 可用，含非字符串插值生成 OpToString 在 C99 后端显式拒绝 |
| 230 | `YieldExpression` | Expression | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `object`, `setField`, `while` | `supported` | `supported` | 支持同步/异步生成器内的 yield 与 yield* 委托；Generator.next(arg) 双向传参仍按 cap.arg-count 拒绝 |
| 231 | `SpreadElement` | Expression | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `array`, `tuple`, `call` | `supported` | `supported` | 支持数组字面量、元组字面量与普通函数调用点展开；泛型函数/标准库原生调用点展开仍拒绝 |
| 232 | `ClassExpression` | Expression | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | 类表达式 const C = class {} 按 cap.unsupported-syntax 拒绝；一等类值架构评估见 RFC docs/decisions/0009-first-class-classes-rfc.md |
| 233 | `OmittedExpression` | Expression | `partial` | `extracted` | `passthrough` | `conditional (cap.unsupported-syntax)` | `lowered` | — | `supported` | `supported` | 数组解构空槽 [, b] 已支持；数组字面量稀疏空槽 [1, , 2] 按 cap.unsupported-syntax 拒绝 |
| 234 | `ExpressionWithTypeArguments` | Expression | `supported` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | 用于类 extends Base<T> 与 implements Iface<T> 继承子句 |
| 235 | `AsExpression` | Expression | `rejected` | `passthrough` | `rejected` | `rejected (cap.type-escape)` | `rejected` | — | `unsupported` | `unsupported` | x as T 类型断言永久按 cap.type-escape 拒绝（保持零不安全类型逃逸红线） |
| 236 | `NonNullExpression` | Expression | `rejected` | `passthrough` | `rejected` | `rejected (cap.type-escape)` | `rejected` | — | `unsupported` | `unsupported` | 非空断言 x! 永久按 cap.type-escape 拒绝，请改用控制流缩窄或 ?? |
| 237 | `MetaProperty` | Expression | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | import.meta 与 new.target 元属性尚未定义 Tynel 语义，当前按 cap.unsupported-syntax 拒绝 |
| 238 | `SyntheticExpression` | Expression | `internal` | `internal` | `n/a` | `n/a` | `n/a` | — | `n/a` | `n/a` | 上游 Checker 内部合成表达式，不出现在源码解析树中 |
| 239 | `SatisfiesExpression` | Expression | `partial` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | Stage 17 S17.1 落地：SEMA 独立约束校验，保留原精确类型，NIR 零开销擦除；satisfies any 报 cap.any |
| 240 | `TemplateSpan` | Misc | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `concat` | `supported` | `supported` | TemplateExpression 中的 ${expr}tail 子节点 |
| 241 | `SemicolonClassElement` | Misc | `supported` | `erased` | `n/a` | `erased` | `erased` | `erased` | `erased` | `erased` | 类体内的多余空分号成员在 declareClass 中安全忽略 |
| 242 | `Block` | Element | `supported` | `extracted` | `checked` | `allowed` | `lowered` | — | `supported` | `supported` | 词法作用域语句块（含块级 using/await using LIFO 释放） |
| 243 | `EmptyStatement` | Element | `supported` | `extracted` | `passthrough` | `allowed` | `erased` | `erased` | `erased` | `erased` | Stage 22 S22.1b 落地：顶层、块内及循环体中的独立空语句 `;` 作为无操作在 Lowering 阶段安全擦除 |
| 244 | `VariableStatement` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `let`, `setGlobal` | `supported` | `supported` | 支持模块级 const、块内 const/let/using/await using；模块级 let 报 cap.module-let，var 报 cap.unsupported-syntax，单语句多声明仍拒绝 |
| 245 | `ExpressionStatement` | Element | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `discard`, `set`, `setField`, `setIndex` … | `supported` | `supported` | 支持副作用调用、独立赋值/复合赋值/自增自减与丢弃结果表达式 |
| 246 | `IfStatement` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `if` | `supported` | `supported` | 支持函数/块内 if/else 与完整流敏感类型缩窄；模块顶层 if 仍按 cap.unsupported-syntax 拒绝 |
| 247 | `DoStatement` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `while`, `if`, `break` | `supported` | `supported` | 支持函数内 do...while 与必然赋值分析；模块顶层拒绝 |
| 248 | `WhileStatement` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `while` | `supported` | `supported` | 支持函数内 while 与循环不变式缩窄失效；模块顶层拒绝 |
| 249 | `ForStatement` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `while`, `let`, `set` | `supported` | `supported` | 支持经典 for (let i = ...; cond; update)；省略条件无限循环 for(;;) 与模块顶层 for 仍拒绝 |
| 250 | `ForInStatement` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `while`, `array`, `index`, `string` | `supported` | `supported` | Stage 18 S18.7 落地：支持静态对象/接口/交叉对象/类实例键枚举（跳过 #private）；数组与模块级 for...in 拒绝 |
| 251 | `ForOfStatement` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `while`, `index`, `call` | `supported` | `supported` | 支持数组、Generator、[Symbol.iterator]() 类及 for await...of（AsyncGenerator/[Symbol.asyncIterator]()/Promise[]）；模块级与解构循环变量仍拒绝 |
| 252 | `ContinueStatement` | Element | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `continue` | `supported` | `supported` | 支持普通与带标签 continue（含穿透 try/finally 与 using 释放） |
| 253 | `BreakStatement` | Element | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `break` | `supported` | `supported` | 支持循环/switch 与带标签 break（含穿透 try/finally 与 using 释放） |
| 254 | `ReturnStatement` | Element | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `return` | `supported` | `supported` | 支持带值与 void return，含 try/finally 与 using 清理穿透 |
| 255 | `WithStatement` | Element | `not-targeted` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JavaScript 非严格模式 with 语句永久不纳入目标 |
| 256 | `SwitchStatement` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `if`, `compare`, `while`, `break` | `supported` | `supported` | 支持判别联合与枚举穷尽性检查、空 case 合并；非空穿透按 cap.switch-fallthrough 拒绝 |
| 257 | `LabeledStatement` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `while`, `break`, `continue` | `supported` | `supported` | 支持循环与 switch 标签；普通语句块与 if 标签按 cap.unsupported-syntax 拒绝 |
| 258 | `ThrowStatement` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `throw`, `error` | `supported` | `supported` | 支持抛出 Error 及内置/用户子类，未捕获退出码 8；throw 非 Error 值按 cap.throw-non-error 拒绝 |
| 259 | `TryStatement` | Element | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `try`, `error` | `supported` | `supported` | 支持 try/catch、try/finally 与 try/catch/finally（含跨闭包/跨模块/异步栈展开） |
| 260 | `DebuggerStatement` | Element | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | debugger 语句尚未对接 tynel debug 断点，当前按 cap.unsupported-syntax 拒绝 |
| 261 | `VariableDeclaration` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `let`, `setGlobal` | `supported` | `supported` | 支持单变量初始化与对象/数组/元组解构；未初始化局部变量在能力层拒绝 |
| 262 | `VariableDeclarationList` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | — | `supported` | `supported` | 区分 const、let、var、using 与 await using；普通语句一次仅支持一个声明（using 支持多声明 LIFO） |
| 263 | `FunctionDeclaration` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `call`, `return` | `supported` | `supported` | 支持顶层具名函数、泛型函数、重载、async 与 function*/async function*；嵌套函数声明仍拒绝（请改用箭头函数/函数表达式） |
| 264 | `ClassDeclaration` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `alloc`, `object`, `call`, `object` | `supported` | `supported` | 支持顶层类、泛型类、继承、抽象类、访问器、私有成员与 Error 子类；局部类声明按 cap.unsupported-syntax 拒绝 |
| 265 | `InterfaceDeclaration` | Element | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 支持结构接口、泛型接口、递归接口与继承合并，编译期擦除 |
| 266 | `TypeAliasDeclaration` | Element | `supported` | `extracted` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 支持类型别名、泛型别名与全部高级类型级计算，编译期擦除 |
| 267 | `EnumDeclaration` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `number`, `string` | `supported` | `supported` | 支持顶层确定性数字/字符串 enum；const enum、计算成员、反向映射与局部 enum 拒绝 |
| 268 | `ModuleDeclaration` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | — | `supported` | `supported` | Stage 18 S18.3 落地：支持 namespace（含嵌套与同名合并，$ns$ 确定性降级）及纯类型 declare module/global/namespace；非 .d.ts 环境值声明拒绝 |
| 269 | `ModuleBlock` | Element | `supported` | `extracted` | `checked` | `allowed` | `lowered` | — | `supported` | `supported` | namespace 与 declare module 的主体容器 |
| 270 | `CaseBlock` | Element | `supported` | `extracted` | `checked` | `allowed` | `lowered` | — | `supported` | `supported` | SwitchStatement 的分支列表容器 |
| 271 | `NamespaceExportDeclaration` | Element | `not-targeted` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | UMD 全局导出 `export as namespace Foo` 属于浏览器脚本全局形态，不纳入目标 |
| 272 | `ImportEqualsDeclaration` | Element | `not-targeted` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | CommonJS `import x = require(...)` 与旧式命名空间别名不纳入目标，请使用 ESM import |
| 273 | `ImportDeclaration` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | — | `supported` | `supported` | 支持相对 .ts/.d.ts、@tynel/* 与本地包的命名/默认/命名空间/类型/副作用导入；从 .d.ts 导入值按 cap.ambient-value-import 拒绝 |
| 274 | `ImportClause` | Element | `supported` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | ImportDeclaration 的默认/命名/命名空间绑定子句 |
| 275 | `NamespaceImport` | Element | `partial` | `extracted` | `checked` | `allowed` | `lowered` | — | `supported` | `supported` | 支持 import * as ns from ... 并通过 ns.member 静态解析；命名空间不能作为一等运行时对象传递 |
| 276 | `NamedImports` | Element | `supported` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | 具名导入列表 { a, b as c } |
| 277 | `ImportSpecifier` | Element | `supported` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | 单个具名导入项（含内联 type 修饰符） |
| 278 | `ExportAssignment` | Element | `partial` | `extracted` | `checked` | `conditional (cap.unsupported-syntax)` | `lowered` | — | `supported` | `supported` | 支持 ESM export default expr；CommonJS export = expr 按 cap.unsupported-syntax 拒绝 |
| 279 | `ExportDeclaration` | Element | `supported` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | 支持具名导出、具名再导出、export type、export * from 与 export * as ns from（Stage 22 S22.1c，含冲突检测） |
| 280 | `NamedExports` | Element | `supported` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | 具名导出列表 { a, b as c } |
| 281 | `NamespaceExport` | Element | `supported` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | Stage 22 S22.1c 落地：聚合命名空间再导出 `export * as ns from "./m.ts"`（含 @tynel/* 标准库再导出与 import * as barrel 链式访问） |
| 282 | `ExportSpecifier` | Element | `supported` | `extracted` | `checked` | `allowed` | `erased` | `erased` | `erased` | `erased` | 单个具名导出项（含内联 type 修饰符） |
| 283 | `MissingDeclaration` | Element | `internal` | `internal` | `n/a` | `n/a` | `n/a` | — | `n/a` | `n/a` | 上游语法错误恢复占位节点，语法阶段已报源码错误 |
| 284 | `ExternalModuleReference` | Module references | `not-targeted` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | 仅用于 CommonJS import x = require("...")，不纳入目标 |
| 285 | `JsxElement` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX 语法保留给独立 UI/跨端 RFC，当前全量拒绝 |
| 286 | `JsxSelfClosingElement` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX 自闭合元素，延期至独立 RFC |
| 287 | `JsxOpeningElement` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX 开始标签，延期至独立 RFC |
| 288 | `JsxClosingElement` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX 闭合标签，延期至独立 RFC |
| 289 | `JsxFragment` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX Fragment <>...</>，延期至独立 RFC |
| 290 | `JsxOpeningFragment` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX Fragment 开始标记，延期至独立 RFC |
| 291 | `JsxClosingFragment` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX Fragment 闭合标记，延期至独立 RFC |
| 292 | `JsxAttribute` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX 属性节点，延期至独立 RFC |
| 293 | `JsxAttributes` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX 属性列表，延期至独立 RFC |
| 294 | `JsxSpreadAttribute` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX 展开属性 {...props}，延期至独立 RFC |
| 295 | `JsxExpression` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX 内嵌表达式 {expr}，延期至独立 RFC |
| 296 | `JsxNamespacedName` | JSX | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX/TSX 命名空间标签 ns:tag，延期至独立 RFC |
| 297 | `CaseClause` | Clauses | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `if`, `compare` | `supported` | `supported` | switch case 分支子句 |
| 298 | `DefaultClause` | Clauses | `supported` | `extracted` | `checked` | `allowed` | `lowered` | — | `supported` | `supported` | switch default 分支子句 |
| 299 | `HeritageClause` | Clauses | `supported` | `extracted` | `checked` | `allowed` | `lowered` | — | `supported` | `supported` | 类 extends 单继承与 implements 接口约束子句 |
| 300 | `CatchClause` | Clauses | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `try`, `error` | `supported` | `supported` | try/catch 的 catch 子句（含可选绑定变量） |
| 301 | `ImportAttributes` | Import attributes | `deferred` | `extracted` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | Stage 22 S22.0 显式拒绝：适配层保留 ES2025 `with { ... }` / `assert { ... }` 导入属性并在能力层按 cap.unsupported-syntax 报错 |
| 302 | `ImportAttribute` | Import attributes | `deferred` | `extracted` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | ImportAttributes 的单个键值项，随 ImportAttributes 按 cap.unsupported-syntax 显式拒绝 |
| 303 | `PropertyAssignment` | Property assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `object`, `object` | `supported` | `supported` | 对象字面量 name: value 字段初始化 |
| 304 | `ShorthandPropertyAssignment` | Property assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `object`, `object` | `supported` | `supported` | Stage 22 S22.1a 落地：对象字面量简写属性 `{ x, y }`（含跨模块符号绑定、对象展开与判别联合上下文） |
| 305 | `SpreadAssignment` | Property assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `object`, `field`, `object` | `supported` | `supported` | 对象字面量属性展开 {...a, ...b} |
| 306 | `EnumMember` | Enum | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `number`, `string` | `supported` | `supported` | 确定性数字/字符串枚举成员；运行时计算成员按 cap.unsupported-syntax 拒绝 |
| 307 | `SourceFile` | Top-level nodes | `supported` | `extracted` | `checked` | `allowed` | `lowered` | — | `supported` | `supported` | 顶层 .ts / .d.ts 编译单元根，由适配层转换为 frontend.Facts 与模块依赖图 |

## 5. 具独立语义的 Token / 运算符 / 关键字覆盖矩阵

| ID | Token Kind | 分组 | 状态 | Parser | SEMA | Capability | Lowering | NIR | GoFork | C99 | 边界说明 |
| ---: | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 8 | `NumericLiteral` | Core | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `number` | `supported` | `supported` | IEEE 754 binary64 位模式精确保存 |
| 9 | `BigIntLiteral` | Core | `deferred` | `passthrough` | `unhandled` | `rejected (cap.bad-type)` | `rejected` | — | `unsupported` | `unsupported` | BigInt 字面量 123n 暂未实现，类型枚举已预留 KindBigInt |
| 10 | `StringLiteral` | Core | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `string` | `supported` | `supported` | UTF-16 code unit 字符串字面量 |
| 11 | `JsxText` | Core | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX 文本节点，随 JSX 延期至独立 RFC |
| 12 | `JsxTextAllWhiteSpaces` | Core | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | JSX 空白文本节点，随 JSX 延期至独立 RFC |
| 13 | `RegularExpressionLiteral` | Core | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | 正则字面量 /pat/flags 暂未接入语法层，当前由 @tynel/regex 线性正则引擎提供 |
| 14 | `NoSubstitutionTemplateLiteral` | Core | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `string` | `supported` | `supported` | 无插值模板字符串字面量 |
| 28 | `QuestionDotToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `select`, `is` | `supported` | `supported` | 可选链 ?. / ?.[] / ?.() |
| 29 | `LessThanToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `compare` | `supported` | `supported` | 有序比较 < |
| 31 | `GreaterThanToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `compare` | `supported` | `supported` | 有序比较 > |
| 32 | `LessThanEqualsToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `compare` | `supported` | `supported` | 有序比较 <= |
| 33 | `GreaterThanEqualsToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `compare` | `supported` | `supported` | 有序比较 >= |
| 34 | `EqualsEqualsToken` | Punctuation | `rejected` | `extracted` | `checked` | `rejected (cap.bad-operator)` | `rejected` | — | `unsupported` | `unsupported` | 宽松相等 `==` 明确按 cap.bad-operator 拒绝，强制使用 `===` |
| 35 | `ExclamationEqualsToken` | Punctuation | `rejected` | `extracted` | `checked` | `rejected (cap.bad-operator)` | `rejected` | — | `unsupported` | `unsupported` | 宽松不等 `!=` 明确按 cap.bad-operator 拒绝，强制使用 `!==` |
| 36 | `EqualsEqualsEqualsToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `compare` | `supported` | `supported` | 严格相等 === |
| 37 | `ExclamationEqualsEqualsToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `compare` | `supported` | `supported` | 严格不等 !== |
| 39 | `PlusToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `concat` | `supported` | `supported` | number 加法与 string 拼接（拒绝隐式跨类型拼接） |
| 40 | `MinusToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `unary` | `supported` | `supported` | 二元减法与一元取负 |
| 41 | `AsteriskToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary` | `supported` | `supported` | 乘法与生成器 * 标记 |
| 42 | `AsteriskAsteriskToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `native` | `supported` | `unsupported` | Stage 22 S22.2b 落地：幂运算符 `**` 复用内置 ECMA-262 原语 `tynel.math.pow`（nir.OpNative，零 NIR Schema 6 扩展）；C99 后端构建前按 OpNative 显式拒绝 |
| 43 | `SlashToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary` | `supported` | `supported` | IEEE 754 binary64 除法 |
| 44 | `PercentToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary` | `supported` | `supported` | binary64 取余 fmod |
| 45 | `PlusPlusToken` | Punctuation | `partial` | `extracted` | `checked` | `conditional (cap.inc-dec)` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 仅独立语句与 for 更新支持 ++ |
| 46 | `MinusMinusToken` | Punctuation | `partial` | `extracted` | `checked` | `conditional (cap.inc-dec)` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 仅独立语句与 for 更新支持 -- |
| 47 | `LessThanLessThanToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary` | `supported` | `supported` | 32 位左移 << |
| 48 | `GreaterThanGreaterThanToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary` | `supported` | `supported` | 32 位算术右移 >> |
| 49 | `GreaterThanGreaterThanGreaterThanToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary` | `supported` | `supported` | 32 位无符号右移 >>> |
| 50 | `AmpersandToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary` | `supported` | `supported` | 32 位按位与 & 与交叉类型符号 |
| 51 | `BarToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary` | `supported` | `supported` | 32 位按位或 \| 与联合类型符号 |
| 52 | `CaretToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary` | `supported` | `supported` | 32 位按位异或 ^ |
| 53 | `ExclamationToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `not` | `supported` | `supported` | 严格 boolean 逻辑非 ! |
| 54 | `TildeToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `unary` | `supported` | `supported` | 32 位按位取反 ~ |
| 55 | `AmpersandAmpersandToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `short` | `supported` | `supported` | 短路逻辑与 && |
| 56 | `BarBarToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `short` | `supported` | `supported` | 短路逻辑或 \|\| |
| 60 | `QuestionQuestionToken` | Punctuation | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `select`, `is` | `supported` | `supported` | 空值合并 ?? |
| 63 | `EqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `set`, `setField`, `setIndex` | `supported` | `supported` | 独立语句赋值 = |
| 64 | `PlusEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `concat`, `set`, `setField` … | `supported` | `supported` | 支持 number 与 string 复合赋值 += |
| 65 | `MinusEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 数值复合赋值 -= |
| 66 | `AsteriskEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 数值复合赋值 *= |
| 67 | `AsteriskAsteriskEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `native`, `set`, `setField`, `setIndex` | `supported` | `unsupported` | Stage 22 S22.2b 落地：幂复合赋值 `**=` 复用 `tynel.math.pow`（支持局部/闭包/字段/静态字段/数组/访问器/for 更新，零 NIR Schema 6 扩展）；C99 后端因不支持必填 OpNative 构建前显式拒绝 |
| 68 | `SlashEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 数值复合赋值 /= |
| 69 | `PercentEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 数值复合赋值 %= |
| 70 | `LessThanLessThanEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 位运算复合赋值 <<= |
| 71 | `GreaterThanGreaterThanEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 位运算复合赋值 >>= |
| 72 | `GreaterThanGreaterThanGreaterThanEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 位运算复合赋值 >>>= |
| 73 | `AmpersandEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 位运算复合赋值 &= |
| 74 | `BarEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 位运算复合赋值 \|= |
| 75 | `BarBarEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `if`, `not`, `set`, `setField` … | `supported` | `supported` | Stage 22 S22.2a 落地：严格 boolean 短路逻辑或赋值 `\|\|=`（左值接收者与下标只求值一次，短路时不求值右侧且不调用 setter） |
| 76 | `AmpersandAmpersandEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `if`, `set`, `setField`, `setIndex` | `supported` | `supported` | Stage 22 S22.2a 落地：严格 boolean 短路逻辑与赋值 `&&=`（左值接收者与下标只求值一次，短路时不求值右侧且不调用 setter） |
| 77 | `QuestionQuestionEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `if`, `is`, `short`, `set` … | `supported` | `supported` | Stage 22 S22.2a 落地：空值合并赋值 `??=`（支持 T \| null / T \| undefined / T \| null \| undefined 及非空目标，短路时不求值右侧且不调用 setter） |
| 78 | `CaretEqualsToken` | Assignments | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `binary`, `set`, `setField`, `setIndex` | `supported` | `supported` | 位运算复合赋值 ^= |
| 79 | `Identifier` | Identifiers and PrivateIdentifier | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `local`, `param`, `global`, `func` | `supported` | `supported` | 变量、参数、函数、跨模块导入与标准库常量引用 |
| 80 | `PrivateIdentifier` | Identifiers and PrivateIdentifier | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `field`, `setField`, `call` | `supported` | `supported` | Stage 18 S18.1：类私有标识符 #name 按类 ID 词法隔离编码 |
| 96 | `FalseKeyword` | Reserved words | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `bool` | `supported` | `supported` | 布尔字面量 false |
| 105 | `NullKeyword` | Reserved words | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `null` | `supported` | `supported` | 空值字面量与类型 null |
| 107 | `SuperKeyword` | Reserved words | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `call` | `supported` | `supported` | 派生类构造器 super(...) 与父类方法调用 super.m(...) |
| 109 | `ThisKeyword` | Reserved words | `partial` | `extracted` | `checked` | `allowed` | `lowered` | `param` | `supported` | `supported` | 类构造器、字段初始化与方法内 this 引用；类外按 cap.unsupported-syntax 拒绝 |
| 111 | `TrueKeyword` | Reserved words | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `bool` | `supported` | `supported` | 布尔字面量 true |
| 114 | `VarKeyword` | Reserved words | `rejected` | `extracted` | `checked` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | var 声明明确拒绝，仅支持块级作用域 const / let |
| 128 | `AccessorKeyword` | Contextual keywords | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | TS 4.9 auto-accessor `accessor x: T` 尚未支持 |
| 132 | `AnyKeyword` | Contextual keywords | `rejected` | `extracted` | `rejected` | `rejected (cap.any)` | `rejected` | — | `unsupported` | `unsupported` | Tynel 永久禁止 any 类型逃逸（cap.any） |
| 141 | `IntrinsicKeyword` | Contextual keywords | `supported` | `erased` | `checked` | `erased` | `erased` | `erased` | `erased` | `erased` | 内置字符串变换类型（Uppercase/Lowercase/Capitalize/Uncapitalize）由 SEMA 独立求值 |
| 151 | `ObjectKeyword` | Contextual keywords | `partial` | `extracted` | `checked` | `conditional (cap.bad-type)` | `erased` | `erased` | `erased` | `erased` | 非原始类型约束 object 在类型空间由 SEMA 支持，运行时值槽位需静态形状对象 |
| 155 | `SymbolKeyword` | Contextual keywords | `deferred` | `extracted` | `unhandled` | `rejected (cap.bad-type)` | `rejected` | — | `unsupported` | `unsupported` | 除内置 Symbol.iterator/asyncIterator/dispose/asyncDispose 协议外，通用 symbol 类型尚未实现 |
| 157 | `UndefinedKeyword` | Contextual keywords | `supported` | `extracted` | `checked` | `allowed` | `lowered` | `undefined` | `supported` | `supported` | 空值字面量与类型 undefined |
| 159 | `UnknownKeyword` | Contextual keywords | `partial` | `extracted` | `checked` | `conditional (cap.unknown-runtime)` | `erased` | `erased` | `erased` | `erased` | Stage 17 S17.1：类型空间与 satisfies 约束完整支持；无界运行时槽位按 cap.unknown-runtime 拒绝 |
| 163 | `BigIntKeyword` | Contextual keywords | `deferred` | `extracted` | `unhandled` | `rejected (cap.bad-type)` | `rejected` | — | `unsupported` | `unsupported` | bigint 标量类型已预留 KindBigInt，尚未实现 |
| 166 | `DeferKeyword` | Contextual keywords | `deferred` | `passthrough` | `unhandled` | `rejected (cap.unsupported-syntax)` | `rejected` | — | `unsupported` | `unsupported` | TS 5.9/7.0 `import defer * as ns` 延迟求值导入尚未支持 |

## 6. 其余词法 Token、JSDoc 与内部节点统计

- **纯词法分隔符 / Trivia / 上下文关键字**：共 99 项，统一标记为 `lexical`，由上游词法器与语法器消费，不构成独立语义节点；完整清单见 [grammar-inventory-ts702.json](grammar-inventory-ts702.json)。
- **JSDoc 节点**：共 36 项（`KindJSDocTypeExpression` .. `KindJSDocImportTag`），统一标记为 `erased`，供 `tynel doc` 与 `tynel lsp` 消费。
- **上游内部合成 / 转换节点**：共 7 项（`KindSyntaxList`、`KindJSTypeAliasDeclaration`、`KindJSImportDeclaration`、`KindNotEmittedStatement`、`KindPartiallyEmittedExpression`、`KindSyntheticReferenceExpression`、`KindNotEmittedTypeElement`），统一标记为 `internal`。
