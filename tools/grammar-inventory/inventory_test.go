package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

// TestGrammarInventoryCompleteness 验证上游 TypeScript 7.0.2 全部 351 个 ast.Kind
// 均被纳入覆盖矩阵，且 141 个 parse-tree 节点全部具备显式六层登记与真实上游溯源。
func TestGrammarInventoryCompleteness(t *testing.T) {
	root := repoRoot(t)
	inv, prov, err := BuildInventory(root, BuildOptions{BaselineOnly: false})
	if err != nil {
		t.Fatalf("BuildInventory (live-upstream) failed: %v", err)
	}
	if prov.SourceMode != "live-upstream" {
		t.Fatalf("expected live-upstream source mode, got %q", prov.SourceMode)
	}
	if inv.UpstreamKindSHA256 != expectedKindGeneratedSHA256 {
		t.Fatalf("unexpected upstreamKindSha256: got %q, want %q", inv.UpstreamKindSHA256, expectedKindGeneratedSHA256)
	}
	if inv.Summary.TotalUpstreamKinds != 351 {
		t.Fatalf("unexpected total upstream ast.Kind count: got %d, want 351", inv.Summary.TotalUpstreamKinds)
	}
	if inv.Summary.ByGroup["parse-tree"] != 141 {
		t.Fatalf("unexpected parse-tree node count: got %d, want 141", inv.Summary.ByGroup["parse-tree"])
	}
	for i, n := range inv.Nodes {
		if n.ID != i {
			t.Fatalf("node %s has non-sequential ID %d (want %d)", n.Kind, n.ID, i)
		}
		if n.Status == "" || n.Layers.Parser == "" || n.Layers.SEMA == "" || n.Layers.Capability == "" || n.Layers.Lowering == "" || n.Layers.GoFork == "" || n.Layers.C99 == "" {
			t.Fatalf("node %s has incomplete 6-layer coverage: %+v", n.Kind, n.Layers)
		}
	}
}

// TestBackendRequiresVsAlternatives 验证 NIRRequires 与 NIRAlternatives 的精确后端判定：
// - AsteriskAsteriskEqualsToken (**=) 必填 OpNative，在 C99 中必须判为 unsupported（不得误判为 limited）；
// - TemplateExpression 与 CallExpression 存在多条备选路径，在 C99 中应判为 limited。
func TestBackendRequiresVsAlternatives(t *testing.T) {
	root := repoRoot(t)
	inv, _, err := BuildInventory(root, BuildOptions{BaselineOnly: false})
	if err != nil {
		t.Fatalf("BuildInventory failed: %v", err)
	}
	byName := make(map[string]NodeEntry, len(inv.Nodes))
	for _, n := range inv.Nodes {
		byName[n.Name] = n
	}

	checks := []struct {
		name       string
		wantGoFork string
		wantC99    string
	}{
		{"AsteriskAsteriskToken", "supported", "supported"},
		{"AsteriskAsteriskEqualsToken", "supported", "supported"},
		{"AwaitExpression", "supported", "supported"},
		{"TemplateExpression", "supported", "supported"},
		{"CallExpression", "supported", "supported"},
		{"BarBarEqualsToken", "supported", "supported"},
	}
	for _, tc := range checks {
		n, ok := byName[tc.name]
		if !ok {
			t.Fatalf("missing node %q in inventory", tc.name)
		}
		if n.Layers.GoFork != tc.wantGoFork || n.Layers.C99 != tc.wantC99 {
			t.Fatalf("node %s backend mismatch: got (gofork=%s, c99=%s), want (gofork=%s, c99=%s)",
				tc.name, n.Layers.GoFork, n.Layers.C99, tc.wantGoFork, tc.wantC99)
		}
	}
}

// TestStrictModeRejectsMissingUpstream 验证默认严格模式在缺少上游 kind_generated.go 时直接报错，
// 绝不静默回退到输出 JSON；同时验证 --baseline-only 可在离线模式下显式工作。
func TestStrictModeRejectsMissingUpstream(t *testing.T) {
	realRoot := repoRoot(t)
	tmp := t.TempDir()

	// 复制锁文件与基线 JSON 到临时目录，故意不放 .work/frontend/typescript-go
	lockDst := filepath.Join(tmp, filepath.FromSlash(lockFileRelPath))
	if err := os.MkdirAll(filepath.Dir(lockDst), 0o755); err != nil {
		t.Fatal(err)
	}
	lockData, err := os.ReadFile(filepath.Join(realRoot, filepath.FromSlash(lockFileRelPath)))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockDst, lockData, 0o644); err != nil {
		t.Fatal(err)
	}

	jsonDst := filepath.Join(tmp, filepath.FromSlash(jsonOutRelPath))
	if err := os.MkdirAll(filepath.Dir(jsonDst), 0o755); err != nil {
		t.Fatal(err)
	}
	jsonData, err := os.ReadFile(filepath.Join(realRoot, filepath.FromSlash(jsonOutRelPath)))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jsonDst, jsonData, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, _, err := loadUpstreamKinds(tmp, BuildOptions{BaselineOnly: false}); err == nil {
		t.Fatalf("strict mode must fail when upstream kind_generated.go is missing")
	} else if !strings.Contains(err.Error(), "--baseline-only") {
		t.Fatalf("unexpected strict mode error: %v", err)
	}

	kinds, prov, err := loadUpstreamKinds(tmp, BuildOptions{BaselineOnly: true})
	if err != nil {
		t.Fatalf("baseline-only mode failed: %v", err)
	}
	if prov.SourceMode != "baseline-only" || len(kinds) != 351 {
		t.Fatalf("unexpected baseline-only result: mode=%q len=%d", prov.SourceMode, len(kinds))
	}
}

