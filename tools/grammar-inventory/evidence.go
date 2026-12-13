package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// formEvidence 为全部细粒度 GrammarForm 绑定真实可执行的 Go 测试函数（及用例级 Subtest）证据。
// 所有绑定均由 validateAndAttachEvidence 通过 go/parser 解析测试文件 AST 强制核验：
//   - 每条 GrammarForm 必须至少绑定 1 条可执行测试证据；
//   - 每条 supported Form 必须至少有 1 条 positive 证据；
//   - 每条非 supported Form 必须至少有 1 条 negative 证据且诊断码与 Form.DiagCode 一致；
//   - 任何测试文件不存在或测试函数重命名/删除都将导致 --check 与单元测试直接失败；
//   - 当启用 --test-report --require-all-evidence 时，每条绑定（含 Subtest 级引用）均须在对应包中真实运行且为 pass。
var formEvidence = map[string][]TestEvidence{
	// ComputedPropertyName
	"computed-prop.well-known-symbol": {
		{File: "tests/source/phase3c_iterators_generators_test.go", Test: "TestPhase3CIteratorsAndGeneratorsEndToEnd", Kind: "positive"},
		{File: "tests/source/using_resource_test.go", Test: "TestS186ExplicitResourceManagement", Kind: "positive"},
	},
	"computed-prop.dynamic-key": {
		{File: "tests/source/classes_test.go", Test: "TestS73ClassSourceAndCapabilityRejects", Subtest: "cap-computed-method", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
		{File: "tests/source/source_test.go", Test: "TestErrors", Subtest: "object-computed", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// Parameter
	"param.required": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "add", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "arithmetic_and_recursion", Kind: "diff-c99"},
	},
	"param.optional-default-rest": {
		{File: "tests/source/phase3a_destructure_asserts_test.go", Test: "TestPhase3ADestructuringRestAndAssertionsEndToEnd", Kind: "positive"},
		{File: "compiler/capability/capability_test.go", Test: "TestDefaultAndOptionalParametersAreChecked", Kind: "positive"},
	},
	"param.destructured": {
		{File: "tests/source/phase3a_destructure_asserts_test.go", Test: "TestPhase3ADestructuringRestAndAssertionsEndToEnd", Kind: "positive"},
	},
	"param.ctor-property": {
		{File: "tests/source/classes_test.go", Test: "TestS73ClassCoreAndNodeDiff", Kind: "positive"},
	},
	"param.generic-optional-default-rest": {
		{File: "tests/source/stage28_wave3_test.go", Test: "TestS283Wave3Expressiveness", Subtest: "generic-optional-default-rest", Kind: "positive"},
	},

	// MethodDeclaration
	"method-decl.class-instance": {
		{File: "tests/source/classes_test.go", Test: "TestS73ClassCoreAndNodeDiff", Kind: "positive"},
		{File: "tests/source/inheritance_test.go", Test: "TestS74InheritanceVirtualAndSuperNodeDiff", Kind: "positive"},
	},
	"method-decl.class-static": {
		{File: "tests/source/classes_test.go", Test: "TestS73ClassCoreAndNodeDiff", Kind: "positive"},
	},
	"method-decl.class-private": {
		{File: "tests/source/s202_contract_diff_test.go", Test: "TestS202GoForkVsC99Stage17To18Differential", Kind: "positive"},
		{File: "tests/source/s202_contract_diff_test.go", Test: "TestS202GoForkVsC99Stage17To18Differential", Kind: "diff-c99"},
	},
	"method-decl.class-generic": {
		{File: "tests/source/generics_protocol_test.go", Test: "TestGenericsProtocolsAndGenericClassesEndToEnd", Kind: "positive"},
	},
	"method-decl.class-async": {
		{File: "tests/source/async_promise_test.go", Test: "TestS81AsyncAwaitBasicAndNested", Kind: "positive"},
	},
	"method-decl.class-generator": {
		{File: "tests/source/phase3c_iterators_generators_test.go", Test: "TestPhase3CIteratorsAndGeneratorsEndToEnd", Kind: "positive"},
	},
	"method-decl.object-literal": {
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "object-literal-methods-and-accessors", Kind: "positive"},
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "object-literal-methods-and-accessors", Kind: "diff-c99"},
	},

	// GetAccessor
	"get-accessor.class-instance": {
		{File: "tests/source/phase3b_accessors_generic_base_test.go", Test: "TestPhase3BAccessorsAndGenericBaseEndToEnd", Kind: "positive"},
	},
	"get-accessor.class-static": {
		{File: "tests/source/phase3b_accessors_generic_base_test.go", Test: "TestPhase3BAccessorsAndGenericBaseEndToEnd", Kind: "positive"},
	},
	"get-accessor.class-private": {
		{File: "tests/source/s202_contract_diff_test.go", Test: "TestS202GoForkVsC99Stage17To18Differential", Kind: "positive"},
		{File: "tests/source/s202_contract_diff_test.go", Test: "TestS202GoForkVsC99Stage17To18Differential", Kind: "diff-c99"},
	},
	"get-accessor.object-literal": {
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "object-literal-methods-and-accessors", Kind: "positive"},
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "object-literal-methods-and-accessors", Kind: "diff-c99"},
	},

	// SetAccessor
	"set-accessor.class-instance": {
		{File: "tests/source/phase3b_accessors_generic_base_test.go", Test: "TestPhase3BAccessorsAndGenericBaseEndToEnd", Kind: "positive"},
		{File: "tests/source/phase3b_accessors_generic_base_test.go", Test: "TestPhase3BReadonlyGetterWriteRejected", Kind: "boundary"},
	},
	"set-accessor.class-static": {
		{File: "tests/source/phase3b_accessors_generic_base_test.go", Test: "TestPhase3BAccessorsAndGenericBaseEndToEnd", Kind: "positive"},
	},
	"set-accessor.class-private": {
		{File: "tests/source/s202_contract_diff_test.go", Test: "TestS202GoForkVsC99Stage17To18Differential", Kind: "positive"},
		{File: "tests/source/s202_contract_diff_test.go", Test: "TestS202GoForkVsC99Stage17To18Differential", Kind: "diff-c99"},
	},
	"set-accessor.object-literal": {
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "object-literal-methods-and-accessors", Kind: "positive"},
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "object-literal-methods-and-accessors", Kind: "diff-c99"},
	},

	// TypePredicate
	"type-predicate.param-is": {
		{File: "tests/source/type_guards_test.go", Test: "TestS92TypeGuardsAndNarrowing", Kind: "positive"},
	},
	"type-predicate.asserts-param": {
		{File: "tests/source/phase3a_destructure_asserts_test.go", Test: "TestPhase3ADestructuringRestAndAssertionsEndToEnd", Kind: "positive"},
	},
	"type-predicate.asserts-this": {
		{File: "tests/source/stage28_wave3_test.go", Test: "TestS283Wave3Expressiveness", Subtest: "receiver-type-predicates", Kind: "positive"},
	},

	// TypeOperator
	"type-operator.keyof-readonly": {
		{File: "tests/source/advanced_types_test.go", Test: "TestS93AdvancedTypesAndUtilities", Kind: "positive"},
		{File: "tests/source/type_level_programming_test.go", Test: "TestTypeLevelProgrammingEndToEnd", Kind: "positive"},
	},
	"type-operator.unique-symbol": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.bad-type"},
	},

	// ArrayLiteralExpression
	"array-lit.homogeneous-and-tuple": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "objects_arrays_strings_unions", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "objects_arrays_strings_unions", Kind: "diff-c99"},
		{File: "tests/source/spread_in_test.go", Test: "TestS75ArrayAndTupleSpreadNodeDiff", Kind: "positive"},
	},
	"array-lit.sparse-elision": {
		{File: "tests/source/spread_in_test.go", Test: "TestS75NegativeRejects", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// ObjectLiteralExpression
	"object-lit.static-shorthand-spread": {
		{File: "tests/source/stage22_s220_s221_test.go", Test: "TestS221ShorthandPropertyAssignment", Kind: "positive"},
		{File: "tests/source/stage22_s220_s221_test.go", Test: "TestS221ShorthandPropertyAssignment", Kind: "diff-c99"},
		{File: "tests/source/spread_in_test.go", Test: "TestS75ObjectSpreadNodeDiff", Kind: "positive"},
	},
	"object-lit.method-or-accessor": {
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "object-literal-methods-and-accessors", Kind: "positive"},
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "object-literal-methods-and-accessors", Kind: "diff-c99"},
	},

	// ElementAccessExpression
	"elem-access.array-tuple-optional": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "objects_arrays_strings_unions", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "objects_arrays_strings_unions", Kind: "diff-c99"},
	},
	"elem-access.string-index": {
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "string-index-and-optional-index", Kind: "positive"},
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "string-index-and-optional-index", Kind: "diff-c99"},
	},

	// FunctionExpression
	"func-expr.standard-and-async": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "first_class_functions_and_closures", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "first_class_functions_and_closures", Kind: "diff-c99"},
	},
	"func-expr.generator": {
		{File: "tests/source/stage29_wave2_test.go", Test: "TestS292Wave2Expressiveness", Subtest: "generator-function-expression-sync", Kind: "positive"},
		{File: "tests/source/stage29_wave2_test.go", Test: "TestS292Wave2Expressiveness", Subtest: "generator-function-expression-sync", Kind: "diff-c99"},
		{File: "tests/source/stage29_wave2_test.go", Test: "TestS292Wave2Expressiveness", Subtest: "generator-function-expression-async", Kind: "positive"},
	},

	// PrefixUnaryExpression
	"prefix-unary.value-ops": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "arithmetic_and_recursion", Kind: "positive"},
		{File: "compiler/capability/capability_test.go", Test: "TestUnaryNumericOperators", Kind: "positive"},
	},
	"prefix-unary.stmt-inc-dec": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "compound-assign", Kind: "positive"},
	},
	"prefix-unary.value-inc-dec": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Subtest: "assign-inc", Kind: "negative", DiagCode: "cap.inc-dec"},
	},

	// PostfixUnaryExpression
	"postfix-unary.stmt-inc-dec": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "arithmetic_and_recursion", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "arithmetic_and_recursion", Kind: "diff-c99"},
	},
	"postfix-unary.value-inc-dec": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Subtest: "assign-inc", Kind: "negative", DiagCode: "cap.inc-dec"},
	},

	// SpreadElement
	"spread.array-tuple-and-call": {
		{File: "tests/source/spread_in_test.go", Test: "TestS75ArrayAndTupleSpreadNodeDiff", Kind: "positive"},
		{File: "tests/source/spread_in_test.go", Test: "TestS75CallSpreadNodeDiff", Kind: "positive"},
		{File: "tests/source/stage28_wave3_test.go", Test: "TestS283Wave3Expressiveness", Subtest: "generic-spread-call", Kind: "positive"},
	},
	"spread.generic-or-stdlib-call": {
		{File: "tests/source/stage30_wave2_test.go", Test: "TestS302Wave2StdlibSpread", Subtest: "stdlib-native-tuple-spread", Kind: "positive"},
		{File: "tests/source/stage30_wave2_test.go", Test: "TestS302Wave2StdlibSpread", Subtest: "stdlib-generic-tuple-spread", Kind: "diff-c99"},
	},

	// OmittedExpression
	"omitted.array-destructuring-hole": {
		{File: "tests/source/phase3a_destructure_asserts_test.go", Test: "TestPhase3ADestructuringRestAndAssertionsEndToEnd", Kind: "positive"},
	},
	"omitted.sparse-array-hole": {
		{File: "tests/source/spread_in_test.go", Test: "TestS75NegativeRejects", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// VariableStatement
	"var-stmt.module-const": {
		{File: "compiler/capability/capability_test.go", Test: "TestModuleConstReadInFunctionAndTDZ", Kind: "positive"},
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "module-const", Kind: "positive"},
	},
	"var-stmt.block-const-let-using": {
		{File: "compiler/capability/capability_test.go", Test: "TestLocalLetAllowed", Kind: "positive"},
		{File: "tests/source/using_resource_test.go", Test: "TestS186ExplicitResourceManagement", Kind: "positive"},
	},
	"var-stmt.module-let": {
		{File: "compiler/capability/capability_test.go", Test: "TestModuleLetRejected", Kind: "negative", DiagCode: "cap.module-let"},
		{File: "tests/source/source_test.go", Test: "TestErrors", Subtest: "module-let", Kind: "negative", DiagCode: "cap.module-let"},
	},
	"var-stmt.var-decl": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Subtest: "let-var", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},
	"var-stmt.multi-declarator": {
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "multi-declarator-statements", Kind: "positive"},
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "multi-declarator-statements", Kind: "diff-c99"},
	},

	// IfStatement
	"if-stmt.function-block": {
		{File: "compiler/capability/capability_test.go", Test: "TestIfAndLocalConst", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "arithmetic_and_recursion", Kind: "diff-c99"},
	},
	"if-stmt.module-top-level": {
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "positive"},
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "diff-c99"},
	},

	// ForStatement
	"for-stmt.bounded-loop": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "arithmetic_and_recursion", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "arithmetic_and_recursion", Kind: "diff-c99"},
	},
	"for-stmt.omitted-cond": {
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "for-omitted-clauses-and-multi-var", Kind: "positive"},
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "for-omitted-clauses-and-multi-var", Kind: "diff-c99"},
	},
	"for-stmt.module-top-level": {
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "positive"},
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "diff-c99"},
	},

	// ForInStatement
	"for-in.static-object-class": {
		{File: "tests/source/for_in_decorators_test.go", Test: "TestS187ForInAndDecorators", Kind: "positive"},
	},
	"for-in.array": {
		{File: "tests/source/for_in_decorators_test.go", Test: "TestS187ForInAndDecorators", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},
	"for-in.module-top-level": {
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "positive"},
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "diff-c99"},
	},

	// ForOfStatement
	"for-of.sync-iterable": {
		{File: "tests/source/phase3c_iterators_generators_test.go", Test: "TestPhase3CIteratorsAndGeneratorsEndToEnd", Kind: "positive"},
	},
	"for-of.async-iterable": {
		{File: "tests/source/async_iterators_test.go", Test: "TestS185AsyncIteratorsAndGeneratorsEndToEnd", Kind: "positive"},
	},
	"for-of.destructured-target": {
		{File: "tests/conformance/runner_test.go", Test: "TestConformanceSuite", Subtest: "control-flow/for-of-destructuring", Kind: "positive"},
		{File: "tests/conformance/runner_test.go", Test: "TestConformanceSuite", Subtest: "control-flow/for-of-destructuring", Kind: "diff-c99"},
		{File: "tests/conformance/runner_test.go", Test: "TestConformanceSuite", Subtest: "async/for-await-of-destructuring", Kind: "positive"},
		{File: "tests/conformance/runner_test.go", Test: "TestConformanceSuite", Subtest: "async/for-await-of-destructuring", Kind: "diff-c99"},
	},
	"for-of.module-top-level": {
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "positive"},
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "diff-c99"},
	},

	// SwitchStatement
	"switch-stmt.exhaustive-and-empty-group": {
		{File: "tests/source/errors_test.go", Test: "TestS72BuiltinErrorSubtypesAndSwitch", Kind: "positive"},
		{File: "tests/source/backend_diff_extended_test.go", Test: "TestS132ExtendedBackendDiffGoForkVsC99", Kind: "diff-c99"},
	},
	"switch-stmt.non-empty-fallthrough": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Subtest: "cap-switch-fallthrough", Kind: "negative", DiagCode: "cap.switch-fallthrough"},
	},

	// LabeledStatement
	"labeled-stmt.loop-or-switch": {
		{File: "tests/source/errors_test.go", Test: "TestS71ErrorsAndUnwinding", Kind: "positive"},
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "labeled-loop", Kind: "positive"},
	},
	"labeled-stmt.block-or-if": {
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "labeled-block-and-if", Kind: "positive"},
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "labeled-block-and-if", Kind: "diff-c99"},
	},

	// FunctionDeclaration
	"func-decl.top-level": {
		{File: "tests/source/enum_overload_modules_test.go", Test: "TestS76FunctionAndMethodOverloads", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "arithmetic_and_recursion", Kind: "diff-c99"},
	},
	"func-decl.nested": {
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "nested-function-decl", Kind: "positive"},
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "nested-function-decl", Kind: "diff-c99"},
	},

	// ClassDeclaration
	"class-decl.top-level": {
		{File: "tests/source/classes_test.go", Test: "TestS73ClassCoreAndNodeDiff", Kind: "positive"},
		{File: "tests/source/stage22_s224_test.go", Test: "TestS224ExpressionsAndStaticBlocks", Kind: "diff-c99"},
	},
	"class-decl.local-block": {
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "local-block-class-decl", Kind: "positive"},
		{File: "tests/source/stage28_wave2_test.go", Test: "TestS282Wave2Expressiveness", Subtest: "local-block-class-decl", Kind: "diff-c99"},
	},

	// EnumDeclaration
	"enum-decl.top-level-deterministic": {
		{File: "tests/source/enum_overload_modules_test.go", Test: "TestS76EnumNumericAndString", Kind: "positive"},
	},
	"enum-decl.const-or-computed": {
		{File: "tests/source/stage29_wave3_test.go", Test: "TestS293Wave3Expressiveness", Subtest: "const-enum-and-constant-folding", Kind: "positive"},
		{File: "tests/source/stage29_wave3_test.go", Test: "TestS293Wave3Expressiveness", Subtest: "computed-enum-members-top-level", Kind: "diff-c99"},
	},
	"enum-decl.local-block": {
		{File: "tests/source/stage29_wave3_test.go", Test: "TestS293Wave3Expressiveness", Subtest: "local-block-scoped-enums", Kind: "positive"},
		{File: "tests/source/stage29_wave3_test.go", Test: "TestS293Wave3Expressiveness", Subtest: "local-block-scoped-enums", Kind: "diff-c99"},
	},

	// ExportAssignment
	"export-assign.esm-default": {
		{File: "tests/source/enum_overload_modules_test.go", Test: "TestS76DefaultExportAndExportStar", Kind: "positive"},
	},
	"export-assign.cjs-equals": {
		{File: "tests/source/enum_overload_modules_test.go", Test: "TestS76NegativeRejects", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// UnknownKeyword
	"unknown.type-space-and-satisfies": {
		{File: "compiler/capability/unknown_satisfies_test.go", Test: "TestUnknownTypeSpaceAllowedAndRuntimeRejected", Kind: "positive"},
	},
	"unknown.runtime-slot": {
		{File: "compiler/capability/unknown_satisfies_test.go", Test: "TestUnknownTypeSpaceAllowedAndRuntimeRejected", Kind: "negative", DiagCode: "cap.unknown-runtime"},
	},

	// ThisKeyword
	"this.class-member": {
		{File: "tests/source/classes_test.go", Test: "TestS73ClassCoreAndNodeDiff", Kind: "positive"},
		{File: "tests/source/stage22_s223_test.go", Test: "TestS223IndependentSemaTypes", Kind: "diff-c99"},
	},
	"this.outside-class": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// TupleType (Grammar Inventory 2.1 closure)
	"tuple-type.fixed-and-variadic": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "array", Kind: "positive"},
		{File: "tests/source/stage22_s223_test.go", Test: "TestS223IndependentSemaTypes", Kind: "positive"},
	},
	"tuple-type.empty": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Subtest: "tuple-empty", Kind: "negative", DiagCode: "cap.bad-type"},
	},

	// LiteralType (Grammar Inventory 2.1 closure)
	"literal-type.primitive-and-null": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "literal-union-typeof", Kind: "positive"},
	},
	"literal-type.bigint": {
		{File: "compiler/capability/grammar_closure_test.go", Test: "TestBigIntLiteralTypeRejected", Subtest: "bigint-param-rejected", Kind: "negative", DiagCode: "cap.bad-type"},
	},

	// YieldExpression (Grammar Inventory 2.1 closure)
	"yield-expr.value-and-delegate": {
		{File: "tests/source/phase3c_iterators_generators_test.go", Test: "TestPhase3CIteratorsAndGeneratorsEndToEnd", Kind: "positive"},
	},
	"yield-expr.next-arg": {
		{File: "tests/source/async_iterators_test.go", Test: "TestS185AsyncIteratorRejections", Kind: "negative", DiagCode: "cap.arg-count"},
	},

	// SatisfiesExpression (Grammar Inventory 2.1 closure)
	"satisfies-expr.typed-and-unknown": {
		{File: "compiler/capability/unknown_satisfies_test.go", Test: "TestSatisfiesAndTypeEscapePolicy", Kind: "positive"},
	},
	"satisfies-expr.any": {
		{File: "compiler/capability/unknown_satisfies_test.go", Test: "TestSatisfiesAndTypeEscapePolicy", Kind: "negative", DiagCode: "cap.any"},
	},

	// DoStatement (Grammar Inventory 2.1 closure)
	"do-stmt.function-block": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "do-while", Kind: "positive"},
	},
	"do-stmt.module-top-level": {
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "positive"},
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "diff-c99"},
	},

	// WhileStatement (Grammar Inventory 2.1 closure)
	"while-stmt.function-block": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "sum", Kind: "positive"},
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "while-cond", Kind: "positive"},
	},
	"while-stmt.module-top-level": {
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "positive"},
		{File: "tests/source/stage29_wave1_test.go", Test: "TestS291Wave1Expressiveness", Subtest: "module-top-level-control-flow", Kind: "diff-c99"},
	},

	// ThrowStatement (Grammar Inventory 2.1 closure)
	"throw-stmt.error-instance": {
		{File: "tests/source/errors_test.go", Test: "TestS71ErrorsAndUnwinding", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Subtest: "exceptions_try_catch_finally", Kind: "diff-c99"},
	},
	"throw-stmt.non-error": {
		{File: "tests/source/errors_test.go", Test: "TestS71CapabilityRejectsNonErrorThrow", Subtest: "throw-string", Kind: "negative", DiagCode: "cap.throw-non-error"},
	},

	// VariableDeclaration (Grammar Inventory 2.1 closure)
	"var-decl.initialized": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "let", Kind: "positive"},
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "destructuring", Kind: "positive"},
	},
	"var-decl.uninitialized-local": {
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "uninitialized-let-all-types", Kind: "positive"},
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "uninitialized-let-all-types", Kind: "diff-c99"},
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "negative-definite-assignment-sema", Kind: "negative", DiagCode: "sema.definite-assignment"},
	},

	// VariableDeclarationList (Grammar Inventory 2.1 closure)
	"var-decl-list.single-and-using": {
		{File: "tests/source/using_resource_test.go", Test: "TestS186ExplicitResourceManagement", Kind: "positive"},
	},
	"var-decl-list.multi-non-using": {
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "for-omitted-clauses-and-multi-var", Kind: "positive"},
		{File: "tests/source/stage28_wave1_test.go", Test: "TestS281Wave1Expressiveness", Subtest: "for-omitted-clauses-and-multi-var", Kind: "diff-c99"},
	},

	// ModuleDeclaration (Grammar Inventory 2.1 closure)
	"module-decl.namespace-and-ambient-types": {
		{File: "tests/source/namespace_test.go", Test: "TestS183SingleFileNamespace", Kind: "positive"},
	},
	"module-decl.ambient-value": {
		{File: "tests/source/namespace_test.go", Test: "TestS183NamespaceNegativeRejects", Subtest: "ambient-namespace-value", Kind: "negative", DiagCode: "cap.unsupported-declaration"},
	},

	// ImportDeclaration (Grammar Inventory 2.1 closure)
	"import-decl.esm-and-type": {
		{File: "tests/source/enum_overload_modules_test.go", Test: "TestS76DefaultExportAndExportStar", Kind: "positive"},
	},
	"import-decl.ambient-dts-value": {
		{File: "compiler/capability/ambient_dts_test.go", Test: "TestAmbientDtsTypeOnlyAllowedAndValueImportRejected", Kind: "negative", DiagCode: "cap.ambient-value-import"},
	},

	// NamespaceImport (Grammar Inventory 2.1 closure)
	"namespace-import.static-member": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "stdlib-namespace-usage", Kind: "positive"},
	},
	"namespace-import.first-class-value": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Subtest: "cap-namespace-value", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// EnumMember (Grammar Inventory 2.1 closure)
	"enum-member.deterministic": {
		{File: "tests/source/enum_overload_modules_test.go", Test: "TestS76EnumNumericAndString", Kind: "positive"},
	},
	"enum-member.computed": {
		{File: "tests/source/stage29_wave3_test.go", Test: "TestS293Wave3Expressiveness", Subtest: "computed-enum-members-top-level", Kind: "positive"},
		{File: "tests/source/stage29_wave3_test.go", Test: "TestS293Wave3Expressiveness", Subtest: "computed-enum-members-top-level", Kind: "diff-c99"},
	},

	// ObjectKeyword (Grammar Inventory 2.1 closure)
	"object-kw.type-space": {
		{File: "compiler/capability/grammar_closure_test.go", Test: "TestObjectKeywordTypeSpaceAllowedAndRuntimeRejected", Subtest: "type-space-alias", Kind: "positive"},
	},
	"object-kw.runtime-slot": {
		{File: "compiler/capability/grammar_closure_test.go", Test: "TestObjectKeywordTypeSpaceAllowedAndRuntimeRejected", Subtest: "runtime-param-rejected", Kind: "negative", DiagCode: "cap.bad-type"},
	},

	// PlusPlusToken (Grammar Inventory 2.1 closure)
	"plus-plus.stmt-inc": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "compound-assign", Kind: "positive"},
	},
	"plus-plus.value-inc": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Subtest: "assign-inc", Kind: "negative", DiagCode: "cap.inc-dec"},
	},

	// MinusMinusToken (Grammar Inventory 2.1 closure)
	"minus-minus.stmt-dec": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Subtest: "compound-assign", Kind: "positive"},
	},
	"minus-minus.value-dec": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Subtest: "assign-inc", Kind: "negative", DiagCode: "cap.inc-dec"},
	},

	// MetaProperty (Stage 23 closure)
	"meta-prop.new-target": {
		{File: "compiler/sema/constructor_test.go", Test: "TestDynamicNewCallInstanceofAndNewTarget", Kind: "positive"},
	},
	"meta-prop.import-meta-or-outside-ctor": {
		{File: "tests/source/stage30_wave1_test.go", Test: "TestS301Wave1MetaAndDebugger", Subtest: "import-meta-and-new-target-outside-ctor", Kind: "positive"},
		{File: "tests/source/stage30_wave1_test.go", Test: "TestS301Wave1MetaAndDebugger", Subtest: "import-meta-and-new-target-outside-ctor", Kind: "diff-c99"},
	},

	// RegularExpressionLiteral (Stage 25.2 closure)
	"regex-literal.re2-flags": {
		{File: "tests/conformance/runner_test.go", Test: "TestConformanceSuite", Subtest: "lexical/regex-literal-bridge", Kind: "positive"},
		{File: "tests/conformance/runner_test.go", Test: "TestConformanceSuite", Subtest: "lexical/regex-literal-bridge", Kind: "diff-c99"},
	},
	"regex-literal.unsupported-flags": {
		{File: "tests/conformance/runner_test.go", Test: "TestConformanceSuite", Subtest: "lexical/regex-literal-reject-flags", Kind: "negative", DiagCode: "cap.unsupported-regex-flag"},
	},
}

