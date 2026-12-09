import {
  regexCompile,
  regexCompileWithFlags,
  regexEscape,
  regexFind,
  regexFindAll,
  regexPattern,
  regexReplace,
  regexReplaceAll,
  regexSplit,
  regexTest,
} from "@tynel/regex";

function run(): void {
  const r1 = regexCompile("(\\w+)=(\\d+)");
  const re1 = r1.value;
  const m1 = regexFind(re1, "😀 a=12 b=34");
  console.log(
    `find=${r1.ok}|${regexPattern(re1)}|${regexTest(re1, "😀 a=12 b=34")}|${m1.matched}|${m1.text}|${m1.start}:${m1.end}|${m1.groups[1]}:${m1.groups[2]}`,
  );

  const all = regexFindAll(re1, "a=1 b=2 c=3", -1);
  const lim = regexFindAll(re1, "a=1 b=2 c=3", 2);
  const zero = regexFindAll(re1, "a=1 b=2 c=3", 0);
  console.log(`findall=${all.length}|${lim.length}|${zero.length}|${all[2].text}`);

  console.log(
    `replace=${regexReplace(re1, "a=1 b=2", "$2:${1}:$$")}|${regexReplaceAll(re1, "a=1 b=2", "$2:${1}")}`,
  );

  const rf = regexCompileWithFlags("^hello.world$", "ims");
  const rdup = regexCompileWithFlags("a", "ii");
  const rbad = regexCompile("(unclosed");
  console.log(
    `flags=${rf.ok}|${regexTest(rf.value, "xx\nHELLO\nWORLD")}|${rdup.ok}|${rbad.ok}`,
  );

  const rs = regexCompile(",\\s*");
  const spAll = regexSplit(rs.value, "x, y,  z", -1);
  const spLim = regexSplit(rs.value, "x, y,  z", 2);
  console.log(
    `split=${spAll.length}:${spAll[0]}/${spAll[1]}/${spAll[2]}|${spLim.length}:${spLim[1]}|${regexEscape("a.b+c(d)?")}`,
  );
}

run();
