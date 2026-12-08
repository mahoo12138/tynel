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

// formEvidence 为全部 78 条细粒度 GrammarForm 绑定真实可执行的 Go 测试函数证据。
// 所有绑定均由 validateAndAttachEvidence 通过 go/parser 解析测试文件 AST 强制核验：
//   - 每条 supported Form 至少绑定 1 个 positive（及适用时的 diff-c99）测试；
//   - 每条非 supported Form 至少绑定 1 个带匹配 diagCode 的 negative 测试；
//   - 任何测试文件不存在或测试函数重命名/删除都将导致 --check 与单元测试直接失败。
var formEvidence = map[string][]TestEvidence{
	// ComputedPropertyName
	"computed-prop.well-known-symbol": {
		{File: "tests/source/phase3c_iterators_generators_test.go", Test: "TestPhase3CIteratorsAndGeneratorsEndToEnd", Kind: "positive"},
		{File: "tests/source/using_resource_test.go", Test: "TestS186ExplicitResourceManagement", Kind: "positive"},
	},
	"computed-prop.dynamic-key": {
		{File: "tests/source/classes_test.go", Test: "TestS73ClassSourceAndCapabilityRejects", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// Parameter
	"param.required": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "diff-c99"},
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
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-parameter"},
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
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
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
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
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
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// TypePredicate
	"type-predicate.param-is": {
		{File: "tests/source/type_guards_test.go", Test: "TestS92TypeGuardsAndNarrowing", Kind: "positive"},
	},
	"type-predicate.asserts-param": {
		{File: "tests/source/phase3a_destructure_asserts_test.go", Test: "TestPhase3ADestructuringRestAndAssertionsEndToEnd", Kind: "positive"},
	},
	"type-predicate.asserts-this": {
		{File: "tests/source/type_guards_test.go", Test: "TestS92TypeGuardsAndNarrowing", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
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
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "diff-c99"},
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
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// ElementAccessExpression
	"elem-access.array-tuple-optional": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "diff-c99"},
	},
	"elem-access.string-index": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// FunctionExpression
	"func-expr.standard-and-async": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "diff-c99"},
	},
	"func-expr.generator": {
		{File: "tests/source/async_iterators_test.go", Test: "TestS185AsyncIteratorRejections", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// PrefixUnaryExpression
	"prefix-unary.value-ops": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "positive"},
		{File: "compiler/capability/capability_test.go", Test: "TestUnaryNumericOperators", Kind: "positive"},
	},
	"prefix-unary.stmt-inc-dec": {
		{File: "tests/source/source_test.go", Test: "TestPrograms", Kind: "positive"},
	},
	"prefix-unary.value-inc-dec": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.inc-dec"},
	},

	// PostfixUnaryExpression
	"postfix-unary.stmt-inc-dec": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "diff-c99"},
	},
	"postfix-unary.value-inc-dec": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.inc-dec"},
	},

	// SpreadElement
	"spread.array-tuple-and-call": {
		{File: "tests/source/spread_in_test.go", Test: "TestS75ArrayAndTupleSpreadNodeDiff", Kind: "positive"},
		{File: "tests/source/spread_in_test.go", Test: "TestS75CallSpreadNodeDiff", Kind: "positive"},
	},
	"spread.generic-or-stdlib-call": {
		{File: "tests/source/spread_in_test.go", Test: "TestS75NegativeRejects", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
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
		{File: "tests/source/source_test.go", Test: "TestPrograms", Kind: "positive"},
	},
	"var-stmt.block-const-let-using": {
		{File: "compiler/capability/capability_test.go", Test: "TestLocalLetAllowed", Kind: "positive"},
		{File: "tests/source/using_resource_test.go", Test: "TestS186ExplicitResourceManagement", Kind: "positive"},
	},
	"var-stmt.module-let": {
		{File: "compiler/capability/capability_test.go", Test: "TestModuleLetRejected", Kind: "negative", DiagCode: "cap.module-let"},
	},
	"var-stmt.var-decl": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},
	"var-stmt.multi-declarator": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// IfStatement
	"if-stmt.function-block": {
		{File: "compiler/capability/capability_test.go", Test: "TestIfAndLocalConst", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "diff-c99"},
	},
	"if-stmt.module-top-level": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// ForStatement
	"for-stmt.bounded-loop": {
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "diff-c99"},
	},
	"for-stmt.omitted-cond": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},
	"for-stmt.module-top-level": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// ForInStatement
	"for-in.static-object-class": {
		{File: "tests/source/for_in_decorators_test.go", Test: "TestS187ForInAndDecorators", Kind: "positive"},
	},
	"for-in.array": {
		{File: "tests/source/for_in_decorators_test.go", Test: "TestS187ForInAndDecorators", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},
	"for-in.module-top-level": {
		{File: "tests/source/for_in_decorators_test.go", Test: "TestS187ForInAndDecorators", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// ForOfStatement
	"for-of.sync-iterable": {
		{File: "tests/source/phase3c_iterators_generators_test.go", Test: "TestPhase3CIteratorsAndGeneratorsEndToEnd", Kind: "positive"},
	},
	"for-of.async-iterable": {
		{File: "tests/source/async_iterators_test.go", Test: "TestS185AsyncIteratorsAndGeneratorsEndToEnd", Kind: "positive"},
	},
	"for-of.destructured-target": {
		{File: "tests/source/async_iterators_test.go", Test: "TestS185AsyncIteratorRejections", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},
	"for-of.module-top-level": {
		{File: "tests/source/async_iterators_test.go", Test: "TestS185AsyncIteratorRejections", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// SwitchStatement
	"switch-stmt.exhaustive-and-empty-group": {
		{File: "tests/source/errors_test.go", Test: "TestS72BuiltinErrorSubtypesAndSwitch", Kind: "positive"},
		{File: "tests/source/backend_diff_extended_test.go", Test: "TestS132ExtendedBackendDiffGoForkVsC99", Kind: "diff-c99"},
	},
	"switch-stmt.non-empty-fallthrough": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.switch-fallthrough"},
	},

	// LabeledStatement
	"labeled-stmt.loop-or-switch": {
		{File: "tests/source/errors_test.go", Test: "TestS71ErrorsAndUnwinding", Kind: "positive"},
	},
	"labeled-stmt.block-or-if": {
		{File: "tests/source/source_test.go", Test: "TestErrors", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// FunctionDeclaration
	"func-decl.top-level": {
		{File: "tests/source/enum_overload_modules_test.go", Test: "TestS76FunctionAndMethodOverloads", Kind: "positive"},
		{File: "tests/source/backend_diff_test.go", Test: "TestS103DifferentialGoForkVsC99Backend", Kind: "diff-c99"},
	},
	"func-decl.nested": {
		{File: "compiler/capability/capability_test.go", Test: "TestFunctionDeclarationSkeletonRejected", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// ClassDeclaration
	"class-decl.top-level": {
		{File: "tests/source/classes_test.go", Test: "TestS73ClassCoreAndNodeDiff", Kind: "positive"},
		{File: "tests/source/stage22_s224_test.go", Test: "TestS224ExpressionsAndStaticBlocks", Kind: "diff-c99"},
	},
	"class-decl.local-block": {
		{File: "tests/source/classes_test.go", Test: "TestS73ClassSourceAndCapabilityRejects", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},

	// EnumDeclaration
	"enum-decl.top-level-deterministic": {
		{File: "tests/source/enum_overload_modules_test.go", Test: "TestS76EnumNumericAndString", Kind: "positive"},
	},
	"enum-decl.const-or-computed": {
		{File: "tests/source/enum_overload_modules_test.go", Test: "TestS76NegativeRejects", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
	},
	"enum-decl.local-block": {
		{File: "tests/source/enum_overload_modules_test.go", Test: "TestS76NegativeRejects", Kind: "negative", DiagCode: "cap.unsupported-syntax"},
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

// RuntimeEvidenceReport 汇总消费 `go test -json` 运行日志后的动态核验结果。
type RuntimeEvidenceReport struct {
	TotalForms    int
	PassedForms   int
	FailedForms   []string
	MissingForms  []string
	PassedTests   int
	FailedTests   int
	SkippedTests  int
}

type goTestJSONEvent struct {
	Action  string `json:"Action"`
	Package string `json:"Package"`
	Test    string `json:"Test"`
}

// verifyTestReport 消费 `go test -json` 生成的 NDJSON 测试报告，
// 反向核验 GrammarForm.Evidence 中绑定的测试函数是否真实运行并通过。
func verifyTestReport(reportPath string, inv *Inventory, requireAll bool) (RuntimeEvidenceReport, error) {
	f, err := os.Open(reportPath)
	if err != nil {
		return RuntimeEvidenceReport{}, fmt.Errorf("无法打开测试报告 %s: %w", reportPath, err)
	}
	defer f.Close()

	testStatus := make(map[string]string) // testName -> "pass" | "fail" | "skip"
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
		if ev.Test == "" || strings.Contains(ev.Test, "/") {
			continue // 顶层测试函数级别汇总
		}
		switch ev.Action {
		case "pass", "fail", "skip":
			if ev.Action == "fail" || testStatus[ev.Test] != "fail" {
				testStatus[ev.Test] = ev.Action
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
			formPassed := false
			for _, ev := range gf.Evidence {
				st := testStatus[ev.Test]
				if !seenTest[ev.Test] {
					seenTest[ev.Test] = true
					switch st {
					case "pass":
						rep.PassedTests++
					case "fail":
						rep.FailedTests++
					case "skip":
						rep.SkippedTests++
					}
				}
				if st == "fail" {
					formFailed = true
				} else if st == "pass" {
					formPassed = true
				}
			}
			switch {
			case formFailed:
				rep.FailedForms = append(rep.FailedForms, gf.ID)
			case formPassed:
				rep.PassedForms++
			default:
				rep.MissingForms = append(rep.MissingForms, gf.ID)
			}
		}
	}

	if len(rep.FailedForms) > 0 {
		return rep, fmt.Errorf("测试报告中存在 %d 个失败的 GrammarForm 证据：%s", len(rep.FailedForms), strings.Join(rep.FailedForms, ", "))
	}
	if requireAll && len(rep.MissingForms) > 0 {
		return rep, fmt.Errorf("严格运行证据模式下仍有 %d 个 GrammarForm 未在测试报告中执行：%s", len(rep.MissingForms), strings.Join(rep.MissingForms, ", "))
	}
	return rep, nil
}
