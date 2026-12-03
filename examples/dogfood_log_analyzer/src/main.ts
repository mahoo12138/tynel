import { readTextFile } from "@tynel/fs";
import { readStdinAll, writeStdoutLine } from "@tynel/io";
import { args } from "@tynel/process";
import { analyzeLogText, formatReportJson } from "./stats.ts";

function run(): void {
  const argv = args();
  let raw = "";
  if (argv.length > 0) {
    const res = readTextFile(argv[0]);
    if (!res.ok) {
      throw new Error(`failed to read log file (${res.code}): ${argv[0]}`);
    }
    raw = res.value;
  } else {
    const inp = readStdinAll();
    raw = inp.ok ? inp.value : "";
  }
  const summary = analyzeLogText(raw);
  writeStdoutLine(formatReportJson(summary));
}

run();
