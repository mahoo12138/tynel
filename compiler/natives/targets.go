package natives

import "strings"

const (
	// TargetTier1 表示已在真机完成编译与实机运行双验证的目标平台。
	TargetTier1 = 1
	// TargetTier2 表示已完成纯 Go CGO_ENABLED=0 交叉编译与二进制格式校验、尚未在目标机实机运行的目标平台。
	TargetTier2 = 2

	// StatusCompileAndRunVerified 表示编译与实机运行均已完成验证。
	StatusCompileAndRunVerified = "compile-and-run-verified"
	// StatusCrossCompileVerified 表示仅完成交叉编译与产物二进制格式校验，未在目标平台实机运行。
	StatusCrossCompileVerified = "cross-compile-verified"
)

// TargetSpec 描述受支持目标平台的验证分级、产物格式与限制说明。
type TargetSpec struct {
	Name         string `json:"name"`
	GOOS         string `json:"goos"`
	GOARCH       string `json:"goarch"`
	Tier         int    `json:"tier"`
	Status       string `json:"status"`
	BinaryFormat string `json:"binaryFormat"`
	CGOEnabled   string `json:"cgoEnabled"`
	Note         string `json:"note"`
}

var supportedTargets = []TargetSpec{
	{
		Name:         "darwin/arm64",
		GOOS:         "darwin",
		GOARCH:       "arm64",
		Tier:         TargetTier1,
		Status:       StatusCompileAndRunVerified,
		BinaryFormat: "macho",
		CGOEnabled:   "0",
		Note:         "主开发与实机运行验证平台（Tier 1）：支持 tynel build / build-ir 与 tynel run 实机执行，动态库白名单限于 libSystem 与 libresolv。",
	},
	{
		Name:         "linux/arm64",
		GOOS:         "linux",
		GOARCH:       "arm64",
		Tier:         TargetTier2,
		Status:       StatusCrossCompileVerified,
		BinaryFormat: "elf",
		CGOEnabled:   "0",
		Note:         "二级交叉编译目标（Tier 2）：仅在 darwin/arm64 上完成 CGO_ENABLED=0 交叉编译、ELF AArch64 头部与零动态库依赖校验，尚未在 Linux ARM64 真机实测运行。",
	},
	{
		Name:         "linux/amd64",
		GOOS:         "linux",
		GOARCH:       "amd64",
		Tier:         TargetTier2,
		Status:       StatusCrossCompileVerified,
		BinaryFormat: "elf",
		CGOEnabled:   "0",
		Note:         "二级交叉编译目标（Tier 2）：仅在 darwin/arm64 上完成 CGO_ENABLED=0 交叉编译、ELF x86_64 头部与零动态库依赖校验，尚未在 Linux x86_64 真机实测运行。",
	},
	{
		Name:         "windows/amd64",
		GOOS:         "windows",
		GOARCH:       "amd64",
		Tier:         TargetTier2,
		Status:       StatusCrossCompileVerified,
		BinaryFormat: "pe32+",
		CGOEnabled:   "0",
		Note:         "二级交叉编译目标（Tier 2）：仅在 darwin/arm64 上完成 CGO_ENABLED=0 交叉编译与 PE32+ AMD64 头部校验，尚未在 Windows x86_64 真机实测运行；@tynel/path 继续保持纯词法 POSIX 语义，@tynel/fs 已按 Win32 errno 映射分类错误。",
	},
}

// SupportedTargets 返回全部已登记目标平台的分级规范副本。
func SupportedTargets() []TargetSpec {
	out := make([]TargetSpec, len(supportedTargets))
	copy(out, supportedTargets)
	return out
}

// SupportedTargetNames 返回按登记顺序排列的目标平台名称切片。
func SupportedTargetNames() []string {
	out := make([]string, len(supportedTargets))
	for i, spec := range supportedTargets {
		out[i] = spec.Name
	}
	return out
}

// LookupTarget 按规范名称查询受支持目标平台描述。
func LookupTarget(name string) (TargetSpec, bool) {
	trimmed := strings.TrimSpace(name)
	for _, spec := range supportedTargets {
		if spec.Name == trimmed {
			return spec, true
		}
	}
	return TargetSpec{}, false
}

// IsSupportedTarget 报告目标平台是否在分级支持清单内。
func IsSupportedTarget(name string) bool {
	_, ok := LookupTarget(name)
	return ok
}
