package native

import (
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestS104FiveTargetCrossBuildAndBinaryHeaders(t *testing.T) {
	root := repoRoot(t)
	input := filepath.Join(root, "examples", "ir", "add.nir.json")
	outDir := t.TempDir()

	targets := []struct {
		target string
		format string
	}{
		{target: "darwin/arm64", format: "macho-arm64"},
		{target: "darwin/amd64", format: "macho-amd64"},
		{target: "linux/amd64", format: "elf-amd64"},
		{target: "linux/arm64", format: "elf-arm64"},
		{target: "windows/amd64", format: "pe-amd64"},
	}

	for _, tc := range targets {
		t.Run(tc.target, func(t *testing.T) {
			name := "add_" + tc.format
			if tc.format == "pe-amd64" {
				name += ".exe"
			}
			outPath := filepath.Join(outDir, name)
			rec, err := build.Run(build.Options{
				Root:   root,
				Target: tc.target,
				Input:  input,
				Output: outPath,
			}, toolchain.Exec{})
			if err != nil {
				t.Fatalf("目标 %s 交叉构建失败：%v", tc.target, err)
			}
			if rec.Output.Bytes == 0 {
				t.Fatalf("目标 %s 产物为空", tc.target)
			}

			switch tc.format {
			case "macho-arm64":
				f, err := macho.Open(outPath)
				if err != nil {
					t.Fatalf("解析 Mach-O 失败：%v", err)
				}
				defer f.Close()
				if f.Cpu != macho.CpuArm64 {
					t.Fatalf("Mach-O CPU=%v，期望 CpuArm64", f.Cpu)
				}
			case "macho-amd64":
				f, err := macho.Open(outPath)
				if err != nil {
					t.Fatalf("解析 Mach-O 失败：%v", err)
				}
				defer f.Close()
				if f.Cpu != macho.CpuAmd64 {
					t.Fatalf("Mach-O CPU=%v，期望 CpuAmd64", f.Cpu)
				}
			case "elf-amd64":
				f, err := elf.Open(outPath)
				if err != nil {
					t.Fatalf("解析 ELF 失败：%v", err)
				}
				defer f.Close()
				if f.Machine != elf.EM_X86_64 || f.Class != elf.ELFCLASS64 {
					t.Fatalf("ELF 头不符预期：class=%v machine=%v", f.Class, f.Machine)
				}
			case "elf-arm64":
				f, err := elf.Open(outPath)
				if err != nil {
					t.Fatalf("解析 ELF 失败：%v", err)
				}
				defer f.Close()
				if f.Machine != elf.EM_AARCH64 || f.Class != elf.ELFCLASS64 {
					t.Fatalf("ELF 头不符预期：class=%v machine=%v", f.Class, f.Machine)
				}
			case "pe-amd64":
				f, err := pe.Open(outPath)
				if err != nil {
					t.Fatalf("解析 PE 失败：%v", err)
				}
				defer f.Close()
				if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
					t.Fatalf("PE Machine=0x%x，期望 IMAGE_FILE_MACHINE_AMD64", f.Machine)
				}
			}

			// 若目标与当前宿主机一致，执行实机运行校验输出
			if tc.target == runtime.GOOS+"/"+runtime.GOARCH {
				out, err := exec.Command(outPath).CombinedOutput()
				if err != nil {
					t.Fatalf("实机运行 %s 产物失败：%v\n%s", tc.target, err, string(out))
				}
				if string(out) != "42\n" {
					t.Fatalf("实机运行输出 %q，期望 \"42\\n\"", string(out))
				}
			}
			_ = os.Remove(outPath)
		})
	}
}
