package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/manifest"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func createPkgArchive(t *testing.T, dest string, files map[string]string) string {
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
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, err := manifest.HashFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("复制目录 %s → %s 失败：%v", src, dst, err)
	}
}

func TestInitAndDefaultEntryBuildRun(t *testing.T) {
	_ = realRepoRoot(t)
	projectDir := filepath.Join(t.TempDir(), "starter-app")

	var stdout, stderr bytes.Buffer
	if code := run([]string{"init", projectDir, "--name", "starter-app"}, &stdout, &stderr); code != 0 {
		t.Fatalf("tynel init 失败（退出 %d）：stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "starter-app") {
		t.Errorf("init 输出缺少项目名：%s", stdout.String())
	}

	// 再次 init 同一目录必须拒绝覆写（退出 4）。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"init", projectDir}, &stdout, &stderr); code != diagnostic.ExitEnvironment {
		t.Fatalf("重复 init 应退出 4，实际 %d；stderr=%s", code, stderr.String())
	}

	// 无依赖项目可直接省略 <file.ts> 执行 check 和 build。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"check", "--root", projectDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("init 项目 check 失败（退出 %d）：stderr=%s", code, stderr.String())
	}

	outBin := filepath.Join(t.TempDir(), "starter")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"build", "--root", projectDir, "-o", outBin}, &stdout, &stderr); code != 0 {
		t.Fatalf("init 项目 build 失败（退出 %d）：stderr=%s", code, stderr.String())
	}
	if got := runBuilt(t, outBin); got != "Hello from starter-app!\n" {
		t.Fatalf("init 程序输出为 %q，期望 %q", got, "Hello from starter-app!\n")
	}
}

