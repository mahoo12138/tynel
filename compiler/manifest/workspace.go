package manifest

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/project"
)

// Workspace 把带 tynel.json（及可选 tynel.lock）的项目包装成 project.Resolver。
//
// 根项目和每个已解析依赖包各自拥有独立的 *project.Root，确保大小写校验、符号链接
// 边界和普通文件检查在跨包导入时同样有效。依赖包文件使用规范逻辑路径
// `pkg/<name>@<version>/<rel>.ts`，避免把本机绝对目录写进构建身份。
type Workspace struct {
	rootDir    string
	root       *project.Root
	manifest   *Manifest
	lock       *Lockfile
	lockSHA256 string
	packages   map[string]*ResolvedPackage
	owners     map[string]*pkgOwner // 规范绝对路径 → 所属包上下文
}

type pkgOwner struct {
	isRoot  bool
	name    string
	version string
	root    *project.Root
	deps    map[string]DependencySpec
	prefix  string // 依赖包逻辑路径前缀 "pkg/<name>@<version>/"
}

// 编译期确认 Workspace 实现了 project.Resolver。
var _ project.Resolver = (*Workspace)(nil)

// OpenWorkspace 打开带 tynel.json 的项目工作区。
// 若清单声明了依赖，或目录中已存在 tynel.lock，均强制执行完整供应链校验；
// 无依赖且无锁文件时直接以根清单就绪（支持 tynel init 后零配置运行）。
func OpenWorkspace(dir string) (*Workspace, error) {
	rootDir, err := canonicalDir(dir)
	if err != nil {
		return nil, err
	}
	m, _, _, err := Load(rootDir)
	if err != nil {
		return nil, err
	}
	root, err := project.Open(rootDir)
	if err != nil {
		return nil, err
	}
	ws := &Workspace{
		rootDir:  rootDir,
		root:     root,
		manifest: m,
		packages: map[string]*ResolvedPackage{},
		owners:   map[string]*pkgOwner{},
	}

	_, lockStatErr := os.Stat(filepath.Join(rootDir, LockFile))
	hasLock := lockStatErr == nil
	if len(m.Dependencies) > 0 || hasLock {
		lock, resolved, lockSHA, err := Verify(rootDir)
		if err != nil {
			return nil, err
		}
		ws.lock = lock
		ws.lockSHA256 = lockSHA
		ws.packages = resolved
	}
	return ws, nil
}

// RootDir 返回规范化项目根绝对路径。
func (w *Workspace) RootDir() string { return w.rootDir }

// Manifest 返回根项目清单。
func (w *Workspace) Manifest() *Manifest { return w.manifest }

// Lock 返回已校验的锁文件；无依赖且未锁定时为 nil。
func (w *Workspace) Lock() *Lockfile { return w.lock }

// LockSHA256 返回已校验 tynel.lock 的 SHA-256；无锁文件时为空串。
func (w *Workspace) LockSHA256() string { return w.lockSHA256 }

// Entry 返回 tynel.json 中声明的默认入口相对路径（可为空）。
func (w *Workspace) Entry() string { return w.manifest.Entry }

// ResolveEntry 在根项目中解析入口 .ts 文件。
func (w *Workspace) ResolveEntry(name string) (project.File, error) {
	file, err := w.root.ResolveEntry(name)
	if err != nil {
		return project.File{}, err
	}
	w.owners[file.Abs] = w.rootOwner()
	return file, nil
}

