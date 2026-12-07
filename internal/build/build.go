// Package build 编排一次「NIR 到原生程序」的构建。
//
// 它固定一次输入快照，通过 compiler/backend.Backend 接口委托原生代码生成与
// 链接后端，把构建产物先写到目标目录的临时文件，成功后才改名发布；失败时
// 不覆盖已有的成功产物。构建本身不运行用户程序，也不直接耦合 Go -toolexec
// 或环境变量细节。
package build

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
	"github.com/Mahoo12138/tynel/internal/backend/gofork"
	"github.com/Mahoo12138/tynel/internal/release"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

// SnapshotDir 是构建输入的 NIR 内容寻址快照目录。
const SnapshotDir = ".work/build/snapshots"

// Options 是一次构建的输入。
//
// Input 与 InputData 二选一：前者读文件，后者直接用内存里的 NIR 字节。从
// TypeScript 构建时降低结果在内存里，没必要先落一份用户可见的文件；快照仍会
// 写到 .work 下，后端读的始终是快照。
type Options struct {
	Root        string          // 构建根：工具链、支持目录和快照都在它下面
	ProjectRoot string          // 源码根；Files 与 Source.Path 相对它，默认等于 Root
	Target      string          // 可选：目标 GOOS/GOARCH；为空时使用后端准备的默认目标
	Input       string          // NIR 文件
	InputData   []byte          // 内存中的 NIR；非空时忽略 Input
	Output      string          // 产物路径
	Source      *Source         // 可选：源码身份，写进构建记录
	Entry       string          // 可选：入口在项目内的相对路径，写进构建身份
	LockSHA256  string          // 可选：tynel.lock 内容哈希，写进构建身份 v4
	GraphHash   string          // 可选：依赖图内容哈希；给 Files 时必须同时给出
	Files       []File          // 可选：入口与全部类型/值依赖的身份；从 NIR 构建时没有
	Debug       bool            // 是否启用受控调试构建（-gcflags=all=-N -l）
	Profile     string          // 可选性能采样模式（"" | "cpu" | "mem"）
	Context     context.Context // 可选：取消后停止后端，未发布的临时文件会被清理
	BackendName string          // 可选：按名称选择注册后端（如 "gofork" 或 "c99"），为空时读取 TYNEL_BACKEND
	Backend     backend.Backend // 可选：原生后端实现；为空时默认使用 internal/backend/gofork
}

// Source 是产生这份 NIR 的源码。从 NIR 文件构建时没有这一项。
type Source struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

// Record 是构建记录，成功后写到 <产物>.build.json。
type Record struct {
	SchemaVersion  int      `json:"schemaVersion"`
	StartedAt      string   `json:"startedAt"`
	DurationMillis int64    `json:"durationMillis"`
	Source         *Source  `json:"source,omitempty"`
	GraphHash      string   `json:"graphHash,omitempty"`
	Identity       Identity `json:"identity"`
	Input          struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
		Bytes  int    `json:"bytes"`
	} `json:"input"`
	Toolchain struct {
		ToolchainVersion string `json:"toolchainVersion"`
		BuildMode        string `json:"buildMode"`
		Version          string `json:"version"`
		Target           string `json:"target"`
		PatchSetSHA256   string `json:"patchSetSha256"`
		RuntimeSHA256    string `json:"runtimeSha256"`
	} `json:"toolchain"`
	RuntimeABI string `json:"runtimeABI"`
	NativeABI  string `json:"nativeABI,omitempty"`
	Tools      struct {
		Go             string `json:"go"`
		Compiler       string `json:"compiler"`
		CompilerSHA256 string `json:"compilerSHA256"`
		Link           string `json:"link"`
		Asm            string `json:"asm"`
		Toolexec       string `json:"toolexec"`
		BuildTag       string `json:"buildTag"`
		Snapshot       string `json:"snapshot"`
	} `json:"tools"`
	Output struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
		Bytes  int64  `json:"bytes"`
	} `json:"output"`
}

