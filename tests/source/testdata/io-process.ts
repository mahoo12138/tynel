import { readStdinAll } from "@tynel/io";
import { args, getEnv, envKeys, cwd, exec } from "@tynel/process";
import { charCodeAt } from "@tynel/text";

function strLess(a: string, b: string): boolean {
  const n = a.length < b.length ? a.length : b.length;
  for (let i = 0; i < n; i++) {
    const ca = charCodeAt(a, i);
    const cb = charCodeAt(b, i);
    if (ca !== cb) {
      return ca < cb;
    }
  }
  return a.length < b.length;
}

function isSorted(xs: string[]): boolean {
  for (let i = 1; i < xs.length; i++) {
    if (!strLess(xs[i - 1], xs[i])) {
      return false;
    }
  }
  return true;
}

function run(): void {
  const noStrs: string[] = [];

  // 1. args() 隔离副本
  const a1 = args();
  const a2 = args();
  console.log(a1.length === 0 && a2.length === 0);

  // 2. envKeys() 严格去重升序 + getEnv 不存在的键返回 undefined
  const ks = envKeys();
  console.log(isSorted(ks));
  const missing = getEnv("TYNEL_DEFINITELY_UNSET_KEY_987654");
  console.log(missing === undefined);

  // 3. cwd() 返回非空路径
  const wd = cwd();
  console.log(wd.ok && wd.value.length > 0 && wd.error === "");

  // 4. 空 stdin 到达 EOF
  const emptyIn = readStdinAll();
  console.log(emptyIn.ok && emptyIn.eof && emptyIn.value === "" && emptyIn.error === "");

  // 5. exec 正常执行 + stdin 透传 + clearEnv 隔离环境
  const r1 = exec({
    program: "/bin/sh",
    args: ["-c", "read line; printf '%s|%s|%s' \"$A\" \"$B\" \"$line\""],
    cwd: "",
    env: ["A=hello", "B=世界"],
    clearEnv: true,
    stdin: "from-stdin\n",
    timeoutMs: 5000,
  });
  console.log(r1.ok);
  console.log(r1.exitCode);
  console.log(r1.stdout);
  console.log(r1.stderr === "" && !r1.timedOut);

  // 6. exec 非零退出码保留 stderr
  const r2 = exec({
    program: "/bin/sh",
    args: ["-c", "printf 'err-msg' >&2; exit 9"],
    cwd: "",
    env: noStrs,
    clearEnv: false,
    stdin: "",
    timeoutMs: 5000,
  });
  console.log(!r2.ok && r2.exitCode === 9 && r2.stderr === "err-msg" && !r2.timedOut);

  // 7. exec 超时终止
  const r3 = exec({
    program: "/bin/sleep",
    args: ["5"],
    cwd: "",
    env: noStrs,
    clearEnv: false,
    stdin: "",
    timeoutMs: 80,
  });
  console.log(!r3.ok && r3.timedOut && r3.exitCode === -1);

  // 8. exec 空命令名与非法 env 条目返回扁平错误
  const r4 = exec({
    program: "",
    args: noStrs,
    cwd: "",
    env: noStrs,
    clearEnv: false,
    stdin: "",
    timeoutMs: 0,
  });
  const r5 = exec({
    program: "/bin/echo",
    args: ["x"],
    cwd: "",
    env: ["NO_EQUALS_SIGN"],
    clearEnv: false,
    stdin: "",
    timeoutMs: 0,
  });
  console.log(!r4.ok && r4.errorMessage.length > 0);
  console.log(!r5.ok && r5.errorMessage.length > 0);
}

run();
