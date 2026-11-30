package capability

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/source"
)

// snapshot 造一份足够长的源文本，让所有偏移都落在范围内。
func snapshot(t *testing.T) *source.Snapshot {
	t.Helper()
	s, err := source.New("/tmp/t.ts", []byte(strings.Repeat("x", 256)), source.DefaultLimits())
	if err != nil {
		t.Fatalf("建立快照失败：%v", err)
	}
	return s
}

func node(kind string, children ...frontend.Node) frontend.Node {
	return frontend.Node{Kind: kind, Start: 10, Length: 1, Children: children}
}

func typed(kind string, k frontend.Kind, children ...frontend.Node) frontend.Node {
	n := node(kind, children...)
	n.Type = &frontend.Type{Kind: k}
	return n
}

func ident(name string, target int) frontend.Node {
	n := typed("Identifier", frontend.KindNumber)
	n.Name = name
	n.Target = target
	return n
}

func boolIdent(name string, target int) frontend.Node {
	n := typed("Identifier", frontend.KindBoolean)
	n.Name = name
	n.Target = target
	return n
}

func binary(op string, left, right frontend.Node) frontend.Node {
	n := typed("BinaryExpression", frontend.KindNumber, left, right)
	n.Op = op
	return n
}

func compareNode(op string, left, right frontend.Node) frontend.Node {
	n := typed("BinaryExpression", frontend.KindBoolean, left, right)
	n.Op = op
	return n
}

func boolLiteral(v bool) frontend.Node {
	kind := "FalseKeyword"
	if v {
		kind = "TrueKeyword"
	}
	return typed(kind, frontend.KindBoolean)
}

// base 是一份最小的合法事实：add(a, b) 的声明与函数体。
func base() *frontend.Facts {
	number := frontend.Type{Kind: frontend.KindNumber}
	body := node("Block",
		node("ReturnStatement",
			binary("+", ident("a", 2), ident("b", 3)),
		),
	)
	return &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "add", Start: 0, Length: 20, Result: &number, Parameters: []int{2, 3}, Body: &body},
			{ID: 2, Kind: frontend.DeclParameter, Name: "a", Start: 4, Length: 1, Type: &number},
			{ID: 3, Kind: frontend.DeclParameter, Name: "b", Start: 6, Length: 1, Type: &number},
		},
	}
}

func check(t *testing.T, facts *frontend.Facts) []*diagnostic.Diagnostic {
	t.Helper()
	findings, err := Check(snapshot(t), facts)
	if err != nil {
		t.Fatalf("检查失败：%v", err)
	}
	return findings
}

func wantCode(t *testing.T, findings []*diagnostic.Diagnostic, code string) {
	t.Helper()
	if len(findings) == 0 {
		t.Fatalf("应报 %s，实际没有发现", code)
	}
	for _, d := range findings {
		if d.Code == code {
			if d.Category != diagnostic.Capability {
				t.Fatalf("%s 的类别应为能力限制，实际 %v", code, d.Category)
			}
			return
		}
	}
	t.Fatalf("应报 %s，实际报了 %v", code, codes(findings))
}

func codes(findings []*diagnostic.Diagnostic) []string {
	out := make([]string, 0, len(findings))
	for _, d := range findings {
		out = append(out, d.Code)
	}
	return out
}

func TestSupportedProgramPasses(t *testing.T) {
	if findings := check(t, base()); len(findings) != 0 {
		t.Fatalf("合法程序不应有发现，实际 %v", codes(findings))
	}
}

func TestAnyIsRejected(t *testing.T) {
	facts := base()
	any := frontend.Type{Kind: frontend.KindAny}
	facts.Declarations[0].Result = &any
	wantCode(t, check(t, facts), "cap.any")

	facts = base()
	facts.Declarations[1].Type = &any
	wantCode(t, check(t, facts), "cap.any")
}

func TestTypeAssertionIsRejected(t *testing.T) {
	facts := base()
	body := node("Block", node("ExpressionStatement", node("AsExpression", typed("NumericLiteral", frontend.KindNumber))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.type-escape")
}

func TestObjectAndStringLiteralsAreAccepted(t *testing.T) {
	object := frontend.Type{Kind: frontend.KindObject}
	literal := node("ObjectLiteralExpression")
	literal.Type = &object
	facts := base()
	body := node("Block", node("ExpressionStatement", literal))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("空对象字面量应通过能力检查，实际 %v", codes(findings))
	}

	facts = base()
	body = node("Block", node("ExpressionStatement", typed("StringLiteral", frontend.KindString)))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("字符串字面量应通过能力检查，实际 %v", codes(findings))
	}
}