// Run 执行一次构建。失败时返回诊断，且不改动目标位置已有的文件。
func Run(opts Options, runner toolchain.Runner) (*Record, error) {
	started := time.Now()
	if opts.Root == "" || opts.Output == "" || (len(opts.InputData) == 0 && opts.Input == "") {
		return nil, diagnostic.New(diagnostic.Usage, "build.missing-argument", "构建需要项目根、NIR 输入和输出路径")
	}
	if err := backend.ValidateProfile(opts.Profile); err != nil {
		return nil, err
	}
	if err := checkContext(opts.Context); err != nil {
		return nil, err
	}
	// 发行目录带清单时先复核内容。清单只登记运行所需文件，构建产生的
	// 快照和输出不属于发行内容。
	if err := release.VerifyIfSealed(opts.Root); err != nil {
		return nil, err
	}

	// 1. 输入快照：一次读入，后续都用这份字节，构建期间改源文件不影响本次结果。
	data := opts.InputData
	inputPath := opts.Input
	if len(data) == 0 {
		read, err := os.ReadFile(opts.Input)
		if err != nil {
			return nil, diagnostic.New(diagnostic.Environment, "build.input-unreadable", "读取 NIR %s 失败", opts.Input).WithDetail(err.Error())
		}
		data = read
	}
	inputSHA := sha256Hex(data)
	module, err := nir.DecodeBytes(data, nir.DefaultLimits())
	if err != nil {
		return nil, err
	}
	if err := nir.Verify(module); err != nil {
		return nil, err
	}
	// 迁移过的 NIR 要以当前版本落盘：后端只读当前 schema，不能把旧字节
	// 原样交给它。当前版本则保持原始字节，避免手写 NIR 的格式被重排。
	if module.OriginalSchemaVersion != nir.SchemaVersion {
		data, err = nir.EncodeBytes(module)
		if err != nil {
			return nil, err
		}
		inputSHA = sha256Hex(data)
	}

	// 2. 显式注册内置原生后端并准备选定后端：校验工具链、戳记、运行时与工具路由。
	registerBuiltinBackends()
	be := opts.Backend
	backendABI := abi.VersionString()
	var caps backend.Capabilities
	var hasCaps bool
	if be == nil {
		name := opts.BackendName
		if name == "" {
			name = os.Getenv("TYNEL_BACKEND")
		}
		if name == "" || name == backend.DefaultBackend {
			be = gofork.New(runner)
			caps, hasCaps = backend.Describe(be.Name())
		} else {
			be, caps, err = backend.Create(name)
			if err != nil {
				return nil, err
			}
			hasCaps = true
			if caps.ABIVersion != "" {
				backendABI = caps.ABIVersion
			}
		}
	} else if c, ok := backend.Describe(be.Name()); ok {
		caps = c
		hasCaps = true
		if caps.ABIVersion != "" {
			backendABI = caps.ABIVersion
		}
	}
	// 构建前置能力校验：先校验后端理论目标集合与 NIR 特性支持矩阵，
	// 避免为不支持的目标或 NIR 操作执行昂贵的 Prepare 或半途触发编译器报错。
	if opts.Target != "" && hasCaps && len(caps.Targets) > 0 {
		if err := backend.ValidateTarget(be.Name(), opts.Target, caps.Targets); err != nil {
			return nil, err
		}
	}
	if hasCaps && caps.Features != nil {
		if err := checkNIRSupport(be.Name(), caps.Features, module); err != nil {
			return nil, err
		}
	}
	prepared, err := be.Prepare(opts.Root)
	if err != nil {
		return nil, err
	}
	target := opts.Target
	if target == "" {
		target = prepared.Config.Target
	}
	// 工具链实际可用目标校验：禁止使用宿主编译器静默编译非宿主目标导致产物与构建记录不一致。
	if target != "" && len(prepared.AvailableTargets) > 0 {
		if err := backend.ValidateTarget(be.Name(), target, prepared.AvailableTargets); err != nil {
			return nil, err
		}
	}

	// 3. 构建身份：入口、全部依赖、NIR、配置和工具内容必须一起成立。
	// Files 为空表示这是一次 NIR 回放；有 Files 时必须有同一张图的聚合哈希。
	if len(opts.Files) == 0 && opts.GraphHash != "" {
		return nil, diagnostic.New(diagnostic.Internal, "build.identity-mismatch", "有依赖图哈希但没有逐文件身份")
	}
	if len(opts.Files) > 0 {
		if opts.GraphHash == "" {
			return nil, diagnostic.New(diagnostic.Internal, "build.identity-mismatch", "有逐文件身份但没有依赖图哈希")
		}
		if opts.Source == nil {
			return nil, diagnostic.New(diagnostic.Internal, "build.identity-mismatch", "有依赖文件但没有入口身份")
		}
	}
	projectRoot := opts.ProjectRoot
	if projectRoot == "" {
		projectRoot = opts.Root
	}
	files, err := normalizeFiles(opts.Files)
	if err != nil {
		return nil, err
	}
	if err := verifyFiles(projectRoot, files); err != nil {
		return nil, err
	}
	if err := checkGraphIdentity(files, opts.GraphHash); err != nil {
		return nil, err
	}
	entry := opts.Entry
	if entry == "" && opts.Source != nil {
		entry = opts.Source.Path
	}
	if len(files) > 0 {
		if opts.Source == nil || filepath.ToSlash(opts.Source.Path) != filepath.ToSlash(entry) {
			return nil, diagnostic.New(diagnostic.Internal, "build.identity-mismatch",
				"入口身份 %q 与源码记录不一致", entry)
		}
		found := false
		for _, file := range files {
			if file.Path == entry {
				found = true
				if file.SHA256 != opts.Source.SHA256 {
					return nil, diagnostic.New(diagnostic.Internal, "build.identity-mismatch",
						"入口 %s 的内容哈希与依赖图不一致", file.Path)
				}
			}
		}
		if !found {
			return nil, diagnostic.New(diagnostic.Internal, "build.identity-mismatch",
				"入口 %s 不在依赖文件列表里", entry)
		}
	}
	identity, err := newIdentity(entry, opts.LockSHA256, files, inputSHA, Config{
		Target:     target,
		SupportDir: prepared.Config.SupportDir,
		CGOEnabled: prepared.Config.CGOEnabled,
		Debug:      opts.Debug,
		Profile:    opts.Profile,
	}, Toolchain{
		ToolchainVersion: prepared.Toolchain.ToolchainVersion,
		BuildMode:        prepared.Toolchain.BuildMode,
		GoVersion:        prepared.Toolchain.UpstreamGo,
		PatchSetSHA256:   prepared.Toolchain.PatchSetSHA256,
		RuntimeSHA256:    prepared.Toolchain.RuntimeSHA256,
		GoSHA256:         prepared.Toolchain.GoSHA256,
		CompilerSHA256:   prepared.Toolchain.CompilerSHA256,
		ToolexecSHA256:   prepared.Toolchain.ToolexecSHA256,
		SupportSHA256:    prepared.Toolchain.SupportSHA256,
		StdlibSHA256:     stdlib.Digest(),
	})
	if err != nil {
		return nil, err
	}

	// 4. 快照落盘：后端读的是这份文件，不是用户路径。
	snapshotDir := filepath.Join(opts.Root, filepath.FromSlash(SnapshotDir))
	if err := os.MkdirAll(snapshotDir, 0o755); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "build.snapshot-failed", "无法创建快照目录").WithDetail(err.Error())
	}
	snapshot := filepath.Join(snapshotDir, inputSHA+".nir.json")
	if err := ensureSnapshot(snapshot, data, inputSHA); err != nil {
		return nil, err
	}
	if inputPath == "" {
		// 内存里的 NIR 没有用户可见的文件路径；记录里写实际被编译的快照，
		// 而不是一个不存在的名字。
		inputPath = snapshot
	}

	// 5. 输出先写到同目录临时文件。输出路径按调用时的工作目录解析；
	// 临时路径必须是绝对的，因为后端可能切换工作目录，相对路径会落到错误位置。
	output, err := filepath.Abs(opts.Output)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "build.output-unwritable", "无法解析输出路径 %s", opts.Output).WithDetail(err.Error())
	}
	outDir := filepath.Dir(output)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "build.output-unwritable", "无法创建输出目录 %s", outDir).WithDetail(err.Error())
	}
	// filepath.Abs 不解析目录符号链接：/project/dist/app 与
	// /project/output-link/app（output-link -> dist）字符串不同，却指向同一个
	// 目录项。创建目录后解析真实路径，锁键、临时文件、备份和发布目标都统一
	// 用这条规范路径，同一目标才能互斥，回滚也才不会误删另一个进程的产物。
	realDir, err := filepath.EvalSymlinks(outDir)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "build.output-unwritable", "无法解析输出目录 %s", outDir).WithDetail(err.Error())
	}
	outDir = realDir
	output = filepath.Join(realDir, filepath.Base(output))
	// 同一输出同时只允许一个构建。锁覆盖临时文件、发布和恢复；第二个构建
	// 立即被拒绝，而不是两个进程互相覆盖产物或记录。
	lock, err := acquireOutputLock(output)
	if err != nil {
		return nil, err
	}
	defer lock.release()
	pub := newPublication(output)
	if err := pub.recover(); err != nil {
		return nil, err
	}
	tmpFile, err := os.CreateTemp(outDir, ".tynel-build-*")
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "build.output-unwritable", "无法在 %s 创建临时文件", outDir).WithDetail(err.Error())
	}
	tmpPath := tmpFile.Name()
	if err := tmpFile.Close(); err != nil {
		os.Remove(tmpPath)
		return nil, diagnostic.New(diagnostic.Environment, "build.output-unwritable", "无法关闭临时文件 %s", tmpPath).WithDetail(err.Error())
	}
	os.Remove(tmpPath)

	// 6. 调用抽象后端执行原生代码生成与链接。
	if err := checkContext(opts.Context); err != nil {
		os.Remove(tmpPath)
		return nil, err
	}
	result, err := be.Build(opts.Context, prepared, backend.Request{
		Root:           opts.Root,
		Target:         target,
		SnapshotPath:   snapshot,
		OutputPath:     tmpPath,
		ArtifactSHA256: identity.ArtifactSHA256,
		Debug:          opts.Debug,
		Profile:        opts.Profile,
	})
	if err != nil {
		os.Remove(tmpPath)
		return nil, err
	}
	if err := checkContext(opts.Context); err != nil {
		os.Remove(tmpPath)
		return nil, err
	}

	// 7. 发布前复核 NIR 快照与后端关键输入没有被替换。
	if err := verifyPostBuildSnapshot(snapshot, inputSHA); err != nil {
		os.Remove(tmpPath)
		return nil, err
	}
	if err := be.VerifyPostBuild(prepared); err != nil {
		os.Remove(tmpPath)
		return nil, err
	}

	// 8. 产物和记录都先落成临时文件，再作为一个发布事务换到目标位置。
	if err := checkContext(opts.Context); err != nil {
		os.Remove(tmpPath)
		return nil, err
	}
	info, err := os.Stat(tmpPath)
	if err != nil {
		os.Remove(tmpPath)
		return nil, diagnostic.New(diagnostic.Internal, "build.no-output", "构建报告成功但没有产出文件").WithDetail(err.Error())
	}
	outputSHA, err := hashFile(tmpPath)
	if err != nil {
		os.Remove(tmpPath)
		return nil, diagnostic.New(diagnostic.Environment, "build.output-unreadable", "无法读取构建产物").WithDetail(err.Error())
	}
	if err := syncFile(tmpPath); err != nil {
		os.Remove(tmpPath)
		return nil, diagnostic.New(diagnostic.Environment, "build.output-unreadable", "无法刷新构建产物 %s", tmpPath).WithDetail(err.Error())
	}

	// 9. 构建记录。
	routes := prepared.Routes
	if result != nil && result.Routes != (backend.ToolRoutes{}) {
		routes = result.Routes
	}
	buildTag := ""
	if result != nil {
		buildTag = result.BuildTag
	}
	record := &Record{SchemaVersion: 1, StartedAt: started.Format(time.RFC3339)}
	record.DurationMillis = time.Since(started).Milliseconds()
	record.Source = opts.Source
	record.GraphHash = opts.GraphHash
	record.Identity = identity
	record.Input.Path = inputPath
	record.Input.SHA256 = inputSHA
	record.Input.Bytes = len(data)
	record.Toolchain.ToolchainVersion = prepared.Toolchain.ToolchainVersion
	record.Toolchain.BuildMode = prepared.Toolchain.BuildMode
	record.Toolchain.Version = prepared.Toolchain.UpstreamGo
	record.Toolchain.Target = target
	record.Toolchain.PatchSetSHA256 = prepared.Toolchain.PatchSetSHA256
	record.Toolchain.RuntimeSHA256 = prepared.Toolchain.RuntimeSHA256
	record.RuntimeABI = backendABI
	record.NativeABI = natives.VersionString()
	record.Tools.Go = routes.Go
	record.Tools.Compiler = routes.Compile
	record.Tools.CompilerSHA256 = prepared.Toolchain.CompilerSHA256
	record.Tools.Link = routes.Link
	record.Tools.Asm = routes.Asm
	record.Tools.Toolexec = routes.Toolexec
	record.Tools.BuildTag = buildTag
	record.Tools.Snapshot = snapshot
	record.Output.Path = opts.Output
	record.Output.SHA256 = outputSHA
	record.Output.Bytes = info.Size()
	stagedRecord, err := stageRecord(RecordPath(output), record)
	if err != nil {
		os.Remove(tmpPath)
		return nil, err
	}
	pub.stagedOutput = tmpPath
	pub.stagedRecord = stagedRecord
	if err := pub.commit(); err != nil {
		os.Remove(tmpPath)
		os.Remove(stagedRecord)
		return nil, err
	}
	return record, nil
}

