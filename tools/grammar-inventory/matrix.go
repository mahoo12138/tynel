package main

import (
	"fmt"

	"github.com/Mahoo12138/tynel/compiler/backend"
)

func resolveSpec(uk UpstreamKind) (NodeSpec, error) {
	switch uk.Group {
	case "parse-tree":
		spec, ok := parseTreeSpecs[uk.Name]
		if !ok {
			return NodeSpec{}, fmt.Errorf("上游 parse-tree 节点 %s (%s) 未在 spec.go 中登记", uk.Kind, uk.Section)
		}
		return spec, nil
	case "token":
		if spec, ok := semanticTokenSpecs[uk.Name]; ok {
			return spec, nil
		}
		return NodeSpec{
			Status: "lexical", Parser: "lexical", SEMA: "n/a", Capability: "n/a", Lowering: "n/a",
			Notes: "词法分隔符、空白/注释 Trivia 或纯语法上下文关键字，不构成独立 AST 语义节点",
		}, nil
	case "jsdoc":
		return NodeSpec{
			Status: "erased", Parser: "ignored", SEMA: "n/a", Capability: "erased", Lowering: "erased",
			Notes: "JSDoc 注释节点由前端解析供 docgen/LSP 消费，不参与运行时编译",
		}, nil
	case "internal":
		return NodeSpec{
			Status: "internal", Parser: "internal", SEMA: "n/a", Capability: "n/a", Lowering: "n/a",
			Notes: "上游解析器/转换器内部合成节点，不出现在标准 TypeScript 源码 AST 中",
		}, nil
	default:
		return NodeSpec{}, fmt.Errorf("未知分组 %q（节点 %s）", uk.Group, uk.Kind)
	}
}

func lookupOpLevel(backendName string, m *backend.FeatureMatrix, op string) (backend.SupportLevel, error) {
	if lvl, ok := m.StmtOps[op]; ok {
		return lvl, nil
	}
	if lvl, ok := m.ExprOps[op]; ok {
		return lvl, nil
	}
	return "", fmt.Errorf("后端 %s FeatureMatrix 未声明 NIR 操作码 %q", backendName, op)
}

// computeBackendStatus 依据 NIRRequires / NIRAlternatives / NIRTypes / NIRFeature
// 精确计算后端支持状态，避免将“包含必填不支持操作码的多操作码节点”误判为 limited：
//   - NIRRequires / NIRTypes / NIRFeature 中任意一项为 unsupported -> 整体 unsupported；
//   - NIRAlternatives 表示存在不同 lowering 路径：全部 unsupported -> unsupported；
//     部分 supported/limited 且部分 unsupported（或存在 limited）-> limited；全部 full -> supported。
func computeBackendStatus(backendName string, m *backend.FeatureMatrix, spec NodeSpec) (string, error) {
	switch spec.Status {
	case "lexical", "internal":
		return "n/a", nil
	case "erased":
		return "erased", nil
	case "rejected", "planned", "deferred", "not-targeted":
		return "unsupported", nil
	}
	noDeps := len(spec.NIRRequires) == 0 && len(spec.NIRAlternatives) == 0 && len(spec.NIRTypes) == 0 && spec.NIRFeature == ""
	if spec.Lowering == "erased" && noDeps {
		return "erased", nil
	}
	if noDeps {
		return "supported", nil
	}

	reqLimited := false
	for _, op := range spec.NIRRequires {
		lvl, err := lookupOpLevel(backendName, m, op)
		if err != nil {
			return "", err
		}
		if lvl == backend.SupportUnsupported {
			return "unsupported", nil
		}
		if lvl == backend.SupportLimited {
			reqLimited = true
		}
	}
	for _, tk := range spec.NIRTypes {
		lvl, ok := m.TypeKinds[tk]
		if !ok {
			return "", fmt.Errorf("后端 %s FeatureMatrix.TypeKinds 缺少键 %q", backendName, tk)
		}
		if lvl == backend.SupportUnsupported {
			return "unsupported", nil
		}
		if lvl == backend.SupportLimited {
			reqLimited = true
		}
	}
	if spec.NIRFeature != "" {
		lvl, ok := m.Features[spec.NIRFeature]
		if !ok {
			return "", fmt.Errorf("后端 %s FeatureMatrix.Features 缺少键 %q", backendName, spec.NIRFeature)
		}
		if lvl == backend.SupportUnsupported {
			return "unsupported", nil
		}
		if lvl == backend.SupportLimited {
			reqLimited = true
		}
	}

	if len(spec.NIRAlternatives) > 0 {
		altFull := 0
		altLimited := 0
		altUnsupported := 0
		for _, op := range spec.NIRAlternatives {
			lvl, err := lookupOpLevel(backendName, m, op)
			if err != nil {
				return "", err
			}
			switch lvl {
			case backend.SupportFull:
				altFull++
			case backend.SupportLimited:
				altLimited++
			case backend.SupportUnsupported:
				altUnsupported++
			}
		}
		if altFull == 0 && altLimited == 0 {
			return "unsupported", nil
		}
		if altUnsupported > 0 || altLimited > 0 {
			return "limited", nil
		}
	}

	if reqLimited {
		return "limited", nil
	}
	return "supported", nil
}
