package manifest

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

const (
	maxArchiveEntries    = 4096
	maxArchiveTotalBytes = 64 * 1024 * 1024
	maxArchiveFileBytes  = 16 * 1024 * 1024
)

// CacheEntry 描述 .work/pkg 中的一条归档缓存目录记录。
type CacheEntry struct {
	ArchiveSHA256 string `json:"archiveSha256"`
	Dir           string `json:"dir"`
	PackageName   string `json:"packageName,omitempty"`
	Version       string `json:"version,omitempty"`
	TreeSHA256    string `json:"treeSha256,omitempty"`
	Valid         bool   `json:"valid"`
	Referenced    bool   `json:"referenced"`
}

// HashFile 计算单个磁盘文件的 SHA-256。
func HashFile(filePath string) (string, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", err
	}
	return sha256Hex(data), nil
}

// ExtractArchive 校验归档 SHA-256 并安全解包至内容寻址缓存目录 <cacheRoot>/<archiveSha256>。
// 若缓存目录已存在且结构完整，直接复用并复核树摘要；解包拒绝路径逃逸、符号链接、硬链接、
// 非常规文件、重复条目与大小超限。
func ExtractArchive(archivePath, cacheRoot, expectedArchiveSHA string) (extractedDir, archiveSHA, treeSHA string, err error) {
	archiveSHA, err = HashFile(archivePath)
	if err != nil {
		return "", "", "", diagnostic.New(diagnostic.Environment, "pkg.archive-missing",
			"无法读取归档文件 %s", archivePath).WithDetail(err.Error())
	}
	if expectedArchiveSHA != "" && archiveSHA != expectedArchiveSHA {
		return "", "", "", diagnostic.New(diagnostic.Environment, "lock.archive-mismatch",
			"归档 %s 的 SHA-256 为 %s，与期望 %s 不符", archivePath, archiveSHA, expectedArchiveSHA)
	}

	targetDir := filepath.Join(cacheRoot, archiveSHA)
	if info, statErr := os.Stat(filepath.Join(targetDir, ManifestFile)); statErr == nil && !info.IsDir() {
		treeSHA, err = HashTree(targetDir)
		if err != nil {
			return "", "", "", err
		}
		return targetDir, archiveSHA, treeSHA, nil
	}

	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		return "", "", "", diagnostic.New(diagnostic.Environment, "pkg.io", "无法创建包缓存目录 %s", cacheRoot).WithDetail(err.Error())
	}
	stageDir, err := os.MkdirTemp(cacheRoot, ".extract-*")
	if err != nil {
		return "", "", "", diagnostic.New(diagnostic.Environment, "pkg.io", "无法创建解包临时目录").WithDetail(err.Error())
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stageDir)
		}
	}()

	entries, err := readTarGzEntries(archivePath)
	if err != nil {
		return "", "", "", err
	}
	entries = stripSingleTopDirIfManifestNested(entries)

	hasManifest := false
	for _, entry := range entries {
		if entry.path == ManifestFile {
			hasManifest = true
		}
		dst := filepath.Join(stageDir, filepath.FromSlash(entry.path))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", "", "", diagnostic.New(diagnostic.Environment, "pkg.io", "无法创建解包目录 %s", entry.path).WithDetail(err.Error())
		}
		if err := os.WriteFile(dst, entry.data, 0o644); err != nil {
			return "", "", "", diagnostic.New(diagnostic.Environment, "pkg.io", "无法写入解包文件 %s", entry.path).WithDetail(err.Error())
		}
	}
	if !hasManifest {
		return "", "", "", diagnostic.New(diagnostic.Source, "pkg.archive-invalid",
			"归档 %s 中缺少 %s", archivePath, ManifestFile)
	}

	treeSHA, err = HashTree(stageDir)
	if err != nil {
		return "", "", "", err
	}
	if err := os.Rename(stageDir, targetDir); err != nil {
		// 若并发进程已完成同哈希解包，复核目标缓存即可。
		if info, statErr := os.Stat(filepath.Join(targetDir, ManifestFile)); statErr == nil && !info.IsDir() {
			treeSHA, err = HashTree(targetDir)
			if err != nil {
				return "", "", "", err
			}
			return targetDir, archiveSHA, treeSHA, nil
		}
		return "", "", "", diagnostic.New(diagnostic.Environment, "pkg.io", "无法发布缓存目录 %s", targetDir).WithDetail(err.Error())
	}
	cleanup = false
	return targetDir, archiveSHA, treeSHA, nil
}

