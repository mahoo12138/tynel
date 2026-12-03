package sema

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

type typeGen struct {
	rng *rand.Rand
}

func (g *typeGen) randType(depth int) frontend.Type {
	if depth <= 0 {
		return g.randLeaf()
	}
	switch g.rng.Intn(10) {
	case 0, 1, 2:
		return g.randLeaf()
	case 3, 4:
		// 对象类型（固定有限属性名集合以提高子类型命中率）
		allNames := []string{"x", "y", "z", "kind"}
		n := 1 + g.rng.Intn(len(allNames))
		perm := g.rng.Perm(len(allNames))[:n]
		props := make([]frontend.Property, 0, n)
		for _, idx := range perm {
			props = append(props, frontend.Property{
				Name:     allNames[idx],
				Optional: g.rng.Intn(4) == 0,
				Readonly: g.rng.Intn(4) == 0,
				Type:     g.randType(depth - 1),
			})
		}
		return frontend.Type{Kind: frontend.KindObject, Properties: props}
	case 5, 6:
		// 联合类型
		n := 2 + g.rng.Intn(2)
		members := make([]frontend.Type, n)
		for i := range members {
			members[i] = g.randType(depth - 1)
		}
		return frontend.Type{Kind: frontend.KindUnion, Members: members}
	case 7:
		// 数组类型
		elem := g.randType(depth - 1)
		return frontend.Type{Kind: frontend.KindArray, Element: &elem}
	case 8:
		// 元组类型
		n := 1 + g.rng.Intn(2)
		elems := make([]frontend.Type, n)
		for i := range elems {
			elems[i] = g.randType(depth - 1)
		}
		return frontend.Type{Kind: frontend.KindTuple, Elements: elems}
	default:
		// 函数类型（单参数以便清晰检验逆变）
		p := g.randType(depth - 1)
		r := g.randType(depth - 1)
		return frontend.Type{
			Kind:   frontend.KindFunction,
			Params: []frontend.Field{{Name: "a", Type: p}},
			Result: &r,
		}
	}
}

func (g *typeGen) randLeaf() frontend.Type {
	switch g.rng.Intn(12) {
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
		return frontend.Type{Kind: frontend.KindNever}
	case 6:
		return frontend.StringLiteral("")
	case 7:
		return frontend.StringLiteral("a")
	case 8:
		return frontend.StringLiteral("b")
	case 9:
		return frontend.NumberLiteral("0")
	case 10:
		return frontend.NumberLiteral("1")
	default:
		return frontend.BooleanLiteral(true)
	}
}

