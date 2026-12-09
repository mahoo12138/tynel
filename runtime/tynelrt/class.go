package tynelrt

import "sync/atomic"

const (
	// ClassFlagAbstract 标记抽象类描述符（不可直接通过 new 实例化）。
	ClassFlagAbstract uint32 = 1
	// ClassFlagDynamic 标记运行期动态求值的 ClassExpression 类描述符（class_id >= 2^32）。
	ClassFlagDynamic uint32 = 2
	// ClassFlagErrorSubclass 标记继承自内置 Error 的类描述符。
	ClassFlagErrorSubclass uint32 = 4

	// dynamicClassIDBase 为动态类 ID 段的起始偏移（2^32），与内置 Error（0..4）
	// 及编译期静态类 ID（100..2^32-1）严格不相交。
	dynamicClassIDBase uint64 = 1 << 32
)

var dynamicClassIDCounter atomic.Uint64

func init() {
	dynamicClassIDCounter.Store(dynamicClassIDBase - 1)
}

// ClassMeta 是与 Runtime ABI v3（tynel-runtime-abi/3）一致的不可变类身份描述符。
// 运行时类身份与 instanceof 严格以 *ClassMeta 指针相等与 Parent 单继承链遍历为准。
type ClassMeta struct {
	ClassID uint64
	Parent  *ClassMeta
	Flags   uint32
}

// NextClassID 为运行期求值的 ClassExpression 原子分配全局唯一动态类 ID（>= 2^32）。
func NextClassID() uint64 {
	return dynamicClassIDCounter.Add(1)
}

// ClassNewMeta 创建不可变类身份描述符；当 staticID == 0 时自动分配动态类 ID 并设置 ClassFlagDynamic。
func ClassNewMeta(staticID uint64, parent *ClassMeta, flags uint32) *ClassMeta {
	id := staticID
	if id == 0 {
		id = NextClassID()
		flags |= ClassFlagDynamic
	}
	return &ClassMeta{
		ClassID: id,
		Parent:  parent,
		Flags:   flags,
	}
}

// ClassInstanceOf 沿只读 Parent 链判断实例所属类 inst 是否为 target 或其派生类。
// 零反射、零 unsafe、零动态原型链篡改。
func ClassInstanceOf(inst, target *ClassMeta) bool {
	if inst == nil || target == nil {
		return false
	}
	for cur := inst; cur != nil; cur = cur.Parent {
		if cur == target {
			return true
		}
	}
	return false
}

// ClassAbstractError 在运行期尝试实例化抽象构造器时触发受控数据错误（退出码 6）。
func ClassAbstractError() {
	DataError("不能实例化抽象类构造器")
}
