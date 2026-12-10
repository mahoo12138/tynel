package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

// BuildInventory 扫描上游 kind_generated.go 以及 Tynel 六层源码与后端 FeatureMatrix，构造完整覆盖矩阵。
func BuildInventory(root string, opts BuildOptions) (*Inventory, UpstreamProvenance, error) {
	kinds, prov, err := loadUpstreamKinds(root, opts)
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}
	adapterFiles, err := loadGoSources(root, filepath.Join("bridge", "tsgo", "_adapter"))
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}
	semaFiles, err := loadGoSources(root, filepath.Join("compiler", "sema"))
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}
	capFiles, err := loadGoSources(root, filepath.Join("compiler", "capability"))
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}
	lowerFiles, err := loadGoSources(root, filepath.Join("compiler", "lower"))
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}

	gfMatrix, err := parseFeatureMatrix(filepath.Join(root, "internal", "backend", "gofork", "gofork.go"))
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}
	c99Matrix, err := parseFeatureMatrix(filepath.Join(root, "internal", "backend", "c99", "c99.go"))
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}

	summary := Summary{
		TotalUpstreamKinds: len(kinds),
		ByGroup:            make(map[string]int),
		ByStatus:           make(map[string]int),
		ParseTreeByStatus:  make(map[string]int),
		SemanticTokStatus:  make(map[string]int),
		Forms: FormSummary{
			ByStatus: make(map[string]int),
		},
	}

	nodes := make([]NodeEntry, 0, len(kinds))
	seenKinds := make(map[string]bool, len(kinds))
	seenParseTree := make(map[string]bool)

	for _, item := range kinds {
		seenKinds[item.Name] = true
		summary.ByGroup[item.Group]++
		spec, err := resolveSpec(item)
		if err != nil {
			return nil, UpstreamProvenance{}, err
		}
		if item.Group == "parse-tree" {
			seenParseTree[item.Name] = true
		}

		gfStatus, err := computeBackendStatus("gofork", gfMatrix, spec)
		if err != nil {
			return nil, UpstreamProvenance{}, fmt.Errorf("节点 %s: %w", item.Name, err)
		}
		c99Status, err := computeBackendStatus("c99", c99Matrix, spec)
		if err != nil {
			return nil, UpstreamProvenance{}, fmt.Errorf("节点 %s: %w", item.Name, err)
		}

		forms, aggStatus, err := buildNodeForms(item.Name, spec, gfMatrix, c99Matrix)
		if err != nil {
			return nil, UpstreamProvenance{}, fmt.Errorf("节点 %s: %w", item.Name, err)
		}
		if len(forms) > 0 {
			summary.Forms.MultiFormKinds++
			summary.Forms.TotalForms += len(forms)
			for _, f := range forms {
				summary.Forms.ByStatus[f.Status]++
				if f.Status == "supported" {
					summary.Forms.SupportedForms++
				} else {
					summary.Forms.RestrictedForms++
				}
			}
		}

		entry := NodeEntry{
			ID:      item.ID,
			Kind:    item.Kind,
			Name:    item.Name,
			Group:   item.Group,
			Section: item.Section,
			Status:  aggStatus,
			Layers: LayerCoverage{
				Parser:          spec.Parser,
				SEMA:            spec.SEMA,
				Capability:      spec.Capability,
				DiagCode:        spec.DiagCode,
				Lowering:        spec.Lowering,
				NIRRequires:     spec.NIRRequires,
				NIRAlternatives: spec.NIRAlternatives,
				NIRTypes:        spec.NIRTypes,
				NIRFeature:      spec.NIRFeature,
				GoFork:          gfStatus,
				C99:             c99Status,
			},
			Forms: forms,
			SourceLocations: SourceLocations{
				Adapter:    scanAdapterRefs(adapterFiles, item.Kind, item.Name),
				SEMA:       scanQuotedRefs(semaFiles, item.Name),
				Capability: scanQuotedRefs(capFiles, item.Name),
				Lowering:   scanQuotedRefs(lowerFiles, item.Name),
			},
			Notes: spec.Notes,
		}
		nodes = append(nodes, entry)

		summary.ByStatus[entry.Status]++
		if item.Group == "parse-tree" {
			summary.ParseTreeByStatus[entry.Status]++
		}
		if _, isSemTok := semanticTokenSpecs[item.Name]; isSemTok {
			summary.SemanticTokStatus[entry.Status]++
		}
		switch entry.Status {
		case "planned":
			summary.PlannedGaps = append(summary.PlannedGaps, item.Name)
		case "deferred":
			summary.DeferredGaps = append(summary.DeferredGaps, item.Name)
		case "rejected":
			summary.RejectedNodes = append(summary.RejectedNodes, item.Name)
		case "not-targeted":
			summary.NotTargetedNodes = append(summary.NotTargetedNodes, item.Name)
		}
	}

	for name := range parseTreeSpecs {
		if !seenParseTree[name] {
			return nil, UpstreamProvenance{}, fmt.Errorf("parseTreeSpecs 包含未知或非 parse-tree 节点 %q", name)
		}
	}
	for name := range kindFormSpecs {
		if !seenKinds[name] {
			return nil, UpstreamProvenance{}, fmt.Errorf("kindFormSpecs 包含未知的上游节点 %q", name)
		}
	}
	if err := validateFormClosure(nodes); err != nil {
		return nil, UpstreamProvenance{}, err
	}
	prodSummary, err := validateAndAttachProductions(root, opts, nodes)
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}
	evSummary, err := validateAndAttachEvidence(root, nodes)
	if err != nil {
		return nil, UpstreamProvenance{}, err
	}
	summary.Forms.Productions = prodSummary
	summary.Forms.Evidence = evSummary
	summary.GapCount = len(summary.PlannedGaps) + len(summary.DeferredGaps)

	return &Inventory{
		SchemaVersion:      inventorySchema,
		UpstreamRepo:       prov.Repo,
		UpstreamTag:        prov.Tag,
		UpstreamCommit:     prov.Commit,
		UpstreamKindSHA256: prov.KindSHA256,
		NIRSchema:          nir.SchemaVersion,
		Summary:            summary,
		Nodes:              nodes,
	}, prov, nil
}

