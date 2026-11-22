// Package archtest 把 Stage 1 的依赖方向写成可执行检查。
//
// 这些测试不验证业务行为，只验证包边界：上游 TypeScript 类型和 Go 编译器内部
// 对象不能穿过编译器边界，NIR 不能反向依赖前端，前端不能反向依赖降低器。
// 边界一旦被破坏，失败信息会直接指出是哪个包引用了哪个非法目标。
package archtest

import (
	"bytes"
	"encoding/json"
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
	cmd := exec.Command("go", "list", "-json", "./compiler/...", "./cmd/...", "./internal/...", "./tests/...")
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
