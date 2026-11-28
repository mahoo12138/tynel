package rtfs

import (
	"path/filepath"
	"testing"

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
