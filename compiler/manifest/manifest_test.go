package manifest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

func diagCode(err error) string {
	var d *diagnostic.Diagnostic
	if errors.As(err, &d) {
		return d.Code
	}
	return ""
}

func writeTestFile(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func buildTarGz(t *testing.T, dest string, files map[string]string, extraHeaders ...*tar.Header) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		hdr := &tar.Header{
			Name:     name,
			Mode:     0o644,
			Size:     int64(len(content)),
			Typeflag: tar.TypeReg,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	for _, hdr := range extraHeaders {
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSemverAndConstraints(t *testing.T) {
	v, err := ParseVersion("1.2.3")
	if err != nil || v.Major != 1 || v.Minor != 2 || v.Patch != 3 || v.String() != "1.2.3" {
		t.Fatalf("解析 1.2.3 失败：%v, %v", v, err)
	}
	for _, bad := range []string{"", "1.2", "01.2.3", "1.2.3-alpha", "1.2.a", " 1.2.3"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("非法版本 %q 应被拒绝", bad)
		}
	}

	cases := []struct {
		constraint string
		version    string
		want       bool
	}{
		{"*", "0.0.1", true},
		{"1.2.3", "1.2.3", true},
		{"1.2.3", "1.2.4", false},
		{"^1.2.3", "1.9.0", true},
		{"^1.2.3", "2.0.0", false},
		{"^0.2.3", "0.2.9", true},
		{"^0.2.3", "0.3.0", false},
		{"^0.0.3", "0.0.3", true},
		{"^0.0.3", "0.0.4", false},
		{"~1.2.3", "1.2.9", true},
		{"~1.2.3", "1.3.0", false},
		{">=1.0.0 <2.0.0", "1.5.0", true},
		{">=1.0.0 <2.0.0", "2.0.0", false},
		{">1.0.0 <=1.2.0", "1.0.0", false},
		{">1.0.0 <=1.2.0", "1.2.0", true},
	}
	for _, tc := range cases {
		c, err := ParseConstraint(tc.constraint)
		if err != nil {
			t.Fatalf("解析约束 %q 失败：%v", tc.constraint, err)
		}
		ver, err := ParseVersion(tc.version)
		if err != nil {
			t.Fatalf("解析版本 %q 失败：%v", tc.version, err)
		}
		if got := c.Match(ver); got != tc.want {
			t.Errorf("Match(%q, %q) = %v, want %v", tc.constraint, tc.version, got, tc.want)
		}
	}
}

func TestManifestValidationAndRejectsNPM(t *testing.T) {
	if err := ValidatePackageName("@tynel/custom"); diagCode(err) != "manifest.reserved-scope" {
		t.Fatalf("@tynel 保留域应被拒绝，实际：%v", err)
	}
	if err := ValidatePackageName("BadName"); diagCode(err) != "manifest.bad-name" {
		t.Fatalf("大写包名应被拒绝，实际：%v", err)
	}

	// 仅存在 package.json 的目录被明确拒绝。
	npmDir := t.TempDir()
	writeTestFile(t, filepath.Join(npmDir, "package.json"), `{"name":"x"}`)
	if _, _, _, err := Load(npmDir); diagCode(err) != "pkg.npm-unsupported" || diagnostic.ExitCode(err) != diagnostic.ExitCapability {
		t.Fatalf("仅含 package.json 应按 pkg.npm-unsupported 退出 3，实际：%v", err)
	}

	// 依赖指向 node_modules 必须拒绝。
	raw := `{"schemaVersion":1,"name":"app","version":"0.1.0","dependencies":{"foo":{"version":"^1.0.0","path":"./node_modules/foo"}}}`
	if _, err := Decode([]byte(raw)); diagCode(err) != "pkg.npm-unsupported" {
		t.Fatalf("node_modules 依赖应被拒绝，实际：%v", err)
	}

	// 未知字段与旧 schema 必须拒绝。
	if _, err := Decode([]byte(`{"schemaVersion":2,"name":"app","version":"0.1.0"}`)); diagCode(err) != "manifest.unsupported-schema" {
		t.Fatalf("未知 schemaVersion 应被拒绝，实际：%v", err)
	}
	if _, err := Decode([]byte(`{"schemaVersion":1,"name":"app","version":"0.1.0","extra":1}`)); diagCode(err) != "manifest.invalid" {
		t.Fatalf("未知字段应被拒绝，实际：%v", err)
	}
}

func TestInitCreatesRunnableProjectAndRefusesOverwrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My Sample_App")
	m, err := Init(dir, "")
	if err != nil {
		t.Fatalf("Init 失败：%v", err)
	}
	if m.Name != "my-sample-app" || m.Entry != "src/main.ts" {
		t.Fatalf("Init 清单异常：%+v", m)
	}
	if _, err := os.Stat(filepath.Join(dir, "src", "main.ts")); err != nil {
		t.Fatalf("缺少默认入口文件：%v", err)
	}
	if _, err := Init(dir, "other"); diagCode(err) != "manifest.already-exists" || diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("重复 Init 应拒绝覆写并退出 4，实际：%v", err)
	}
}

