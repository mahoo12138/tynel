package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExecutableEvidenceReverseAudit 验证全部 GrammarForm 均已绑定真实存在的 Go 测试函数，
// 且正向 Form 具备 positive 证据、受限/拒绝 Form 具备匹配诊断码的 negative 证据，
// 同时验证用例级 Subtest 绑定已接入统计。
func TestExecutableEvidenceReverseAudit(t *testing.T) {
	root := repoRoot(t)
	inv, _, err := BuildInventory(root, BuildOptions{BaselineOnly: false})
	if err != nil {
		t.Fatalf("BuildInventory failed: %v", err)
	}
	ev := inv.Summary.Forms.Evidence
	if ev.FormsWithEvidence != inv.Summary.Forms.TotalForms {
		t.Fatalf("not all forms have executable evidence: %d/%d", ev.FormsWithEvidence, inv.Summary.Forms.TotalForms)
	}
	if ev.TotalBindings < inv.Summary.Forms.TotalForms || ev.VerifiedTestFiles == 0 || ev.VerifiedTestFuncs == 0 {
		t.Fatalf("unexpected evidence summary: %+v", ev)
	}
	if ev.SubtestBindings < 30 {
		t.Fatalf("expected substantial case-level subtest bindings (>=30), got %d", ev.SubtestBindings)
	}
}

