package manifest

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/project"
)

// ResolvedPackage 是一个已完成校验和根目录打开的依赖包。
type ResolvedPackage struct {
	Name          string
	Version       Version
	SourceType    string
	Source        string
	Dir           string
	Root          *project.Root
	Manifest      *Manifest
	ArchiveSHA256 string
	TreeSHA256    string
	Exports       map[string]string
	Dependencies  map[string]string
}

// Resolve 从项目根的 tynel.json 递归解析全部依赖包、校验版本约束/依赖环/导出文件，
// 填充归档缓存并返回规范化锁文件与已解析包表。
func Resolve(projectRoot string) (*Lockfile, map[string]*ResolvedPackage, error) {
	return resolveWithExpected(projectRoot, nil)
}

func resolveWithExpected(projectRoot string, expectedArchiveSHAs map[string]string) (*Lockfile, map[string]*ResolvedPackage, error) {
	rootDir, err := canonicalDir(projectRoot)
	if err != nil {
		return nil, nil, err
	}
	rootManifest, _, rootManifestSHA, err := Load(rootDir)
	if err != nil {
		return nil, nil, err
	}
	cacheRoot := filepath.Join(rootDir, filepath.FromSlash(CacheDir))
	resolved := make(map[string]*ResolvedPackage)

	// activeStack 记录当前 DFS 路径用于检测包级依赖环。
	active := map[string]bool{rootManifest.Name: true}
	stack := []string{rootManifest.Name}

	var walk func(ownerDir string, owner *Manifest) (map[string]string, error)
	walk = func(ownerDir string, owner *Manifest) (map[string]string, error) {
		if len(owner.Dependencies) == 0 {
			return nil, nil
		}
		depNames := make([]string, 0, len(owner.Dependencies))
		for depName := range owner.Dependencies {
			depNames = append(depNames, depName)
		}
		sort.Strings(depNames)

		resolvedDeps := make(map[string]string, len(depNames))
		for _, depName := range depNames {
			spec := owner.Dependencies[depName]
			if active[depName] {
				return nil, diagnostic.New(diagnostic.Source, "pkg.cycle",
					"检测到包依赖环：%s", formatPkgCycle(stack, depName))
			}
			constraint, err := ParseConstraint(spec.Version)
			if err != nil {
				return nil, err
			}

			expectedArchive := spec.SHA256
			if expectedArchive == "" && expectedArchiveSHAs != nil {
				expectedArchive = expectedArchiveSHAs[depName]
			}
			pkg, err := loadDependency(rootDir, ownerDir, cacheRoot, depName, spec, constraint, expectedArchive)
			if err != nil {
				return nil, err
			}
			if existing, ok := resolved[depName]; ok {
				if existing.Version.Compare(pkg.Version) != 0 {
					return nil, diagnostic.New(diagnostic.Source, "pkg.version-conflict",
						"包 %q 存在版本冲突：已解析 %s，但 %s 指向 %s", depName, existing.Version, owner.Name, pkg.Version)
				}
				if existing.TreeSHA256 != pkg.TreeSHA256 {
					return nil, diagnostic.New(diagnostic.Source, "pkg.source-conflict",
						"包 %q（%s）存在不同来源内容冲突（%s != %s）", depName, pkg.Version, shortSHA(existing.TreeSHA256), shortSHA(pkg.TreeSHA256))
				}
				if !constraint.Match(existing.Version) {
					return nil, diagnostic.New(diagnostic.Source, "pkg.version-mismatch",
						"包 %q 版本 %s 不满足 %s 声明的约束 %q", depName, existing.Version, owner.Name, spec.Version)
				}
				resolvedDeps[depName] = existing.Version.String()
				continue
			}

			resolved[depName] = pkg
			resolvedDeps[depName] = pkg.Version.String()

			active[depName] = true
			stack = append(stack, depName)
			childDeps, err := walk(pkg.Dir, pkg.Manifest)
			stack = stack[:len(stack)-1]
			delete(active, depName)
			if err != nil {
				return nil, err
			}
			pkg.Dependencies = childDeps
		}
		return resolvedDeps, nil
	}

	if _, err := walk(rootDir, rootManifest); err != nil {
		return nil, nil, err
	}

	lock := &Lockfile{
		SchemaVersion: LockSchemaVersion,
		Root: LockRoot{
			Name:           rootManifest.Name,
			Version:        rootManifest.Version,
			ManifestSHA256: rootManifestSHA,
		},
		Packages: make([]LockedPackage, 0, len(resolved)),
	}
	for _, pkg := range resolved {
		lock.Packages = append(lock.Packages, LockedPackage{
			Name:          pkg.Name,
			Version:       pkg.Version.String(),
			SourceType:    pkg.SourceType,
			Source:        pkg.Source,
			ArchiveSHA256: pkg.ArchiveSHA256,
			TreeSHA256:    pkg.TreeSHA256,
			Exports:       copyMap(pkg.Exports),
			Dependencies:  copyMap(pkg.Dependencies),
		})
	}
	sort.Slice(lock.Packages, func(i, j int) bool {
		if lock.Packages[i].Name != lock.Packages[j].Name {
			return lock.Packages[i].Name < lock.Packages[j].Name
		}
		return lock.Packages[i].Version < lock.Packages[j].Version
	})
	return lock, resolved, nil
}

