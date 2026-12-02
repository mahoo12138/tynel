package testrunner

import (
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

const SuiteInitName = "__tynel_suite_init"

// InjectDispatcher 在合并降低后的 NIR 模块上将原入口重命名为 __tynel_suite_init，并生成
// 受 nir.Verify 验证的测试分派 main 入口：先执行原模块初始化入口，再按命令行首个参数
// 分派到对应的 `m0$<caseName>()`。
func InjectDispatcher(mod *nir.Module, cases []string) (*nir.Module, error) {
	if mod == nil {
		return nil, diagnostic.New(diagnostic.Internal, "test.nil-nir", "测试 NIR 模块为空")
	}
	if len(cases) == 0 {
		return nil, diagnostic.New(diagnostic.Internal, "test.empty-cases", "测试分派器至少需要一个用例")
	}

	funcs := append([]nir.Function(nil), mod.Functions...)
	prevEntry := mod.Entry
	if prevEntry != "" {
		for i := range funcs {
			if funcs[i].Name == prevEntry {
				funcs[i].Name = SuiteInitName
				prevEntry = SuiteInitName
				break
			}
		}
	}

	funcsByName := make(map[string]nir.Function, len(funcs))
	for _, fn := range funcs {
		funcsByName[fn.Name] = fn
	}
	if _, ok := funcsByName["main"]; ok {
		return nil, diagnostic.New(diagnostic.Source, "test.reserved-name", "函数名 \"main\" 为原生入口保留符号")
	}
	typesByID := make(map[int]nir.TypeDef, len(mod.Types))
	for _, td := range mod.Types {
		typesByID[td.ID] = td
	}
	isAsyncVoid := func(resID int) bool {
		td, ok := typesByID[resID]
		return ok && td.Kind == nir.TypeKindPromise && td.Element == nir.TypeVoid
	}

	asyncCases := make(map[string]bool, len(cases))
	for _, caseName := range cases {
		targetName := "m0$" + caseName
		fn, ok := funcsByName[targetName]
		if !ok {
			return nil, diagnostic.New(diagnostic.Source, "test.bad-signature",
				"导出测试函数 %q 不能包含泛型类型参数且必须为具体顶层函数", caseName)
		}
		if len(fn.Params) != 0 || (fn.Result != nir.TypeVoid && !isAsyncVoid(fn.Result)) {
			return nil, diagnostic.New(diagnostic.Source, "test.bad-signature",
				"导出测试函数 %q 必须无参数且返回 void 或 Promise<void>", caseName)
		}
		if isAsyncVoid(fn.Result) {
			asyncCases[caseName] = true
		}
	}

	dispatchStmts := make([]nir.Stmt, 0, len(cases)+3)
	zero := nir.Number(0)
	dispatchStmts = append(dispatchStmts, nir.Stmt{
		Op:   nir.OpLet,
		Name: "_tynel_case",
		Value: &nir.Expr{
			Op:       nir.OpNative,
			Function: "tynel.process.arg_at",
			Args:     []nir.Expr{zero},
			Type:     nir.TypeString,
		},
	})
	for _, caseName := range cases {
		lit := nir.String(caseName)
		cond := nir.Expr{
			Op:       nir.OpCompare,
			Operator: "===",
			Left:     &nir.Expr{Op: nir.OpLocal, Name: "_tynel_case"},
			Right:    &lit,
		}
		callExpr := &nir.Expr{Op: nir.OpCall, Function: "m0$" + caseName}
		if asyncCases[caseName] {
			callExpr = &nir.Expr{Op: nir.OpAwait, Operand: callExpr, Type: nir.TypeVoid}
		}
		dispatchStmts = append(dispatchStmts, nir.Stmt{
			Op:   nir.OpIf,
			Cond: &cond,
			Then: []nir.Stmt{
				{
					Op:    nir.OpDiscard,
					Value: callExpr,
				},
				{Op: nir.OpReturn},
			},
		})
	}
	unknownMsg := nir.String("未知测试用例")
	dispatchStmts = append(dispatchStmts,
		nir.Stmt{
			Op: nir.OpDiscard,
			Value: &nir.Expr{
				Op:       nir.OpNative,
				Function: "tynel.test.fail",
				Args:     []nir.Expr{unknownMsg},
				Type:     nir.TypeVoid,
			},
		},
		nir.Stmt{Op: nir.OpReturn},
	)

	zeroCmp := nir.Number(0)
	hasArg := nir.Expr{
		Op:       nir.OpCompare,
		Operator: ">",
		Left:     &nir.Expr{Op: nir.OpLocal, Name: "_tynel_argc"},
		Right:    &zeroCmp,
	}

	body := make([]nir.Stmt, 0, 4)
	if prevEntry != "" {
		body = append(body, nir.Stmt{
			Op:    nir.OpDiscard,
			Value: &nir.Expr{Op: nir.OpCall, Function: prevEntry},
		})
	}
	body = append(body,
		nir.Stmt{
			Op:   nir.OpLet,
			Name: "_tynel_argc",
			Value: &nir.Expr{
				Op:       nir.OpNative,
				Function: "tynel.process.arg_count",
				Args:     []nir.Expr{},
				Type:     nir.TypeNumber,
			},
		},
		nir.Stmt{
			Op:   nir.OpIf,
			Cond: &hasArg,
			Then: dispatchStmts,
		},
		nir.Stmt{Op: nir.OpReturn},
	)

	cloned := *mod
	cloned.Entry = "main"
	cloned.Functions = append(funcs, nir.Function{
		Name:   "main",
		Params: []nir.Param{},
		Result: nir.TypeVoid,
		Body:   body,
	})
	if err := nir.Verify(&cloned); err != nil {
		return nil, err
	}
	return &cloned, nil
}
