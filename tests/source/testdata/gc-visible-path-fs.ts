import { argAt } from "@tynel/process";
import { join, parse, format, dirname, basename } from "@tynel/path";
import { mkdirAll, writeTextFile, readTextFile, stat, readDir, removeAll } from "@tynel/fs";

function runStress(): void {
  const root = argAt(0);
  const work = join(root, "gc-fs");
  const mk = mkdirAll(work);
  if (!mk.ok) {
    console.log(mk.code);
    return;
  }

  let acc = 0;
  for (let i = 0; i < 400; i++) {
    const p = join(work, "item-中文.txt");
    const parsed = parse(p);
    const rebuilt = format(parsed);
    acc += basename(rebuilt).length;
    if (dirname(rebuilt) === work) {
      acc += 1;
    }

    const ws = writeTextFile(rebuilt, "payload-中文😀");
    const rs = readTextFile(rebuilt);
    const st = stat(rebuilt);
    const dr = readDir(work);
    if (ws.ok && rs.ok && st.ok && dr.ok) {
      acc += rs.value.length + st.value.size + dr.value.length;
    }
  }

  const rm = removeAll(work);
  if (!rm.ok) {
    console.log(rm.code);
    return;
  }
  console.log(acc);
}

runStress();
