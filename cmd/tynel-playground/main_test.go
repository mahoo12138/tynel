package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testTynelBin(t *testing.T) string {
	t.Helper()
	bin, err := resolveTynelBinary(filepath.Join("..", "..", "bin", "tynel"))
	if err != nil {
		t.Skipf("跳过集成测试（未找到 bin/tynel）: %v", err)
	}
	return bin
}

func TestIndexAndInfo(t *testing.T) {
	srv := &server{
		tynelBin: "tynel",
		version:  "tynel test",
		sessions: NewSessionManager("tynel", 10*time.Second),
	}
	h := srv.routes()

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Tynel Playground") || !strings.Contains(body, "white-space: pre;") {
		t.Fatal("index.html missing expected content or gutter white-space fix")
	}

	infoReq := httptest.NewRequest(http.MethodGet, "/api/info", nil)
	infoRec := httptest.NewRecorder()
	h.ServeHTTP(infoRec, infoReq)
	if infoRec.Code != http.StatusOK {
		t.Fatalf("GET /api/info status = %d", infoRec.Code)
	}
	var info struct {
		Version string   `json:"version"`
		Presets []Preset `json:"presets"`
	}
	if err := json.NewDecoder(infoRec.Body).Decode(&info); err != nil {
		t.Fatalf("decode /api/info: %v", err)
	}
	if info.Version != "tynel test" || len(info.Presets) < 5 {
		t.Fatalf("unexpected info: %+v", info)
	}
}

func TestSanitizeRelPath(t *testing.T) {
	if got, err := sanitizeRelPath("./sub/helper.ts"); err != nil || got != "sub/helper.ts" {
		t.Fatalf("expected sub/helper.ts, got %q, err=%v", got, err)
	}
	for _, bad := range []string{"", ".", "..", "../escape.ts", "/etc/passwd"} {
		if _, err := sanitizeRelPath(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestPresetsCheckAndFmt(t *testing.T) {
	tynelBin := testTynelBin(t)
	srv := &server{
		tynelBin: tynelBin,
		version:  detectVersion(tynelBin),
		sessions: NewSessionManager(tynelBin, 30*time.Second),
	}
	h := srv.routes()

	for _, preset := range defaultPresets {
		t.Run("preset-"+preset.ID, func(t *testing.T) {
			body, _ := json.Marshal(workspaceRequest{
				Entry: preset.Entry,
				Files: preset.Files,
			})
			req := httptest.NewRequest(http.MethodPost, "/api/check", bytes.NewReader(body))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			var res struct {
				OK     bool   `json:"ok"`
				Output string `json:"output"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
				t.Fatalf("decode check: %v", err)
			}
			if !res.OK {
				t.Fatalf("preset %s failed check:\n%s", preset.ID, res.Output)
			}
		})
	}

	fmtBody, _ := json.Marshal(map[string]string{
		"code": "function add(a:number,b:number):number{return a+b;}\n",
	})
	fmtReq := httptest.NewRequest(http.MethodPost, "/api/fmt", bytes.NewReader(fmtBody))
	fmtRec := httptest.NewRecorder()
	h.ServeHTTP(fmtRec, fmtReq)

	var fmtRes struct {
		OK   bool   `json:"ok"`
		Code string `json:"code"`
	}
	if err := json.NewDecoder(fmtRec.Body).Decode(&fmtRes); err != nil {
		t.Fatalf("decode fmt: %v", err)
	}
	if !fmtRes.OK || !strings.Contains(fmtRes.Code, "return a + b;") {
		t.Fatalf("unexpected fmt result: %+v", fmtRes)
	}
}

func TestMultiFileRunAndInteractiveStdin(t *testing.T) {
	tynelBin := testTynelBin(t)
	mgr := NewSessionManager(tynelBin, 30*time.Second)

	// 1. 多文件编译运行
	multiPreset := defaultPresets[2]
	sessMulti, err := mgr.Start(context.Background(), multiPreset.Files, multiPreset.Entry)
	if err != nil {
		t.Fatalf("Start multi-file: %v", err)
	}
	multiOut, multiDone := collectSessionOutput(t, sessMulti, nil)
	if multiDone == nil || multiDone.Status != "exited" || multiDone.ExitCode != 0 {
		t.Fatalf("multi-file run failed: done=%+v out=%q", multiDone, multiOut)
	}
	if !strings.Contains(multiOut, "sum(1..100) = 5050") {
		t.Fatalf("unexpected multi-file output: %q", multiOut)
	}

	// 2. 交互式 stdin/stdout
	interactiveFiles := map[string]string{
		"main.ts": `import { readStdinLine, writeStdout, writeStdoutLine } from "@tynel/io";

function run(): void {
  writeStdout("name? ");
  const r = readStdinLine();
  if (r.ok && !r.eof) {
    writeStdoutLine("hello " + r.value);
  }
}

run();
`,
	}
	sess, err := mgr.Start(context.Background(), interactiveFiles, "main.ts")
	if err != nil {
		t.Fatalf("Start interactive: %v", err)
	}
	sent := false
	out, done := collectSessionOutput(t, sess, func(acc string) {
		if !sent && strings.Contains(acc, "name? ") {
			sent = true
			if err := sess.WriteStdin("Playground\n"); err != nil {
				t.Errorf("WriteStdin: %v", err)
			}
		}
	})
	if done == nil || done.Status != "exited" || done.ExitCode != 0 {
		t.Fatalf("unexpected done event: %+v", done)
	}
	if !strings.Contains(out, "hello Playground") {
		t.Fatalf("expected interactive stdout, got: %q", out)
	}
}

func collectSessionOutput(t *testing.T, sess *Session, onStdout func(string)) (string, *SessionEvent) {
	t.Helper()
	history, ch, closed := sess.subscribe()
	if ch != nil {
		defer sess.unsubscribe(ch)
	}
	var stdout strings.Builder
	var doneEvent *SessionEvent

	handle := func(ev SessionEvent) {
		switch ev.Type {
		case "stdout":
			stdout.WriteString(ev.Data)
			if onStdout != nil {
				onStdout(stdout.String())
			}
		case "stderr":
			t.Logf("stderr: %s", ev.Data)
		case "done":
			evCopy := ev
			doneEvent = &evCopy
		}
	}

	for _, ev := range history {
		handle(ev)
	}
	if !closed && ch != nil {
		for ev := range ch {
			handle(ev)
		}
	}
	return stdout.String(), doneEvent
}