// Verify 离线核验项目根的 tynel.json 与 tynel.lock 及全部已锁定依赖包的完整性。
// 任何版本、导出、依赖图、归档摘要或内容树摘要漂移均返回退出码 4 的环境诊断。
func Verify(projectRoot string) (*Lockfile, map[string]*ResolvedPackage, string, error) {
	rootDir, err := canonicalDir(projectRoot)
	if err != nil {
		return nil, nil, "", err
	}
	rootManifest, _, rootManifestSHA, err := Load(rootDir)
	if err != nil {
		return nil, nil, "", err
	}
	lock, _, lockSHA, err := LoadLock(rootDir)
	if err != nil {
		return nil, nil, "", err
	}
	if lock.Root.Name != rootManifest.Name || lock.Root.Version != rootManifest.Version || lock.Root.ManifestSHA256 != rootManifestSHA {
		return nil, nil, "", diagnostic.New(diagnostic.Environment, "lock.mismatch",
			"%s 与当前 %s 不一致（清单已变化）；请重新运行 tynel pkg lock", LockFile, ManifestFile)
	}

	// 传入锁文件中已记录的 archiveSha256，防止篡改归档在校验阶段污染缓存目录。
	lockedByName := make(map[string]LockedPackage, len(lock.Packages))
	expectedArchives := make(map[string]string)
	for _, lp := range lock.Packages {
		lockedByName[lp.Name] = lp
		if lp.SourceType == "archive" && lp.ArchiveSHA256 != "" {
			expectedArchives[lp.Name] = lp.ArchiveSHA256
		}
	}

	actualLock, resolved, err := resolveWithExpected(rootDir, expectedArchives)
	if err != nil {
		return nil, nil, "", err
	}
	if len(actualLock.Packages) != len(lock.Packages) {
		return nil, nil, "", diagnostic.New(diagnostic.Environment, "lock.mismatch",
			"%s 锁定了 %d 个包，但当前解析得到 %d 个包；请重新运行 tynel pkg lock", LockFile, len(lock.Packages), len(actualLock.Packages))
	}
	for _, actual := range actualLock.Packages {
		locked, ok := lockedByName[actual.Name]
		if !ok {
			return nil, nil, "", diagnostic.New(diagnostic.Environment, "lock.mismatch",
				"包 %q 未在 %s 中锁定；请重新运行 tynel pkg lock", actual.Name, LockFile)
		}
		if locked.SourceType == "archive" && locked.ArchiveSHA256 != actual.ArchiveSHA256 {
			return nil, nil, "", diagnostic.New(diagnostic.Environment, "lock.archive-mismatch",
				"包 %q 的归档摘要已变化（锁记录 %s，实际 %s）", actual.Name, shortSHA(locked.ArchiveSHA256), shortSHA(actual.ArchiveSHA256))
		}
		if locked.Version != actual.Version ||
			locked.SourceType != actual.SourceType ||
			locked.Source != actual.Source ||
			locked.TreeSHA256 != actual.TreeSHA256 ||
			!mapsEqual(locked.Exports, actual.Exports) ||
			!mapsEqual(locked.Dependencies, actual.Dependencies) {
			return nil, nil, "", diagnostic.New(diagnostic.Environment, "lock.mismatch",
				"包 %q 与 %s 记录不一致（锁树摘要 %s，当前 %s）；请检查文件变更或重新运行 tynel pkg lock",
				actual.Name, LockFile, shortSHA(locked.TreeSHA256), shortSHA(actual.TreeSHA256))
		}
	}
	return lock, resolved, lockSHA, nil
}

