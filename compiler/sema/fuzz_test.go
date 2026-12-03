package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func decodeFuzzType(data []byte, pos *int, depth int) frontend.Type {
	if *pos >= len(data) || depth <= 0 {
		return frontend.Type{Kind: frontend.KindNumber}
	}
	b := data[*pos]
	*pos++
	switch b % 14 {
	case 0:
		return frontend.Type{Kind: frontend.KindNumber}
	case 1:
		return frontend.Type{Kind: frontend.KindString}
	case 2:
		return frontend.Type{Kind: frontend.KindBoolean}
	case 3:
		return frontend.Type{Kind: frontend.KindNull}
	case 4:
		return frontend.Type{Kind: frontend.KindUndefined}
	case 5:
		return frontend.Type{Kind: frontend.KindVoid}
	case 6:
		return frontend.Type{Kind: frontend.KindNever}
	case 7:
		return frontend.StringLiteral("")
	case 8:
		return frontend.StringLiteral("k")
	case 9:
		n := 1 + int(b%3)
		props := make([]frontend.Property, n)
		names := []string{"a", "b", "c"}
		for i := 0; i < n; i++ {
			props[i] = frontend.Property{
				Name:     names[i],
				Optional: (b>>uint(i))&1 == 1,
				Readonly: (b>>uint(i+3))&1 == 1,
				Type:     decodeFuzzType(data, pos, depth-1),
			}
		}
		return frontend.Type{Kind: frontend.KindObject, Properties: props}
	case 10:
		m1 := decodeFuzzType(data, pos, depth-1)
		m2 := decodeFuzzType(data, pos, depth-1)
		return frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{m1, m2}}
	case 11:
		m1 := decodeFuzzType(data, pos, depth-1)
		m2 := decodeFuzzType(data, pos, depth-1)
		return frontend.Type{Kind: frontend.KindIntersection, Members: []frontend.Type{m1, m2}}
	case 12:
		elem := decodeFuzzType(data, pos, depth-1)
		return frontend.Type{Kind: frontend.KindArray, Element: &elem}
	default:
		p := decodeFuzzType(data, pos, depth-1)
		r := decodeFuzzType(data, pos, depth-1)
		return frontend.Type{
			Kind:   frontend.KindFunction,
			Params: []frontend.Field{{Name: "x", Type: p}},
			Result: &r,
		}
	}
}

// FuzzSemaTypeOperations 对类型求值、子类型判定、缩窄、差集与索引访问进行模糊测试，
// 验证零 panic、零死循环及 Narrow 单调性。
func FuzzSemaTypeOperations(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3, 9, 10, 11, 12, 13})
	f.Add([]byte{10, 6, 7, 8, 9, 13, 0, 1})
	f.Add([]byte{11, 9, 0, 9, 1, 10, 3, 4})

	ev := NewEvaluator(nil)
	f.Fuzz(func(t *testing.T, data []byte) {
		pos := 0
		a := decodeFuzzType(data, &pos, 3)
		b := decodeFuzzType(data, &pos, 3)

		_, _ = ev.Evaluate(&a)
		_, _ = ev.Evaluate(&b)
		_, _ = ev.KeyOf(&a)
		_, _ = ev.IndexAccess(&a, &b)
		_ = ev.AssignableTo(&a, &b)
		_ = ev.AssignableTo(&b, &a)

		if !ev.AssignableTo(&a, &a) {
			t.Fatalf("reflexivity failed on %s", a.String())
		}
		narrowed := ev.Narrow(&a, &b)
		if !ev.AssignableTo(narrowed, &a) {
			t.Fatalf("Narrow(%s, %s) = %s violated base monotonicity", a.String(), b.String(), narrowed.String())
		}
		excluded := ev.Exclude(&a, &b)
		if !ev.AssignableTo(excluded, &a) {
			t.Fatalf("Exclude(%s, %s) = %s violated base monotonicity", a.String(), b.String(), excluded.String())
		}
	})
}

// FuzzSemaCheckFacts 对任意 JSON 格式的 frontend.Facts 载荷执行解码与独立语义检查，验证零 panic。
func FuzzSemaCheckFacts(f *testing.F) {
	f.Add([]byte(`{"schema":2,"file":"a.ts","declarations":[],"calls":[],"references":[]}`))
	f.Add([]byte(`{"schema":2,"file":"b.ts","declarations":[{"id":1,"kind":"function","name":"f","body":{"kind":"Block","children":[{"kind":"ReturnStatement"}]}}]}`))
	f.Add([]byte(`{}`))

	f.Fuzz(func(t *testing.T, raw []byte) {
		facts, err := frontend.DecodeUnvalidated(raw)
		if err != nil || facts == nil {
			return
		}
		_ = AnalyzeEffects(facts)
		_ = Check(nil, facts)
	})
}
