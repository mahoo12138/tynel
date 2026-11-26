package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// LockRoot 记录根项目在锁定时的身份。
type LockRoot struct {
	Name           string `json:"name"`
	Version        string `json:"version"`
	ManifestSHA256 string `json:"manifestSha256"`
}

// LockedPackage 描述 tynel.lock 中单个已解析并锁定的依赖包。
type LockedPackage struct {
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	SourceType    string            `json:"sourceType"` // "path" 或 "archive"
	Source        string            `json:"source"`
	ArchiveSHA256 string            `json:"archiveSha256,omitempty"`
	TreeSHA256    string            `json:"treeSha256"`
	Exports       map[string]string `json:"exports,omitempty"`
	Dependencies  map[string]string `json:"dependencies,omitempty"`
}

// Lockfile 是 tynel.lock 的规范结构。
type Lockfile struct {
	SchemaVersion int             `json:"schemaVersion"`
	Root          LockRoot        `json:"root"`
	Packages      []LockedPackage `json:"packages"`
}

// DecodeLock 严格解码并校验 tynel.lock 字节。
func DecodeLock(data []byte) (*Lockfile, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var l Lockfile
	if err := dec.Decode(&l); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "lock.invalid", "无法解析 %s", LockFile).WithDetail(err.Error())
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 存在尾随内容", LockFile)
	}
	if err := l.Validate(); err != nil {
		return nil, err
	}
	return &l, nil
}

// Validate 校验锁文件结构不变量。
func (l *Lockfile) Validate() error {
	if l == nil {
		return diagnostic.New(diagnostic.Environment, "lock.invalid", "锁文件为空")
	}
	if l.SchemaVersion != LockSchemaVersion {
		return diagnostic.New(diagnostic.Environment, "lock.invalid",
			"%s 的 schemaVersion 为 %d，只支持 %d", LockFile, l.SchemaVersion, LockSchemaVersion)
	}
	if err := ValidatePackageName(l.Root.Name); err != nil {
		return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 的根包名非法：%v", LockFile, err)
	}
	if _, err := ParseVersion(l.Root.Version); err != nil {
		return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 的根版本非法：%v", LockFile, err)
	}
	if !isHex64(l.Root.ManifestSHA256) {
		return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 缺少合法的 root.manifestSha256", LockFile)
	}
	seen := make(map[string]bool, len(l.Packages))
	for _, pkg := range l.Packages {
		if err := ValidatePackageName(pkg.Name); err != nil {
			return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 包含非法包名 %q", LockFile, pkg.Name)
		}
		if seen[pkg.Name] {
			return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 重复锁定包 %q", LockFile, pkg.Name)
		}
		seen[pkg.Name] = true
		if _, err := ParseVersion(pkg.Version); err != nil {
			return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 中包 %q 的版本 %q 非法", LockFile, pkg.Name, pkg.Version)
		}
		switch pkg.SourceType {
		case "path":
			if pkg.ArchiveSHA256 != "" {
				return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 中 path 包 %q 不应包含 archiveSha256", LockFile, pkg.Name)
			}
		case "archive":
			if !isHex64(pkg.ArchiveSHA256) {
				return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 中 archive 包 %q 缺少合法 archiveSha256", LockFile, pkg.Name)
			}
		default:
			return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 中包 %q 的 sourceType %q 非法", LockFile, pkg.Name, pkg.SourceType)
		}
		if strings.TrimSpace(pkg.Source) == "" || filepath.IsAbs(pkg.Source) || strings.Contains(pkg.Source, "\\") {
			return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 中包 %q 的 source %q 必须为正斜杠相对路径", LockFile, pkg.Name, pkg.Source)
		}
		if !isHex64(pkg.TreeSHA256) {
			return diagnostic.New(diagnostic.Environment, "lock.invalid", "%s 中包 %q 缺少合法 treeSha256", LockFile, pkg.Name)
		}
	}
	return nil
}