func TestUnknownCalleeAndEval(t *testing.T) {
	facts := base()
	body := node("Block", node("ExpressionStatement", node("CallExpression", ident("Math", 0))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.unknown-callee")

	facts = base()
	body = node("Block", node("ExpressionStatement", node("CallExpression", ident("eval", 0))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.forbidden-global")
}

func TestFunctionValueIsAllowed(t *testing.T) {
	facts := base()
	number := frontend.Type{Kind: frontend.KindNumber}
	fn := typed("Identifier", frontend.KindFunction)
	fn.Name = "add"
	fn.Target = 1
	fn.Type = &frontend.Type{
		Kind:   frontend.KindFunction,
		Params: []frontend.Field{{Name: "a", Type: number}, {Name: "b", Type: number}},
		Result: &number,
	}
	body := node("Block", node("ExpressionStatement", fn))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("函数值应通过能力检查，实际 %v", codes(findings))
	}
}

func TestUncalledFunctionIsStillChecked(t *testing.T) {
	// 加一个没人调用的函数，里面放控制流：检查不靠可达性，照样要报。
	facts := base()
	body := node("Block", node("IfStatement", typed("NumericLiteral", frontend.KindNumber)))
	number := frontend.Type{Kind: frontend.KindNumber}
	facts.Declarations = append(facts.Declarations,
		frontend.Declaration{ID: 4, Kind: frontend.DeclFunction, Name: "never", Start: 40, Length: 10, Result: &number, Body: &body},
	)
	wantCode(t, check(t, facts), "cap.unsupported-syntax")
}

func TestBadOperatorIsRejected(t *testing.T) {
	facts := base()
	body := node("Block", node("ReturnStatement", binary("**", ident("a", 2), ident("b", 3))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-operator")
}

// withVoidFunction 追加一个 void 函数，供「void 当作值」的用例调用。
func withVoidFunction(facts *frontend.Facts) {
	void := frontend.Type{Kind: frontend.KindVoid}
	body := node("Block")
	facts.Declarations = append(facts.Declarations,
		frontend.Declaration{ID: 5, Kind: frontend.DeclFunction, Name: "announce", Start: 40, Length: 10, Result: &void, Body: &body},
	)
}

func TestVoidValueIsRejected(t *testing.T) {
	// console.log(announce())：void 调用没有值，不能当参数。
	facts := base()
	withVoidFunction(facts)
	call := typed("CallExpression", frontend.KindVoid,
		propertyAccess("log", ident("console", 0)),
		typed("CallExpression", frontend.KindVoid, ident("announce", 5)),
	)
	body := node("Block", node("ExpressionStatement", call))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.void-value")

	// void 调用出现在算术里。
	facts = base()
	withVoidFunction(facts)
	body = node("Block", node("ReturnStatement", binary("+",
		typed("CallExpression", frontend.KindVoid, ident("announce", 5)),
		typed("NumericLiteral", frontend.KindNumber),
	)))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.void-value")
}

func TestDeclaredTypesAreChecked(t *testing.T) {
	unsupportedType := frontend.Type{Kind: frontend.KindNull}
	facts := base()
	facts.Declarations[1].Type = &unsupportedType
	wantCode(t, check(t, facts), "cap.bad-type")

	facts = base()
	facts.Declarations[0].Result = &unsupportedType
	wantCode(t, check(t, facts), "cap.bad-type")

	facts = base()
	labelInit := typed("NumericLiteral", frontend.KindNumber)
	facts.Declarations = append(facts.Declarations,
		frontend.Declaration{ID: 4, Kind: frontend.DeclConst, Name: "label", Start: 30, Length: 5, Type: &unsupportedType, Body: &labelInit},
	)
	wantCode(t, check(t, facts), "cap.bad-type")
}

// TestBooleanDeclarationsPass 确认 boolean 已经进入标量子集：参数、返回值与
// 常量都可以是 boolean，console.log 也接受它。
func TestBooleanDeclarationsPass(t *testing.T) {
	boolean := frontend.Type{Kind: frontend.KindBoolean}
	facts := base()
	facts.Declarations[0].Result = &boolean
	facts.Declarations[1].Type = &boolean
	body := node("Block", node("ReturnStatement", boolIdent("a", 2)))
	facts.Declarations[0].Body = &body
	flagInit := boolLiteral(true)
	facts.Declarations = append(facts.Declarations,
		frontend.Declaration{ID: 4, Kind: frontend.DeclConst, Name: "flag", Start: 30, Length: 4, Type: &boolean, Body: &flagInit},
	)
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("boolean 声明应通过，实际 %v", codes(findings))
	}
}

// TestComparisonOperators 覆盖比较的类型规则：有序比较只接受 number，严格
// 相等要求两侧同类型，宽松相等与 bool 排序被拒绝。
func TestComparisonOperators(t *testing.T) {
	boolean := frontend.Type{Kind: frontend.KindBoolean}

	// 合法的有序比较与严格相等。
	facts := base()
	facts.Declarations[0].Result = &boolean
	body := node("Block", node("ReturnStatement", compareNode("<", ident("a", 2), ident("b", 3))))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("number 的有序比较应通过，实际 %v", codes(findings))
	}

	facts = base()
	facts.Declarations[0].Result = &boolean
	facts.Declarations[1].Type = &boolean
	facts.Declarations[2].Type = &boolean
	body = node("Block", node("ReturnStatement", compareNode("===", boolIdent("a", 2), boolIdent("b", 3))))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("boolean 的严格相等应通过，实际 %v", codes(findings))
	}

	// 宽松相等：TypeScript 接受，但不在本阶段子集内。
	facts = base()
	facts.Declarations[0].Result = &boolean
	body = node("Block", node("ReturnStatement", compareNode("==", ident("a", 2), ident("b", 3))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-operator")

	// bool 排序：TypeScript 自己会拒绝，这里再挡一次伪造的事实。
	facts = base()
	facts.Declarations[0].Result = &boolean
	body = node("Block", node("ReturnStatement", compareNode("<", boolLiteral(true), boolLiteral(false))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-type")

	// 混合类型严格相等。
	facts = base()
	facts.Declarations[0].Result = &boolean
	body = node("Block", node("ReturnStatement", compareNode("===", ident("a", 2), boolLiteral(true))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-type")
}

// TestBangRequiresBoolean 确认 `!` 只接受 boolean。TypeScript 允许 !5，本阶段
// 不把数字的真假转换带进原生后端。
func TestBangRequiresBoolean(t *testing.T) {
	facts := base()
	not := typed("PrefixUnaryExpression", frontend.KindBoolean, ident("a", 2))
	not.Op = "!"
	body := node("Block", node("ReturnStatement", not))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-type")

	// 作用在 boolean 参数上是合法的。
	boolean := frontend.Type{Kind: frontend.KindBoolean}
	facts = base()
	facts.Declarations[0].Result = &boolean
	facts.Declarations[1].Type = &boolean
	not = typed("PrefixUnaryExpression", frontend.KindBoolean, boolIdent("a", 2))
	not.Op = "!"
	body = node("Block", node("ReturnStatement", not))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("!boolean 应通过，实际 %v", codes(findings))
	}
}

func TestUnaryNumericOperators(t *testing.T) {
	for _, op := range []string{"-", "+", "~"} {
		facts := base()
		u := typed("PrefixUnaryExpression", frontend.KindNumber, ident("a", 2))
		u.Op = op
		body := node("Block", node("ReturnStatement", u))
		facts.Declarations[0].Body = &body
		if findings := check(t, facts); len(findings) != 0 {
			t.Fatalf("一元 %s 作用在 number 变量上应通过，实际 %v", op, codes(findings))
		}
	}
	// 非 number 操作数应报 cap.bad-type。
	facts := base()
	boolean := frontend.Type{Kind: frontend.KindBoolean}
	facts.Declarations[1].Type = &boolean
	u := typed("PrefixUnaryExpression", frontend.KindNumber, boolIdent("a", 2))
	u.Op = "~"
	body := node("Block", node("ReturnStatement", u))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-type")
}

func TestUserMainFunctionIsRejected(t *testing.T) {
	facts := base()
	facts.Declarations[0].Name = "main"
	wantCode(t, check(t, facts), "cap.entry-name")
}

// TestDiscardedStatementsPass 确认「求值但丢弃」不是错误：调用语句与裸标识符
// 都只是把结果丢掉，副作用仍然保留。
func TestDiscardedStatementsPass(t *testing.T) {
	facts := base()
	withVoidFunction(facts)
	body := node("Block",
		node("ExpressionStatement", typed("CallExpression", frontend.KindNumber, ident("add", 1), ident("a", 2), ident("b", 3))),
		node("ExpressionStatement", typed("CallExpression", frontend.KindVoid, ident("announce", 5))),
		node("ExpressionStatement", ident("a", 2)),
		node("ReturnStatement", binary("+", ident("a", 2), ident("b", 3))),
	)
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("丢弃结果的表达式语句应通过，实际 %v", codes(findings))
	}
}

func TestConsoleCall(t *testing.T) {
	// console.log 的合法形状：属性访问 + 一个 number 实参。
	call := typed("CallExpression", frontend.KindVoid,
		propertyAccess("log", ident("console", 0)),
		typed("NumericLiteral", frontend.KindNumber),
	)
	facts := base()
	body := node("Block", node("ExpressionStatement", call))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("console.log(number) 应通过，实际 %v", codes(findings))
	}

	// boolean 也在受限输出之内。
	boolean := typed("TrueKeyword", frontend.KindBoolean)
	call = typed("CallExpression", frontend.KindVoid,
		propertyAccess("log", ident("console", 0)),
		boolean,
	)
	facts = base()
	body = node("Block", node("ExpressionStatement", call))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("console.log(boolean) 应通过，实际 %v", codes(findings))
	}

	// 被本文件的声明遮蔽：console 解析到了某个常量。
	shadowed := typed("CallExpression", frontend.KindVoid,
		propertyAccess("log", ident("console", 2)),
		typed("NumericLiteral", frontend.KindNumber),
	)
	facts = base()
	body = node("Block", node("ExpressionStatement", shadowed))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.shadowed-console")

	// 参数不是可打印的标量。
	facts = base()
	body = node("Block", node("ExpressionStatement", typed("CallExpression", frontend.KindVoid,
		propertyAccess("log", ident("console", 0)),
		typed("ObjectLiteralExpression", frontend.KindObject),
	)))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-console-call")

	// 参数个数不对。
	facts = base()
	body = node("Block", node("ExpressionStatement", typed("CallExpression", frontend.KindVoid,
		propertyAccess("log", ident("console", 0)),
	)))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-console-call")
}

// TestIfAndLocalConst 覆盖 if 条件、分支内 const 与局部 let 的能力规则。
func TestIfAndLocalConst(t *testing.T) {
	boolean := frontend.Type{Kind: frontend.KindBoolean}
	number := frontend.Type{Kind: frontend.KindNumber}
	void := frontend.Type{Kind: frontend.KindVoid}

	facts := base()
	facts.Declarations[0].Result = &void
	facts.Declarations[1].Type = &boolean
	facts.Declarations = append(facts.Declarations,
		frontend.Declaration{ID: 4, Kind: frontend.DeclLocal, Name: "x", Start: 30, Length: 1, Type: &number},
	)
	then := node("Block",
		variableStatement(4, typed("NumericLiteral", frontend.KindNumber)),
		node("ExpressionStatement", consoleLog(ident("x", 4))),
	)
	elseBlock := node("Block", node("ExpressionStatement", consoleLog(ident("b", 3))))
	body := node("Block", node("IfStatement", boolIdent("a", 2), then, elseBlock))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("if 与局部 const 应通过，实际 %v", codes(findings))
	}

	// 数字条件。
	facts = base()
	facts.Declarations[0].Result = &void
	body = node("Block", node("IfStatement", typed("NumericLiteral", frontend.KindNumber), node("Block")))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-type")

	// 局部 let：骨架里没有声明身份。
	facts = base()
	facts.Declarations[0].Result = &void
	body = node("Block", variableStatement(0, typed("NumericLiteral", frontend.KindNumber)))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.unsupported-syntax")
}

func variableStatement(declID int, init frontend.Node) frontend.Node {
	decl := node("VariableDeclaration", init)
	decl.Decl = declID
	return node("VariableStatement", node("VariableDeclarationList", decl))
}

// TestShortCircuit 覆盖 && / || 的操作数类型：两侧都必须 boolean，未选中的
// 右侧也要遍历。
func TestShortCircuit(t *testing.T) {
	boolean := frontend.Type{Kind: frontend.KindBoolean}
	facts := base()
	facts.Declarations[0].Result = &boolean
	facts.Declarations[1].Type = &boolean
	facts.Declarations[2].Type = &boolean
	body := node("Block", node("ReturnStatement", compareNode("&&", boolIdent("a", 2), boolIdent("b", 3))))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("boolean && boolean 应通过，实际 %v", codes(findings))
	}

	// 右侧是 number。
	facts = base()
	facts.Declarations[0].Result = &boolean
	facts.Declarations[1].Type = &boolean
	body = node("Block", node("ReturnStatement", compareNode("&&", boolIdent("a", 2), ident("b", 3))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-type")

	// 未选中的右侧仍有未实现运算。
	facts = base()
	facts.Declarations[0].Result = &boolean
	body = node("Block", node("ReturnStatement", compareNode("&&", boolLiteral(false),
		compareNode("===", binary("**", ident("a", 2), ident("b", 3)), literalNumber()))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-operator")
}

func literalNumber() frontend.Node {
	return typed("NumericLiteral", frontend.KindNumber)
}

func ternaryNode(cond, then, els frontend.Node) frontend.Node {
	return typed("ConditionalExpression", frontend.KindNumber, cond, then, els)
}

// TestTernary 覆盖条件表达式的条件与两臂：条件必须 boolean，两臂同属
// number 或 boolean，未选中的分支也要遍历。
func TestTernary(t *testing.T) {
	facts := base()
	body := node("Block", node("ReturnStatement", ternaryNode(boolLiteral(true), literalNumber(), literalNumber())))
	facts.Declarations[0].Body = &body
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("true ? 1 : 2 应通过，实际 %v", codes(findings))
	}

	facts = base()
	body = node("Block", node("ReturnStatement", ternaryNode(literalNumber(), literalNumber(), literalNumber())))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-type")

	facts = base()
	body = node("Block", node("ReturnStatement", ternaryNode(boolLiteral(true), literalNumber(), boolLiteral(false))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-type")

	facts = base()
	body = node("Block", node("ReturnStatement", ternaryNode(boolLiteral(false),
		binary("**", literalNumber(), literalNumber()), literalNumber())))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.bad-operator")
}

func TestLocalLetAllowed(t *testing.T) {
	number := frontend.Type{Kind: frontend.KindNumber}
	facts := base()
	facts.Declarations = append(facts.Declarations, frontend.Declaration{
		ID: 4, Kind: frontend.DeclLet, Name: "x", Start: 30, Length: 1, Type: &number, Mutable: true,
	})
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("已初始化的局部 let 应通过，实际 %v", codes(findings))
	}
}

func TestModuleLetRejected(t *testing.T) {
	number := frontend.Type{Kind: frontend.KindNumber}
	facts := base()
	facts.Declarations = append(facts.Declarations, frontend.Declaration{
		ID: 4, Kind: frontend.DeclModuleLet, Name: "x", Start: 30, Length: 1, Type: &number, Mutable: true,
	})
	wantCode(t, check(t, facts), "cap.module-let")
}

// callArityFacts 造一份「模块里调用 add，带 got 个实参」的事实，第二个参数
// 带默认值。语法骨架与 Calls 记录同步，让 Validate 与 Check 看同一份数据。
func callArityFacts(got int) *frontend.Facts {
	facts := base()
	facts.ModulePath = "/tmp/t.ts"
	facts.Declarations[2].HasDefault = true
	args := make([]frontend.Node, got)
	argTypes := make([]frontend.Type, got)
	for i := range args {
		lit := typed("NumericLiteral", frontend.KindNumber)
		lit.Start = 40 + i*2
		lit.Bits = "0x3ff0000000000000"
		args[i] = lit
		argTypes[i] = frontend.Type{Kind: frontend.KindNumber}
	}
	callee := ident("add", 1)
	callee.Start = 30
	children := append([]frontend.Node{callee}, args...)
	call := node("CallExpression", children...)
	call.Start = 30
	stmt := node("ExpressionStatement", call)
	stmt.Start = 10
	moduleNode := node("Block", stmt)
	facts.Module = &moduleNode
	facts.Calls = []frontend.Call{{
		Start: 30, Length: 12, Callee: 1,
		Arguments: argTypes,
		Result:    frontend.Type{Kind: frontend.KindNumber},
	}}
	return facts
}

func TestDefaultAndOptionalParametersAreChecked(t *testing.T) {
	cases := []struct {
		name     string
		mutate   func(*frontend.Facts)
		wantCode string
		wantText string
	}{
		{"默认值", func(f *frontend.Facts) { f.Declarations[2].HasDefault = true }, "cap.unsupported-parameter", "带默认值"},
		// 可选参数必须是 T | undefined。base 的参数是 number，缺少 undefined
		// 成员时不能再被当成普通必填参数处理。
		{"可选参数缺少 undefined", func(f *frontend.Facts) { f.Declarations[2].Optional = true }, "cap.bad-type", "需要 T | undefined"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			facts := base()
			c.mutate(facts)
			findings := check(t, facts)
			wantCode(t, findings, c.wantCode)
			for _, d := range findings {
				if d.Code == c.wantCode && strings.Contains(d.Message, c.wantText) {
					return
				}
			}
			t.Fatalf("诊断里没有说明 %q：%v", c.wantText, codes(findings))
		})
	}
}

// TestDefaultParameterRejectedEvenWithFullArguments 确认策略落在声明上：后端
// 还不会合成缺省值，就算调用把两个实参都给齐，带默认值的参数也照样拒绝。
func TestDefaultParameterRejectedEvenWithFullArguments(t *testing.T) {
	findings := check(t, callArityFacts(2))
	wantCode(t, findings, "cap.unsupported-parameter")
	for _, d := range findings {
		if d.Code == "cap.arg-count" {
			t.Fatalf("实参给齐时不应再报 cap.arg-count：%v", codes(findings))
		}
	}
}

// TestArityRuleIsSharedWithFactsValidation 对同一份事实，确认事实校验与能力
// 检查在实参个数上给出一致结论。add(a, b = 10) 允许 1 到 2 个实参；少一个
// 实参是合法 TypeScript，不能再被 facts.arg-count 或 cap.arg-count 拦下。
func TestArityRuleIsSharedWithFactsValidation(t *testing.T) {
	for _, got := range []int{0, 1, 2, 3} {
		t.Run(fmt.Sprintf("%d 个实参", got), func(t *testing.T) {
			facts := callArityFacts(got)
			wantOK := got == 1 || got == 2

			validateOK := facts.Validate() == nil
			if validateOK != wantOK {
				t.Fatalf("事实校验放行=%t，期望 %t", validateOK, wantOK)
			}
			findings, err := Check(snapshot(t), facts)
			capabilityOK := err == nil
			if err == nil {
				for _, d := range findings {
					if d.Code == "cap.arg-count" {
						capabilityOK = false
					}
				}
			}
			if capabilityOK != wantOK {
				t.Fatalf("能力检查放行=%t，期望 %t（err=%v，诊断 %v）", capabilityOK, wantOK, err, codes(findings))
			}
		})
	}
}

func TestCallArgumentCountIsChecked(t *testing.T) {
	facts := base()
	body := node("Block", node("ExpressionStatement", node("CallExpression", ident("add", 1))))
	facts.Declarations[0].Body = &body
	wantCode(t, check(t, facts), "cap.arg-count")
}

func TestInvalidFactsAreRefused(t *testing.T) {
	facts := base()
	facts.Declarations[1].ID = 1 // 与函数重复
	if _, err := Check(snapshot(t), facts); err == nil {
		t.Fatal("事实不自洽时不应继续检查")
	} else {
		var d *diagnostic.Diagnostic
		if !errors.As(err, &d) || d.Code != "facts.duplicate-id" {
			t.Fatalf("应返回 facts.duplicate-id，实际 %v", err)
		}
	}
}

func propertyAccess(name string, object frontend.Node) frontend.Node {
	n := typed("PropertyAccessExpression", frontend.KindVoid, object)
	n.Name = name
	return n
}

func consoleLog(arg frontend.Node) frontend.Node {
	return typed("CallExpression", frontend.KindVoid, propertyAccess("log", ident("console", 0)), arg)
}

func TestAliasesAllowScalars(t *testing.T) {
	facts := base()
	facts.Aliases = []frontend.Alias{
		{Name: "Amount", Start: 0, Length: 10, Kind: frontend.KindNumber},
		{Name: "Flag", Start: 11, Length: 10, Kind: frontend.KindBoolean},
	}
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("基础别名不应产生诊断：%v", findings)
	}
}

func TestAliasesRejectOtherKinds(t *testing.T) {
	cases := []struct {
		name string
		kind frontend.Kind
		code string
	}{
		{"联合", frontend.KindUnion, "cap.bad-type"},
		{"接口", frontend.KindInterface, "cap.interface"},
		{"any", frontend.KindAny, "cap.any"},
		{"其他", frontend.KindOther, "cap.bad-type"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			facts := base()
			facts.Aliases = []frontend.Alias{{Name: "Bad", Start: 0, Length: 10, Kind: c.kind}}
			wantCode(t, check(t, facts), c.code)
		})
	}
}

// crossModuleFacts 造一份「模块体只有一次外部引用」的事实。shape 决定这次
// 引用是 CallExpression 还是 Identifier；module 与 exported 是前端 target()
// 从符号声明处解析出来的目标，imports 是本文件的值导入。
func crossModuleFacts(shape, local, module, exported string, imports []frontend.Import) *frontend.Facts {
	const start = 30
	facts := base()
	facts.ModulePath = "/tmp/t.ts"
	facts.Imports = imports

	arg := typed("NumericLiteral", frontend.KindNumber)
	arg.Start = 40
	arg.Bits = "0x3ff0000000000000"

	var expr frontend.Node
	switch shape {
	case "call":
		callee := ident(local, 0)
		callee.Start = start
		expr = node("CallExpression", callee, arg)
		expr.Start = start
		facts.Calls = []frontend.Call{{
			Start: start, Length: 12, Callee: 0,
			CalleeModule: module, CalleeName: exported,
			Arguments: []frontend.Type{{Kind: frontend.KindNumber}},
			Result:    frontend.Type{Kind: frontend.KindNumber},
		}}
	case "value":
		expr = ident(local, 0)
		expr.Start = start
		facts.References = []frontend.Reference{{
			Name: local, Start: start, Length: len(local), Target: 0,
			TargetModule: module, TargetName: exported,
		}}
	}
	stmt := node("ExpressionStatement", expr)
	stmt.Start = 10
	moduleNode := node("Block", stmt)
	facts.Module = &moduleNode
	return facts
}

// TestCrossModuleUsesShareOneRule 把同一组解析结果分别以调用和值引用两种
// 形状检查：两者必须给出一样的放行结论，并且只有对上一条真实值导入才放行。
//
// 前端的 target() 会把标准库声明文件也写成模块名（isFinite 落在
// bundled:///libs/lib.es5.d.ts），只凭 CalleeModule 非空放行会让降低阶段
// 拿到 Target 为 0 的调用，最后报成 lower.unknown-callee 内部故障。
func TestCrossModuleUsesShareOneRule(t *testing.T) {
	const bundled = "bundled:///libs/lib.es5.d.ts"
	const project = "/tmp/lib.ts"
	const other = "/tmp/other.ts"

	imp := func(local, exported, module string, typeOnly bool) frontend.Import {
		return frontend.Import{Local: local, Imported: exported, Module: module, TypeOnly: typeOnly, Start: 1, Length: 5}
	}
	cases := []struct {
		name     string
		module   string
		exported string
		local    string
		imports  []frontend.Import
		wantPass bool
	}{
		{"标准库全局函数", bundled, "isFinite", "isFinite", nil, false},
		{"标准库全局值", bundled, "Infinity", "Infinity", nil, false},
		{"项目模块但没有导入", project, "helper", "helper", nil, false},
		{"导出名对不上导入", project, "other", "helper", []frontend.Import{imp("helper", "helper", project, false)}, false},
		{"模块路径对不上导入", other, "helper", "helper", []frontend.Import{imp("helper", "helper", project, false)}, false},
		{"本地名对不上导入", project, "helper", "helper", []frontend.Import{imp("h", "helper", project, false)}, false},
		{"类型导入不能当值用", project, "helper", "helper", []frontend.Import{imp("helper", "helper", project, true)}, false},
		{"当前模块不是跨模块", "/tmp/t.ts", "helper", "helper", []frontend.Import{imp("helper", "helper", "/tmp/t.ts", false)}, false},
		{"项目模块的普通导入", project, "helper", "helper", []frontend.Import{imp("helper", "helper", project, false)}, true},
		{"项目模块的重命名导入", project, "helper", "h", []frontend.Import{imp("h", "helper", project, false)}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, shape := range []string{"call", "value"} {
				findings := check(t, crossModuleFacts(shape, c.local, c.module, c.exported, c.imports))
				pass := len(findings) == 0
				if pass != c.wantPass {
					t.Fatalf("%s：放行=%t，期望 %t；诊断 %v", shape, pass, c.wantPass, codes(findings))
				}
				if !c.wantPass {
					code := "cap.unknown-callee"
					if shape == "value" {
						code = "cap.unknown-name"
					}
					wantCode(t, findings, code)
				}
			}
		})
	}
}

// TestLocalCallWithSameModuleTargetPasses 确认本文件函数的调用不受跨模块
// 白名单影响：Callee 已经指向本文件声明，走的是普通调用分支。
func TestLocalCallWithSameModuleTargetPasses(t *testing.T) {
	facts := base()
	facts.ModulePath = "/tmp/t.ts"
	a := typed("NumericLiteral", frontend.KindNumber)
	a.Start = 20
	a.Bits = "0x3ff0000000000000"
	b := a
	b.Start = 24
	call := node("CallExpression", ident("add", 1), a, b)
	call.Start = 30
	stmt := node("ExpressionStatement", call)
	stmt.Start = 10
	moduleNode := node("Block", stmt)
	facts.Module = &moduleNode
	facts.Calls = []frontend.Call{{
		Start: 30, Length: 12, Callee: 1,
		CalleeModule: "/tmp/t.ts", CalleeName: "add",
		Arguments: []frontend.Type{{Kind: frontend.KindNumber}, {Kind: frontend.KindNumber}},
		Result:    frontend.Type{Kind: frontend.KindNumber},
	}}
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("本文件函数调用不应被拒绝：%v", codes(findings))
	}
}

func TestTypeOnlyImportAllowed(t *testing.T) {
	facts := base()
	facts.Module = &frontend.Node{Kind: "Block", Start: 0, Length: 10, Children: []frontend.Node{
		{Kind: "ImportDeclaration", Start: 0, Length: 5, TypeOnly: true},
	}}
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("import type 不应产生诊断：%v", findings)
	}
}