func TestResolveVerifyAndWorkspaceCrossPackage(t *testing.T) {
	base := t.TempDir()
	appDir := filepath.Join(base, "app")
	mathDir := filepath.Join(base, "acme-math")
	archivePath := filepath.Join(mathDir, "vendor", "util-0.2.0.tar.gz")

	// 构建归档依赖 util（使用单顶层目录打包）。
	buildTarGz(t, archivePath, map[string]string{
		"util-0.2.0/tynel.json": `{
  "schemaVersion": 1,
  "name": "util",
  "version": "0.2.0",
  "exports": {
    ".": "src/util.ts"
  }
}
`,
		"util-0.2.0/src/util.ts": "export function double(n: number): number { return n * 2; }\n",
	})
	archiveSHA, err := HashFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}

	// 构建本地路径依赖 @acme/math，依赖 util 归档。
	writeTestFile(t, filepath.Join(mathDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "@acme/math",
  "version": "1.2.0",
  "exports": {
    ".": "src/index.ts",
    "./extra": "src/extra.ts"
  },
  "dependencies": {
    "util": {
      "version": "^0.2.0",
      "archive": "vendor/util-0.2.0.tar.gz",
      "sha256": "`+archiveSHA+`"
    }
  }
}
`)
	writeTestFile(t, filepath.Join(mathDir, "src", "index.ts"), "import { double } from \"util\";\nexport function calc(x: number): number { return double(x) + 1; }\n")
	writeTestFile(t, filepath.Join(mathDir, "src", "extra.ts"), "export function triple(x: number): number { return x * 3; }\n")
	writeTestFile(t, filepath.Join(mathDir, "src", "secret.ts"), "export const s = 42;\n")

	// 构建根项目 app，只直接依赖 @acme/math。
	writeTestFile(t, filepath.Join(appDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "demo-app",
  "version": "0.1.0",
  "entry": "src/main.ts",
  "dependencies": {
    "@acme/math": {
      "version": "^1.0.0",
      "path": "../acme-math"
    }
  }
}
`)
	writeTestFile(t, filepath.Join(appDir, "src", "main.ts"), "import { calc } from \"@acme/math\";\nconsole.log(calc(5));\n")

	// 未锁定时打开工作区必须按 lock.missing 退出 4。
	if _, err := OpenWorkspace(appDir); diagCode(err) != "lock.missing" || diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("缺少 tynel.lock 应报 lock.missing 退出 4，实际：%v", err)
	}

	// 锁定并写出 tynel.lock，验证两次编码逐字节一致。
	lock1, _, err := Resolve(appDir)
	if err != nil {
		t.Fatalf("Resolve 失败：%v", err)
	}
	b1, err := EncodeLock(lock1)
	if err != nil {
		t.Fatal(err)
	}
	lockSHA, err := WriteLockAtomic(appDir, lock1)
	if err != nil {
		t.Fatalf("WriteLockAtomic 失败：%v", err)
	}
	lock2, _, err := Resolve(appDir)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := EncodeLock(lock2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("锁文件编码不稳定：\n%s\n!=\n%s", b1, b2)
	}

	// 打开工作区并验证解析、封装与路径映射。
	ws, err := OpenWorkspace(appDir)
	if err != nil {
		t.Fatalf("OpenWorkspace 失败：%v", err)
	}
	if ws.LockSHA256() != lockSHA {
		t.Fatalf("LockSHA256 不一致：%s != %s", ws.LockSHA256(), lockSHA)
	}
	entry, err := ws.ResolveEntry("src/main.ts")
	if err != nil {
		t.Fatalf("ResolveEntry 失败：%v", err)
	}
	mathEntry, err := ws.ResolveImport(entry, "@acme/math")
	if err != nil {
		t.Fatalf("解析 @acme/math 失败：%v", err)
	}
	if mathEntry.Path != "pkg/@acme/math@1.2.0/src/index.ts" {
		t.Fatalf("依赖逻辑路径异常：%q", mathEntry.Path)
	}
	extraFile, err := ws.ResolveImport(entry, "@acme/math/extra")
	if err != nil || extraFile.Path != "pkg/@acme/math@1.2.0/src/extra.ts" {
		t.Fatalf("解析子路径导出失败：%v, %+v", err, extraFile)
	}
	// @acme/math 可以导入其直接依赖 util。
	utilFile, err := ws.ResolveImport(mathEntry, "util")
	if err != nil || utilFile.Path != "pkg/util@0.2.0/src/util.ts" {
		t.Fatalf("传递依赖解析失败：%v, %+v", err, utilFile)
	}

	// 负向：根项目不能直接导入间接依赖 util（禁止幽灵依赖）。
	if _, err := ws.ResolveImport(entry, "util"); diagCode(err) != "project.bare-module" {
		t.Fatalf("幽灵依赖应按 project.bare-module 拒绝，实际：%v", err)
	}
	// 负向：未导出的内部文件不能导入。
	if _, err := ws.ResolveImport(entry, "@acme/math/secret"); diagCode(err) != "pkg.unknown-export" {
		t.Fatalf("未导出子路径应按 pkg.unknown-export 拒绝，实际：%v", err)
	}
	// 负向：node: 与 node_modules 导入按能力限制退出 3 拒绝。
	if _, err := ws.ResolveImport(entry, "node:fs"); diagCode(err) != "pkg.npm-unsupported" || diagnostic.ExitCode(err) != diagnostic.ExitCapability {
		t.Fatalf("node: 导入应拒绝退出 3，实际：%v", err)
	}
	// 负向：依赖包内用 ../ 逃出包目录被拒绝。
	if _, err := ws.ResolveImport(mathEntry, "../../app/src/main.ts"); diagCode(err) != "project.outside-root" {
		t.Fatalf("跨包相对逃逸应按 project.outside-root 拒绝，实际：%v", err)
	}

	// 缓存列表与清理测试：放一个未引用缓存目录，PruneCache 应精准删除它并保留 util。
	orphanDir := filepath.Join(appDir, ".work", "pkg", strings.Repeat("b", 64))
	writeTestFile(t, filepath.Join(orphanDir, "tynel.json"), `{"schemaVersion":1,"name":"old","version":"0.0.1"}`)
	entries, err := ListCache(appDir, ws.Lock())
	if err != nil || len(entries) != 2 {
		t.Fatalf("ListCache 应发现 2 条缓存，实际：%v, %+v", err, entries)
	}
	removed, err := PruneCache(appDir, ws.Lock())
	if err != nil || len(removed) != 1 || removed[0] != strings.Repeat("b", 64) {
		t.Fatalf("PruneCache 行为异常：removed=%v err=%v", removed, err)
	}

	// 篡改本地依赖文件后，Verify 必须以 lock.mismatch 退出 4 拒绝。
	writeTestFile(t, filepath.Join(mathDir, "src", "extra.ts"), "export function triple(x: number): number { return x * 4; }\n")
	if _, _, _, err := Verify(appDir); diagCode(err) != "lock.mismatch" || diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("篡改依赖源码后 Verify 应报 lock.mismatch 退出 4，实际：%v", err)
	}

	// 恢复 extra.ts，篡改归档文件后 Verify 必须报 lock.archive-mismatch 退出 4。
	writeTestFile(t, filepath.Join(mathDir, "src", "extra.ts"), "export function triple(x: number): number { return x * 3; }\n")
	buildTarGz(t, archivePath, map[string]string{
		"tynel.json":  `{"schemaVersion":1,"name":"util","version":"0.2.0","exports":{".":"src/util.ts"}}`,
		"src/util.ts": "export function double(n: number): number { return n * 99; }\n",
	})
	if _, _, _, err := Verify(appDir); diagCode(err) != "lock.archive-mismatch" || diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("篡改归档后 Verify 应报 lock.archive-mismatch 退出 4，实际：%v", err)
	}
}

