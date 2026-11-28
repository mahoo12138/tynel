package profile

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime/pprof"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/internal/debuginfo"
)

func buildSyntheticPprof(t *testing.T, packed bool) []byte {
	t.Helper()
	var strTable = []string{
		"",
		"cpu",
		"nanoseconds",
		"main.m0$hotLeaf",
		"main.m0$caller",
		"runtime.mallocgc",
		"src/hot.ts",
	}

	appendTag := func(b []byte, fn, wt uint64) []byte {
		return binary.AppendUvarint(b, (fn<<3)|wt)
	}
	appendVarintField := func(b []byte, fn, val uint64) []byte {
		b = appendTag(b, fn, 0)
		return binary.AppendUvarint(b, val)
	}
	appendBytesField := func(b []byte, fn uint64, sub []byte) []byte {
		b = appendTag(b, fn, 2)
		b = binary.AppendUvarint(b, uint64(len(sub)))
		return append(b, sub...)
	}

	encodeVT := func(ti, ui uint64) []byte {
		var b []byte
		b = appendVarintField(b, 1, ti)
		b = appendVarintField(b, 2, ui)
		return b
	}
	encodeFunc := func(id, nameIdx, fileIdx, startLine uint64) []byte {
		var b []byte
		b = appendVarintField(b, 1, id)
		b = appendVarintField(b, 2, nameIdx)
		b = appendVarintField(b, 4, fileIdx)
		b = appendVarintField(b, 5, startLine)
		return b
	}
	encodeLoc := func(id, funcID, line uint64) []byte {
		var ln []byte
		ln = appendVarintField(ln, 1, funcID)
		ln = appendVarintField(ln, 2, line)
		var b []byte
		b = appendVarintField(b, 1, id)
		b = appendBytesField(b, 4, ln)
		return b
	}
	encodeSample := func(locs []uint64, vals []uint64) []byte {
		var b []byte
		if packed {
			var lp, vp []byte
			for _, id := range locs {
				lp = binary.AppendUvarint(lp, id)
			}
			for _, v := range vals {
				vp = binary.AppendUvarint(vp, v)
			}
			b = appendBytesField(b, 1, lp)
			b = appendBytesField(b, 2, vp)
			return b
		}
		for _, id := range locs {
			b = appendVarintField(b, 1, id)
		}
		for _, v := range vals {
			b = appendVarintField(b, 2, v)
		}
		return b
	}

	var pb []byte
	pb = appendBytesField(pb, 1, encodeVT(1, 2))
	pb = appendBytesField(pb, 2, encodeSample([]uint64{1, 2, 1}, []uint64{30000000})) // 含递归去重验证
	pb = appendBytesField(pb, 2, encodeSample([]uint64{3, 2}, []uint64{10000000}))
	pb = appendBytesField(pb, 4, encodeLoc(1, 1, 12))
	pb = appendBytesField(pb, 4, encodeLoc(2, 2, 20))
	pb = appendBytesField(pb, 4, encodeLoc(3, 3, 1))
	pb = appendBytesField(pb, 5, encodeFunc(1, 3, 6, 10))
	pb = appendBytesField(pb, 5, encodeFunc(2, 4, 6, 18))
	pb = appendBytesField(pb, 5, encodeFunc(3, 5, 0, 1))
	for _, s := range strTable {
		pb = appendBytesField(pb, 6, []byte(s))
	}

	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(pb); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return gz.Bytes()
}

func TestDecodeSyntheticPackedAndUnpackedAndAnalyze(t *testing.T) {
	for _, packed := range []bool{true, false} {
		raw := buildSyntheticPprof(t, packed)
		p, err := DecodeBytes(raw)
		if err != nil {
			t.Fatalf("DecodeBytes(packed=%v) 失败：%v", packed, err)
		}
		rep, err := Analyze("cpu.pprof", p, Options{Top: 10})
		if err != nil {
			t.Fatalf("Analyze 失败：%v", err)
		}
		if rep.TotalValue != 40000000 {
			t.Fatalf("TotalValue=%d，期望 40000000", rep.TotalValue)
		}
		if rep.UserFlatValue != 30000000 {
			t.Fatalf("UserFlatValue=%d，期望 30000000", rep.UserFlatValue)
		}
		// 验证 hotLeaf 虽然在一个样本里出现两次，Cum 只累计一次（30ms）。
		if rep.Functions[0].TynelName != "hotLeaf" || rep.Functions[0].Cum != 30000000 {
			t.Fatalf("hotLeaf 归因或递归去重异常：%+v", rep.Functions[0])
		}
		if rep.Lines[0].File != "src/hot.ts" || rep.Lines[0].Line != 12 {
			t.Fatalf("行热点应定位到 src/hot.ts:12，实际：%+v", rep.Lines[0])
		}

		// --user-only 应过滤 runtime.mallocgc。
		userRep, err := Analyze("cpu.pprof", p, Options{UserOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		for _, fn := range userRep.Functions {
			if fn.Kind != debuginfo.KindUser {
				t.Errorf("UserOnly 不应包含非用户函数：%+v", fn)
			}
		}
	}
}

func TestDecodeRealRuntimeHeapProfile(t *testing.T) {
	var buf bytes.Buffer
	if err := pprof.WriteHeapProfile(&buf); err != nil {
		t.Fatalf("WriteHeapProfile 失败：%v", err)
	}
	p, err := DecodeBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("解码真实 Go heap pprof 失败：%v", err)
	}
	rep, err := Analyze("mem.pprof", p, Options{})
	if err != nil {
		t.Fatalf("Analyze 真实 heap pprof 失败：%v", err)
	}
	if rep.SampleType != "alloc_space" && rep.SampleType == "" {
		t.Errorf("SampleType 不应为空：%+v", rep)
	}
}

func TestProfileNegativeDiagnostics(t *testing.T) {
	// 1. 缺失文件 -> profile.file-unreadable (退出 4)
	_, err := DecodeFile(filepath.Join(t.TempDir(), "missing.pprof"))
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "profile.file-unreadable" || diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("缺失文件应报 profile.file-unreadable，实际：%v", err)
	}

	// 2. 空/损坏文件 -> profile.invalid (退出 1)
	for _, bad := range [][]byte{{}, []byte("not a valid protobuf or gzip"), {0x1f, 0x8b, 0x00, 0xff}} {
		_, err := DecodeBytes(bad)
		if !errors.As(err, &d) || d.Code != "profile.invalid" || diagnostic.ExitCode(err) != diagnostic.ExitSource {
			t.Fatalf("损坏样本应报 profile.invalid，实际：%v", err)
		}
	}

	// 3. 未知 --sample -> profile.unknown-sample (退出 1)
	badFile := filepath.Join(t.TempDir(), "cpu.pprof")
	if err := os.WriteFile(badFile, buildSyntheticPprof(t, true), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := DecodeFile(badFile)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Analyze(badFile, p, Options{SampleType: "nope"})
	if !errors.As(err, &d) || d.Code != "profile.unknown-sample" || diagnostic.ExitCode(err) != diagnostic.ExitSource {
		t.Fatalf("未知样本类型应报 profile.unknown-sample，实际：%v", err)
	}
}