// parseFeatureMatrix 使用标准库 go/parser 从后端源码中精确解析 FeatureMatrix() 返回值。
func parseFeatureMatrix(filePath string) (*backend.FeatureMatrix, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("解析后端矩阵 %s 失败: %w", filePath, err)
	}
	nirConsts := nirConstMap()
	levelConsts := map[string]backend.SupportLevel{
		"SupportFull":        backend.SupportFull,
		"SupportLimited":     backend.SupportLimited,
		"SupportErased":      backend.SupportErased,
		"SupportUnsupported": backend.SupportUnsupported,
	}

	out := &backend.FeatureMatrix{
		TypeKinds: make(map[string]backend.SupportLevel),
		StmtOps:   make(map[string]backend.SupportLevel),
		ExprOps:   make(map[string]backend.SupportLevel),
		Features:  make(map[string]backend.SupportLevel),
	}

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Name.Name != "FeatureMatrix" || fn.Body == nil {
			continue
		}
		for _, st := range fn.Body.List {
			ret, ok := st.(*ast.ReturnStmt)
			if !ok || len(ret.Results) != 1 {
				continue
			}
			unary, ok := ret.Results[0].(*ast.UnaryExpr)
			if !ok {
				continue
			}
			cl, ok := unary.X.(*ast.CompositeLit)
			if !ok {
				continue
			}
			for _, elt := range cl.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				fieldIdent, ok := kv.Key.(*ast.Ident)
				if !ok {
					continue
				}
				mapLit, ok := kv.Value.(*ast.CompositeLit)
				if !ok {
					continue
				}
				var target map[string]backend.SupportLevel
				switch fieldIdent.Name {
				case "TypeKinds":
					target = out.TypeKinds
				case "StmtOps":
					target = out.StmtOps
				case "ExprOps":
					target = out.ExprOps
				case "Features":
					target = out.Features
				default:
					continue
				}
				for _, entry := range mapLit.Elts {
					ekv, ok := entry.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					keyStr, ok := resolveKeyExpr(ekv.Key, nirConsts)
					if !ok {
						continue
					}
					valSel, ok := ekv.Value.(*ast.SelectorExpr)
					if !ok {
						continue
					}
					if lvl, ok := levelConsts[valSel.Sel.Name]; ok {
						target[keyStr] = lvl
					}
				}
			}
		}
	}
	if len(out.StmtOps) == 0 || len(out.ExprOps) == 0 {
		return nil, fmt.Errorf("未能从 %s 解析出 FeatureMatrix", filePath)
	}
	return out, nil
}

