package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExecutableEvidenceReverseAudit 验证全部 GrammarForm 均已绑定真实存在的 Go 测试函数，
// 且正向 Form 具备 positive 证据、受限/拒绝 Form 具备匹配诊断码的 negative 证据。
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
}

// TestRuntimeTestReportVerification 验证 --test-report 可正确消费 go test -json 输出。
func TestRuntimeTestReportVerification(t *testing.T) {
	root := repoRoot(t)
	inv, _, err := BuildInventory(root, BuildOptions{BaselineOnly: false})
	if err != nil {
		t.Fatalf("BuildInventory failed: %v", err)
	}

	seen := make(map[string]bool)
	var tests []string
	for _, n := range inv.Nodes {
		for _, f := range n.Forms {
			for _, e := range f.Evidence {
				if !seen[e.Test] {
					seen[e.Test] = true
					tests = append(tests, e.Test)
				}
			}
		}
	}

	writeEvents := func(path string, failName string) {
		var b strings.Builder
		for _, name := range tests {
			act := "pass"
			if name == failName {
				act = "fail"
			}
			line, merr := json.Marshal(goTestJSONEvent{Action: act, Test: name})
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
	passFile := filepath.Join(tmp, "pass.jsonl")
	writeEvents(passFile, "")
	rep, err := verifyTestReport(passFile, inv, true)
	if err != nil {
		t.Fatalf("expected passing report to succeed, got: %v", err)
	}
	if rep.PassedForms != rep.TotalForms || len(rep.FailedForms) != 0 || len(rep.MissingForms) != 0 {
		t.Fatalf("unexpected passing runtime report: %+v", rep)
	}

	failFile := filepath.Join(tmp, "fail.jsonl")
	writeEvents(failFile, tests[0])
	if _, err := verifyTestReport(failFile, inv, false); err == nil {
		t.Fatalf("expected failing test report to return error")
	}

	emptyFile := filepath.Join(tmp, "empty.jsonl")
	if err := os.WriteFile(emptyFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyTestReport(emptyFile, inv, true); err == nil {
		t.Fatalf("expected empty test report with requireAll=true to return error")
	}
}
