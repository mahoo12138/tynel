// Package rtfs 提供 Native ABI v1 @tynel/fs 的受控同步文件与目录实现（显式结果模型）。
package rtfs

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	rtbytes "github.com/Mahoo12138/tynel/runtime/bytes"
	"github.com/Mahoo12138/tynel/runtime/tynelrt"
)

// MaxFileBytes 是 readTextFile 单次读取的 64 MiB 保护上限。
const MaxFileBytes = 64 << 20

func checkPath(label string, p tynelrt.String) (string, tynelrt.String, tynelrt.String) {
	u := p.Units()
	if len(u) == 0 {
		return "", tynelrt.StringFromUTF8("EINVAL"), tynelrt.StringFromUTF8(label + " 路径不能为空")
	}
	for _, c := range u {
		if c == 0 {
			return "", tynelrt.StringFromUTF8("EINVAL"), tynelrt.StringFromUTF8(label + " 路径包含非法 NUL 字节")
		}
	}
	return p.ToUTF8(), tynelrt.String{}, tynelrt.String{}
}

func errorCode(err error) string {
	if code := errnoCode(err); code != "" {
		return code
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "ENOENT"
	case errors.Is(err, fs.ErrExist):
		return "EEXIST"
	case errors.Is(err, fs.ErrPermission):
		return "EACCES"
	case errors.Is(err, fs.ErrInvalid):
		return "EINVAL"
	}
	return "EIO"
}

func fsErr(err error) (bool, tynelrt.String, tynelrt.String) {
	return false, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
}

func ReadTextFile(p tynelrt.String) (bool, tynelrt.String, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("readTextFile", p)
	if code.Len() > 0 {
		return false, tynelrt.String{}, code, errMsg
	}
	f, err := os.Open(path)
	if err != nil {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	if info.IsDir() {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8("EISDIR"), tynelrt.StringFromUTF8("不能以文本方式读取目录: " + path)
	}
	if info.Size() > MaxFileBytes {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8("EFBIG"), tynelrt.StringFromUTF8("文件超过 64 MiB 文本读取上限")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	if len(data) > MaxFileBytes {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8("EFBIG"), tynelrt.StringFromUTF8("文件超过 64 MiB 文本读取上限")
	}
	return true, tynelrt.StringFromUTF8(string(data)), tynelrt.String{}, tynelrt.String{}
}

func WriteTextFile(p, content tynelrt.String) (bool, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("writeTextFile", p)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	if err := os.WriteFile(path, []byte(content.ToUTF8()), 0o644); err != nil {
		return fsErr(err)
	}
	return true, tynelrt.String{}, tynelrt.String{}
}

func AppendTextFile(p, content tynelrt.String) (bool, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("appendTextFile", p)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fsErr(err)
	}
	if _, err := io.WriteString(f, content.ToUTF8()); err != nil {
		_ = f.Close()
		return fsErr(err)
	}
	if err := f.Close(); err != nil {
		return fsErr(err)
	}
	return true, tynelrt.String{}, tynelrt.String{}
}

func Exists(p tynelrt.String) (bool, bool, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("exists", p)
	if code.Len() > 0 {
		return false, false, code, errMsg
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return true, false, tynelrt.String{}, tynelrt.String{}
		}
		return false, false, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	return true, true, tynelrt.String{}, tynelrt.String{}
}

func Stat(p tynelrt.String) (bool, bool, bool, float64, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("stat", p)
	if code.Len() > 0 {
		return false, false, false, 0, code, errMsg
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, false, false, 0, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	return true, info.Mode().IsRegular(), info.IsDir(), float64(info.Size()), tynelrt.String{}, tynelrt.String{}
}

func ReadDir(p tynelrt.String) (bool, []tynelrt.String, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("readDir", p)
	if code.Len() > 0 {
		return false, nil, code, errMsg
	}
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return false, nil, tynelrt.StringFromUTF8("ENOTDIR"), tynelrt.StringFromUTF8("不是目录: " + path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, nil, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	sort.Strings(names)
	out := make([]tynelrt.String, len(names))
	for i, name := range names {
		out[i] = tynelrt.StringFromUTF8(name)
	}
	return true, out, tynelrt.String{}, tynelrt.String{}
}

func Mkdir(p tynelrt.String) (bool, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("mkdir", p)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		return fsErr(err)
	}
	return true, tynelrt.String{}, tynelrt.String{}
}

func MkdirAll(p tynelrt.String) (bool, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("mkdirAll", p)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return fsErr(err)
	}
	return true, tynelrt.String{}, tynelrt.String{}
}

func Remove(p tynelrt.String) (bool, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("remove", p)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	if err := os.Remove(path); err != nil {
		return fsErr(err)
	}
	return true, tynelrt.String{}, tynelrt.String{}
}

func RemoveAll(p tynelrt.String) (bool, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("removeAll", p)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	if err := os.RemoveAll(path); err != nil {
		return fsErr(err)
	}
	return true, tynelrt.String{}, tynelrt.String{}
}

func Rename(oldP, newP tynelrt.String) (bool, tynelrt.String, tynelrt.String) {
	oldPath, code, errMsg := checkPath("rename", oldP)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	newPath, code, errMsg := checkPath("rename", newP)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		return fsErr(err)
	}
	return true, tynelrt.String{}, tynelrt.String{}
}

