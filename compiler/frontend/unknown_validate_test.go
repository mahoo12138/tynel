package frontend

import "testing"

func TestValidateCallWithUnknownParamAndResult(t *testing.T) {
	f := &Facts{
		SchemaVersion: 1,
		Session:       "test-unknown",
		File:          "unknown.ts",
		Declarations: []Declaration{
			{
				ID:     1,
				Kind:   DeclParameter,
				Name:   "x",
				Start:  17,
				Length: 10,
				Type:   &Type{Kind: KindUnknown},
			},
			{
				ID:         2,
				Kind:       DeclFunction,
				Name:       "inspect",
				Start:      0,
				Length:     40,
				Parameters: []int{1},
				Result:     &Type{Kind: KindUnknown},
			},
		},
		Calls: []Call{
			{
				Start:     50,
				Length:    11,
				Callee:    2,
				Arguments: []Type{{Kind: KindNumber}},
				Result:    Type{Kind: KindUnknown},
			},
		},
		Module: &Node{
			Kind:   "Block",
			Start:  0,
			Length: 70,
			Children: []Node{
				{
					Kind:       "SatisfiesExpression",
					Start:      42,
					Length:     18,
					Type:       &Type{Kind: KindNumber},
					TargetType: &Type{Kind: KindUnknown},
					Children: []Node{
						{
							Kind:   "NumericLiteral",
							Start:  42,
							Length: 2,
							Type:   &Type{Kind: KindNumber},
						},
					},
				},
			},
		},
	}

	if err := f.Validate(); err != nil {
		t.Fatalf("expected valid facts for unknown param/result & satisfies node, got: %v", err)
	}
}
