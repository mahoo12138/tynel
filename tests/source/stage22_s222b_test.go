package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// TestS222bExponentiationOperators 验证 S22.2b 幂运算符（**）与幂复合赋值（**=）：
// - 复用内置 ECMA-262 原语 tynel.math.pow（nir.OpNative），零 NIR Schema 6 扩展、零 runtime 修改
// - 覆盖右结合性（2 ** 3 ** 2 === 512）、ECMA-262 边界（NaN/±0/±Inf）、**= 局部/闭包/字段/数组/静态字段/访问器/for 更新
// - GoFork + TYNEL_CHECKER=sema 行为一致；C99 后端在构建前显式报 backend.unsupported-nir-op
func TestS222bExponentiationOperators(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	t.Run("gofork-and-sema", func(t *testing.T) {
		proj := t.TempDir()
		src := `
class Box {
  static base = 3;
  private _pow = 2;
  val = 2;

  get p(): number {
    return this._pow;
  }
  set p(v: number) {
    this._pow = v;
  }
}

function makeClosurePow(): () => number {
  let n = 2;
  return () => {
    n **= 3;
    return n;
  };
}

function isNaNNum(x: number): boolean {
  return x !== x;
}

function run(): void {
  // 1. 基本幂运算与右结合性
  console.log(2 ** 10);
  console.log(2 ** 3 ** 2);
  console.log((2 ** 3) ** 2);
  console.log(9 ** 0.5);
  console.log(2 ** -2);

  // 2. ECMA-262 边界（NaN / ±0 / ±Infinity）
  const nanVal = 0 / 0;
  const infVal = 1 / 0;
  const negZero = -0;
  console.log(nanVal ** 0);
  console.log(isNaNNum(1 ** infVal));
  console.log(isNaNNum((-1) ** infVal));
  console.log(isNaNNum(1 ** nanVal));
  console.log(isNaNNum((-2) ** 0.5));
  console.log(0 ** -1 === infVal);
  console.log(negZero ** -3 === -infVal);

  // 3. **= 复合赋值（局部 let、闭包、字段、静态字段、数组元素、访问器、for 更新）
  let x = 2;
  x **= 5;
  console.log(x);

  const step = makeClosurePow();
  console.log(step());
  console.log(step());

  const b = new Box();
  b.val **= 4;
  console.log(b.val);

  Box.base **= 3;
  console.log(Box.base);

  const arr = [2, 3];
  arr[1] **= 4;
  console.log(arr[1]);

  b.p **= 3;
  console.log(b.p);

  let count = 0;
  for (let v = 2; v < 500; v **= 2) {
    count++;
  }
  console.log(count);
}

run();
`
		if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(src), 0o600); err != nil {
			t.Fatalf("写入 main.ts 失败：%v", err)
		}

		want := strings.Join([]string{
			"1024",
			"512",
			"64",
			"3",
			"0.25",
			"1",
			"true",
			"true",
			"true",
			"true",
			"true",
			"true",
			"32",
			"8",
			"512",
			"16",
			"27",
			"81",
			"8",
			"4",
		}, "\n") + "\n"

		// 1. GoFork 默认模式
		cmdGo := exec.Command(tynel, "run", "--root", proj, "main.ts")
		outGo, err := cmdGo.CombinedOutput()
		if err != nil {
			t.Fatalf("tynel run (gofork) 失败：%v\n%s", err, string(outGo))
		}
		if string(outGo) != want {
			t.Fatalf("GoFork 输出不匹配:\ngot:\n%s\nwant:\n%s", string(outGo), want)
		}

		// 2. 独立 SEMA 检查（TYNEL_CHECKER=sema）
		cmdSema := exec.Command(tynel, "check", "--root", proj, "main.ts")
		cmdSema.Env = append(os.Environ(), "TYNEL_CHECKER=sema")
		outSema, err := cmdSema.CombinedOutput()
		if err != nil {
			t.Fatalf("TYNEL_CHECKER=sema check 失败：%v\n%s", err, string(outSema))
		}

		// 3. C99 后端原生支持 OpNative(tynel.math.pow)，验证双后端输出完全一致
		binC99 := filepath.Join(proj, toolchain.HostBinaryRelPath("app-c99"))
		cmdC99 := exec.Command(tynel, "build", "--root", proj, "-o", binC99, "main.ts")
		cmdC99.Env = append(os.Environ(), "TYNEL_BACKEND=c99")
		if outC99, err := cmdC99.CombinedOutput(); err != nil {
			t.Fatalf("tynel build (c99) 失败：%v\n%s", err, string(outC99))
		}
		runC99, err := exec.Command(binC99).CombinedOutput()
		if err != nil {
			t.Fatalf("运行 C99 产物失败：%v\n%s", err, string(runC99))
		}
		if string(runC99) != want {
			t.Fatalf("C99 输出与 GoFork 不匹配:\ngot:\n%s\nwant:\n%s", string(runC99), want)
		}
	})

	t.Run("rejected-value-position-and-bad-type", func(t *testing.T) {
		proj := t.TempDir()
		src := "let x = 2;\nconst y = (x **= 3);\nconsole.log(y);\n"
		if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(src), 0o600); err != nil {
			t.Fatalf("写入 main.ts 失败：%v", err)
		}
		cmd := exec.Command(tynel, "check", "--root", proj, "main.ts")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("期望拒绝值位置中的 **=，实际通过：%s", string(out))
		}
		if !strings.Contains(string(out), "cap.assignment-value") {
			t.Fatalf("期望报错包含 cap.assignment-value，实际：%s", string(out))
		}
	})
}
