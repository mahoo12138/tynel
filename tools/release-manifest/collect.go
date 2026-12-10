package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

const (
	compilerVersion      = "0.1.0"
	compilerStage        = "Stage 25"
	compilerStageSummary = "全仓加固、RE2 正则字面量与 for-of 解构循环变量（冻结 NIR Schema 7 / Runtime ABI v4）"
	languageSpecVersion  = "tynel-lang/1.0"
)

// BuildOptions 控制 Release Manifest 采集行为。
type BuildOptions struct {
	StampHead bool
	GitSHA    string
}

var (
	hex40Re    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	wfNameRe   = regexp.MustCompile(`(?m)^name:\s*(.+?)\s*$`)
	wfTargetRe = regexp.MustCompile(`(?m)^\s*target:\s*([a-z0-9]+/[a-z0-9]+)\s*$`)
)

// BuildManifest 从当前仓库源码、锁文件、后端能力矩阵、Grammar Inventory 与验证目录
// 实时采集并构建统一的机器可读 ReleaseManifest。
func BuildManifest(root string, opts BuildOptions) (*ReleaseManifest, error) {
	gitSHA, err := resolveGitSHA(root, opts)
	if err != nil {
		return nil, err
	}

	lockPath := filepath.Join(root, filepath.FromSlash(lockFileRelPath))
	lock, err := toolchain.LoadLock(lockPath)
	if err != nil {
		return nil, fmt.Errorf("读取工具链锁文件 %s 失败: %w", lockFileRelPath, err)
	}
	frontendRepo, frontendArchiveSHA, err := loadFrontendExtras(lockPath)
	if err != nil {
		return nil, err
	}
	runtimeSHA, err := toolchain.RuntimeHash(root)
	if err != nil {
		return nil, fmt.Errorf("计算运行时哈希失败: %w", err)
	}

	gramSchema, gramSummary, err := loadGrammarInventorySummary(root)
	if err != nil {
		return nil, err
	}

	stdlibMods := stdlib.Modules()
	modEntries := make([]StdlibModuleEntry, 0, len(stdlibMods))
	for _, m := range stdlibMods {
		modEntries = append(modEntries, StdlibModuleEntry{
			Specifier:   m.Specifier,
			ExportCount: len(m.Exports),
			SHA256:      m.SHA256,
		})
	}

	tier1 := make([]string, 0, len(lock.Targets.Tier1))
	for _, t := range lock.Targets.Tier1 {
		tier1 = append(tier1, t.Name)
	}
	tier2 := make([]string, 0, len(lock.Targets.Tier2))
	for _, t := range lock.Targets.Tier2 {
		tier2 = append(tier2, t.Name)
	}

	backends, err := collectBackends(root)
	if err != nil {
		return nil, err
	}
	abiByBackend := make(map[string]string, len(backends))
	for _, b := range backends {
		abiByBackend[b.Name] = b.ABIVersion
	}

	validation, err := collectValidation(root)
	if err != nil {
		return nil, err
	}

	return &ReleaseManifest{
		SchemaVersion: manifestSchemaVersion,
		Compiler: CompilerInfo{
			Name:         "tynel",
			Version:      compilerVersion,
			Stage:        compilerStage,
			StageSummary: compilerStageSummary,
			GitSHA:       gitSHA,
			GitShortSHA:  shortHash(gitSHA, 7),
			CheckerModes: []string{
				"default (tsgo + sema)",
				"sema (TYNEL_CHECKER=sema)",
			},
			CLICommands: []string{
				"version", "init", "pkg", "fmt", "check", "test", "doc",
				"lsp", "build", "run", "debug", "profile", "dump", "build-ir", "toolchain",
			},
		},
		LanguageSpec: LanguageSpecInfo{
			Version:                languageSpecVersion,
			CharterDoc:             "LANGUAGE.md",
			CompatibilityDoc:       "docs/language/compatibility.md",
			SemanticsIndexDoc:      "docs/language/semantics/README.md",
			GrammarInventoryPath:   grammarInvRelPath,
			GrammarInventorySchema: gramSchema,
			GrammarSummary:         gramSummary,
		},
		Frontend: FrontendInfo{
			Name:          lock.Frontend.Name,
			Repository:    frontendRepo,
			Version:       lock.Frontend.Version,
			Commit:        lock.Frontend.Commit,
			License:       lock.Frontend.License,
			ArchiveSHA256: frontendArchiveSHA,
		},
		NIR: NIRInfo{
			SchemaVersion:            nir.SchemaVersion,
			ContractVersion:          nir.ContractVersion,
			Frozen:                   nir.Frozen,
			FrozenSchemaVersion:      nir.FrozenSchemaVersion,
			MinReadableSchemaVersion: nir.MinReadableSchemaVersion,
			Verifiers: []string{
				"compiler/nir (Go)",
				"internal/backend/nircheck (Self-hosted Tynel)",
			},
		},
		RuntimeABI: RuntimeABIInfo{
			Latest: abi.VersionV4String(),
			SupportedVersions: []string{
				abi.VersionString(),
				abi.VersionV2String(),
				abi.VersionV3String(),
				abi.VersionV4String(),
			},
			NativeABI:      natives.VersionString(),
			NativeBindings: len(natives.All()),
			NativeDigest:   natives.Digest(),
			ExitCodeRange:  "0..8",
			ByBackend:      abiByBackend,
		},
		StandardLibrary: StdlibInfo{
			Version:     stdlib.VersionString(),
			ModuleCount: len(stdlibMods),
			Digest:      stdlib.Digest(),
			Modules:     modEntries,
		},
		Toolchain: ToolchainInfo{
			Version:        lock.Fork.ToolchainVersion,
			LockFile:       lockFileRelPath,
			GoVersion:      lock.Go.Version,
			GoSourceCommit: lock.Go.SourceCommit,
			GoLicense:      lock.Go.License,
			PatchSetSHA256: lock.Fork.PatchSetSHA256,
			RuntimeSHA256:  runtimeSHA,
			HostTarget:     lock.Targets.Host,
			Tier1Targets:   tier1,
			Tier2Targets:   tier2,
		},
		Backends:   backends,
		Validation: validation,
	}, nil
}