func TestValueImportAllowed(t *testing.T) {
	facts := base()
	facts.Module = &frontend.Node{Kind: "Block", Start: 0, Length: 10, Children: []frontend.Node{
		{Kind: "ImportDeclaration", Start: 0, Length: 5},
	}}
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("命名值导入应由模块符号表核对，不应在这里报能力限制：%v", findings)
	}
}

// TestFunctionDeclarationSkeletonRejected 确认以骨架节点出现的函数声明按
// cap.unsupported-syntax 拒绝。顶层具名函数被前端提取成声明，不会进骨架；
// 走到这里的是匿名函数、默认导出或嵌套函数声明，都不在子集内。
func TestFunctionDeclarationSkeletonRejected(t *testing.T) {
	facts := base()
	fn := node("FunctionDeclaration",
		node("Block", node("ReturnStatement", typed("NumericLiteral", frontend.KindNumber))),
	)
	moduleNode := node("Block", fn)
	facts.Module = &moduleNode
	wantCode(t, check(t, facts), "cap.unsupported-syntax")
}

// consoleFacts 造一个函数体为 console.log(number) 的事实，console 标识符的
// Target 与名称引用目标由参数决定，用来区分内置、本地遮蔽与导入遮蔽。
func consoleFacts(consoleTarget int, refModule string, withRef bool) *frontend.Facts {
	call := typed("CallExpression", frontend.KindVoid,
		propertyAccess("log", ident("console", consoleTarget)),
		typed("NumericLiteral", frontend.KindNumber),
	)
	facts := base()
	body := node("Block", node("ExpressionStatement", call))
	facts.Declarations[0].Body = &body
	if withRef {
		facts.References = []frontend.Reference{{Name: "console", Start: 10, Length: 7, TargetModule: refModule, TargetName: "console"}}
	}
	return facts
}

