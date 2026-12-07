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

func computeBackendStatus(backendName string, m *backend.FeatureMatrix, spec NodeSpec) (string, error) {
	switch spec.Status {
	case "lexical", "internal":
		return "n/a", nil
	case "erased":
		return "erased", nil
	case "rejected", "planned", "deferred", "not-targeted":
		return "unsupported", nil
	}
	if spec.Lowering == "erased" && len(spec.NIROps) == 0 && len(spec.NIRTypes) == 0 && spec.NIRFeature == "" {
		return "erased", nil
	}
	if len(spec.NIROps) == 0 && len(spec.NIRTypes) == 0 && spec.NIRFeature == "" {
		return "supported", nil
	}

	hasUnsupported := false
	hasLimited := false
	checkKey := func(group map[string]backend.SupportLevel, groupName, key string) error {
		lvl, ok := group[key]
		if !ok {
			return fmt.Errorf("后端 %s FeatureMatrix.%s 缺少键 %q", backendName, groupName, key)
		}
		if lvl == backend.SupportUnsupported {
			hasUnsupported = true
		} else if lvl == backend.SupportLimited {
			hasLimited = true
		}
		return nil
	}

	for _, op := range spec.NIROps {
		if _, ok := m.StmtOps[op]; ok {
			if err := checkKey(m.StmtOps, "StmtOps", op); err != nil {
				return "", err
			}
		} else if _, ok := m.ExprOps[op]; ok {
			if err := checkKey(m.ExprOps, "ExprOps", op); err != nil {
				return "", err
			}
		} else {
			return "", fmt.Errorf("后端 %s FeatureMatrix 未声明 NIR 操作码 %q", backendName, op)
		}
	}
	for _, tk := range spec.NIRTypes {
		if err := checkKey(m.TypeKinds, "TypeKinds", tk); err != nil {
			return "", err
		}
	}
	if spec.NIRFeature != "" {
		if err := checkKey(m.Features, "Features", spec.NIRFeature); err != nil {
			return "", err
		}
	}

	if hasUnsupported {
		if len(spec.NIROps)+len(spec.NIRTypes) > 1 && spec.NIRFeature == "" {
			return "limited", nil
		}
		return "unsupported", nil
	}
	if hasLimited {
		return "limited", nil
	}
	return "supported", nil
}
