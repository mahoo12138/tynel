// Package archtest 把 Stage 1 的依赖方向写成可执行检查。
//
// 这些测试不验证业务行为，只验证包边界：上游 TypeScript 类型和 Go 编译器内部
// 对象不能穿过编译器边界，NIR 不能反向依赖前端，前端不能反向依赖降低器。
// 边界一旦被破坏，失败信息会直接指出是哪个包引用了哪个非法目标。
package archtest

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const modulePath = "github.com/Mahoo12138/tynel/"

type listedPackage struct {
	ImportPath string
	Imports    []string
	Dir        string
}

// listPackages 只列根模块的源码包，不列 out/、.work/ 里的构建产物。
func listPackages(t *testing.T) []listedPackage {
	t.Helper()
	cmd := exec.Command("go", "list", "-json", "./compiler/...", "./cmd/...", "./internal/...", "./runtime/...", "./tests/...")
	cmd.Dir = filepath.Join("..", "..")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list 失败：%v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	var packages []listedPackage
	for {
		var p listedPackage
		err := dec.Decode(&p)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("解析 go list 输出失败：%v", err)
		}
		packages = append(packages, p)
	}
	if len(packages) == 0 {
		t.Fatal("go list 没有返回任何包")
	}
	return packages
}

func TestNoUpstreamTypesOutsideFrontendFacade(t *testing.T) {
	for _, p := range listPackages(t) {
		for _, imp := range p.Imports {
			if strings.HasPrefix(imp, "github.com/microsoft/typescript-go") {
				t.Errorf("%s 导入了 %s；上游 TypeScript 类型只能留在 bridge/tsgo 适配层", p.ImportPath, imp)
			}
		}
	}
}

func TestNoGoCompilerInternalsOutsideBridge(t *testing.T) {
	for _, p := range listPackages(t) {
		for _, imp := range p.Imports {
			if strings.HasPrefix(imp, "cmd/compile/internal") || strings.HasPrefix(imp, "cmd/internal") {
				t.Errorf("%s 导入了 %s；Go 编译器内部对象只能在 toolchain/go/overlay/cmd/compile/internal/tynel 合法桥接包树内使用", p.ImportPath, imp)
			}
		}
	}
}

func TestCompilerLayerDirection(t *testing.T) {
	forbidden := map[string][]string{
		// NIR 是前后端唯一交接物，不能反向依赖前端事实、降低器或模块解析。
		modulePath + "compiler/nir": {
			modulePath + "compiler/frontend",
			modulePath + "compiler/lower",
			modulePath + "compiler/capability",
			modulePath + "compiler/merge",
			modulePath + "compiler/modules",
			modulePath + "compiler/graph",
			modulePath + "compiler/project",
		},
		// 前端事实不能依赖降低、IR 或模块图。
		modulePath + "compiler/frontend": {
			modulePath + "compiler/lower",
			modulePath + "compiler/nir",
			modulePath + "compiler/capability",
			modulePath + "compiler/merge",
			modulePath + "compiler/modules",
			modulePath + "compiler/graph",
			modulePath + "compiler/project",
		},
		// 能力检查是语义层的一步，不负责生成 NIR 或合并模块。
		modulePath + "compiler/capability": {
			modulePath + "compiler/lower",
			modulePath + "compiler/merge",
			modulePath + "compiler/modules",
			modulePath + "compiler/graph",
			modulePath + "compiler/project",
		},
		// 模块解析只认项目根与路径规则，不反向依赖依赖图或降低器。
		modulePath + "compiler/project": {
			modulePath + "compiler/graph",
			modulePath + "compiler/modules",
			modulePath + "compiler/merge",
			modulePath + "compiler/lower",
		},
		// 清单与包管理只认项目路径与标准库保留域，不反向依赖依赖图、前端事实、能力检查、降低器或 NIR。
		modulePath + "compiler/manifest": {
			modulePath + "compiler/graph",
			modulePath + "compiler/modules",
			modulePath + "compiler/merge",
			modulePath + "compiler/lower",
			modulePath + "compiler/nir",
			modulePath + "compiler/frontend",
			modulePath + "compiler/capability",
			modulePath + "compiler/pipeline",
		},
		// 格式化器只依赖源码快照与诊断结构，不反向依赖依赖图、语义合并、降低器、清单或 NIR。
		modulePath + "compiler/format": {
			modulePath + "compiler/graph",
			modulePath + "compiler/modules",
			modulePath + "compiler/merge",
			modulePath + "compiler/lower",
			modulePath + "compiler/nir",
			modulePath + "compiler/frontend",
			modulePath + "compiler/capability",
			modulePath + "compiler/project",
			modulePath + "compiler/manifest",
		},
		// 文档生成器只消费前端事实、源码快照与标准库/原生契约，不反向依赖依赖图、降低器、清单、格式化器或测试运行器。
		modulePath + "compiler/docgen": {
			modulePath + "compiler/graph",
			modulePath + "compiler/modules",
			modulePath + "compiler/merge",
			modulePath + "compiler/lower",
			modulePath + "compiler/nir",
			modulePath + "compiler/capability",
			modulePath + "compiler/project",
			modulePath + "compiler/manifest",
			modulePath + "compiler/format",
			modulePath + "compiler/backend",
		},
	}
	for _, p := range listPackages(t) {
		for _, imp := range p.Imports {
			for _, bad := range forbidden[p.ImportPath] {
				if imp == bad {
					t.Errorf("%s 不能导入 %s；编译器层的依赖方向被反转了", p.ImportPath, imp)
				}
			}
		}
	}
}

