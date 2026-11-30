package capability

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/source"
)

func TestCapabilityAllowsProductiveRecursiveAndGenericAlias(t *testing.T) {
	src := "interface ListNode { value: number; next?: ListNode }\ntype Maybe<T> = T | undefined;\n"
	snap, err := source.New("test.ts", []byte(src), source.DefaultLimits())
	if err != nil {
		t.Fatalf("source.New failed: %v", err)
	}
	facts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s1",
		File:          "test.ts",
		TypeTable: []frontend.TypeEntry{
			{
				ID: 1,
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Name: "ListNode",
					Properties: []frontend.Property{
						{Name: "value", Type: frontend.Type{Kind: frontend.KindNumber}},
						{Name: "next", Optional: true, Type: frontend.Type{
							Kind: frontend.KindUnion,
							Members: []frontend.Type{
								{Kind: frontend.KindRef, Ref: 1, Name: "ListNode"},
								{Kind: frontend.KindUndefined},
							},
						}},
					},
				},
			},
		},
		Aliases: []frontend.Alias{
			{
				Name:   "ListNode",
				Start:  0,
				Length: 53,
				Kind:   frontend.KindInterface,
				Type:   &frontend.Type{Kind: frontend.KindRef, Ref: 1, Name: "ListNode"},
			},
			{
				Name:       "Maybe",
				Start:      54,
				Length:     30,
				Kind:       frontend.KindUnion,
				TypeParams: []string{"T"},
				Type: &frontend.Type{
					Kind: frontend.KindUnion,
					Members: []frontend.Type{
						{Kind: frontend.KindTypeParameter, Name: "T"},
						{Kind: frontend.KindUndefined},
					},
				},
			},
		},
	}
	findings, err := Check(snap, facts)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("expected 0 capability findings, got %v", findings)
	}
}

func TestCapabilityRejectsDirectRecursiveValueCycle(t *testing.T) {
	src := "interface Bad { self: Bad }\n"
	snap, err := source.New("test.ts", []byte(src), source.DefaultLimits())
	if err != nil {
		t.Fatalf("source.New failed: %v", err)
	}
	facts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s1",
		File:          "test.ts",
		TypeTable: []frontend.TypeEntry{
			{
				ID: 1,
				Type: frontend.Type{
					Kind: frontend.KindObject,
					Name: "Bad",
					Properties: []frontend.Property{
						{Name: "self", Type: frontend.Type{Kind: frontend.KindRef, Ref: 1, Name: "Bad"}},
					},
				},
			},
		},
		Aliases: []frontend.Alias{
			{
				Name:   "Bad",
				Start:  0,
				Length: 27,
				Kind:   frontend.KindInterface,
				Type:   &frontend.Type{Kind: frontend.KindRef, Ref: 1, Name: "Bad"},
			},
		},
	}
	findings, err := Check(snap, facts)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if len(findings) == 0 {
		t.Fatalf("expected direct recursive cycle to be rejected")
	}
	if findings[0].Code != "cap.bad-type" {
		t.Fatalf("expected cap.bad-type, got %s: %s", findings[0].Code, findings[0].Message)
	}
}
