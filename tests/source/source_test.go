// Package sourcetest 是源码到原生的回归集合。
//
// 它从 tests/source/testdata/cases.json 读取用例，用真实前端宿主、降低器和
// 后端把每个程序编成原生二进制，再逐字节比较输出。参考结果有两个来源：
// 清单里的 stdout 是提交进仓库的黄金输出，reference.json 锁定用于对照的
// Node 配置；有 Node 的机器上会把两者再对一遍。
//
// 依赖 01.01 的工具链、02.01 的前端源码和 01.05 的修改版编译器。缺任何一个
// 都直接失败而不是跳过——跳过会让「零用例」看起来像通过。
package sourcetest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/pipeline"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

const (
	manifestPath  = "tests/source/testdata/cases.json"
	referencePath = "tests/source/reference.json"
	testdataDir   = "tests/source/testdata"
	runTimeout    = 30 * time.Second
)

type manifest struct {
	SchemaVersion int        `json:"schemaVersion"`
	Cases         []caseSpec `json:"cases"`
}

type caseSpec struct {
	Name   string `json:"name"`
	File   string `json:"file"`
	Kind   string `json:"kind"`
	Stdout string `json:"stdout"`
	Code   string `json:"code"`
	Note   string `json:"note"`
}

type reference struct {
	SchemaVersion int                      `json:"schemaVersion"`
	Runtime       string                   `json:"runtime"`
	Version       string                   `json:"version"`
	Major         int                      `json:"major"`
	Command       string                   `json:"command"`
	CapturedAt    string                   `json:"capturedAt"`
	Note          string                   `json:"note"`
	Cases         map[string]referenceCase `json:"cases"`
}

type referenceCase struct {
	Comparison string `json:"comparison"`
	Note       string `json:"note"`
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("无法定位仓库根：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(toolchain.LockPath))); err != nil {
		t.Fatalf("仓库根 %s 缺少锁文件：%v", root, err)
	}
	return root
}

func loadJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", path, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		t.Fatalf("%s 无法解析：%v", path, err)
	}
}

func loadManifest(t *testing.T, root string) *manifest {
	t.Helper()
	var m manifest
	loadJSON(t, filepath.Join(root, filepath.FromSlash(manifestPath)), &m)
	if m.SchemaVersion != 1 {
		t.Fatalf("清单版本为 %d，本版本只接受 1", m.SchemaVersion)
	}
	return &m
}

func loadReference(t *testing.T, root string) *reference {
	t.Helper()
	var ref reference
	loadJSON(t, filepath.Join(root, filepath.FromSlash(referencePath)), &ref)
	if ref.SchemaVersion != 1 {
		t.Fatalf("对照配置版本为 %d，本版本只接受 1", ref.SchemaVersion)
	}
	return &ref
}

// ensureHost 准备前端宿主。宿主首次使用时会用隔离工具链构建。
func ensureHost(t *testing.T, root string) *host.Host {
	t.Helper()
	h, err := host.Ensure(root, toolchain.Exec{}, nil)
	if err != nil {
		t.Fatalf("前端宿主不可用：%v\n先运行 ./tools/toolchain/prep --frontend-only 与 ./tools/build", err)
	}
	return h
}

func caseFile(root string, spec caseSpec) string {
	return filepath.Join(root, filepath.FromSlash(testdataDir), filepath.FromSlash(spec.File))
}

// buildCase 走完整流程：前端、能力、降低、NIR 编码、后端。返回记录与前端结果。
func buildCase(t *testing.T, root string, h *host.Host, spec caseSpec, outDir string) (*build.Record, *pipeline.Result) {
	t.Helper()
	file := caseFile(root, spec)
	result, err := h.Analyze(file, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("%s：前端失败：%v", spec.Name, err)
	}
	if code := result.ExitCode(); code != 0 {
		t.Fatalf("%s：应能编译，实际退出状态 %d：%+v %+v", spec.Name, code, result.Diagnostics, result.Capability)
	}
	if result.NIR == nil {
		t.Fatalf("%s：前端没有返回 NIR", spec.Name)
	}
	data, err := nir.EncodeBytes(result.NIR)
	if err != nil {
		t.Fatalf("%s：NIR 无法编码：%v", spec.Name, err)
	}
	record, err := build.Run(build.Options{
		Root:      root,
		InputData: data,
		Output:    toolchain.HostBinaryRelPath(filepath.Join(outDir, spec.Name)),
		Source:    &build.Source{Path: spec.File, SHA256: result.SourceSHA256, Bytes: result.SourceBytes},
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("%s：构建失败：%v", spec.Name, err)
	}
	return record, result
}

// runArtifact 运行产物并返回标准输出与退出状态。超时按失败处理，不挂住测试。
func runArtifact(t *testing.T, path string) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("程序 %s 超过 %s 未结束", path, runTimeout)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("运行 %s 失败：%v", path, err)
		}
		return stdout.String(), exitErr.ExitCode()
	}
	return stdout.String(), 0
}

func hashFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败：%v", path, err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// TestManifest 确认清单本身可用：版本、数量、命名、种类和文件都存在。
// 用例为零时直接失败，避免「零测试」被当成通过。
func TestManifest(t *testing.T) {
	root := repoRoot(t)
	m := loadManifest(t, root)
	if len(m.Cases) == 0 {
		t.Fatal("用例清单为空；没有用例不算通过")
	}
	seen := make(map[string]bool, len(m.Cases))
	kinds := map[string]int{}
	for _, spec := range m.Cases {
		if spec.Name == "" || spec.File == "" {
			t.Fatalf("用例缺少名字或文件：%+v", spec)
		}
		if seen[spec.Name] {
			t.Fatalf("用例名 %q 重复", spec.Name)
		}
		seen[spec.Name] = true
		kinds[spec.Kind]++
		switch spec.Kind {
		case "program":
			if spec.Stdout == "" {
				t.Errorf("%s：程序用例必须给出完整输出", spec.Name)
			}
		case "source-error", "capability":
			if spec.Code == "" {
				t.Errorf("%s：错误用例必须给出错误码", spec.Name)
			}
		case "environment":
			if _, err := os.Stat(caseFile(root, spec)); !os.IsNotExist(err) {
				t.Errorf("%s：环境用例的文件不应存在", spec.Name)
			}
			continue
		default:
			t.Errorf("%s：未知的用例种类 %q", spec.Name, spec.Kind)
		}
		if _, err := os.Stat(caseFile(root, spec)); err != nil {
			t.Errorf("%s：源文件不可读：%v", spec.Name, err)
		}
	}
	for _, kind := range []string{"program", "source-error", "capability", "environment"} {
		if kinds[kind] == 0 {
			t.Errorf("缺少 %s 类用例", kind)
		}
	}
}

// TestPrograms 编译并运行每个程序用例，逐字节比较输出。
//
// 比较的是完整标准输出，不做任何行过滤：删掉输出行去迎合参考结果，在这里
// 会直接失败。
func TestPrograms(t *testing.T) {
	root := repoRoot(t)
	m := loadManifest(t, root)
	h := ensureHost(t, root)
	outDir := t.TempDir()

	ran := 0
	for _, spec := range m.Cases {
		if spec.Kind != "program" {
			continue
		}
		ran++
		t.Run(spec.Name, func(t *testing.T) {
			record, _ := buildCase(t, root, h, spec, outDir)
			if record.Output.Bytes == 0 {
				t.Fatalf("%s：产物为空", spec.Name)
			}
			got, code := runArtifact(t, record.Output.Path)
			if code != 0 {
				t.Fatalf("%s：程序退出状态为 %d", spec.Name, code)
			}
			if got != spec.Stdout {
				t.Fatalf("%s：输出为 %q，参考为 %q", spec.Name, got, spec.Stdout)
			}
		})
	}
	if ran == 0 {
		t.Fatal("没有执行任何程序用例")
	}
}

