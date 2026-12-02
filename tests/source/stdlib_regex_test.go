package sourcetest

import (
	"strings"
	"testing"
)

// TestS84StdlibRegexFullAPI 端到端验证 @tynel/regex 全部 10 项原生绑定：
// regexCompile、regexCompileWithFlags、regexPattern、regexTest、regexFind、regexFindAll、
// regexReplace、regexReplaceAll、regexSplit、regexEscape，以及 UTF-16 偏移与零 ReDoS 保证。
func TestS84StdlibRegexFullAPI(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
import {
  regexCompile,
  regexCompileWithFlags,
  regexPattern,
  regexTest,
  regexFind,
  regexFindAll,
  regexReplace,
  regexReplaceAll,
  regexSplit,
  regexEscape,
} from "@tynel/regex";
import { repeat } from "@tynel/text";

// 1. 编译、模式查询与错误边界
const r1 = regexCompile("([a-z]+)(\\d+)");
console.log(r1.ok);
console.log(regexPattern(r1.value));

const bad = regexCompile("[unclosed");
console.log(!bad.ok && bad.error.length > 0);

const rFlags = regexCompileWithFlags("^hello", "im");
console.log(rFlags.ok);
console.log(regexTest(rFlags.value, "line1\nHELLO world"));

const badFlag = regexCompileWithFlags("abc", "x");
console.log(!badFlag.ok && badFlag.error.length > 0);
const dupFlag = regexCompileWithFlags("abc", "ii");
console.log(!dupFlag.ok);

// 2. UTF-16 码元偏移（😀 占 2 码元，你 占 1 码元）与捕获组
const input = "😀你abc123def456";
const m = regexFind(r1.value, input);
console.log(m.matched);
console.log(m.text);
console.log(m.start);
console.log(m.end);
console.log(m.groups.length);
console.log(m.groups[0] + "|" + m.groups[1] + "|" + m.groups[2]);

const miss = regexFind(r1.value, "NO_MATCH");
console.log(!miss.matched && miss.start === -1 && miss.end === -1 && miss.groups.length === 0);

// 3. regexFindAll（全部与 limit 截断）
const all = regexFindAll(r1.value, input, -1);
console.log(all.length);
console.log(all[1].text);
console.log(all[1].start);
console.log(all[1].end);
console.log(all[1].groups[1] + ":" + all[1].groups[2]);

const one = regexFindAll(r1.value, input, 1);
console.log(one.length);

// 4. regexReplace / regexReplaceAll（支持捕获组展开）
const kv = regexCompile("(\\w+)=(\\d+)");
console.log(regexReplace(kv.value, "a=1 b=2 c=3", "$2:$1"));
console.log(regexReplaceAll(kv.value, "a=1 b=2 c=3", "$2:$1"));

// 5. regexSplit 与 regexEscape
const sep = regexCompile(",\\s*");
const parts = regexSplit(sep.value, "x, y,  z", 2);
console.log(parts.length);
console.log(parts[0] + "|" + parts[1]);

const esc = regexEscape("a+b*(c)?");
console.log(esc);
const lit = regexCompile(esc);
console.log(lit.ok && regexTest(lit.value, "xx a+b*(c)? yy"));

// 6. 零 ReDoS 线性时间验证
const evil = regexCompile("^(a+)+$");
console.log(evil.ok && !regexTest(evil.value, repeat("a", 5000) + "!"));
`
	bin := buildInlineSource(t, root, h, "s84-stdlib-regex", src)
	stdout, stderr, code := runBinaryFull(t, bin, nil)
	if code != 0 {
		t.Fatalf("s84-stdlib-regex 退出 %d，stderr=%s", code, stderr)
	}
	want := strings.Join([]string{
		"true",
		`([a-z]+)(\d+)`,
		"true",
		"true",
		"true",
		"true",
		"true",
		"true",
		"abc123",
		"3",
		"9",
		"3",
		"abc123|abc|123",
		"true",
		"2",
		"def456",
		"9",
		"15",
		"def:456",
		"1",
		"1:a b=2 c=3",
		"1:a 2:b 3:c",
		"2",
		"x|y,  z",
		`a\+b\*\(c\)\?`,
		"true",
		"true",
	}, "\n") + "\n"
	if stdout != want {
		t.Fatalf("输出不符：\ngot:\n%s\nwant:\n%s", stdout, want)
	}
}

// TestS84GCVisibleRegexStdlib 在激进 GC（GOGC=1）下反复执行正则编译、FindAll、ReplaceAll 与 Split，
// 验证所有 RegexMatch 对象与捕获组切片对 Go GC 100% 可见。
func TestS84GCVisibleRegexStdlib(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)

	src := `
import {
  regexCompile,
  regexFindAll,
  regexReplaceAll,
  regexSplit,
} from "@tynel/regex";
import { formatNumber } from "@tynel/text";

function run(): void {
  const re = regexCompile("([a-z]+)(\\d+)");
  const sep = regexCompile("-");
  let acc = 0;
  for (let i = 0; i < 40; i = i + 1) {
    const idx = formatNumber(i);
    const s = "item" + idx + "-val" + idx;
    const ms = regexFindAll(re.value, s, -1);
    const rep = regexReplaceAll(re.value, s, "$1#$2");
    const sp = regexSplit(sep.value, rep, -1);
    acc = acc + ms.length + sp.length;
  }
  console.log(acc);
}

run();
`
	bin := buildInlineSource(t, root, h, "s84-gc-regex-stdlib", src)
	stdout, stderr, code := runBinaryFull(t, bin, []string{"GOGC=1", "GOMAXPROCS=2"})
	if code != 0 {
		t.Fatalf("s84-gc-regex-stdlib 退出 %d，stderr=%s", code, stderr)
	}
	// 每轮 2 个 match + 2 个 split 段 = 4，共 40 轮 = 160
	if stdout != "160\n" {
		t.Fatalf("GOGC=1 输出 %q，期望 \"160\\n\"", stdout)
	}
}