// ResolveImport 从来源文件所在包解析一条导入请求：
//   - ./ 与 ../ 在来源文件所属包内解析；
//   - node:* 或含 node_modules 的路径以能力限制拒绝；
//   - 显式包导入仅允许来源包直接声明的依赖，且子路径必须在目标包 exports 内。
func (w *Workspace) ResolveImport(from project.File, request string) (project.File, error) {
	if from.Path == "" {
		return project.File{}, diagnostic.New(diagnostic.Source, "project.no-importer", "导入缺少来源文件")
	}
	req := strings.TrimSpace(request)
	if req == "" {
		return project.File{}, diagnostic.New(diagnostic.Source, "project.bad-request", "导入路径为空")
	}
	if strings.HasPrefix(req, "node:") || hasNodeModulesSegment(req) {
		return project.File{}, diagnostic.New(diagnostic.Capability, "pkg.npm-unsupported",
			"导入 %q 属于 Node.js / npm 生态路径；Tynel 不兼容 npm 或 Node 内置模块", request)
	}
	owner, ok := w.owners[from.Abs]
	if !ok {
		owner = w.rootOwner()
	}

	if filepath.IsAbs(req) || strings.HasPrefix(req, "/") {
		return project.File{}, diagnostic.New(diagnostic.Source, "project.absolute-path",
			"导入 %q 是绝对路径；只接受 ./、../、@tynel/* 或已声明的包导入", request)
	}
	if strings.HasPrefix(req, "./") || strings.HasPrefix(req, "../") {
		localFrom := from
		if !owner.isRoot && strings.HasPrefix(localFrom.Path, owner.prefix) {
			localFrom.Path = strings.TrimPrefix(localFrom.Path, owner.prefix)
		}
		target, err := owner.root.ResolveImport(localFrom, req)
		if err != nil {
			return project.File{}, err
		}
		if !owner.isRoot {
			target.Path = owner.prefix + target.Path
		}
		w.owners[target.Abs] = owner
		return target, nil
	}

	pkgName, subpath, err := SplitPackageSpecifier(req)
	if err != nil {
		return project.File{}, err
	}
	if _, declared := owner.deps[pkgName]; !declared {
		return project.File{}, diagnostic.New(diagnostic.Source, "project.bare-module",
			"导入 %q 未在当前包 %q 的 %s dependencies 中声明", request, owner.name, ManifestFile)
	}
	pkg, ok := w.packages[pkgName]
	if !ok {
		return project.File{}, diagnostic.New(diagnostic.Environment, "lock.mismatch",
			"已声明的依赖 %q 未出现在 %s 中；请运行 tynel pkg lock", pkgName, LockFile)
	}
	relTarget, ok := pkg.Exports[subpath]
	if !ok {
		return project.File{}, diagnostic.New(diagnostic.Source, "pkg.unknown-export",
			"包 %q 没有导出子路径 %q（请求 %q）", pkgName, subpath, request)
	}
	target, err := pkg.Root.ResolveEntry(relTarget)
	if err != nil {
		return project.File{}, err
	}
	targetOwner := w.packageOwner(pkg)
	target.Path = targetOwner.prefix + target.Path
	w.owners[target.Abs] = targetOwner
	return target, nil
}

// PathMap 返回工作区内所有已锁定包导出说明符到绝对 .ts 文件路径的确定性映射，
// 供 TypeScript 前端适配器配置 compilerOptions.paths。
func (w *Workspace) PathMap() map[string]string {
	if len(w.packages) == 0 {
		return nil
	}
	out := make(map[string]string)
	names := make([]string, 0, len(w.packages))
	for name := range w.packages {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		pkg := w.packages[name]
		subs := make([]string, 0, len(pkg.Exports))
		for sub := range pkg.Exports {
			subs = append(subs, sub)
		}
		sort.Strings(subs)
		for _, sub := range subs {
			spec := name
			if sub != "." {
				spec = name + "/" + strings.TrimPrefix(sub, "./")
			}
			f, err := pkg.Root.ResolveEntry(pkg.Exports[sub])
			if err != nil {
				continue
			}
			out[spec] = f.Abs
		}
	}
	return out
}

func (w *Workspace) rootOwner() *pkgOwner {
	return &pkgOwner{
		isRoot:  true,
		name:    w.manifest.Name,
		version: w.manifest.Version,
		root:    w.root,
		deps:    w.manifest.Dependencies,
	}
}

func (w *Workspace) packageOwner(pkg *ResolvedPackage) *pkgOwner {
	return &pkgOwner{
		isRoot:  false,
		name:    pkg.Name,
		version: pkg.Version.String(),
		root:    pkg.Root,
		deps:    pkg.Manifest.Dependencies,
		prefix:  "pkg/" + pkg.Name + "@" + pkg.Version.String() + "/",
	}
}

// SplitPackageSpecifier 将非相对包导入说明符拆分为包名和规范导出子路径（"." 或 "./..."）。
func SplitPackageSpecifier(spec string) (pkgName, subpath string, err error) {
	if strings.Contains(spec, "\\") {
		return "", "", diagnostic.New(diagnostic.Source, "project.bad-request", "包导入 %q 不允许包含反斜杠", spec)
	}
	if strings.HasPrefix(spec, "@") {
		parts := strings.Split(spec, "/")
		if len(parts) < 2 {
			return "", "", diagnostic.New(diagnostic.Source, "project.bare-module", "包导入 %q 不是合法的作用域包名", spec)
		}
		pkgName = parts[0] + "/" + parts[1]
		if err := ValidatePackageName(pkgName); err != nil {
			return "", "", diagnostic.New(diagnostic.Source, "project.bare-module", "包导入 %q 不是合法包名", spec)
		}
		if len(parts) == 2 {
			return pkgName, ".", nil
		}
		subpath = "./" + strings.Join(parts[2:], "/")
		if err := ValidateExportSubpath(subpath); err != nil {
			return "", "", err
		}
		return pkgName, subpath, nil
	}
	parts := strings.Split(spec, "/")
	pkgName = parts[0]
	if err := ValidatePackageName(pkgName); err != nil {
		return "", "", diagnostic.New(diagnostic.Source, "project.bare-module", "包导入 %q 不是合法包名", spec)
	}
	if len(parts) == 1 {
		return pkgName, ".", nil
	}
	subpath = "./" + strings.Join(parts[1:], "/")
	if err := ValidateExportSubpath(subpath); err != nil {
		return "", "", err
	}
	return pkgName, subpath, nil
}
