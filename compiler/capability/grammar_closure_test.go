package capability

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestObjectKeywordTypeSpaceAllowedAndRuntimeRejected(t *testing.T) {
	t.Run("type-space-alias", func(t *testing.T) {
		// 类型空间的 object 约束别名（如 type NonPrim = object）可通过类型表保留并在编译期擦除。
		facts := base()
		facts.Aliases = []frontend.Alias{
			{
				Name:   "NonPrim",
				Start:  0,
				Length: 20,
				Kind:   frontend.KindObject,
				Type:   &frontend.Type{Kind: frontend.KindObject},
			},
		}
		if findings := check(t, facts); len(findings) != 0 {
			t.Fatalf("类型空间 object 别名应通过能力检查，实际 %v", codes(findings))
		}
	})

	t.Run("runtime-param-rejected", func(t *testing.T) {
		nonPrim := frontend.Type{Kind: frontend.KindNonPrimitive}
		facts := base()
		facts.Declarations[1].Type = &nonPrim
		wantCode(t, check(t, facts), "cap.bad-type")
	})
}

func TestBigIntLiteralTypeRejected(t *testing.T) {
	t.Run("bigint-param-rejected", func(t *testing.T) {
		bi := frontend.Type{Kind: frontend.KindBigInt, Literal: "123n", HasLiteral: true}
		facts := base()
		facts.Declarations[1].Type = &bi
		wantCode(t, check(t, facts), "cap.bad-type")
	})
}