// TestGCVisibleCollections 在激进 GC 设置下反复触发 List<T> 扩容、弹出清空与
// 切片重分配，确认 heap 对象/字符串/子列表的指针存活且弹出槽位不泄漏。
func TestGCVisibleCollections(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	outDir := t.TempDir()
	spec := caseSpec{Name: "gc-visible-collections", File: "gc-visible-collections.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, outDir)

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("GC collections 压力程序失败：%v\nstderr=%s", err, stderr.String())
	}
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC collections 压力程序超时")
	}
	const want = "190180\n"
	if got := stdout.String(); got != want {
		t.Fatalf("GC collections 压力输出 %q，期望 %q", got, want)
	}
}

// TestGCVisiblePathFs 在激进 GC 设置下反复构造 ParsedPath、FsResult 与 FsStat，
// 验证 @tynel/path 与 @tynel/fs 返还的结构体、字符串与字符串切片字段对 GC 可见。
func TestGCVisiblePathFs(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	outDir := t.TempDir()
	sandbox := t.TempDir()
	spec := caseSpec{Name: "gc-visible-path-fs", File: "gc-visible-path-fs.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, outDir)

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path, sandbox)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("GC path/fs 压力程序失败：%v\nstderr=%s", err, stderr.String())
	}
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC path/fs 压力程序超时")
	}
	const want = "17200\n"
	if got := stdout.String(); got != want {
		t.Fatalf("GC path/fs 压力输出 %q，期望 %q", got, want)
	}
}

// TestGCVisibleTime 在激进 GC 设置下反复构造 TimeResult<UtcDateTime>、TimeResult<string>
// 与 TimeResult<number>，验证 @tynel/time 返还的嵌套对象与字符串字段对 GC 可见。
func TestGCVisibleTime(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	outDir := t.TempDir()
	spec := caseSpec{Name: "gc-visible-time", File: "gc-visible-time.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, outDir)

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("GC time 压力程序失败：%v\nstderr=%s", err, stderr.String())
	}
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC time 压力程序超时")
	}
	const want = "20434\n"
	if got := stdout.String(); got != want {
		t.Fatalf("GC time 压力输出 %q，期望 %q", got, want)
	}
}

// TestGCVisiblePointers 用激进的 GC 设置反复分配对象、数组、元组、联合和
// 字符串，再读取其中的指针字段。它验证 bridge 的布局没有把需要保活的对象
// 藏进 uintptr；隐藏指针会在回收后表现为错误的数值或崩溃。
func TestGCVisiblePointers(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	spec := caseSpec{Name: "gc-visible", File: "gc-visible.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC 压力程序超过 %s 未结束", runTimeout)
	}
	if err != nil {
		t.Fatalf("GC 压力程序运行失败：%v\n%s", err, stderr.String())
	}
	const want = "503500\n"
	if stdout.String() != want {
		t.Fatalf("GC 压力程序输出为 %q，参考为 %q", stdout.String(), want)
	}
}

// TestGCVisibleRecursive 在激进 GC（GOGC=1 GOMAXPROCS=1）下反复构造深度 80 的
// 递归链表与泛型递归二叉树，确认两阶段具名结构体中的全部自引用指针均对 GC 可见。
func TestGCVisibleRecursive(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	spec := caseSpec{Name: "gc-visible-recursive", File: "gc-visible-recursive.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC 递归压力程序超过 %s 未结束", runTimeout)
	}
	if err != nil {
		t.Fatalf("GC 递归压力程序运行失败：%v\n%s", err, stderr.String())
	}
	// 每轮:
	//   sumChain(80) = (1..80 sum = 3240) + 79*3 + 1*4 = 3481
	//   sumTree(depth=5, base=r): 63 节点, sum(val) = 63*r + (0+3+12+36+96+240) = 63*r + 387
	//   junk.val = 19
	//   40 轮 (r=0..39): 40*(3481 + 387 + 19) + 63*(39*40/2) = 155480 + 49140 = 204620
	const want = "204620\n"
	if stdout.String() != want {
		t.Fatalf("GC 递归压力程序输出为 %q，参考为 %q", stdout.String(), want)
	}
}

// TestGCVisibleUnion 在激进 GC（GOGC=1 GOMAXPROCS=1）下反复构造递归判别联合
// 树节点与多成员联合盒值，确认多成员联合结构体内的指针与字符串字段均对 GC 可见。
func TestGCVisibleUnion(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	spec := caseSpec{Name: "gc-visible-union", File: "gc-visible-union.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC 联合压力程序超过 %s 未结束", runTimeout)
	}
	if err != nil {
		t.Fatalf("GC 联合压力程序运行失败：%v\n%s", err, stderr.String())
	}
	const want = "46740\n"
	if stdout.String() != want {
		t.Fatalf("GC 联合压力程序输出为 %q，参考为 %q", stdout.String(), want)
	}
}

// TestGCVisibleClosures 在激进 GC（GOGC=1 GOMAXPROCS=1）下反复构造并调用数百个
// 捕获对象、字符串与可变 let 堆单元的闭包，验证 Go 原生闭包环境与堆单元均对 GC 可见。
func TestGCVisibleClosures(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	spec := caseSpec{Name: "gc-visible-closures", File: "gc-visible-closures.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC 闭包压力程序超过 %s 未结束", runTimeout)
	}
	if err != nil {
		t.Fatalf("GC 闭包压力程序运行失败：%v\n%s", err, stderr.String())
	}
	const want = "269122\n"
	if stdout.String() != want {
		t.Fatalf("GC 闭包压力程序输出为 %q，参考为 %q", stdout.String(), want)
	}
}

// TestGCVisibleCollectionsComplete 在激进 GC（GOGC=1 GOMAXPROCS=1）下反复构造与修改
// Map<string, Entry>、Set<string>、List<Entry> 并触发删除置零、清空与闭包回调排序，
// 验证所有哈希表/切片/闭包环境均对 Go GC 完全可见且无悬空指针。
func TestGCVisibleCollectionsComplete(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	spec := caseSpec{Name: "gc-visible-collections-complete", File: "gc-visible-collections-complete.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC collections-complete 压力程序超过 %s 未结束", runTimeout)
	}
	if err != nil {
		t.Fatalf("GC collections-complete 压力程序运行失败：%v\n%s", err, stderr.String())
	}
	const want = "13676\n"
	if stdout.String() != want {
		t.Fatalf("GC collections-complete 压力程序输出为 %q，参考为 %q", stdout.String(), want)
	}
}

// TestGCVisibleTextEngineering 在激进 GC（GOGC=1 GOMAXPROCS=1）下反复构造、追加、
// 清空与快照 StringBuilder，并交替执行 split/join/replaceAll/padStart/parseNumber/utf8 偏移换算，
// 验证 StringBuilder 切片与 TextResult<number> 结构体均对 Go GC 完全可见。
func TestGCVisibleTextEngineering(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	spec := caseSpec{Name: "gc-visible-text-engineering", File: "gc-visible-text-engineering.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC text-engineering 压力程序超过 %s 未结束", runTimeout)
	}
	if err != nil {
		t.Fatalf("GC text-engineering 压力程序运行失败：%v\n%s", err, stderr.String())
	}
	const want = "4475\n"
	if stdout.String() != want {
		t.Fatalf("GC text-engineering 压力程序输出为 %q，参考为 %q", stdout.String(), want)
	}
}

// TestGCVisibleBytesCrypto 在激进 GC（GOGC=1 GOMAXPROCS=1）下反复构造、切片、拼接、
// 大小端编解码 Bytes 缓冲，计算 SHA-256 并通过 @tynel/fs 读写二进制文件与 realpath，
// 验证 *tynelBytes 指针、BytesResult 与 FsResult<Bytes> 均对 Go GC 完全可见。
func TestGCVisibleBytesCrypto(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	sandbox := t.TempDir()
	spec := caseSpec{Name: "gc-visible-bytes-crypto", File: "gc-visible-bytes-crypto.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path, sandbox)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC bytes-crypto 压力程序超过 %s 未结束", runTimeout)
	}
	if err != nil {
		t.Fatalf("GC bytes-crypto 压力程序运行失败：%v\n%s", err, stderr.String())
	}
	const want = "330\n"
	if stdout.String() != want {
		t.Fatalf("GC bytes-crypto 压力程序输出为 %q，参考为 %q", stdout.String(), want)
	}
}

