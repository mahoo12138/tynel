// Package c99 实现不依赖 Go Runtime 的独立 C99 原生差分后端（NIR Schema 7 → C99 → 原生机器码）。
//
// 本后端严格遵循 compiler/backend.Backend 窄接口与 Runtime ABI v4（tynel-runtime-abi/4），
// 直接消费已验证的 NIR Schema 7 JSON 快照，经由系统 C99 编译器（cc）产出零 Go Runtime 依赖的
// 独立原生可执行文件，并与 gofork 生产后端保持全量语义与能力矩阵对齐。
package c99

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/Mahoo12138/tynel/compiler/abi"
	"github.com/Mahoo12138/tynel/compiler/backend"
	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/nir"
)

const BackendName = "c99"

// theoreticalTargets 是 C99 后端理论支持的 POSIX 目标集合。
var theoreticalTargets = []string{
	"darwin/arm64",
	"darwin/amd64",
	"linux/amd64",
	"linux/arm64",
	"windows/amd64",
}

// FeatureMatrix 返回 C99 后端对 NIR Schema 7 类型、语句操作码、表达式操作码与语言特性的支持矩阵。
// 静态类型能力（如 intersection）在 SEMA / Lower 阶段完全求值并展平，标记为 SupportErased。
func FeatureMatrix() *backend.FeatureMatrix {
	return &backend.FeatureMatrix{
		TypeKinds: map[string]backend.SupportLevel{
			nir.TypeKindObject:        backend.SupportFull,
			nir.TypeKindArray:         backend.SupportFull,
			nir.TypeKindTuple:         backend.SupportFull,
			nir.TypeKindUnion:         backend.SupportFull,
			nir.TypeKindList:          backend.SupportFull,
			nir.TypeKindMap:           backend.SupportFull,
			nir.TypeKindSet:           backend.SupportFull,
			nir.TypeKindStringBuilder: backend.SupportFull,
			nir.TypeKindBytes:         backend.SupportFull,
			nir.TypeKindError:         backend.SupportFull,
			nir.TypeKindPromise:       backend.SupportFull,
			nir.TypeKindIntersect:     backend.SupportErased,
			nir.TypeKindFunction:      backend.SupportFull,
			nir.TypeKindConstructor:   backend.SupportFull,
		},
		StmtOps: map[string]backend.SupportLevel{
			nir.OpReturn:       backend.SupportFull,
			nir.OpPrint:        backend.SupportFull,
			nir.OpLet:          backend.SupportFull,
			nir.OpDiscard:      backend.SupportFull,
			nir.OpIf:           backend.SupportFull,
			nir.OpShort:        backend.SupportFull,
			nir.OpSelect:       backend.SupportFull,
			nir.OpSet:          backend.SupportFull,
			nir.OpSetGlobal:    backend.SupportFull,
			nir.OpSetField:     backend.SupportFull,
			nir.OpSetIndex:     backend.SupportFull,
			nir.OpObject:       backend.SupportFull,
			nir.OpArray:        backend.SupportFull,
			nir.OpTuple:        backend.SupportFull,
			nir.OpIndex:        backend.SupportFull,
			nir.OpWrap:         backend.SupportFull,
			nir.OpUnwrap:       backend.SupportFull,
			nir.OpWhile:        backend.SupportFull,
			nir.OpBreak:        backend.SupportFull,
			nir.OpContinue:     backend.SupportFull,
			nir.OpAlloc:        backend.SupportFull,
			nir.OpClosure:      backend.SupportFull,
			nir.OpThrow:        backend.SupportFull,
			nir.OpTry:          backend.SupportFull,
			nir.OpErrorAttach:  backend.SupportFull,
			nir.OpErrorSetName: backend.SupportFull,
			nir.OpErrorUnwrap:  backend.SupportFull,
			nir.OpClass:        backend.SupportFull,
		},
		ExprOps: map[string]backend.SupportLevel{
			nir.OpNumber:            backend.SupportFull,
			nir.OpBool:              backend.SupportFull,
			nir.OpString:            backend.SupportFull,
			nir.OpNull:              backend.SupportFull,
			nir.OpUndefined:         backend.SupportFull,
			nir.OpParam:             backend.SupportFull,
			nir.OpLocal:             backend.SupportFull,
			nir.OpGlobal:            backend.SupportFull,
			nir.OpCall:              backend.SupportFull,
			nir.OpBinary:            backend.SupportFull,
			nir.OpConcat:            backend.SupportFull,
			nir.OpStrlen:            backend.SupportFull,
			nir.OpLen:               backend.SupportFull,
			nir.OpField:             backend.SupportFull,
			nir.OpIs:                backend.SupportFull,
			nir.OpCompare:           backend.SupportFull,
			nir.OpNot:               backend.SupportFull,
			nir.OpUnary:             backend.SupportFull,
			nir.OpFunc:              backend.SupportFull,
			nir.OpInvoke:            backend.SupportFull,
			nir.OpNative:            backend.SupportFull,
			nir.OpToString:          backend.SupportFull,
			nir.OpNewError:          backend.SupportFull,
			nir.OpErrorClassID:      backend.SupportFull,
			nir.OpAwait:             backend.SupportFull,
			nir.OpPromiseResolve:    backend.SupportFull,
			nir.OpPromiseReject:     backend.SupportFull,
			nir.OpPromiseAll:        backend.SupportFull,
			nir.OpPromiseRace:       backend.SupportFull,
			nir.OpPromiseAllSettled: backend.SupportFull,
			nir.OpConstruct:         backend.SupportFull,
			nir.OpInstanceOf:        backend.SupportFull,
		},
		Features: map[string]backend.SupportLevel{
			"basic-types":  backend.SupportFull,
			"control-flow": backend.SupportFull,
			"objects":      backend.SupportFull,
			"arrays":       backend.SupportFull,
			"tuples":       backend.SupportFull,
			"unions":       backend.SupportFull,
			"strings":      backend.SupportFull,
			"async":             backend.SupportFull,
			"closures":          backend.SupportFull,
			"exceptions":        backend.SupportFull,
			"native-abi":        backend.SupportFull,
			"collections":       backend.SupportFull,
			"gc":                  backend.SupportFull,
			"arena-short-lived":   backend.SupportFull,
			"first-class-classes": backend.SupportFull,
			"dynamic-class-gc":    backend.SupportFull,
		},
	}
}

// Capabilities 返回 C99 后端的能力描述（区分理论支持目标、本机可用目标与 NIR 特性矩阵）。
func lookupHostCC() (string, error) {
	for _, name := range []string{"cc", "gcc", "clang"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("exec: cc/gcc/clang not found in PATH")
}

func Capabilities() backend.Capabilities {
	var avail []string
	if ccPath, err := lookupHostCC(); err == nil {
		avail = detectAvailableTargets(ccPath)
	}
	return backend.Capabilities{
		Name:              BackendName,
		ABIVersion:        abi.VersionV4String(),
		NIRContract:       nir.ContractVersion,
		RequiresGoRuntime: false,
		Targets:           append([]string{}, theoreticalTargets...),
		AvailableTargets:  avail,
		Features:          FeatureMatrix(),
	}
}

// Register 显式向全局后端注册表注册 C99 内置后端。
func Register() {
	backend.Register(Capabilities(), func() backend.Backend {
		return New()
	})
}

// Backend 实现基于 C99 + 系统 cc 的零 Go Runtime 原生后端。
type Backend struct{}

// New 创建 C99 原生后端实例。
func New() *Backend { return &Backend{} }

// Name 返回后端稳定标识。
func (b *Backend) Name() string { return BackendName }

type preparedState struct {
	ccPath           string
	ccSHA256         string
	availableTargets []string
}

func targetEnvVar(target string) string {
	norm := strings.ToUpper(strings.ReplaceAll(target, "/", "_"))
	return "TYNEL_C99_CC_" + norm
}

func isClang(ccPath string) bool {
	out, err := exec.Command(ccPath, "--version").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "clang")
}

func detectAvailableTargets(hostCC string) []string {
	hostTarget := runtime.GOOS + "/" + runtime.GOARCH
	seen := map[string]bool{hostTarget: true}
	avail := []string{hostTarget}

	// macOS 上的 Apple clang 原生支持通过 -arch 交叉编译 darwin/amd64 与 darwin/arm64。
	if runtime.GOOS == "darwin" && isClang(hostCC) {
		for _, dt := range []string{"darwin/arm64", "darwin/amd64"} {
			if !seen[dt] {
				seen[dt] = true
				avail = append(avail, dt)
			}
		}
	}

	// 显式配置的交叉编译器（TYNEL_C99_CC_<GOOS>_<GOARCH>）。
	for _, t := range theoreticalTargets {
		if seen[t] {
			continue
		}
		if custom := strings.TrimSpace(os.Getenv(targetEnvVar(t))); custom != "" {
			if _, err := exec.LookPath(custom); err == nil {
				seen[t] = true
				avail = append(avail, t)
			}
		}
	}
	return avail
}

func resolveTargetCompiler(target, hostCC string, available []string) (string, []string, error) {
	hostTarget := runtime.GOOS + "/" + runtime.GOARCH
	if target == "" || target == hostTarget {
		return hostCC, nil, nil
	}
	if custom := strings.TrimSpace(os.Getenv(targetEnvVar(target))); custom != "" {
		resolved, err := exec.LookPath(custom)
		if err != nil {
			return "", nil, diagnostic.New(diagnostic.Environment, "c99.cross-cc-missing",
				"目标 %q 配置的交叉编译器 %q 不可用", target, custom).WithDetail(err.Error())
		}
		return resolved, nil, nil
	}
	if runtime.GOOS == "darwin" && isClang(hostCC) {
		switch target {
		case "darwin/amd64":
			return hostCC, []string{"-arch", "x86_64"}, nil
		case "darwin/arm64":
			return hostCC, []string{"-arch", "arm64"}, nil
		}
	}
	return "", nil, backend.ValidateTarget(BackendName, target, available)
}

// Prepare 查找并校验本机 C99 编译器（cc/gcc/clang）并探测当前工具链实际可用目标。
func (b *Backend) Prepare(_ string) (*backend.Prepared, error) {
	ccPath, err := lookupHostCC()
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "c99.no-cc", "找不到本机 C99 编译器 cc/gcc/clang").WithDetail(err.Error())
	}
	ccSHA, err := hashFile(ccPath)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "c99.cc-unreadable", "无法读取 C 编译器 %s", ccPath).WithDetail(err.Error())
	}
	target := runtime.GOOS + "/" + runtime.GOARCH
	avail := detectAvailableTargets(ccPath)
	abiHash := sha256Hex([]byte(abi.EmitCHeaderV4()))
	return &backend.Prepared{
		Backend: BackendName,
		Config: backend.Config{
			Target:     target,
			SupportDir: "c99-inline-abi-v4",
			CGOEnabled: "0",
		},
		Toolchain: backend.ToolchainIdentity{
			ToolchainVersion: "tynel-c99-poc/1",
			BuildMode:        "c99-native",
			UpstreamGo:       "none",
			PatchSetSHA256:   abiHash,
			RuntimeSHA256:    abiHash,
			GoSHA256:         ccSHA,
			CompilerSHA256:   ccSHA,
			ToolexecSHA256:   abiHash,
			SupportSHA256:    abiHash,
		},
		Routes: backend.ToolRoutes{
			Compile: ccPath,
			Link:    ccPath,
		},
		AvailableTargets: avail,
		State:            &preparedState{ccPath: ccPath, ccSHA256: ccSHA, availableTargets: avail},
	}, nil
}

// VerifyPostBuild 复核 cc 编译器未被中途替换。
func (b *Backend) VerifyPostBuild(prepared *backend.Prepared) error {
	st, ok := prepared.State.(*preparedState)
	if !ok || st == nil {
		return diagnostic.New(diagnostic.Internal, "c99.bad-state", "C99 后端缺少准备状态")
	}
	got, err := hashFile(st.ccPath)
	if err != nil {
		return diagnostic.New(diagnostic.Environment, "c99.cc-unreadable", "构建后无法复核 %s", st.ccPath).WithDetail(err.Error())
	}
	if got != st.ccSHA256 {
		return diagnostic.New(diagnostic.Environment, "c99.cc-drifted", "C 编译器 %s 在构建期间发生变化", st.ccPath)
	}
	return nil
}