// parseTestFuncsInFile 使用 go/parser 解析测试文件 AST，返回所有顶层 func Test* 函数名集合。
func parseTestFuncsInFile(absPath string) (map[string]bool, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, absPath, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("解析测试文件 %s 失败: %w", absPath, err)
	}
	funcs := make(map[string]bool)
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name == nil {
			continue
		}
		if strings.HasPrefix(fn.Name.Name, "Test") {
			funcs[fn.Name.Name] = true
		}
	}
	return funcs, nil
}

// validateAndAttachEvidence 将 formEvidence 绑定到每个 GrammarForm，并执行反向质量门禁：
//  1. 每条 GrammarForm 必须至少绑定 1 条可执行测试证据；
//  2. 每条 supported Form 必须至少有 1 条 positive 证据；
//  3. 每条非 supported Form 必须至少有 1 条 negative 证据且诊断码与 Form.DiagCode 一致；
//  4. 每条证据引用的测试文件与 func Test* 必须通过 go/parser AST 校验真实存在；
//  5. formEvidence 中不得残留指向未知 Form ID 的孤立条目。
func validateAndAttachEvidence(root string, nodes []NodeEntry) (EvidenceSummary, error) {
	fileCache := make(map[string]map[string]bool)
	verifiedFiles := make(map[string]bool)
	verifiedFuncs := make(map[string]bool)
	seenFormIDs := make(map[string]bool)

	var summary EvidenceSummary
	for ni := range nodes {
		for fi := range nodes[ni].Forms {
			f := &nodes[ni].Forms[fi]
			seenFormIDs[f.ID] = true

			evs, ok := formEvidence[f.ID]
			if !ok || len(evs) == 0 {
				return EvidenceSummary{}, fmt.Errorf("GrammarForm %s (%s) 缺少可执行测试证据绑定", f.ID, nodes[ni].Name)
			}

			hasPositive := false
			hasMatchingNegative := false
			for _, ev := range evs {
				if ev.File == "" || ev.Test == "" || ev.Kind == "" {
					return EvidenceSummary{}, fmt.Errorf("GrammarForm %s 存在不完整的 TestEvidence: %+v", f.ID, ev)
				}
				switch ev.Kind {
				case "positive":
					hasPositive = true
					summary.PositiveBindings++
				case "negative":
					summary.NegativeBindings++
					if f.DiagCode == "" || ev.DiagCode == f.DiagCode {
						hasMatchingNegative = true
					}
				case "diff-c99":
					summary.DiffC99Bindings++
				case "boundary":
				default:
					return EvidenceSummary{}, fmt.Errorf("GrammarForm %s 包含未知证据类型 %q", f.ID, ev.Kind)
				}
				if ev.Subtest != "" {
					summary.SubtestBindings++
				}

				funcs, cached := fileCache[ev.File]
				if !cached {
					absPath := filepath.Join(root, filepath.FromSlash(ev.File))
					parsed, err := parseTestFuncsInFile(absPath)
					if err != nil {
						return EvidenceSummary{}, fmt.Errorf("GrammarForm %s 证据文件核验失败: %w", f.ID, err)
					}
					fileCache[ev.File] = parsed
					funcs = parsed
				}
				if !funcs[ev.Test] {
					return EvidenceSummary{}, fmt.Errorf("GrammarForm %s 引用的测试函数 %s 在 %s 中不存在", f.ID, ev.Test, ev.File)
				}
				verifiedFiles[ev.File] = true
				verifiedFuncs[ev.File+"::"+ev.Test] = true
				summary.TotalBindings++
			}

			if f.Status == "supported" && !hasPositive {
				return EvidenceSummary{}, fmt.Errorf("supported GrammarForm %s 必须至少绑定 1 条 positive 测试证据", f.ID)
			}
			if f.Status != "supported" && !hasMatchingNegative {
				return EvidenceSummary{}, fmt.Errorf("非 supported GrammarForm %s（diagCode=%s）必须至少绑定 1 条匹配诊断码的 negative 测试证据", f.ID, f.DiagCode)
			}

			f.Evidence = evs
			summary.FormsWithEvidence++
		}
	}

	for id := range formEvidence {
		if !seenFormIDs[id] {
			return EvidenceSummary{}, fmt.Errorf("formEvidence 包含孤立或未知的 Form ID %q", id)
		}
	}

	summary.VerifiedTestFiles = len(verifiedFiles)
	summary.VerifiedTestFuncs = len(verifiedFuncs)
	return summary, nil
}

