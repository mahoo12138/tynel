package rtfs

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	rtbytes "github.com/Mahoo12138/tynel/runtime/bytes"
	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

func str(s string) tynelrt.String { return tynelrt.StringFromUTF8(s) }

func TestFsExplicitResultOperations(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "nested", "a")
	if ok, code, msg := MkdirAll(str(sub)); !ok || code.Len() != 0 || msg.Len() != 0 {
		t.Fatalf("MkdirAll 失败：%v %q %q", ok, code.ToUTF8(), msg.ToUTF8())
	}
	fileA := filepath.Join(sub, "hello.txt")
	if ok, _, _ := WriteTextFile(str(fileA), str("hello")); !ok {
		t.Fatal("WriteTextFile 失败")
	}
	if ok, _, _ := AppendTextFile(str(fileA), str("\n中文")); !ok {
		t.Fatal("AppendTextFile 失败")
	}
	ok, text, code, _ := ReadTextFile(str(fileA))
	if !ok || code.Len() != 0 || text.ToUTF8() != "hello\n中文" {
		t.Fatalf("ReadTextFile=%v %q %q", ok, text.ToUTF8(), code.ToUTF8())
	}
	ok, exists, _, _ := Exists(str(fileA))
	if !ok || !exists {
		t.Fatal("Exists 应返回 true")
	}
	ok, isFile, isDir, size, _, _ := Stat(str(fileA))
	if !ok || !isFile || isDir || size != 12 {
		t.Fatalf("Stat=%v isFile=%v isDir=%v size=%v", ok, isFile, isDir, size)
	}

	fileB := filepath.Join(sub, "copy.txt")
	if ok, _, _ := CopyFile(str(fileA), str(fileB)); !ok {
		t.Fatal("CopyFile 失败")
	}
	fileC := filepath.Join(sub, "renamed.txt")
	if ok, _, _ := Rename(str(fileB), str(fileC)); !ok {
		t.Fatal("Rename 失败")
	}
	ok, entries, _, _ := ReadDir(str(sub))
	if !ok || len(entries) != 2 || entries[0].ToUTF8() != "hello.txt" || entries[1].ToUTF8() != "renamed.txt" {
		t.Fatalf("ReadDir 排序异常：%v len=%d", ok, len(entries))
	}

	// 显式失败模型：绝不触发 DataError 或 panic。
	if ok, _, code, _ := ReadTextFile(str(filepath.Join(sub, "missing.txt"))); ok || code.ToUTF8() != "ENOENT" {
		t.Fatalf("缺失文件应返回 ENOENT，实际 ok=%v code=%q", ok, code.ToUTF8())
	}
	if ok, _, code, _ := ReadTextFile(str(sub)); ok || code.ToUTF8() != "EISDIR" {
		t.Fatalf("读目录应返回 EISDIR，实际 ok=%v code=%q", ok, code.ToUTF8())
	}
	if ok, _, code, _ := ReadTextFile(str("")); ok || code.ToUTF8() != "EINVAL" {
		t.Fatalf("空路径应返回 EINVAL，实际 ok=%v code=%q", ok, code.ToUTF8())
	}
	nulPath := tynelrt.StringFromUnits([]uint16{'a', 0, 'b'})
	if ok, _, code, _ := Exists(nulPath); ok || code.ToUTF8() != "EINVAL" {
		t.Fatalf("含 NUL 路径应返回 EINVAL，实际 ok=%v code=%q", ok, code.ToUTF8())
	}
	if ok, code, _ := Mkdir(str(sub)); ok || code.ToUTF8() != "EEXIST" {
		t.Fatalf("重复 Mkdir 应返回 EEXIST，实际 ok=%v code=%q", ok, code.ToUTF8())
	}
	if ok, code, _ := Remove(str(sub)); ok || code.ToUTF8() != "ENOTEMPTY" {
		t.Fatalf("删除非空目录应返回 ENOTEMPTY，实际 ok=%v code=%q", ok, code.ToUTF8())
	}
	if ok, _, code, _ := ReadDir(str(fileA)); ok || code.ToUTF8() != "ENOTDIR" {
		t.Fatalf("对普通文件 ReadDir 应返回 ENOTDIR，实际 ok=%v code=%q", ok, code.ToUTF8())
	}
	if ok, wd, _, _ := Cwd(); !ok || wd.Len() == 0 {
		t.Fatalf("Cwd 失败")
	}
	if ok, _, _ := Remove(str(fileC)); !ok {
		t.Fatal("Remove 失败")
	}
	if ok, _, _ := RemoveAll(str(filepath.Join(dir, "nested"))); !ok {
		t.Fatal("RemoveAll 失败")
	}
}

