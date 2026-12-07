package main

import (
	"bytes"
	"os"
	"path/filepath"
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
// 均被纳入覆盖矩阵，且 141 个 parse-tree 节点全部具备显式六层登记。
func TestGrammarInventoryCompleteness(t *testing.T) {
	root := repoRoot(t)
	inv, err := BuildInventory(root)
	if err != nil {
		t.Fatalf("BuildInventory failed: %v", err)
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

// TestGrammarInventoryNoDrift 验证已提交的 JSON 与 Markdown 矩阵与当前源码、
// 上游 ast.Kind 定义及双后端 FeatureMatrix 保持字节级同步。
func TestGrammarInventoryNoDrift(t *testing.T) {
	root := repoRoot(t)
	inv, err := BuildInventory(root)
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
}
