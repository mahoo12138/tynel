package backend

import (
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// SupportLevel 表示后端对某项 NIR 操作或语言特性的支持等级。
type SupportLevel string

const (
	SupportFull        SupportLevel = "supported"
	SupportLimited     SupportLevel = "limited"
	SupportUnsupported SupportLevel = "unsupported"
)

// FeatureMatrix 声明原生后端对 NIR 复合类型、语句操作码、表达式操作码及高层语言特性的支持矩阵。
type FeatureMatrix struct {
	TypeKinds map[string]SupportLevel `json:"typeKinds,omitempty"`
	StmtOps   map[string]SupportLevel `json:"stmtOps,omitempty"`
	ExprOps   map[string]SupportLevel `json:"exprOps,omitempty"`
	Features  map[string]SupportLevel `json:"features,omitempty"`
}

func isSupported(m map[string]SupportLevel, key string) bool {
	if len(m) == 0 {
		return true
	}
	lvl, ok := m[key]
	if !ok {
		return false
	}
	return lvl == SupportFull || lvl == SupportLimited
}

// CheckModuleSupport 在代码生成与调用外部编译器之前扫描 NIR 模块，
// 核对所需类型、语句操作码、表达式操作码与语言特性是否均在后端能力矩阵内。
// 发现不支持项时返回包含 backend 名称、NIR op/特性与源码位置（若有）的结构化能力诊断。
func CheckModuleSupport(backendName string, matrix *FeatureMatrix, mod *nir.Module) error {
	if matrix == nil || mod == nil {
		return nil
	}
	for _, td := range mod.Types {
		if !isSupported(matrix.TypeKinds, td.Kind) {
			return diagnostic.New(diagnostic.Capability, "backend.unsupported-nir-type",
				"后端 %q 不支持 NIR 复合类型 %q（type #%d %q）", backendName, td.Kind, td.ID, td.Name).
				WithStage(diagnostic.StageBuild)
		}
	}
	for i := range mod.Functions {
		fn := &mod.Functions[i]
		if fn.Async && !isSupported(matrix.Features, "async") {
			d := diagnostic.New(diagnostic.Capability, "backend.unsupported-nir-feature",
				"后端 %q 不支持 NIR 特性 \"async\"（函数 %q）", backendName, fn.Name).
				WithStage(diagnostic.StageBuild)
			if fn.Pos != nil {
				d = d.At(fn.Pos.File, fn.Pos.Line, fn.Pos.Column)
			}
			return d
		}
		if err := checkStmts(backendName, matrix, fn.Body); err != nil {
			return err
		}
	}
	return nil
}

func checkStmts(backendName string, matrix *FeatureMatrix, stmts []nir.Stmt) error {
	for i := range stmts {
		st := &stmts[i]
		if !isSupported(matrix.StmtOps, st.Op) {
			d := diagnostic.New(diagnostic.Capability, "backend.unsupported-nir-op",
				"后端 %q 不支持 NIR 语句操作码 %q", backendName, st.Op).
				WithStage(diagnostic.StageBuild)
			if st.Pos != nil {
				d = d.At(st.Pos.File, st.Pos.Line, st.Pos.Column)
			}
			return d
		}
		for _, ex := range []*nir.Expr{st.Object, st.Value, st.Cond, st.Left, st.ThenValue, st.ElseValue, st.Index} {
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

func checkExpr(backendName string, matrix *FeatureMatrix, ex *nir.Expr) error {
	if ex == nil {
		return nil
	}
	if !isSupported(matrix.ExprOps, ex.Op) {
		d := diagnostic.New(diagnostic.Capability, "backend.unsupported-nir-op",
			"后端 %q 不支持 NIR 表达式操作码 %q", backendName, ex.Op).
			WithStage(diagnostic.StageBuild)
		if ex.Pos != nil {
			d = d.At(ex.Pos.File, ex.Pos.Line, ex.Pos.Column)
		}
		return d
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