func TestClassifyWindowsErrno(t *testing.T) {
	cases := []struct {
		code uintptr
		want string
	}{
		{2, "ENOENT"},
		{3, "ENOENT"},
		{5, "EACCES"},
		{32, "EACCES"},
		{80, "EEXIST"},
		{183, "EEXIST"},
		{87, "EINVAL"},
		{123, "EINVAL"},
		{161, "EINVAL"},
		{145, "ENOTEMPTY"},
		{267, "ENOTDIR"},
		{999999, ""},
	}
	for _, tc := range cases {
		if got := classifyWindowsErrno(tc.code); got != tc.want {
			t.Errorf("classifyWindowsErrno(%d) = %q，期望 %q", tc.code, got, tc.want)
		}
	}
}

func TestFsBytesAndExtendedOperations(t *testing.T) {
	base := t.TempDir()
	ok, tmpDir, code, errMsg := MakeTempDir(str(base), str("tynel-s6b10-"))
	if !ok || code.Len() != 0 || errMsg.Len() != 0 || !strings.Contains(tmpDir.ToUTF8(), "tynel-s6b10-") {
		t.Fatalf("MakeTempDir 失败：ok=%v dir=%q code=%q err=%q", ok, tmpDir.ToUTF8(), code.ToUTF8(), errMsg.ToUTF8())
	}
	defer RemoveAll(tmpDir)

	nul := tynelrt.StringFromUnits([]uint16{'x', 0})
	if ok, _, code, _ := MakeTempDir(str(base), nul); ok || code.ToUTF8() != "EINVAL" {
		t.Fatalf("MakeTempDir NUL 应返回 EINVAL，实际 ok=%v code=%q", ok, code.ToUTF8())
	}

	binPath := filepath.Join(tmpDir.ToUTF8(), "raw.bin")
	payload := rtbytes.FromSlice([]byte{0x00, 0x01, 0x7f, 0x80, 0xfe, 0xff})
	if ok, code, errMsg := WriteBytesFile(str(binPath), payload); !ok {
		t.Fatalf("WriteBytesFile 失败：%q %q", code.ToUTF8(), errMsg.ToUTF8())
	}
	ok, gotBuf, code, errMsg := ReadBytesFile(str(binPath))
	if !ok || code.Len() != 0 || errMsg.Len() != 0 || !rtbytes.BytesEqual(gotBuf, payload) {
		t.Fatalf("ReadBytesFile 往返不符：ok=%v hex=%q", ok, rtbytes.BytesToHex(gotBuf).ToUTF8())
	}
	if ok, _, code, _ := ReadBytesFile(tmpDir); ok || code.ToUTF8() != "EISDIR" {
		t.Fatalf("ReadBytesFile 目录应返回 EISDIR，实际 ok=%v code=%q", ok, code.ToUTF8())
	}
	if ok, _, code, _ := ReadBytesFile(str(filepath.Join(tmpDir.ToUTF8(), "missing.bin"))); ok || code.ToUTF8() != "ENOENT" {
		t.Fatalf("ReadBytesFile 缺失文件应返回 ENOENT，实际 ok=%v code=%q", ok, code.ToUTF8())
	}

	ok, realBin, _, _ := Realpath(str(binPath))
	if !ok || !filepath.IsAbs(realBin.ToUTF8()) {
		t.Fatalf("Realpath 普通文件失败：ok=%v val=%q", ok, realBin.ToUTF8())
	}
	if ok, _, code, _ := Realpath(str(filepath.Join(tmpDir.ToUTF8(), "nope"))); ok || code.ToUTF8() != "ENOENT" {
		t.Fatalf("Realpath 缺失路径应返回 ENOENT，实际 ok=%v code=%q", ok, code.ToUTF8())
	}
	if ok, _, code, _ := SymlinkTarget(str(binPath)); ok || code.Len() == 0 {
		t.Fatalf("对普通文件 SymlinkTarget 应失败，实际 ok=%v code=%q", ok, code.ToUTF8())
	}

	if runtime.GOOS != "windows" {
		linkPath := filepath.Join(tmpDir.ToUTF8(), "link.bin")
		if err := os.Symlink("raw.bin", linkPath); err != nil {
			t.Fatalf("创建符号链接失败：%v", err)
		}
		ok, target, _, _ := SymlinkTarget(str(linkPath))
		if !ok || target.ToUTF8() != "raw.bin" {
			t.Fatalf("SymlinkTarget=%v %q，期望 raw.bin", ok, target.ToUTF8())
		}
		ok, realLink, _, _ := Realpath(str(linkPath))
		if !ok || realLink.ToUTF8() != realBin.ToUTF8() {
			t.Fatalf("Realpath(link)=%q，期望 %q", realLink.ToUTF8(), realBin.ToUTF8())
		}
	}
}