func resolveKeyExpr(expr ast.Expr, nirConsts map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		return strings.Trim(e.Value, `"`), true
	case *ast.SelectorExpr:
		if v, ok := nirConsts[e.Sel.Name]; ok {
			return v, true
		}
	}
	return "", false
}

func nirConstMap() map[string]string {
	return map[string]string{
		"TypeKindObject":        nir.TypeKindObject,
		"TypeKindArray":         nir.TypeKindArray,
		"TypeKindList":          nir.TypeKindList,
		"TypeKindMap":           nir.TypeKindMap,
		"TypeKindSet":           nir.TypeKindSet,
		"TypeKindStringBuilder": nir.TypeKindStringBuilder,
		"TypeKindBytes":         nir.TypeKindBytes,
		"TypeKindError":         nir.TypeKindError,
		"TypeKindPromise":       nir.TypeKindPromise,
		"TypeKindTuple":         nir.TypeKindTuple,
		"TypeKindUnion":         nir.TypeKindUnion,
		"TypeKindIntersect":     nir.TypeKindIntersect,
		"TypeKindFunction":      nir.TypeKindFunction,
		"TypeKindConstructor":   nir.TypeKindConstructor,
		"OpReturn":              nir.OpReturn,
		"OpPrint":               nir.OpPrint,
		"OpLet":                 nir.OpLet,
		"OpDiscard":             nir.OpDiscard,
		"OpIf":                  nir.OpIf,
		"OpShort":               nir.OpShort,
		"OpSelect":              nir.OpSelect,
		"OpSet":                 nir.OpSet,
		"OpSetGlobal":           nir.OpSetGlobal,
		"OpSetField":            nir.OpSetField,
		"OpSetIndex":            nir.OpSetIndex,
		"OpAlloc":               nir.OpAlloc,
		"OpObject":              nir.OpObject,
		"OpArray":               nir.OpArray,
		"OpTuple":               nir.OpTuple,
		"OpIndex":               nir.OpIndex,
		"OpWrap":                nir.OpWrap,
		"OpUnwrap":              nir.OpUnwrap,
		"OpClosure":             nir.OpClosure,
		"OpClass":               nir.OpClass,
		"OpWhile":               nir.OpWhile,
		"OpBreak":               nir.OpBreak,
		"OpContinue":            nir.OpContinue,
		"OpThrow":               nir.OpThrow,
		"OpTry":                 nir.OpTry,
		"OpErrorAttach":         nir.OpErrorAttach,
		"OpErrorSetName":        nir.OpErrorSetName,
		"OpErrorUnwrap":         nir.OpErrorUnwrap,
		"OpNumber":              nir.OpNumber,
		"OpBool":                nir.OpBool,
		"OpString":              nir.OpString,
		"OpNull":                nir.OpNull,
		"OpUndefined":           nir.OpUndefined,
		"OpParam":               nir.OpParam,
		"OpLocal":               nir.OpLocal,
		"OpGlobal":              nir.OpGlobal,
		"OpCall":                nir.OpCall,
		"OpFunc":                nir.OpFunc,
		"OpInvoke":              nir.OpInvoke,
		"OpConstruct":           nir.OpConstruct,
		"OpInstanceOf":          nir.OpInstanceOf,
		"OpNative":              nir.OpNative,
		"OpBinary":              nir.OpBinary,
		"OpConcat":              nir.OpConcat,
		"OpStrlen":              nir.OpStrlen,
		"OpToString":            nir.OpToString,
		"OpLen":                 nir.OpLen,
		"OpField":               nir.OpField,
		"OpIs":                  nir.OpIs,
		"OpCompare":             nir.OpCompare,
		"OpNot":                 nir.OpNot,
		"OpUnary":               nir.OpUnary,
		"OpNewError":            nir.OpNewError,
		"OpErrorClassID":        nir.OpErrorClassID,
		"OpAwait":               nir.OpAwait,
		"OpPromiseResolve":      nir.OpPromiseResolve,
		"OpPromiseReject":       nir.OpPromiseReject,
		"OpPromiseAll":          nir.OpPromiseAll,
		"OpPromiseRace":         nir.OpPromiseRace,
		"OpPromiseAllSettled":   nir.OpPromiseAllSettled,
	}
}
