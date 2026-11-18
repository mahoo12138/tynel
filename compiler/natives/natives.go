// Package natives 定义 Tynel Native ABI 的绑定契约。
//
// 它用稳定的逻辑 Native ID（如 "tynel.math.sin"）把编译器标准库与后端支持函数
// 解耦：前端、NIR 与校验器只认识这份契约，不出现 Go 包名或符号名。
package natives

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

const (
	// Name 是 Native ABI 的稳定标识。
	Name = "tynel-native-abi"
	// Version 是当前 Native ABI 版本。已有绑定签名或语义变化时递增。
	Version = 1
	// DefaultTarget 是当前已验证的目标平台。
	DefaultTarget = "darwin/arm64"
)

// 内置值类型标签，与 nir.TypeNumber..TypeNever 的内置 ID 保持一致。
// 这样 natives 保持零依赖叶包，具体相等性由 nir 包单元测试断言。
const (
	TypeNumber = 1
	TypeBool   = 2
	TypeVoid   = 3
	TypeString = 4
)

// Effect 描述一个原生绑定的可观察副作用分类。
type Effect string

const (
	// EffectPure 表示无 I/O、无可变全局状态的纯计算。
	EffectPure Effect = "pure"
	// EffectIO 表示会向标准流或外部通道读写数据的原生操作。
	EffectIO Effect = "io"
	// EffectProcess 表示读取进程上下文或控制进程生命周期的原生操作。
	EffectProcess Effect = "process"
)

// Valid 报告副作用标签是否为已定义的 Native ABI 分类。
func (e Effect) Valid() bool {
	switch e {
	case EffectPure, EffectIO, EffectProcess:
		return true
	}
	return false
}

// Binding 描述一个注册过的原生函数绑定。
type Binding struct {
	ID      string   `json:"id"`
	Params  []int    `json:"params"`
	Result  int      `json:"result"`
	Effect  Effect   `json:"effect"`
	Targets []string `json:"targets"`
	Doc     string   `json:"doc,omitempty"`
}

// Snapshot 是 Native ABI 的机器可读契约快照，按 ID 排序输出。
type Snapshot struct {
	SchemaVersion int       `json:"schemaVersion"`
	Name          string    `json:"name"`
	Version       int       `json:"version"`
	Target        string    `json:"target"`
	Bindings      []Binding `json:"bindings"`
}

// VersionString 返回写进构建记录与快照的版本标识。
func VersionString() string {
	return fmt.Sprintf("%s/%d", Name, Version)
}

var registry = buildRegistry()