func CopyFile(src, dst tynelrt.String) (bool, tynelrt.String, tynelrt.String) {
	srcPath, code, errMsg := checkPath("copyFile", src)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	dstPath, code, errMsg := checkPath("copyFile", dst)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	sf, err := os.Open(srcPath)
	if err != nil {
		return fsErr(err)
	}
	defer sf.Close()
	info, err := sf.Stat()
	if err != nil {
		return fsErr(err)
	}
	if info.IsDir() {
		return false, tynelrt.StringFromUTF8("EISDIR"), tynelrt.StringFromUTF8("不能复制目录: " + srcPath)
	}
	df, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fsErr(err)
	}
	if _, err := io.Copy(df, sf); err != nil {
		_ = df.Close()
		return fsErr(err)
	}
	if err := df.Close(); err != nil {
		return fsErr(err)
	}
	return true, tynelrt.String{}, tynelrt.String{}
}

func Cwd() (bool, tynelrt.String, tynelrt.String, tynelrt.String) {
	wd, err := os.Getwd()
	if err != nil {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	return true, tynelrt.StringFromUTF8(wd), tynelrt.String{}, tynelrt.String{}
}

func checkNoNul(label string, p tynelrt.String) (string, tynelrt.String, tynelrt.String) {
	for _, c := range p.Units() {
		if c == 0 {
			return "", tynelrt.StringFromUTF8("EINVAL"), tynelrt.StringFromUTF8(label + " 参数包含非法 NUL 字节")
		}
	}
	return p.ToUTF8(), tynelrt.String{}, tynelrt.String{}
}

func ReadBytesFile(p tynelrt.String) (bool, *rtbytes.Buffer, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("readBytesFile", p)
	if code.Len() > 0 {
		return false, rtbytes.FromSlice(nil), code, errMsg
	}
	f, err := os.Open(path)
	if err != nil {
		return false, rtbytes.FromSlice(nil), tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, rtbytes.FromSlice(nil), tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	if info.IsDir() {
		return false, rtbytes.FromSlice(nil), tynelrt.StringFromUTF8("EISDIR"), tynelrt.StringFromUTF8("不能以二进制方式读取目录: " + path)
	}
	if info.Size() > MaxFileBytes {
		return false, rtbytes.FromSlice(nil), tynelrt.StringFromUTF8("EFBIG"), tynelrt.StringFromUTF8("文件超过 64 MiB 二进制读取上限")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return false, rtbytes.FromSlice(nil), tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	if len(data) > MaxFileBytes {
		return false, rtbytes.FromSlice(nil), tynelrt.StringFromUTF8("EFBIG"), tynelrt.StringFromUTF8("文件超过 64 MiB 二进制读取上限")
	}
	return true, rtbytes.FromSlice(data), tynelrt.String{}, tynelrt.String{}
}

func WriteBytesFile(p tynelrt.String, data *rtbytes.Buffer) (bool, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("writeBytesFile", p)
	if code.Len() > 0 {
		return false, code, errMsg
	}
	if err := os.WriteFile(path, data.Data(), 0o644); err != nil {
		return fsErr(err)
	}
	return true, tynelrt.String{}, tynelrt.String{}
}

func Realpath(p tynelrt.String) (bool, tynelrt.String, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("realpath", p)
	if code.Len() > 0 {
		return false, tynelrt.String{}, code, errMsg
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	abs, err := filepath.Abs(resolved)
	if err != nil {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	return true, tynelrt.StringFromUTF8(abs), tynelrt.String{}, tynelrt.String{}
}

func SymlinkTarget(p tynelrt.String) (bool, tynelrt.String, tynelrt.String, tynelrt.String) {
	path, code, errMsg := checkPath("symlinkTarget", p)
	if code.Len() > 0 {
		return false, tynelrt.String{}, code, errMsg
	}
	target, err := os.Readlink(path)
	if err != nil {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	return true, tynelrt.StringFromUTF8(target), tynelrt.String{}, tynelrt.String{}
}

func MakeTempDir(dir, prefix tynelrt.String) (bool, tynelrt.String, tynelrt.String, tynelrt.String) {
	dirStr, code, errMsg := checkNoNul("makeTempDir dir", dir)
	if code.Len() > 0 {
		return false, tynelrt.String{}, code, errMsg
	}
	prefixStr, code, errMsg := checkNoNul("makeTempDir prefix", prefix)
	if code.Len() > 0 {
		return false, tynelrt.String{}, code, errMsg
	}
	created, err := os.MkdirTemp(dirStr, prefixStr)
	if err != nil {
		return false, tynelrt.String{}, tynelrt.StringFromUTF8(errorCode(err)), tynelrt.StringFromUTF8(err.Error())
	}
	return true, tynelrt.StringFromUTF8(created), tynelrt.String{}, tynelrt.String{}
}