func TestResolveRejectsCycleVersionMismatchAndUnsafeArchive(t *testing.T) {
	// 1. 依赖环检测：a -> b -> a
	cycleBase := t.TempDir()
	writeTestFile(t, filepath.Join(cycleBase, "a", "tynel.json"), `{"schemaVersion":1,"name":"pkg-a","version":"1.0.0","dependencies":{"pkg-b":{"version":"^1.0.0","path":"../b"}}}`)
	writeTestFile(t, filepath.Join(cycleBase, "b", "tynel.json"), `{"schemaVersion":1,"name":"pkg-b","version":"1.0.0","dependencies":{"pkg-a":{"version":"^1.0.0","path":"../a"}}}`)
	if _, _, err := Resolve(filepath.Join(cycleBase, "a")); diagCode(err) != "pkg.cycle" {
		t.Fatalf("包依赖环应报 pkg.cycle，实际：%v", err)
	}

	// 2. 版本不匹配拒绝
	verBase := t.TempDir()
	writeTestFile(t, filepath.Join(verBase, "app", "tynel.json"), `{"schemaVersion":1,"name":"app","version":"0.1.0","dependencies":{"lib":{"version":"^2.0.0","path":"../lib"}}}`)
	writeTestFile(t, filepath.Join(verBase, "lib", "tynel.json"), `{"schemaVersion":1,"name":"lib","version":"1.5.0","entry":"src/lib.ts"}`)
	writeTestFile(t, filepath.Join(verBase, "lib", "src", "lib.ts"), "export const x = 1;\n")
	if _, _, err := Resolve(filepath.Join(verBase, "app")); diagCode(err) != "pkg.version-mismatch" {
		t.Fatalf("版本不匹配应报 pkg.version-mismatch，实际：%v", err)
	}

	// 3. 恶意归档：路径穿越 .. 与符号链接条目
	badBase := t.TempDir()
	evilTraverse := filepath.Join(badBase, "evil-traverse.tar.gz")
	buildTarGz(t, evilTraverse, map[string]string{"../escape.txt": "boom"})
	if _, _, _, err := ExtractArchive(evilTraverse, filepath.Join(badBase, "cache"), ""); diagCode(err) != "pkg.archive-unsafe" {
		t.Fatalf("路径穿越归档应报 pkg.archive-unsafe，实际：%v", err)
	}
	evilSymlink := filepath.Join(badBase, "evil-symlink.tar.gz")
	buildTarGz(t, evilSymlink, nil, &tar.Header{
		Name:     "link.ts",
		Typeflag: tar.TypeSymlink,
		Linkname: "/etc/passwd",
	})
	if _, _, _, err := ExtractArchive(evilSymlink, filepath.Join(badBase, "cache"), ""); diagCode(err) != "pkg.archive-unsafe" {
		t.Fatalf("符号链接归档应报 pkg.archive-unsafe，实际：%v", err)
	}
}