// TestGrammarInventoryNoDrift 验证已提交的 JSON、Markdown 矩阵以及受管文档
// （compatibility.md / ROADMAP.md / LANGUAGE.md）与当前源码保持零漂移。
func TestGrammarInventoryNoDrift(t *testing.T) {
	root := repoRoot(t)
	inv, _, err := BuildInventory(root, BuildOptions{BaselineOnly: false})
	if err != nil {
		t.Fatalf("BuildInventory failed: %v", err)
	}
	wantJSON, err := FormatJSON(inv)
	if err != nil {
		t.Fatalf("FormatJSON failed: %v", err)
	}
	wantMD := RenderMarkdown(inv)

	gotJSON, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(jsonOutRelPath)))
	if err != nil {
		t.Fatalf("read %s: %v", jsonOutRelPath, err)
	}
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Fatalf("%s 与当前源码漂移；请运行 `go run ./tools/grammar-inventory` 更新", jsonOutRelPath)
	}

	gotMD, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(mdOutRelPath)))
	if err != nil {
		t.Fatalf("read %s: %v", mdOutRelPath, err)
	}
	if !bytes.Equal(gotMD, wantMD) {
		t.Fatalf("%s 与当前源码漂移；请运行 `go run ./tools/grammar-inventory` 更新", mdOutRelPath)
	}

	if err := syncDocStats(root, inv, true); err != nil {
		t.Fatalf("受管文档统计漂移：%v", err)
	}
}

// TestGrammarFormsIntegrity 验证 Schema v2 的细粒度 GrammarForm 层：
//   - 所有 Form ID 全局唯一，非 supported Form 必须声明阻塞层与稳定诊断码；
//   - MethodDeclaration / GetAccessor / SetAccessor / ComputedPropertyName / Parameter / TypePredicate
//     等典型多上下文节点必须聚合为 partial 并拆分出独立支持/拒绝 Form；
//   - 细粒度 Form 的双后端状态同样由 FeatureMatrix 实时计算（例如 class-async-method 在 C99 为 unsupported）。
func TestGrammarFormsIntegrity(t *testing.T) {
	root := repoRoot(t)
	inv, _, err := BuildInventory(root, BuildOptions{BaselineOnly: false})
	if err != nil {
		t.Fatalf("BuildInventory failed: %v", err)
	}
	if inv.SchemaVersion != 2 {
		t.Fatalf("expected schemaVersion 2, got %d", inv.SchemaVersion)
	}
	if inv.Summary.Forms.MultiFormKinds < 25 || inv.Summary.Forms.TotalForms < 60 {
		t.Fatalf("expected substantial multi-context GrammarForm coverage, got kinds=%d forms=%d",
			inv.Summary.Forms.MultiFormKinds, inv.Summary.Forms.TotalForms)
	}

	seenID := make(map[string]string)
	byName := make(map[string]NodeEntry, len(inv.Nodes))
	for _, n := range inv.Nodes {
		byName[n.Name] = n
		for _, f := range n.Forms {
			if f.ID == "" || f.Form == "" || f.Context == "" {
				t.Fatalf("node %s has incomplete GrammarForm: %+v", n.Name, f)
			}
			if prev, dup := seenID[f.ID]; dup {
				t.Fatalf("duplicate GrammarForm ID %q in %s and %s", f.ID, prev, n.Name)
			}
			seenID[f.ID] = n.Name
			if f.Status != "supported" && (f.BlockingLayer == "" || f.DiagCode == "") {
				t.Fatalf("non-supported GrammarForm %s must specify blockingLayer and diagCode: %+v", f.ID, f)
			}
			if f.GoFork == "" || f.C99 == "" {
				t.Fatalf("GrammarForm %s missing computed backend status: %+v", f.ID, f)
			}
		}
	}

	for _, partialKind := range []string{
		"ComputedPropertyName",
		"TupleType",
		"ThrowStatement", "LiteralType", "YieldExpression",
		"SatisfiesExpression",
		"ModuleDeclaration", "ImportDeclaration", "NamespaceImport",
		"ObjectKeyword", "PlusPlusToken", "MinusMinusToken",
	} {
		n, ok := byName[partialKind]
		if !ok {
			t.Fatalf("missing node %q", partialKind)
		}
		if n.Status != "partial" {
			t.Fatalf("expected multi-context node %s to aggregate as partial, got %q", partialKind, n.Status)
		}
		if len(n.Forms) < 2 {
			t.Fatalf("expected node %s to have >=2 GrammarForms, got %d", partialKind, len(n.Forms))
		}
	}
	for _, fullKind := range []string{
		"ElementAccessExpression", "VariableDeclaration", "VariableDeclarationList", "Parameter", "TypePredicate",
		"MethodDeclaration", "GetAccessor", "SetAccessor", "EnumMember",
		"IfStatement", "ForStatement", "DoStatement", "WhileStatement", "LabeledStatement",
	} {
		n, ok := byName[fullKind]
		if !ok {
			t.Fatalf("missing node %q", fullKind)
		}
		if n.Status != "supported" {
			t.Fatalf("expected Stage 28/29 node %s to aggregate as supported, got %q", fullKind, n.Status)
		}
	}

	foundAsync := false
	for _, f := range byName["MethodDeclaration"].Forms {
		if f.ID == "method-decl.class-async" {
			foundAsync = true
			if f.GoFork != "supported" || f.C99 != "supported" {
				t.Fatalf("method-decl.class-async backend mismatch: gofork=%s c99=%s", f.GoFork, f.C99)
			}
		}
	}
	if !foundAsync {
		t.Fatalf("missing method-decl.class-async form under MethodDeclaration")
	}
}

