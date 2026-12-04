package sema

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

const (
	defaultMaxEvalSteps = 10_000
	maxMemoEntries      = 4096
	maxFingerprintDepth = 32
)

// EvalBudgetError 表示类型级求值触及复杂度预算（递归深度、总步数或循环实例化）。
type EvalBudgetError struct {
	Kind   string // "depth" | "steps" | "cycle"
	Limit  int
	Detail string
}

func (e *EvalBudgetError) Error() string {
	if e == nil {
		return ""
	}
	if e.Detail != "" {
		return e.Detail
	}
	switch e.Kind {
	case "depth":
		return fmt.Errorf("类型求值超过最大递归深度 %d", e.Limit).Error()
	case "steps":
		return fmt.Errorf("类型求值超过最大计算步数预算 %d", e.Limit).Error()
	case "cycle":
		return "类型实例化存在无限循环"
	default:
		return "类型求值超过复杂度预算"
	}
}

// IsEvalBudgetError 报告 err 是否属于类型求值复杂度预算错误。
func IsEvalBudgetError(err error) bool {
	var target *EvalBudgetError
	return errors.As(err, &target)
}

// EvalStats 记录类型求值器的缓存命中与计算步数统计，用于测试与性能观测。
type EvalStats struct {
	MemoHits   int
	MemoMisses int
	LastSteps  int
	TotalSteps int
}

type memoEntry struct {
	typ *frontend.Type
	err error
}

// SetMaxEvalSteps 覆盖单次顶层类型求值的最大计算步数预算（主要用于测试与受限环境）。
func (e *Evaluator) SetMaxEvalSteps(limit int) {
	if limit > 0 {
		e.maxSteps = limit
	}
}

// Stats 返回当前求值器的缓存与步数统计快照。
func (e *Evaluator) Stats() EvalStats {
	return EvalStats{
		MemoHits:   e.memoHits,
		MemoMisses: e.memoMisses,
		LastSteps:  e.lastSteps,
		TotalSteps: e.totalSteps,
	}
}

func (e *Evaluator) stepLimit() int {
	if e.maxSteps > 0 {
		return e.maxSteps
	}
	return defaultMaxEvalSteps
}

func (e *Evaluator) countStep() error {
	e.steps++
	e.totalSteps++
	limit := e.stepLimit()
	if e.steps > limit {
		return &EvalBudgetError{
			Kind:   "steps",
			Limit:  limit,
			Detail: fmt.Sprintf("类型级求值超过最大步数预算 %d，可能存在指数级展开或恶意递归类型", limit),
		}
	}
	return nil
}

func (e *Evaluator) memoLookup(key string) (memoEntry, bool) {
	if key == "" || e.memo == nil {
		return memoEntry{}, false
	}
	entry, ok := e.memo[key]
	if ok {
		e.memoHits++
		if entry.typ != nil {
			cp := *entry.typ
			entry.typ = &cp
		}
		return entry, true
	}
	return memoEntry{}, false
}

func (e *Evaluator) memoStore(key string, typ *frontend.Type, err error) {
	if key == "" {
		return
	}
	// 不缓存因步数耗尽导致的瞬时预算失败，避免污染后续独立求值。
	if IsEvalBudgetError(err) {
		var be *EvalBudgetError
		if errors.As(err, &be) && be.Kind == "steps" {
			return
		}
	}
	if e.memo == nil {
		e.memo = make(map[string]memoEntry, 64)
	}
	if len(e.memo) >= maxMemoEntries {
		return
	}
	e.memoMisses++
	var stored *frontend.Type
	if typ != nil {
		cp := *typ
		stored = &cp
	}
	e.memo[key] = memoEntry{typ: stored, err: err}
}

// instantiationMemoKey 为命名类型/工具类型实例化构造确定性缓存键。
func instantiationMemoKey(name string, args []frontend.Type) (string, bool) {
	if name == "" {
		return "", false
	}
	var b strings.Builder
	b.WriteString(name)
	b.WriteByte('<')
	for i := range args {
		if i > 0 {
			b.WriteByte(',')
		}
		if !writeTypeFingerprint(&b, &args[i], 0) {
			return "", false
		}
	}
	b.WriteByte('>')
	return b.String(), true
}

