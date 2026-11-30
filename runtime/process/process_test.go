package rtprocess

import (
	"math"
	"runtime"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func TestProcessArgsAndExit(t *testing.T) {
	testMu.Lock()
	prevArgs, prevExit := argsFunc, exitFunc
	defer func() {
		argsFunc = prevArgs
		exitFunc = prevExit
		testMu.Unlock()
	}()

	argsFunc = func() []string { return []string{"prog", "alpha", "中文😀"} }
	if got := ArgCount(); got != 2 {
		t.Fatalf("ArgCount=%v，期望 2", got)
	}
	if got := ArgAt(0).ToUTF8(); got != "alpha" {
		t.Fatalf("ArgAt(0)=%q", got)
	}
	if got := ArgAt(1).ToUTF8(); got != "中文😀" {
		t.Fatalf("ArgAt(1)=%q", got)
	}
	all := Args()
	if len(all) != 2 || all[0].ToUTF8() != "alpha" || all[1].ToUTF8() != "中文😀" {
		t.Fatalf("Args=%+v", all)
	}
	for _, bad := range []float64{-1, 2, 1.5, math.NaN()} {
		msg, trapped := tynelrt.CatchDataError(func() { _ = ArgAt(bad) })
		if !trapped || !strings.Contains(msg, "参数索引") {
			t.Errorf("ArgAt(%v) 应触发 DataError，trapped=%v msg=%q", bad, trapped, msg)
		}
	}

	gotCode := -1
	exitFunc = func(code int) { gotCode = code }
	Exit(42)
	if gotCode != 42 {
		t.Fatalf("Exit(42) 调用退出码 %d", gotCode)
	}
	for _, bad := range []float64{-1, 256, 3.5, math.Inf(1)} {
		msg, trapped := tynelrt.CatchDataError(func() { Exit(bad) })
		if !trapped || !strings.Contains(msg, "退出状态码") {
			t.Errorf("Exit(%v) 应触发 DataError，trapped=%v msg=%q", bad, trapped, msg)
		}
	}
}

func TestEnvAndCwd(t *testing.T) {
	testMu.Lock()
	prevLookup, prevEnv := lookupEnvFunc, environFunc
	defer func() {
		lookupEnvFunc = prevLookup
		environFunc = prevEnv
		testMu.Unlock()
	}()

	envMap := map[string]string{"Z_KEY": "1", "EMPTY_KEY": "", "A_KEY": "hi"}
	lookupEnvFunc = func(k string) (string, bool) { v, ok := envMap[k]; return v, ok }
	environFunc = func() []string { return []string{"Z_KEY=1", "EMPTY_KEY=", "A_KEY=hi", "A_KEY=dup"} }

	if v, ok := GetEnv(tynelrt.StringFromUTF8("A_KEY")); !ok || v.ToUTF8() != "hi" {
		t.Fatalf("GetEnv(A_KEY)=%q,%v", v.ToUTF8(), ok)
	}
	if v, ok := GetEnv(tynelrt.StringFromUTF8("EMPTY_KEY")); !ok || v.ToUTF8() != "" {
		t.Fatalf("GetEnv(EMPTY_KEY)=%q,%v", v.ToUTF8(), ok)
	}
	if _, ok := GetEnv(tynelrt.StringFromUTF8("NO_SUCH")); ok {
		t.Fatal("GetEnv(NO_SUCH) should be false")
	}

	keys := EnvKeys()
	if len(keys) != 3 || keys[0].ToUTF8() != "A_KEY" || keys[1].ToUTF8() != "EMPTY_KEY" || keys[2].ToUTF8() != "Z_KEY" {
		t.Fatalf("EnvKeys=%+v", keys)
	}

	ok, dir, errStr := Cwd()
	if !ok || dir.Len() == 0 || errStr.Len() != 0 {
		t.Fatalf("Cwd failed: ok=%v dir=%q err=%q", ok, dir.ToUTF8(), errStr.ToUTF8())
	}
}

func TestExecControlled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell test")
	}

	// 1. 正常执行 + stdin + clearEnv
	ok, code, out, errOut, timedOut, errMsg := Exec(
		tynelrt.StringFromUTF8("/bin/sh"),
		[]tynelrt.String{tynelrt.StringFromUTF8("-c"), tynelrt.StringFromUTF8("read line; printf '%s:%s' \"$FOO\" \"$line\"")},
		tynelrt.String{},
		[]tynelrt.String{tynelrt.StringFromUTF8("FOO=bar")},
		true,
		tynelrt.StringFromUTF8("hello-stdin\n"),
		5000,
	)
	if !ok || code != 0 || timedOut || errMsg.Len() != 0 || out.ToUTF8() != "bar:hello-stdin" || errOut.Len() != 0 {
		t.Fatalf("exec ok failed: ok=%v code=%v out=%q errOut=%q timedOut=%v err=%q",
			ok, code, out.ToUTF8(), errOut.ToUTF8(), timedOut, errMsg.ToUTF8())
	}

	// 2. 非零退出码
	ok, code, _, errOut, timedOut, _ = Exec(
		tynelrt.StringFromUTF8("/bin/sh"),
		[]tynelrt.String{tynelrt.StringFromUTF8("-c"), tynelrt.StringFromUTF8("echo boom >&2; exit 7")},
		tynelrt.String{}, nil, false, tynelrt.String{}, 5000,
	)
	if ok || code != 7 || timedOut || strings.TrimSpace(errOut.ToUTF8()) != "boom" {
		t.Fatalf("exec exit 7 unexpected: ok=%v code=%v errOut=%q timedOut=%v", ok, code, errOut.ToUTF8(), timedOut)
	}

	// 3. 超时终止
	ok, code, _, _, timedOut, _ = Exec(
		tynelrt.StringFromUTF8("/bin/sleep"),
		[]tynelrt.String{tynelrt.StringFromUTF8("5")},
		tynelrt.String{}, nil, false, tynelrt.String{}, 80,
	)
	if ok || !timedOut || code != -1 {
		t.Fatalf("exec timeout unexpected: ok=%v code=%v timedOut=%v", ok, code, timedOut)
	}

	// 4. 空命令、非法 env 与不存在程序
	ok, _, _, _, _, _ = Exec(tynelrt.String{}, nil, tynelrt.String{}, nil, false, tynelrt.String{}, 0)
	if ok {
		t.Fatal("empty program should fail")
	}
	ok, _, _, _, _, _ = Exec(tynelrt.StringFromUTF8("/bin/echo"), nil, tynelrt.String{}, []tynelrt.String{tynelrt.StringFromUTF8("BADENV")}, false, tynelrt.String{}, 0)
	if ok {
		t.Fatal("malformed env should fail")
	}

	// 5. 非法 timeoutMs 触发 DataError
	for _, bad := range []float64{-1, 1.5, math.NaN(), math.Inf(1)} {
		_, trapped := tynelrt.CatchDataError(func() {
			Exec(tynelrt.StringFromUTF8("/bin/echo"), nil, tynelrt.String{}, nil, false, tynelrt.String{}, bad)
		})
		if !trapped {
			t.Fatalf("timeoutMs=%v should trap DataError", bad)
		}
	}
}