func TestMultiPackagePathArchiveBuildRelocationAndNegativeGuards(t *testing.T) {
	repoRoot := realRepoRoot(t)
	workspaceParent := t.TempDir()
	appDir := filepath.Join(workspaceParent, "demo-app")
	mathDir := filepath.Join(workspaceParent, "acme-math")
	archivePath := filepath.Join(mathDir, "vendor", "util-0.2.0.tar.gz")

	archiveSHA := createPkgArchive(t, archivePath, map[string]string{
		"util-0.2.0/tynel.json": `{
  "schemaVersion": 1,
  "name": "util",
  "version": "0.2.0",
  "exports": {
    ".": "src/util.ts"
  }
}
`,
		"util-0.2.0/src/util.ts": "export function scale(n: number): number {\n  return n * 10;\n}\n",
	})

	writeSource(t, filepath.Join(mathDir, "tynel.json"), `{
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
	writeSource(t, filepath.Join(mathDir, "src", "index.ts"),
		"import { scale } from \"util\";\nexport function compute(x: number): number {\n  return scale(x) + 7;\n}\n")
	writeSource(t, filepath.Join(mathDir, "src", "extra.ts"),
		"export function bump(x: number): number {\n  return x + 1;\n}\n")
	writeSource(t, filepath.Join(mathDir, "src", "secret.ts"),
		"export function hidden(): number {\n  return 999;\n}\n")

	writeSource(t, filepath.Join(appDir, "tynel.json"), `{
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
	writeSource(t, filepath.Join(appDir, "src", "main.ts"),
		"import { compute } from \"@acme/math\";\n"+
			"import { bump } from \"@acme/math/extra\";\n"+
			"console.log(bump(compute(4)));\n")

	var stdout, stderr bytes.Buffer

	// 负向 1：未运行 pkg lock 前 check 必须按 lock.missing 退出 4。
	if code := run([]string{"check", "--root", appDir}, &stdout, &stderr); code != diagnostic.ExitEnvironment || !strings.Contains(stderr.String(), "lock.missing") {
		t.Fatalf("未锁定项目应报 lock.missing 退出 4，实际 code=%d stderr=%s", code, stderr.String())
	}

	// 正向 1：pkg lock / verify / list / cache verify 全流程。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pkg", "lock", "--root", appDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("pkg lock 失败（退出 %d）：stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pkg", "verify", "--root", appDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("pkg verify 失败（退出 %d）：stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pkg", "list", "--root", appDir, "--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("pkg list --json 失败（退出 %d）：stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "@acme/math") || !strings.Contains(stdout.String(), "\"util\"") {
		t.Fatalf("pkg list 缺少锁定依赖：%s", stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pkg", "cache", "verify", "--root", appDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("pkg cache verify 失败（退出 %d）：stderr=%s", code, stderr.String())
	}

	// 正向 2：跨包 check、dump graph、build 与原生执行。
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"check", "--root", appDir}, &stdout, &stderr); code != 0 {
		t.Fatalf("多包 check 失败（退出 %d）：stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"dump", "graph", "--root", appDir, "src/main.ts"}, &stdout, &stderr); code != 0 {
		t.Fatalf("多包 dump graph 失败（退出 %d）：stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "pkg/@acme/math@1.2.0/src/index.ts") || !strings.Contains(stdout.String(), "pkg/util@0.2.0/src/util.ts") {
		t.Fatalf("依赖图缺少规范包逻辑路径：%s", stdout.String())
	}

	bin1 := filepath.Join(t.TempDir(), "demo1")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"build", "--root", appDir, "-o", bin1}, &stdout, &stderr); code != 0 {
		t.Fatalf("多包 build 失败（退出 %d）：stderr=%s", code, stderr.String())
	}
	if got := runBuilt(t, bin1); got != "48\n" {
		t.Fatalf("多包产物输出 %q，期望 48\\n", got)
	}
	rec1Bytes, err := os.ReadFile(build.RecordPath(bin1))
	if err != nil {
		t.Fatal(err)
	}
	var rec1 build.Record
	if err := json.Unmarshal(rec1Bytes, &rec1); err != nil {
		t.Fatal(err)
	}
	if rec1.Identity.SchemaVersion != 4 || rec1.Identity.LockSHA256 == "" {
		t.Fatalf("构建身份 v4 缺少锁文件摘要：%+v", rec1.Identity)
	}
	if strings.Contains(string(rec1Bytes), mathDir) {
		t.Errorf("构建记录不应泄漏外部本地包绝对路径 %s", mathDir)
	}

	// 正向 3：整体搬移至含中文与空格的目录，离线 verify、build 与执行应保持一致。
	movedParent := filepath.Join(t.TempDir(), "中文 搬移 目录")
	movedApp := filepath.Join(movedParent, "demo-app")
	movedMath := filepath.Join(movedParent, "acme-math")
	copyTree(t, appDir, movedApp)
	copyTree(t, mathDir, movedMath)

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pkg", "verify", "--root", movedApp}, &stdout, &stderr); code != 0 {
		t.Fatalf("搬移后 pkg verify 失败（退出 %d）：stderr=%s", code, stderr.String())
	}
	bin2 := filepath.Join(t.TempDir(), "demo2")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"build", "--root", movedApp, "-o", bin2}, &stdout, &stderr); code != 0 {
		t.Fatalf("搬移后 build 失败（退出 %d）：stderr=%s", code, stderr.String())
	}
	if got := runBuilt(t, bin2); got != "48\n" {
		t.Fatalf("搬移后产物输出 %q，期望 48\\n", got)
	}
	rec2Bytes, err := os.ReadFile(build.RecordPath(bin2))
	if err != nil {
		t.Fatal(err)
	}
	var rec2 build.Record
	if err := json.Unmarshal(rec2Bytes, &rec2); err != nil {
		t.Fatal(err)
	}
	if rec2.Identity.LockSHA256 != rec1.Identity.LockSHA256 || len(rec2.Identity.Files) != len(rec1.Identity.Files) {
		t.Fatalf("搬移后锁摘要或文件集变化：before=%+v after=%+v", rec1.Identity, rec2.Identity)
	}
	if rec2.GraphHash != rec1.GraphHash {
		t.Errorf("搬移后依赖图哈希不应变化：%s != %s", rec2.GraphHash, rec1.GraphHash)
	}
	if rec2.Identity.Hash != rec1.Identity.Hash {
		t.Errorf("搬移至中文空格目录后构建身份哈希应一致：%s != %s", rec2.Identity.Hash, rec1.Identity.Hash)
	}
	if rec2.Output.SHA256 != rec1.Output.SHA256 {
		t.Errorf("搬移至中文空格目录后原生二进制应逐字节一致：%s != %s", rec2.Output.SHA256, rec1.Output.SHA256)
	}

	// 正向 4：在项目子目录内省略 --root 时自动向上定位 tynel.json 并支持 pkg cache prune 与默认入口 run。
	t.Run("AutoDiscoverFromSubdir", func(t *testing.T) {
		orphanCache := filepath.Join(movedApp, ".work", "pkg", strings.Repeat("c", 64))
		writeSource(t, filepath.Join(orphanCache, "tynel.json"), `{"schemaVersion":1,"name":"stale","version":"0.0.1"}`)
		subDir := filepath.Join(movedApp, "src")
		t.Chdir(subDir)
		var subOut, subErr bytes.Buffer
		chdirApp := &app{stdout: &subOut, stderr: &subErr, runner: toolchain.Exec{}, root: repoRoot, hasRoot: true}
		if err := chdirApp.pkgCommand([]string{"verify"}); err != nil {
			t.Fatalf("子目录省略 --root 执行 pkg verify 失败：%v stderr=%s", err, subErr.String())
		}
		subOut.Reset()
		subErr.Reset()
		if err := chdirApp.pkgCommand([]string{"cache", "prune", "--json"}); err != nil || !strings.Contains(subOut.String(), strings.Repeat("c", 64)) {
			t.Fatalf("pkg cache prune 行为异常：err=%v stdout=%s stderr=%s", err, subOut.String(), subErr.String())
		}
		subOut.Reset()
		subErr.Reset()
		if err := chdirApp.run(nil); err != nil || subOut.String() != "48\n" {
			t.Fatalf("子目录省略 --root 与入口执行 tynel run 失败：err=%v stdout=%q stderr=%s", err, subOut.String(), subErr.String())
		}
	})

	// 负向 2：幽灵依赖（主包直接导入未声明的间接依赖 util）被拒绝。
	writeSource(t, filepath.Join(appDir, "src", "phantom.ts"), "import { scale } from \"util\";\nconsole.log(scale(1));\n")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"check", "--root", appDir, "src/phantom.ts"}, &stdout, &stderr); code != diagnostic.ExitSource || !strings.Contains(stderr.String(), "project.bare-module") {
		t.Fatalf("幽灵依赖应报 project.bare-module 退出 1，实际 code=%d stderr=%s", code, stderr.String())
	}

	// 负向 3：导入未导出子路径被拒绝。
	writeSource(t, filepath.Join(appDir, "src", "bad_export.ts"), "import { hidden } from \"@acme/math/secret\";\nconsole.log(hidden());\n")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"check", "--root", appDir, "src/bad_export.ts"}, &stdout, &stderr); code != diagnostic.ExitSource || !strings.Contains(stderr.String(), "pkg.unknown-export") {
		t.Fatalf("未导出子路径应报 pkg.unknown-export 退出 1，实际 code=%d stderr=%s", code, stderr.String())
	}

	// 负向 4：导入 node:fs 按能力限制退出 3 拒绝。
	writeSource(t, filepath.Join(appDir, "src", "bad_node.ts"), "import { readFileSync } from \"node:fs\";\nconsole.log(readFileSync);\n")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"check", "--root", appDir, "src/bad_node.ts"}, &stdout, &stderr); code != diagnostic.ExitCapability || !strings.Contains(stderr.String(), "pkg.npm-unsupported") {
		t.Fatalf("node: 导入应报 pkg.npm-unsupported 退出 3，实际 code=%d stderr=%s", code, stderr.String())
	}

	// 负向 5：仅含 package.json 的目录执行 pkg verify 按 pkg.npm-unsupported 退出 3。
	npmDir := t.TempDir()
	writeSource(t, filepath.Join(npmDir, "package.json"), `{"name":"npm-demo","version":"1.0.0"}`)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pkg", "verify", "--root", npmDir}, &stdout, &stderr); code != diagnostic.ExitCapability || !strings.Contains(stderr.String(), "pkg.npm-unsupported") {
		t.Fatalf("package.json 目录应报 pkg.npm-unsupported 退出 3，实际 code=%d stderr=%s", code, stderr.String())
	}

	// 负向 6：篡改本地依赖源码后，pkg verify 与 check 均按 lock.mismatch 退出 4。
	writeSource(t, filepath.Join(mathDir, "src", "extra.ts"), "export function bump(x: number): number {\n  return x + 99;\n}\n")
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"pkg", "verify", "--root", appDir}, &stdout, &stderr); code != diagnostic.ExitEnvironment || !strings.Contains(stderr.String(), "lock.mismatch") {
		t.Fatalf("篡改依赖源码后 pkg verify 应报 lock.mismatch 退出 4，实际 code=%d stderr=%s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"check", "--root", appDir}, &stdout, &stderr); code != diagnostic.ExitEnvironment || !strings.Contains(stderr.String(), "lock.mismatch") {
		t.Fatalf("篡改依赖源码后 check 应报 lock.mismatch 退出 4，实际 code=%d stderr=%s", code, stderr.String())
	}

	// 帮助主题检查。
	for _, topic := range []string{"init", "pkg"} {
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"help", topic}, &stdout, &stderr); code != 0 || stdout.Len() == 0 {
			t.Fatalf("help %s 失败：code=%d stderr=%s", topic, code, stderr.String())
		}
	}
}