func loadFrontendExtras(lockPath string) (string, string, error) {
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		return "", "", fmt.Errorf("读取锁文件前端扩展字段失败: %w", err)
	}
	var doc struct {
		Frontend struct {
			Repository string `json:"repository"`
			Archive    struct {
				SHA256 string `json:"sha256"`
			} `json:"archive"`
		} `json:"frontend"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", "", fmt.Errorf("解析锁文件前端扩展字段失败: %w", err)
	}
	return doc.Frontend.Repository, doc.Frontend.Archive.SHA256, nil
}

func resolveGitSHA(root string, opts BuildOptions) (string, error) {
	if s := strings.TrimSpace(opts.GitSHA); s != "" {
		if !hex40Re.MatchString(s) {
			return "", fmt.Errorf("--git-sha 必须是 40 位小写十六进制 SHA，收到 %q", s)
		}
		return s, nil
	}
	if !opts.StampHead {
		if existing, err := readExistingGitSHA(root); err == nil && hex40Re.MatchString(existing) {
			return existing, nil
		}
	}
	out, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", fmt.Errorf("无法读取 git HEAD SHA: %w", err)
	}
	sha := strings.TrimSpace(string(out))
	if !hex40Re.MatchString(sha) {
		return "", fmt.Errorf("git rev-parse HEAD 返回了非预期格式: %q", sha)
	}
	return sha, nil
}

func readExistingGitSHA(root string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(manifestOutRelPath)))
	if err != nil {
		return "", err
	}
	var partial struct {
		Compiler struct {
			GitSHA string `json:"gitSha"`
		} `json:"compiler"`
	}
	if err := json.Unmarshal(raw, &partial); err != nil {
		return "", err
	}
	return strings.TrimSpace(partial.Compiler.GitSHA), nil
}

// VerifyGitSHA 验证 manifest 中记录的 Git SHA 格式合法；若仓库存在 .git 目录则核实其为真实提交。
func VerifyGitSHA(root string, m *ReleaseManifest) error {
	if !hex40Re.MatchString(m.Compiler.GitSHA) {
		return fmt.Errorf("compiler.gitSha %q 不是合法的 40 位十六进制 SHA", m.Compiler.GitSHA)
	}
	if wantShort := shortHash(m.Compiler.GitSHA, 7); m.Compiler.GitShortSHA != wantShort {
		return fmt.Errorf("compiler.gitShortSha=%q 与 compiler.gitSha=%q 前缀 %q 不一致",
			m.Compiler.GitShortSHA, m.Compiler.GitSHA, wantShort)
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		cmd := exec.Command("git", "-C", root, "cat-file", "-e", m.Compiler.GitSHA+"^{commit}")
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("compiler.gitSha %s 在当前 Git 仓库中不存在: %w", m.Compiler.GitSHA, err)
		}
	}
	return nil
}

func loadGrammarInventorySummary(root string) (int, GrammarSummary, error) {
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(grammarInvRelPath)))
	if err != nil {
		return 0, GrammarSummary{}, fmt.Errorf("读取 Grammar Inventory %s 失败: %w", grammarInvRelPath, err)
	}
	var inv struct {
		SchemaVersion int `json:"schemaVersion"`
		Summary       struct {
			TotalUpstreamKinds int            `json:"totalUpstreamKinds"`
			ByGroup            map[string]int `json:"byGroup"`
			ParseTreeByStatus  map[string]int `json:"parseTreeByStatus"`
			SemanticTokStatus  map[string]int `json:"semanticTokenByStatus"`
			Forms              struct {
				TotalForms      int `json:"totalForms"`
				SupportedForms  int `json:"supportedForms"`
				RestrictedForms int `json:"restrictedForms"`
				Evidence        struct {
					TotalBindings     int `json:"totalBindings"`
					VerifiedTestFiles int `json:"verifiedTestFiles"`
					VerifiedTestFuncs int `json:"verifiedTestFuncs"`
				} `json:"evidence"`
			} `json:"forms"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(raw, &inv); err != nil {
		return 0, GrammarSummary{}, fmt.Errorf("解析 Grammar Inventory %s 失败: %w", grammarInvRelPath, err)
	}
	return inv.SchemaVersion, GrammarSummary{
		TotalUpstreamKinds:     inv.Summary.TotalUpstreamKinds,
		ParseTreeKinds:         inv.Summary.ByGroup["parse-tree"],
		ParseTreeSupported:     inv.Summary.ParseTreeByStatus["supported"],
		ParseTreePartial:       inv.Summary.ParseTreeByStatus["partial"],
		ParseTreePlanned:       inv.Summary.ParseTreeByStatus["planned"],
		ParseTreeDeferred:      inv.Summary.ParseTreeByStatus["deferred"],
		ParseTreeRejected:      inv.Summary.ParseTreeByStatus["rejected"],
		ParseTreeNotTargeted:   inv.Summary.ParseTreeByStatus["not-targeted"],
		SemanticTokenSupported: inv.Summary.SemanticTokStatus["supported"],
		SemanticTokenPartial:   inv.Summary.SemanticTokStatus["partial"],
		SemanticTokenPlanned:   inv.Summary.SemanticTokStatus["planned"],
		GrammarFormsTotal:      inv.Summary.Forms.TotalForms,
		GrammarFormsSupported:  inv.Summary.Forms.SupportedForms,
		GrammarFormsRestricted: inv.Summary.Forms.RestrictedForms,
		EvidenceBindings:       inv.Summary.Forms.Evidence.TotalBindings,
		VerifiedTestFiles:      inv.Summary.Forms.Evidence.VerifiedTestFiles,
		VerifiedTestFuncs:      inv.Summary.Forms.Evidence.VerifiedTestFuncs,
	}, nil
}

