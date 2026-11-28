package build

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/graph"
)

// IdentitySchemaVersion 是构建身份结构的版本。字段含义变化时递增，不把新旧
// 记录当成同一种输入。v4 纳入可选的依赖锁文件摘要 lockSha256 与跨包逻辑路径。
const IdentitySchemaVersion = 4

// File 是一份参与构建的源码或依赖。Path 是项目内规范相对路径（外部包为
// pkg/<name>@<version>/<rel>.ts），SHA256 是建立依赖图时固定下来的内容哈希。
// DiskPath 仅用于构建启动前复核磁盘文件，不进入 JSON 或身份哈希。
type File struct {
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	DiskPath string `json:"-"`
}

// Config 是不由源码内容表达、但会影响产物的构建配置。
type Config struct {
	Target     string `json:"target"`
	SupportDir string `json:"supportDir"`
	// CGOEnabled 是构建时强制使用的 CGO_ENABLED 值。它影响运行时与标准库
	// 的编译结果，必须进入身份，不能让宿主环境悄悄改变它。
	CGOEnabled string `json:"cgoEnabled"`
	Debug      bool   `json:"debug,omitempty"`
	Profile    string `json:"profile,omitempty"`
}

// Toolchain 是这次真正执行构建的工具身份。路径不进入哈希，内容与版本会。
type Toolchain struct {
	ToolchainVersion string `json:"toolchainVersion"`
	BuildMode        string `json:"buildMode"`
	GoVersion        string `json:"goVersion"`
	PatchSetSHA256   string `json:"patchSetSha256"`
	RuntimeSHA256    string `json:"runtimeSha256"`
	GoSHA256         string `json:"goSha256"`
	CompilerSHA256   string `json:"compilerSha256"`
	ToolexecSHA256   string `json:"toolexecSha256"`
	SupportSHA256    string `json:"supportSha256"`
	StdlibSHA256     string `json:"stdlibSha256,omitempty"`
}

// Identity 是一次构建全部输入的内容身份。
//
// Hash 覆盖入口与全部依赖路径和内容、NIR 字节、构建配置、工具链内容。它不
// 包含输出路径、开始时间或耗时：同样的输入换个输出位置仍应得到同一个身份。
//
// ArtifactSHA256 只覆盖会改变生成代码的输入：NIR、配置与工具链。它用作后端
// 缓存键标签，让底层缓存按完整内容而不是短前缀或时间区分。它刻意不含源码文件
// 列表：类型依赖变化需要重新检查并写进完整身份，但生成的 NIR 不变时，同一份
// NIR 回放应得到逐字节相同的产物。
type Identity struct {
	SchemaVersion  int       `json:"schemaVersion"`
	Hash           string    `json:"hash"`
	ArtifactSHA256 string    `json:"artifactSha256"`
	Entry          string    `json:"entry,omitempty"`
	LockSHA256     string    `json:"lockSha256,omitempty"`
	Files          []File    `json:"files"`
	InputSHA256    string    `json:"inputSha256"`
	Config         Config    `json:"config"`
	Toolchain      Toolchain `json:"toolchain"`
}

