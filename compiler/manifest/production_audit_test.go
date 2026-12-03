package manifest

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// TestS141DiamondDependencyDeterminismAndOfflineVerify 验证四包菱形依赖图
// （app -> left/right -> shared core）在多次解析下锁文件逐字节一致、
// 包序确定、离线校验通过，且严格禁止根项目幽灵导入传递依赖。
func TestS141DiamondDependencyDeterminismAndOfflineVerify(t *testing.T) {
	base := t.TempDir()
	coreArchive := filepath.Join(base, "archives", "core-1.2.0.tar.gz")
	buildTarGz(t, coreArchive, map[string]string{
		"core-1.2.0/tynel.json": `{
  "schemaVersion": 1,
  "name": "pkg-core",
  "version": "1.2.0",
  "exports": { ".": "src/core.ts" }
}
`,
		"core-1.2.0/src/core.ts": "export function base(x: number): number { return x + 10; }\n",
	})
	coreSHA, err := HashFile(coreArchive)
	if err != nil {
		t.Fatal(err)
	}

	leftDir := filepath.Join(base, "pkg-left")
	writeTestFile(t, filepath.Join(leftDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "pkg-left",
  "version": "1.0.0",
  "exports": { ".": "src/left.ts" },
  "dependencies": {
    "pkg-core": {
      "version": "^1.0.0",
      "archive": "../archives/core-1.2.0.tar.gz",
      "sha256": "`+coreSHA+`"
    }
  }
}
`)
	writeTestFile(t, filepath.Join(leftDir, "src", "left.ts"), "import { base } from \"pkg-core\";\nexport function left(x: number): number { return base(x) * 2; }\n")

	rightDir := filepath.Join(base, "pkg-right")
	writeTestFile(t, filepath.Join(rightDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "pkg-right",
  "version": "1.0.0",
  "exports": { ".": "src/right.ts" },
  "dependencies": {
    "pkg-core": {
      "version": ">=1.2.0 <2.0.0",
      "archive": "../archives/core-1.2.0.tar.gz",
      "sha256": "`+coreSHA+`"
    }
  }
}
`)
	writeTestFile(t, filepath.Join(rightDir, "src", "right.ts"), "import { base } from \"pkg-core\";\nexport function right(x: number): number { return base(x) + 3; }\n")

	appDir := filepath.Join(base, "app")
	writeTestFile(t, filepath.Join(appDir, "tynel.json"), `{
  "schemaVersion": 1,
  "name": "diamond-app",
  "version": "0.1.0",
  "entry": "src/main.ts",
  "dependencies": {
    "pkg-right": { "version": "^1.0.0", "path": "../pkg-right" },
    "pkg-left": { "version": "^1.0.0", "path": "../pkg-left" }
  }
}
`)
	writeTestFile(t, filepath.Join(appDir, "src", "main.ts"), "import { left } from \"pkg-left\";\nimport { right } from \"pkg-right\";\nconsole.log(left(1) + right(2));\n")

	lock1, _, err := Resolve(appDir)
	if err != nil {
		t.Fatalf("首次 Resolve 失败：%v", err)
	}
	b1, err := EncodeLock(lock1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteLockAtomic(appDir, lock1); err != nil {
		t.Fatalf("WriteLockAtomic 失败：%v", err)
	}

	lock2, _, err := Resolve(appDir)
	if err != nil {
		t.Fatalf("二次 Resolve 失败：%v", err)
	}
	b2, err := EncodeLock(lock2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatalf("菱形依赖锁文件编码非确定性：\n%s\n!=\n%s", b1, b2)
	}
	if len(lock1.Packages) != 3 {
		t.Fatalf("期望锁定 3 个包（pkg-core/pkg-left/pkg-right），实际 %d", len(lock1.Packages))
	}

	// 离线校验通过
	if _, _, _, err := Verify(appDir); err != nil {
		t.Fatalf("离线 Verify 失败：%v", err)
	}

	ws, err := OpenWorkspace(appDir)
	if err != nil {
		t.Fatalf("OpenWorkspace 失败：%v", err)
	}
	entry, err := ws.ResolveEntry("src/main.ts")
	if err != nil {
		t.Fatal(err)
	}
	leftMod, err := ws.ResolveImport(entry, "pkg-left")
	if err != nil {
		t.Fatal(err)
	}
	rightMod, err := ws.ResolveImport(entry, "pkg-right")
	if err != nil {
		t.Fatal(err)
	}
	coreFromLeft, err := ws.ResolveImport(leftMod, "pkg-core")
	if err != nil {
		t.Fatal(err)
	}
	coreFromRight, err := ws.ResolveImport(rightMod, "pkg-core")
	if err != nil {
		t.Fatal(err)
	}
	if coreFromLeft.Path != coreFromRight.Path || coreFromLeft.Path != "pkg/pkg-core@1.2.0/src/core.ts" {
		t.Fatalf("菱形共享依赖逻辑路径不一致：left=%q right=%q", coreFromLeft.Path, coreFromRight.Path)
	}

	// 禁止根项目幽灵导入传递依赖
	if _, err := ws.ResolveImport(entry, "pkg-core"); diagCode(err) != "project.bare-module" {
		t.Fatalf("根项目幽灵导入应报 project.bare-module，实际：%v", err)
	}
}

// TestS141LockfileTamperAndDriftRejection 验证锁文件单字符篡改与清单漂移均被精确拒绝。
func TestS141LockfileTamperAndDriftRejection(t *testing.T) {
	base := t.TempDir()
	libDir := filepath.Join(base, "lib")
	writeTestFile(t, filepath.Join(libDir, "tynel.json"), `{"schemaVersion":1,"name":"lib","version":"1.0.0","exports":{".":"src/index.ts"}}`)
	writeTestFile(t, filepath.Join(libDir, "src", "index.ts"), "export const v = 7;\n")

	appDir := filepath.Join(base, "app")
	writeTestFile(t, filepath.Join(appDir, "tynel.json"), `{"schemaVersion":1,"name":"app","version":"0.1.0","entry":"src/main.ts","dependencies":{"lib":{"version":"^1.0.0","path":"../lib"}}}`)
	writeTestFile(t, filepath.Join(appDir, "src", "main.ts"), "import { v } from \"lib\";\nconsole.log(v);\n")

	lock, _, err := Resolve(appDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteLockAtomic(appDir, lock); err != nil {
		t.Fatal(err)
	}

	// 1. 单字节篡改 tynel.lock 中记录的摘要
	lockPath := filepath.Join(appDir, LockFile)
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(raw), lock.Packages[0].TreeSHA256, strings.Repeat("0", 64), 1)
	if tampered == string(raw) {
		t.Fatalf("未能构造篡改锁文件")
	}
	if err := os.WriteFile(lockPath, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := Verify(appDir); diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("篡改锁文件摘要应按环境错误退出 4，实际：%v", err)
	}

	// 2. 恢复锁文件，修改 tynel.json 约束制造清单漂移
	if err := os.WriteFile(lockPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(appDir, "tynel.json"), `{"schemaVersion":1,"name":"app","version":"0.1.0","entry":"src/main.ts","dependencies":{"lib":{"version":"^2.0.0","path":"../lib"}}}`)
	if _, _, _, err := Verify(appDir); diagnostic.ExitCode(err) != diagnostic.ExitEnvironment {
		t.Fatalf("清单约束漂移后 Verify 应退出 4，实际：%v", err)
	}
}