// TestForkTynelIsolatesGoCompilerInternals 守住 Go 编译器内部包隔离边界：
// toolchain/go/overlay/cmd/compile/internal/tynel 下的业务文件（nir.go、pos.go、
// types.go、natives.go、collections.go、lower.go）不得直接导入 Go 编译器内部包或
// go/constant；只有 goir_adapter.go 作为唯一隔离适配层，以及 inject.go 的公开入口
// 签名允许导入 cmd/compile/internal/ir。
func TestForkTynelIsolatesGoCompilerInternals(t *testing.T) {
	dir := filepath.Join("..", "..", "toolchain", "go", "overlay", "cmd", "compile", "internal", "tynel")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("无法读取 Fork 内部包目录 %s：%v", dir, err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		checked++
		filePath := filepath.Join(dir, name)
		parsed, err := parser.ParseFile(fset, filePath, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("解析 %s 导入失败：%v", name, err)
		}
		for _, spec := range parsed.Imports {
			imp, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatalf("解析 %s 导入路径 %s 失败：%v", name, spec.Path.Value, err)
			}
			isGoInternal := strings.HasPrefix(imp, "cmd/compile/internal") ||
				strings.HasPrefix(imp, "cmd/internal") ||
				imp == "go/constant"
			if !isGoInternal {
				continue
			}
			switch name {
			case "goir_adapter.go":
				// 唯一允许集中封装 Go 编译器内部 API 的隔离层。
			case "inject.go":
				if imp != "cmd/compile/internal/ir" {
					t.Errorf("inject.go 只能为 Inject 签名导入 cmd/compile/internal/ir，不能直接导入 %s", imp)
				}
			default:
				t.Errorf("%s 不能直接导入 %s；请通过 goir_adapter.go 隔离层访问 Go 编译器内部 API", name, imp)
			}
		}
	}
	if checked < 8 {
		t.Fatalf("只检查到 %d 个 cmd/compile/internal/tynel 源文件，期望至少 8 个", checked)
	}
}

// TestRuntimePackagesStayIsolated 守住分层 Runtime 包的依赖边界：
// runtime/... 只能依赖 Go 标准库与 runtime/tynelrt，不得反向依赖编译器或工具代码；
// runtime/tynelrt 核心层也不得反向依赖任何域子包。
func TestRuntimePackagesStayIsolated(t *testing.T) {
	seen := 0
	for _, p := range listPackages(t) {
		if !strings.HasPrefix(p.ImportPath, modulePath+"runtime/") {
			continue
		}
		seen++
		for _, imp := range p.Imports {
			if strings.HasPrefix(imp, modulePath+"compiler/") ||
				strings.HasPrefix(imp, modulePath+"internal/") ||
				strings.HasPrefix(imp, modulePath+"cmd/") ||
				strings.HasPrefix(imp, modulePath+"tools/") ||
				strings.HasPrefix(imp, modulePath+"tests/") {
				t.Errorf("%s 不能导入 %s；runtime 包必须独立于编译器和工具层", p.ImportPath, imp)
			}
			if p.ImportPath == modulePath+"runtime/tynelrt" && strings.HasPrefix(imp, modulePath+"runtime/") {
				t.Errorf("核心包 runtime/tynelrt 不能反向依赖子包 %s", imp)
			}
		}
	}
	if seen < 11 {
		t.Fatalf("只检查到 %d 个 runtime/... 包，期望至少 11 个（tynelrt + 10 个标准库/按需支撑域包）", seen)
	}
}

// TestSupportEntryAvoidsProfileInDefaultBuild 守住默认构建零性能采样开销底线：
// bridge/go/support/support.go（所有构建共同参与）不得直接导入 runtime/prof 或 runtime/pprof。
func TestSupportEntryAvoidsProfileInDefaultBuild(t *testing.T) {
	supportPath := filepath.Join("..", "..", "bridge", "go", "support", "support.go")
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, supportPath, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("解析 support.go 导入失败：%v", err)
	}
	for _, spec := range parsed.Imports {
		imp, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatalf("解析导入路径 %s 失败：%v", spec.Path.Value, err)
		}
		if imp == modulePath+"runtime/prof" || imp == "runtime/pprof" {
			t.Errorf("默认固定支持入口 support.go 不得直接导入 %s；请使用 -tags tynelprof 条件文件", imp)
		}
	}
}

