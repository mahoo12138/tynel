package host

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func findRepoRootForHostTest(t *testing.T) string {
	t.Helper()
	root, ok := toolchain.FindRoot("../..")
	if !ok {
		t.Fatal("找不到仓库根")
	}
	return root
}

func TestSessionSyncHoverAndCrashRecovery(t *testing.T) {
	repoRoot := findRepoRootForHostTest(t)
	front, err := Ensure(repoRoot, toolchain.Exec{}, io.Discard)
	if err != nil {
		t.Fatalf("Ensure 前端宿主失败：%v", err)
	}
	sess, err := front.StartSession()
	if err != nil {
		t.Fatalf("StartSession 失败：%v", err)
	}
	defer sess.Close()

	dir := t.TempDir()
	mainPath := filepath.Join(dir, "main.ts")
	if err := os.WriteFile(mainPath, []byte("export const onDisk = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if real, err := filepath.EvalSymlinks(mainPath); err == nil {
		mainPath = real
	}

	unsaved := "export function computeValue(n: number): number {\n  return n + 42;\n}\n"
	if err := sess.Sync(SyncParams{
		Files: []SyncFile{{File: mainPath, Content: unsaved}},
	}); err != nil {
		t.Fatalf("Sync 失败：%v", err)
	}

	pidBefore := sess.PID()
	if pidBefore <= 0 {
		t.Fatalf("期望有效子进程 PID，实际 %d", pidBefore)
	}
	col := strings.Index("export function computeValue(n: number): number {", "computeValue")
	hover1, err := sess.Hover(mainPath, LSPPosition{Line: 0, Character: col})
	if err != nil || hover1 == nil || !strings.Contains(hover1.Contents, "computeValue") {
		t.Fatalf("首次 Hover 失败：hover=%+v err=%v", hover1, err)
	}

	// 主动杀死常驻子进程，验证 Session 自动重启并重放未保存缓冲区。
	proc, err := os.FindProcess(pidBefore)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatalf("Kill 子进程失败：%v", err)
	}

	hover2, err := sess.Hover(mainPath, LSPPosition{Line: 0, Character: col})
	if err != nil || hover2 == nil || !strings.Contains(hover2.Contents, "computeValue") {
		t.Fatalf("崩溃恢复后 Hover 失败：hover=%+v err=%v", hover2, err)
	}
	if sess.RestartCount() < 1 {
		t.Fatalf("期望 RestartCount >= 1，实际 %d", sess.RestartCount())
	}
	if pidAfter := sess.PID(); pidAfter <= 0 || pidAfter == pidBefore {
		t.Fatalf("崩溃恢复后应切换新子进程 PID：before=%d after=%d", pidBefore, pidAfter)
	}
}
