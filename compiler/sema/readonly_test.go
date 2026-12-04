package sema

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestSEMA002ReadonlyUtilityAndWriteChecks(t *testing.T) {
	baseObj := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "host", Type: frontend.Type{Kind: frontend.KindString}},
			{Name: "port", Type: frontend.Type{Kind: frontend.KindNumber}, Optional: true},
		},
	}
	readonlyConfig := frontend.Type{
		Kind:     frontend.KindNamed,
		Name:     "Readonly",
		TypeArgs: []frontend.Type{baseObj},
	}

	ev := NewEvaluator(nil)

	// 1. Readonly<T> 必须产出只读属性视图且保留原有 Optional 修饰符
	evaluated, err := ev.Evaluate(&readonlyConfig)
	if err != nil {
		t.Fatalf("Evaluate(Readonly<T>) failed: %v", err)
	}
	if evaluated.Kind != frontend.KindObject || len(evaluated.Properties) != 2 {
		t.Fatalf("unexpected Readonly<T>: %+v", evaluated)
	}
	if !evaluated.Properties[0].Readonly || evaluated.Properties[0].Optional {
		t.Fatalf("host prop = %+v, want Readonly=true Optional=false", evaluated.Properties[0])
	}
	if !evaluated.Properties[1].Readonly || !evaluated.Properties[1].Optional {
		t.Fatalf("port prop = %+v, want Readonly=true Optional=true", evaluated.Properties[1])
	}

	// 2. Utility 类型组合（Partial / Required / Pick / Omit）必须保留已有 Readonly 修饰符
	t.Run("utility_modifier_preservation", func(t *testing.T) {
		partialRO, err := ev.Evaluate(&frontend.Type{Kind: frontend.KindNamed, Name: "Partial", TypeArgs: []frontend.Type{readonlyConfig}})
		if err != nil || !partialRO.Properties[0].Readonly || !partialRO.Properties[0].Optional {
			t.Fatalf("Partial<Readonly<T>> = %+v (err=%v), want Readonly=true Optional=true", partialRO, err)
		}
		requiredRO, err := ev.Evaluate(&frontend.Type{Kind: frontend.KindNamed, Name: "Required", TypeArgs: []frontend.Type{readonlyConfig}})
		if err != nil || !requiredRO.Properties[1].Readonly || requiredRO.Properties[1].Optional {
			t.Fatalf("Required<Readonly<T>> = %+v (err=%v), want Readonly=true Optional=false", requiredRO, err)
		}
		pickRO, err := ev.Evaluate(&frontend.Type{Kind: frontend.KindNamed, Name: "Pick", TypeArgs: []frontend.Type{readonlyConfig, frontend.StringLiteral("host")}})
		if err != nil || len(pickRO.Properties) != 1 || !pickRO.Properties[0].Readonly {
			t.Fatalf("Pick<Readonly<T>, \"host\"> = %+v (err=%v), want Readonly=true", pickRO, err)
		}
		omitRO, err := ev.Evaluate(&frontend.Type{Kind: frontend.KindNamed, Name: "Omit", TypeArgs: []frontend.Type{readonlyConfig, frontend.StringLiteral("host")}})
		if err != nil || len(omitRO.Properties) != 1 || !omitRO.Properties[0].Readonly {
			t.Fatalf("Omit<Readonly<T>, \"host\"> = %+v (err=%v), want Readonly=true", omitRO, err)
		}
	})

	// 3. sema 独立拒绝 Readonly<T> 上的直接赋值、复合赋值和自增自减
	t.Run("reject_readonly_property_writes", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "readonly_write.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclConst, Name: "config", Type: &readonlyConfig},
			},
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{
					{
						Kind: "BinaryExpression",
						Op:   "=",
						Children: []frontend.Node{
							{Kind: "PropertyAccessExpression", Name: "host", Children: []frontend.Node{{Kind: "Identifier", Name: "config", Target: 1, Type: &readonlyConfig}}},
							{Kind: "StringLiteral", Name: "localhost"},
						},
					},
					{
						Kind: "BinaryExpression",
						Op:   "+=",
						Children: []frontend.Node{
							{Kind: "PropertyAccessExpression", Name: "port", Children: []frontend.Node{{Kind: "Identifier", Name: "config", Target: 1, Type: &readonlyConfig}}},
							{Kind: "NumericLiteral", Name: "1"},
						},
					},
					{
						Kind: "PostfixUnaryExpression",
						Op:   "++",
						Children: []frontend.Node{
							{Kind: "PropertyAccessExpression", Name: "port", Children: []frontend.Node{{Kind: "Identifier", Name: "config", Target: 1, Type: &readonlyConfig}}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		count := 0
		for _, f := range findings {
			if f.Code == "sema.readonly-assign" {
				count++
			}
		}
		if count != 3 {
			t.Fatalf("expected 3 sema.readonly-assign diagnostics (=, +=, ++), got %d: %+v", count, findings)
		}
	})

	// 4. 普通可写对象允许属性赋值与自增
	t.Run("allow_writable_object_writes", func(t *testing.T) {
		facts := &frontend.Facts{
			File: "writable.ts",
			Declarations: []frontend.Declaration{
				{ID: 1, Kind: frontend.DeclConst, Name: "config", Type: &baseObj},
			},
			Module: &frontend.Node{
				Kind: "Block",
				Children: []frontend.Node{
					{
						Kind: "BinaryExpression",
						Op:   "=",
						Children: []frontend.Node{
							{Kind: "PropertyAccessExpression", Name: "host", Children: []frontend.Node{{Kind: "Identifier", Name: "config", Target: 1, Type: &baseObj}}},
							{Kind: "StringLiteral", Name: "localhost"},
						},
					},
					{
						Kind: "PostfixUnaryExpression",
						Op:   "++",
						Children: []frontend.Node{
							{Kind: "PropertyAccessExpression", Name: "port", Children: []frontend.Node{{Kind: "Identifier", Name: "config", Target: 1, Type: &baseObj}}},
						},
					},
				},
			},
		}
		findings := Check(nil, facts)
		if len(findings) != 0 {
			t.Fatalf("writable object should allow property writes, got: %+v", findings)
		}
	})
}

func TestSEMAPrivateFieldLexicalAccessAndConstructorReadonly(t *testing.T) {
	numT := frontend.Type{Kind: frontend.KindNumber}
	boxType := frontend.Type{
		Kind: frontend.KindObject,
		Name: "Box",
		Properties: []frontend.Property{
			{Name: "$priv$1$id", Readonly: true, Type: numT},
			{Name: "$priv$1$count", Type: numT},
		},
	}

	facts := &frontend.Facts{
		File: "priv_sema.ts",
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclClass, Name: "Box", Type: &boxType},
			{ID: 2, Kind: frontend.DeclStaticField, Owner: 1, Static: true, Name: "$priv$1$total", Type: &numT},
			{
				ID:     3,
				Kind:   frontend.DeclConstructor,
				Owner:  1,
				Name:   "constructor",
				Result: &boxType,
				Body: &frontend.Node{
					Kind: "Block",
					Children: []frontend.Node{
						{
							Kind: "BinaryExpression",
							Op:   "=",
							Children: []frontend.Node{
								{Kind: "PropertyAccessExpression", Name: "$priv$1$id", Children: []frontend.Node{{Kind: "ThisKeyword", Type: &boxType}}},
								{Kind: "NumericLiteral", Name: "1", Type: &numT},
							},
						},
						{
							Kind: "BinaryExpression",
							Op:   "+=",
							Children: []frontend.Node{
								{Kind: "PropertyAccessExpression", Name: "$priv$1$total", Children: []frontend.Node{{Kind: "Identifier", Name: "Box", Target: 1, Type: &boxType}}},
								{Kind: "NumericLiteral", Name: "1", Type: &numT},
							},
						},
					},
				},
			},
			{ID: 4, Kind: frontend.DeclConst, Name: "b", Type: &boxType},
		},
		Module: &frontend.Node{
			Kind: "Block",
			Children: []frontend.Node{
				{Kind: "PropertyAccessExpression", Name: "$priv$1$count", Children: []frontend.Node{{Kind: "Identifier", Name: "b", Target: 4, Type: &boxType}}},
			},
		},
	}

	findings := Check(nil, facts)
	if len(findings) != 1 || findings[0].Code != "sema.private-access" {
		t.Fatalf("expected exactly 1 sema.private-access for external #count access, got: %+v", findings)
	}
}