// TestConsoleIdentity 确认内置 console 按符号身份识别，而不是 Target==0：
// 全局 console 的名称引用解析到声明库；命名导入、命名空间导入的 console
// 解析到项目模块或没有目标；本地声明让 Target 非 0。后三者都不是内置输出。
func TestConsoleIdentity(t *testing.T) {
	if f := check(t, consoleFacts(0, "bundled:///libs/lib.dom.d.ts", true)); len(f) != 0 {
		t.Fatalf("全局 console.log 应通过：%v", codes(f))
	}
	wantCode(t, check(t, consoleFacts(0, "/proj/logger.ts", true)), "cap.shadowed-console")
	wantCode(t, check(t, consoleFacts(0, "", true)), "cap.shadowed-console")
	wantCode(t, check(t, consoleFacts(2, "", false)), "cap.shadowed-console")
}

// TestImportShapes 确认默认导入与命名空间导入被拒绝，命名导入与副作用导入
// 放行。旧实现对所有 ImportDeclaration 无条件放行，命名空间导入的 console
// 会冒充内置对象。
func TestImportShapes(t *testing.T) {
	for _, kind := range []string{"default", "namespace"} {
		facts := base()
		imp := node("ImportDeclaration")
		imp.ImportKind = kind
		module := node("Block", imp)
		facts.Module = &module
		wantCode(t, check(t, facts), "cap.unsupported-syntax")
	}
	for _, kind := range []string{"named", "side-effect"} {
		facts := base()
		imp := node("ImportDeclaration")
		imp.ImportKind = kind
		module := node("Block", imp)
		facts.Module = &module
		if f := check(t, facts); len(f) != 0 {
			t.Fatalf("%s 导入不应被拒绝：%v", kind, codes(f))
		}
	}
}