// RuntimeEvidenceReport 汇总消费 `go test -json` 运行日志后的动态核验结果（精确到逐条绑定与 Subtest）。
type RuntimeEvidenceReport struct {
	TotalForms      int
	PassedForms     int
	FailedForms     []string
	MissingForms    []string
	TotalBindings   int
	PassedBindings  int
	FailedBindings  []string
	SkippedBindings []string
	MissingBindings []string
	PassedTests     int
	FailedTests     int
	SkippedTests    int
}

type goTestJSONEvent struct {
	Action  string `json:"Action"`
	Package string `json:"Package"`
	Test    string `json:"Test"`
}

// readModulePath 从仓库根目录的 go.mod 提取模块路径，用于精确匹配 go test -json 中的 Package 字段。
func readModulePath(root string) string {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "github.com/Mahoo12138/tynel"
	}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return "github.com/Mahoo12138/tynel"
}

func evidenceTestKey(ev TestEvidence) string {
	if ev.Subtest != "" {
		return ev.Test + "/" + ev.Subtest
	}
	return ev.Test
}

func evidencePkgPath(modPath string, ev TestEvidence) string {
	dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(ev.File)))
	if dir == "." || dir == "" {
		return modPath
	}
	return modPath + "/" + dir
}

// verifyTestReport 消费 `go test -json` 生成的 NDJSON 测试报告，
// 逐条反向核验 GrammarForm.Evidence 中每一条测试绑定（含包路径与 Subtest 用例级引用）
// 是否真实执行并通过，不再采用 Form 层面的“任一通过即通过”宽松逻辑。
func verifyTestReport(root, reportPath string, inv *Inventory, requireAll bool) (RuntimeEvidenceReport, error) {
	f, err := os.Open(reportPath)
	if err != nil {
		return RuntimeEvidenceReport{}, fmt.Errorf("无法打开测试报告 %s: %w", reportPath, err)
	}
	defer f.Close()

	modPath := readModulePath(root)
	pkgTestStatus := make(map[string]string) // pkg::test[/subtest] -> "pass" | "fail" | "skip"
	noPkgStatus := make(map[string]string)   // 仅在事件未提供 Package 时作为回退

	recordStatus := func(m map[string]string, key, act string) {
		prev := m[key]
		if prev == "fail" {
			return
		}
		if act == "fail" || prev == "" || (prev == "skip" && act == "pass") {
			m[key] = act
		}
	}

	sc := bufio.NewScanner(f)
	buf := make([]byte, 0, 1024*1024)
	sc.Buffer(buf, 8*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var ev goTestJSONEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		if ev.Test == "" {
			continue
		}
		switch ev.Action {
		case "pass", "fail", "skip":
			if ev.Package != "" {
				recordStatus(pkgTestStatus, ev.Package+"::"+ev.Test, ev.Action)
			} else {
				recordStatus(noPkgStatus, ev.Test, ev.Action)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return RuntimeEvidenceReport{}, fmt.Errorf("读取测试报告 %s 失败: %w", reportPath, err)
	}

	var rep RuntimeEvidenceReport
	seenTest := make(map[string]bool)
	for _, n := range inv.Nodes {
		for _, gf := range n.Forms {
			rep.TotalForms++
			formFailed := false
			formIncomplete := false

			for _, ev := range gf.Evidence {
				rep.TotalBindings++
				pkg := evidencePkgPath(modPath, ev)
				testRef := evidenceTestKey(ev)
				fullKey := pkg + "::" + testRef

				st := pkgTestStatus[fullKey]
				if st == "" {
					st = noPkgStatus[testRef]
				}

				if !seenTest[fullKey] {
					seenTest[fullKey] = true
					switch st {
					case "pass":
						rep.PassedTests++
					case "fail":
						rep.FailedTests++
					case "skip":
						rep.SkippedTests++
					}
				}

				bindingDesc := fmt.Sprintf("%s[%s::%s]", gf.ID, ev.File, testRef)
				switch st {
				case "pass":
					rep.PassedBindings++
				case "fail":
					formFailed = true
					rep.FailedBindings = append(rep.FailedBindings, bindingDesc)
				case "skip":
					formIncomplete = true
					rep.SkippedBindings = append(rep.SkippedBindings, bindingDesc)
				default:
					formIncomplete = true
					rep.MissingBindings = append(rep.MissingBindings, bindingDesc)
				}
			}

			switch {
			case formFailed:
				rep.FailedForms = append(rep.FailedForms, gf.ID)
			case formIncomplete || len(gf.Evidence) == 0:
				rep.MissingForms = append(rep.MissingForms, gf.ID)
			default:
				rep.PassedForms++
			}
		}
	}

	if len(rep.FailedBindings) > 0 {
		return rep, fmt.Errorf("测试报告中存在 %d 条失败的证据绑定（涉及 %d 个 GrammarForm）：%s",
			len(rep.FailedBindings), len(rep.FailedForms), strings.Join(rep.FailedBindings, ", "))
	}
	if requireAll && (len(rep.SkippedBindings) > 0 || len(rep.MissingBindings) > 0) {
		var parts []string
		if len(rep.SkippedBindings) > 0 {
			parts = append(parts, fmt.Sprintf("跳过 %d 条：%s", len(rep.SkippedBindings), strings.Join(rep.SkippedBindings, ", ")))
		}
		if len(rep.MissingBindings) > 0 {
			parts = append(parts, fmt.Sprintf("未执行 %d 条：%s", len(rep.MissingBindings), strings.Join(rep.MissingBindings, ", ")))
		}
		return rep, fmt.Errorf("严格运行证据模式下并非所有绑定均已执行通过（%s）", strings.Join(parts, "；"))
	}
	return rep, nil
}