func collectBackends(root string) ([]BackendEntry, error) {
	specs := []struct {
		name              string
		role              string
		fileRel           string
		requiresGoRuntime bool
		targets           []string
	}{
		{
			name:              "gofork",
			role:              "production",
			fileRel:           filepath.Join("internal", "backend", "gofork", "gofork.go"),
			requiresGoRuntime: true,
			targets:           []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64"},
		},
		{
			name:              "c99",
			role:              "differential",
			fileRel:           filepath.Join("internal", "backend", "c99", "c99.go"),
			requiresGoRuntime: false,
			targets:           []string{"darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64", "windows/amd64"},
		},
	}

	out := make([]BackendEntry, 0, len(specs))
	for _, sp := range specs {
		fullPath := filepath.Join(root, sp.fileRel)
		matrix, abiVer, nirContract, err := parseBackendSource(fullPath)
		if err != nil {
			return nil, err
		}
		targets := append([]string(nil), sp.targets...)
		sort.Strings(targets)
		out = append(out, BackendEntry{
			Name:              sp.name,
			Role:              sp.role,
			ABIVersion:        abiVer,
			NIRContract:       nirContract,
			RequiresGoRuntime: sp.requiresGoRuntime,
			Targets:           targets,
			FeatureSummary:    summarizeMatrix(matrix),
			FeatureMatrix:     matrix,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// parseBackendSource 使用标准库 go/parser 从后端源码中直接解析 FeatureMatrix() 与 Capabilities()
// 声明的 ABIVersion / NIRContract，保持 tools/ 对 internal/backend/* 零耦合。
func parseBackendSource(filePath string) (*backend.FeatureMatrix, string, string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, nil, 0)
	if err != nil {
		return nil, "", "", fmt.Errorf("解析后端源码 %s 失败: %w", filePath, err)
	}
	nirConsts := nirConstMap()
	levelConsts := map[string]backend.SupportLevel{
		"SupportFull":        backend.SupportFull,
		"SupportLimited":     backend.SupportLimited,
		"SupportErased":      backend.SupportErased,
		"SupportUnsupported": backend.SupportUnsupported,
	}
	abiFuncs := map[string]string{
		"VersionString":   abi.VersionString(),
		"VersionV2String": abi.VersionV2String(),
		"VersionV3String": abi.VersionV3String(),
		"VersionV4String": abi.VersionV4String(),
	}

	matrix := &backend.FeatureMatrix{
		TypeKinds: make(map[string]backend.SupportLevel),
		StmtOps:   make(map[string]backend.SupportLevel),
		ExprOps:   make(map[string]backend.SupportLevel),
		Features:  make(map[string]backend.SupportLevel),
	}
	abiVer := ""
	nirContract := ""

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil || fn.Body == nil {
			continue
		}
		switch fn.Name.Name {
		case "FeatureMatrix":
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
						target = matrix.TypeKinds
					case "StmtOps":
						target = matrix.StmtOps
					case "ExprOps":
						target = matrix.ExprOps
					case "Features":
						target = matrix.Features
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
		case "Capabilities":
			for _, st := range fn.Body.List {
				ret, ok := st.(*ast.ReturnStmt)
				if !ok || len(ret.Results) != 1 {
					continue
				}
				cl, ok := ret.Results[0].(*ast.CompositeLit)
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
					switch fieldIdent.Name {
					case "ABIVersion":
						if call, ok := kv.Value.(*ast.CallExpr); ok {
							if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
								if v, ok := abiFuncs[sel.Sel.Name]; ok {
									abiVer = v
								}
							}
						}
					case "NIRContract":
						if sel, ok := kv.Value.(*ast.SelectorExpr); ok && sel.Sel.Name == "ContractVersion" {
							nirContract = nir.ContractVersion
						}
					}
				}
			}
		}
	}
	if len(matrix.StmtOps) == 0 || len(matrix.ExprOps) == 0 {
		return nil, "", "", fmt.Errorf("未能从 %s 解析出 FeatureMatrix", filePath)
	}
	if abiVer == "" || nirContract == "" {
		return nil, "", "", fmt.Errorf("未能从 %s 解析出 ABIVersion/NIRContract（got abi=%q nir=%q）", filePath, abiVer, nirContract)
	}
	return matrix, abiVer, nirContract, nil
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

func summarizeMatrix(m *backend.FeatureMatrix) BackendFeatureSummary {
	if m == nil {
		return BackendFeatureSummary{}
	}
	return BackendFeatureSummary{
		TypeKinds: countLevels(m.TypeKinds),
		StmtOps:   countLevels(m.StmtOps),
		ExprOps:   countLevels(m.ExprOps),
		Features:  countLevels(m.Features),
	}
}

func countLevels(group map[string]backend.SupportLevel) FeatureGroupCounts {
	var c FeatureGroupCounts
	c.Total = len(group)
	for _, lvl := range group {
		switch lvl {
		case backend.SupportFull:
			c.Supported++
		case backend.SupportLimited:
			c.Limited++
		case backend.SupportErased:
			c.Erased++
		case backend.SupportUnsupported:
			c.Unsupported++
		}
	}
	return c
}

func collectValidation(root string) (ValidationInfo, error) {
	wfRaw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(ciWorkflowRelPath)))
	if err != nil {
		return ValidationInfo{}, fmt.Errorf("读取 CI 工作流 %s 失败: %w", ciWorkflowRelPath, err)
	}
	wfText := string(wfRaw)
	wfName := "Tier-1 Multi-Platform Verification Matrix"
	if m := wfNameRe.FindStringSubmatch(wfText); len(m) == 2 {
		wfName = strings.TrimSpace(m[1])
	}
	targetMatches := wfTargetRe.FindAllStringSubmatch(wfText, -1)
	seen := make(map[string]bool, len(targetMatches))
	wfTargets := make([]string, 0, len(targetMatches))
	for _, m := range targetMatches {
		if !seen[m[1]] {
			seen[m[1]] = true
			wfTargets = append(wfTargets, m[1])
		}
	}

	keyReports := []string{
		"docs/validation/stage-20-language-and-runtime-integration.md",
		"docs/validation/stage-16-language-baseline.md",
		"docs/validation/stage-15-production-release-and-bootstrap.md",
		"docs/validation/stage-10-multiplatform-and-backend-decoupling.md",
		"docs/validation/stage-6-tooling.md",
	}
	for _, rel := range keyReports {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			return ValidationInfo{}, fmt.Errorf("验收报告 %s 不存在: %w", rel, err)
		}
	}

	valEntries, err := os.ReadDir(filepath.Join(root, "docs", "validation"))
	if err != nil {
		return ValidationInfo{}, fmt.Errorf("读取 docs/validation 目录失败: %w", err)
	}
	totalVal := 0
	for _, e := range valEntries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			totalVal++
		}
	}

	adrEntries, err := os.ReadDir(filepath.Join(root, "docs", "decisions"))
	if err != nil {
		return ValidationInfo{}, fmt.Errorf("读取 docs/decisions 目录失败: %w", err)
	}
	adrFiles := make([]string, 0, len(adrEntries))
	for _, e := range adrEntries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			adrFiles = append(adrFiles, "docs/decisions/"+e.Name())
		}
	}
	sort.Strings(adrFiles)
	latestADR := ""
	if len(adrFiles) > 0 {
		latestADR = adrFiles[len(adrFiles)-1]
	}

	return ValidationInfo{
		CIWorkflows: []CIWorkflowEntry{
			{
				Path:    ciWorkflowRelPath,
				Name:    wfName,
				Targets: wfTargets,
			},
		},
		AcceptanceReports:      keyReports,
		TotalValidationReports: totalVal,
		LatestADR:              latestADR,
		TotalADRs:              len(adrFiles),
		Gates: []string{
			"go run ./tools/release-manifest --check",
			"go run ./tools/grammar-inventory --check",
			"go test -count=1 ./tools/release-manifest/... ./tools/grammar-inventory/...",
			"./tools/test",
		},
	}, nil
}

// FormatJSON 确定性序列化 ReleaseManifest，不转义 HTML 字符，末尾保留单个换行。
func FormatJSON(m *ReleaseManifest) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func shortHash(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
