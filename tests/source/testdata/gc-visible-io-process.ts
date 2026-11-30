import { readStdinLine, readStdinBytes } from "@tynel/io";
import { bytesLen, bytesToHex } from "@tynel/bytes";
import { args, getEnv, envKeys, cwd, exec } from "@tynel/process";

function run(): void {
  let acc = 0;

  // 1. 逐行读取管道 stdin 直到遇到分隔行 "---"
  while (true) {
    const ln = readStdinLine();
    if (!ln.ok || ln.eof) {
      break;
    }
    if (ln.value === "---") {
      break;
    }
    acc += ln.value.length;
  }

  // 2. 读取剩余原始字节
  const rest = readStdinBytes();
  if (rest.ok && rest.eof) {
    acc += bytesLen(rest.value);
    if (bytesToHex(rest.value) === "616263") {
      acc += 100;
    }
  }

  // 3. 反复分配 args / envKeys / getEnv / cwd / exec 施压 GC
  for (let i = 0; i < 8; i++) {
    const a = args();
    acc += a.length;
    const ks = envKeys();
    if (ks.length > 0) {
      acc += 1;
    }
    const v = getEnv("TYNEL_GC_TEST_ENV");
    if (v !== undefined && v === "ok-val") {
      acc += 10;
    }
    const wd = cwd();
    if (wd.ok && wd.value.length > 0) {
      acc += 2;
    }
    const r = exec({
      program: "/bin/sh",
      args: ["-c", "printf 'xy'"],
      cwd: "",
      env: ["K=V"],
      clearEnv: true,
      stdin: "",
      timeoutMs: 5000,
    });
    if (r.ok && r.stdout === "xy") {
      acc += 5;
    }
  }

  console.log(acc);
}

run();