// Build 将已验证的 NIR Schema 6 快照编译为独立原生可执行文件。
func (b *Backend) Build(ctx context.Context, prepared *backend.Prepared, req backend.Request) (*backend.Result, error) {
	st, ok := prepared.State.(*preparedState)
	if !ok || st == nil {
		return nil, diagnostic.New(diagnostic.Internal, "c99.bad-state", "C99 后端缺少准备状态")
	}
	reqTarget := req.Target
	if reqTarget == "" {
		reqTarget = prepared.Config.Target
	}
	ccBin, extraFlags, err := resolveTargetCompiler(reqTarget, st.ccPath, st.availableTargets)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(req.SnapshotPath)
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "c99.snapshot-unreadable", "无法读取 NIR 快照 %s", req.SnapshotPath).WithDetail(err.Error())
	}
	mod, err := nir.DecodeBytes(data, nir.DefaultLimits())
	if err != nil {
		return nil, err
	}
	if err := nir.Verify(mod); err != nil {
		return nil, err
	}
	cSrc, err := EmitC99(mod)
	if err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp("", "tynel-c99-*")
	if err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "c99.tmpdir-failed", "无法创建 C99 临时构建目录").WithDetail(err.Error())
	}
	defer os.RemoveAll(tmpDir)

	srcFile := filepath.Join(tmpDir, "module.c")
	if err := os.WriteFile(srcFile, []byte(cSrc), 0o600); err != nil {
		return nil, diagnostic.New(diagnostic.Environment, "c99.write-failed", "无法写入 C99 临时源码").WithDetail(err.Error())
	}
	if ctx == nil {
		ctx = context.Background()
	}
	args := []string{"-std=c99", "-pedantic-errors", "-O2"}
	if strings.HasPrefix(reqTarget, "windows/") {
		args = append(args, extraFlags...)
		args = append(args, "-o", req.OutputPath, srcFile, "-lm", "-lws2_32", "-lshell32")
	} else {
		args = append(args, "-pthread")
		args = append(args, extraFlags...)
		args = append(args, "-o", req.OutputPath, srcFile, "-lm")
	}
	cmd := exec.CommandContext(ctx, ccBin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, diagnostic.New(diagnostic.Internal, "c99.compile-failed", "C99 后端编译链接失败").WithDetail(stderr.String())
	}
	routes := prepared.Routes
	routes.Compile = ccBin
	routes.Link = ccBin
	return &backend.Result{
		BuildTag: "c99-abi-v4",
		Routes:   routes,
	}, nil
}

// EmitC99 将已验证的 NIR Schema 6 模块翻译为自包含的 C99 源码（嵌入 Runtime ABI v2 头）。
func EmitC99(mod *nir.Module) (string, error) {
	if err := checkNIRSupport(BackendName, FeatureMatrix(), mod); err != nil {
		return "", err
	}
	e := &emitter{
		mod:                   mod,
		types:                 make(map[int]*nir.TypeDef, len(mod.Types)),
		funcs:                 make(map[string]*nir.Function, len(mod.Functions)),
		globals:               make(map[string]int, len(mod.Globals)),
		strPool:               make(map[string]string),
		funcThunks:            make(map[string]string),
		promiseBoxHelpers:     make(map[int]string),
		promiseUnboxHelpers:   make(map[int]string),
		promiseAllHelpers:     make(map[int]string),
		promiseSettledHelpers: make(map[int]string),
		collHelpers:           make(map[string]string),
	}
	for i := range mod.Types {
		e.types[mod.Types[i].ID] = &mod.Types[i]
	}
	for i := range mod.Functions {
		e.funcs[mod.Functions[i].Name] = &mod.Functions[i]
	}
	for _, g := range mod.Globals {
		e.globals[g.Name] = g.Type
	}
	return e.emit()
}

type c99TryCtx struct {
	id         int
	actVar     string
	targetVar  string
	retVar     string
	endLabel   string
	innerLoops map[int]bool
}

type emitter struct {
	mod                   *nir.Module
	types                 map[int]*nir.TypeDef
	funcs                 map[string]*nir.Function
	globals               map[string]int
	locals                map[string]int
	params                map[string]int
	tmpIdx                int
	cloIdx                int
	tryIdx                int
	curFuncResult         int
	curFuncAsync          bool
	curFuncPromiseType    int
	curFuncHasSetjmp      bool
	mutatedLocals         map[string]bool
	boxedLocals           map[string]bool
	tryStack              []*c99TryCtx
	exprPre               *strings.Builder
	exprIndent            string
	strPool               map[string]string
	strDecls              []string
	funcThunks            map[string]string
	cloDecls              []string
	promiseBoxHelpers     map[int]string
	promiseUnboxHelpers   map[int]string
	promiseAllHelpers     map[int]string
	promiseSettledHelpers map[int]string
	collHelpers           map[string]string
	usedNatives           bool
}

func isPureConstantExpr(ex *nir.Expr) bool {
	if ex == nil {
		return true
	}
	switch ex.Op {
	case nir.OpNumber, nir.OpBool, nir.OpString, nir.OpNull, nir.OpUndefined, nir.OpFunc:
		return true
	default:
		return false
	}
}

func (e *emitter) emitExprInto(b *strings.Builder, indent string, ex *nir.Expr) (string, int, error) {
	prevPre := e.exprPre
	prevIndent := e.exprIndent
	e.exprPre = b
	e.exprIndent = indent
	expr, typ, err := e.emitExpr(ex)
	e.exprPre = prevPre
	e.exprIndent = prevIndent
	return expr, typ, err
}

func (e *emitter) materializeExpr(ex *nir.Expr) (string, int, error) {
	expr, typ, err := e.emitExpr(ex)
	if err != nil {
		return "", 0, err
	}
	if e.exprPre == nil || typ == nir.TypeVoid || isPureConstantExpr(ex) {
		return expr, typ, nil
	}
	ct, err := e.cType(typ)
	if err != nil {
		return "", 0, err
	}
	e.tmpIdx++
	tmp := fmt.Sprintf("_ev_%d", e.tmpIdx)
	fmt.Fprintf(e.exprPre, "%s%s %s = %s;\n", e.exprIndent, ct, tmp, expr)
	e.exprPre.WriteString(e.emitGCRootReg(tmp, typ, e.exprIndent))
	return tmp, typ, nil
}

func (e *emitter) materializeExprInto(b *strings.Builder, indent string, ex *nir.Expr) (string, int, error) {
	prevPre := e.exprPre
	prevIndent := e.exprIndent
	e.exprPre = b
	e.exprIndent = indent
	expr, typ, err := e.materializeExpr(ex)
	e.exprPre = prevPre
	e.exprIndent = prevIndent
	return expr, typ, err
}