// normalizeFiles 复制并排序文件身份，同时拒绝不能参与稳定哈希的路径。
// 构建只接受项目内相对、已规范化的斜杠路径；绝对路径、空路径和含 .. 的路径
// 说明调用方给出了错误身份，不能带着它继续。
func normalizeFiles(files []File) ([]File, error) {
	out := make([]File, 0, len(files))
	seen := make(map[string]bool, len(files))
	for _, file := range files {
		if file.Path == "" || path.IsAbs(file.Path) || path.Clean(file.Path) != file.Path ||
			file.Path == "." || file.Path == ".." || strings.HasPrefix(file.Path, "../") {
			return nil, diagnostic.New(diagnostic.Internal, "build.bad-file-identity",
				"构建身份里的文件路径 %q 不是规范的项目内相对路径", file.Path)
		}
		if seen[file.Path] {
			return nil, diagnostic.New(diagnostic.Internal, "build.bad-file-identity",
				"构建身份里的文件路径 %q 重复", file.Path)
		}
		if len(file.SHA256) != 64 {
			return nil, diagnostic.New(diagnostic.Internal, "build.bad-file-identity",
				"构建身份里的文件 %s 缺少完整的内容哈希", file.Path)
		}
		seen[file.Path] = true
		out = append(out, file)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// verifyFiles 在启动后端之前重新读取每个文件，确认它仍是依赖图固定下来的
// 那一版。图建立后、构建开始前换掉文件，会让「记录里写的输入」和「实际被
// 检查的内容」不一致；这时直接失败，不生成一个看似成功的新产物。
func verifyFiles(root string, files []File) error {
	for _, file := range files {
		diskPath := file.DiskPath
		if diskPath == "" {
			diskPath = filepath.Join(root, filepath.FromSlash(file.Path))
		}
		got, err := hashFile(diskPath)
		if err != nil {
			return diagnostic.New(diagnostic.Environment, "build.file-changed",
				"构建开始前无法读取依赖 %s", file.Path).WithDetail(err.Error())
		}
		if got != file.SHA256 {
			return diagnostic.New(diagnostic.Environment, "build.file-changed",
				"构建开始前依赖 %s 已变化（%s，构建身份记录的是 %s）", file.Path, short(got), short(file.SHA256))
		}
	}
	return nil
}

// checkGraphIdentity 确认逐文件身份与调用方给出的图哈希一致。两个值由同一个
// 依赖图产生时必然相同；不同则说明文件名、内容或图哈希在传递中被替换，
// 不能用一个错误的聚合身份写进构建记录。
func checkGraphIdentity(files []File, graphHash string) error {
	if graphHash == "" {
		return nil
	}
	infos := make([]graph.FileInfo, 0, len(files))
	for _, file := range files {
		infos = append(infos, graph.FileInfo{Path: file.Path, SHA256: file.SHA256})
	}
	if got := graph.HashFiles(infos); got != graphHash {
		return diagnostic.New(diagnostic.Internal, "build.identity-mismatch",
			"依赖图身份与逐文件身份不一致：图记录 %s，文件列表得到 %s", short(graphHash), short(got))
	}
	return nil
}

// newIdentity 计算完整身份。files 必须已经规范化；这里不再读磁盘，哈希只由
// 调用方固定的数据决定。
func newIdentity(entry, lockSHA string, files []File, inputSHA string, config Config, toolchain Toolchain) (Identity, error) {
	normalized, err := normalizeFiles(files)
	if err != nil {
		return Identity{}, err
	}
	identity := Identity{
		SchemaVersion: IdentitySchemaVersion,
		Entry:         entry,
		LockSHA256:    lockSHA,
		Files:         normalized,
		InputSHA256:   inputSHA,
		Config:        config,
		Toolchain:     toolchain,
	}
	document := struct {
		SchemaVersion int       `json:"schemaVersion"`
		Entry         string    `json:"entry,omitempty"`
		LockSHA256    string    `json:"lockSha256,omitempty"`
		Files         []File    `json:"files"`
		InputSHA256   string    `json:"inputSha256"`
		Config        Config    `json:"config"`
		Toolchain     Toolchain `json:"toolchain"`
	}{
		SchemaVersion: identity.SchemaVersion,
		Entry:         identity.Entry,
		LockSHA256:    identity.LockSHA256,
		Files:         identity.Files,
		InputSHA256:   identity.InputSHA256,
		Config:        identity.Config,
		Toolchain:     identity.Toolchain,
	}
	data, err := json.Marshal(document)
	if err != nil {
		return Identity{}, diagnostic.New(diagnostic.Internal, "build.identity-failed",
			"无法序列化构建身份").WithDetail(err.Error())
	}
	sum := sha256.Sum256(data)
	identity.Hash = hex.EncodeToString(sum[:])

	artifactDocument := struct {
		SchemaVersion int       `json:"schemaVersion"`
		InputSHA256   string    `json:"inputSha256"`
		Config        Config    `json:"config"`
		Toolchain     Toolchain `json:"toolchain"`
	}{
		SchemaVersion: identity.SchemaVersion,
		InputSHA256:   identity.InputSHA256,
		Config:        identity.Config,
		Toolchain:     identity.Toolchain,
	}
	artifactData, err := json.Marshal(artifactDocument)
	if err != nil {
		return Identity{}, diagnostic.New(diagnostic.Internal, "build.identity-failed",
			"无法序列化产物输入身份").WithDetail(err.Error())
	}
	artifactSum := sha256.Sum256(artifactData)
	identity.ArtifactSHA256 = hex.EncodeToString(artifactSum[:])
	return identity, nil
}

// verifyPostBuildSnapshot 在产物发布前复核 NIR 快照未被替换。
func verifyPostBuildSnapshot(snapshot, inputSHA string) error {
	got, err := hashFile(snapshot)
	if err != nil || got != inputSHA {
		return diagnostic.New(diagnostic.Environment, "build.input-changed",
			"构建期间NIR 快照被替换，产物不发布")
	}
	return nil
}

func short(hash string) string {
	if len(hash) <= 12 {
		return hash
	}
	return hash[:12]
}
