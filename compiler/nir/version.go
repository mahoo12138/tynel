package nir

// NIR 的 schemaVersion 是文件格式版本，不是语言版本或编译器版本。格式不兼容
// 时递增，旧文件必须显式迁移或被拒绝，不能靠缺省值猜测。版本规则集中在
// 本文件，解码器和编码器不各自维护一份判断。
//
// 自 Stage 23（ADR 0010）起，NIR 升级至 Schema 7（tynel-nir/7），在保留 Schema 1..6
// 无损读取与迁移兼容的前提下，新增一等类值类型 constructor 及 class/construct/instanceof 原语。

const (
	// ContractVersion 标识当前 NIR 契约版本。
	ContractVersion = "tynel-nir/7"
	// Frozen 表明当前 SchemaVersion 是否处于长期冻结状态（Stage 24 正式冻结 Schema 7）。
	Frozen = true
	// FrozenSchemaVersion 记录当前长期冻结的契约版本号。
	FrozenSchemaVersion = SchemaVersion
	// MinReadableSchemaVersion 是解码器承诺兼容迁移的最低历史版本。
	MinReadableSchemaVersion = 1
)

// CanRead 报告解码器是否能读取某个 schemaVersion。它能读的版本要么就是当前
// 版本，要么有明确的迁移规则。
func CanRead(version int) bool {
	switch version {
	case 1, 2, 3, 4, 5, 6, SchemaVersion:
		return true
	}
	return false
}

// Migrate 把已解码的模块迁移到当前 SchemaVersion。
//
// 它必须在格式检查和语义验证之前调用。版本 1 没有调试段，迁移时清空调试段；
// 版本 2 的字符串类型字段由 legacy.go 在解码时换成类型 ID；版本 3..6 已使用整数
// 类型 ID，这里补齐非 nil 类型表并把版本号升至当前 SchemaVersion。
func Migrate(module *Module) error {
	if module == nil {
		return badf("nir.missing", "模块为空")
	}
	if module.OriginalSchemaVersion == 0 {
		module.OriginalSchemaVersion = module.SchemaVersion
	}
	if !CanRead(module.SchemaVersion) {
		return badf("nir.version", "schemaVersion 为 %d，本版本只接受 1..%d", module.SchemaVersion, SchemaVersion)
	}
	switch module.SchemaVersion {
	case 1:
		module.SchemaVersion = 2
		module.Debug = nil
		fallthrough
	case 2:
		module.SchemaVersion = 3
		if module.Types == nil {
			module.Types = []TypeDef{}
		}
		fallthrough
	case 3:
		module.SchemaVersion = 4
		if module.Types == nil {
			module.Types = []TypeDef{}
		}
		fallthrough
	case 4:
		module.SchemaVersion = 5
		if module.Types == nil {
			module.Types = []TypeDef{}
		}
		fallthrough
	case 5:
		module.SchemaVersion = 6
		if module.Types == nil {
			module.Types = []TypeDef{}
		}
		fallthrough
	case 6:
		module.SchemaVersion = SchemaVersion
		if module.Types == nil {
			module.Types = []TypeDef{}
		}
		return nil
	case SchemaVersion:
		if module.Types == nil {
			module.Types = []TypeDef{}
		}
		return nil
	default:
		return badf("nir.version", "schemaVersion %d 还没有迁移到 %d 的规则", module.SchemaVersion, SchemaVersion)
	}
}