func (e *emitter) emit() (string, error) {
	var b strings.Builder
	b.WriteString("#ifdef __linux__\n#ifndef _XOPEN_SOURCE\n#define _XOPEN_SOURCE 700\n#endif\n#endif\n#ifndef _POSIX_C_SOURCE\n#define _POSIX_C_SOURCE 200809L\n#endif\n")
	b.WriteString(abi.EmitCHeaderV4())
	b.WriteString("\n#ifdef _WIN32\n#ifndef _WIN32_WINNT\n#define _WIN32_WINNT 0x0600\n#endif\n#ifndef WIN32_LEAN_AND_MEAN\n#define WIN32_LEAN_AND_MEAN\n#endif\n#include <winsock2.h>\n#include <ws2tcpip.h>\n#include <windows.h>\n#include <process.h>\n#include <shellapi.h>\n#include <fcntl.h>\n#include <io.h>\n#include <direct.h>\n#include <sys/stat.h>\n#endif\n#include <math.h>\n#include <setjmp.h>\n#include <stdio.h>\n#include <stdlib.h>\n#include <string.h>\n#if defined(_WIN64) && defined(__MINGW32__)\n#define TYNEL_SETJMP(env) _setjmp((env), NULL)\n#else\n#define TYNEL_SETJMP(env) setjmp((env))\n#endif\n\n")
	b.WriteString(c99GCHelpers)
	b.WriteString("\n")
	b.WriteString(c99RuntimeHelpers)

	// 1. 前向声明全部复合结构体
	for _, td := range e.mod.Types {
		switch td.Kind {
		case nir.TypeKindObject:
			fmt.Fprintf(&b, "typedef struct TynelObj_%d TynelObj_%d;\n", td.ID, td.ID)
		case nir.TypeKindTuple:
			fmt.Fprintf(&b, "typedef struct TynelTup_%d TynelTup_%d;\n", td.ID, td.ID)
		case nir.TypeKindUnion:
			fmt.Fprintf(&b, "typedef struct TynelUnion_%d TynelUnion_%d;\n", td.ID, td.ID)
		}
	}
	b.WriteString("\n")

	// 2. 定义复合结构体布局
	for _, td := range e.mod.Types {
		switch td.Kind {
		case nir.TypeKindObject:
			fmt.Fprintf(&b, "struct TynelObj_%d {\n  TynelObjectHeader header;\n", td.ID)
			for _, p := range td.Properties {
				ct, err := e.cType(p.Type)
				if err != nil {
					return "", err
				}
				fmt.Fprintf(&b, "  %s f_%s;\n", ct, mangle(p.Name))
			}
			b.WriteString("};\n")
		case nir.TypeKindTuple:
			fmt.Fprintf(&b, "struct TynelTup_%d {\n  TynelObjectHeader header;\n", td.ID)
			for i, elem := range td.Elements {
				ct, err := e.cType(elem)
				if err != nil {
					return "", err
				}
				fmt.Fprintf(&b, "  %s e_%d;\n", ct, i)
			}
			b.WriteString("};\n")
		case nir.TypeKindUnion:
			fmt.Fprintf(&b, "struct TynelUnion_%d {\n  TynelObjectHeader header;\n  int32_t tag;\n  union {\n", td.ID)
			for _, m := range td.Members {
				if m == nir.TypeNull || m == nir.TypeUndefined {
					continue
				}
				ct, err := e.cType(m)
				if err != nil {
					return "", err
				}
				fmt.Fprintf(&b, "    %s m_%d;\n", ct, m)
			}
			b.WriteString("  } v;\n};\n")
		case nir.TypeKindArray:
			// 使用统一 TynelSlice
		case nir.TypeKindError, nir.TypeKindPromise, nir.TypeKindList, nir.TypeKindMap, nir.TypeKindSet, nir.TypeKindBytes, nir.TypeKindStringBuilder:
			// 使用 Runtime ABI v4 标准结构体布局
		case nir.TypeKindFunction:
			// 使用统一 TynelClosure，并为该签名的间接调用生成静态分发辅助函数。
			retCT, err := e.cType(td.Result)
			if err != nil {
				return "", err
			}
			paramDecls := []string{"TynelClosure _clo"}
			fnPtrParams := []string{"void*"}
			callArgs := []string{"_clo.env"}
			for i, pid := range td.Params {
				pt, err := e.cType(pid)
				if err != nil {
					return "", err
				}
				pname := fmt.Sprintf("_p%d", i)
				paramDecls = append(paramDecls, fmt.Sprintf("%s %s", pt, pname))
				fnPtrParams = append(fnPtrParams, pt)
				callArgs = append(callArgs, pname)
			}
			fnPtrType := fmt.Sprintf("%s (*)(%s)", retCT, strings.Join(fnPtrParams, ", "))
			fmt.Fprintf(&b, "static %s tynel_invoke_%d(%s) {\n", retCT, td.ID, strings.Join(paramDecls, ", "))
			if td.Result == nir.TypeVoid {
				fmt.Fprintf(&b, "  ((%s)_clo.code)(%s);\n}\n", fnPtrType, strings.Join(callArgs, ", "))
			} else {
				fmt.Fprintf(&b, "  return ((%s)_clo.code)(%s);\n}\n", fnPtrType, strings.Join(callArgs, ", "))
			}
		case nir.TypeKindConstructor:
			if err := e.emitConstructorHelpers(&b, td); err != nil {
				return "", err
			}
		default:
			return "", diagnostic.New(diagnostic.Capability, "c99.unsupported-type", "C99 后端原型暂不支持复合类型 %q", td.Kind)
		}
	}
	b.WriteString("\n")

	// 3. 全局槽位
	for _, g := range e.mod.Globals {
		ct, err := e.cType(g.Type)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "static %s g_%s;\n", ct, mangle(g.Name))
	}
	if len(e.mod.Globals) > 0 {
		b.WriteString("\n")
	}

	// 4. 函数前向声明
	for i := range e.mod.Functions {
		fn := &e.mod.Functions[i]
		sig, err := e.funcSig(fn)
		if err != nil {
			return "", err
		}
		b.WriteString(sig + ";\n")
	}
	b.WriteString("\n")

	// 5. 先生成函数体以收集字符串字面量，再在文件作用域输出静态常量池，
	// 保证所有字符串字面量具备静态存储期，避免函数返回局部 compound literal 悬空指针。
	var funcBuf strings.Builder
	for i := range e.mod.Functions {
		fn := &e.mod.Functions[i]
		sig, err := e.funcSig(fn)
		if err != nil {
			return "", err
		}
		e.locals = make(map[string]int)
		e.params = make(map[string]int, len(fn.Params))
		e.curFuncHasSetjmp = fn.Async || hasOpTry(fn.Body)
		e.mutatedLocals = make(map[string]bool)
		e.boxedLocals = make(map[string]bool)
		if e.curFuncHasSetjmp {
			collectMutatedLocals(fn.Body, e.mutatedLocals)
		}
		e.tryStack = nil
		for _, p := range fn.Params {
			e.params[p.Name] = p.Type
		}
		if fn.Async {
			pDef, ok := e.types[fn.Result]
			if !ok || pDef.Kind != nir.TypeKindPromise {
				return "", diagnostic.New(diagnostic.Internal, "c99.bad-async-result", "async 函数 %q 的返回类型 %d 不是 promise", fn.Name, fn.Result)
			}
			e.curFuncAsync = true
			e.curFuncPromiseType = fn.Result
			e.curFuncResult = pDef.Element
			funcBuf.WriteString(sig + " {\n")
			funcBuf.WriteString("  TynelGCRootNode* _gc_fn_base = tynel_gc_root_top;\n  (void)_gc_fn_base;\n")
			for _, p := range fn.Params {
				funcBuf.WriteString(e.emitGCRootReg("p_"+mangle(p.Name), p.Type, "  "))
			}
			funcBuf.WriteString("  TynelTryFrame _async_frame;\n")
			funcBuf.WriteString("  _async_frame.prev = tynel_try_top;\n")
			funcBuf.WriteString("  _async_frame.caught = NULL;\n")
			funcBuf.WriteString("  _async_frame.gc_root_top = tynel_gc_root_top;\n")
			funcBuf.WriteString("  tynel_try_top = &_async_frame;\n")
			funcBuf.WriteString("  if (TYNEL_SETJMP(_async_frame.env) == 0) {\n")
			for _, st := range fn.Body {
				code, err := e.emitStmt(st, "    ")
				if err != nil {
					return "", err
				}
				funcBuf.WriteString(code)
			}
			funcBuf.WriteString("    if (tynel_try_top == &_async_frame) tynel_try_top = _async_frame.prev;\n")
			funcBuf.WriteString("    tynel_gc_root_top = _gc_fn_base;\n")
			fmt.Fprintf(&funcBuf, "    return tynel_promise_resolved(%d, NULL);\n", fn.Result)
			funcBuf.WriteString("  } else {\n")
			funcBuf.WriteString("    if (tynel_try_top == &_async_frame) tynel_try_top = _async_frame.prev;\n")
			funcBuf.WriteString("    tynel_gc_root_top = _gc_fn_base;\n")
			fmt.Fprintf(&funcBuf, "    return tynel_promise_rejected(%d, _async_frame.caught);\n", fn.Result)
			funcBuf.WriteString("  }\n}\n\n")
		} else {
			e.curFuncAsync = false
			e.curFuncPromiseType = 0
			e.curFuncResult = fn.Result
			funcBuf.WriteString(sig + " {\n")
			funcBuf.WriteString("  TynelGCRootNode* _gc_fn_base = tynel_gc_root_top;\n  (void)_gc_fn_base;\n")
			for _, p := range fn.Params {
				funcBuf.WriteString(e.emitGCRootReg("p_"+mangle(p.Name), p.Type, "  "))
			}
			for _, st := range fn.Body {
				code, err := e.emitStmt(st, "  ")
				if err != nil {
					return "", err
				}
				funcBuf.WriteString(code)
			}
			if fn.Result == nir.TypeVoid {
				funcBuf.WriteString("  tynel_gc_root_top = _gc_fn_base;\n")
			}
			funcBuf.WriteString("}\n\n")
		}
	}

	if len(e.strDecls) > 0 {
		for _, decl := range e.strDecls {
			b.WriteString(decl)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	if e.usedNatives {
		b.WriteString(c99NativeHelpers)
		b.WriteByte('\n')
		b.WriteString(c99NativeExtHelpers)
		b.WriteByte('\n')
		b.WriteString(c99NativeP4Helpers)
		b.WriteByte('\n')
		b.WriteString(c99NativeSysHelpers)
		b.WriteByte('\n')
		b.WriteString(c99RegexHelpers)
		b.WriteByte('\n')
		b.WriteString(c99AsyncSyncHelpers)
		b.WriteByte('\n')
		b.WriteString(c99NetHelpers)
		b.WriteByte('\n')
	}
	if len(e.cloDecls) > 0 {
		for _, decl := range e.cloDecls {
			b.WriteString(decl)
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	b.WriteString(funcBuf.String())

	// 6. C 入口 main：注册退出清理钩子、登记全局 GC 根并调用 NIR Entry，退出前释放全部 GC 堆块。
	entryCall := fmt.Sprintf("fn_%s()", mangle(e.mod.Entry))
	if entryFn, ok := e.funcs[e.mod.Entry]; ok && entryFn.Async {
		entryCall = fmt.Sprintf("tynel_promise_await_void(fn_%s())", mangle(e.mod.Entry))
	}
	argInit := "  (void)argc; (void)argv;\n"
	if e.usedNatives {
		argInit = "  tynel_argc = argc; tynel_argv = argv;\n#ifdef _WIN32\n  {\n    int _wargc = 0;\n    LPWSTR* _wargv = CommandLineToArgvW(GetCommandLineW(), &_wargc);\n    if (_wargv && _wargc > 0) {\n      char** _u8argv = (char**)calloc((size_t)_wargc + 1u, sizeof(char*));\n      if (_u8argv) {\n        for (int _wi = 0; _wi < _wargc; _wi++) {\n          int _need = WideCharToMultiByte(CP_UTF8, 0, _wargv[_wi], -1, NULL, 0, NULL, NULL);\n          if (_need > 0) {\n            _u8argv[_wi] = (char*)malloc((size_t)_need);\n            if (_u8argv[_wi]) WideCharToMultiByte(CP_UTF8, 0, _wargv[_wi], -1, _u8argv[_wi], _need, NULL, NULL);\n          } else {\n            _u8argv[_wi] = (char*)calloc(1u, 1u);\n          }\n        }\n        tynel_argc = _wargc;\n        tynel_argv = _u8argv;\n      }\n      LocalFree(_wargv);\n    }\n  }\n#endif\n"
	}
	var globalRegs strings.Builder
	for _, g := range e.mod.Globals {
		if isGCPointerType(g.Type) {
			gn := "g_" + mangle(g.Name)
			fmt.Fprintf(&globalRegs, "  tynel_gc_add_global((void*)&%s, sizeof(%s));\n", gn, gn)
		}
	}
	fmt.Fprintf(&b, "int main(int argc, char** argv) {\n  tynel_gc_os_init();\n  tynel_promise_os_init();\n%s#ifdef _WIN32\n  _setmode(_fileno(stdin), _O_BINARY);\n  _setmode(_fileno(stdout), _O_BINARY);\n  _setmode(_fileno(stderr), _O_BINARY);\n  SetConsoleOutputCP(CP_UTF8);\n  SetConsoleCP(CP_UTF8);\n#endif\n  atexit(tynel_runtime_shutdown);\n%s  %s;\n  tynel_runtime_shutdown();\n  return 0;\n}\n", argInit, globalRegs.String(), entryCall)
	return b.String(), nil
}

func (e *emitter) funcSig(fn *nir.Function) (string, error) {
	ret, err := e.cType(fn.Result)
	if err != nil {
		return "", err
	}
	var params []string
	if len(fn.Params) == 0 {
		params = append(params, "void")
	} else {
		for _, p := range fn.Params {
			pt, err := e.cType(p.Type)
			if err != nil {
				return "", err
			}
			params = append(params, fmt.Sprintf("%s p_%s", pt, mangle(p.Name)))
		}
	}
	return fmt.Sprintf("static %s fn_%s(%s)", ret, mangle(fn.Name), strings.Join(params, ", ")), nil
}

func (e *emitter) cType(id int) (string, error) {
	switch id {
	case nir.TypeNumber:
		return "double", nil
	case nir.TypeBool:
		return "uint8_t", nil
	case nir.TypeVoid:
		return "void", nil
	case nir.TypeString:
		return "TynelString", nil
	case nir.TypeNull, nir.TypeUndefined:
		return "uint8_t", nil
	}
	td, ok := e.types[id]
	if !ok {
		return "", diagnostic.New(diagnostic.Internal, "c99.unknown-type", "未知 NIR 类型 ID %d", id)
	}
	switch td.Kind {
	case nir.TypeKindObject:
		return fmt.Sprintf("TynelObj_%d*", td.ID), nil
	case nir.TypeKindTuple:
		return fmt.Sprintf("TynelTup_%d*", td.ID), nil
	case nir.TypeKindUnion:
		return fmt.Sprintf("TynelUnion_%d*", td.ID), nil
	case nir.TypeKindArray:
		return "TynelSlice", nil
	case nir.TypeKindError:
		return "TynelError*", nil
	case nir.TypeKindPromise:
		return "TynelPromise*", nil
	case nir.TypeKindList:
		return "TynelList*", nil
	case nir.TypeKindMap:
		return "TynelMap*", nil
	case nir.TypeKindSet:
		return "TynelSet*", nil
	case nir.TypeKindBytes:
		return "TynelBytes*", nil
	case nir.TypeKindStringBuilder:
		return "TynelStringBuilder*", nil
	case nir.TypeKindFunction:
		return "TynelClosure", nil
	case nir.TypeKindConstructor:
		return "TynelConstructor", nil
	default:
		return "", diagnostic.New(diagnostic.Capability, "c99.unsupported-type", "C99 后端原型暂不支持类型 %q", td.Kind)
	}
}

func (e *emitter) emitStmt(st nir.Stmt, indent string) (string, error) {
	var b strings.Builder
	switch st.Op {
	case nir.OpReturn:
		if st.Value == nil {
			code, err := e.emitReturnAction("", indent)
			if err != nil {
				return "", err
			}
			b.WriteString(code)
			return b.String(), nil
		}
		expr, _, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		code, err := e.emitReturnAction(expr, indent)
		if err != nil {
			return "", err
		}
		b.WriteString(code)
	case nir.OpPrint:
		expr, typ, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		switch typ {
		case nir.TypeNumber:
			fmt.Fprintf(&b, "%stynel_print_number(%s);\n", indent, expr)
		case nir.TypeBool:
			fmt.Fprintf(&b, "%stynel_print_bool(%s);\n", indent, expr)
		case nir.TypeString:
			fmt.Fprintf(&b, "%stynel_print_string(%s);\n", indent, expr)
		default:
			return "", diagnostic.New(diagnostic.Capability, "c99.unsupported-print", "不支持打印类型 ID %d", typ)
		}
	case nir.OpDiscard:
		expr, typ, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		if typ == nir.TypeVoid {
			fmt.Fprintf(&b, "%s%s;\n", indent, expr)
		} else {
			fmt.Fprintf(&b, "%s(void)(%s);\n", indent, expr)
		}
	case nir.OpLet:
		expr, typ, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		ct, err := e.cType(typ)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = typ
		b.WriteString(e.emitLocalDecl(st.Name, typ, ct, expr, indent))
	case nir.OpSet:
		expr, _, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s%s = %s;\n", indent, e.localLValue(st.Name), expr)
	case nir.OpSetGlobal:
		expr, _, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%sg_%s = %s;\n", indent, mangle(st.Name), expr)
	case nir.OpSetField:
		obj, objType, err := e.materializeExprInto(&b, indent, st.Object)
		if err != nil {
			return "", err
		}
		val, _, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		if td, ok := e.types[objType]; ok && td.Kind == nir.TypeKindConstructor && td.Statics != 0 {
			fmt.Fprintf(&b, "%s((TynelObj_%d*)(%s).statics)->f_%s = %s;\n", indent, td.Statics, obj, mangle(st.Name), val)
		} else {
			fmt.Fprintf(&b, "%s(%s)->f_%s = %s;\n", indent, obj, mangle(st.Name), val)
		}
	case nir.OpSetIndex:
		arr, arrType, err := e.materializeExprInto(&b, indent, st.Object)
		if err != nil {
			return "", err
		}
		idx, _, err := e.materializeExprInto(&b, indent, st.Index)
		if err != nil {
			return "", err
		}
		val, _, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		td := e.types[arrType]
		ct, err := e.cType(td.Element)
		if err != nil {
			return "", err
		}
		e.tmpIdx++
		tArr := fmt.Sprintf("_sarr_%d", e.tmpIdx)
		tIdx := fmt.Sprintf("_sidx_%d", e.tmpIdx)
		fmt.Fprintf(&b, "%s{ TynelSlice %s = %s; int32_t %s = tynel_check_index(%s, %s.length); ((%s*)%s.data)[%s] = %s; }\n",
			indent, tArr, arr, tIdx, idx, tArr, ct, tArr, tIdx, val)
	case nir.OpAlloc:
		ct, err := e.cType(st.Type)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = st.Type
		initExpr := fmt.Sprintf("(%s)tynel_alloc(sizeof(TynelObj_%d), %d)", ct, st.Type, st.Type)
		b.WriteString(e.emitLocalDecl(st.Name, st.Type, ct, initExpr, indent))
	case nir.OpObject:
		ct, err := e.cType(st.Type)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = st.Type
		initExpr := fmt.Sprintf("(%s)tynel_alloc(sizeof(TynelObj_%d), %d)", ct, st.Type, st.Type)
		b.WriteString(e.emitLocalDecl(st.Name, st.Type, ct, initExpr, indent))
		for _, f := range st.Fields {
			val, _, err := e.emitExprInto(&b, indent, &f.Value)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&b, "%s(%s)->f_%s = %s;\n", indent, e.localLValue(st.Name), mangle(f.Name), val)
		}
	case nir.OpClosure:
		fn, ok := e.funcs[st.Function]
		if !ok {
			return "", diagnostic.New(diagnostic.Internal, "c99.unknown-func", "closure 引用了未知函数 %q", st.Function)
		}
		td, ok := e.types[st.Type]
		if !ok || td.Kind != nir.TypeKindFunction {
			return "", diagnostic.New(diagnostic.Internal, "c99.unknown-type", "closure 类型 %d 不是 function", st.Type)
		}
		e.cloIdx++
		idx := e.cloIdx
		thunkName := fmt.Sprintf("tynel_clo_thunk_%d", idx)
		retCT, err := e.cType(td.Result)
		if err != nil {
			return "", err
		}
		var declBuf strings.Builder
		envPtrExpr := "NULL"
		var capExprs []string
		var capCTs []string
		for i := range st.Items {
			val, valType, err := e.materializeExprInto(&b, indent, &st.Items[i])
			if err != nil {
				return "", err
			}
			ct, err := e.cType(valType)
			if err != nil {
				return "", err
			}
			capExprs = append(capExprs, val)
			capCTs = append(capCTs, ct)
		}
		if len(capCTs) > 0 {
			fmt.Fprintf(&declBuf, "typedef struct TynelEnv_%d {\n", idx)
			for i, ct := range capCTs {
				fmt.Fprintf(&declBuf, "  %s c_%d;\n", ct, i)
			}
			fmt.Fprintf(&declBuf, "} TynelEnv_%d;\n", idx)
		}
		thunkParams := []string{"void* _env_raw"}
		callArgs := make([]string, 0, len(capCTs)+len(td.Params))
		for i := range capCTs {
			callArgs = append(callArgs, fmt.Sprintf("_env->c_%d", i))
		}
		for i, pid := range td.Params {
			pt, err := e.cType(pid)
			if err != nil {
				return "", err
			}
			pname := fmt.Sprintf("_p%d", i)
			thunkParams = append(thunkParams, fmt.Sprintf("%s %s", pt, pname))
			callArgs = append(callArgs, pname)
		}
		fmt.Fprintf(&declBuf, "static %s %s(%s) {\n", retCT, thunkName, strings.Join(thunkParams, ", "))
		if len(capCTs) > 0 {
			fmt.Fprintf(&declBuf, "  TynelEnv_%d* _env = (TynelEnv_%d*)_env_raw;\n", idx, idx)
		} else {
			declBuf.WriteString("  (void)_env_raw;\n")
		}
		if td.Result == nir.TypeVoid {
			fmt.Fprintf(&declBuf, "  fn_%s(%s);\n}", mangle(fn.Name), strings.Join(callArgs, ", "))
		} else {
			fmt.Fprintf(&declBuf, "  return fn_%s(%s);\n}", mangle(fn.Name), strings.Join(callArgs, ", "))
		}
		e.cloDecls = append(e.cloDecls, declBuf.String())

		e.locals[st.Name] = st.Type
		if len(capExprs) > 0 {
			envVar := fmt.Sprintf("_cenv_%d", idx)
			fmt.Fprintf(&b, "%sTynelEnv_%d* %s = (TynelEnv_%d*)tynel_arena_alloc(&tynel_global_arena, sizeof(TynelEnv_%d));\n",
				indent, idx, envVar, idx, idx)
			for i, val := range capExprs {
				fmt.Fprintf(&b, "%s%s->c_%d = %s;\n", indent, envVar, i, val)
			}
			envPtrExpr = fmt.Sprintf("(void*)%s", envVar)
		}
		initExpr := fmt.Sprintf("((TynelClosure){ (TynelFnPtr)%s, %s })", thunkName, envPtrExpr)
		b.WriteString(e.emitLocalDecl(st.Name, st.Type, "TynelClosure", initExpr, indent))
	case nir.OpClass:
		code, err := e.emitClassStmt(st, indent)
		if err != nil {
			return "", err
		}
		b.WriteString(code)
	case nir.OpTuple:
		ct, err := e.cType(st.Type)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = st.Type
		initExpr := fmt.Sprintf("(%s)tynel_alloc(sizeof(TynelTup_%d), %d)", ct, st.Type, st.Type)
		b.WriteString(e.emitLocalDecl(st.Name, st.Type, ct, initExpr, indent))
		for i := range st.Items {
			val, _, err := e.emitExprInto(&b, indent, &st.Items[i])
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&b, "%s(%s)->e_%d = %s;\n", indent, e.localLValue(st.Name), i, val)
		}
	case nir.OpArray:
		td := e.types[st.Type]
		elemCT, err := e.cType(td.Element)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = st.Type
		n := len(st.Items)
		initExpr := fmt.Sprintf("((TynelSlice){ NULL, %d, %d })", n, n)
		b.WriteString(e.emitLocalDecl(st.Name, st.Type, "TynelSlice", initExpr, indent))
		if n > 0 {
			lv := e.localLValue(st.Name)
			fmt.Fprintf(&b, "%s%s.data = tynel_alloc((size_t)%d * sizeof(%s), %d);\n", indent, lv, n, elemCT, st.Type)
			for i := range st.Items {
				val, _, err := e.emitExprInto(&b, indent, &st.Items[i])
				if err != nil {
					return "", err
				}
				fmt.Fprintf(&b, "%s((%s*)%s.data)[%d] = %s;\n", indent, elemCT, lv, i, val)
			}
		}
	case nir.OpIndex:
		base, baseType, err := e.materializeExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		resCT, err := e.cType(st.Type)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = st.Type
		td := e.types[baseType]
		if td.Kind == nir.TypeKindTuple {
			slotVal, err := nir.Float64(st.Index.Bits)
			if err != nil {
				return "", err
			}
			initExpr := fmt.Sprintf("(%s)->e_%d", base, int(slotVal))
			b.WriteString(e.emitLocalDecl(st.Name, st.Type, resCT, initExpr, indent))
		} else {
			idx, _, err := e.emitExprInto(&b, indent, st.Index)
			if err != nil {
				return "", err
			}
			e.tmpIdx++
			tArr := fmt.Sprintf("_iarr_%d", e.tmpIdx)
			fmt.Fprintf(&b, "%sTynelSlice %s = %s;\n", indent, tArr, base)
			initExpr := fmt.Sprintf("((%s*)%s.data)[tynel_check_index(%s, %s.length)]", resCT, tArr, idx, tArr)
			b.WriteString(e.emitLocalDecl(st.Name, st.Type, resCT, initExpr, indent))
		}
	case nir.OpWrap:
		ct, err := e.cType(st.Type)
		if err != nil {
			return "", err
		}
		val, valType, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = st.Type
		initExpr := fmt.Sprintf("(%s)tynel_alloc(sizeof(TynelUnion_%d), %d)", ct, st.Type, st.Type)
		b.WriteString(e.emitLocalDecl(st.Name, st.Type, ct, initExpr, indent))
		lv := e.localLValue(st.Name)
		fmt.Fprintf(&b, "%s(%s)->tag = %d;\n", indent, lv, valType)
		if valType != nir.TypeNull && valType != nir.TypeUndefined {
			fmt.Fprintf(&b, "%s(%s)->v.m_%d = %s;\n", indent, lv, valType, val)
		}
	case nir.OpUnwrap:
		ct, err := e.cType(st.Type)
		if err != nil {
			return "", err
		}
		uExpr, uType, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		uCT, err := e.cType(uType)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = st.Type
		e.tmpIdx++
		tU := fmt.Sprintf("_unw_%d", e.tmpIdx)
		b.WriteString(e.emitLocalDecl(st.Name, st.Type, ct, "", indent))
		fmt.Fprintf(&b, "%s{ %s %s = %s; if (%s->tag != %d) tynel_data_error(); %s = %s->v.m_%d; }\n",
			indent, uCT, tU, uExpr, tU, st.Type, e.localLValue(st.Name), tU, st.Type)
	case nir.OpIf:
		cond, _, err := e.emitExprInto(&b, indent, st.Cond)
		if err != nil {
			return "", err
		}
		e.tmpIdx++
		gcSave := fmt.Sprintf("_gc_if_%d", e.tmpIdx)
		fmt.Fprintf(&b, "%sTynelGCRootNode* %s = tynel_gc_root_top;\n", indent, gcSave)
		fmt.Fprintf(&b, "%sif (%s) {\n", indent, cond)
		for _, s := range st.Then {
			code, err := e.emitStmt(s, indent+"  ")
			if err != nil {
				return "", err
			}
			b.WriteString(code)
		}
		if len(st.Else) > 0 {
			fmt.Fprintf(&b, "%s} else {\n", indent)
			for _, s := range st.Else {
				code, err := e.emitStmt(s, indent+"  ")
				if err != nil {
					return "", err
				}
				b.WriteString(code)
			}
		}
		fmt.Fprintf(&b, "%s}\n%stynel_gc_root_top = %s;\n", indent, indent, gcSave)
	case nir.OpShort:
		left, _, err := e.emitExprInto(&b, indent, st.Left)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = nir.TypeBool
		e.tmpIdx++
		gcSave := fmt.Sprintf("_gc_sh_%d", e.tmpIdx)
		b.WriteString(e.emitLocalDecl(st.Name, nir.TypeBool, "uint8_t", "("+left+")", indent))
		lv := e.localLValue(st.Name)
		fmt.Fprintf(&b, "%sTynelGCRootNode* %s = tynel_gc_root_top;\n", indent, gcSave)
		if st.Operator == "&&" {
			fmt.Fprintf(&b, "%sif (%s) {\n", indent, lv)
		} else {
			fmt.Fprintf(&b, "%sif (!%s) {\n", indent, lv)
		}
		for _, s := range st.Right {
			code, err := e.emitStmt(s, indent+"  ")
			if err != nil {
				return "", err
			}
			b.WriteString(code)
		}
		rightVal, _, err := e.emitExprInto(&b, indent+"  ", st.Value)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s  %s = (%s);\n%s}\n%stynel_gc_root_top = %s;\n", indent, lv, rightVal, indent, indent, gcSave)
	case nir.OpSelect:
		ct, err := e.cType(st.Type)
		if err != nil {
			return "", err
		}
		cond, _, err := e.emitExprInto(&b, indent, st.Cond)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = st.Type
		e.tmpIdx++
		gcSave := fmt.Sprintf("_gc_sel_%d", e.tmpIdx)
		b.WriteString(e.emitLocalDecl(st.Name, st.Type, ct, "", indent))
		lv := e.localLValue(st.Name)
		fmt.Fprintf(&b, "%sTynelGCRootNode* %s = tynel_gc_root_top;\n", indent, gcSave)
		fmt.Fprintf(&b, "%sif (%s) {\n", indent, cond)
		for _, s := range st.Then {
			code, err := e.emitStmt(s, indent+"  ")
			if err != nil {
				return "", err
			}
			b.WriteString(code)
		}
		tv, _, err := e.emitExprInto(&b, indent+"  ", st.ThenValue)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s  %s = %s;\n%s} else {\n", indent, lv, tv, indent)
		for _, s := range st.Else {
			code, err := e.emitStmt(s, indent+"  ")
			if err != nil {
				return "", err
			}
			b.WriteString(code)
		}
		ev, _, err := e.emitExprInto(&b, indent+"  ", st.ElseValue)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s  %s = %s;\n%s}\n%stynel_gc_root_top = %s;\n", indent, lv, ev, indent, indent, gcSave)
	case nir.OpWhile:
		if len(e.tryStack) > 0 {
			e.tryStack[len(e.tryStack)-1].innerLoops[st.ID] = true
		}
		fmt.Fprintf(&b, "%sTynelGCRootNode* _gc_loop_%d = tynel_gc_root_top;\n", indent, st.ID)
		fmt.Fprintf(&b, "%swhile (1) {\n", indent)
		fmt.Fprintf(&b, "%s_cont_%d:\n", indent, st.ID)
		fmt.Fprintf(&b, "%s  tynel_gc_root_top = _gc_loop_%d;\n%s  tynel_gc_safepoint();\n", indent, st.ID, indent)
		for _, s := range st.CondPre {
			code, err := e.emitStmt(s, indent+"  ")
			if err != nil {
				return "", err
			}
			b.WriteString(code)
		}
		cond, _, err := e.emitExprInto(&b, indent+"  ", st.Cond)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s  if (!(%s)) goto _break_%d;\n", indent, cond, st.ID)
		for _, s := range st.Body {
			code, err := e.emitStmt(s, indent+"  ")
			if err != nil {
				return "", err
			}
			b.WriteString(code)
		}
		fmt.Fprintf(&b, "%s}\n%s_break_%d: ;\n%stynel_gc_root_top = _gc_loop_%d;\n", indent, indent, st.ID, indent, st.ID)
	case nir.OpBreak:
		b.WriteString(e.emitBranchAction("break", st.Target, indent))
	case nir.OpContinue:
		b.WriteString(e.emitBranchAction("continue", st.Target, indent))
	case nir.OpThrow:
		val, _, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%stynel_throw(%s);\n", indent, val)
	case nir.OpErrorAttach:
		obj, _, err := e.materializeExprInto(&b, indent, st.Object)
		if err != nil {
			return "", err
		}
		val, _, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%stynel_error_attach(%s, (void*)(%s), %d);\n", indent, obj, val, st.ID)
	case nir.OpErrorSetName:
		obj, _, err := e.materializeExprInto(&b, indent, st.Object)
		if err != nil {
			return "", err
		}
		val, _, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%stynel_error_set_name(%s, %s);\n", indent, obj, val)
	case nir.OpErrorUnwrap:
		val, _, err := e.emitExprInto(&b, indent, st.Value)
		if err != nil {
			return "", err
		}
		ct, err := e.cType(st.Type)
		if err != nil {
			return "", err
		}
		e.locals[st.Name] = st.Type
		initExpr := fmt.Sprintf("(%s)tynel_error_unwrap(%s)", ct, val)
		b.WriteString(e.emitLocalDecl(st.Name, st.Type, ct, initExpr, indent))
	case nir.OpTry:
		code, err := e.emitTry(st, indent)
		if err != nil {
			return "", err
		}
		b.WriteString(code)
	default:
		return "", diagnostic.New(diagnostic.Capability, "c99.unsupported-stmt", "C99 后端原型暂不支持语句操作码 %q", st.Op)
	}
	return b.String(), nil
}