// TestGCVisibleJson 在激进 GC（GOGC=1 GOMAXPROCS=1）下反复解析仓库真实 JSON 文件
// 并构造/遍历/确定性重序列化 JsonValue 树，验证 JsonValue 判别联合与底层节点对 GC 完全可见。
func TestGCVisibleJson(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	spec := caseSpec{Name: "gc-visible-json", File: "gc-visible-json.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path, filepath.Join(root, "toolchain", "go", "patches", "manifest.json"))
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC json 压力程序超过 %s 未结束", runTimeout)
	}
	if err != nil {
		t.Fatalf("GC json 压力程序运行失败：%v\n%s", err, stderr.String())
	}
	const want = "1200\n"
	if stdout.String() != want {
		t.Fatalf("GC json 压力程序输出为 %q，参考为 %q", stdout.String(), want)
	}
}

// TestGCVisibleIoProcess 在激进 GC（GOGC=1 GOMAXPROCS=1）下验证管道 stdin 逐行与字节读取、
// args/envKeys/getEnv/cwd 以及受控子进程 exec 的结果对象对 GC 完全可见。
func TestGCVisibleIoProcess(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	spec := caseSpec{Name: "gc-visible-io-process", File: "gc-visible-io-process.ts", Kind: "program"}
	record, _ := buildCase(t, root, h, spec, t.TempDir())

	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, record.Output.Path, "p1", "p2")
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1", "TYNEL_GC_TEST_ENV=ok-val"}
	cmd.Stdin = strings.NewReader("hello\r\n中文\n---\nabc")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("GC io-process 压力程序超过 %s 未结束", runTimeout)
	}
	if err != nil {
		t.Fatalf("GC io-process 压力程序运行失败：%v\n%s", err, stderr.String())
	}
	const want = "270\n"
	if stdout.String() != want {
		t.Fatalf("GC io-process 压力程序输出为 %q，参考为 %q", stdout.String(), want)
	}
}

