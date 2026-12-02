package backend

import (
	"sort"
	"sync"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// DefaultBackend 是默认原生后端标识。
const DefaultBackend = "gofork"

// KnownBuiltins 是 Tynel 已知的内置原生后端集合。
// 若某个发行构建未编入其中某项，Create 会返回 build.backend-not-compiled 以便与未知名称区分。
var KnownBuiltins = []string{DefaultBackend, "c99"}

// Capabilities 描述一个原生后端的契约版本、运行时依赖、目标平台与 NIR 特性支持矩阵。
// Targets 表示后端理论支持的目标平台集合；AvailableTargets 表示当前宿主
// 已安装工具链实际可构建的目标平台集合（若为空则由 Prepared.AvailableTargets 补充）。
type Capabilities struct {
	Name              string         `json:"name"`
	ABIVersion        string         `json:"abiVersion"`
	NIRContract       string         `json:"nirContract"`
	RequiresGoRuntime bool           `json:"requiresGoRuntime"`
	Targets           []string       `json:"targets"`
	AvailableTargets  []string       `json:"availableTargets,omitempty"`
	Features          *FeatureMatrix `json:"features,omitempty"`
}

// ValidateTarget 校验请求目标是否属于给定支持集合。
// 不支持时返回包含 backend、requested target 与 supported targets 的结构化能力诊断。
func ValidateTarget(backendName, requested string, supported []string) error {
	if requested == "" {
		return nil
	}
	for _, t := range supported {
		if t == requested {
			return nil
		}
	}
	return diagnostic.New(diagnostic.Capability, "build.unsupported-target",
		"后端 %q 不支持目标平台 %q；当前支持的目标：%v", backendName, requested, supported)
}

// Factory 创建后端实例。
type Factory func() Backend

type entry struct {
	caps    Capabilities
	factory Factory
}

var (
	regMu    sync.RWMutex
	registry = make(map[string]entry)
)

// Register 向全局后端注册表登记一个具名后端实现。
func Register(caps Capabilities, factory Factory) {
	if caps.Name == "" || factory == nil {
		return
	}
	regMu.Lock()
	defer regMu.Unlock()
	registry[caps.Name] = entry{caps: caps, factory: factory}
}

// Unregister 从全局后端注册表注销具名后端（主要用于测试未编入/动态卸载场景）。
func Unregister(name string) {
	regMu.Lock()
	defer regMu.Unlock()
	delete(registry, name)
}

// IsKnownBuiltin 判断名称是否属于 Tynel 已知的内置原生后端集合。
func IsKnownBuiltin(name string) bool {
	for _, b := range KnownBuiltins {
		if b == name {
			return true
		}
	}
	return false
}

// Create 按名称实例化已注册的原生后端。
// 区分三类错误：未知名称（build.unknown-backend）、未编入当前二进制的内置后端（build.backend-not-compiled），
// 以及已注册但运行时工具链不可用（由 Backend.Prepare 返回环境诊断）。
func Create(name string) (Backend, Capabilities, error) {
	regMu.RLock()
	e, ok := registry[name]
	regMu.RUnlock()
	if !ok {
		if IsKnownBuiltin(name) {
			return nil, Capabilities{}, diagnostic.New(diagnostic.Capability, "build.backend-not-compiled",
				"内置原生后端 %q 未编译进当前二进制；已注册后端：%v", name, RegisteredNames())
		}
		return nil, Capabilities{}, diagnostic.New(diagnostic.Usage, "build.unknown-backend",
			"未知的原生后端 %q；已注册后端：%v", name, RegisteredNames())
	}
	return e.factory(), e.caps, nil
}

// Describe 查询已注册后端的能力描述符。
func Describe(name string) (Capabilities, bool) {
	regMu.RLock()
	e, ok := registry[name]
	regMu.RUnlock()
	return e.caps, ok
}

// RegisteredNames 返回按字母序排列的已注册后端名称列表。
func RegisteredNames() []string {
	regMu.RLock()
	defer regMu.RUnlock()
	names := make([]string, 0, len(registry))
	for k := range registry {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