func (e *emitter) emitReturnAction(expr, indent string) (string, error) {
	if len(e.tryStack) == 0 {
		if e.curFuncAsync {
			return e.emitAsyncReturnAction(expr, indent)
		}
		if e.curFuncResult == nir.TypeVoid || expr == "" {
			return indent + "tynel_gc_root_top = _gc_fn_base;\n" + indent + "return;\n", nil
		}
		retCT, err := e.cType(e.curFuncResult)
		if err != nil {
			return "", err
		}
		e.tmpIdx++
		rv := fmt.Sprintf("_rret_%d", e.tmpIdx)
		return fmt.Sprintf("%s{ %s %s = %s; tynel_gc_root_top = _gc_fn_base; return %s; }\n", indent, retCT, rv, expr, rv), nil
	}
	tc := e.tryStack[len(e.tryStack)-1]
	var b strings.Builder
	if e.curFuncResult != nir.TypeVoid && expr != "" && tc.retVar != "" {
		fmt.Fprintf(&b, "%s%s = %s;\n", indent, tc.retVar, expr)
	}
	fmt.Fprintf(&b, "%s%s = 1;\n", indent, tc.actVar)
	fmt.Fprintf(&b, "%sgoto %s;\n", indent, tc.endLabel)
	return b.String(), nil
}

