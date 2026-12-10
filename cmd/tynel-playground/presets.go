package main

type Preset struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Entry string            `json:"entry"`
	Files map[string]string `json:"files"`
}

var defaultPresets = []Preset{
	{
		ID:    "hello",
		Name:  "Hello World",
		Entry: "main.ts",
		Files: map[string]string{
			"main.ts": `function greet(name: string): string {
  return "Hello, " + name + "!";
}

console.log(greet("Tynel"));
`,
		},
	},
	{
		ID:    "stdin-echo",
		Name:  "交互式输入 (stdin)",
		Entry: "main.ts",
		Files: map[string]string{
			"main.ts": `import { readStdinLine, writeStdout, writeStdoutLine } from "@tynel/io";

function run(): void {
  writeStdout("请输入你的名字: ");
  const first = readStdinLine();
  if (!first.ok || first.eof) {
    writeStdoutLine("未收到输入");
    return;
  }
  writeStdoutLine("你好, " + first.value + "!");

  writeStdout("输入任意内容（输入 exit 退出）:\n> ");
  while (true) {
    const line = readStdinLine();
    if (!line.ok || line.eof || line.value === "exit") {
      writeStdoutLine("再见!");
      break;
    }
    writeStdoutLine("回显: " + line.value);
    writeStdout("> ");
  }
}

run();
`,
		},
	},
	{
		ID:    "multi-file",
		Name:  "多文件模块",
		Entry: "main.ts",
		Files: map[string]string{
			"main.ts": `import { formatSummary, sumRange } from "./math.ts";

function run(): void {
  const total = sumRange(1, 100);
  console.log(formatSummary(1, 100, total));
}

run();
`,
			"math.ts": `export function sumRange(from: number, to: number): number {
  let acc = 0;
  for (let i = from; i <= to; i++) {
    acc = acc + i;
  }
  return acc;
}

export function formatSummary(from: number, to: number, total: number): string {
  return ` + "`sum(${from}..${to}) = ${total}`" + `;
}
`,
		},
	},
	{
		ID:    "collatz",
		Name:  "Collatz 序列",
		Entry: "main.ts",
		Files: map[string]string{
			"main.ts": `function collatzSteps(n: number): number {
  let steps = 0;
  let cur = n;
  while (cur > 1) {
    if (cur % 2 === 0) {
      cur = cur / 2;
    } else {
      cur = cur * 3 + 1;
    }
    steps = steps + 1;
  }
  return steps;
}

function run(): void {
  const inputs = [7, 27, 97];
  for (let i = 0; i < inputs.length; i++) {
    const n = inputs[i];
    console.log(` + "`n = ${n}, steps = ${collatzSteps(n)}`" + `);
  }
}

run();
`,
		},
	},
	{
		ID:    "stdin-all",
		Name:  "读取全部输入 (EOF)",
		Entry: "main.ts",
		Files: map[string]string{
			"main.ts": `import { readStdinAll, writeStdoutLine } from "@tynel/io";

function run(): void {
  writeStdoutLine("请输入多行内容，完成后点击控制台右侧 EOF 按钮：");
  const res = readStdinAll();
  if (!res.ok) {
    writeStdoutLine("读取失败: " + res.error);
    return;
  }
  writeStdoutLine("--- 收到内容 ---");
  writeStdoutLine(res.value);
  console.log(` + "`总长度: ${res.value.length}`" + `);
}

run();
`,
		},
	},
}