// TestNoUpstreamRuntimePatches 守住 ADR 0004 的零投机 src/runtime 补丁基线：
// 在没有新 ADR 批准前，toolchain/go/patches/manifest.json 不得引入 runtime 子系统补丁。
func TestNoUpstreamRuntimePatches(t *testing.T) {
	manifestPath := filepath.Join("..", "..", "toolchain", "go", "patches", "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("读取补丁清单失败：%v", err)
	}
	var m struct {
		Patches []struct {
			ID          string   `json:"id"`
			Subsystem   string   `json:"subsystem"`
			TargetFiles []string `json:"targetFiles"`
		} `json:"patches"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("解析补丁清单失败：%v", err)
	}
	for _, p := range m.Patches {
		if p.Subsystem == "runtime" {
			t.Errorf("补丁 %s 声明了 runtime 子系统；按 ADR 0004 阶段 5 保持零非必要 src/runtime 补丁", p.ID)
		}
		for _, f := range p.TargetFiles {
			if strings.HasPrefix(f, "src/runtime/") {
				t.Errorf("补丁 %s 修改了上游运行时文件 %s；按 ADR 0004 须先另立 ADR", p.ID, f)
			}
		}
	}
}

// TestBackendInterfaceStaysNeutral 守住 compiler/backend 的中立契约：
// 它不得反向依赖 internal/、cmd/、tools/、runtime/ 或任何前端/语义/NIR 包。
func TestBackendInterfaceStaysNeutral(t *testing.T) {
	seen := false
	for _, p := range listPackages(t) {
		if p.ImportPath != modulePath+"compiler/backend" {
			continue
		}
		seen = true
		for _, imp := range p.Imports {
			if strings.HasPrefix(imp, modulePath+"internal/") ||
				strings.HasPrefix(imp, modulePath+"cmd/") ||
				strings.HasPrefix(imp, modulePath+"tools/") ||
				strings.HasPrefix(imp, modulePath+"runtime/") ||
				strings.HasPrefix(imp, modulePath+"tests/") ||
				(strings.HasPrefix(imp, modulePath+"compiler/") && imp != modulePath+"compiler/diagnostic") {
				t.Errorf("%s 不能导入 %s；compiler/backend 必须保持工具链中立接口", p.ImportPath, imp)
			}
		}
	}
	if !seen {
		t.Fatal("未找到 compiler/backend 包")
	}
}

// TestFrontendAndNIRDoNotImportBackend 守住前后端单向依赖：
// 前端、语义层、模块系统、标准库契约与 NIR 不得反向导入 compiler/backend、
// internal/backend/...、internal/build、internal/lsp、internal/testrunner 或 internal/toolchain。
func TestFrontendAndNIRDoNotImportBackend(t *testing.T) {
	checked := 0
	for _, p := range listPackages(t) {
		if !strings.HasPrefix(p.ImportPath, modulePath+"compiler/") || p.ImportPath == modulePath+"compiler/backend" {
			continue
		}
		checked++
		for _, imp := range p.Imports {
			if imp == modulePath+"compiler/backend" ||
				strings.HasPrefix(imp, modulePath+"internal/backend") ||
				imp == modulePath+"internal/build" ||
				imp == modulePath+"internal/debuginfo" ||
				imp == modulePath+"internal/lsp" ||
				imp == modulePath+"internal/profile" ||
				imp == modulePath+"internal/testrunner" ||
				imp == modulePath+"internal/toolchain" {
				t.Errorf("%s 不能导入 %s；前端、语义层与 NIR 必须与后端实现解耦", p.ImportPath, imp)
			}
		}
	}
	if checked < 10 {
		t.Fatalf("只检查到 %d 个 compiler/* 非后端包，期望至少 10 个", checked)
	}
}

// TestInternalBuildAvoidsGoToolexecDetails 守住 internal/build 与 Go Fork 后端的职责切分：
// internal/build 的生产源码不得直接构造 -toolexec、GOROOT=、GOTOOLCHAIN=、TYNEL_COMPILE=
// 或 TYNEL_NIR=，这些 Go 构建参数必须全部封装在 internal/backend/gofork 内。
func TestInternalBuildAvoidsGoToolexecDetails(t *testing.T) {
	dir := filepath.Join("..", "..", "internal", "build")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取 internal/build 目录失败：%v", err)
	}
	forbiddenTokens := []string{
		"-toolexec",
		"GOROOT=",
		"GOTOOLCHAIN=",
		"TYNEL_COMPILE=",
		"TYNEL_NIR=",
	}
	fset := token.NewFileSet()
	checked := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		checked++
		parsed, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			t.Fatalf("解析 internal/build/%s 失败：%v", name, err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			for _, tok := range forbiddenTokens {
				if strings.Contains(val, tok) {
					t.Errorf("internal/build/%s 不应直接包含 Go 后端细节 %q；请保留在 internal/backend/gofork", name, tok)
				}
			}
			return true
		})
	}
	if checked < 2 {
		t.Fatalf("只检查到 %d 个 internal/build 生产文件，期望至少 2 个", checked)
	}
}
