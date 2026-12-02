package debuginfo

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

func TestClassifySymbolLayers(t *testing.T) {
	cases := []struct {
		sym      string
		file     string
		wantName string
		wantKind SymbolKind
	}{
		{"main.m0$computeHot", "calc.ts", "computeHot", KindUser},
		{"main.m2$identity$t1", "generic.ts", "identity$t1", KindUser},
		{"main.$cls$12$Counter$ctor", "counter.ts", "Counter.constructor", KindUser},
		{"main.$cls$12$Counter$init", "counter.ts", "Counter.constructor", KindUser},
		{"main.$cls$12$Counter$inc", "counter.ts", "Counter.inc", KindUser},
		{"main.$cls$12$Counter$static$make", "counter.ts", "Counter.make", KindUser},
		{"main.$cls$12$Animal$vcall$speak", "animal.ts", "Animal.speak", KindUser},
		{"main.m1$run.func1", "main.ts", "run", KindUser},
		{"main._tynel_err_new", "", "main._tynel_err_new", KindTynelRuntime},
		{"main.__init", "main.ts", "<module-init>", KindUser},
		{"main._tynel_entry_main", "main.ts", "main", KindUser},
		{"main.add", "add.ts", "add", KindUser},
		{"main.main", "bridge/go/support/support.go", "main.main", KindTynelRuntime},
		{"main.tynelMathAbs", "bridge/go/support/support.go", "main.tynelMathAbs", KindTynelRuntime},
		{"github.com/Mahoo12138/tynel/runtime/prof.Begin", "", "github.com/Mahoo12138/tynel/runtime/prof.Begin", KindTynelRuntime},
		{"runtime.main", "", "runtime.main", KindGoRuntime},
		{"runtime.mallocgc", "", "runtime.mallocgc", KindGoRuntime},
	}
	for _, tc := range cases {
		gotName, gotKind := ClassifySymbol(tc.sym, tc.file)
		if gotName != tc.wantName || gotKind != tc.wantKind {
			t.Errorf("ClassifySymbol(%q, %q) = (%q, %s), 期望 (%q, %s)",
				tc.sym, tc.file, gotName, gotKind, tc.wantName, tc.wantKind)
		}
	}
}

func TestOpenBinaryDiagnostics(t *testing.T) {
	// 1. 缺失文件 -> debug.file-unreadable (退出 4)
	_, err := OpenBinary(filepath.Join(t.TempDir(), "missing"))
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "debug.file-unreadable" || diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("缺失文件应报环境错误 debug.file-unreadable，实际：%v", err)
	}

	// 2. 损坏/文本文件 -> debug.invalid-binary (退出 1)
	badFile := filepath.Join(t.TempDir(), "corrupt")
	if err := os.WriteFile(badFile, []byte("not a binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = OpenBinary(badFile)
	if !errors.As(err, &d) || d.Code != "debug.invalid-binary" || diagnostic.ExitCode(err) != diagnostic.ExitSource {
		t.Fatalf("损坏文件应报 debug.invalid-binary，实际：%v", err)
	}

	// 3. 缺失宿主调试器 -> debug.debugger-missing (退出 4)
	_, err = Inspect(badFile, InspectOptions{DebuggerPath: "/nonexistent/tynel-lldb-missing"})
	if !errors.As(err, &d) || d.Code != "debug.debugger-missing" || diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("缺失调试器应报 debug.debugger-missing，实际：%v", err)
	}
}

func TestDAPHandshakeRejectsMissingProgramAndUnknownCommand(t *testing.T) {
	var in bytes.Buffer
	writeFrame := func(seq int, cmd string, args any) {
		msg := map[string]any{"seq": seq, "type": "request", "command": cmd}
		if args != nil {
			msg["arguments"] = args
		}
		raw, _ := json.Marshal(msg)
		fmt.Fprintf(&in, "Content-Length: %d\r\n\r\n%s", len(raw), raw)
	}

	// 未 initialize 前发 launch 失败；initialize 后 launch 不存在的程序失败；未知命令失败；最后 disconnect。
	writeFrame(1, "launch", map[string]any{"program": "/missing"})
	writeFrame(2, "initialize", map[string]any{"adapterID": "tynel"})
	writeFrame(3, "launch", map[string]any{"program": "/nonexistent-program"})
	writeFrame(4, "unknownCmd", nil)
	writeFrame(5, "disconnect", nil)

	var out bytes.Buffer
	if err := ServeDAP(context.Background(), &in, &out); err != nil {
		t.Fatalf("ServeDAP 返回错误：%v", err)
	}

	br := bufio.NewReader(&out)
	var responses []dapResponse
	var events []dapEvent
	for {
		frame, err := readDAPFrame(br)
		if err != nil {
			break
		}
		var base struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(frame, &base)
		if base.Type == "response" {
			var r dapResponse
			_ = json.Unmarshal(frame, &r)
			responses = append(responses, r)
		} else {
			var e dapEvent
			_ = json.Unmarshal(frame, &e)
			events = append(events, e)
		}
	}
	if len(responses) != 5 {
		t.Fatalf("期望 5 条 DAP 响应，实际 %d", len(responses))
	}
	if responses[0].Success || responses[2].Success || responses[3].Success {
		t.Errorf("前置/非法 launch/未知命令应返回 success=false：%+v", responses)
	}
	if !responses[1].Success || !responses[4].Success {
		t.Errorf("initialize 与 disconnect 应成功：%+v", responses)
	}
	if len(events) != 1 || events[0].Event != "initialized" {
		t.Errorf("期望 initialized 事件，实际 %+v", events)
	}
	if !strings.Contains(responses[2].Message, "debug.file-unreadable") {
		t.Errorf("launch 缺失程序应含 debug.file-unreadable，实际 %q", responses[2].Message)
	}
}
