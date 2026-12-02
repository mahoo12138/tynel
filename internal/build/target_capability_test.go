package build

import (
	"debug/macho"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func minimalNIRBytes(t *testing.T) []byte {
	t.Helper()
	num := nir.Number(42)
	mod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{
			{
				Name:   "main",
				Params: []nir.Param{},
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{Op: nir.OpPrint, Value: &num},
					{Op: nir.OpReturn},
				},
			},
		},
	}
	data, err := nir.EncodeBytes(mod)
	if err != nil {
		t.Fatalf("EncodeBytes failed: %v", err)
	}
	return data
}

func TestBCK002BuildAPITargetCapabilityEnforcement(t *testing.T) {
	nirBytes := minimalNIRBytes(t)
	tmpRoot := t.TempDir()
	outDir := t.TempDir()

	// 1. 宿主目标在 C99 后端构建成功且记录目标与宿主一致
	hostTarget := runtime.GOOS + "/" + runtime.GOARCH
	rec, err := Run(Options{
		Root:        tmpRoot,
		Target:      hostTarget,
		InputData:   nirBytes,
		Output:      filepath.Join(outDir, "app_host"),
		BackendName: "c99",
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("C99 宿主目标 %s 构建失败：%v", hostTarget, err)
	}
	if rec.Toolchain.Target != hostTarget {
		t.Fatalf("record target = %q, want %q", rec.Toolchain.Target, hostTarget)
	}

	// 2. C99 请求无交叉工具链的非宿主目标（如 linux/amd64 在 macOS 宿主，或 darwin/arm64 在 Linux 宿主）必须失败
	unsupportedCross := "linux/amd64"
	if hostTarget == "linux/amd64" {
		unsupportedCross = "darwin/arm64"
	}
	t.Setenv("TYNEL_C99_CC_LINUX_AMD64", "")
	t.Setenv("TYNEL_C99_CC_DARWIN_ARM64", "")
	badOut := filepath.Join(outDir, "app_cross_fail")
	_, err = Run(Options{
		Root:        tmpRoot,
		Target:      unsupportedCross,
		InputData:   nirBytes,
		Output:      badOut,
		BackendName: "c99",
	}, toolchain.Exec{})
	var diag *diagnostic.Diagnostic
	if !errors.As(err, &diag) || diag.Code != "build.unsupported-target" || diag.Category != diagnostic.Capability {
		t.Fatalf("C99 不支持的目标 %s 应返回 build.unsupported-target，实际：%v", unsupportedCross, err)
	}
	msg := diag.Error()
	if !strings.Contains(msg, "c99") || !strings.Contains(msg, unsupportedCross) {
		t.Fatalf("诊断信息应包含 backend 与 requested target，实际：%s", msg)
	}
	if _, statErr := os.Stat(badOut); !os.IsNotExist(statErr) {
		t.Fatalf("失败构建不应生成产物文件 %s", badOut)
	}

	// 3. 理论不支持的目标（如 freebsd/riscv64）必须在 Prepare 之前即被拒绝
	_, err = Run(Options{
		Root:        tmpRoot,
		Target:      "freebsd/riscv64",
		InputData:   nirBytes,
		Output:      filepath.Join(outDir, "app_unknown_target"),
		BackendName: "c99",
	}, toolchain.Exec{})
	if !errors.As(err, &diag) || diag.Code != "build.unsupported-target" {
		t.Fatalf("未知目标 freebsd/riscv64 应返回 build.unsupported-target，实际：%v", err)
	}

	// 4. macOS clang 交叉编译 darwin/amd64：产物 Mach-O CPU 类型必须为 x86_64，与构建记录一致
	if runtime.GOOS == "darwin" {
		crossOut := filepath.Join(outDir, "app_darwin_amd64")
		crossRec, err := Run(Options{
			Root:        tmpRoot,
			Target:      "darwin/amd64",
			InputData:   nirBytes,
			Output:      crossOut,
			BackendName: "c99",
		}, toolchain.Exec{})
		if err != nil {
			t.Fatalf("macOS clang 交叉编译 darwin/amd64 失败：%v", err)
		}
		if crossRec.Toolchain.Target != "darwin/amd64" {
			t.Fatalf("cross record target = %q, want darwin/amd64", crossRec.Toolchain.Target)
		}
		f, err := macho.Open(crossOut)
		if err != nil {
			t.Fatalf("打开 Mach-O 产物失败：%v", err)
		}
		defer f.Close()
		if f.Cpu != macho.CpuAmd64 {
			t.Fatalf("Mach-O CPU = %v, want %v (x86_64)", f.Cpu, macho.CpuAmd64)
		}
	}
}
