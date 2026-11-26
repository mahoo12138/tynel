// Package manifest 定义 Tynel 原生项目清单（tynel.json）、锁文件（tynel.lock）、
// 语义化版本约束、归档缓存与包感知模块解析器。
//
// 本包只依赖 compiler/diagnostic、compiler/project 与 compiler/stdlib，不依赖任何
// 前端宿主、NIR 或原生后端实现；它显式拒绝 npm / package.json / node_modules 兼容，
// 以确保包解析和供应链校验完全受控且离线可复现。
package manifest

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
)

// Version 是严格三段语义化版本号（MAJOR.MINOR.PATCH）。
type Version struct {
	Major int
	Minor int
	Patch int
}

// ParseVersion 解析严格三段语义化版本（非负整数、不允许前导零）。
func ParseVersion(raw string) (Version, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s != raw {
		return Version{}, diagnostic.New(diagnostic.Source, "manifest.bad-version", "版本号 %q 不能为空或包含首尾空白", raw)
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Version{}, diagnostic.New(diagnostic.Source, "manifest.bad-version", "版本号 %q 必须为 MAJOR.MINOR.PATCH 形式", raw)
	}
	nums := make([]int, 3)
	for i, p := range parts {
		n, ok := parseNonNegUint(p)
		if !ok {
			return Version{}, diagnostic.New(diagnostic.Source, "manifest.bad-version", "版本号 %q 包含非法段 %q", raw, p)
		}
		nums[i] = n
	}
	return Version{Major: nums[0], Minor: nums[1], Patch: nums[2]}, nil
}

func parseNonNegUint(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

// String 返回规范字符串形式。
func (v Version) String() string {
	return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
}

// Compare 比较两个语义化版本号：小于返回 -1，相等返回 0，大于返回 1。
func (v Version) Compare(other Version) int {
	if v.Major != other.Major {
		if v.Major < other.Major {
			return -1
		}
		return 1
	}
	if v.Minor != other.Minor {
		if v.Minor < other.Minor {
			return -1
		}
		return 1
	}
	if v.Patch != other.Patch {
		if v.Patch < other.Patch {
			return -1
		}
		return 1
	}
	return 0
}

type comparatorOp int

const (
	opAny comparatorOp = iota
	opEQ
	opGT
	opGE
	opLT
	opLE
)

type comparator struct {
	op  comparatorOp
	ver Version
}

func (c comparator) match(v Version) bool {
	cmp := v.Compare(c.ver)
	switch c.op {
	case opAny:
		return true
	case opEQ:
		return cmp == 0
	case opGT:
		return cmp > 0
	case opGE:
		return cmp >= 0
	case opLT:
		return cmp < 0
	case opLE:
		return cmp <= 0
	default:
		return false
	}
}

// Constraint 是空格分隔的与条件版本约束。
type Constraint struct {
	raw   string
	items []comparator
}

// ParseConstraint 解析语义化版本约束：支持 *、1.2.3、=、^、~、>=、>、<=、< 及空格组合。
func ParseConstraint(raw string) (Constraint, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Constraint{}, diagnostic.New(diagnostic.Source, "manifest.bad-constraint", "版本约束不能为空")
	}
	tokens := strings.Fields(trimmed)
	var items []comparator
	for _, tok := range tokens {
		if tok == "*" {
			items = append(items, comparator{op: opAny})
			continue
		}
		switch {
		case strings.HasPrefix(tok, ">="):
			v, err := ParseVersion(strings.TrimPrefix(tok, ">="))
			if err != nil {
				return Constraint{}, diagnostic.New(diagnostic.Source, "manifest.bad-constraint", "版本约束 %q 含有非法比较器 %q", raw, tok)
			}
			items = append(items, comparator{op: opGE, ver: v})
		case strings.HasPrefix(tok, "<="):
			v, err := ParseVersion(strings.TrimPrefix(tok, "<="))
			if err != nil {
				return Constraint{}, diagnostic.New(diagnostic.Source, "manifest.bad-constraint", "版本约束 %q 含有非法比较器 %q", raw, tok)
			}
			items = append(items, comparator{op: opLE, ver: v})
		case strings.HasPrefix(tok, ">"):
			v, err := ParseVersion(strings.TrimPrefix(tok, ">"))
			if err != nil {
				return Constraint{}, diagnostic.New(diagnostic.Source, "manifest.bad-constraint", "版本约束 %q 含有非法比较器 %q", raw, tok)
			}
			items = append(items, comparator{op: opGT, ver: v})
		case strings.HasPrefix(tok, "<"):
			v, err := ParseVersion(strings.TrimPrefix(tok, "<"))
			if err != nil {
				return Constraint{}, diagnostic.New(diagnostic.Source, "manifest.bad-constraint", "版本约束 %q 含有非法比较器 %q", raw, tok)
			}
			items = append(items, comparator{op: opLT, ver: v})
		case strings.HasPrefix(tok, "="):
			v, err := ParseVersion(strings.TrimPrefix(tok, "="))
			if err != nil {
				return Constraint{}, diagnostic.New(diagnostic.Source, "manifest.bad-constraint", "版本约束 %q 含有非法比较器 %q", raw, tok)
			}
			items = append(items, comparator{op: opEQ, ver: v})
		case strings.HasPrefix(tok, "^"):
			v, err := ParseVersion(strings.TrimPrefix(tok, "^"))
			if err != nil {
				return Constraint{}, diagnostic.New(diagnostic.Source, "manifest.bad-constraint", "版本约束 %q 含有非法比较器 %q", raw, tok)
			}
			items = append(items, comparator{op: opGE, ver: v})
			var upper Version
			switch {
			case v.Major > 0:
				upper = Version{Major: v.Major + 1}
			case v.Minor > 0:
				upper = Version{Minor: v.Minor + 1}
			default:
				upper = Version{Patch: v.Patch + 1}
			}
			items = append(items, comparator{op: opLT, ver: upper})
		case strings.HasPrefix(tok, "~"):
			v, err := ParseVersion(strings.TrimPrefix(tok, "~"))
			if err != nil {
				return Constraint{}, diagnostic.New(diagnostic.Source, "manifest.bad-constraint", "版本约束 %q 含有非法比较器 %q", raw, tok)
			}
			items = append(items,
				comparator{op: opGE, ver: v},
				comparator{op: opLT, ver: Version{Major: v.Major, Minor: v.Minor + 1}},
			)
		default:
			v, err := ParseVersion(tok)
			if err != nil {
				return Constraint{}, diagnostic.New(diagnostic.Source, "manifest.bad-constraint", "版本约束 %q 含有非法比较器 %q", raw, tok)
			}
			items = append(items, comparator{op: opEQ, ver: v})
		}
	}
	return Constraint{raw: trimmed, items: items}, nil
}

// Match 判断指定版本是否满足全部比较器。
func (c Constraint) Match(v Version) bool {
	if len(c.items) == 0 {
		return false
	}
	for _, item := range c.items {
		if !item.match(v) {
			return false
		}
	}
	return true
}

// String 返回原始规范化约束文本。
func (c Constraint) String() string { return c.raw }