type archiveEntry struct {
	path string
	data []byte
}

func readTarGzEntries(archivePath string) ([]archiveEntry, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "pkg.archive-missing", "无法打开归档 %s", archivePath).WithDetail(err.Error())
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Source, "pkg.archive-invalid", "归档 %s 不是合法的 gzip 文件", archivePath).WithDetail(err.Error())
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var out []archiveEntry
	seen := make(map[string]bool)
	var totalBytes int64
	count := 0

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, diagnostic.New(diagnostic.Source, "pkg.archive-invalid", "读取归档 %s 失败", archivePath).WithDetail(err.Error())
		}
		count++
		if count > maxArchiveEntries {
			return nil, diagnostic.New(diagnostic.Source, "pkg.archive-invalid", "归档 %s 条目数超过上限 %d", archivePath, maxArchiveEntries)
		}
		if hdr.Typeflag == tar.TypeXHeader || hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		clean, err := cleanArchiveMemberPath(hdr.Name)
		if err != nil {
			return nil, err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			continue
		case tar.TypeReg, tar.TypeRegA:
			if clean == "" {
				return nil, diagnostic.New(diagnostic.Source, "pkg.archive-invalid", "归档包含空文件路径")
			}
			if seen[clean] {
				return nil, diagnostic.New(diagnostic.Source, "pkg.archive-invalid", "归档包含重复条目 %q", clean)
			}
			seen[clean] = true
			if hdr.Size < 0 || hdr.Size > maxArchiveFileBytes {
				return nil, diagnostic.New(diagnostic.Source, "pkg.archive-invalid", "归档文件 %q 大小超限", clean)
			}
			limited := io.LimitReader(tr, maxArchiveFileBytes+1)
			data, err := io.ReadAll(limited)
			if err != nil {
				return nil, diagnostic.New(diagnostic.Source, "pkg.archive-invalid", "读取归档文件 %q 失败", clean).WithDetail(err.Error())
			}
			if int64(len(data)) > maxArchiveFileBytes {
				return nil, diagnostic.New(diagnostic.Source, "pkg.archive-invalid", "归档文件 %q 实际大小超限", clean)
			}
			totalBytes += int64(len(data))
			if totalBytes > maxArchiveTotalBytes {
				return nil, diagnostic.New(diagnostic.Source, "pkg.archive-invalid", "归档 %s 解压后总大小超过上限", archivePath)
			}
			out = append(out, archiveEntry{path: clean, data: data})
		case tar.TypeSymlink, tar.TypeLink:
			return nil, diagnostic.New(diagnostic.Source, "pkg.archive-unsafe", "归档包含禁止的符号链接或硬链接条目 %q", hdr.Name)
		default:
			return nil, diagnostic.New(diagnostic.Source, "pkg.archive-unsafe", "归档包含不支持的条目类型 %q（%d）", hdr.Name, hdr.Typeflag)
		}
	}
	return out, nil
}

func cleanArchiveMemberPath(raw string) (string, error) {
	if strings.Contains(raw, "\\") || strings.ContainsRune(raw, 0) {
		return "", diagnostic.New(diagnostic.Source, "pkg.archive-unsafe", "归档路径 %q 含有非法字符", raw)
	}
	if strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) {
		return "", diagnostic.New(diagnostic.Source, "pkg.archive-unsafe", "归档路径 %q 不能为绝对路径", raw)
	}
	trimmed := strings.TrimPrefix(raw, "./")
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" || trimmed == "." {
		return "", nil
	}
	for _, seg := range strings.Split(trimmed, "/") {
		if seg == ".." {
			return "", diagnostic.New(diagnostic.Source, "pkg.archive-unsafe", "归档路径 %q 含有越界段 ..", raw)
		}
		if seg == "node_modules" {
			return "", diagnostic.New(diagnostic.Capability, "pkg.npm-unsupported", "归档路径 %q 不允许包含 node_modules", raw)
		}
	}
	clean := path.Clean(trimmed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", diagnostic.New(diagnostic.Source, "pkg.archive-unsafe", "归档路径 %q 非法", raw)
	}
	return clean, nil
}

