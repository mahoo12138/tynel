package sema

import (
	"encoding/json"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestTYPE001EmptyStringLiteralDiscriminant(t *testing.T) {
	ev := NewEvaluator(nil)

	emptyLit := frontend.StringLiteral("")
	nonEmptyLit := frontend.StringLiteral("abc")
	plainString := frontend.Type{Kind: frontend.KindString}

	// 1. "" 可赋值给 "" 与普通 string，但普通 string 与 "abc" 不能赋值给 ""
	if !ev.AssignableTo(&emptyLit, &emptyLit) {
		t.Fatal(`"" should be assignable to ""`)
	}
	if !ev.AssignableTo(&emptyLit, &plainString) {
		t.Fatal(`"" should be assignable to string`)
	}
	if ev.AssignableTo(&plainString, &emptyLit) {
		t.Fatal(`plain string must NOT be assignable to "" literal`)
	}
	if ev.AssignableTo(&nonEmptyLit, &emptyLit) {
		t.Fatal(`"abc" must NOT be assignable to "" literal`)
	}

	// 2. JSON 序列化往返必须保留 HasLiteral 标记，不丢失空字符串字面量语义
	raw, err := json.Marshal(emptyLit)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var roundTrip frontend.Type
	if err := json.Unmarshal(raw, &roundTrip); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if !roundTrip.IsLiteral() || roundTrip.Literal != "" {
		t.Fatalf("round-trip lost empty string literal flag: %+v", roundTrip)
	}
	if ev.AssignableTo(&plainString, &roundTrip) {
		t.Fatal("round-trip empty literal should still reject plain string")
	}

	// 3. 联合去重不得将 "" 与普通 string 视为相同类型
	if ev.sameExact(&emptyLit, &plainString) {
		t.Fatal(`"" and plain string must not be sameExact`)
	}

	// 4. keyof / Pick / IndexAccess 涉及空字符串属性名时保持无损
	obj := &frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "", Type: frontend.Type{Kind: frontend.KindNumber}},
			{Name: "a", Type: frontend.Type{Kind: frontend.KindBoolean}},
		},
	}
	keys, err := ev.KeyOf(obj)
	if err != nil {
		t.Fatalf("KeyOf failed: %v", err)
	}
	if keys.Kind != frontend.KindUnion || len(keys.Members) != 2 {
		t.Fatalf("KeyOf = %+v, want union of 2 string literals", keys)
	}
	if !keys.Members[0].IsLiteral() || keys.Members[0].Literal != "" {
		t.Fatalf("first key = %+v, want empty string literal", keys.Members[0])
	}

	idxRes, err := ev.IndexAccess(obj, &emptyLit)
	if err != nil {
		t.Fatalf("IndexAccess(obj, \"\") failed: %v", err)
	}
	if idxRes.Kind != frontend.KindNumber {
		t.Fatalf("obj[\"\"] = %s, want number", idxRes.String())
	}

	// Pick<obj, "">
	pickType := &frontend.Type{
		Kind:     frontend.KindNamed,
		Name:     "Pick",
		TypeArgs: []frontend.Type{*obj, emptyLit},
	}
	picked, err := ev.Evaluate(pickType)
	if err != nil {
		t.Fatalf("Pick<obj, \"\"> failed: %v", err)
	}
	if picked.Kind != frontend.KindObject || len(picked.Properties) != 1 || picked.Properties[0].Name != "" {
		t.Fatalf("Pick<obj, \"\"> = %+v, want single property \"\"", picked)
	}
}

func TestSEMA005LiteralValuesSwitchExhaustivenessAndOptionalChain(t *testing.T) {
	ev := NewEvaluator(nil)

	colorT := frontend.Type{Kind: frontend.KindString, LiteralValues: []string{"red", "green", "blue"}}
	redLit := frontend.StringLiteral("red")
	purpleLit := frontend.StringLiteral("purple")
	plainStr := frontend.Type{Kind: frontend.KindString}

	if !ev.AssignableTo(&redLit, &colorT) {
		t.Fatal(`"red" should be assignable to Color`)
	}
	if ev.AssignableTo(&purpleLit, &colorT) {
		t.Fatal(`"purple" must NOT be assignable to Color`)
	}
	if ev.AssignableTo(&plainStr, &colorT) {
		t.Fatal(`plain string must NOT be assignable to Color`)
	}

	// 可选链访问 Point | null 的合法属性不报错，非法属性仍报 sema.unknown-property
	ptT := frontend.Type{
		Kind: frontend.KindObject,
		Name: "Point",
		Properties: []frontend.Property{
			{Name: "x", Type: frontend.Type{Kind: frontend.KindNumber}},
		},
	}
	maybePt := frontend.Type{Kind: frontend.KindUnion, Members: []frontend.Type{ptT, {Kind: frontend.KindNull}}}
	facts := &frontend.Facts{
		File: "opt_chain.ts",
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclParameter, Name: "p", Type: &maybePt},
		},
		Module: &frontend.Node{
			Kind: "Block",
			Children: []frontend.Node{
				{
					Kind:     "PropertyAccessExpression",
					Op:       "?.",
					Name:     "x",
					Start:    10,
					Children: []frontend.Node{{Kind: "Identifier", Name: "p", Target: 1, Type: &maybePt}},
				},
				{
					Kind:     "PropertyAccessExpression",
					Op:       "?.",
					Name:     "missing",
					Start:    20,
					Children: []frontend.Node{{Kind: "Identifier", Name: "p", Target: 1, Type: &maybePt}},
				},
			},
		},
	}
	findings := Check(nil, facts)
	if len(findings) != 1 || findings[0].Code != "sema.unknown-property" {
		t.Fatalf("expected 1 sema.unknown-property for p?.missing, got: %+v", findings)
	}
}