func writeTypeFingerprint(b *strings.Builder, t *frontend.Type, depth int) bool {
	if depth > maxFingerprintDepth {
		return false
	}
	if t == nil {
		b.WriteString("nil")
		return true
	}
	b.WriteString(string(t.Kind))
	if t.Ref > 0 {
		b.WriteByte('#')
		b.WriteString(strconv.Itoa(t.Ref))
		return true
	}
	if t.Name != "" {
		b.WriteByte(':')
		b.WriteString(strconv.Quote(t.Name))
	}
	if t.IsLiteral() {
		b.WriteByte('=')
		b.WriteString(strconv.Quote(t.Literal))
	}
	if len(t.LiteralValues) > 0 {
		b.WriteString("=[")
		for i, v := range t.LiteralValues {
			if i > 0 {
				b.WriteByte('|')
			}
			b.WriteString(strconv.Quote(v))
		}
		b.WriteByte(']')
	}
	if t.TypeParam != "" {
		b.WriteString("?tp=")
		b.WriteString(t.TypeParam)
	}
	if t.ReadonlyMod != "" || t.OptionalMod != "" {
		b.WriteString("?mod=")
		b.WriteString(t.ReadonlyMod)
		b.WriteByte('/')
		b.WriteString(t.OptionalMod)
	}
	if t.Key != nil {
		b.WriteString("?k=")
		if !writeTypeFingerprint(b, t.Key, depth+1) {
			return false
		}
	}
	if t.Element != nil {
		b.WriteString("?e=")
		if !writeTypeFingerprint(b, t.Element, depth+1) {
			return false
		}
	}
	if t.Result != nil {
		b.WriteString("?r=")
		if !writeTypeFingerprint(b, t.Result, depth+1) {
			return false
		}
	}
	if t.Constraint != nil {
		b.WriteString("?c=")
		if !writeTypeFingerprint(b, t.Constraint, depth+1) {
			return false
		}
	}
	if t.CheckType != nil || t.ExtendsType != nil || t.TrueType != nil || t.FalseType != nil {
		b.WriteString("?cond(")
		if !writeTypeFingerprint(b, t.CheckType, depth+1) {
			return false
		}
		b.WriteByte(',')
		if !writeTypeFingerprint(b, t.ExtendsType, depth+1) {
			return false
		}
		b.WriteByte(',')
		if !writeTypeFingerprint(b, t.TrueType, depth+1) {
			return false
		}
		b.WriteByte(',')
		if !writeTypeFingerprint(b, t.FalseType, depth+1) {
			return false
		}
		b.WriteByte(')')
	}
	if t.NameType != nil {
		b.WriteString("?as=")
		if !writeTypeFingerprint(b, t.NameType, depth+1) {
			return false
		}
	}
	if len(t.Elements) > 0 {
		b.WriteString("[")
		for i := range t.Elements {
			if i > 0 {
				b.WriteByte(',')
			}
			if !writeTypeFingerprint(b, &t.Elements[i], depth+1) {
				return false
			}
		}
		b.WriteByte(']')
	}
	if len(t.Members) > 0 {
		b.WriteString("(")
		for i := range t.Members {
			if i > 0 {
				b.WriteByte('|')
			}
			if !writeTypeFingerprint(b, &t.Members[i], depth+1) {
				return false
			}
		}
		b.WriteByte(')')
	}
	if len(t.TypeArgs) > 0 {
		b.WriteByte('<')
		for i := range t.TypeArgs {
			if i > 0 {
				b.WriteByte(',')
			}
			if !writeTypeFingerprint(b, &t.TypeArgs[i], depth+1) {
				return false
			}
		}
		b.WriteByte('>')
	}
	if len(t.Properties) > 0 {
		b.WriteByte('{')
		for i := range t.Properties {
			if i > 0 {
				b.WriteByte(';')
			}
			p := &t.Properties[i]
			if p.Readonly {
				b.WriteString("ro ")
			}
			b.WriteString(p.Name)
			if p.Optional {
				b.WriteByte('?')
			}
			b.WriteByte(':')
			if !writeTypeFingerprint(b, &p.Type, depth+1) {
				return false
			}
		}
		b.WriteByte('}')
	}
	if len(t.Params) > 0 {
		b.WriteString("fn(")
		for i := range t.Params {
			if i > 0 {
				b.WriteByte(',')
			}
			p := &t.Params[i]
			if p.Rest {
				b.WriteString("...")
			}
			if p.Optional {
				b.WriteByte('?')
			}
			if !writeTypeFingerprint(b, &p.Type, depth+1) {
				return false
			}
		}
		b.WriteByte(')')
	}
	if len(t.TemplateTexts) > 0 || len(t.TemplateTypes) > 0 {
		b.WriteString("`")
		for i, txt := range t.TemplateTexts {
			if i > 0 {
				b.WriteString("${")
				if i-1 < len(t.TemplateTypes) {
					if !writeTypeFingerprint(b, &t.TemplateTypes[i-1], depth+1) {
						return false
					}
				}
				b.WriteByte('}')
			}
			b.WriteString(strconv.Quote(txt))
		}
		b.WriteByte('`')
	}
	return true
}