// EncodeLock 将锁文件按确定性顺序编码为规范 JSON。
func EncodeLock(l *Lockfile) ([]byte, error) {
	if l == nil {
		return nil, diagnostic.New(diagnostic.Internal, "lock.nil", "锁文件对象为空")
	}
	copyLock := *l
	pkgs := make([]LockedPackage, len(l.Packages))
	copy(pkgs, l.Packages)
	sort.Slice(pkgs, func(i, j int) bool {
		if pkgs[i].Name != pkgs[j].Name {
			return pkgs[i].Name < pkgs[j].Name
		}
		return pkgs[i].Version < pkgs[j].Version
	})
	copyLock.Packages = pkgs
	if err := copyLock.Validate(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(&copyLock); err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "lock.encode", "无法序列化 %s", LockFile).WithDetail(err.Error())
	}
	return buf.Bytes(), nil
}

// LoadLock 读取并校验项目根目录的 tynel.lock，返回结构、原始字节与 SHA-256。
func LoadLock(dir string) (*Lockfile, []byte, string, error) {
	lockPath := filepath.Join(dir, LockFile)
	data, err := os.ReadFile(lockPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, "", diagnostic.New(diagnostic.Environment, "lock.missing",
				"项目 %s 缺少 %s；请先运行 tynel pkg lock", dir, LockFile)
		}
		return nil, nil, "", diagnostic.New(diagnostic.Environment, "pkg.io", "无法读取 %s", lockPath).WithDetail(err.Error())
	}
	l, err := DecodeLock(data)
	if err != nil {
		return nil, nil, "", err
	}
	return l, data, sha256Hex(data), nil
}

// WriteLockAtomic 以临时文件加改名的方式原子写出 tynel.lock，返回新文件 SHA-256。
func WriteLockAtomic(dir string, l *Lockfile) (string, error) {
	data, err := EncodeLock(l)
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".tynel-lock-*")
	if err != nil {
		return "", diagnostic.New(diagnostic.Environment, "pkg.io", "无法创建临时锁文件").WithDetail(err.Error())
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return "", diagnostic.New(diagnostic.Environment, "pkg.io", "写入临时锁文件失败").WithDetail(err.Error())
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return "", diagnostic.New(diagnostic.Environment, "pkg.io", "关闭临时锁文件失败").WithDetail(err.Error())
	}
	target := filepath.Join(dir, LockFile)
	if err := os.Rename(tmpPath, target); err != nil {
		os.Remove(tmpPath)
		return "", diagnostic.New(diagnostic.Environment, "pkg.io", "替换 %s 失败", target).WithDetail(err.Error())
	}
	return sha256Hex(data), nil
}

// HashTree 对包目录内全部有效普通文件计算确定性内容树摘要。
// 跳过版本控制、构建输出与平台元数据目录（.git、.work、out、bin、.DS_Store、tynel.lock），
// 并拒绝指向包根之外的符号链接。
func HashTree(dir string) (string, error) {
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return "", diagnostic.New(diagnostic.Environment, "pkg.io", "无法解析包目录 %s", dir).WithDetail(err.Error())
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", diagnostic.New(diagnostic.Environment, "pkg.io", "包目录 %s 不存在或不可访问", dir).WithDetail(err.Error())
	}
	realRoot = filepath.Clean(realRoot)

	var entries []string
	err = filepath.WalkDir(realRoot, func(current string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if current == realRoot {
			return nil
		}
		rel, err := filepath.Rel(realRoot, current)
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(rel)
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == ".work" || name == "out" || name == "bin" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if name == ".DS_Store" || name == LockFile {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			target, err := filepath.EvalSymlinks(current)
			if err != nil {
				return diagnostic.New(diagnostic.Environment, "pkg.unsafe-symlink", "包目录 %s 内存在悬空符号链接 %s", dir, slash)
			}
			targetRel, err := filepath.Rel(realRoot, filepath.Clean(target))
			if err != nil || targetRel == ".." || strings.HasPrefix(targetRel, ".."+string(filepath.Separator)) {
				return diagnostic.New(diagnostic.Source, "project.outside-root", "包内符号链接 %s 指向包根目录之外", slash)
			}
		}
		info, err := os.Stat(current)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		entries = append(entries, slash+"\x00"+sha256Hex(data))
		return nil
	})
	if err != nil {
		if _, ok := err.(*diagnostic.Diagnostic); ok {
			return "", err
		}
		return "", diagnostic.New(diagnostic.Environment, "pkg.io", "无法遍历包目录 %s", dir).WithDetail(err.Error())
	}
	sort.Strings(entries)
	h := sha256.New()
	for _, line := range entries {
		h.Write([]byte(line))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