// stripSingleTopDirIfManifestNested 当归档根层没有 tynel.json、且所有文件共享同一个
// 顶层目录（如 pkg-1.0.0/tynel.json）时，剥离该单一顶层目录前缀。
func stripSingleTopDirIfManifestNested(entries []archiveEntry) []archiveEntry {
	if len(entries) == 0 {
		return entries
	}
	for _, e := range entries {
		if e.path == ManifestFile {
			return entries
		}
	}
	var prefix string
	for _, e := range entries {
		slash := strings.IndexByte(e.path, '/')
		if slash <= 0 {
			return entries
		}
		top := e.path[:slash]
		if prefix == "" {
			prefix = top
		} else if prefix != top {
			return entries
		}
	}
	stripped := make([]archiveEntry, 0, len(entries))
	hasManifest := false
	for _, e := range entries {
		rest := e.path[len(prefix)+1:]
		if rest == ManifestFile {
			hasManifest = true
		}
		stripped = append(stripped, archiveEntry{path: rest, data: e.data})
	}
	if !hasManifest {
		return entries
	}
	return stripped
}

// ListCache 列出项目 .work/pkg 下的归档缓存条目，并与可选锁文件比对引用状态。
func ListCache(projectRoot string, lock *Lockfile) ([]CacheEntry, error) {
	cacheRoot := filepath.Join(projectRoot, filepath.FromSlash(CacheDir))
	dirEntries, err := os.ReadDir(cacheRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return []CacheEntry{}, nil
		}
		return nil, diagnostic.New(diagnostic.Environment, "pkg.io", "无法读取包缓存目录 %s", cacheRoot).WithDetail(err.Error())
	}
	referenced := make(map[string]string)
	if lock != nil {
		for _, pkg := range lock.Packages {
			if pkg.SourceType == "archive" && pkg.ArchiveSHA256 != "" {
				referenced[pkg.ArchiveSHA256] = pkg.TreeSHA256
			}
		}
	}
	var out []CacheEntry
	for _, entry := range dirEntries {
		if !entry.IsDir() || !isHex64(entry.Name()) {
			continue
		}
		dir := filepath.Join(cacheRoot, entry.Name())
		item := CacheEntry{
			ArchiveSHA256: entry.Name(),
			Dir:           dir,
		}
		expectedTree, isRef := referenced[entry.Name()]
		item.Referenced = isRef
		m, _, _, mErr := Load(dir)
		treeSHA, tErr := HashTree(dir)
		if mErr == nil && tErr == nil {
			item.PackageName = m.Name
			item.Version = m.Version
			item.TreeSHA256 = treeSHA
			item.Valid = !isRef || expectedTree == treeSHA
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ArchiveSHA256 < out[j].ArchiveSHA256 })
	return out, nil
}

// PruneCache 删除 .work/pkg 中未被当前锁文件引用的归档缓存目录，返回已删除的 SHA-256 列表。
func PruneCache(projectRoot string, lock *Lockfile) ([]string, error) {
	entries, err := ListCache(projectRoot, lock)
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, entry := range entries {
		if entry.Referenced {
			continue
		}
		if err := os.RemoveAll(entry.Dir); err != nil {
			return nil, diagnostic.New(diagnostic.Environment, "pkg.io", "无法删除缓存目录 %s", entry.Dir).WithDetail(err.Error())
		}
		removed = append(removed, entry.ArchiveSHA256)
	}
	return removed, nil
}