// checkContext 把取消转换成环境类诊断，避免把它误报成源码或工具故障。
func checkContext(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return diagnostic.New(diagnostic.Environment, "build.canceled", "构建已取消").
			WithStage(diagnostic.StageBuild).
			WithDetail(err.Error())
	}
	return nil
}

// RecordPath 返回某个产物对应的构建记录路径。
func RecordPath(output string) string { return output + ".build.json" }

func hashFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return sha256Hex(data), nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func checkNIRSupport(backendName string, matrix *backend.FeatureMatrix, mod *nir.Module) error {
	if matrix == nil || mod == nil {
		return nil
	}
	for _, td := range mod.Types {
		if !matrix.Supports(matrix.TypeKinds, td.Kind) {
			return backend.UnsupportedTypeDiagnostic(backendName, td.Kind, td.ID, td.Name)
		}
	}
	for i := range mod.Functions {
		fn := &mod.Functions[i]
		if fn.Async && !matrix.Supports(matrix.Features, "async") {
			file, line, col := "", 0, 0
			if fn.Pos != nil {
				file, line, col = fn.Pos.File, fn.Pos.Line, fn.Pos.Column
			}
			return backend.UnsupportedFeatureDiagnostic(backendName, "async", "函数 "+fn.Name, file, line, col)
		}
		if err := checkNIRStmts(backendName, matrix, fn.Body); err != nil {
			return err
		}
	}
	return nil
}