func (e *emitter) emitBranchAction(op string, target int, indent string) string {
	if len(e.tryStack) == 0 || e.tryStack[len(e.tryStack)-1].innerLoops[target] {
		if op == "continue" {
			return fmt.Sprintf("%sgoto _cont_%d;\n", indent, target)
		}
		return fmt.Sprintf("%sgoto _break_%d;\n", indent, target)
	}
	tc := e.tryStack[len(e.tryStack)-1]
	actVal := 2
	if op == "continue" {
		actVal = 3
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s%s = %d;\n", indent, tc.actVar, actVal)
	fmt.Fprintf(&b, "%s%s = %d;\n", indent, tc.targetVar, target)
	fmt.Fprintf(&b, "%sgoto %s;\n", indent, tc.endLabel)
	return b.String()
}

func (e *emitter) emitTry(st nir.Stmt, indent string) (string, error) {
	if st.HasCatch && st.HasFinally {
		inner := nir.Stmt{
			Op:        nir.OpTry,
			Body:      st.Body,
			HasCatch:  true,
			CatchName: st.CatchName,
			Type:      st.Type,
			Catch:     st.Catch,
			Pos:       st.Pos,
		}
		outer := nir.Stmt{
			Op:         nir.OpTry,
			Body:       []nir.Stmt{inner},
			HasFinally: true,
			Finally:    st.Finally,
			Pos:        st.Pos,
		}
		return e.emitTryFinally(outer, indent)
	}
	if st.HasFinally {
		return e.emitTryFinally(st, indent)
	}
	if st.HasCatch {
		return e.emitTryCatch(st, indent)
	}
	var b strings.Builder
	for _, s := range st.Body {
		code, err := e.emitStmt(s, indent)
		if err != nil {
			return "", err
		}
		b.WriteString(code)
	}
	return b.String(), nil
}

func (e *emitter) emitTryPrologue(b *strings.Builder, indent string, id int, actVar, tgtVar, retVar, errVar string) error {
	fmt.Fprintf(b, "%s{\n", indent)
	inner := indent + "  "
	fmt.Fprintf(b, "%sTynelGCRootNode* _gc_try_outer_%d = tynel_gc_root_top;\n", inner, id)
	fmt.Fprintf(b, "%svolatile int %s = 0;\n", inner, actVar)
	fmt.Fprintf(b, "%svolatile int %s = 0;\n", inner, tgtVar)
	if e.curFuncResult != nir.TypeVoid {
		retCT, err := e.cType(e.curFuncResult)
		if err != nil {
			return err
		}
		fmt.Fprintf(b, "%s%s %s;\n%smemset(&%s, 0, sizeof(%s));\n", inner, retCT, retVar, inner, retVar, retVar)
		b.WriteString(e.emitGCRootReg(retVar, e.curFuncResult, inner))
	}
	if errVar != "" {
		fmt.Fprintf(b, "%sTynelError* volatile %s = NULL;\n", inner, errVar)
		e.tmpIdx++
		fmt.Fprintf(b, "%sTynelGCRootNode _gcr_%d = { tynel_gc_root_top, (void*)(uintptr_t)&%s, sizeof(%s) }; tynel_gc_root_top = &_gcr_%d;\n", inner, e.tmpIdx, errVar, errVar, e.tmpIdx)
	}
	fmt.Fprintf(b, "%sTynelTryFrame _try_frame_%d;\n", inner, id)
	fmt.Fprintf(b, "%s_try_frame_%d.prev = tynel_try_top;\n", inner, id)
	fmt.Fprintf(b, "%s_try_frame_%d.caught = NULL;\n", inner, id)
	fmt.Fprintf(b, "%s_try_frame_%d.gc_root_top = tynel_gc_root_top;\n", inner, id)
	fmt.Fprintf(b, "%stynel_try_top = &_try_frame_%d;\n", inner, id)
	return nil
}

func (e *emitter) emitTryActionDispatch(b *strings.Builder, inner, actVar, tgtVar, retVar string, outerBreaks, outerContinues map[int]bool) error {
	fmt.Fprintf(b, "%sif (%s == 1) {\n", inner, actVar)
	retCode, err := e.emitReturnAction(retVar, inner+"  ")
	if err != nil {
		return err
	}
	b.WriteString(retCode)
	fmt.Fprintf(b, "%s}\n", inner)
	if len(outerBreaks) > 0 {
		fmt.Fprintf(b, "%sif (%s == 2) {\n", inner, actVar)
		for tid := range outerBreaks {
			fmt.Fprintf(b, "%s  if (%s == %d) {\n", inner, tgtVar, tid)
			b.WriteString(e.emitBranchAction("break", tid, inner+"    "))
			fmt.Fprintf(b, "%s  }\n", inner)
		}
		fmt.Fprintf(b, "%s}\n", inner)
	}
	if len(outerContinues) > 0 {
		fmt.Fprintf(b, "%sif (%s == 3) {\n", inner, actVar)
		for tid := range outerContinues {
			fmt.Fprintf(b, "%s  if (%s == %d) {\n", inner, tgtVar, tid)
			b.WriteString(e.emitBranchAction("continue", tid, inner+"    "))
			fmt.Fprintf(b, "%s  }\n", inner)
		}
		fmt.Fprintf(b, "%s}\n", inner)
	}
	return nil
}

func (e *emitter) emitTryCatch(st nir.Stmt, indent string) (string, error) {
	e.tryIdx++
	id := e.tryIdx
	actVar := fmt.Sprintf("_try_act_%d", id)
	tgtVar := fmt.Sprintf("_try_tgt_%d", id)
	retVar := ""
	if e.curFuncResult != nir.TypeVoid {
		retVar = fmt.Sprintf("_try_ret_%d", id)
	}
	endLabel := fmt.Sprintf("_try_end_%d", id)

	outerBreaks := make(map[int]bool)
	outerContinues := make(map[int]bool)
	collectC99OuterJumps(st.Body, map[int]bool{}, outerBreaks, outerContinues)

	var b strings.Builder
	if err := e.emitTryPrologue(&b, indent, id, actVar, tgtVar, retVar, ""); err != nil {
		return "", err
	}
	inner := indent + "  "

	ctx := &c99TryCtx{
		id:         id,
		actVar:     actVar,
		targetVar:  tgtVar,
		retVar:     retVar,
		endLabel:   endLabel,
		innerLoops: make(map[int]bool),
	}
	e.tryStack = append(e.tryStack, ctx)
	fmt.Fprintf(&b, "%sif (TYNEL_SETJMP(_try_frame_%d.env) == 0) {\n", inner, id)
	for _, s := range st.Body {
		code, err := e.emitStmt(s, inner+"  ")
		if err != nil {
			e.tryStack = e.tryStack[:len(e.tryStack)-1]
			return "", err
		}
		b.WriteString(code)
	}
	e.tryStack = e.tryStack[:len(e.tryStack)-1]

	fmt.Fprintf(&b, "%s} else {\n", inner)
	if st.CatchName != "" {
		prevType, hadPrev := e.locals[st.CatchName]
		e.locals[st.CatchName] = st.Type
		b.WriteString(e.emitLocalDecl(st.CatchName, st.Type, "TynelError*", fmt.Sprintf("_try_frame_%d.caught", id), inner+"  "))
		for _, s := range st.Catch {
			code, err := e.emitStmt(s, inner+"  ")
			if err != nil {
				return "", err
			}
			b.WriteString(code)
		}
		if hadPrev {
			e.locals[st.CatchName] = prevType
		} else {
			delete(e.locals, st.CatchName)
		}
	} else {
		for _, s := range st.Catch {
			code, err := e.emitStmt(s, inner+"  ")
			if err != nil {
				return "", err
			}
			b.WriteString(code)
		}
	}
	fmt.Fprintf(&b, "%s}\n", inner)
	fmt.Fprintf(&b, "%s%s: ;\n", inner, endLabel)
	fmt.Fprintf(&b, "%stynel_gc_root_top = _try_frame_%d.gc_root_top;\n", inner, id)
	fmt.Fprintf(&b, "%sif (tynel_try_top == &_try_frame_%d) tynel_try_top = _try_frame_%d.prev;\n", inner, id, id)
	if err := e.emitTryActionDispatch(&b, inner, actVar, tgtVar, retVar, outerBreaks, outerContinues); err != nil {
		return "", err
	}
	fmt.Fprintf(&b, "%stynel_gc_root_top = _gc_try_outer_%d;\n", inner, id)
	fmt.Fprintf(&b, "%s}\n", indent)
	return b.String(), nil
}

func (e *emitter) emitTryFinally(st nir.Stmt, indent string) (string, error) {
	e.tryIdx++
	id := e.tryIdx
	actVar := fmt.Sprintf("_try_act_%d", id)
	tgtVar := fmt.Sprintf("_try_tgt_%d", id)
	retVar := ""
	if e.curFuncResult != nir.TypeVoid {
		retVar = fmt.Sprintf("_try_ret_%d", id)
	}
	errVar := fmt.Sprintf("_try_err_%d", id)
	endLabel := fmt.Sprintf("_try_fin_%d", id)

	outerBreaks := make(map[int]bool)
	outerContinues := make(map[int]bool)
	collectC99OuterJumps(st.Body, map[int]bool{}, outerBreaks, outerContinues)

	var b strings.Builder
	if err := e.emitTryPrologue(&b, indent, id, actVar, tgtVar, retVar, errVar); err != nil {
		return "", err
	}
	inner := indent + "  "

	ctx := &c99TryCtx{
		id:         id,
		actVar:     actVar,
		targetVar:  tgtVar,
		retVar:     retVar,
		endLabel:   endLabel,
		innerLoops: make(map[int]bool),
	}
	e.tryStack = append(e.tryStack, ctx)
	fmt.Fprintf(&b, "%sif (TYNEL_SETJMP(_try_frame_%d.env) == 0) {\n", inner, id)
	for _, s := range st.Body {
		code, err := e.emitStmt(s, inner+"  ")
		if err != nil {
			e.tryStack = e.tryStack[:len(e.tryStack)-1]
			return "", err
		}
		b.WriteString(code)
	}
	e.tryStack = e.tryStack[:len(e.tryStack)-1]

	fmt.Fprintf(&b, "%s} else {\n", inner)
	fmt.Fprintf(&b, "%s  %s = _try_frame_%d.caught;\n", inner, errVar, id)
	fmt.Fprintf(&b, "%s  %s = 4;\n", inner, actVar)
	fmt.Fprintf(&b, "%s}\n", inner)
	fmt.Fprintf(&b, "%s%s: ;\n", inner, endLabel)
	fmt.Fprintf(&b, "%stynel_gc_root_top = _try_frame_%d.gc_root_top;\n", inner, id)
	fmt.Fprintf(&b, "%sif (tynel_try_top == &_try_frame_%d) tynel_try_top = _try_frame_%d.prev;\n", inner, id, id)

	for _, s := range st.Finally {
		code, err := e.emitStmt(s, inner)
		if err != nil {
			return "", err
		}
		b.WriteString(code)
	}

	fmt.Fprintf(&b, "%sif (%s == 4) tynel_throw(%s);\n", inner, actVar, errVar)
	if err := e.emitTryActionDispatch(&b, inner, actVar, tgtVar, retVar, outerBreaks, outerContinues); err != nil {
		return "", err
	}
	fmt.Fprintf(&b, "%stynel_gc_root_top = _gc_try_outer_%d;\n", inner, id)
	fmt.Fprintf(&b, "%s}\n", indent)
	return b.String(), nil
}

func collectC99OuterJumps(stmts []nir.Stmt, localLoops, breaks, continues map[int]bool) {
	for _, s := range stmts {
		switch s.Op {
		case nir.OpBreak:
			if !localLoops[s.Target] {
				breaks[s.Target] = true
			}
		case nir.OpContinue:
			if !localLoops[s.Target] {
				continues[s.Target] = true
			}
		case nir.OpIf:
			collectC99OuterJumps(s.Then, localLoops, breaks, continues)
			collectC99OuterJumps(s.Else, localLoops, breaks, continues)
		case nir.OpWhile:
			collectC99OuterJumps(s.CondPre, localLoops, breaks, continues)
			next := make(map[int]bool, len(localLoops)+1)
			for k, v := range localLoops {
				next[k] = v
			}
			next[s.ID] = true
			collectC99OuterJumps(s.Body, next, breaks, continues)
		case nir.OpTry:
			collectC99OuterJumps(s.Body, localLoops, breaks, continues)
			if s.HasCatch {
				collectC99OuterJumps(s.Catch, localLoops, breaks, continues)
			}
			if s.HasFinally {
				collectC99OuterJumps(s.Finally, localLoops, breaks, continues)
			}
		}
	}
}

func (e *emitter) emitExpr(ex *nir.Expr) (string, int, error) {
	if ex == nil {
		return "", 0, diagnostic.New(diagnostic.Internal, "c99.nil-expr", "空表达式节点")
	}
	switch ex.Op {
	case nir.OpNumber:
		return fmt.Sprintf("tynel_from_bits(%sULL)", ex.Bits), nir.TypeNumber, nil
	case nir.OpBool:
		v, _ := ex.BoolValue()
		if v {
			return "((uint8_t)1)", nir.TypeBool, nil
		}
		return "((uint8_t)0)", nir.TypeBool, nil
	case nir.OpString:
		s, _ := ex.StringValue()
		units := utf16.Encode([]rune(s))
		if len(units) == 0 {
			return "((TynelString){ NULL, 0 })", nir.TypeString, nil
		}
		sym, ok := e.strPool[s]
		if !ok {
			sym = fmt.Sprintf("tynel_str_lit_%d", len(e.strDecls))
			parts := make([]string, len(units))
			for i, u := range units {
				parts[i] = strconv.Itoa(int(u))
			}
			e.strDecls = append(e.strDecls, fmt.Sprintf("static const uint16_t %s[%d] = {%s};", sym, len(units), strings.Join(parts, ",")))
			e.strPool[s] = sym
		}
		return fmt.Sprintf("((TynelString){ %s, %d })", sym, len(units)), nir.TypeString, nil
	case nir.OpNull:
		return "((uint8_t)0)", nir.TypeNull, nil
	case nir.OpUndefined:
		return "((uint8_t)0)", nir.TypeUndefined, nil
	case nir.OpParam:
		return "p_" + mangle(ex.Name), e.params[ex.Name], nil
	case nir.OpLocal:
		return e.localLValue(ex.Name), e.locals[ex.Name], nil
	case nir.OpGlobal:
		return "g_" + mangle(ex.Name), e.globals[ex.Name], nil
	case nir.OpCall:
		fn, ok := e.funcs[ex.Function]
		if !ok {
			return "", 0, diagnostic.New(diagnostic.Internal, "c99.unknown-func", "未知函数 %q", ex.Function)
		}
		args := make([]string, len(ex.Args))
		for i := range ex.Args {
			var (a string; err error)
			if len(ex.Args) >= 2 {
				a, _, err = e.materializeExpr(&ex.Args[i])
			} else {
				a, _, err = e.emitExpr(&ex.Args[i])
			}
			if err != nil {
				return "", 0, err
			}
			args[i] = a
		}
		return fmt.Sprintf("fn_%s(%s)", mangle(ex.Function), strings.Join(args, ", ")), fn.Result, nil
	case nir.OpFunc:
		fn, ok := e.funcs[ex.Function]
		if !ok {
			return "", 0, diagnostic.New(diagnostic.Internal, "c99.unknown-func", "func 引用了未知函数 %q", ex.Function)
		}
		thunkName, ok := e.funcThunks[ex.Function]
		if !ok {
			thunkName = "tynel_fn_thunk_" + mangle(ex.Function)
			retCT, err := e.cType(fn.Result)
			if err != nil {
				return "", 0, err
			}
			thunkParams := []string{"void* _env"}
			callArgs := make([]string, 0, len(fn.Params))
			for i, p := range fn.Params {
				pt, err := e.cType(p.Type)
				if err != nil {
					return "", 0, err
				}
				pname := fmt.Sprintf("_p%d", i)
				thunkParams = append(thunkParams, fmt.Sprintf("%s %s", pt, pname))
				callArgs = append(callArgs, pname)
			}
			var declBuf strings.Builder
			fmt.Fprintf(&declBuf, "static %s %s(%s) {\n  (void)_env;\n", retCT, thunkName, strings.Join(thunkParams, ", "))
			if fn.Result == nir.TypeVoid {
				fmt.Fprintf(&declBuf, "  fn_%s(%s);\n}", mangle(fn.Name), strings.Join(callArgs, ", "))
			} else {
				fmt.Fprintf(&declBuf, "  return fn_%s(%s);\n}", mangle(fn.Name), strings.Join(callArgs, ", "))
			}
			e.cloDecls = append(e.cloDecls, declBuf.String())
			e.funcThunks[ex.Function] = thunkName
		}
		return fmt.Sprintf("((TynelClosure){ (TynelFnPtr)%s, NULL })", thunkName), ex.Type, nil
	case nir.OpInvoke:
		callee, calleeType, err := e.materializeExpr(ex.Callee)
		if err != nil {
			return "", 0, err
		}
		invokeArgs := make([]string, 0, 1+len(ex.Args))
		invokeArgs = append(invokeArgs, callee)
		for i := range ex.Args {
			a, _, err := e.materializeExpr(&ex.Args[i])
			if err != nil {
				return "", 0, err
			}
			invokeArgs = append(invokeArgs, a)
		}
		return fmt.Sprintf("tynel_invoke_%d(%s)", calleeType, strings.Join(invokeArgs, ", ")), ex.Type, nil
	case nir.OpBinary:
		l, _, err := e.materializeExpr(ex.Left)
		if err != nil {
			return "", 0, err
		}
		r, _, err := e.emitExpr(ex.Right)
		if err != nil {
			return "", 0, err
		}
		switch ex.Operator {
		case "+", "-", "*", "/":
			return fmt.Sprintf("((%s) %s (%s))", l, ex.Operator, r), nir.TypeNumber, nil
		case "%":
			return fmt.Sprintf("fmod(%s, %s)", l, r), nir.TypeNumber, nil
		case "&", "|", "^":
			return fmt.Sprintf("((double)(tynel_to_i32(%s) %s tynel_to_i32(%s)))", l, ex.Operator, r), nir.TypeNumber, nil
		case "<<":
			return fmt.Sprintf("((double)(int32_t)((uint32_t)tynel_to_i32(%s) << (tynel_to_u32(%s) & 31u)))", l, r), nir.TypeNumber, nil
		case ">>":
			return fmt.Sprintf("((double)(tynel_to_i32(%s) >> (tynel_to_u32(%s) & 31u)))", l, r), nir.TypeNumber, nil
		case ">>>":
			return fmt.Sprintf("((double)(tynel_to_u32(%s) >> (tynel_to_u32(%s) & 31u)))", l, r), nir.TypeNumber, nil
		default:
			return "", 0, diagnostic.New(diagnostic.Capability, "c99.unsupported-op", "不支持的二元运算符 %q", ex.Operator)
		}
	case nir.OpUnary:
		op, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		switch ex.Operator {
		case "-":
			return fmt.Sprintf("(-(%s))", op), nir.TypeNumber, nil
		case "~":
			return fmt.Sprintf("((double)(~tynel_to_i32(%s)))", op), nir.TypeNumber, nil
		default:
			return "", 0, diagnostic.New(diagnostic.Capability, "c99.unsupported-op", "不支持的一元运算符 %q", ex.Operator)
		}
	case nir.OpNot:
		op, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("((uint8_t)(!(%s)))", op), nir.TypeBool, nil
	case nir.OpCompare:
		l, lt, err := e.materializeExpr(ex.Left)
		if err != nil {
			return "", 0, err
		}
		r, _, err := e.emitExpr(ex.Right)
		if err != nil {
			return "", 0, err
		}
		if lt == nir.TypeString {
			if ex.Operator == "===" {
				return fmt.Sprintf("tynel_str_eq(%s, %s)", l, r), nir.TypeBool, nil
			}
			return fmt.Sprintf("((uint8_t)(!tynel_str_eq(%s, %s)))", l, r), nir.TypeBool, nil
		}
		if ltd, ok := e.types[lt]; ok && ltd.Kind == nir.TypeKindConstructor {
			cOp := "=="
			if ex.Operator == "!==" {
				cOp = "!="
			}
			return fmt.Sprintf("((uint8_t)((%s).meta %s (%s).meta))", l, cOp, r), nir.TypeBool, nil
		}
		cOp := ex.Operator
		if cOp == "===" {
			cOp = "=="
		} else if cOp == "!==" {
			cOp = "!="
		}
		return fmt.Sprintf("((uint8_t)((%s) %s (%s)))", l, cOp, r), nir.TypeBool, nil
	case nir.OpConcat:
		l, _, err := e.materializeExpr(ex.Left)
		if err != nil {
			return "", 0, err
		}
		r, _, err := e.emitExpr(ex.Right)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("tynel_concat(%s, %s)", l, r), nir.TypeString, nil
	case nir.OpStrlen:
		op, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("((double)(%s).length)", op), nir.TypeNumber, nil
	case nir.OpLen:
		op, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("((double)(%s).length)", op), nir.TypeNumber, nil
	case nir.OpField:
		obj, objType, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		td := e.types[objType]
		if td.Kind == nir.TypeKindError {
			switch ex.Name {
			case "name", "message", "stack":
				return fmt.Sprintf("((%s)->%s)", obj, ex.Name), nir.TypeString, nil
			}
		}
		if td.Kind == nir.TypeKindConstructor && td.Statics != 0 {
			std := e.types[td.Statics]
			propType := 0
			for _, p := range std.Properties {
				if p.Name == ex.Name {
					propType = p.Type
					break
				}
			}
			return fmt.Sprintf("(((TynelObj_%d*)(%s).statics)->f_%s)", td.Statics, obj, mangle(ex.Name)), propType, nil
		}
		propType := 0
		for _, p := range td.Properties {
			if p.Name == ex.Name {
				propType = p.Type
				break
			}
		}
		return fmt.Sprintf("((%s)->f_%s)", obj, mangle(ex.Name)), propType, nil
	case nir.OpIs:
		u, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("((uint8_t)((%s)->tag == %d))", u, ex.Type), nir.TypeBool, nil
	case nir.OpNewError:
		msg, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		errName := ex.Name
		if errName == "" {
			errName = "Error"
		}
		strLit := nir.String(errName)
		nameExpr, _, err := e.emitExpr(&strLit)
		if err != nil {
			return "", 0, err
		}
		classID := 0
		switch errName {
		case "TypeError":
			classID = 1
		case "RangeError":
			classID = 2
		case "SyntaxError":
			classID = 3
		case "ReferenceError":
			classID = 4
		}
		return fmt.Sprintf("tynel_new_error(%d, %d, %s, %s)", ex.Type, classID, nameExpr, msg), ex.Type, nil
	case nir.OpErrorClassID:
		op, _, err := e.emitExpr(ex.Operand)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("((double)(%s)->class_id)", op), nir.TypeNumber, nil
	case nir.OpNative:
		return e.emitNativeExpr(ex)
	case nir.OpToString, nir.OpAwait, nir.OpPromiseResolve, nir.OpPromiseReject, nir.OpPromiseAll, nir.OpPromiseRace, nir.OpPromiseAllSettled:
		return e.emitPromiseExpr(ex)
	case nir.OpConstruct:
		return e.emitConstructExpr(ex)
	case nir.OpInstanceOf:
		return e.emitInstanceOfExpr(ex)
	default:
		return "", 0, diagnostic.New(diagnostic.Capability, "c99.unsupported-expr", "C99 后端原型暂不支持表达式操作码 %q", ex.Op)
	}
}

// mangle 将任意合法 Tynel 标识符单射编码为安全 C99 标识符后缀（v1）：
//   - 空串           → "_e"
//   - ASCII 字母数字 → 原样保留
//   - 原始下划线 '_' → "_z"
//   - 其他 Unicode   → "_u<hex>q"（'q' 非十六进制字符，自定界且不产生连续 "__"）
//
// 所有调用方统一拼接非下划线命名空间前缀（fn_/p_/l_/g_/f_），因此不会与
// C99 关键字、数字开头标识符或实现保留前缀（_A.._Z / __）冲突，且编码严格可逆。
func mangle(s string) string {
	if s == "" {
		return "_e"
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		case r == '_':
			b.WriteString("_z")
		default:
			fmt.Fprintf(&b, "_u%xq", r)
		}
	}
	return b.String()
}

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
		for _, ex := range []*nir.Expr{st.Parent, st.Object, st.Value, st.Cond, st.Left, st.ThenValue, st.ElseValue, st.Index} {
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

//go:embed c99_gc.h
var c99GCHelpers string

//go:embed c99_natives.h
var c99NativeHelpers string

//go:embed c99_natives_ext.h
var c99NativeExtHelpers string

//go:embed c99_natives_p4.h
var c99NativeP4Helpers string

//go:embed c99_natives_sys.h
var c99NativeSysHelpers string

//go:embed c99_regex.h
var c99RegexHelpers string

//go:embed c99_async_sync.h
var c99AsyncSyncHelpers string

//go:embed c99_net.h
var c99NetHelpers string

func isGCPointerType(typeID int) bool {
	switch typeID {
	case nir.TypeNumber, nir.TypeBool, nir.TypeVoid, nir.TypeNull, nir.TypeUndefined:
		return false
	default:
		return true
	}
}

func hasOpTry(stmts []nir.Stmt) bool {
	for i := range stmts {
		st := &stmts[i]
		if st.Op == nir.OpTry {
			return true
		}
		for _, sub := range [][]nir.Stmt{st.Then, st.Else, st.Right, st.CondPre, st.Body, st.Catch, st.Finally} {
			if hasOpTry(sub) {
				return true
			}
		}
	}
	return false
}

func collectMutatedLocals(stmts []nir.Stmt, out map[string]bool) {
	for i := range stmts {
		st := &stmts[i]
		if st.Op == nir.OpSet {
			out[st.Name] = true
		}
		for _, sub := range [][]nir.Stmt{st.Then, st.Else, st.Right, st.CondPre, st.Body, st.Catch, st.Finally} {
			collectMutatedLocals(sub, out)
		}
	}
}

func (e *emitter) isValueStructCType(ct string) bool {
	return ct == "TynelString" || ct == "TynelSlice" || ct == "TynelClosure" || ct == "TynelConstructor"
}

func (e *emitter) shouldProtectLocal(name string) bool {
	return e.curFuncHasSetjmp && e.mutatedLocals[name]
}

func (e *emitter) emitLocalDecl(name string, typeID int, ct, initExpr, indent string) string {
	var b strings.Builder
	m := mangle(name)
	varName := "l_" + m
	if e.shouldProtectLocal(name) {
		if e.isValueStructCType(ct) {
			e.boxedLocals[name] = true
			fmt.Fprintf(&b, "%s%s* %s = (%s*)tynel_alloc(sizeof(%s), 0);\n", indent, ct, varName, ct, ct)
			if initExpr != "" {
				fmt.Fprintf(&b, "%s*%s = %s;\n", indent, varName, initExpr)
			}
			e.tmpIdx++
			fmt.Fprintf(&b, "%sTynelGCRootNode _gcr_%d = { tynel_gc_root_top, (void*)(uintptr_t)&%s, sizeof(%s) }; tynel_gc_root_top = &_gcr_%d;\n",
				indent, e.tmpIdx, varName, varName, e.tmpIdx)
			return b.String()
		}
		if strings.HasSuffix(ct, "*") {
			if initExpr != "" {
				fmt.Fprintf(&b, "%s%s volatile %s = %s;\n", indent, ct, varName, initExpr)
			} else {
				fmt.Fprintf(&b, "%s%s volatile %s = NULL;\n", indent, ct, varName)
			}
			b.WriteString(e.emitGCRootReg(varName, typeID, indent))
			return b.String()
		}
		if initExpr != "" {
			fmt.Fprintf(&b, "%svolatile %s %s = %s;\n", indent, ct, varName, initExpr)
		} else {
			fmt.Fprintf(&b, "%svolatile %s %s;\n", indent, ct, varName)
		}
		return b.String()
	}
	if initExpr != "" {
		fmt.Fprintf(&b, "%s%s %s = %s;\n", indent, ct, varName, initExpr)
	} else {
		fmt.Fprintf(&b, "%s%s %s;\n", indent, ct, varName)
	}
	b.WriteString(e.emitGCRootReg(varName, typeID, indent))
	return b.String()
}

func (e *emitter) localLValue(name string) string {
	m := mangle(name)
	if e.boxedLocals[name] {
		return "(*l_" + m + ")"
	}
	return "l_" + m
}

func (e *emitter) emitGCRootReg(varName string, typeID int, indent string) string {
	if !isGCPointerType(typeID) {
		return ""
	}
	e.tmpIdx++
	return fmt.Sprintf("%sTynelGCRootNode _gcr_%d = { tynel_gc_root_top, (void*)(uintptr_t)&%s, sizeof(%s) }; tynel_gc_root_top = &_gcr_%d;\n",
		indent, e.tmpIdx, varName, varName, e.tmpIdx)
}

func buildC99StdlibMap() map[string]string {
	m := make(map[string]string, 100)
	register := func(ns string, names ...string) {
		for _, n := range names {
			m["tynel."+ns+"."+n] = "tynel_" + ns + "_" + n
		}
	}
	register("math",
		"abs", "acos", "asin", "atan", "atan2", "ceil", "cos", "exp",
		"floor", "hypot", "log", "log10", "log2", "max", "min", "pow",
		"round", "sign", "sin", "sqrt", "tan", "trunc",
	)
	register("io",
		"write_stdout", "write_stdout_line", "write_stderr", "write_stderr_line",
	)
	register("test",
		"fail", "assert", "assert_true", "assert_false",
		"assert_equal_number", "assert_not_equal_number", "assert_approx",
		"assert_equal_string", "assert_not_equal_string", "assert_equal_bool",
	)
	register("process", "arg_count", "arg_at", "args", "exit", "env_keys")
	register("text",
		"format_bool", "char_at", "char_code_at", "from_char_code",
		"index_of", "index_of_from", "last_index_of", "last_index_of_from",
		"includes", "includes_from", "starts_with", "starts_with_at",
		"ends_with", "ends_with_at", "slice", "slice_from",
		"substring", "substring_from", "repeat",
		"trim", "trim_start", "trim_end", "utf8_byte_len", "join",
		"pad_start", "pad_end", "replace", "replace_all",
		"to_lower_case", "to_upper_case", "split", "split_n",
		"sb_new", "sb_with_capacity", "sb_append", "sb_append_char",
		"sb_len", "sb_clear", "sb_to_string",
	)
	register("bytes",
		"bytes_new", "bytes_from_utf8", "bytes_to_hex", "bytes_len",
		"bytes_get", "bytes_set", "bytes_slice", "bytes_append",
		"bytes_concat", "bytes_equal", "bytes_read_u32_le", "bytes_write_u32_le",
		"bytes_read_u32_be", "bytes_write_u32_be",
		"bytes_read_u16_le", "bytes_write_u16_le",
		"bytes_read_f32_le", "bytes_write_f32_le",
		"bytes_ensure_capacity", "bytes_reset",
	)
	register("crypto", "sha256_bytes", "sha256_hex", "sha256_string_hex")
	register("path",
		"is_absolute", "normalize", "join", "join_all",
		"dirname", "basename", "basename_without_ext", "extname", "resolve_from", "relative",
	)
	register("encoding",
		"base64_encode", "base64_url_encode", "hex_encode", "utf8_encode",
		"url_encode_component", "url_encode_query",
	)
	register("time",
		"monotonic_ns", "monotonic_ms", "now_unix_ms", "now_unix_sec", "sleep_ms",
	)
	register("regex", "escape")
	m["tynel.text.format_number"] = "tynel_number_to_string"
	m["tynel.async.runtime_gc"] = "tynel_async_runtime_gc"
	return m
}

var c99NativeFuncMap = buildC99StdlibMap()

func supportsC99Native(id string) bool {
	if _, ok := c99NativeFuncMap[id]; ok {
		return true
	}
	return isC99CollectionNative(id) || isC99Phase4ObjectNative(id) || isC99AsyncSyncNative(id) || isC99NetNative(id)
}

func (e *emitter) emitNativeExpr(ex *nir.Expr) (string, int, error) {
	if isC99CollectionNative(ex.Function) {
		return e.emitCollectionNativeExpr(ex)
	}
	if isC99Phase4ObjectNative(ex.Function) {
		return e.emitPhase4ObjectNativeExpr(ex)
	}
	if isC99AsyncSyncNative(ex.Function) {
		return e.emitAsyncSyncNativeExpr(ex)
	}
	if isC99NetNative(ex.Function) {
		return e.emitNetNativeExpr(ex)
	}
	fnName, ok := c99NativeFuncMap[ex.Function]
	if !ok {
		file, line, col := "", 0, 0
		if ex.Pos != nil {
			file, line, col = ex.Pos.File, ex.Pos.Line, ex.Pos.Column
		}
		return "", 0, backend.UnsupportedOpDiagnostic(BackendName, "表达式", ex.Op+"("+ex.Function+")", file, line, col)
	}
	e.usedNatives = true
	args := make([]string, len(ex.Args))
	for i := range ex.Args {
		a, _, err := e.materializeExpr(&ex.Args[i])
		if err != nil {
			return "", 0, err
		}
		args[i] = a
	}
	return fmt.Sprintf("%s(%s)", fnName, strings.Join(args, ", ")), ex.Type, nil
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
	if ex.Op == nir.OpNative && !supportsC99Native(ex.Function) {
		file, line, col := "", 0, 0
		if ex.Pos != nil {
			file, line, col = ex.Pos.File, ex.Pos.Line, ex.Pos.Column
		}
		return backend.UnsupportedOpDiagnostic(backendName, "表达式", ex.Op+"("+ex.Function+")", file, line, col)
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

// 防止未使用的 math 导入在部分平台上报错。
var _ = math.IsNaN

const c99RuntimeHelpers = `static void* tynel_global_arena = NULL;

static void tynel_data_error(void) {
  exit(TYNEL_EXIT_DATA_ERROR);
}

static uint64_t tynel_dyn_class_id = 0x100000000ULL;

static uint64_t tynel_next_class_id(void) {
  return tynel_dyn_class_id++;
}

static const TynelClassMeta* tynel_new_class_meta(uint64_t static_id, const TynelClassMeta* parent, uint32_t flags) {
  TynelClassMeta* m = (TynelClassMeta*)tynel_alloc(sizeof(TynelClassMeta), 0);
  if (static_id == 0) {
    m->class_id = tynel_next_class_id();
    flags |= TYNEL_CLASS_FLAG_DYNAMIC;
  } else {
    m->class_id = static_id;
  }
  m->parent = parent;
  m->flags = flags;
  return m;
}

static uint8_t tynel_instanceof(const TynelClassMeta* inst, const TynelClassMeta* target) {
  if (!inst || !target) return 0;
  const TynelClassMeta* cur = inst;
  while (cur) {
    if (cur == target) return 1;
    cur = cur->parent;
  }
  return 0;
}

struct TynelTryFrame {
  jmp_buf env;
  struct TynelTryFrame* prev;
  TynelError* caught;
  TynelGCRootNode* gc_root_top;
};

static void tynel_gc_mark_try_frames_for(
    TynelTryFrame* head,
    TynelGCBlock** sorted,
    size_t nblocks,
    TynelGCBlock** worklist,
    size_t* wl_len) {
  for (TynelTryFrame* tf = head; tf; tf = tf->prev) {
    if (tf->caught) {
      tynel_gc_mark_range(&tf->caught, sizeof(tf->caught), sorted, nblocks, worklist, wl_len);
    }
  }
}

static TynelError* tynel_new_error(uint32_t type_id, int32_t class_id, TynelString name, TynelString message) {
  TynelError* err = (TynelError*)tynel_alloc(sizeof(TynelError), type_id);
  err->class_id = class_id;
  err->name = name;
  err->message = message;
  err->stack = (TynelString){ NULL, 0 };
  err->payload = NULL;
  return err;
}

static void tynel_error_attach(TynelError* err, void* payload, int32_t class_id) {
  if (!err) tynel_data_error();
  err->class_id = class_id;
  err->payload = payload;
}

static void tynel_error_set_name(TynelError* err, TynelString name) {
  if (!err) tynel_data_error();
  err->name = name;
}

static void* tynel_error_unwrap(TynelError* err) {
  if (!err) tynel_data_error();
  if (!err->payload) tynel_data_error();
  return err->payload;
}

static void tynel_fprint_utf16(FILE* out, TynelString s) {
  for (int32_t i = 0; i < s.length; i++) {
    uint32_t cp = s.data[i];
    if (cp >= 0xD800 && cp <= 0xDBFF && i + 1 < s.length) {
      uint32_t lo = s.data[i + 1];
      if (lo >= 0xDC00 && lo <= 0xDFFF) {
        cp = 0x10000 + (((cp - 0xD800) << 10) | (lo - 0xDC00));
        i++;
      }
    }
    if (cp < 0x80) {
      fputc((int)cp, out);
    } else if (cp < 0x800) {
      fputc((int)(0xC0 | (cp >> 6)), out);
      fputc((int)(0x80 | (cp & 0x3F)), out);
    } else if (cp < 0x10000) {
      fputc((int)(0xE0 | (cp >> 12)), out);
      fputc((int)(0x80 | ((cp >> 6) & 0x3F)), out);
      fputc((int)(0x80 | (cp & 0x3F)), out);
    } else {
      fputc((int)(0xF0 | (cp >> 18)), out);
      fputc((int)(0x80 | ((cp >> 12) & 0x3F)), out);
      fputc((int)(0x80 | ((cp >> 6) & 0x3F)), out);
      fputc((int)(0x80 | (cp & 0x3F)), out);
    }
  }
}

static void tynel_throw(TynelError* err) {
  if (tynel_try_top) {
    TynelTryFrame* top = tynel_try_top;
    top->caught = err;
    tynel_try_top = top->prev;
    tynel_gc_root_top = top->gc_root_top;
    longjmp(top->env, 1);
  }
  fputs("Uncaught ", stderr);
  if (err && err->name.length > 0) {
    tynel_fprint_utf16(stderr, err->name);
  } else {
    fputs("Error", stderr);
  }
  if (err && err->message.length > 0) {
    fputs(": ", stderr);
    tynel_fprint_utf16(stderr, err->message);
  }
  fputc('\n', stderr);
  exit(TYNEL_EXIT_UNCAUGHT_EXCEPTION);
}

static double tynel_from_bits(uint64_t bits) {
  double v;
  memcpy(&v, &bits, sizeof(v));
  return v;
}

static int32_t tynel_to_i32(double v) {
  if (!isfinite(v) || v == 0.0) return 0;
  double t = trunc(v);
  double m = fmod(t, 4294967296.0);
  if (m < 0.0) m += 4294967296.0;
  uint32_t u = (uint32_t)m;
  return (int32_t)u;
}

static uint32_t tynel_to_u32(double v) {
  return (uint32_t)tynel_to_i32(v);
}

static int32_t tynel_check_index(double v, int32_t length) {
  if (!isfinite(v) || trunc(v) != v || v < 0.0 || v >= (double)length) {
    tynel_data_error();
  }
  return (int32_t)v;
}

static uint8_t tynel_str_eq(TynelString a, TynelString b) {
  if (a.length != b.length) return 0;
  if (a.length == 0) return 1;
  return memcmp(a.data, b.data, (size_t)a.length * sizeof(uint16_t)) == 0 ? 1 : 0;
}

static TynelString tynel_concat(TynelString a, TynelString b) {
  int32_t total = a.length + b.length;
  if (total == 0) return (TynelString){ NULL, 0 };
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)total * sizeof(uint16_t));
  if (a.length > 0) memcpy(buf, a.data, (size_t)a.length * sizeof(uint16_t));
  if (b.length > 0) memcpy(buf + a.length, b.data, (size_t)b.length * sizeof(uint16_t));
  return (TynelString){ buf, total };
}

static TynelString tynel_ascii_to_string(const char* s) {
  if (!s || !s[0]) return (TynelString){ NULL, 0 };
  int32_t len = (int32_t)strlen(s);
  uint16_t* buf = (uint16_t*)tynel_arena_alloc(&tynel_global_arena, (size_t)len * sizeof(uint16_t));
  for (int32_t i = 0; i < len; i++) {
    buf[i] = (uint16_t)(unsigned char)s[i];
  }
  return (TynelString){ buf, len };
}

static void tynel_format_finite_number(double v, char* out, size_t cap) {
  int neg = signbit(v) ? 1 : 0;
  double av = neg ? -v : v;
  uint64_t want_bits = 0;
  memcpy(&want_bits, &av, sizeof(want_bits));

  char buf[64];
  int found = 0;
  for (int prec = 1; prec <= 17; prec++) {
    snprintf(buf, sizeof(buf), "%.*e", prec - 1, av);
    double parsed = strtod(buf, NULL);
    uint64_t got_bits = 0;
    memcpy(&got_bits, &parsed, sizeof(got_bits));
    if (got_bits == want_bits) {
      found = 1;
      break;
    }
  }
  if (!found) {
    snprintf(buf, sizeof(buf), "%.16e", av);
  }

  char digits[32];
  int nd = 0;
  const char* p = buf;
  while (*p && *p != 'e' && *p != 'E') {
    if (*p >= '0' && *p <= '9') {
      digits[nd++] = *p;
    }
    p++;
  }
  int exp10 = 0;
  if (*p == 'e' || *p == 'E') {
    exp10 = (int)strtol(p + 1, NULL, 10);
  }
  while (nd > 1 && digits[nd - 1] == '0') {
    nd--;
  }
  digits[nd] = '\0';

  size_t pos = 0;
  if (neg && pos + 1 < cap) out[pos++] = '-';
  if (exp10 < -4 || exp10 >= 6) {
    if (pos + 1 < cap) out[pos++] = digits[0];
    if (nd > 1) {
      if (pos + 1 < cap) out[pos++] = '.';
      for (int i = 1; i < nd && pos + 1 < cap; i++) out[pos++] = digits[i];
    }
    snprintf(out + pos, cap - pos, "e%+03d", exp10);
    return;
  }
  if (exp10 < 0) {
    if (pos + 2 < cap) { out[pos++] = '0'; out[pos++] = '.'; }
    for (int i = 0; i < -exp10 - 1 && pos + 1 < cap; i++) out[pos++] = '0';
    for (int i = 0; i < nd && pos + 1 < cap; i++) out[pos++] = digits[i];
    out[pos] = '\0';
    return;
  }
  int int_digits = exp10 + 1;
  if (int_digits >= nd) {
    for (int i = 0; i < nd && pos + 1 < cap; i++) out[pos++] = digits[i];
    for (int i = nd; i < int_digits && pos + 1 < cap; i++) out[pos++] = '0';
    out[pos] = '\0';
    return;
  }
  for (int i = 0; i < int_digits && pos + 1 < cap; i++) out[pos++] = digits[i];
  if (pos + 1 < cap) out[pos++] = '.';
  for (int i = int_digits; i < nd && pos + 1 < cap; i++) out[pos++] = digits[i];
  out[pos] = '\0';
}

static TynelString tynel_number_to_string(double v) {
  if (isnan(v)) return tynel_ascii_to_string("NaN");
  if (isinf(v)) return tynel_ascii_to_string(signbit(v) ? "-Infinity" : "Infinity");
  if (v == 0.0) return tynel_ascii_to_string("0");
  char out[64];
  tynel_format_finite_number(v, out, sizeof(out));
  return tynel_ascii_to_string(out);
}

static void tynel_print_number(double v) {
  if (isnan(v)) { puts("NaN"); return; }
  if (isinf(v)) { puts(signbit(v) ? "-Inf" : "+Inf"); return; }
  if (v == 0.0) { puts(signbit(v) ? "-0" : "0"); return; }
  char out[64];
  tynel_format_finite_number(v, out, sizeof(out));
  puts(out);
}

#ifndef _WIN32
static TynelOsMutex tynel_promise_mu = PTHREAD_MUTEX_INITIALIZER;
static TynelOsCond tynel_promise_cv = PTHREAD_COND_INITIALIZER;
static void tynel_promise_os_init(void) {}
#else
static TynelOsMutex tynel_promise_mu;
static TynelOsCond tynel_promise_cv;
static INIT_ONCE tynel_promise_init_once = INIT_ONCE_STATIC_INIT;
static BOOL CALLBACK tynel_promise_win_init_cb(PINIT_ONCE once, PVOID param, PVOID* ctx) {
  (void)once; (void)param; (void)ctx;
  tynel_os_mutex_init(&tynel_promise_mu);
  tynel_os_cond_init(&tynel_promise_cv);
  return TRUE;
}
static void tynel_promise_os_init(void) {
  InitOnceExecuteOnce(&tynel_promise_init_once, tynel_promise_win_init_cb, NULL, NULL);
}
#endif

static TynelPromise* tynel_promise_new_pending(uint32_t type_id) {
  TynelPromise* p = (TynelPromise*)tynel_alloc(sizeof(TynelPromise), type_id);
  p->state = 0;
  p->value = NULL;
  p->err = NULL;
  return p;
}

static void tynel_promise_settle_resolve(TynelPromise* p, void* boxed_val) {
  if (!p) return;
  tynel_promise_os_init();
  tynel_os_mutex_lock(&tynel_promise_mu);
  if (p->state == 0) {
    p->value = boxed_val;
    p->err = NULL;
    p->state = 1;
    tynel_os_cond_broadcast(&tynel_promise_cv);
  }
  tynel_os_mutex_unlock(&tynel_promise_mu);
}

static void tynel_promise_settle_reject(TynelPromise* p, TynelError* err) {
  if (!p) return;
  if (!err) {
    err = tynel_new_error(0, 0, tynel_ascii_to_string("Error"), (TynelString){ NULL, 0 });
  }
  tynel_promise_os_init();
  tynel_os_mutex_lock(&tynel_promise_mu);
  if (p->state == 0) {
    p->value = NULL;
    p->err = err;
    p->state = 2;
    tynel_os_cond_broadcast(&tynel_promise_cv);
  }
  tynel_os_mutex_unlock(&tynel_promise_mu);
}

static int32_t tynel_promise_state_load(TynelPromise* p) {
  if (!p) return 0;
  tynel_promise_os_init();
  tynel_os_mutex_lock(&tynel_promise_mu);
  int32_t st = p->state;
  tynel_os_mutex_unlock(&tynel_promise_mu);
  return st;
}

static void tynel_promise_wait_settled(TynelPromise* p) {
  if (!p) return;
  tynel_promise_os_init();
  tynel_os_mutex_lock(&tynel_promise_mu);
  while (p->state == 0) {
    tynel_os_cond_wait(&tynel_promise_cv, &tynel_promise_mu);
  }
  tynel_os_mutex_unlock(&tynel_promise_mu);
}

static TynelPromise* tynel_promise_resolved(uint32_t type_id, void* boxed_val) {
  TynelPromise* p = (TynelPromise*)tynel_alloc(sizeof(TynelPromise), type_id);
  p->state = 1;
  p->value = boxed_val;
  p->err = NULL;
  return p;
}

static TynelPromise* tynel_promise_rejected(uint32_t type_id, TynelError* err) {
  TynelPromise* p = (TynelPromise*)tynel_alloc(sizeof(TynelPromise), type_id);
  p->state = 2;
  p->value = NULL;
  if (!err) {
    err = tynel_new_error(0, 0, tynel_ascii_to_string("Error"), (TynelString){ NULL, 0 });
  }
  p->err = err;
  return p;
}

static void* tynel_promise_await_raw(TynelPromise* p) {
  if (!p) {
    tynel_throw(tynel_new_error(0, 1, tynel_ascii_to_string("TypeError"), tynel_ascii_to_string("cannot await nil Promise")));
  }
  tynel_promise_wait_settled(p);
  if (p->state == 2) {
    tynel_throw(p->err);
  }
  if (p->state != 1) {
    tynel_data_error();
  }
  return p->value;
}

static void tynel_promise_await_void(TynelPromise* p) {
  (void)tynel_promise_await_raw(p);
}

typedef struct TynelRaceArgs {
  TynelPromise* out;
  TynelPromise** items;
  int32_t count;
} TynelRaceArgs;

static void* tynel_promise_race_worker(void* raw) {
  TynelRaceArgs* a = (TynelRaceArgs*)raw;
  TynelPromise* out = a->out;
  TynelPromise** items = a->items;
  int32_t count = a->count;
  free(a);
  (void)tynel_thread_state();
  tynel_promise_os_init();
  tynel_os_mutex_lock(&tynel_promise_mu);
  while (out->state == 0) {
    int found = 0;
    for (int32_t i = 0; i < count; i++) {
      TynelPromise* p = items[i];
      if (!p) {
        out->err = tynel_new_error(0, 1, tynel_ascii_to_string("TypeError"), tynel_ascii_to_string("nil Promise in Promise.race"));
        out->state = 2;
        tynel_os_cond_broadcast(&tynel_promise_cv);
        found = 1;
        break;
      }
      if (p->state == 1) {
        out->value = p->value;
        out->state = 1;
        tynel_os_cond_broadcast(&tynel_promise_cv);
        found = 1;
        break;
      }
      if (p->state == 2) {
        out->err = p->err;
        out->state = 2;
        tynel_os_cond_broadcast(&tynel_promise_cv);
        found = 1;
        break;
      }
    }
    if (found) break;
    tynel_os_cond_wait(&tynel_promise_cv, &tynel_promise_mu);
  }
  tynel_os_mutex_unlock(&tynel_promise_mu);
  free(items);
  tynel_thread_state_deactivate();
  tynel_gc_task_leave();
  return NULL;
}

static TynelPromise* tynel_promise_race(uint32_t type_id, TynelSlice items) {
  if (items.length == 0) {
    return tynel_promise_new_pending(type_id);
  }
  TynelPromise** arr = (TynelPromise**)items.data;
  for (int32_t i = 0; i < items.length; i++) {
    TynelPromise* p = arr[i];
    if (!p) {
      return tynel_promise_rejected(type_id, tynel_new_error(0, 1, tynel_ascii_to_string("TypeError"), tynel_ascii_to_string("nil Promise in Promise.race")));
    }
    int32_t st = tynel_promise_state_load(p);
    if (st == 2) return tynel_promise_rejected(type_id, p->err);
    if (st == 1) return tynel_promise_resolved(type_id, p->value);
  }
  TynelPromise* out = tynel_promise_new_pending(type_id);
  TynelRaceArgs* a = (TynelRaceArgs*)malloc(sizeof(TynelRaceArgs));
  TynelPromise** copy = (TynelPromise**)malloc((size_t)items.length * sizeof(TynelPromise*));
  if (!a || !copy) tynel_data_error();
  memcpy(copy, arr, (size_t)items.length * sizeof(TynelPromise*));
  a->out = out;
  a->items = copy;
  a->count = items.length;
  tynel_gc_task_enter();
  if (tynel_os_spawn_detached(tynel_promise_race_worker, a) != 0) {
    free(copy);
    free(a);
    tynel_gc_task_leave();
    tynel_data_error();
  }
  return out;
}

static void tynel_print_bool(uint8_t v) {
  puts(v ? "true" : "false");
}

static void tynel_print_string(TynelString s) {
  for (int32_t i = 0; i < s.length; i++) {
    uint32_t cp = s.data[i];
    if (cp >= 0xD800 && cp <= 0xDBFF && i + 1 < s.length) {
      uint32_t lo = s.data[i + 1];
      if (lo >= 0xDC00 && lo <= 0xDFFF) {
        cp = 0x10000 + (((cp - 0xD800) << 10) | (lo - 0xDC00));
        i++;
      }
    }
    if (cp < 0x80) {
      putchar((int)cp);
    } else if (cp < 0x800) {
      putchar((int)(0xC0 | (cp >> 6)));
      putchar((int)(0x80 | (cp & 0x3F)));
    } else if (cp < 0x10000) {
      putchar((int)(0xE0 | (cp >> 12)));
      putchar((int)(0x80 | ((cp >> 6) & 0x3F)));
      putchar((int)(0x80 | (cp & 0x3F)));
    } else {
      putchar((int)(0xF0 | (cp >> 18)));
      putchar((int)(0x80 | ((cp >> 12) & 0x3F)));
      putchar((int)(0x80 | ((cp >> 6) & 0x3F)));
      putchar((int)(0x80 | (cp & 0x3F)));
    }
  }
  putchar('\n');
}
`
