package lsp

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/manifest"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/host"
)

const maxWorkspaceFiles = 512

type openDoc struct {
	URI     string
	File    string
	Version int
	Text    string
}

type lspWorkspace struct {
	defaultRoot string
	initRoot    string
	docsByFile  map[string]*openDoc
}

func newWorkspace(defaultRoot string) *lspWorkspace {
	return &lspWorkspace{
		defaultRoot: canonDirOrEmpty(defaultRoot),
		docsByFile:  make(map[string]*openDoc),
	}
}

func (w *lspWorkspace) setInitRoot(root string) {
	if c := canonDirOrEmpty(root); c != "" {
		w.initRoot = c
	}
}

func (w *lspWorkspace) open(uri, file string, version int, text string) *openDoc {
	doc := &openDoc{URI: uri, File: file, Version: version, Text: text}
	w.docsByFile[file] = doc
	return doc
}

func (w *lspWorkspace) get(file string) (*openDoc, bool) {
	d, ok := w.docsByFile[file]
	return d, ok
}

func (w *lspWorkspace) remove(file string) {
	delete(w.docsByFile, file)
}

func (w *lspWorkspace) uriForFile(file string) string {
	norm := filepath.ToSlash(filepath.Clean(file))
	if doc, ok := w.docsByFile[norm]; ok && doc.URI != "" {
		return doc.URI
	}
	return FilePathToURI(norm)
}

func (w *lspWorkspace) projectRootFor(hintFile string) string {
	candidates := make([]string, 0, 3)
	if w.initRoot != "" {
		if found, ok := manifest.FindProjectRoot(w.initRoot); ok {
			candidates = append(candidates, found)
		} else {
			candidates = append(candidates, w.initRoot)
		}
	}
	if w.defaultRoot != "" {
		if found, ok := manifest.FindProjectRoot(w.defaultRoot); ok {
			candidates = append(candidates, found)
		} else {
			candidates = append(candidates, w.defaultRoot)
		}
	}
	if hintFile != "" {
		if found, ok := manifest.FindProjectRoot(filepath.Dir(hintFile)); ok {
			candidates = append(candidates, found)
		}
	}
	for _, c := range candidates {
		if canon := canonDirOrEmpty(c); canon != "" {
			return canon
		}
	}
	if hintFile != "" {
		return canonDirOrEmpty(filepath.Dir(hintFile))
	}
	return ""
}

// buildSyncParams 收集工作区磁盘文件、已锁定本地/归档依赖包源文件与当前未保存内存缓冲区。
// 内存缓冲区始终覆盖同路径磁盘文件，保证键入期间前端会话看到最新源码。
func (w *lspWorkspace) buildSyncParams(hintFile string) host.SyncParams {
	files := make(map[string]string)
	pathMap := make(map[string]string)

	root := w.projectRootFor(hintFile)
	if root != "" {
		collectDirTS(root, files, maxWorkspaceFiles)
		if ws, err := manifest.OpenWorkspace(root); err == nil {
			for spec, target := range ws.PathMap() {
				normTarget := filepath.ToSlash(filepath.Clean(target))
				pathMap[spec] = normTarget
				pkgRoot := findPackageDir(normTarget)
				if pkgRoot != "" && len(files) < maxWorkspaceFiles {
					collectDirTS(pkgRoot, files, maxWorkspaceFiles)
				} else if len(files) < maxWorkspaceFiles {
					if raw, rErr := os.ReadFile(normTarget); rErr == nil {
						files[normTarget] = string(raw)
					}
				}
			}
		}
	}

	for file, doc := range w.docsByFile {
		files[file] = doc.Text
	}

	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := host.SyncParams{
		Files: make([]host.SyncFile, 0, len(keys)),
	}
	for _, k := range keys {
		out.Files = append(out.Files, host.SyncFile{File: k, Content: files[k]})
	}
	if len(pathMap) > 0 {
		out.Paths = pathMap
	}
	return out
}

func findPackageDir(file string) string {
	found, ok := manifest.FindProjectRoot(filepath.Dir(file))
	if ok {
		return canonDirOrEmpty(found)
	}
	return canonDirOrEmpty(filepath.Dir(file))
}

func collectDirTS(dir string, out map[string]string, limit int) {
	if len(out) >= limit {
		return
	}
	maxBytes := source.DefaultLimits().MaxBytes
	_ = filepath.WalkDir(dir, func(current string, d fs.DirEntry, wErr error) error {
		if wErr != nil || len(out) >= limit {
			return filepath.SkipDir
		}
		if current != dir && d.IsDir() {
			name := d.Name()
			if strings.HasPrefix(name, ".") || name == "out" || name == "bin" || name == "dist" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".d.ts") {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > int64(maxBytes) {
			return nil
		}
		norm := filepath.ToSlash(filepath.Clean(current))
		if real, err := filepath.EvalSymlinks(current); err == nil {
			norm = filepath.ToSlash(filepath.Clean(real))
		}
		if _, exists := out[norm]; !exists {
			if raw, rErr := os.ReadFile(norm); rErr == nil {
				out[norm] = string(raw)
			}
		}
		return nil
	})
}

func canonDirOrEmpty(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(abs))
}
