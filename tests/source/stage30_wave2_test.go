package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestS302Wave2StdlibSpread(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	runChecksAndBackends := func(t *testing.T, name, src, want string) {
		t.Helper()
		dir := t.TempDir()
		file := filepath.Join(dir, name+".ts")
		if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
			t.Fatalf("写入临时源码失败: %v", err)
		}
		// 1. 默认检查器（tsgo + sema）
		chkDefault := exec.Command(tynel, "check", "--root", dir, name+".ts")
		if out, err := chkDefault.CombinedOutput(); err != nil {
			t.Fatalf("默认 check 失败: %v\n%s", err, string(out))
		}
		// 2. 纯 sema 检查器
		chkSema := exec.Command(tynel, "check", "--root", dir, name+".ts")
		chkSema.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		if out, err := chkSema.CombinedOutput(); err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败: %v\n%s", err, string(out))
		}
		// 3. GoFork 后端运行
		runGo := exec.Command(tynel, "run", "--root", dir, name+".ts")
		outGo, err := runGo.CombinedOutput()
		if err != nil {
			t.Fatalf("GoFork 后端 run 失败: %v\n%s", err, string(outGo))
		}
		if string(outGo) != want {
			t.Fatalf("GoFork 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outGo), want)
		}
		// 4. C99 后端差分运行
		cmdC99 := exec.Command(tynel, "run", "--root", dir, name+".ts")
		cmdC99.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
		outC99, err := cmdC99.CombinedOutput()
		if err != nil {
			t.Fatalf("C99 后端 run 失败: %v\n%s", err, string(outC99))
		}
		if string(outC99) != want {
			t.Fatalf("C99 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outC99), want)
		}
	}

	t.Run("stdlib-native-tuple-spread", func(t *testing.T) {
		src := `
import { abs, pow, hypot, max } from "@tynel/math";
import * as m from "@tynel/math";

const single: [number] = [-7];
const pair: [number, number] = [2, 5];
const legs: [number, number] = [3, 4];
const rhs: [number] = [9];

console.log(abs(...single));
console.log(pow(...pair));
console.log(m.pow(...pair));
console.log(hypot(...legs));
console.log(max(4, ...rhs));
`
		runChecksAndBackends(t, "stdlib_math_spread", src, "7\n32\n32\n5\n9\n")
	})

	t.Run("stdlib-generic-tuple-spread", func(t *testing.T) {
		src := `
import { mapNew, mapSet, mapGet } from "@tynel/collections";

const scores = mapNew<string, number>();
const entry1: [string, number] = ["alice", 95];
const entry2: [string, number] = ["bob", 88];

mapSet(scores, ...entry1);
mapSet(scores, ...entry2);

const lookup: [string] = ["alice"];
const a = mapGet(scores, ...lookup);
const b = mapGet(scores, "bob");
console.log(a ?? -1);
console.log(b ?? -1);
`
		runChecksAndBackends(t, "stdlib_generic_spread", src, "95\n88\n")
	})
}