// TestAmbientDeclarationsAreRejected 确认只有类型、没有运行时实现的 ambient
// 声明在能力层被拒绝：declare function 没有函数体，declare const 没有初始化
// 表达式。旧实现只在降低阶段报 lower.missing-body / lower.missing-value，
// 把合法 TypeScript 写法变成内部故障。
func TestAmbientDeclarationsAreRejected(t *testing.T) {
	facts := base()
	facts.Declarations[0].Body = nil
	wantCode(t, check(t, facts), "cap.unsupported-declaration")

	number := frontend.Type{Kind: frontend.KindNumber}
	facts = base()
	facts.Declarations = append(facts.Declarations,
		frontend.Declaration{ID: 4, Kind: frontend.DeclConst, Name: "answer", Start: 30, Length: 6, Type: &number},
	)
	wantCode(t, check(t, facts), "cap.unsupported-declaration")
}

// TestStdlibMathCapability 确认能力检查按「本文件值导入 + 标准库绑定」校验：
// 合法常量与签名匹配的直接调用通过；原生函数直接作函数值、实参个数不符或全局
// Math.* 调用都必须被拒绝，不能漏进降低阶段。
func TestStdlibMathCapability(t *testing.T) {
	number := frontend.Type{Kind: frontend.KindNumber}
	piRef := ident("myPI", 0)
	piRef.Start = 20
	absCall := typed("CallExpression", frontend.KindNumber, ident("abs", 0), typed("NumericLiteral", frontend.KindNumber))
	absCall.Start = 30
	absCall.Children[0].Start = 30

	body := node("Block",
		node("ReturnStatement", binary("+", piRef, absCall)),
	)
	facts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		ModulePath:    "/tmp/t.ts",
		Imports: []frontend.Import{
			{Module: "@tynel/math", Imported: "PI", Local: "myPI", Start: 0, Length: 1},
			{Module: "@tynel/math", Imported: "abs", Local: "abs", Start: 1, Length: 1},
		},
		References: []frontend.Reference{
			{Name: "myPI", Start: 20, Length: 4, TargetModule: "@tynel/math", TargetName: "PI"},
		},
		Calls: []frontend.Call{
			{Start: 30, Length: 6, CalleeModule: "@tynel/math", CalleeName: "abs", Result: number, Arguments: []frontend.Type{number}},
		},
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "calc", Start: 0, Length: 10, Result: &number, Body: &body},
		},
	}
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("合法标准库常量与直接调用应通过：%v", codes(findings))
	}

	// 原生函数直接作为函数值应被拒绝。
	badValue := ident("abs", 0)
	badValue.Start = 40
	badValue.Type = &frontend.Type{Kind: frontend.KindFunction, Params: []frontend.Field{{Type: number}}, Result: &number}
	valueFacts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		ModulePath:    "/tmp/t.ts",
		Imports:       []frontend.Import{{Module: "@tynel/math", Imported: "abs", Local: "abs", Start: 0, Length: 1}},
		References:    []frontend.Reference{{Name: "abs", Start: 40, Length: 3, TargetModule: "@tynel/math", TargetName: "abs"}},
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclConst, Name: "fn", Start: 0, Length: 10, Type: badValue.Type, Body: &badValue},
		},
	}
	wantCode(t, check(t, valueFacts), "cap.unsupported-syntax")

	// 实参个数不对时即使越过前端也应在能力检查报 cap.arg-count。
	arityCall := typed("CallExpression", frontend.KindNumber,
		ident("abs", 0),
		typed("NumericLiteral", frontend.KindNumber),
		typed("NumericLiteral", frontend.KindNumber),
	)
	arityCall.Start = 50
	arityBody := node("Block", node("ReturnStatement", arityCall))
	arityFacts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		ModulePath:    "/tmp/t.ts",
		Imports:       []frontend.Import{{Module: "@tynel/math", Imported: "abs", Local: "abs", Start: 0, Length: 1}},
		Calls:         []frontend.Call{{Start: 50, Length: 8, CalleeModule: "@tynel/math", CalleeName: "abs", Result: number, Arguments: []frontend.Type{number, number}}},
		Declarations:  []frontend.Declaration{{ID: 1, Kind: frontend.DeclFunction, Name: "bad", Start: 0, Length: 10, Result: &number, Body: &arityBody}},
	}
	wantCode(t, check(t, arityFacts), "cap.arg-count")

	// 全局 Math.abs 不再放行。
	mathMember := node("PropertyAccessExpression", ident("Math", 0))
	mathMember.Type = &frontend.Type{Kind: frontend.KindFunction, Params: []frontend.Field{{Type: number}}, Result: &number}
	mathMember.Name = "abs"
	globalCall := typed("CallExpression", frontend.KindNumber, mathMember, typed("NumericLiteral", frontend.KindNumber))
	globalCall.Start = 60
	globalBody := node("Block", node("ReturnStatement", globalCall))
	globalFacts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		ModulePath:    "/tmp/t.ts",
		Declarations:  []frontend.Declaration{{ID: 1, Kind: frontend.DeclFunction, Name: "g", Start: 0, Length: 10, Result: &number, Body: &globalBody}},
	}
	wantCode(t, check(t, globalFacts), "cap.unknown-callee")
}

