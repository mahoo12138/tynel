package main

import (
	"fmt"
	"io"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

const usageText = `tynel 是 TypeScript 到原生二进制的编译器：主目标 darwin/arm64（Tier 1），并支持 linux/arm64、linux/amd64 与 windows/amd64 交叉构建（Tier 2）。

用法：
  tynel <命令> [参数]

用户命令：
  version                       显示程序、目标平台和配套工具身份
  init [目录] [--name <包名>]   初始化新的 Tynel 项目（tynel.json 与 src/main.ts）
  pkg lock|verify|list|cache [--root <目录>] [--json]
                                管理本地与归档包依赖、锁文件（tynel.lock）与缓存
  fmt [<file.ts|目录>...] [--check] [--diff] [--stdin] [--json]
                                按规范格式整理 TypeScript 源码，或校验格式一致性
  doc [<file|dir>...|--stdlib|@tynel/<mod>] [--root <目录>] [--format=markdown|json] [-o <路径>]
                                生成项目导出或内置标准库的 Markdown / JSON API 文档
  lsp [--root <目录>]           启动 stdio JSON-RPC 2.0（LSP 3.17）语言服务器
  test [<file.ts|目录>...] [--root <目录>] [--filter <模式>] [--timeout <时长>] [--fail-fast] [--json]
                                编译并在独立子进程中运行 *.test.ts 原生测试用例
  debug inspect|lines|stack|dap ...
                                检查原生产物 DWARF/符号、还原调用栈或启动 DAP 调试服务
  profile <file.pprof> [--sample <类型>] [--top <N>] [--binary <产物>] [--user-only] [--lines] [--json]
                                解码 .pprof 性能分析文件并归因到 Tynel 函数与源码行
  check [<file.ts>] [--root <目录>] [--json]
                                检查类型与原生能力，验证 NIR，不生成机器码
  build [<file.ts>] -o <路径> [--root <目录>] [--target <平台>] [--debug] [--profile=cpu|mem]
                                编译成原生程序，不运行
  run [<file.ts>] [--root <目录>] [--target <平台>] [--debug] [--profile=cpu|mem] [--profile-out <路径>] [-- <程序参数...>]
                                编译并运行本次产物；-- 之后的参数透传给程序

开发与调试命令（不属于用户构建流程）：
  dump abi                      输出 ABI 布局快照（JSON）
  dump natives                  输出 Native ABI 绑定契约（JSON）
  dump stdlib                   输出内置标准库版本与模块清单（JSON）
  dump targets                  输出 Tier 1 / Tier 2 分级跨平台目标矩阵（JSON）
  dump toolchain                输出工具链版本、补丁集与运行时快照（JSON）
  dump facts|nir|graph|modules|init <file.ts> [--root <目录>]
                                输出事实、NIR、依赖图、符号表或初始化计划（JSON）
  build-ir <NIR> -o <路径> [--target <平台>]
                                从固定 NIR 回放，不读 TypeScript
  toolchain                     显示锁定工具链和各工具的实际路径
  toolchain which <名>          只解析一个工具，输出绝对路径
  help [命令]                   显示总体帮助或单个命令说明

路径与诊断：
  源文件相对 --root 解释；省略 --root 时使用编译器检出根。
  构建输出和 build-ir 的输入、输出相对当前工作目录解释。
  --target 省略时使用锁文件的主目标；build / build-ir 支持 Tier 1（darwin/arm64）与 Tier 2
  （linux/arm64、linux/amd64、windows/amd64），run 仅支持宿主可运行目标（darwin/arm64）。
  --diagnostics=json 把失败写成 JSON 信封到标准错误，并隐藏进度日志；
  默认为 human。选项可以放在命令前后；程序自己的标准输出和标准错误不变。

退出状态：
  0  成功
  1  源码错误
  2  用法错误
  3  能力限制
  4  环境缺失
  5  内部故障

run 的退出状态是被运行程序的状态；编译失败时仍用 1–5。
`

var topicHelp = map[string]string{
	"init": `tynel init [目录] [--name <包名>]

在指定目录初始化最小可运行的 Tynel 项目，写出 tynel.json（schemaVersion 1）与
src/main.ts。省略目录时使用当前工作目录；省略 --name 时按目录名推导合法包名。
若目标目录已存在 tynel.json，拒绝覆写并以环境错误退出 4。

退出状态：用法错误 2，环境错误或已存在 4，成功 0。
`,
	"pkg": `tynel pkg lock [--root <目录>] [--json]
tynel pkg verify [--root <目录>] [--json]
tynel pkg list [--root <目录>] [--json]
tynel pkg cache [list|verify|prune] [--root <目录>] [--json]

管理 Tynel 原生项目清单（tynel.json）声明的本地路径（path）与归档（archive）依赖、
供应链锁文件（tynel.lock）与内容寻址缓存（.work/pkg/）。不兼容 npm、package.json
或 node_modules。

退出状态：清单或依赖语义错误 1，用法错误 2，npm 不支持 3，锁/摘要/环境错误 4，成功 0。
`,
	"fmt": `tynel fmt [<file.ts|目录>...] [--check] [--diff] [--stdin] [--json]

按 Tynel 规范（2 空格缩进、LF 换行、保留注释与字面量）确定性格式化 TypeScript 源文件。
目录参数会递归发现普通 .ts 文件（自动跳过 .d.ts、.git、.work、out、bin 与 node_modules）；
在含 tynel.json 的项目目录内可省略路径直接格式化整个项目。

参数：
  --check   仅检查是否符合规范，不改写磁盘；存在未格式化文件或语法错误时退出 1。
  --diff    输出统一差异（Unified Diff），不改写磁盘；可与 --check 组合用于 CI 门禁。
  --stdin   从标准输入读取源码并将格式化结果写到标准输出，不接受路径参数。
  --json    输出结构化 JSON 摘要（不能与不带 --check 的 --stdin 同时使用）。

任一目标文件存在语法错误时整批拒绝改写磁盘并输出行列诊断。

退出状态：语法错误或 --check 发现未规范文件 1，用法错误 2，环境错误 4，成功 0。
`,
	"doc": `tynel doc [<file|dir>...|--stdlib|@tynel/<mod>] [--root <目录>] [--format=markdown|json] [-o <路径>]

从源码 JSDoc（/** ... */）与前端导出事实、或内置标准库契约（compiler/stdlib +
compiler/natives）生成确定性 Markdown 或 JSON API 参考文档。

模式：
  --stdlib         输出全部 17 个内置 @tynel/* 标准库模块文档（含 Native ABI 副作用与目标支持）。
  @tynel/<mod>     输出单个内置标准库模块文档（如 @tynel/math、@tynel/test）。
  <file|dir>...    解析指定的 .ts 文件或递归目录（自动跳过 .d.ts 与 *.test.ts）；
                   在含 tynel.json 的项目目录内或配合 --root 可省略路径。

参数：
  --root <目录>    指定用户项目根；省略时自动向上定位 tynel.json。
  --format <格式>  输出格式，取 markdown（默认）或 json。
  -o <路径>        将生成结果原子写入指定文件；源码存在语法或类型错误时不写出任何文件。

退出状态：源码/类型错误或未知标准库模块 1，用法错误 2，环境/锁错误 4，成功 0。
`,
	"lsp": `tynel lsp [--root <目录>]

启动标准输入/输出（Content-Length 帧）LSP 3.17 语言服务器，提供未保存缓冲区实时
诊断（合并 TypeScript、原生能力与跨模块检查）、悬停提示（hover）、跳转定义（definition）、
引用查找（references）、文档符号（documentSymbol）、补全（completion）、安全重命名
（prepareRename / rename）以及与 tynel fmt 一致的文档格式化（formatting）。

参数：
  --root <目录>  默认工作区目录；省略时按客户端 initialize 根目录或向上定位 tynel.json。

退出状态：经 shutdown 后收到 exit 通知退出 0；未执行 shutdown 直接 exit 退出 1；
参数错误 2，环境缺失 4。
`,
	"test": `tynel test [<file.ts|目录>...] [--root <目录>] [--filter <模式>] [--timeout <时长>] [--fail-fast] [--json]

发现并原生编译 *.test.ts 测试文件（支持内置 @tynel/test 断言模块与 tynel.json 包依赖），
按内容身份缓存测试套件二进制，并在受控独立子进程中逐个运行导出的无参 void 测试函数
（export function test*(): void）。

参数：
  --root <目录>     指定项目根；省略时自动向上定位 tynel.json。
  --filter <模式>   按子串过滤 <文件>::<函数名>、<文件> 或 <函数名>。
  --timeout <时长>  单用例超时上限（默认 30s，如 200ms、5s）。
  --fail-fast       遇到首个编译错误或用例失败后立即停止。
  --json            输出结构化 JSON 测试报告。

退出状态：全部通过 0，编译错误或任一用例失败/超时 1，参数/空匹配错误 2，环境/锁错误 4。
`,
	"check": `tynel check [<file.ts>] [--root <目录>] [--json]

读取一份 TypeScript 源文件，先做类型检查，再判断它是否落在原生子集内，
最后降低并验证 NIR。它不生成机器码，也不检查后端工具是否可用：check 通过
只说明这份程序可以进入后端，不保证 SDK 或修改版编译器已就绪。

参数：
  <file.ts>      入口源文件；相对 --root 解释。
  --root <目录>  项目根。省略时使用编译器检出根，而不是当前工作目录。
  --json         把完整结果写到标准输出；诊断、能力结论和摘要都在同一份
                 JSON 里，此时标准错误为空。选项也可以写成 --root=<目录>。

默认把诊断写到标准错误，成功时在标准输出打一行摘要。check 不接受 -o 和
--target：它不生成机器码，目标只影响 build、run 和 build-ir。

退出状态：源码错误 1，用法错误 2，能力限制 3，环境缺失 4，通过 0。
`,
	"build": `tynel build <file.ts> -o <路径> [--root <目录>] [--target <平台>] [--debug] [--profile=cpu|mem]

从 TypeScript 源文件生成原生程序。流程是检查、能力判断、降低、验证、调用
修改版 Go 编译器，最后发布产物；构建成功也不运行程序。

参数：
  <file.ts>          入口源文件；相对 --root 解释。
  -o <路径>          必填。相对当前工作目录解释，不会写到项目根下；也可以写成
                     -o=<路径>。构建记录写在 <产物>.build.json。
  --root <目录>      项目根。省略时使用编译器检出根。
  --target <平台>    默认使用锁文件的主目标。支持 Tier 1（darwin/arm64）与 Tier 2 交叉目标
                     （linux/arm64、linux/amd64、windows/amd64）；未登记目标以能力限制退出 3。
  --debug            启用受控调试构建（-gcflags=all=-N -l），禁用内联/优化并
                     保留完整 DWARF、形参与局部变量信息。
  --profile <模式>   按需链接隔离性能采样（cpu 或 mem）；默认构建零采样开销。

产物和记录先写到目标目录的临时文件，再经待定标记、旧文件备份和哈希复核
发布；失败会回滚。同一输出同时只允许一个构建，第二个构建退出 4。构建失败
不会覆盖已有的产物和记录。
首次运行会按需构建前端宿主，进度写在标准错误，不混入标准输出。

退出状态：源码错误 1，用法错误 2，能力限制 3，环境缺失 4，内部故障 5。
`,
	"run": `tynel run <file.ts> [--root <目录>] [--target <平台>] [--debug] [--profile=cpu|mem] [--profile-out <路径>] [-- <程序参数...>]

编译并立即运行本次产物，产物固定放在编译器检出目录的 .work/run/app。
它不执行任何先前存在的文件：构建失败就直接返回，即使目标位置留着上一次
的产物也不会被运行。

参数：
  <file.ts>               入口源文件；相对 --root 解释。
  --root <目录>           项目根。省略时使用编译器检出根。
  --target <平台>         默认使用锁文件的主目标（darwin/arm64）；请求 Tier 2 非宿主目标
                          以 target.not-host-runnable 退出 3。run 不接受 -o，产物路径固定。
  --debug                 启用受控调试构建（-gcflags=all=-N -l）。
  --profile <模式>        启用受控 CPU/内存采样（cpu 或 mem）。
  --profile-out <路径>    指定采样落盘路径（注入 TYNEL_PROFILE_OUT）；必须配合 --profile。
  -- <参数...>            终止 tynel 自身选项解析，后续参数原样传给被运行程序（os.Args[1:]）。

程序的标准输出与标准错误直接连到当前终端。程序退出状态原样作为本命令的
退出状态；编译失败时仍用 1–5 这几类。

退出状态：编译失败时 1–5；程序启动后原样传出它的状态。
`,
	"debug": `tynel debug inspect <产物> [--all] [--require-debug] [--debugger <路径>] [--json]
tynel debug lines <产物> [--file <路径>] [--all] [--json]
tynel debug stack <产物> [<pc|symbol+off>...] [--input <文件>] [--base <hex>] [--json]
tynel debug dap [--debugger <路径>]

基于可执行文件（Mach-O / ELF / PE）与 DWARF 调试段检查 Tynel 编译产物、
查看指令地址与 .ts 源码行映射、还原崩溃堆栈，或启动 Content-Length stdio DAP 服务。

退出状态：损坏/无 DWARF/非调试构建 1，用法错误 2，文件/调试器缺失 4，成功 0。
`,
	"profile": `tynel profile <file.pprof> [--sample <类型>] [--top <N>] [--binary <产物>] [--user-only] [--lines] [--json]

以纯 Go 解码 gzip/protobuf 标准 .pprof 性能分析文件，并将 CPU 与内存热点
按 Flat / Cum 归因到 Tynel 函数及 .ts 源码行（区分 user / runtime / go-runtime）。

参数：
  --sample <类型>   选择样本度量（如 cpu、alloc_space、alloc_objects、inuse_space）。
  --top <N>         最多输出前 N 条热点（默认 20）。
  --binary <产物>   可选；补充使用对应产物 DWARF 解析缺少源码行号的样本地址。
  --user-only       仅展示 Tynel 用户代码热点。
  --lines           输出逐 .ts 源码行热点排行（默认输出函数榜与行热点摘要）。
  --json            输出结构化 JSON 性能分析报告。

退出状态：畸形 .pprof 或未知样本类型 1，用法错误 2，文件不可读 4，成功 0。
`,
	"dump": `tynel dump abi
       tynel dump natives
       tynel dump stdlib
       tynel dump targets
       tynel dump toolchain
       tynel dump facts|nir|graph|modules|init <file.ts> [--root <目录>]

输出 ABI 布局快照、Native ABI 绑定表、内置标准库清单、分级目标矩阵、工具链身份快照（tynel-toolchain/1）、
前端事实、降低后的 NIR、依赖图、模块符号表或初始化计划，只有 JSON，没有进度日志。
dump abi、natives、stdlib、targets 与 toolchain 不需要源文件；其他主题在源码有错时退出 1，
超出原生子集时退出 3，两种情况都不输出 JSON。dump 是调试接口，不生成机器码，也不接受 -o、--json 或 --target。

参数：
  <内容名>       abi、natives、stdlib、targets、toolchain、facts、nir、graph、modules 或 init，必须写在源文件前面。
  <file.ts>      入口源文件；相对 --root 解释。dump abi、natives、stdlib、targets 与 toolchain 不使用它。
  --root <目录>  项目根。省略时使用编译器检出根。

退出状态：源码错误 1，用法错误 2，能力限制 3，环境缺失 4，内部故障 5。
`,
	"version": `tynel version

显示程序版本、编译时记录的提交、目标平台、工具链版本（tynel-toolchain/1）、
锁定的 Go 与 TypeScript 前端身份，以及工具链准备状态。Go 和前端身份来自
tools/toolchain/go.lock.json，构筑模式来自 .work/bridge/stamp.json，
准备状态来自 .work/toolchain/toolchain.json；文件缺失时如实标注，不猜造身份。

version 不接受参数。不在项目目录内运行时仍输出程序版本，但把目标平台标为
未知并以 0 退出；需要项目的命令按环境缺失以 4 退出。
`,
	"help": `tynel help [命令]

不带参数时输出总体用法。带命令名时输出该命令的参数、路径和退出说明；
未知命令名按用法错误退出。可用主题为 version、init、pkg、fmt、doc、lsp、test、
debug、profile、check、build、run、dump、build-ir、toolchain 和 help。
`,
	"build-ir": `tynel build-ir <NIR> -o <路径> [--target <平台>] [--debug] [--profile=cpu|mem]

读取一份 NIR 文件，用修改版 Go 编译器编成原生程序。构建前先解码并验证
NIR；产物先写到目标目录的临时文件，成功后才改名发布，失败不会覆盖已有
的产物。构建本身不运行程序。

build-ir 是开发调试接口，不读 TypeScript，也不接受 --root：输入和输出
相对当前工作目录解释，工具链根由编译器自动定位。成功后在产物旁边写一份
<产物>.build.json，记录输入、工具和输出的哈希。

参数：
  <NIR>          一份 JSON 格式的 NIR 文件。
  -o <路径>      必填；也可以写成 -o=<路径>。
  --target <平台>
                 默认使用锁文件的主目标；支持 Tier 1（darwin/arm64）与 Tier 2 交叉目标
                 （linux/arm64、linux/amd64、windows/amd64）。

退出状态：坏 NIR 或源码类别错误 1，用法错误 2，能力限制 3，环境缺失 4，
内部故障 5。
`,
	"toolchain": `tynel toolchain
tynel toolchain which <名>

第一条命令读取 tools/toolchain/go.lock.json 与 .work/toolchain/toolchain.json，
列出工具链版本（tynel-toolchain/1）、SDK 目录、go/compile/link/asm 以及 Fork
编译器与编译型 toolexec 的实际路径，并确认每个工具都能解析。
第二条命令只解析一个工具，可用名称为 go、compile、link、asm。

两条命令都只做检查，不修改工具链；准备工具链请用 ./tools/toolchain/prep。
`,
}

func writeUsage(w io.Writer) {
	fmt.Fprint(w, usageText)
}

func (a *app) help(args []string) error {
	if len(args) == 0 {
		writeUsage(a.stdout)
		return nil
	}
	if len(args) > 1 {
		return diagnostic.New(diagnostic.Usage, "cli.unexpected-argument", "help 只接受一个命令名：%q", args[1])
	}
	text, ok := topicHelp[args[0]]
	if !ok {
		return diagnostic.New(diagnostic.Usage, "cli.unknown-topic", "没有 %q 的帮助；用 tynel help 查看命令列表", args[0])
	}
	fmt.Fprint(a.stdout, text)
	return nil
}