// TestRuntimeTestReportVerification 验证 --test-report 按逐条绑定（含包路径与 Subtest 用例级引用）
// 严格核验运行状态，不再采用 Form 层面的“任一通过即通过”宽松逻辑。
func TestRuntimeTestReportVerification(t *testing.T) {
	root := repoRoot(t)
	inv, _, err := BuildInventory(root, BuildOptions{BaselineOnly: false})
	if err != nil {
		t.Fatalf("BuildInventory failed: %v", err)
	}
	modPath := readModulePath(root)

	type bindingTarget struct {
		pkg  string
		test string
	}
	seen := make(map[bindingTarget]bool)
	var targets []bindingTarget
	var multiBindingFormID string
	var multiBindingSecond bindingTarget

	for _, n := range inv.Nodes {
		for _, f := range n.Forms {
			var formTargets []bindingTarget
			for _, e := range f.Evidence {
				bt := bindingTarget{pkg: evidencePkgPath(modPath, e), test: evidenceTestKey(e)}
				formTargets = append(formTargets, bt)
				if !seen[bt] {
					seen[bt] = true
					targets = append(targets, bt)
				}
			}
			// 找一个绑定了 2 个不同测试的 GrammarForm，用于验证逐条检查（禁止任一通过覆盖缺失/跳过）
			if multiBindingFormID == "" && len(formTargets) >= 2 && formTargets[0] != formTargets[1] {
				multiBindingFormID = f.ID
				multiBindingSecond = formTargets[1]
			}
		}
	}
	if multiBindingFormID == "" {
		t.Fatal("expected at least one GrammarForm with 2 distinct test bindings")
	}

	writeEvents := func(path string, overrides map[bindingTarget]string, omit map[bindingTarget]bool) {
		var b strings.Builder
		for _, bt := range targets {
			if omit[bt] {
				continue
			}
			act := "pass"
			if ov, ok := overrides[bt]; ok {
				act = ov
			}
			line, merr := json.Marshal(goTestJSONEvent{Action: act, Package: bt.pkg, Test: bt.test})
			if merr != nil {
				t.Fatal(merr)
			}
			b.Write(line)
			b.WriteByte('\n')
		}
		if werr := os.WriteFile(path, []byte(b.String()), 0o644); werr != nil {
			t.Fatal(werr)
		}
	}

	tmp := t.TempDir()

	// 1. 全部绑定（含 Subtest）均在正确包中 pass -> 严格模式通过
	passFile := filepath.Join(tmp, "pass.jsonl")
	writeEvents(passFile, nil, nil)
	rep, err := verifyTestReport(root, passFile, inv, true)
	if err != nil {
		t.Fatalf("expected passing report to succeed, got: %v", err)
	}
	if rep.PassedForms != rep.TotalForms || rep.PassedBindings != rep.TotalBindings ||
		len(rep.FailedBindings) != 0 || len(rep.SkippedBindings) != 0 || len(rep.MissingBindings) != 0 {
		t.Fatalf("unexpected passing runtime report: %+v", rep)
	}

	// 2. 多绑定 Form 中仅第 1 条 pass、第 2 条缺失 -> 严格模式必须报错，且宽松模式也不得算作 PassedForms
	missingOneFile := filepath.Join(tmp, "missing-one.jsonl")
	writeEvents(missingOneFile, nil, map[bindingTarget]bool{multiBindingSecond: true})
	if _, err := verifyTestReport(root, missingOneFile, inv, true); err == nil {
		t.Fatalf("expected requireAll=true to fail when second binding of %s is missing", multiBindingFormID)
	}
	repPartial, err := verifyTestReport(root, missingOneFile, inv, false)
	if err != nil {
		t.Fatalf("expected requireAll=false to return report without error when missing, got: %v", err)
	}
	if repPartial.PassedForms == repPartial.TotalForms {
		t.Fatalf("form %s with a missing binding must NOT be counted as PassedForms", multiBindingFormID)
	}
	if len(repPartial.MissingBindings) == 0 {
		t.Fatalf("expected MissingBindings > 0, got %+v", repPartial)
	}

	// 3. 多绑定 Form 中仅第 1 条 pass、第 2 条 skip -> 严格模式必须报错，且不得算作 PassedForms
	skipOneFile := filepath.Join(tmp, "skip-one.jsonl")
	writeEvents(skipOneFile, map[bindingTarget]string{multiBindingSecond: "skip"}, nil)
	if _, err := verifyTestReport(root, skipOneFile, inv, true); err == nil {
		t.Fatalf("expected requireAll=true to fail when second binding of %s is skipped", multiBindingFormID)
	}
	repSkip, err := verifyTestReport(root, skipOneFile, inv, false)
	if err != nil {
		t.Fatalf("expected requireAll=false with skip to return report, got: %v", err)
	}
	if repSkip.PassedForms == repSkip.TotalForms || len(repSkip.SkippedBindings) == 0 {
		t.Fatalf("skipped binding must prevent form %s from counting as passed: %+v", multiBindingFormID, repSkip)
	}

	// 4. 任一绑定失败 -> 无论 requireAll 真假都必须报错
	failFile := filepath.Join(tmp, "fail.jsonl")
	writeEvents(failFile, map[bindingTarget]string{targets[0]: "fail"}, nil)
	if _, err := verifyTestReport(root, failFile, inv, false); err == nil {
		t.Fatalf("expected failing test report to return error")
	}

	// 5. 错误包名下的同名测试不得冒充通过
	wrongPkgFile := filepath.Join(tmp, "wrong-pkg.jsonl")
	var wb strings.Builder
	for _, bt := range targets {
		pkg := bt.pkg
		if bt == targets[0] {
			pkg = modPath + "/some/other/pkg"
		}
		line, _ := json.Marshal(goTestJSONEvent{Action: "pass", Package: pkg, Test: bt.test})
		wb.Write(line)
		wb.WriteByte('\n')
	}
	if err := os.WriteFile(wrongPkgFile, []byte(wb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyTestReport(root, wrongPkgFile, inv, true); err == nil {
		t.Fatalf("expected wrong package name to fail strict verification")
	}

	// 6. 空报告在 requireAll=true 下必须报错
	emptyFile := filepath.Join(tmp, "empty.jsonl")
	if err := os.WriteFile(emptyFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyTestReport(root, emptyFile, inv, true); err == nil {
		t.Fatalf("expected empty test report with requireAll=true to return error")
	}
}
