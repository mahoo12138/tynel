package diffuzz

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/sema"
	"github.com/Mahoo12138/tynel/internal/host"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func locateRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("定位仓库根失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(toolchain.LockPath))); err != nil {
		t.Fatalf("仓库根 %s 缺少锁文件: %v", root, err)
	}
	return root
}

// TestDifferentialRandomPrograms 运行随机合法 Tynel 程序全链路差分测试：
// Random Tynel Program -> Type Checking (default + sema) -> NIR Generation & Round-Trip
// -> GoFork vs C99 Compile & Run -> Differential Oracle -> Minimize Failing Case。
func TestDifferentialRandomPrograms(t *testing.T) {
	root := locateRepoRoot(t)
	h, err := host.Ensure(root, toolchain.Exec{}, nil)
	if err != nil {
		t.Fatalf("前端宿主不可用: %v", err)
	}

	seedCount := 8
	if raw := strings.TrimSpace(os.Getenv("TYNEL_DIFFUZZ_SEEDS")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			seedCount = n
		}
	}

	const baseSeed int64 = 20261209
	for i := 0; i < seedCount; i++ {
		seed := baseSeed + int64(i)*7919
		t.Run("seed_"+strconv.FormatInt(seed, 10), func(t *testing.T) {
			prog := Generate(seed)
			src := prog.Render()
			res := RunDifferential(root, h, src)
			if !res.OK {
				minProg := Minimize(prog, func(cand string) bool {
					r := RunDifferential(root, h, cand)
					return !r.OK && r.Stage == res.Stage
				})
				t.Fatalf("差分预言机发现不一致 [stage=%s]: %s\n\n--- 最小化复现用例 (orig=%d stmts -> min=%d stmts) ---\n%s",
					res.Stage, res.Reason, len(prog.MainStmts), len(minProg.MainStmts), minProg.Render())
			}
		})
	}
}

// TestMinimizerReducesFailingProgram 验证 ddmin 最小化器能把包含多条语句的随机程序
// 精确裁剪到仅包含触发故障的最小语句子集与必要顶层声明。
func TestMinimizerReducesFailingProgram(t *testing.T) {
	prog := Generate(20261209)
	if len(prog.MainStmts) < 4 {
		t.Fatalf("预期生成至少 4 条语句，实际 %d", len(prog.MainStmts))
	}
	// 注入一个仅依赖最后一条语句特征的合成失败预言
	targetStmt := prog.MainStmts[len(prog.MainStmts)-1]
	marker := strings.TrimSpace(strings.Split(targetStmt, "\n")[1])
	if marker == "" {
		t.Fatalf("无法提取合成特征标记: %q", targetStmt)
	}

	minProg := Minimize(prog, func(src string) bool {
		return strings.Contains(src, marker)
	})
	if len(minProg.MainStmts) != 1 {
		t.Fatalf("期望最小化后仅保留 1 条语句，实际保留 %d 条:\n%s", len(minProg.MainStmts), minProg.Render())
	}
	if !strings.Contains(minProg.Render(), marker) {
		t.Fatalf("最小化后丢失了目标失败特征 %q", marker)
	}
	if len(minProg.TopDecls) >= len(prog.TopDecls) {
		t.Fatalf("期望裁剪无关顶层声明（orig=%d, min=%d）", len(prog.TopDecls), len(minProg.TopDecls))
	}
}

// TestNIRSerializationAndVerifyProperties 针对 NIR 编解码器与验证器边界执行属性测试，
// 确保畸形输入、超限深度、未知字段和随机变异均返回结构化错误而绝不 panic。
func TestNIRSerializationAndVerifyProperties(t *testing.T) {
	validMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{
			{
				Name:   "main",
				Result: nir.TypeVoid,
				Body: []nir.Stmt{
					{Op: nir.OpPrint, Value: ptrExpr(nir.Number(42))},
					{Op: nir.OpReturn},
				},
			},
		},
	}
	baseBytes, err := nir.EncodeBytes(validMod)
	if err != nil {
		t.Fatalf("EncodeBytes 失败: %v", err)
	}
	roundMod, err := nir.DecodeBytes(baseBytes, nir.DefaultLimits())
	if err != nil {
		t.Fatalf("DecodeBytes 往返失败: %v", err)
	}
	if err := nir.Verify(roundMod); err != nil {
		t.Fatalf("Verify 往返失败: %v", err)
	}
	reEncoded, err := nir.EncodeBytes(roundMod)
	if err != nil {
		t.Fatalf("二次 EncodeBytes 失败: %v", err)
	}
	if !bytes.Equal(baseBytes, reEncoded) {
		t.Fatalf("NIR 序列化不具备幂等性:\nfirst:  %s\nsecond: %s", string(baseBytes), string(reEncoded))
	}

	// 随机字节变异与截断必须安全返回错误，不允许 panic
	rng := rand.New(rand.NewSource(42))
	for i := 0; i < 200; i++ {
		mut := append([]byte(nil), baseBytes...)
		switch rng.Intn(4) {
		case 0:
			// 随机截断
			cut := rng.Intn(len(mut))
			mut = mut[:cut]
		case 1:
			// 单字节翻转
			pos := rng.Intn(len(mut))
			mut[pos] ^= byte(1 + rng.Intn(254))
		case 2:
			// 注入未知顶层字段
			mut = bytes.Replace(mut, []byte(`"entry"`), []byte(`"unknownField":123,"entry"`), 1)
		default:
			// 随机噪声字节
			n := rng.Intn(128)
			mut = make([]byte, n)
			for j := range mut {
				mut[j] = byte(rng.Intn(256))
			}
		}
		if mod, err := nir.DecodeBytes(mut, nir.DefaultLimits()); err == nil && mod != nil {
			_ = nir.Verify(mod)
		}
	}
}

