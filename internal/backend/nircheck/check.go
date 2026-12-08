package nircheck

import (
	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// Module 在代码生成与调用外部编译器之前扫描 NIR 模块，
// 核对所需类型、语句操作码、表达式操作码与语言特性是否均在后端能力矩阵内。
func Module(backendName string, matrix *backend.FeatureMatrix, mod *nir.Module) error {
	if matrix == nil || mod == nil {
		return nil
	}
	for _, td := range mod.Types {
		if !matrix.Supports(matrix.TypeKinds, td.Kind) {
			return backend.UnsupportedTypeDiagnostic(backendName, td.Kind, td.ID, td.Name)
		}
	}
	for i := range mod.Functions {
		fn := &mod.Functions[i]
		if fn.Async && !matrix.Supports(matrix.Features, "async") {
			file, line, col := "", 0, 0
			if fn.Pos != nil {
				file, line, col = fn.Pos.File, fn.Pos.Line, fn.Pos.Column
			}
			return backend.UnsupportedFeatureDiagnostic(backendName, "async", "函数 "+fn.Name, file, line, col)
		}
		if err := checkStmts(backendName, matrix, fn.Body); err != nil {
			return err
		}
	}
	return nil
}

func checkStmts(backendName string, matrix *backend.FeatureMatrix, stmts []nir.Stmt) error {
	for i := range stmts {
		st := &stmts[i]
		if !matrix.Supports(matrix.StmtOps, st.Op) {
			file, line, col := "", 0, 0
			if st.Pos != nil {
				file, line, col = st.Pos.File, st.Pos.Line, st.Pos.Column
			}
			return backend.UnsupportedOpDiagnostic(backendName, "语句", st.Op, file, line, col)
		}
		for _, ex := range []*nir.Expr{st.Parent, st.Object, st.Value, st.Cond, st.Left, st.ThenValue, st.ElseValue, st.Index} {
			if err := checkExpr(backendName, matrix, ex); err != nil {
				return err
			}
		}
		for j := range st.Fields {
			if err := checkExpr(backendName, matrix, &st.Fields[j].Value); err != nil {
				return err
			}
		}
		for j := range st.Items {
			if err := checkExpr(backendName, matrix, &st.Items[j]); err != nil {
				return err
			}
		}
		for _, sub := range [][]nir.Stmt{st.Then, st.Else, st.Right, st.CondPre, st.Body, st.Catch, st.Finally} {
			if err := checkStmts(backendName, matrix, sub); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkExpr(backendName string, matrix *backend.FeatureMatrix, ex *nir.Expr) error {
	if ex == nil {
		return nil
	}
	if !matrix.Supports(matrix.ExprOps, ex.Op) {
		file, line, col := "", 0, 0
		if ex.Pos != nil {
			file, line, col = ex.Pos.File, ex.Pos.Line, ex.Pos.Column
		}
		return backend.UnsupportedOpDiagnostic(backendName, "表达式", ex.Op, file, line, col)
	}
	for _, sub := range []*nir.Expr{ex.Callee, ex.Left, ex.Right, ex.Operand} {
		if err := checkExpr(backendName, matrix, sub); err != nil {
			return err
		}
	}
	for i := range ex.Args {
		if err := checkExpr(backendName, matrix, &ex.Args[i]); err != nil {
			return err
		}
	}
	return nil
}
