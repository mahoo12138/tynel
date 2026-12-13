package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestS303Wave3JsonImportAttributes(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	runChecksAndBackends := func(t *testing.T, dir, entry, want string) {
		t.Helper()
		// 1. 默认检查器（tsgo + sema）
		chkDefault := exec.Command(tynel, "check", "--root", dir, entry)
		if out, err := chkDefault.CombinedOutput(); err != nil {
			t.Fatalf("默认 check 失败: %v\n%s", err, string(out))
		}
		// 2. 纯 sema 检查器
		chkSema := exec.Command(tynel, "check", "--root", dir, entry)
		chkSema.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chkSema.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败: %v\n%s", err, string(out))
		}
		// 3. GoFork 后端运行
		runGo := exec.Command(tynel, "run", "--root", dir, entry)
		outGo, err := runGo.CombinedOutput()
		if err != nil {
			t.Fatalf("GoFork 后端 run 失败: %v\n%s", err, string(outGo))
		}
		if string(outGo) != want {
			t.Fatalf("GoFork 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outGo), want)
		}
		// 4. C99 后端差分运行
		cmdC99 := exec.Command(tynel, "run", "--root", dir, entry)
		cmdC99.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
		outC99, err := cmdC99.CombinedOutput()
		if err != nil {
			t.Fatalf("C99 后端 run 失败: %v\n%s", err, string(outC99))
		}
		if string(outC99) != want {
			t.Fatalf("C99 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outC99), want)
		}
	}

	t.Run("static-json-import-with-attributes", func(t *testing.T) {
		dir := t.TempDir()
		cfgJSON := `{
  "name": "tynel-app",
  "port": 8080,
  "debug": true,
  "tags": ["fast", "static"],
  "nested": {
    "retries": 3,
    "host": "127.0.0.1"
  }
}`
		helperTS := `
import cfg from "./config.json" with { type: "json" };

export function endpoint(): string {
  return cfg.nested.host + ":" + cfg.name;
}
`
		mainTS := `
import cfg from "./config.json" with { type: "json" };
import { endpoint } from "./helper.ts";

console.log(cfg.name);
console.log(cfg.port);
console.log(cfg.debug);
console.log(cfg.tags.length);
console.log(cfg.tags[0]);
console.log(cfg.tags[1]);
console.log(cfg.nested.retries);
console.log(endpoint());
`
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfgJSON), 0o644); err != nil {
			t.Fatalf("写入 config.json 失败: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "helper.ts"), []byte(helperTS), 0o644); err != nil {
			t.Fatalf("写入 helper.ts 失败: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.ts"), []byte(mainTS), 0o644); err != nil {
			t.Fatalf("写入 main.ts 失败: %v", err)
		}

		want := "tynel-app\n8080\ntrue\n2\nfast\nstatic\n3\n127.0.0.1:tynel-app\n"
		runChecksAndBackends(t, dir, "main.ts", want)
	})

	t.Run("reject-unsupported-import-attributes", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "data.json"), []byte(`{"ok": true}`), 0o644)

		badType := `
import data from "./data.json" with { type: "css" };
console.log(data.ok);
`
		_ = os.WriteFile(filepath.Join(dir, "bad_type.ts"), []byte(badType), 0o644)
		cmd := exec.Command(tynel, "check", "--root", dir, "bad_type.ts")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("期望非 json 导入属性被拒绝，实际通过：\n%s", string(out))
		}
		if !strings.Contains(string(out), "cap.unsupported-syntax") {
			t.Fatalf("期望 cap.unsupported-syntax，实际输出：\n%s", string(out))
		}
	})
}