// TestErrors 检查源码错误、能力限制与环境缺失的退出状态和错误码。
func TestErrors(t *testing.T) {
	root := repoRoot(t)
	m := loadManifest(t, root)
	h := ensureHost(t, root)

	ran := 0
	for _, spec := range m.Cases {
		if spec.Kind == "program" {
			continue
		}
		ran++
		t.Run(spec.Name, func(t *testing.T) {
			result, err := h.Analyze(caseFile(root, spec), "check", toolchain.Exec{})
			if spec.Kind == "environment" {
				if err == nil {
					t.Fatalf("%s：应报环境缺失，实际返回结果", spec.Name)
				}
				if code := exitCode(err); code != 4 {
					t.Fatalf("%s：退出状态为 %d，期望 4（%v）", spec.Name, code, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("%s：前端失败：%v", spec.Name, err)
			}
			want := 1
			if spec.Kind == "capability" {
				want = 3
			}
			if code := result.ExitCode(); code != want {
				t.Fatalf("%s：退出状态为 %d，期望 %d", spec.Name, code, want)
			}
			if spec.Kind == "source-error" {
				for _, d := range result.Diagnostics {
					if strconv.Itoa(int(d.Code)) == spec.Code {
						return
					}
				}
				t.Fatalf("%s：诊断里没有错误码 %s：%+v", spec.Name, spec.Code, result.Diagnostics)
			}
			for _, f := range result.Capability {
				if f.Code == spec.Code {
					return
				}
			}
			t.Fatalf("%s：能力项里没有 %s：%+v", spec.Name, spec.Code, result.Capability)
		})
	}
	if ran == 0 {
		t.Fatal("没有执行任何错误用例")
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	return diagnostic.ExitCode(err)
}

// TestIdentityChain 确认源码、NIR、产物三者的哈希互相对应，并且用记录里的
// 快照回放能得到逐字节相同的产物。
func TestIdentityChain(t *testing.T) {
	root := repoRoot(t)
	m := loadManifest(t, root)
	h := ensureHost(t, root)
	outDir := t.TempDir()

	var add *caseSpec
	for i := range m.Cases {
		if m.Cases[i].Name == "add" {
			add = &m.Cases[i]
		}
	}
	if add == nil {
		t.Fatal("清单里没有 add 用例")
	}
	record, result := buildCase(t, root, h, *add, outDir)

	if want := hashFile(t, caseFile(root, *add)); record.Source.SHA256 != want {
		t.Errorf("记录里的源码哈希与文件不符：%s != %s", record.Source.SHA256, want)
	}
	if record.Source.SHA256 != result.SourceSHA256 {
		t.Errorf("记录与前端结果里的源码哈希不一致")
	}
	if want := hashFile(t, record.Tools.Snapshot); record.Input.SHA256 != want {
		t.Errorf("记录里的 NIR 哈希与快照不符：%s != %s", record.Input.SHA256, want)
	}
	if want := hashFile(t, record.Output.Path); record.Output.SHA256 != want {
		t.Errorf("记录里的产物哈希与文件不符：%s != %s", record.Output.SHA256, want)
	}

	replay := filepath.Join(outDir, toolchain.HostBinaryRelPath("replay"))
	if _, err := build.Run(build.Options{Root: root, Input: record.Tools.Snapshot, Output: replay}, toolchain.Exec{}); err != nil {
		t.Fatalf("用快照回放失败：%v", err)
	}
	if a, b := hashFile(t, record.Output.Path), hashFile(t, replay); a != b {
		t.Fatalf("回放产物与首次构建不同：%s != %s", a, b)
	}
	if got, _ := runArtifact(t, replay); got != add.Stdout {
		t.Fatalf("回放产物输出 %q，参考 %q", got, add.Stdout)
	}
}

// TestSerialization 分别验证两条序列化路径：NIR 编码往返与事实解码往返。
// 算术由 TestPrograms 负责，这里只看数据形状。
func TestSerialization(t *testing.T) {
	root := repoRoot(t)
	m := loadManifest(t, root)
	h := ensureHost(t, root)

	var add *caseSpec
	for i := range m.Cases {
		if m.Cases[i].Name == "add" {
			add = &m.Cases[i]
		}
	}
	if add == nil {
		t.Fatal("清单里没有 add 用例")
	}

	result, err := h.Analyze(caseFile(root, *add), "facts", toolchain.Exec{})
	if err != nil {
		t.Fatalf("前端失败：%v", err)
	}
	if result.Facts == nil {
		t.Fatal("没有拿到事实")
	}
	factsJSON, err := json.Marshal(result.Facts)
	if err != nil {
		t.Fatalf("事实无法编码：%v", err)
	}
	decoded, err := frontend.Decode(factsJSON)
	if err != nil {
		t.Fatalf("事实无法解码：%v", err)
	}
	if !reflect.DeepEqual(decoded, result.Facts) {
		t.Fatal("事实往返后结构不一致")
	}

	buildResult, err := h.Analyze(caseFile(root, *add), "nir", toolchain.Exec{})
	if err != nil {
		t.Fatalf("前端失败：%v", err)
	}
	first, err := nir.EncodeBytes(buildResult.NIR)
	if err != nil {
		t.Fatalf("NIR 无法编码：%v", err)
	}
	module, err := nir.DecodeBytes(first, nir.DefaultLimits())
	if err != nil {
		t.Fatalf("NIR 无法解码：%v", err)
	}
	second, err := nir.EncodeBytes(module)
	if err != nil {
		t.Fatalf("NIR 无法再次编码：%v", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("NIR 往返后字节不一致")
	}
}

// TestBuildFailureKeepsArtifact 确认构建失败不会动已有的产物和记录。
func TestBuildFailureKeepsArtifact(t *testing.T) {
	root := repoRoot(t)
	m := loadManifest(t, root)
	h := ensureHost(t, root)
	outDir := t.TempDir()

	var add *caseSpec
	for i := range m.Cases {
		if m.Cases[i].Name == "add" {
			add = &m.Cases[i]
		}
	}
	if add == nil {
		t.Fatal("清单里没有 add 用例")
	}
	record, _ := buildCase(t, root, h, *add, outDir)
	artifactBefore := hashFile(t, record.Output.Path)
	recordBefore := hashFile(t, build.RecordPath(record.Output.Path))

	// 入口指向不存在的函数：解码成功、验证失败，构建必须在发布之前停下。
	bad := []byte(`{"schemaVersion":1,"entry":"nope","functions":[{"name":"main","params":[],"result":"void","body":[{"op":"return"}]}]}`)
	_, err := build.Run(build.Options{Root: root, InputData: bad, Output: record.Output.Path}, toolchain.Exec{})
	if err == nil {
		t.Fatal("坏 NIR 应被拒绝")
	}
	if got := hashFile(t, record.Output.Path); got != artifactBefore {
		t.Fatalf("失败时改动了已有产物：%s != %s", got, artifactBefore)
	}
	if got := hashFile(t, build.RecordPath(record.Output.Path)); got != recordBefore {
		t.Fatalf("失败时改动了构建记录")
	}
}

// TestNodeReference 把清单里的参考输出与 Node 的实际输出对一遍。
//
// 没有 Node 时跳过并说明原因：跳过不是通过，主回归仍由 TestPrograms 完成。
func TestNodeReference(t *testing.T) {
	root := repoRoot(t)
	m := loadManifest(t, root)
	ref := loadReference(t, root)

	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("本机没有 node；参考对照只在有 Node 的机器上执行")
	}
	versionOut, err := exec.Command(node, "--version").Output()
	if err != nil {
		t.Fatalf("无法读取 node 版本：%v", err)
	}
	version := strings.TrimSpace(string(versionOut))
	major := strings.SplitN(strings.TrimPrefix(version, "v"), ".", 2)[0]
	if major != strconv.Itoa(ref.Major) {
		t.Skipf("Node 主版本为 %s，参考锁定 %d；跳过对照", major, ref.Major)
	}

	ran := 0
	for _, spec := range m.Cases {
		if spec.Kind != "program" {
			continue
		}
		entry, ok := ref.Cases[spec.Name]
		if !ok {
			t.Fatalf("%s：reference.json 缺少对照配置", spec.Name)
		}
		t.Run(spec.Name, func(t *testing.T) {
			ran++
			switch entry.Comparison {
			case "shared":
				got := runNode(t, node, caseFile(root, spec))
				if got != spec.Stdout {
					t.Fatalf("%s：Node 输出 %q，清单参考 %q", spec.Name, got, spec.Stdout)
				}
			case "spelling":
				got := runNode(t, node, caseFile(root, spec))
				if normalizeSpelling(spec.Stdout) != got {
					t.Fatalf("%s：归一拼写后仍与 Node 不同：%q != %q", spec.Name, normalizeSpelling(spec.Stdout), got)
				}
			case "tynel-stdlib":
				got := runNodeWithStdlib(t, node, caseFile(root, spec))
				if normalizeSpelling(spec.Stdout) != got {
					t.Fatalf("%s：带 @tynel/* 打桩运行后仍与 Node 不同：%q != %q", spec.Name, normalizeSpelling(spec.Stdout), got)
				}
			default:
				t.Fatalf("%s：未知的对照方式 %q", spec.Name, entry.Comparison)
			}
		})
	}
	if ran == 0 {
		t.Fatal("没有执行任何对照用例")
	}
}

func runNode(t *testing.T, node, file string) string {
	t.Helper()
	return runNodeWithArgs(t, node, "--experimental-strip-types", file)
}

func tryRunNodeStripOnly(t *testing.T, node, file string) (string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--experimental-strip-types", file)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX") {
			t.Logf("Node strip-only 模式不支持该 TS 语法，跳过 Node 对照")
			return "", false
		}
		t.Fatalf("node 运行 [--experimental-strip-types %s] 失败：%v\n%s", file, err, stderr.String())
	}
	return stdout.String(), true
}

func runNodeWithStdlib(t *testing.T, node, file string) string {
	t.Helper()
	dir := t.TempDir()
	hooksPath := filepath.Join(dir, "hooks.mjs")
	registerPath := filepath.Join(dir, "register.mjs")
	hooks := `export async function resolve(specifier, context, nextResolve) {
  if (specifier === "@tynel/math") {
    return { url: "tynel-stdlib:math", shortCircuit: true };
  }
  if (specifier === "@tynel/text") {
    return { url: "tynel-stdlib:text", shortCircuit: true };
  }
  if (specifier === "@tynel/io") {
    return { url: "tynel-stdlib:io", shortCircuit: true };
  }
  if (specifier === "@tynel/process") {
    return { url: "tynel-stdlib:process", shortCircuit: true };
  }
  if (specifier === "@tynel/collections") {
    return { url: "tynel-stdlib:collections", shortCircuit: true };
  }
  if (specifier === "@tynel/path") {
    return { url: "tynel-stdlib:path", shortCircuit: true };
  }
  if (specifier === "@tynel/fs") {
    return { url: "tynel-stdlib:fs", shortCircuit: true };
  }
  if (specifier === "@tynel/time") {
    return { url: "tynel-stdlib:time", shortCircuit: true };
  }
  if (specifier === "@tynel/test") {
    return { url: "tynel-stdlib:test", shortCircuit: true };
  }
  if (specifier === "@tynel/bytes") {
    return { url: "tynel-stdlib:bytes", shortCircuit: true };
  }
  if (specifier === "@tynel/crypto") {
    return { url: "tynel-stdlib:crypto", shortCircuit: true };
  }
  if (specifier === "@tynel/json") {
    return { url: "tynel-stdlib:json", shortCircuit: true };
  }
  return nextResolve(specifier, context);
}
export async function load(url, context, nextLoad) {
  if (url === "tynel-stdlib:math") {
    return {
      format: "module",
      shortCircuit: true,
      source: "export const { PI, E, LN2, LN10, LOG2E, LOG10E, SQRT1_2, SQRT2, abs, floor, ceil, trunc, round, sign, sqrt, sin, cos, tan, asin, acos, atan, exp, log, log2, log10, min, max, pow, atan2, hypot } = Math;",
    };
  }
  if (url === "tynel-stdlib:text") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "export const slice = (s, start, end) => s.slice(start, end);",
        "export const sliceFrom = (s, start) => s.slice(start);",
        "export const substring = (s, start, end) => s.substring(start, end);",
        "export const substringFrom = (s, start) => s.substring(start);",
        "export const indexOf = (s, search) => s.indexOf(search);",
        "export const indexOfFrom = (s, search, pos) => s.indexOf(search, pos);",
        "export const lastIndexOf = (s, search) => s.lastIndexOf(search);",
        "export const lastIndexOfFrom = (s, search, pos) => s.lastIndexOf(search, pos);",
        "export const includes = (s, search) => s.includes(search);",
        "export const includesFrom = (s, search, pos) => s.includes(search, pos);",
        "export const startsWith = (s, search) => s.startsWith(search);",
        "export const startsWithAt = (s, search, pos) => s.startsWith(search, pos);",
        "export const endsWith = (s, search) => s.endsWith(search);",
        "export const endsWithAt = (s, search, endPos) => s.endsWith(search, endPos);",
        "export const trim = (s) => s.trim();",
        "export const trimStart = (s) => s.trimStart();",
        "export const trimEnd = (s) => s.trimEnd();",
        "export const charAt = (s, idx) => s.charAt(idx);",
        "export const charCodeAt = (s, idx) => s.charCodeAt(idx);",
        "export const fromCharCode = (code) => String.fromCharCode(code);",
        "export const repeat = (s, count) => s.repeat(count);",
        "export const formatNumber = (v) => String(v);",
        "export const formatBool = (v) => (v ? 'true' : 'false');",
        "export const parseNumber = (s) => { const t = s.trim(); if (!t) return { ok: false, value: 0, error: 'empty' }; if (t === 'Infinity' || t === '+Infinity') return { ok: true, value: Infinity, error: '' }; if (t === '-Infinity') return { ok: true, value: -Infinity, error: '' }; if (!/^[+-]?(?:\\d+(?:\\.\\d*)?|\\.\\d+)(?:[eE][+-]?\\d+)?$/.test(t)) return { ok: false, value: 0, error: 'invalid' }; return { ok: true, value: Number(t), error: '' }; };",
        "export const parseIntRadix = (s, radix) => { if (!Number.isInteger(radix) || radix < 2 || radix > 36) return { ok: false, value: 0, error: 'bad radix' }; let t = s.trim(); if (!t) return { ok: false, value: 0, error: 'empty' }; let neg = false; if (t[0] === '+') t = t.slice(1); else if (t[0] === '-') { neg = true; t = t.slice(1); } if (radix === 16 && (t.startsWith('0x') || t.startsWith('0X'))) t = t.slice(2); if (!t) return { ok: false, value: 0, error: 'no digits' }; let acc = 0; for (let i = 0; i < t.length; i++) { const c = t.charCodeAt(i); let d = -1; if (c >= 48 && c <= 57) d = c - 48; else if (c >= 97 && c <= 122) d = c - 87; else if (c >= 65 && c <= 90) d = c - 55; if (d < 0 || d >= radix) return { ok: false, value: 0, error: 'bad digit' }; if (acc > Math.floor((9007199254740991 - d) / radix)) return { ok: false, value: 0, error: 'overflow' }; acc = acc * radix + d; } return { ok: true, value: neg && acc > 0 ? -acc : acc, error: '' }; };",
        "export const split = (s, sep) => (sep === '' ? Array.from({ length: s.length }, (_, i) => s[i]) : s.split(sep));",
        "export const splitN = (s, sep, limit) => { if (!Number.isInteger(limit) || limit < 0 || limit > (1 << 28)) process.exit(6); if (limit === 0) return []; if (sep === '') return Array.from({ length: Math.min(s.length, limit) }, (_, i) => s[i]); return s.split(sep, limit); };",
        "export const join = (parts, sep) => parts.join(sep);",
        "export const replace = (s, search, rep) => { if (search === '') return rep + s; const i = s.indexOf(search); return i < 0 ? s : s.slice(0, i) + rep + s.slice(i + search.length); };",
        "export const replaceAll = (s, search, rep) => { if (search === '') return rep + Array.from({ length: s.length }, (_, i) => s[i] + rep).join(''); return s.split(search).join(rep); };",
        "export const toLowerCase = (s) => s.toLowerCase();",
        "export const toUpperCase = (s) => s.toUpperCase();",
        "export const padStart = (s, len, pad) => s.padStart(len, pad);",
        "export const padEnd = (s, len, pad) => s.padEnd(len, pad);",
        "export const sbNew = () => ({ units: [] });",
        "export const sbWithCapacity = (c) => { if (!Number.isInteger(c) || c < 0 || c > (1 << 28)) process.exit(6); return { units: [] }; };",
        "export const sbAppend = (sb, t) => { for (let i = 0; i < t.length; i++) sb.units.push(t.charCodeAt(i)); };",
        "export const sbAppendChar = (sb, code) => { sb.units.push(code & 0xffff); };",
        "export const sbLen = (sb) => sb.units.length;",
        "export const sbClear = (sb) => { sb.units.length = 0; };",
        "export const sbToString = (sb) => String.fromCharCode(...sb.units);",
        "const stepCp = (s, i) => { const c = s.charCodeAt(i); if (c >= 0xd800 && c <= 0xdbff && i + 1 < s.length) { const c2 = s.charCodeAt(i + 1); if (c2 >= 0xdc00 && c2 <= 0xdfff) return [2, 4]; } if (c >= 0xd800 && c <= 0xdfff) return [1, 3]; return [1, c < 0x80 ? 1 : (c < 0x800 ? 2 : 3)]; };",
        "export const utf8ByteLen = (s) => { let t = 0; for (let i = 0; i < s.length; ) { const [u, b] = stepCp(s, i); i += u; t += b; } return t; };",
        "export const utf8OffsetToUtf16 = (s, off) => { if (!Number.isInteger(off) || off < 0) return { ok: false, value: 0, error: 'bad off' }; let uOff = 0, bOff = 0; while (uOff < s.length) { if (bOff === off) return { ok: true, value: uOff, error: '' }; if (bOff > off) return { ok: false, value: 0, error: 'mid' }; const [u, b] = stepCp(s, uOff); uOff += u; bOff += b; } return bOff === off ? { ok: true, value: uOff, error: '' } : { ok: false, value: 0, error: 'oob' }; };",
        "export const utf16OffsetToUtf8 = (s, off) => { if (!Number.isInteger(off) || off < 0 || off > s.length) return { ok: false, value: 0, error: 'bad off' }; let uOff = 0, bOff = 0; while (uOff < s.length) { if (uOff === off) return { ok: true, value: bOff, error: '' }; if (uOff > off) return { ok: false, value: 0, error: 'mid' }; const [u, b] = stepCp(s, uOff); uOff += u; bOff += b; } return uOff === off ? { ok: true, value: bOff, error: '' } : { ok: false, value: 0, error: 'mid' }; };",
      ].join("\n"),
    };
  }
  if (url === "tynel-stdlib:io") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "import fs from 'node:fs';",
        "export const writeStdout = (s) => { process.stdout.write(s); };",
        "export const writeStdoutLine = (s) => { process.stdout.write(s + \"\\n\"); };",
        "export const writeStderr = (s) => { process.stderr.write(s); };",
        "export const writeStderrLine = (s) => { process.stderr.write(s + \"\\n\"); };",
        "export const readStdinAll = () => { try { return { ok: true, value: fs.readFileSync(0, 'utf8'), eof: true, error: '' }; } catch (e) { return { ok: false, value: '', eof: false, error: String(e) }; } };",
        "export const readStdinLine = () => { const all = readStdinAll(); return all; };",
        "export const readStdinBytes = () => { try { return { ok: true, value: { buf: fs.readFileSync(0) }, eof: true, error: '' }; } catch (e) { return { ok: false, value: { buf: Buffer.alloc(0) }, eof: false, error: String(e) }; } };",
      ].join("\n"),
    };
  }
  if (url === "tynel-stdlib:process") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "import { spawnSync } from 'node:child_process';",
        "export const argCount = () => process.argv.length > 2 ? process.argv.length - 2 : 0;",
        "export const argAt = (i) => { const idx = Math.trunc(i); if (!Number.isInteger(i) || idx < 0 || idx >= argCount()) process.exit(6); return process.argv[2 + idx]; };",
        "export const args = () => process.argv.slice(2);",
        "export const getEnv = (k) => Object.prototype.hasOwnProperty.call(process.env, k) ? process.env[k] : undefined;",
        "export const envKeys = () => Object.keys(process.env).sort();",
        "export const cwd = () => { try { return { ok: true, value: process.cwd(), error: '' }; } catch (e) { return { ok: false, value: '', error: String(e) }; } };",
        "export const exec = (opts) => { if (!opts.program) return { ok: false, exitCode: -1, stdout: '', stderr: '', timedOut: false, errorMessage: 'empty' }; const envObj = opts.clearEnv ? {} : { ...process.env }; for (const item of opts.env) { const idx = item.indexOf('='); if (idx <= 0) return { ok: false, exitCode: -1, stdout: '', stderr: '', timedOut: false, errorMessage: 'bad env' }; envObj[item.slice(0, idx)] = item.slice(idx + 1); } const r = spawnSync(opts.program, opts.args, { cwd: opts.cwd || undefined, env: envObj, input: opts.stdin || undefined, timeout: opts.timeoutMs > 0 ? opts.timeoutMs : undefined, encoding: 'utf8' }); const timedOut = !!(r.error && r.error.code === 'ETIMEDOUT'); if (timedOut) return { ok: false, exitCode: -1, stdout: r.stdout || '', stderr: r.stderr || '', timedOut: true, errorMessage: 'timeout' }; if (r.error) return { ok: false, exitCode: -1, stdout: r.stdout || '', stderr: r.stderr || '', timedOut: false, errorMessage: String(r.error) }; return { ok: r.status === 0, exitCode: r.status ?? -1, stdout: r.stdout || '', stderr: r.stderr || '', timedOut: false, errorMessage: r.status === 0 ? '' : 'exit ' + r.status }; };",
        "export const exit = (code) => { process.exit(code); };",
      ].join("\n"),
    };
  }
  if (url === "tynel-stdlib:collections") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "export const listNew = () => ({ items: [], cap: 0 });",
        "export const listWithCapacity = (c) => { if (!Number.isInteger(c) || c < 0 || c > (1 << 26)) process.exit(6); return { items: [], cap: c }; };",
        "export const listFromArray = (arr) => { const copy = arr.slice(); return { items: copy, cap: copy.length }; };",
        "export const listLen = (l) => l.items.length;",
        "export const listCap = (l) => l.cap;",
        "export const listGet = (l, i) => { if (!Number.isInteger(i) || i < 0 || i >= l.items.length) process.exit(6); return l.items[i]; };",
        "export const listSet = (l, i, v) => { if (!Number.isInteger(i) || i < 0 || i >= l.items.length) process.exit(6); l.items[i] = v; };",
        "export const listPush = (l, v) => { l.items.push(v); if (l.items.length > l.cap) l.cap = l.cap === 0 ? 1 : Math.max(l.items.length, l.cap * 2); return l.items.length; };",
        "export const listPop = (l) => { if (l.items.length === 0) process.exit(6); return l.items.pop(); };",
        "export const listClear = (l) => { l.items.length = 0; };",
        "export const listToArray = (l) => l.items.slice();",
        "export const arrayFilled = (c, v) => { if (!Number.isInteger(c) || c < 0 || c > (1 << 26)) process.exit(6); return Array.from({ length: c }, () => v); };",
        "export const arrayRange = (s, e) => { if (!Number.isInteger(s) || !Number.isInteger(e) || s < -2147483648 || s > 2147483647 || e < -2147483648 || e > 2147483647 || (e > s && e - s > (1 << 26))) process.exit(6); const out = []; for (let i = s; i < e; i++) out.push(i); return out; };",
        "export const arrayAppend = (a, v) => [...a, v];",
        "export const arrayConcat = (l, r) => [...l, ...r];",
        "export const arraySlice = (a, s, e) => a.slice(s, e);",
        "export const arraySliceFrom = (a, s) => a.slice(s);",
        "export const listReverse = (l) => { l.items.reverse(); };",
        "export const listSlice = (l, s, e) => { const copy = l.items.slice(s, e); return { items: copy, cap: copy.length }; };",
        "export const listExtend = (l, items) => { for (const x of items) l.items.push(x); if (l.items.length > l.cap) l.cap = l.items.length; return l.items.length; };",
        "export const listSort = (l, cmp) => { l.items.sort(cmp); };",
        "export const arraySort = (a, cmp) => a.slice().sort(cmp);",
        "export const mapNew = () => new globalThis.Map();",
        "export const mapSet = (m, k, v) => { m.set(k, v); };",
        "export const mapGet = (m, k) => m.get(k);",
        "export const mapHas = (m, k) => m.has(k);",
        "export const mapDelete = (m, k) => m.delete(k);",
        "export const mapSize = (m) => m.size;",
        "export const mapClear = (m) => { m.clear(); };",
        "export const mapKeys = (m) => Array.from(m.keys());",
        "export const mapValues = (m) => Array.from(m.values());",
        "export const setNew = () => new globalThis.Set();",
        "export const setAdd = (s, v) => { if (s.has(v)) return false; s.add(v); return true; };",
        "export const setHas = (s, v) => s.has(v);",
        "export const setDelete = (s, v) => s.delete(v);",
        "export const setSize = (s) => s.size;",
        "export const setClear = (s) => { s.clear(); };",
        "export const setValues = (s) => Array.from(s.values());",
      ].join("\n"),
    };
  }
  if (url === "tynel-stdlib:path") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "import nodePath from \"node:path\";",
        "const p = nodePath.posix;",
        "export const SEP = \"/\";",
        "export const DELIMITER = \":\";",
        "export const join = (a, b) => p.join(a, b);",
        "export const joinAll = (parts) => p.join(...parts);",
        "export const normalize = (s) => p.normalize(s);",
        "export const isAbsolute = (s) => p.isAbsolute(s);",
        "export const dirname = (s) => p.dirname(s);",
        "export const basename = (s) => p.basename(s);",
        "export const basenameWithoutExt = (s, ext) => p.basename(s, ext);",
        "export const extname = (s) => p.extname(s);",
        "export const relative = (from, to) => p.relative(from, to);",
        "export const resolveFrom = (base, target) => { if ((target && target.startsWith('/')) || (base && base.startsWith('/'))) return p.resolve(base, target); const joined = [base, target].filter(Boolean).join('/'); if (!joined) return '.'; const norm = p.normalize(joined); return norm.length > 1 && norm.endsWith('/') ? norm.slice(0, -1) : norm; };",
        "export const parse = (s) => p.parse(s);",
        "export const format = (obj) => p.format(obj);",
      ].join("\n"),
    };
  }
  if (url === "tynel-stdlib:fs") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "import fs from \"node:fs\";",
        "const fail = (err, val) => ({ ok: false, value: val, code: err && err.code ? String(err.code) : \"EIO\", error: String(err) });",
        "const okStatus = () => ({ ok: true, code: \"\", error: \"\" });",
        "const failStatus = (err) => ({ ok: false, code: err && err.code ? String(err.code) : \"EIO\", error: String(err) });",
        "const okVal = (v) => ({ ok: true, value: v, code: \"\", error: \"\" });",
        "const checkPath = (s) => { if (!s || s.indexOf(\"\\u0000\") >= 0) { const e = new Error(\"invalid path\"); e.code = \"EINVAL\"; throw e; } };",
        "export const cwd = () => { try { return okVal(process.cwd()); } catch (e) { return fail(e, \"\"); } };",
        "export const readTextFile = (p) => { try { checkPath(p); return okVal(fs.readFileSync(p, \"utf8\")); } catch (e) { return fail(e, \"\"); } };",
        "export const writeTextFile = (p, c) => { try { checkPath(p); fs.writeFileSync(p, c, \"utf8\"); return okStatus(); } catch (e) { return failStatus(e); } };",
        "export const appendTextFile = (p, c) => { try { checkPath(p); fs.appendFileSync(p, c, \"utf8\"); return okStatus(); } catch (e) { return failStatus(e); } };",
        "export const exists = (p) => { try { checkPath(p); fs.statSync(p); return okVal(true); } catch (e) { if (e && e.code === \"ENOENT\") return okVal(false); return fail(e, false); } };",
        "export const stat = (p) => { try { checkPath(p); const st = fs.statSync(p); return okVal({ isFile: st.isFile(), isDir: st.isDirectory(), size: st.size }); } catch (e) { return fail(e, { isFile: false, isDir: false, size: 0 }); } };",
        "export const readDir = (p) => { try { checkPath(p); return okVal(fs.readdirSync(p).sort()); } catch (e) { return fail(e, []); } };",
        "export const mkdir = (p) => { try { checkPath(p); fs.mkdirSync(p); return okStatus(); } catch (e) { return failStatus(e); } };",
        "export const mkdirAll = (p) => { try { checkPath(p); fs.mkdirSync(p, { recursive: true }); return okStatus(); } catch (e) { return failStatus(e); } };",
        "export const remove = (p) => { try { checkPath(p); fs.rmSync(p); return okStatus(); } catch (e) { return failStatus(e); } };",
        "export const removeAll = (p) => { try { checkPath(p); fs.rmSync(p, { recursive: true, force: true }); return okStatus(); } catch (e) { return failStatus(e); } };",
        "export const rename = (o, n) => { try { checkPath(o); checkPath(n); fs.renameSync(o, n); return okStatus(); } catch (e) { return failStatus(e); } };",
        "export const copyFile = (s, d) => { try { checkPath(s); checkPath(d); fs.copyFileSync(s, d); return okStatus(); } catch (e) { return failStatus(e); } };",
      ].join("\n"),
    };
  }
  if (url === "tynel-stdlib:time") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "export const MILLISECOND = 1;",
        "export const SECOND = 1000;",
        "export const MINUTE = 60000;",
        "export const HOUR = 3600000;",
        "export const DAY = 86400000;",
        "const MIN_MS = -62167219200000;",
        "const MAX_MS = 253402300799999;",
        "const zeroDt = () => ({ year: 0, month: 0, day: 0, hour: 0, minute: 0, second: 0, millisecond: 0, weekday: 0 });",
        "const daysInMonth = (y, m) => m === 2 ? (((y % 4 === 0 && y % 100 !== 0) || y % 400 === 0) ? 29 : 28) : ([4, 6, 9, 11].includes(m) ? 30 : 31);",
        "const clip = (ms) => { if (!Number.isFinite(ms)) return null; const t = Math.trunc(ms); return t >= MIN_MS && t <= MAX_MS ? t : null; };",
        "export const nowUnixMs = () => Date.now();",
        "export const nowUnixSec = () => Math.floor(Date.now() / 1000);",
        "export const monotonicMs = () => performance.now();",
        "export const monotonicNs = () => Math.trunc(performance.now() * 1e6);",
        "export const sleepMs = (ms) => { if (!Number.isFinite(ms) || ms < 0 || ms > 9223372036854) process.exit(6); if (ms === 0) return; const end = performance.now() + ms; while (performance.now() < end) {} };",
        "export const toUtcDateTime = (ms) => { const c = clip(ms); if (c === null) return { ok: false, value: zeroDt(), error: \"out of range\" }; const d = new Date(c); return { ok: true, value: { year: d.getUTCFullYear(), month: d.getUTCMonth() + 1, day: d.getUTCDate(), hour: d.getUTCHours(), minute: d.getUTCMinutes(), second: d.getUTCSeconds(), millisecond: d.getUTCMilliseconds(), weekday: d.getUTCDay() }, error: \"\" }; };",
        "export const fromUtcDateTime = (dt) => { const isInt = (v, lo, hi) => Number.isInteger(v) && v >= lo && v <= hi; if (!isInt(dt.year, 0, 9999) || !isInt(dt.month, 1, 12) || !isInt(dt.day, 1, daysInMonth(dt.year, dt.month)) || !isInt(dt.hour, 0, 23) || !isInt(dt.minute, 0, 59) || !isInt(dt.second, 0, 59) || !isInt(dt.millisecond, 0, 999)) return { ok: false, value: 0, error: \"invalid datetime\" }; const d = new Date(0); d.setUTCFullYear(dt.year, dt.month - 1, dt.day); d.setUTCHours(dt.hour, dt.minute, dt.second, dt.millisecond); return { ok: true, value: d.getTime(), error: \"\" }; };",
        "export const formatUtcIso = (ms) => { const c = clip(ms); if (c === null) return { ok: false, value: \"\", error: \"out of range\" }; return { ok: true, value: new Date(c).toISOString(), error: \"\" }; };",
        "export const parseUtcIso = (s) => { const m = /^(\\d{4})-(\\d{2})-(\\d{2})T(\\d{2}):(\\d{2}):(\\d{2})(?:\\.(\\d{1,9}))?(Z|([+-])(\\d{2}):(\\d{2}))$/.exec(s); if (!m) return { ok: false, value: 0, error: \"bad iso\" }; const y = +m[1], mo = +m[2], day = +m[3], h = +m[4], mi = +m[5], sec = +m[6]; if (mo < 1 || mo > 12 || day < 1 || day > daysInMonth(y, mo) || h > 23 || mi > 59 || sec > 59) return { ok: false, value: 0, error: \"bad date\" }; const ms = m[7] ? Number(m[7].slice(0, 3).padEnd(3, \"0\")) : 0; let off = 0; if (m[8] !== \"Z\") { const oh = +m[10], om = +m[11]; if (oh > 23 || om > 59) return { ok: false, value: 0, error: \"bad tz\" }; off = (oh * 3600 + om * 60) * 1000 * (m[9] === \"-\" ? -1 : 1); } const d = new Date(0); d.setUTCFullYear(y, mo - 1, day); d.setUTCHours(h, mi, sec, ms); const utcMs = d.getTime() - off; if (utcMs < MIN_MS || utcMs > MAX_MS) return { ok: false, value: 0, error: \"out of range\" }; return { ok: true, value: utcMs, error: \"\" }; };",
      ].join("\n"),
    };
  }
  if (url === "tynel-stdlib:test") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "const failNow = (msg) => { process.stderr.write(\"tynel: 断言失败：\" + (msg || \"失败\") + \"\\n\"); process.exit(7); };",
        "export const fail = (m) => failNow(m || \"调用了 fail()\");",
        "export const assert = (c, m) => { if (!c) failNow(m || \"条件为 false\"); };",
        "export const assertTrue = (v) => { if (v !== true) failNow(\"期望 true，实际为 false\"); };",
        "export const assertFalse = (v) => { if (v !== false) failNow(\"期望 false，实际为 true\"); };",
        "export const assertEqualNumber = (a, b) => { if (a !== b) failNow(\"数值不相等\"); };",
        "export const assertNotEqualNumber = (a, b) => { if (a === b) failNow(\"数值不应相等\"); };",
        "export const assertApprox = (a, b, tol) => { if (!Number.isFinite(tol) || tol < 0 || Number.isNaN(a) || Number.isNaN(b) || Math.abs(a - b) > tol) failNow(\"近似比较失败\"); };",
        "export const assertEqualString = (a, b) => { if (a !== b) failNow(\"字符串不相等\"); };",
        "export const assertNotEqualString = (a, b) => { if (a === b) failNow(\"字符串不应相等\"); };",
        "export const assertEqualBool = (a, b) => { if (a !== b) failNow(\"布尔值不相等\"); };",
      ].join("\n"),
    };
  }
  if (url === "tynel-stdlib:bytes") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "const wrap = (buf) => ({ buf: Buffer.from(buf) });",
        "export const bytesNew = (n) => wrap(Buffer.alloc(n));",
        "export const bytesFromUtf8 = (s) => wrap(Buffer.from(s, 'utf8'));",
        "const dec = new TextDecoder('utf-8', { fatal: true });",
        "export const bytesToUtf8 = (b) => { try { return { ok: true, value: dec.decode(b.buf), error: '' }; } catch (e) { return { ok: false, value: '', error: String(e) }; } };",
        "export const bytesFromHex = (s) => { if (s.length % 2 !== 0 || !/^[0-9a-fA-F]*$/.test(s)) return { ok: false, value: wrap(Buffer.alloc(0)), error: 'bad hex' }; return { ok: true, value: wrap(Buffer.from(s, 'hex')), error: '' }; };",
        "export const bytesToHex = (b) => b.buf.toString('hex');",
        "export const bytesLen = (b) => b.buf.length;",
        "export const bytesGet = (b, i) => b.buf[i];",
        "export const bytesSet = (b, i, v) => { b.buf[i] = v; };",
        "export const bytesSlice = (b, s, e) => wrap(b.buf.subarray(s < 0 ? Math.max(0, b.buf.length + s) : Math.min(b.buf.length, s), e < 0 ? Math.max(0, b.buf.length + e) : Math.min(b.buf.length, e)));",
        "export const bytesAppend = (b, v) => { b.buf = Buffer.concat([b.buf, Buffer.from([v])]); return b.buf.length; };",
        "export const bytesConcat = (a, b) => wrap(Buffer.concat([a.buf, b.buf]));",
        "export const bytesEqual = (a, b) => a.buf.equals(b.buf);",
        "export const bytesReadU32LE = (b, off) => b.buf.readUInt32LE(off);",
        "export const bytesWriteU32LE = (b, off, v) => { b.buf.writeUInt32LE(v, off); };",
        "export const bytesReadU32BE = (b, off) => b.buf.readUInt32BE(off);",
        "export const bytesWriteU32BE = (b, off, v) => { b.buf.writeUInt32BE(v, off); };",
      ].join("\n"),
    };
  }
  if (url === "tynel-stdlib:crypto") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "import crypto from 'node:crypto';",
        "export const sha256Hex = (b) => crypto.createHash('sha256').update(b.buf).digest('hex');",
        "export const sha256StringHex = (s) => crypto.createHash('sha256').update(Buffer.from(s, 'utf8')).digest('hex');",
        "export const sha256Bytes = (b) => ({ buf: crypto.createHash('sha256').update(b.buf).digest() });",
      ].join("\n"),
    };
  }
  if (url === "tynel-stdlib:json") {
    return {
      format: "module",
      shortCircuit: true,
      source: [
        "export const jsonNull = () => ({ kind: 'null' });",
        "export const jsonBool = (value) => ({ kind: 'boolean', value });",
        "export const jsonNumber = (value) => ({ kind: 'number', value });",
        "export const jsonString = (value) => ({ kind: 'string', value });",
        "export const jsonArray = (items) => ({ kind: 'array', items });",
        "export const jsonObject = (entries) => ({ kind: 'object', entries });",
        "const toAst = (v) => { if (v === null) return jsonNull(); if (typeof v === 'boolean') return jsonBool(v); if (typeof v === 'number') return jsonNumber(v); if (typeof v === 'string') return jsonString(v); if (Array.isArray(v)) return jsonArray({ items: v.map(toAst), cap: v.length }); const m = new Map(); for (const [k, val] of Object.entries(v)) m.set(k, toAst(val)); return jsonObject(m); };",
        "const fromAst = (v, depth) => { if (depth > 1024) throw new Error('depth'); if (v.kind === 'null') return null; if (v.kind === 'boolean') return v.value; if (v.kind === 'number') { if (!Number.isFinite(v.value)) throw new Error('non-finite'); return Object.is(v.value, -0) ? 0 : v.value; } if (v.kind === 'string') return v.value; if (v.kind === 'array') return v.items.items.map((x) => fromAst(x, depth + 1)); const obj = {}; const ks = Array.from(v.entries.keys()).sort(); for (const k of ks) obj[k] = fromAst(v.entries.get(k), depth + 1); return obj; };",
        "const findErrOffset = (s) => { let i = 0; const ws = () => { while (i < s.length && (s[i] === ' ' || s[i] === '\\t' || s[i] === '\\r' || s[i] === '\\n')) i++; }; const str = () => { i++; while (i < s.length) { const c = s.charCodeAt(i); if (c === 34) { i++; return -1; } if (c < 32) return i; if (c === 92) { i++; if (i >= s.length) return i; const e = s[i]; if (!'\"\\\\/bfnrtu'.includes(e)) return i; i++; if (e === 'u') { for (let k = 0; k < 4; k++) { if (i >= s.length || !/[0-9a-fA-F]/.test(s[i])) return i; i++; } } continue; } i++; } return i; }; const num = () => { if (s[i] === '-') i++; if (i >= s.length || s[i] < '0' || s[i] > '9') return i; if (s[i] === '0') { i++; if (i < s.length && s[i] >= '0' && s[i] <= '9') return i; } else { while (i < s.length && s[i] >= '0' && s[i] <= '9') i++; } if (i < s.length && s[i] === '.') { i++; if (i >= s.length || s[i] < '0' || s[i] > '9') return i; while (i < s.length && s[i] >= '0' && s[i] <= '9') i++; } if (i < s.length && (s[i] === 'e' || s[i] === 'E')) { i++; if (i < s.length && (s[i] === '+' || s[i] === '-')) i++; if (i >= s.length || s[i] < '0' || s[i] > '9') return i; while (i < s.length && s[i] >= '0' && s[i] <= '9') i++; } return -1; }; const lit = (w) => { for (let k = 0; k < w.length; k++) { if (i >= s.length || s[i] !== w[k]) return i; i++; } return -1; }; const val = () => { ws(); if (i >= s.length) return i; const c = s[i]; if (c === '\"') return str(); if (c === '-' || (c >= '0' && c <= '9')) return num(); if (c === 't') return lit('true'); if (c === 'f') return lit('false'); if (c === 'n') return lit('null'); if (c === '[') { i++; ws(); if (i < s.length && s[i] === ']') { i++; return -1; } while (true) { const r = val(); if (r >= 0) return r; ws(); if (i < s.length && s[i] === ',') { i++; continue; } if (i < s.length && s[i] === ']') { i++; return -1; } return i; } } if (c === '{') { i++; ws(); if (i < s.length && s[i] === '}') { i++; return -1; } while (true) { ws(); if (i >= s.length || s[i] !== '\"') return i; const rk = str(); if (rk >= 0) return rk; ws(); if (i >= s.length || s[i] !== ':') return i; i++; const rv = val(); if (rv >= 0) return rv; ws(); if (i < s.length && s[i] === ',') { i++; continue; } if (i < s.length && s[i] === '}') { i++; return -1; } return i; } } return i; }; const r = val(); if (r >= 0) return r; ws(); return i; };",
        "const calcPos = (s, e) => { const msg = String(e); const mPos = /position (\\d+)/.exec(msg); const mLC = /line (\\d+) column (\\d+)/.exec(msg); const offset = mPos ? Number(mPos[1]) : findErrOffset(s); if (mPos && mLC) return { offset, line: Number(mLC[1]), column: Number(mLC[2]) }; let line = 1, col = 1; for (let i = 0; i < offset && i < s.length; i++) { if (s[i] === '\\n') { line++; col = 1; } else { col++; } } return { offset, line, column: col }; };",
        "export const parseJson = (s) => { try { return { ok: true, value: toAst(JSON.parse(s)), errorMessage: '', offset: 0, line: 0, column: 0 }; } catch (e) { const p = calcPos(s, e); return { ok: false, value: jsonNull(), errorMessage: String(e), offset: p.offset, line: p.line, column: p.column }; } };",
        "export const stringifyJson = (v) => { try { return { ok: true, value: JSON.stringify(fromAst(v, 0)), errorMessage: '', offset: 0, line: 0, column: 0 }; } catch (e) { return { ok: false, value: '', errorMessage: String(e), offset: 0, line: 0, column: 0 }; } };",
        "export const stringifyJsonPretty = (v, indent) => { if (!Number.isInteger(indent) || indent < 0 || indent > 16) return { ok: false, value: '', errorMessage: 'bad indent', offset: 0, line: 0, column: 0 }; try { return { ok: true, value: JSON.stringify(fromAst(v, 0), null, indent), errorMessage: '', offset: 0, line: 0, column: 0 }; } catch (e) { return { ok: false, value: '', errorMessage: String(e), offset: 0, line: 0, column: 0 }; } };",
      ].join("\n"),
    };
  }
  return nextLoad(url, context);
}
`
	register := "import { register } from \"node:module\";\nregister(\"./hooks.mjs\", import.meta.url);\n"
	if err := os.WriteFile(hooksPath, []byte(hooks), 0o600); err != nil {
		t.Fatalf("写入 Node stdlib hook 失败：%v", err)
	}
	if err := os.WriteFile(registerPath, []byte(register), 0o600); err != nil {
		t.Fatalf("写入 Node stdlib register 失败：%v", err)
	}
	return runNodeWithArgs(t, node, "--experimental-strip-types", "--import", registerPath, file)
}

func runNodeWithArgs(t *testing.T, node string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node 运行 %v 失败：%v\n%s", args, err, stderr.String())
	}
	return stdout.String()
}

// normalizeSpelling 把 Tynel 的特殊值拼写换成 JavaScript 的写法。
func normalizeSpelling(out string) string {
	out = strings.ReplaceAll(out, "-Infinity", "-Inf")
	out = strings.ReplaceAll(out, "+Infinity", "+Inf")
	out = strings.ReplaceAll(out, "-Inf", "-Infinity")
	out = strings.ReplaceAll(out, "+Inf", "Infinity")
	return out
}

func tynelBin(root string) string {
	return filepath.Join(root, "bin", toolchain.HostBinaryRelPath("tynel"))
}
