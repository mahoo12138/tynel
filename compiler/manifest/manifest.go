package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

const (
	// ManifestFile 是 Tynel 项目清单文件名。
	ManifestFile = "tynel.json"
	// LockFile 是 Tynel 依赖锁文件名。
	LockFile = "tynel.lock"
	// CacheDir 是归档包内容寻址缓存目录（相对项目根）。
	CacheDir = ".work/pkg"
	// SchemaVersion 是当前 tynel.json 结构版本。
	SchemaVersion = 1
	// LockSchemaVersion 是当前 tynel.lock 结构版本。
	LockSchemaVersion = 1
)

// DependencySpec 描述 tynel.json 中的一条显式包依赖。
type DependencySpec struct {
	Version string `json:"version"`
	Path    string `json:"path,omitempty"`
	Archive string `json:"archive,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
}

// Manifest 描述一个 Tynel 项目或包的元数据、入口、导出表与显式依赖。
type Manifest struct {
	SchemaVersion int                       `json:"schemaVersion"`
	Name          string                    `json:"name"`
	Version       string                    `json:"version"`
	Entry         string                    `json:"entry,omitempty"`
	Exports       map[string]string         `json:"exports,omitempty"`
	Dependencies  map[string]DependencySpec `json:"dependencies,omitempty"`
}

// Decode 严格解码并校验 tynel.json 字节。
func Decode(data []byte) (*Manifest, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var m Manifest
	if err := dec.Decode(&m); err != nil {
		return nil, diagnostic.New(diagnostic.Source, "manifest.invalid", "无法解析 %s", ManifestFile).WithDetail(err.Error())
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, diagnostic.New(diagnostic.Source, "manifest.invalid", "%s 存在尾随内容", ManifestFile)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Encode 将清单编码为带缩进的规范 JSON。
func Encode(m *Manifest) ([]byte, error) {
	if m == nil {
		return nil, diagnostic.New(diagnostic.Internal, "manifest.nil", "清单对象为空")
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "manifest.encode", "无法序列化 %s", ManifestFile).WithDetail(err.Error())
	}
	return buf.Bytes(), nil
}

// Load 读取并校验目录下的 tynel.json，返回清单、原始字节与 SHA-256。
func Load(dir string) (*Manifest, []byte, string, error) {
	manifestPath := filepath.Join(dir, ManifestFile)
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			if npmErr := CheckNPMTrap(dir); npmErr != nil {
				return nil, nil, "", npmErr
			}
			return nil, nil, "", diagnostic.New(diagnostic.Environment, "manifest.missing", "目录 %s 中缺少 %s；运行 tynel init 初始化项目", dir, ManifestFile)
		}
		return nil, nil, "", diagnostic.New(diagnostic.Environment, "pkg.io", "无法读取 %s", manifestPath).WithDetail(err.Error())
	}
	m, err := Decode(data)
	if err != nil {
		return nil, nil, "", err
	}
	return m, data, sha256Hex(data), nil
}

// CheckNPMTrap 检测目录是否仅包含 package.json（不含 tynel.json），以明确拒绝 npm 兼容误用。
func CheckNPMTrap(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, ManifestFile)); err == nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err == nil {
		return diagnostic.New(diagnostic.Capability, "pkg.npm-unsupported",
			"目录 %s 包含 package.json 但缺少 %s；Tynel 不兼容 npm / package.json，请运行 tynel init 创建 %s", dir, ManifestFile, ManifestFile)
	}
	return nil
}

// Validate 校验清单的全部结构与语义不变量。
func (m *Manifest) Validate() error {
	if m == nil {
		return diagnostic.New(diagnostic.Source, "manifest.invalid", "清单不能为空")
	}
	if m.SchemaVersion != SchemaVersion {
		return diagnostic.New(diagnostic.Source, "manifest.unsupported-schema",
			"%s 的 schemaVersion 为 %d，只支持 %d", ManifestFile, m.SchemaVersion, SchemaVersion)
	}
	if err := ValidatePackageName(m.Name); err != nil {
		return err
	}
	if _, err := ParseVersion(m.Version); err != nil {
		return err
	}
	if m.Entry != "" {
		if err := ValidateRelativeTSPath(m.Entry, "entry"); err != nil {
			return err
		}
	}
	for subpath, target := range m.Exports {
		if err := ValidateExportSubpath(subpath); err != nil {
			return err
		}
		if err := ValidateRelativeTSPath(target, "exports["+subpath+"]"); err != nil {
			return err
		}
	}
	for depName, spec := range m.Dependencies {
		if err := ValidatePackageName(depName); err != nil {
			return err
		}
		if depName == m.Name {
			return diagnostic.New(diagnostic.Source, "pkg.cycle", "包 %q 不能将自身声明为依赖", m.Name)
		}
		if _, err := ParseConstraint(spec.Version); err != nil {
			return err
		}
		hasPath := strings.TrimSpace(spec.Path) != ""
		hasArchive := strings.TrimSpace(spec.Archive) != ""
		if hasPath == hasArchive {
			return diagnostic.New(diagnostic.Source, "manifest.bad-dependency",
				"依赖 %q 必须且只能声明 path 或 archive 之一", depName)
		}
		if hasPath {
			if err := ValidateRelativeDepPath(spec.Path, "dependencies."+depName+".path"); err != nil {
				return err
			}
			if strings.TrimSpace(spec.SHA256) != "" {
				return diagnostic.New(diagnostic.Source, "manifest.bad-dependency",
					"本地路径依赖 %q 不接受 sha256 字段（路径树摘要由 %s 记录）", depName, LockFile)
			}
		}
		if hasArchive {
			if err := ValidateRelativeDepPath(spec.Archive, "dependencies."+depName+".archive"); err != nil {
				return err
			}
			if !strings.HasSuffix(spec.Archive, ".tar.gz") && !strings.HasSuffix(spec.Archive, ".tgz") {
				return diagnostic.New(diagnostic.Source, "manifest.bad-dependency",
					"归档依赖 %q 的 archive %q 必须为 .tar.gz 或 .tgz 文件", depName, spec.Archive)
			}
			if spec.SHA256 != "" && !isHex64(spec.SHA256) {
				return diagnostic.New(diagnostic.Source, "manifest.bad-dependency",
					"归档依赖 %q 的 sha256 必须为 64 位小写十六进制", depName)
			}
		}
	}
	return nil
}

// EffectiveExports 返回包对外暴露的导出映射。若未显式声明 exports，则当且仅当
// entry 非空时默认导出 "." -> entry。
func (m *Manifest) EffectiveExports() map[string]string {
	out := make(map[string]string)
	if len(m.Exports) > 0 {
		for k, v := range m.Exports {
			out[k] = v
		}
		return out
	}
	if m.Entry != "" {
		out["."] = m.Entry
	}
	return out
}

// ValidatePackageName 检查合法包名，并阻止用户包占用保留的 @tynel 作用域。
func ValidatePackageName(name string) error {
	if name == "" || len(name) > 64 {
		return diagnostic.New(diagnostic.Source, "manifest.bad-name", "包名 %q 长度必须在 1 到 64 之间", name)
	}
	if strings.HasPrefix(name, stdlib.Prefix) || name == "@tynel" {
		return diagnostic.New(diagnostic.Source, "manifest.reserved-scope", "包名 %q 使用了编译器保留作用域 @tynel", name)
	}
	if strings.HasPrefix(name, "@") {
		rest := name[1:]
		parts := strings.Split(rest, "/")
		if len(parts) != 2 || !validIdentSegment(parts[0]) || !validIdentSegment(parts[1]) {
			return diagnostic.New(diagnostic.Source, "manifest.bad-name", "作用域包名 %q 必须为 @scope/name 小写字母数字短横线形式", name)
		}
		if parts[0] == "tynel" {
			return diagnostic.New(diagnostic.Source, "manifest.reserved-scope", "包名 %q 使用了编译器保留作用域 @tynel", name)
		}
		return nil
	}
	if !validIdentSegment(name) {
		return diagnostic.New(diagnostic.Source, "manifest.bad-name", "包名 %q 必须以小写字母开头，只包含小写字母、数字和短横线", name)
	}
	return nil
}

func validIdentSegment(s string) bool {
	if len(s) == 0 {
		return false
	}
	if s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

// ValidateExportSubpath 校验导出子路径：必须为 "." 或 "./<subpath>"。
func ValidateExportSubpath(subpath string) error {
	if subpath == "." {
		return nil
	}
	if !strings.HasPrefix(subpath, "./") {
		return diagnostic.New(diagnostic.Source, "manifest.bad-export", "导出键 %q 必须为 \".\" 或以 \"./\" 开头", subpath)
	}
	if strings.Contains(subpath, "\\") || strings.HasSuffix(subpath, "/") {
		return diagnostic.New(diagnostic.Source, "manifest.bad-export", "导出键 %q 含有非法斜杠或尾随斜杠", subpath)
	}
	trimmed := strings.TrimPrefix(subpath, "./")
	clean := path.Clean(trimmed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || clean != trimmed {
		return diagnostic.New(diagnostic.Source, "manifest.bad-export", "导出键 %q 必须为规范相对子路径", subpath)
	}
	if hasNodeModulesSegment(clean) {
		return diagnostic.New(diagnostic.Capability, "pkg.npm-unsupported", "导出键 %q 不允许包含 node_modules", subpath)
	}
	return nil
}

// ValidateRelativeTSPath 校验包根内规范相对 .ts 文件路径。
func ValidateRelativeTSPath(rel, field string) error {
	if strings.TrimSpace(rel) == "" || rel != strings.TrimSpace(rel) {
		return diagnostic.New(diagnostic.Source, "manifest.bad-path", "%s 路径 %q 不能为空或带首尾空白", field, rel)
	}
	if strings.Contains(rel, "\\") {
		return diagnostic.New(diagnostic.Source, "manifest.bad-path", "%s 路径 %q 不允许使用反斜杠", field, rel)
	}
	if path.IsAbs(rel) || filepath.IsAbs(rel) {
		return diagnostic.New(diagnostic.Source, "manifest.bad-path", "%s 路径 %q 不能是绝对路径", field, rel)
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return diagnostic.New(diagnostic.Source, "manifest.bad-path", "%s 路径 %q 不能越出包根目录", field, rel)
	}
	if !strings.HasSuffix(clean, ".ts") {
		return diagnostic.New(diagnostic.Source, "manifest.bad-path", "%s 路径 %q 必须指向 .ts 文件", field, rel)
	}
	if hasNodeModulesSegment(clean) {
		return diagnostic.New(diagnostic.Capability, "pkg.npm-unsupported", "%s 路径 %q 不允许指向 node_modules", field, rel)
	}
	return nil
}

// ValidateRelativeDepPath 校验依赖的相对路径或归档路径（允许 ../ 指向同级本地包，禁止绝对路径和 node_modules）。
func ValidateRelativeDepPath(rel, field string) error {
	if strings.TrimSpace(rel) == "" || rel != strings.TrimSpace(rel) {
		return diagnostic.New(diagnostic.Source, "manifest.bad-dependency", "%s 路径 %q 不能为空或带首尾空白", field, rel)
	}
	if strings.Contains(rel, "\\") {
		return diagnostic.New(diagnostic.Source, "manifest.bad-dependency", "%s 路径 %q 不允许使用反斜杠", field, rel)
	}
	if path.IsAbs(rel) || filepath.IsAbs(rel) {
		return diagnostic.New(diagnostic.Source, "manifest.bad-dependency", "%s 路径 %q 必须为相对路径，不允许硬编码绝对路径", field, rel)
	}
	if hasNodeModulesSegment(rel) {
		return diagnostic.New(diagnostic.Capability, "pkg.npm-unsupported", "%s 路径 %q 指向 node_modules；Tynel 不兼容 npm / node_modules", field, rel)
	}
	return nil
}

func hasNodeModulesSegment(p string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		if seg == "node_modules" {
			return true
		}
	}
	return false
}

// FindProjectRoot 从 startDir 向上查找包含 tynel.json 的最近目录。
func FindProjectRoot(startDir string) (string, bool) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", false
	}
	for {
		info, err := os.Stat(filepath.Join(dir, ManifestFile))
		if err == nil && !info.IsDir() {
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				return filepath.Clean(real), true
			}
			return filepath.Clean(dir), true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// Init 在指定目录初始化最小可运行的 Tynel 项目（tynel.json 与 src/main.ts）。
// 若目标目录已存在 tynel.json，拒绝覆写并返回环境错误。
func Init(dir, name string) (*Manifest, error) {
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "pkg.io", "无法解析目标目录 %s", dir).WithDetail(err.Error())
	}
	manifestPath := filepath.Join(absDir, ManifestFile)
	if _, err := os.Stat(manifestPath); err == nil {
		return nil, diagnostic.New(diagnostic.Environment, "manifest.already-exists", "目录 %s 已存在 %s，拒绝覆写", absDir, ManifestFile)
	}
	pkgName := strings.TrimSpace(name)
	if pkgName == "" {
		pkgName = derivePackageName(filepath.Base(absDir))
	}
	m := &Manifest{
		SchemaVersion: SchemaVersion,
		Name:          pkgName,
		Version:       "0.1.0",
		Entry:         "src/main.ts",
	}
	data, err := Encode(m)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(absDir, "src"), 0o755); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "pkg.io", "无法创建项目目录 %s", absDir).WithDetail(err.Error())
	}
	entryPath := filepath.Join(absDir, "src", "main.ts")
	if _, err := os.Stat(entryPath); os.IsNotExist(err) {
		starter := "import { writeStdoutLine } from \"@tynel/io\";\n\nwriteStdoutLine(\"Hello from " + pkgName + "!\");\n"
		if err := os.WriteFile(entryPath, []byte(starter), 0o644); err != nil {
			return nil, diagnostic.New(diagnostic.Environment, "pkg.io", "无法写入入口文件 %s", entryPath).WithDetail(err.Error())
		}
	}
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "pkg.io", "无法写入 %s", manifestPath).WithDetail(err.Error())
	}
	return m, nil
}

func derivePackageName(base string) string {
	var b strings.Builder
	lower := strings.ToLower(base)
	for i := 0; i < len(lower); i++ {
		c := lower[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		} else if c == '-' || c == '_' || c == ' ' || c == '.' {
			if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
				b.WriteByte('-')
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" || out[0] < 'a' || out[0] > 'z' {
		out = "tynel-app"
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return out
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
