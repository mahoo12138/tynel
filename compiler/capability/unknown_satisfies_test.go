package capability

import (
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
)

func TestSatisfiesAndTypeEscapePolicy(t *testing.T) {
	num := frontend.Type{Kind: frontend.KindNumber}
	unk := frontend.Type{Kind: frontend.KindUnknown}
	anyT := frontend.Type{Kind: frontend.KindAny}

	// 1. 合法 satisfies（目标为具体类型或 unknown）应通过能力检查
	for _, target := range []*frontend.Type{&num, &unk} {
		facts := base()
		sat := typed("SatisfiesExpression", frontend.KindNumber, typed("NumericLiteral", frontend.KindNumber))
		sat.TargetType = target
		body := node("Block", node("ReturnStatement", sat))
		facts.Declarations[0].Body = &body
		if findings := check(t, facts); len(findings) != 0 {
			t.Fatalf("satisfies %s 应通过能力检查，实际 %v", target.String(), codes(findings))
		}
	}

	// 2. satisfies any 必须按 cap.any 拒绝
	facts := base()
	badSat := typed("SatisfiesExpression", frontend.KindNumber, typed("NumericLiteral", frontend.KindNumber))
	badSat.TargetType = &anyT
	body := node("Block", node("ReturnStatement", badSat))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.any")

	// 3. as / <T> / 非空断言 ! 继续按 cap.type-escape 拒绝
	for _, kind := range []string{"AsExpression", "TypeAssertionExpression", "NonNullExpression"} {
		facts := base()
		b := node("Block", node("ExpressionStatement", node(kind, typed("NumericLiteral", frontend.KindNumber))))
		facts.Declarations[0].Body = &b
		wantCode(t, check(t, facts), "cap.type-escape")
	}
}

func TestUnknownTypeSpaceAllowedAndRuntimeRejected(t *testing.T) {
	// 1. 类型空间别名 `type U = unknown` 应通过能力检查
	facts := base()
	facts.Aliases = []frontend.Alias{
		{Name: "U", Start: 0, Length: 16, Kind: frontend.KindUnknown, Type: &frontend.Type{Kind: frontend.KindUnknown}},
	}
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("类型别名 unknown 应通过能力检查，实际 %v", codes(findings))
	}

	// 2. 运行时值位置（参数或返回值）的 unknown 应报 cap.unknown-runtime，与 cap.any 区分
	unk := frontend.Type{Kind: frontend.KindUnknown}
	facts = base()
	facts.Declarations[1].Type = &unk
	wantCode(t, check(t, facts), "cap.unknown-runtime")

	facts = base()
	facts.Declarations[0].Result = &unk
	wantCode(t, check(t, facts), "cap.unknown-runtime")
}
