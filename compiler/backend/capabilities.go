package backend

import "github.com/Mahoo12138/tynel/compiler/diagnostic"

// SupportLevel 表示后端对某项中间表示操作或语言特性的支持等级。
type SupportLevel string

const (
	SupportFull        SupportLevel = "supported"
	SupportLimited     SupportLevel = "limited"
	SupportErased      SupportLevel = "erased"
	SupportUnsupported SupportLevel = "unsupported"
)

// FeatureMatrix 声明原生后端对复合类型、语句操作码、表达式操作码及高层语言特性的支持矩阵。
type FeatureMatrix struct {
	TypeKinds map[string]SupportLevel `json:"typeKinds,omitempty"`
	StmtOps   map[string]SupportLevel `json:"stmtOps,omitempty"`
	ExprOps   map[string]SupportLevel `json:"exprOps,omitempty"`
	Features  map[string]SupportLevel `json:"features,omitempty"`
}

// Supports 报告矩阵给定分组中是否存在受支持的键。
func (m *FeatureMatrix) Supports(group map[string]SupportLevel, key string) bool {
	if m == nil || len(group) == 0 {
		return true
	}
	lvl, ok := group[key]
	if !ok {
		return false
	}
	return lvl == SupportFull || lvl == SupportLimited
}

// UnsupportedTypeDiagnostic 构造不支持复合类型的能力诊断。
func UnsupportedTypeDiagnostic(backendName, kind string, id int, name string) error {
	return diagnostic.New(diagnostic.Capability, "backend.unsupported-nir-type",
		"后端 %q 不支持 NIR 复合类型 %q（type #%d %q）", backendName, kind, id, name).
		WithStage(diagnostic.StageBuild)
}

// UnsupportedFeatureDiagnostic 构造不支持高层特性的能力诊断。
func UnsupportedFeatureDiagnostic(backendName, feature, detail, file string, line, col int) error {
	d := diagnostic.New(diagnostic.Capability, "backend.unsupported-nir-feature",
		"后端 %q 不支持 NIR 特性 %q（%s）", backendName, feature, detail).
		WithStage(diagnostic.StageBuild)
	if file != "" && line > 0 {
		d = d.At(file, line, col)
	}
	return d
}

// UnsupportedOpDiagnostic 构造不支持语句或表达式操作码的能力诊断。
func UnsupportedOpDiagnostic(backendName, kind, op, file string, line, col int) error {
	d := diagnostic.New(diagnostic.Capability, "backend.unsupported-nir-op",
		"后端 %q 不支持 NIR %s操作码 %q", backendName, kind, op).
		WithStage(diagnostic.StageBuild)
	if file != "" && line > 0 {
		d = d.At(file, line, col)
	}
	return d
}
