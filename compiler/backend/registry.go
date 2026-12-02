package backend

import (
	"sort"
	"sync"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// DefaultBackend 是默认原生后端标识。
const DefaultBackend = "gofork"

// Capabilities 描述一个原生后端的契约版本、运行时依赖与目标平台能力。
type Capabilities struct {
	Name              string   `json:"name"`
	ABIVersion        string   `json:"abiVersion"`
	NIRContract       string   `json:"nirContract"`
	RequiresGoRuntime bool     `json:"requiresGoRuntime"`
	Targets           []string `json:"targets"`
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

// Create 按名称实例化已注册的原生后端。
func Create(name string) (Backend, Capabilities, error) {
	regMu.RLock()
	e, ok := registry[name]
	regMu.RUnlock()
	if !ok {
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