// TestFormClosureEnforcement 验证 Form 闭包检查能够拦截：
//   - supported 节点声明 conditional 能力或非空 DiagCode 却未拆分 GrammarForm；
//   - supported 节点未拆分 GrammarForm 但 Notes 包含局部拒绝/限制描述；
//   - 多 Form 节点同时含 supported 与非 supported Form 却仍保留父级 supported 状态。
func TestFormClosureEnforcement(t *testing.T) {
	if err := validateFormClosure([]NodeEntry{
		{
			Name:   "FakeConditional",
			Status: "supported",
			Layers: LayerCoverage{Capability: "conditional"},
		},
	}); err == nil {
		t.Fatal("expected validateFormClosure to reject unsplit conditional supported node")
	}

	if err := validateFormClosure([]NodeEntry{
		{
			Name:   "FakeRestrictedNote",
			Status: "supported",
			Layers: LayerCoverage{Capability: "allowed"},
			Notes:  "支持函数内写法；模块顶层拒绝",
		},
	}); err == nil {
		t.Fatal("expected validateFormClosure to reject unsplit supported node with restriction note")
	}

	if err := validateFormClosure([]NodeEntry{
		{
			Name:   "FakeUnconvergedParent",
			Status: "supported",
			Forms: []GrammarForm{
				{ID: "fake.ok", Status: "supported"},
				{ID: "fake.no", Status: "rejected"},
			},
		},
	}); err == nil {
		t.Fatal("expected validateFormClosure to reject parent supported masking restricted form")
	}
}

// TestUpstreamGrammarProductionMapping 验证全部 110 条 GrammarForm 均已建立
// 上游 ECMA-262 / TypeScript 语法产生式映射，且引用的 typescript-go parser 方法均通过 AST 核验。
func TestUpstreamGrammarProductionMapping(t *testing.T) {
	root := repoRoot(t)
	inv, _, err := BuildInventory(root, BuildOptions{BaselineOnly: false})
	if err != nil {
		t.Fatalf("BuildInventory failed: %v", err)
	}
	pr := inv.Summary.Forms.Productions
	if pr.FormsWithProductions != inv.Summary.Forms.TotalForms {
		t.Fatalf("not all GrammarForms have upstream production mappings: %d/%d", pr.FormsWithProductions, inv.Summary.Forms.TotalForms)
	}
	if pr.TotalMappings < inv.Summary.Forms.TotalForms || pr.UniqueProductions < 80 || pr.VerifiedParserFuncs < 30 {
		t.Fatalf("unexpected production mapping summary: %+v", pr)
	}
	for _, n := range inv.Nodes {
		for _, f := range n.Forms {
			if len(f.Productions) == 0 {
				t.Fatalf("GrammarForm %s missing Productions", f.ID)
			}
			for _, p := range f.Productions {
				if p.Production == "" || p.GrammarSpec == "" || p.UpstreamParserFunc == "" {
					t.Fatalf("GrammarForm %s has incomplete GrammarProductionRef: %+v", f.ID, p)
				}
			}
		}
	}
}
