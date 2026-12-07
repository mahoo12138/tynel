package sourcetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestS224ExpressionsAndStaticBlocks 验证 S22.4 三项高价值语言特性及架构边界：
// - VoidExpression: void 0、带副作用的 void fn()、void 函数中的 return void expr、typeof (void 0)
// - ClassStaticBlockDeclaration: static {} 与 static field 按源码顺序交错初始化、#private 静态成员访问、局部控制流与局部变量
// - TaggedTemplateExpression: 无插值/带插值模板标签调用、TemplateStringsArray 类型、剩余参数、对象方法标签与泛型标签函数
// - ClassExpression: 按 RFC 0009 继续由能力检查明确拒绝
// - GoFork / C99 双后端一致 + TYNEL_CHECKER=sema 通过
func TestS224ExpressionsAndStaticBlocks(t *testing.T) {
	root := repoRoot(t)
	tynel := tynelBin(root)

	t.Run("dual-backend-and-sema", func(t *testing.T) {
		proj := t.TempDir()
		files := map[string]string{
			"helper.ts": `
export function tagJoin(strings: TemplateStringsArray, ...vals: number[]): number {
  let sum = strings.length;
  for (let i = 0; i < vals.length; i++) {
    sum += vals[i];
  }
  console.log(strings[0] + "|" + strings[1] + "|" + strings[2] + "|" + strings[3]);
  return sum;
}

export class CrossStatic {
  static trace: string = "init";
  static {
    CrossStatic.trace += "->block";
  }
}
`,
			"main.ts": `
import { tagJoin, CrossStatic } from "./helper.ts";

class Counter {
  static #secret = 10;
  static voidSideCount = 0;
  static accTotal = 0;
  static order = "a";
  static {
    Counter.order += "->b";
    Counter.#secret += 5;
  }
  static doubled = Counter.getSecret() * 2;
  static {
    let acc = 0;
    for (let i = 1; i <= 3; i++) {
      if (i % 2 === 1) {
        acc += i;
      }
    }
    Counter.accTotal = acc;
    Counter.order += "->c";
  }

  static getSecret(): number {
    return Counter.#secret;
  }
}

function bumpAndReturn(): number {
  Counter.voidSideCount++;
  return Counter.voidSideCount * 10;
}

function returnVoidExpr(): void {
  return void bumpAndReturn();
}

function plainTag(strings: TemplateStringsArray): string {
  return strings[0];
}

function formatTag(strings: TemplateStringsArray, name: string, flag: boolean): string {
  const tag = flag ? "yes" : "no";
  return strings[0] + name + strings[1] + tag + strings[2];
}

function genericTag<T>(strings: TemplateStringsArray, value: T): T {
  console.log(strings[0] + "|" + strings[1]);
  return value;
}

class Formatter {
  prefix: string;
  constructor(prefix: string) {
    this.prefix = prefix;
  }
  tag(strings: TemplateStringsArray, label: string): string {
    return this.prefix + ":" + strings[0] + label + strings[1];
  }
}

function run(): void {
  // 1. VoidExpression
  const u: number | undefined = void 0;
  console.log(typeof u);
  console.log(typeof (void 0));
  void bumpAndReturn();
  console.log(Counter.voidSideCount);
  returnVoidExpr();
  console.log(Counter.voidSideCount);

  // 2. ClassStaticBlockDeclaration
  console.log(Counter.order);
  console.log(Counter.accTotal);
  console.log(Counter.getSecret());
  console.log(Counter.doubled);
  console.log(CrossStatic.trace);

  // 3. TaggedTemplateExpression
  console.log(plainTag` + "`hello`" + `);
  console.log(formatTag` + "`user=${\"Alice\"} ok=${true}!`" + `);
  console.log(tagJoin` + "`p=${1},q=${2},r=${3}`" + `);
  const gVal = genericTag<number>` + "`num=${99}`" + `;
  console.log(gVal);
  const f = new Formatter("FMT");
  console.log(f.tag` + "`val=${\"seven\"};`" + `);
}

run();
`,
		}
		for f, content := range files {
			if err := os.WriteFile(filepath.Join(proj, f), []byte(content), 0o600); err != nil {
				t.Fatalf("写入 %s 失败：%v", f, err)
			}
		}

		want := strings.Join([]string{
			"undefined",
			"undefined",
			"1",
			"2",
			"a->b->c",
			"4",
			"15",
			"30",
			"init->block",
			"hello",
			"user=Alice ok=yes!",
			"p=|,q=|,r=|",
			"10",
			"num=|",
			"99",
			"FMT:val=seven;",
		}, "\n") + "\n"

		runTynelDualBackendAndSema(t, tynel, proj, "main.ts", want)
	})

	t.Run("rejected-class-expression-rfc-0009", func(t *testing.T) {
		proj := t.TempDir()
		src := "const C = class { x = 1; };\nconst c = new C();\nconsole.log(c.x);\n"
		if err := os.WriteFile(filepath.Join(proj, "main.ts"), []byte(src), 0o600); err != nil {
			t.Fatalf("写入 main.ts 失败：%v", err)
		}
		cmd := exec.Command(tynel, "check", "--root", proj, "main.ts")
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("期望拒绝 ClassExpression（RFC 0009），实际通过：%s", string(out))
		}
		if !strings.Contains(string(out), "cap.unsupported-syntax") {
			t.Fatalf("期望报错包含 cap.unsupported-syntax，实际：%s", string(out))
		}
	})
}
