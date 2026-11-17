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
)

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
	mathUnary := []struct {
		id  string
		doc string
	}{
		{"tynel.math.abs", "绝对值"},
		{"tynel.math.acos", "反余弦"},
		{"tynel.math.asin", "反正弦"},
		{"tynel.math.atan", "反正切"},
		{"tynel.math.ceil", "向上取整"},
		{"tynel.math.cos", "余弦"},
		{"tynel.math.exp", "自然指数 e^x"},
		{"tynel.math.floor", "向下取整"},
		{"tynel.math.log", "自然对数 ln(x)"},
		{"tynel.math.log10", "以 10 为底的对数"},
		{"tynel.math.log2", "以 2 为底的对数"},
		{"tynel.math.round", "ECMA-262 向正无穷舍入并保留 -0"},
		{"tynel.math.sign", "符号函数（保留 ±0 与 NaN）"},
		{"tynel.math.sin", "正弦"},
		{"tynel.math.sqrt", "平方根（负数返回 NaN，-0 返回 -0）"},
		{"tynel.math.tan", "正切"},
		{"tynel.math.trunc", "向零截断小数部分"},
	}
	mathBinary := []struct {
		id  string
		doc string
	}{
		{"tynel.math.atan2", "二维反正切 atan2(y, x)"},
		{"tynel.math.hypot", "欧几里得范数 sqrt(a^2 + b^2)"},
		{"tynel.math.max", "双参数较大值（处理 ±0 与 NaN）"},
		{"tynel.math.min", "双参数较小值（处理 ±0 与 NaN）"},
		{"tynel.math.pow", "ECMA-262 幂运算（base^exponent）"},
	}

	out := make(map[string]Binding, len(mathUnary)+len(mathBinary))
	for _, item := range mathUnary {
		out[item.id] = Binding{
			ID:      item.id,
			Params:  []int{TypeNumber},
			Result:  TypeNumber,
			Effect:  EffectPure,
			Targets: append([]string{}, targets...),
			Doc:     item.doc,
		}
	}
	for _, item := range mathBinary {
		out[item.id] = Binding{
			ID:      item.id,
			Params:  []int{TypeNumber, TypeNumber},
			Result:  TypeNumber,
			Effect:  EffectPure,
			Targets: append([]string{}, targets...),
			Doc:     item.doc,
		}
	}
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