func TestS113PropertyTypeSystemSoundness(t *testing.T) {
	ev := NewEvaluator(nil)
	g := &typeGen{rng: rand.New(rand.NewSource(20261203))}

	pool := make([]frontend.Type, 180)
	for i := range pool {
		pool[i] = g.randType(2)
	}

	// 1. 自反性（Reflexivity）：任意合法类型必须满足 T <: T
	t.Run("reflexivity", func(t *testing.T) {
		for i := range pool {
			tp := &pool[i]
			if !ev.AssignableTo(tp, tp) {
				t.Fatalf("reflexivity violated for %s", tp.String())
			}
			if norm, err := ev.Evaluate(tp); err == nil && norm != nil {
				if !ev.AssignableTo(norm, tp) || !ev.AssignableTo(tp, norm) {
					t.Fatalf("Evaluate(%s) = %s is not mutually assignable with original", tp.String(), norm.String())
				}
			}
		}
	})

	// 2. 结构子类型传递性（Transitivity，规则感知）：在不含 any 的规范类型池中 A <: B && B <: C => A <: C
	t.Run("transitivity", func(t *testing.T) {
		checked := 0
		for i := 0; i < 60; i++ {
			a := &pool[i]
			for j := 0; j < 60; j++ {
				b := &pool[j]
				if !ev.AssignableTo(a, b) {
					continue
				}
				for k := 0; k < 60; k++ {
					c := &pool[k]
					if !ev.AssignableTo(b, c) {
						continue
					}
					checked++
					if !ev.AssignableTo(a, c) {
						t.Fatalf("transitivity violated: A=%s <: B=%s <: C=%s, but !(A <: C)",
							a.String(), b.String(), c.String())
					}
				}
			}
		}
		if checked == 0 {
			t.Fatal("expected non-zero transitivity triples checked")
		}
	})

	// 3. never 吸收律与底类型性质
	t.Run("never_absorption_and_bottom", func(t *testing.T) {
		neverT := frontend.Type{Kind: frontend.KindNever}
		for i := range pool {
			tp := &pool[i]
			if !ev.AssignableTo(&neverT, tp) {
				t.Fatalf("never must be assignable to %s", tp.String())
			}
			unionWithNever := &frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{*tp, neverT}}
			norm, err := ev.Evaluate(unionWithNever)
			if err != nil {
				t.Fatalf("Evaluate(%s | never) failed: %v", tp.String(), err)
			}
			if !ev.AssignableTo(norm, tp) || !ev.AssignableTo(tp, norm) {
				t.Fatalf("never absorption violated: Evaluate(%s | never) = %s", tp.String(), norm.String())
			}
			if normOrig, err := ev.Evaluate(tp); err == nil && normOrig != nil && normOrig.Kind != frontend.KindNever {
				if ev.AssignableTo(normOrig, &neverT) {
					t.Fatalf("non-never type %s must not be assignable to never", normOrig.String())
				}
			}
		}
	})

	// 4. 函数类型参数逆变 + 返回值协变
	t.Run("function_contravariant_params_covariant_return", func(t *testing.T) {
		voidT := frontend.Type{Kind: frontend.KindVoid}
		checkedPairs := 0
		checkedStrictContra := 0
		for i := 0; i < 40; i++ {
			for j := 0; j < 40; j++ {
				pSub := pool[i]
				pSup := pool[j]
				if !ev.AssignableTo(&pSub, &pSup) {
					continue
				}
				rSub := pool[(i+7)%len(pool)]
				rSup := rSub
				fSupParam := frontend.Type{Kind: frontend.KindFunction, Params: []frontend.Field{{Name: "a", Type: pSup}}, Result: &rSub}
				fSubParam := frontend.Type{Kind: frontend.KindFunction, Params: []frontend.Field{{Name: "a", Type: pSub}}, Result: &rSup}
				checkedPairs++
				if !ev.AssignableTo(&fSupParam, &fSubParam) {
					t.Fatalf("contravariant function assignability failed: (%s)=>%s <: (%s)=>%s",
						pSup.String(), rSub.String(), pSub.String(), rSup.String())
				}
				if !ev.AssignableTo(&pSup, &pSub) {
					checkedStrictContra++
					fStrictSub := frontend.Type{Kind: frontend.KindFunction, Params: []frontend.Field{{Name: "a", Type: pSub}}, Result: &voidT}
					fStrictSup := frontend.Type{Kind: frontend.KindFunction, Params: []frontend.Field{{Name: "a", Type: pSup}}, Result: &voidT}
					if ev.AssignableTo(&fStrictSub, &fStrictSup) {
						t.Fatalf("function parameter must be contravariant, not covariant: (%s)=>void was accepted as (%s)=>void",
							pSub.String(), pSup.String())
					}
				}
			}
		}
		if checkedPairs == 0 || checkedStrictContra == 0 {
			t.Fatalf("insufficient function variance coverage: pairs=%d strict=%d", checkedPairs, checkedStrictContra)
		}
	})

	// 5. 递归与互递归类型终止性
	t.Run("recursive_types_terminate", func(t *testing.T) {
		facts := &frontend.Facts{
			TypeTable: []frontend.TypeEntry{
				{
					ID: 1,
					Type: frontend.Type{
						Kind: frontend.KindObject,
						Name: "NodeA",
						Properties: []frontend.Property{
							{Name: "v", Type: frontend.Type{Kind: frontend.KindNumber}},
							{Name: "b", Optional: true, Type: frontend.Type{Kind: frontend.KindRef, Ref: 2}},
						},
					},
				},
				{
					ID: 2,
					Type: frontend.Type{
						Kind: frontend.KindObject,
						Name: "NodeB",
						Properties: []frontend.Property{
							{Name: "s", Type: frontend.Type{Kind: frontend.KindString}},
							{Name: "a", Optional: true, Type: frontend.Type{Kind: frontend.KindRef, Ref: 1}},
						},
					},
				},
				{
					ID: 3,
					Type: frontend.Type{
						Kind: frontend.KindObject,
						Name: "NodeAExtended",
						Properties: []frontend.Property{
							{Name: "v", Type: frontend.Type{Kind: frontend.KindNumber}},
							{Name: "b", Optional: true, Type: frontend.Type{Kind: frontend.KindRef, Ref: 2}},
							{Name: "extra", Type: frontend.Type{Kind: frontend.KindBoolean}},
						},
					},
				},
			},
		}
		recEv := NewEvaluator(facts)
		ref1 := &frontend.Type{Kind: frontend.KindRef, Ref: 1}
		ref2 := &frontend.Type{Kind: frontend.KindRef, Ref: 2}
		ref3 := &frontend.Type{Kind: frontend.KindRef, Ref: 3}
		if !recEv.AssignableTo(ref1, ref1) || !recEv.AssignableTo(ref2, ref2) {
			t.Fatal("mutually recursive types must be reflexive")
		}
		if !recEv.AssignableTo(ref3, ref1) {
			t.Fatal("extended recursive subtype must be assignable to base recursive type")
		}
		if recEv.AssignableTo(ref1, ref3) {
			t.Fatal("base recursive type must not be assignable to extended subtype")
		}
		if recEv.AssignableTo(ref1, ref2) {
			t.Fatal("incompatible mutually recursive types must not be assignable")
		}
	})

	// 6. 类型替换保义（含 Readonly 与空字符串字面量无损）
	t.Run("substitution_preserves_semantics", func(t *testing.T) {
		tpT := frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"}
		boxT := frontend.Type{
			Kind: frontend.KindObject,
			Properties: []frontend.Property{
				{Name: "value", Readonly: true, Type: tpT},
			},
		}
		for i := 0; i < 40; i++ {
			a := pool[i]
			for j := 0; j < 40; j++ {
				b := pool[j]
				if !ev.AssignableTo(&a, &b) {
					continue
				}
				boxA, errA := frontend.SubstituteType(&boxT, map[string]frontend.Type{"T": a})
				boxB, errB := frontend.SubstituteType(&boxT, map[string]frontend.Type{"T": b})
				if errA != nil || errB != nil {
					t.Fatalf("SubstituteType failed: errA=%v errB=%v", errA, errB)
				}
				if !boxA.Properties[0].Readonly || !boxB.Properties[0].Readonly {
					t.Fatal("SubstituteType dropped Readonly modifier")
				}
				if !ev.AssignableTo(boxA, boxB) {
					t.Fatalf("covariant substitution failed: Box<%s> should be assignable to Box<%s>", a.String(), b.String())
				}
			}
		}
		emptyLit := frontend.StringLiteral("")
		inst, err := frontend.SubstituteType(&boxT, map[string]frontend.Type{"T": emptyLit})
		if err != nil {
			t.Fatalf("SubstituteType empty literal failed: %v", err)
		}
		if !inst.Properties[0].Type.IsLiteral() || inst.Properties[0].Type.Literal != "" {
			t.Fatalf("empty string literal lost during substitution: %+v", inst.Properties[0].Type)
		}
	})

	// 7. 缩窄单调性：Narrow(Base, Target) 必须是 Base 的子类型且是 Target 的子类型（绝不扩大不可能值域）
	t.Run("narrowing_monotonicity_and_exclude_soundness", func(t *testing.T) {
		for i := 0; i < 60; i++ {
			base := &pool[i]
			for j := 0; j < 60; j++ {
				target := &pool[j]
				narrowed := ev.Narrow(base, target)
				if !ev.AssignableTo(narrowed, base) {
					t.Fatalf("Narrow(%s, %s) = %s expanded outside base type",
						base.String(), target.String(), narrowed.String())
				}
				if !ev.AssignableTo(narrowed, target) {
					t.Fatalf("Narrow(%s, %s) = %s is not assignable to target type",
						base.String(), target.String(), narrowed.String())
				}
				excluded := ev.Exclude(base, target)
				if !ev.AssignableTo(excluded, base) {
					t.Fatalf("Exclude(%s, %s) = %s expanded outside base type",
						base.String(), target.String(), excluded.String())
				}
			}
		}
	})

	// 8. 典型结构联合样例（{x:number} | {x:number; y:string}）
	t.Run("canonical_structural_union_example", func(t *testing.T) {
		a := frontend.Type{Kind: frontend.KindObject, Properties: []frontend.Property{{Name: "x", Type: frontend.Type{Kind: frontend.KindNumber}}}}
		b := frontend.Type{Kind: frontend.KindObject, Properties: []frontend.Property{
			{Name: "x", Type: frontend.Type{Kind: frontend.KindNumber}},
			{Name: "y", Type: frontend.Type{Kind: frontend.KindString}},
		}}
		c := frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{a, b}}
		if !ev.AssignableTo(&b, &a) {
			t.Fatal("B must be assignable to A")
		}
		if ev.AssignableTo(&a, &b) {
			t.Fatal("A must not be assignable to B")
		}
		if !ev.AssignableTo(&c, &a) || !ev.AssignableTo(&a, &c) {
			t.Fatalf("C = A | B should be mutually assignable with A: %s", fmt.Sprint(c.String()))
		}
	})
}