func buildRegistry() map[string]Binding {
	targets := []string{DefaultTarget}
	type bindingSpec struct {
		id     string
		params []int
		result int
		doc    string
	}
	num1 := []int{TypeNumber}
	num2 := []int{TypeNumber, TypeNumber}
	str1 := []int{TypeString}
	strNum := []int{TypeString, TypeNumber}
	strNum2 := []int{TypeString, TypeNumber, TypeNumber}
	str2 := []int{TypeString, TypeString}
	str2Num := []int{TypeString, TypeString, TypeNumber}

	pureSpecs := []bindingSpec{
		// @tynel/math (22)
		{"tynel.math.abs", num1, TypeNumber, "绝对值"},
		{"tynel.math.acos", num1, TypeNumber, "反余弦"},
		{"tynel.math.asin", num1, TypeNumber, "反正弦"},
		{"tynel.math.atan", num1, TypeNumber, "反正切"},
		{"tynel.math.ceil", num1, TypeNumber, "向上取整"},
		{"tynel.math.cos", num1, TypeNumber, "余弦"},
		{"tynel.math.exp", num1, TypeNumber, "自然指数 e^x"},
		{"tynel.math.floor", num1, TypeNumber, "向下取整"},
		{"tynel.math.log", num1, TypeNumber, "自然对数 ln(x)"},
		{"tynel.math.log10", num1, TypeNumber, "以 10 为底的对数"},
		{"tynel.math.log2", num1, TypeNumber, "以 2 为底的对数"},
		{"tynel.math.round", num1, TypeNumber, "ECMA-262 向正无穷舍入并保留 -0"},
		{"tynel.math.sign", num1, TypeNumber, "符号函数（保留 ±0 与 NaN）"},
		{"tynel.math.sin", num1, TypeNumber, "正弦"},
		{"tynel.math.sqrt", num1, TypeNumber, "平方根（负数返回 NaN，-0 返回 -0）"},
		{"tynel.math.tan", num1, TypeNumber, "正切"},
		{"tynel.math.trunc", num1, TypeNumber, "向零截断小数部分"},
		{"tynel.math.atan2", num2, TypeNumber, "二维反正切 atan2(y, x)"},
		{"tynel.math.hypot", num2, TypeNumber, "欧几里得范数 sqrt(a^2 + b^2)"},
		{"tynel.math.max", num2, TypeNumber, "双参数较大值（处理 ±0 与 NaN）"},
		{"tynel.math.min", num2, TypeNumber, "双参数较小值（处理 ±0 与 NaN）"},
		{"tynel.math.pow", num2, TypeNumber, "ECMA-262 幂运算（base^exponent）"},

		// @tynel/text (21)
		{"tynel.text.char_at", strNum, TypeString, "返回指定 UTF-16 code unit 下标的单码元字符串；越界返回空串"},
		{"tynel.text.char_code_at", strNum, TypeNumber, "返回指定 UTF-16 code unit 的 16 位编码；越界返回 NaN"},
		{"tynel.text.ends_with", str2, TypeBool, "判定字符串是否以指定 UTF-16 子串结尾"},
		{"tynel.text.ends_with_at", str2Num, TypeBool, "在指定终止 UTF-16 长度处判定前缀结尾匹配"},
		{"tynel.text.from_char_code", num1, TypeString, "按 ECMA-262 ToUint16 构造单 UTF-16 code unit 字符串"},
		{"tynel.text.includes", str2, TypeBool, "判定字符串是否包含指定 UTF-16 子串"},
		{"tynel.text.includes_from", str2Num, TypeBool, "从指定 UTF-16 起始下标判定是否包含子串"},
		{"tynel.text.index_of", str2, TypeNumber, "返回首次匹配的 UTF-16 code unit 下标，未命中返回 -1"},
		{"tynel.text.index_of_from", str2Num, TypeNumber, "从指定 UTF-16 起始下标正向查找子串"},
		{"tynel.text.last_index_of", str2, TypeNumber, "从末尾反向查找子串并按 UTF-16 下标返回"},
		{"tynel.text.last_index_of_from", str2Num, TypeNumber, "从指定 UTF-16 下标反向查找子串（NaN 视为末尾）"},
		{"tynel.text.repeat", strNum, TypeString, "按整数次数重复字符串；负数或 +Inf 按运行时数据错误退出 6"},
		{"tynel.text.slice", strNum2, TypeString, "按 ECMA-262 slice 规则复制 UTF-16 子串（支持负下标）"},
		{"tynel.text.slice_from", strNum, TypeString, "从指定 UTF-16 下标起复制到末尾（支持负下标）"},
		{"tynel.text.starts_with", str2, TypeBool, "判定字符串是否以指定 UTF-16 子串开头"},
		{"tynel.text.starts_with_at", str2Num, TypeBool, "从指定 UTF-16 起始下标判定前缀匹配"},
		{"tynel.text.substring", strNum2, TypeString, "按 ECMA-262 substring 规则复制 UTF-16 子串（自动交换乱序端点）"},
		{"tynel.text.substring_from", strNum, TypeString, "按 ECMA-262 substring 规则从起点复制到末尾"},
		{"tynel.text.trim", str1, TypeString, "移除首尾 ECMA-262 空白与行终结符"},
		{"tynel.text.trim_end", str1, TypeString, "移除尾部 ECMA-262 空白与行终结符"},
		{"tynel.text.trim_start", str1, TypeString, "移除头部 ECMA-262 空白与行终结符"},
	}

	processSpecs := []bindingSpec{
		// @tynel/process (3)
		{"tynel.process.arg_count", []int{}, TypeNumber, "返回用户命令行参数个数（os.Args[1:] 长度）"},
		{"tynel.process.arg_at", num1, TypeString, "返回指定下标的用户命令行参数（越界或非整数按数据错误退出 6）"},
		{"tynel.process.exit", num1, TypeVoid, "以受控整数退出码 [0, 255] 结束当前进程（非法退出码按状态 6 退出）"},
	}

	ioSpecs := []bindingSpec{
		// @tynel/io (4)
		{"tynel.io.write_stdout", str1, TypeVoid, "将 UTF-16 文本转为 UTF-8 直接写入标准输出（不换行）"},
		{"tynel.io.write_stdout_line", str1, TypeVoid, "将 UTF-16 文本转为 UTF-8 并换行写入标准输出"},
		{"tynel.io.write_stderr", str1, TypeVoid, "将 UTF-16 文本转为 UTF-8 直接写入标准错误（不换行）"},
		{"tynel.io.write_stderr_line", str1, TypeVoid, "将 UTF-16 文本转为 UTF-8 并换行写入标准错误"},
	}

	out := make(map[string]Binding, len(pureSpecs)+len(processSpecs)+len(ioSpecs))
	registerGroup := func(effect Effect, group []bindingSpec) {
		for _, spec := range group {
			out[spec.id] = Binding{
				ID:      spec.id,
				Params:  append([]int{}, spec.params...),
				Result:  spec.result,
				Effect:  effect,
				Targets: append([]string{}, targets...),
				Doc:     spec.doc,
			}
		}
	}
	registerGroup(EffectPure, pureSpecs)
	registerGroup(EffectProcess, processSpecs)
	registerGroup(EffectIO, ioSpecs)
	return out
}

// Lookup 按稳定 Native ID 查找绑定。返回的切片副本与原表隔离。
func Lookup(id string) (Binding, bool) {
	b, ok := registry[id]
	if !ok {
		return Binding{}, false
	}
	b.Params = append([]int{}, b.Params...)
	b.Targets = append([]string{}, b.Targets...)
	return b, true
}

// SupportsTarget 报告绑定是否声明支持指定目标平台。
func SupportsTarget(b Binding, target string) bool {
	for _, item := range b.Targets {
		if item == target {
			return true
		}
	}
	return false
}

// All 返回按 ID 升序排列的全部已注册原生绑定。
func All() []Binding {
	keys := make([]string, 0, len(registry))
	for k := range registry {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Binding, 0, len(keys))
	for _, k := range keys {
		b, _ := Lookup(k)
		out = append(out, b)
	}
	return out
}

// Current 返回当前 Native ABI 的结构化快照。
func Current() Snapshot {
	return Snapshot{
		SchemaVersion: 1,
		Name:          Name,
		Version:       Version,
		Target:        DefaultTarget,
		Bindings:      All(),
	}
}

// Encode 返回稳定的缩进 JSON（末尾换行）。
func Encode() ([]byte, error) {
	data, err := json.MarshalIndent(Current(), "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Digest 返回 Native ABI 快照的规范 SHA256 十六进制摘要。
func Digest() string {
	data, err := Encode()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
