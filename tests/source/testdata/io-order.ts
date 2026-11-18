import { writeStdout, writeStdoutLine, writeStderr as errWrite, writeStderrLine } from "@tynel/io";
import { argCount, exit } from "@tynel/process";

function traceText(tag: string, value: string): string {
  writeStdout(tag);
  return value;
}

function shadowExit(exit: number): number {
  return exit + 1;
}

function genericPrint<T>(x: T, label: string): T {
  writeStdout(label);
  return x;
}

const say = (msg: string): string => {
  writeStdoutLine(msg);
  return msg;
};

// 1. writeStdout 与 writeStdoutLine、console.log 的严格源码顺序交错
writeStdout("A");
writeStdout("-B:");
writeStdoutLine("C");
console.log("D");

// 2. 带副作用的参数在 io 调用前求值
writeStdoutLine(traceText("E:", "F"));

// 3. stderr 写入通道不混入 stdout，且保持有序调用
errWrite("stderr-check:");
writeStderrLine("ok");

// 4. argCount 在无参数运行时为 0，重名遮蔽、泛型与箭头包装正常
console.log(argCount());
console.log(shadowExit(41));
console.log(genericPrint(9, "G:"));
console.log(say("H").length);

// 5. trailing statement after exit is skipped cleanly when exit(0) runs
exit(0);
writeStdoutLine("UNREACHABLE");
