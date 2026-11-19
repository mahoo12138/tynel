import { writeStdoutLine } from "@tynel/io";
import { argAt, argCount } from "@tynel/process";
import { exists, mkdirAll, readTextFile, removeAll, stat, writeTextFile } from "@tynel/fs";
import { join } from "@tynel/path";
import { monotonicMs, nowUnixMs, sleepMs } from "@tynel/time";
import { buildSummaryLines, statusTag, summaryAt, summaryCount } from "./format.ts";

function run(): void {
  const lines = buildSummaryLines("  report.md  ", "2026-11-19T09:00:00+08:00");
  for (let i = 0; i < summaryCount(lines); i++) {
    writeStdoutLine(summaryAt(lines, i));
  }

  const m1 = monotonicMs();
  sleepMs(2);
  const m2 = monotonicMs();
  const wallOk = nowUnixMs() > 1700000000000;
  writeStdoutLine("clock=" + statusTag(m1 >= 0 && m2 >= m1 && wallOk));

  if (argCount() > 0) {
    const dir = join(argAt(0), "stdlib-smoke");
    const file = join(dir, "note.txt");
    const mk = mkdirAll(dir);
    const wr = writeTextFile(file, "tynel-stdlib");
    const rd = readTextFile(file);
    const st = stat(file);
    const rm = removeAll(dir);
    const ex = exists(dir);
    const fsOk =
      mk.ok &&
      wr.ok &&
      rd.ok &&
      rd.value === "tynel-stdlib" &&
      st.ok &&
      st.value.isFile &&
      st.value.size === 12 &&
      rm.ok &&
      ex.ok &&
      !ex.value;
    writeStdoutLine("fs=" + statusTag(fsOk));
  } else {
    const missing = exists("/__tynel_nonexistent_smoke_check__");
    writeStdoutLine("fs=" + statusTag(missing.ok && !missing.value));
  }
}

run();