func loadDependency(rootDir, ownerDir, cacheRoot, depName string, spec DependencySpec, constraint Constraint, expectedArchiveSHA string) (*ResolvedPackage, error) {
	var pkgDir, sourceType, sourceRel, archiveSHA, treeSHA string
	if spec.Path != "" {
		sourceType = "path"
		candidate := filepath.Join(ownerDir, filepath.FromSlash(spec.Path))
		var err error
		pkgDir, err = canonicalDir(candidate)
		if err != nil {
			return nil, diagnostic.New(diagnostic.Environment, "pkg.missing",
				"找不到本地依赖 %q 的目录 %s", depName, spec.Path).WithDetail(err.Error())
		}
		sourceRel = portableSourcePath(rootDir, pkgDir, spec.Path)
		treeSHA, err = HashTree(pkgDir)
		if err != nil {
			return nil, err
		}
	} else {
		sourceType = "archive"
		archiveAbs := filepath.Clean(filepath.Join(ownerDir, filepath.FromSlash(spec.Archive)))
		if real, err := filepath.EvalSymlinks(archiveAbs); err == nil {
			archiveAbs = filepath.Clean(real)
		}
		sourceRel = portableSourcePath(rootDir, archiveAbs, spec.Archive)
		var err error
		pkgDir, archiveSHA, treeSHA, err = ExtractArchive(archiveAbs, cacheRoot, expectedArchiveSHA)
		if err != nil {
			return nil, err
		}
		pkgDir, err = canonicalDir(pkgDir)
		if err != nil {
			return nil, err
		}
	}

	m, _, _, err := Load(pkgDir)
	if err != nil {
		return nil, err
	}
	if m.Name != depName {
		return nil, diagnostic.New(diagnostic.Source, "manifest.name-mismatch",
			"依赖声明为 %q，但目标 %s 声明的包名为 %q", depName, ManifestFile, m.Name)
	}
	ver, err := ParseVersion(m.Version)
	if err != nil {
		return nil, err
	}
	if !constraint.Match(ver) {
		return nil, diagnostic.New(diagnostic.Source, "pkg.version-mismatch",
			"依赖 %q 实际版本 %s 不满足版本约束 %q", depName, ver, spec.Version)
	}
	pkgRoot, err := project.Open(pkgDir)
	if err != nil {
		return nil, err
	}
	exports := m.EffectiveExports()
	for sub, rel := range exports {
		if _, err := pkgRoot.ResolveEntry(rel); err != nil {
			return nil, diagnostic.New(diagnostic.Source, "manifest.bad-export",
				"包 %q 的导出 %q 指向的 %q 无效", depName, sub, rel).WithDetail(err.Error())
		}
	}
	return &ResolvedPackage{
		Name:          m.Name,
		Version:       ver,
		SourceType:    sourceType,
		Source:        sourceRel,
		Dir:           pkgDir,
		Root:          pkgRoot,
		Manifest:      m,
		ArchiveSHA256: archiveSHA,
		TreeSHA256:    treeSHA,
		Exports:       exports,
	}, nil
}

func canonicalDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", diagnostic.New(diagnostic.Environment, "project.root-invalid", "无法解析目录 %s", dir).WithDetail(err.Error())
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", diagnostic.New(diagnostic.Environment, "project.root-missing", "目录 %s 不存在或不可访问", dir).WithDetail(err.Error())
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", diagnostic.New(diagnostic.Environment, "project.root-not-dir", "%s 不是目录", dir)
	}
	return filepath.Clean(real), nil
}

func portableSourcePath(rootDir, targetAbs, fallback string) string {
	if rel, err := filepath.Rel(rootDir, targetAbs); err == nil && !filepath.IsAbs(rel) {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(fallback)
}

func formatPkgCycle(stack []string, repeated string) string {
	start := 0
	for i, name := range stack {
		if name == repeated {
			start = i
			break
		}
	}
	parts := append(append([]string{}, stack[start:]...), repeated)
	return strings.Join(parts, " -> ")
}

func copyMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func shortSHA(s string) string {
	if len(s) <= 12 {
		return s
	}
	return s[:12]
}