func checkNIRStmts(backendName string, matrix *backend.FeatureMatrix, stmts []nir.Stmt) error {
	for i := range stmts {
		st := &stmts[i]
		if !matrix.Supports(matrix.StmtOps, st.Op) {
			file, line, col := "", 0, 0
			if st.Pos != nil {
				file, line, col = st.Pos.File, st.Pos.Line, st.Pos.Column
			}
			return backend.UnsupportedOpDiagnostic(backendName, "语句", st.Op, file, line, col)
		}
		for _, ex := range []*nir.Expr{st.Object, st.Value, st.Cond, st.Left, st.ThenValue, st.ElseValue, st.Index} {
			if err := checkNIRExpr(backendName, matrix, ex); err != nil {
				return err
			}
		}
		for j := range st.Fields {
			if err := checkNIRExpr(backendName, matrix, &st.Fields[j].Value); err != nil {
				return err
			}
		}
		for j := range st.Items {
			if err := checkNIRExpr(backendName, matrix, &st.Items[j]); err != nil {
				return err
			}
		}
		for _, sub := range [][]nir.Stmt{st.Then, st.Else, st.Right, st.CondPre, st.Body, st.Catch, st.Finally} {
			if err := checkNIRStmts(backendName, matrix, sub); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkNIRExpr(backendName string, matrix *backend.FeatureMatrix, ex *nir.Expr) error {
	if ex == nil {
		return nil
	}
	if !matrix.Supports(matrix.ExprOps, ex.Op) {
		file, line, col := "", 0, 0
		if ex.Pos != nil {
			file, line, col = ex.Pos.File, ex.Pos.Line, ex.Pos.Column
		}
		return backend.UnsupportedOpDiagnostic(backendName, "表达式", ex.Op, file, line, col)
	}
	for _, sub := range []*nir.Expr{ex.Callee, ex.Left, ex.Right, ex.Operand} {
		if err := checkNIRExpr(backendName, matrix, sub); err != nil {
			return err
		}
	}
	for i := range ex.Args {
		if err := checkNIRExpr(backendName, matrix, &ex.Args[i]); err != nil {
			return err
		}
	}
	return nil
}