func TestModuleConstReadInFunctionAndTDZ(t *testing.T) {
	number := frontend.Type{Kind: frontend.KindNumber}

	// 合法：函数体读取同模块 const，且仅在 const 初始化后调用。
	initVal := literalNumber()
	constNode := node("Const")
	constNode.Decl = 4
	callExpr := typed("CallExpression", frontend.KindNumber, ident("add", 1), literalNumber(), literalNumber())
	module := node("Block", constNode, node("ExpressionStatement", callExpr))
	facts := base()
	readBody := node("Block", node("ReturnStatement", binary("+", ident("a", 2), ident("offset", 4))))
	facts.Declarations[0].Body = &readBody
	facts.Declarations = append(facts.Declarations, frontend.Declaration{
		ID: 4, Kind: frontend.DeclConst, Name: "offset", Start: 30, Length: 6, Type: &number, Body: &initVal,
	})
	facts.Module = &module
	if findings := check(t, facts); len(findings) != 0 {
		t.Fatalf("函数内读取已初始化模块 const 应通过，实际 %v", codes(findings))
	}

	// TDZ：模块 const 的初始化调用了读取该 const 的函数。
	tdzInit := typed("CallExpression", frontend.KindNumber, ident("add", 1), literalNumber(), literalNumber())
	tdzFacts := base()
	tdzBody := node("Block", node("ReturnStatement", ident("offset", 4)))
	tdzFacts.Declarations[0].Body = &tdzBody
	tdzFacts.Declarations = append(tdzFacts.Declarations, frontend.Declaration{
		ID: 4, Kind: frontend.DeclConst, Name: "offset", Start: 30, Length: 6, Type: &number, Body: &tdzInit,
	})
	tdzModule := node("Block", constNode)
	tdzFacts.Module = &tdzModule
	wantCode(t, check(t, tdzFacts), "cap.const-tdz")

	// 合法：函数内读取跨模块导入的 const。
	crossFacts := base()
	crossFacts.ModulePath = "/tmp/t.ts"
	crossFacts.Imports = []frontend.Import{{Local: "K", Imported: "K", Module: "/tmp/cfg.ts", Start: 0, Length: 1}}
	kIdent := ident("K", 0)
	kIdent.Start = 40
	crossFacts.References = []frontend.Reference{{Name: "K", Start: 40, Length: 1, Target: 0, TargetModule: "/tmp/cfg.ts", TargetName: "K"}}
	crossBody := node("Block", node("ReturnStatement", binary("+", ident("a", 2), kIdent)))
	crossFacts.Declarations[0].Body = &crossBody
	if findings := check(t, crossFacts); len(findings) != 0 {
		t.Fatalf("函数内读取跨模块 const 应通过，实际 %v", codes(findings))
	}
}