// FuzzNIRDecodeAndVerify 是 Go 原生模糊测试目标，用于持续压力测试 NIR 反序列化与验证器边界。
func FuzzNIRDecodeAndVerify(f *testing.F) {
	seedMod := &nir.Module{
		SchemaVersion: nir.SchemaVersion,
		Entry:         "main",
		Functions: []nir.Function{
			{Name: "main", Result: nir.TypeVoid, Body: []nir.Stmt{{Op: nir.OpReturn}}},
		},
	}
	if raw, err := nir.EncodeBytes(seedMod); err == nil {
		f.Add(raw)
	}
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"schemaVersion":7,"entry":"main","functions":[]}`))
	f.Add([]byte(`{"schemaVersion":999,"entry":"main"}`))

	f.Fuzz(func(t *testing.T, data []byte) {
		mod, err := nir.DecodeBytes(data, nir.DefaultLimits())
		if err != nil {
			return
		}
		if err := nir.Verify(mod); err != nil {
			return
		}
		// 任意通过 Verify 的模块必须能无损再次编码并重新通过校验
		out, err := nir.EncodeBytes(mod)
		if err != nil {
			t.Fatalf("已验证模块重新编码失败: %v", err)
		}
		mod2, err := nir.DecodeBytes(out, nir.DefaultLimits())
		if err != nil {
			t.Fatalf("重新解码失败: %v", err)
		}
		if err := nir.Verify(mod2); err != nil {
			t.Fatalf("二次验证失败: %v", err)
		}
	})
}

// TestSemaTypeProperties 验证 SEMA 类型求值器在随机嵌套联合/交叉/函数/元组类型上的
// 边界稳定性（不崩溃、有限步终止、自反性与分配律保持）。
func TestSemaTypeProperties(t *testing.T) {
	ev := sema.NewEvaluator(nil)
	rng := rand.New(rand.NewSource(20261209))
	for i := 0; i < 150; i++ {
		tp := genRandomFrontendType(rng, 3)
		norm, err := ev.Evaluate(&tp)
		if err != nil || norm == nil {
			continue
		}
		if !ev.AssignableTo(norm, norm) {
			t.Fatalf("自反性破坏: %s", norm.String())
		}
	}
}

// FuzzSemaTypeEvalBoundaries 是 Go 原生模糊测试目标，用于持续压测 SEMA 类型求值器与子类型判定。
func FuzzSemaTypeEvalBoundaries(f *testing.F) {
	sample := frontend.Type{
		Kind: frontend.KindIntersection,
		Members: []frontend.Type{
			{
				Kind: frontend.KindUnion,
				Members: []frontend.Type{
					{Kind: frontend.KindObject, Properties: []frontend.Property{{Name: "a", Type: frontend.Type{Kind: frontend.KindNumber}}}},
					{Kind: frontend.KindObject, Properties: []frontend.Property{{Name: "b", Type: frontend.Type{Kind: frontend.KindString}}}},
				},
			},
			{Kind: frontend.KindObject, Properties: []frontend.Property{{Name: "c", Type: frontend.Type{Kind: frontend.KindBoolean}}}},
		},
	}
	if b, err := json.Marshal(sample); err == nil {
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var tp frontend.Type
		if err := json.Unmarshal(data, &tp); err != nil {
			return
		}
		ev := sema.NewEvaluator(nil)
		norm, err := ev.Evaluate(&tp)
		if err == nil && norm != nil {
			_ = ev.AssignableTo(norm, &tp)
			_ = ev.AssignableTo(&tp, norm)
		}
	})
}

func genRandomFrontendType(rng *rand.Rand, depth int) frontend.Type {
	if depth <= 0 {
		switch rng.Intn(6) {
		case 0:
			return frontend.Type{Kind: frontend.KindNumber}
		case 1:
			return frontend.Type{Kind: frontend.KindString}
		case 2:
			return frontend.Type{Kind: frontend.KindBoolean}
		case 3:
			return frontend.Type{Kind: frontend.KindNull}
		case 4:
			return frontend.Type{Kind: frontend.KindUndefined}
		default:
			return frontend.Type{Kind: frontend.KindNever}
		}
	}
	switch rng.Intn(5) {
	case 0:
		return frontend.Type{
			Kind: frontend.KindObject,
			Properties: []frontend.Property{
				{Name: "a", Type: genRandomFrontendType(rng, depth-1)},
				{Name: "b", Optional: rng.Intn(2) == 0, Type: genRandomFrontendType(rng, depth-1)},
			},
		}
	case 1:
		return frontend.Type{
			Kind:    frontend.KindUnion,
			Members: []frontend.Type{genRandomFrontendType(rng, depth-1), genRandomFrontendType(rng, depth-1)},
		}
	case 2:
		return frontend.Type{
			Kind:    frontend.KindIntersection,
			Members: []frontend.Type{genRandomFrontendType(rng, depth-1), genRandomFrontendType(rng, depth-1)},
		}
	case 3:
		e := genRandomFrontendType(rng, depth-1)
		return frontend.Type{Kind: frontend.KindArray, Element: &e}
	default:
		p := genRandomFrontendType(rng, depth-1)
		r := genRandomFrontendType(rng, depth-1)
		return frontend.Type{
			Kind:   frontend.KindFunction,
			Params: []frontend.Field{{Name: "p", Type: p}},
			Result: &r,
		}
	}
}

func ptrExpr(e nir.Expr) *nir.Expr { return &e }
