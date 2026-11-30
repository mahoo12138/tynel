package lower

import (
	"errors"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/merge"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/source"
)

func snapshot(t *testing.T) *source.Snapshot {
	t.Helper()
	s, err := source.New("/tmp/t.ts", []byte(strings.Repeat("x", 512)), source.DefaultLimits())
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

func literal(bits string) frontend.Node {
	n := typed("NumericLiteral", frontend.KindNumber)
	n.Bits = bits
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

func boolLiteral(v bool) frontend.Node {
	kind := "FalseKeyword"
	if v {
		kind = "TrueKeyword"
	}
	return typed(kind, frontend.KindBoolean)
}

func notNode(operand frontend.Node) frontend.Node {
	n := typed("PrefixUnaryExpression", frontend.KindBoolean, operand)
	n.Op = "!"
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

func shortNode(op string, left, right frontend.Node) frontend.Node {
	n := typed("BinaryExpression", frontend.KindBoolean, left, right)
	n.Op = op
	return n
}

func ternaryNode(cond, then, els frontend.Node) frontend.Node {
	return typed("ConditionalExpression", frontend.KindNumber, cond, then, els)
}

func consoleLog(arg frontend.Node) frontend.Node {
	access := typed("PropertyAccessExpression", frontend.KindVoid, ident("console", 0))
	access.Name = "log"
	return typed("CallExpression", frontend.KindVoid, access, arg)
}

// base 是一份完整可降低的事实：
//
//	function add(a, b) { return a + b; }
//	const answer = add(40, 2);
//	console.log(answer);
func base() *frontend.Facts {
	number := frontend.Type{Kind: frontend.KindNumber}
	addBody := node("Block", node("ReturnStatement", binary("+", ident("a", 2), ident("b", 3))))
	init := typed("CallExpression", frontend.KindNumber, ident("add", 1), literal("0x4044000000000000"), literal("0x4000000000000000"))
	constNode := node("Const")
	constNode.Decl = 4
	module := node("Block", constNode, node("ExpressionStatement", consoleLog(ident("answer", 4))))

	return &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		Module:        &module,
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "add", Start: 0, Length: 20, Result: &number, Parameters: []int{2, 3}, Body: &addBody},
			{ID: 2, Kind: frontend.DeclParameter, Name: "a", Start: 4, Length: 1, Type: &number},
			{ID: 3, Kind: frontend.DeclParameter, Name: "b", Start: 6, Length: 1, Type: &number},
			{ID: 4, Kind: frontend.DeclConst, Name: "answer", Start: 30, Length: 6, Type: &number, Body: &init},
		},
	}
}

func lowerFacts(t *testing.T, facts *frontend.Facts) *nir.Module {
	t.Helper()
	module, err := Lower(snapshot(t), facts)
	if err != nil {
		var d *diagnostic.Diagnostic
		if errors.As(err, &d) {
			t.Fatalf("降低失败：%v（详情：%s）", err, d.Detail)
		}
		t.Fatalf("降低失败：%v", err)
	}
	return module
}

func TestLowersAddProgram(t *testing.T) {
	module := lowerFacts(t, base())
	if module.Entry != "main" {
		t.Fatalf("入口应为 main，实际 %q", module.Entry)
	}
	if len(module.Functions) != 2 {
		t.Fatalf("应有 2 个函数，实际 %d", len(module.Functions))
	}
	add := module.Functions[0]
	if add.Name != "add" || add.Result != nir.TypeNumber || len(add.Params) != 2 {
		t.Fatalf("add 的形状不对：%+v", add)
	}
	if got := add.Body[0]; got.Op != nir.OpReturn || got.Value == nil || got.Value.Op != nir.OpBinary || got.Value.Operator != "+" {
		t.Fatalf("add 的函数体不对：%+v", got)
	}

	main := module.Functions[1]
	if main.Name != "main" || main.Result != nir.TypeVoid || len(main.Params) != 0 {
		t.Fatalf("main 的形状不对：%+v", main)
	}
	if len(module.Globals) != 1 || module.Globals[0].Name != "answer" || module.Globals[0].Type != nir.TypeNumber {
		t.Fatalf("应注册全局常量 answer：%+v", module.Globals)
	}
	if len(main.Body) != 3 {
		t.Fatalf("main 应有 3 条语句，实际 %d：%+v", len(main.Body), main.Body)
	}
	if set := main.Body[0]; set.Op != nir.OpSetGlobal || set.Name != "answer" || set.Value.Op != nir.OpCall {
		t.Fatalf("第一条应为 setGlobal answer = call add：%+v", set)
	}
	if print := main.Body[1]; print.Op != nir.OpPrint || print.Value.Op != nir.OpGlobal || print.Value.Name != "answer" {
		t.Fatalf("第二条应为 print global answer：%+v", print)
	}
	if ret := main.Body[2]; ret.Op != nir.OpReturn || ret.Value != nil {
		t.Fatalf("最后应为空 return：%+v", ret)
	}
}

func TestNegatedLiteralKeepsSignBit(t *testing.T) {
	// 只有模块体，没有函数：console.log(-0) 应当直接折成负零的位模式。
	neg := typed("PrefixUnaryExpression", frontend.KindNumber, literal("0x0000000000000000"))
	neg.Op = "-"
	module := node("Block", node("ExpressionStatement", consoleLog(neg)))
	facts := &frontend.Facts{
		SchemaVersion: 1, Session: "s", File: "/tmp/t.ts", Module: &module,
	}
	lowered := lowerFacts(t, facts)
	main := lowered.Functions[0]
	print := main.Body[0]
	if print.Value.Bits != "0x8000000000000000" {
		t.Fatalf("负零的位模式应为 0x8000000000000000，实际 %q", print.Value.Bits)
	}
}

// TestVoidFunctionAndDiscardedStatements 覆盖本节点新增的两种语句形状：
// void 函数正常结束（补一条空 return），以及求值后丢弃结果的表达式语句。
func TestVoidFunctionAndDiscardedStatements(t *testing.T) {
	number := frontend.Type{Kind: frontend.KindNumber}
	void := frontend.Type{Kind: frontend.KindVoid}
	body := node("Block", node("ExpressionStatement", consoleLog(ident("n", 2))))
	init := literal("0x4044000000000000")
	constNode := node("Const")
	constNode.Decl = 3
	module := node("Block",
		constNode,
		node("ExpressionStatement", typed("CallExpression", frontend.KindVoid, ident("announce", 1), literal("0x401c000000000000"))),
		node("ExpressionStatement", ident("answer", 3)),
	)
	facts := &frontend.Facts{
		SchemaVersion: 1, Session: "s", File: "/tmp/t.ts", Module: &module,
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "announce", Start: 0, Length: 30, Result: &void, Parameters: []int{2}, Body: &body},
			{ID: 2, Kind: frontend.DeclParameter, Name: "n", Start: 10, Length: 1, Type: &number},
			{ID: 3, Kind: frontend.DeclConst, Name: "answer", Start: 40, Length: 6, Type: &number, Body: &init},
		},
	}
	lowered := lowerFacts(t, facts)

	announce := lowered.Functions[0]
	if announce.Result != nir.TypeVoid || len(announce.Body) != 2 {
		t.Fatalf("announce 应为 void 且有两条语句：%+v", announce)
	}
	if got := announce.Body[0]; got.Op != nir.OpPrint || got.Value.Op != nir.OpParam || got.Value.Name != "n" {
		t.Fatalf("第一条应为 print param n：%+v", got)
	}
	if got := announce.Body[1]; got.Op != nir.OpReturn || got.Value != nil {
		t.Fatalf("void 函数结尾应补一条空 return：%+v", got)
	}

	main := lowered.Functions[1]
	if len(main.Body) != 4 {
		t.Fatalf("main 应有 4 条语句，实际 %d：%+v", len(main.Body), main.Body)
	}
	if got := main.Body[0]; got.Op != nir.OpSetGlobal || got.Name != "answer" {
		t.Fatalf("第一条应为 setGlobal answer：%+v", got)
	}
	if got := main.Body[1]; got.Op != nir.OpDiscard || got.Value.Op != nir.OpCall || got.Value.Function != "announce" {
		t.Fatalf("第二条应为 discard 调用 announce：%+v", got)
	}
	if got := main.Body[2]; got.Op != nir.OpDiscard || got.Value.Op != nir.OpGlobal || got.Value.Name != "answer" {
		t.Fatalf("第三条应为 discard 全局值 answer：%+v", got)
	}
}

func TestRejectsBadFacts(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*frontend.Facts)
		code   string
	}{
		{"二元运算操作数不是 number", func(f *frontend.Facts) {
			body := node("Block", node("ReturnStatement", typed("BinaryExpression", frontend.KindNumber, ident("a", 2), ident("b", 3))))
			body.Children[0].Children[0].Op = "+"
			body.Children[0].Children[0].Children[0].Type = &frontend.Type{Kind: frontend.KindString}
			f.Declarations[0].Body = &body
		}, "lower.bad-type"},
		{"二元运算缺操作数", func(f *frontend.Facts) {
			body := node("Block", node("ReturnStatement", typed("BinaryExpression", frontend.KindNumber, ident("a", 2))))
			body.Children[0].Children[0].Op = "+"
			f.Declarations[0].Body = &body
		}, "lower.bad-arity"},
		{"引用不存在的声明", func(f *frontend.Facts) {
			body := node("Block", node("ReturnStatement", ident("ghost", 0)))
			f.Declarations[0].Body = &body
		}, "lower.unknown-name"},
		{"用户函数占用入口名", func(f *frontend.Facts) {
			f.Declarations[0].Name = "main"
		}, "lower.entry-conflict"},
		{"调用实参个数不符", func(f *frontend.Facts) {
			init := typed("CallExpression", frontend.KindNumber, ident("add", 1), literal("0x4044000000000000"))
			f.Declarations[3].Body = &init
		}, "lower.bad-arity"},
		{"函数体不以 return 结束", func(f *frontend.Facts) {
			body := node("Block")
			f.Declarations[0].Body = &body
		}, "lower.missing-return"},
		{"number 函数里 return 不带值", func(f *frontend.Facts) {
			body := node("Block", node("ReturnStatement"))
			f.Declarations[0].Body = &body
		}, "lower.missing-value"},
		{"void 函数里 return 带值", func(f *frontend.Facts) {
			void := frontend.Type{Kind: frontend.KindVoid}
			f.Declarations[0].Result = &void
			body := node("Block", node("ReturnStatement", binary("+", ident("a", 2), ident("b", 3))))
			f.Declarations[0].Body = &body
		}, "lower.void-value"},
		{"参数类型不是 number", func(f *frontend.Facts) {
			f.Declarations[1].Type = &frontend.Type{Kind: frontend.KindString}
		}, "lower.bad-type"},
		{"函数返回类型不是 number 或 void", func(f *frontend.Facts) {
			f.Declarations[0].Result = &frontend.Type{Kind: frontend.KindString}
		}, "lower.bad-type"},
		{"一元负号作用在非 number 参数上", func(f *frontend.Facts) {
			f.Declarations[1].Type = &frontend.Type{Kind: frontend.KindBoolean}
			neg := typed("PrefixUnaryExpression", frontend.KindNumber, boolIdent("a", 2))
			neg.Op = "-"
			body := node("Block", node("ReturnStatement", neg))
			f.Declarations[0].Body = &body
		}, "lower.bad-type"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			facts := base()
			c.mutate(facts)
			module, err := Lower(snapshot(t), facts)
			if err == nil {
				t.Fatal("应被拒绝")
			}
			if module != nil {
				t.Fatal("失败时不应返回模块")
			}
			var d *diagnostic.Diagnostic
			if !errors.As(err, &d) || d.Code != c.code {
				t.Fatalf("错误码应为 %s，实际 %v", c.code, err)
			}
			if d.Category != diagnostic.Internal {
				t.Fatalf("降低失败属于内部故障，实际 %v", d.Category)
			}
		})
	}
}

func TestRejectsDeepExpression(t *testing.T) {
	// 校验先拦：150 层超过事实的 100 层预算。
	expr := literal("0x0000000000000000")
	for i := 0; i < 150; i++ {
		expr = binary("+", expr, literal("0x0000000000000000"))
	}
	body := node("Block", node("ReturnStatement", expr))
	facts := base()
	facts.Declarations[0].Body = &body

	module, err := Lower(snapshot(t), facts)
	if err == nil {
		t.Fatal("过深的表达式应被拒绝")
	}
	if module != nil {
		t.Fatal("失败时不应返回模块")
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "facts.body-too-deep" {
		t.Fatalf("应报 facts.body-too-deep，实际 %v", err)
	}
}

// booleanFacts 对应：
//
//	function invert(value: boolean): boolean { return !value; }
//	const flag: boolean = false;
//	console.log(invert(flag));
func booleanFacts() *frontend.Facts {
	boolean := frontend.Type{Kind: frontend.KindBoolean}
	invertBody := node("Block", node("ReturnStatement", notNode(boolIdent("value", 2))))
	init := typed("CallExpression", frontend.KindBoolean, ident("invert", 1), boolIdent("flag", 3))
	constNode := node("Const")
	constNode.Decl = 3
	module := node("Block", constNode, node("ExpressionStatement", consoleLog(init)))

	return &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		Module:        &module,
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "invert", Start: 0, Length: 20, Result: &boolean, Parameters: []int{2}, Body: &invertBody},
			{ID: 2, Kind: frontend.DeclParameter, Name: "value", Start: 4, Length: 5, Type: &boolean},
			{ID: 3, Kind: frontend.DeclConst, Name: "flag", Start: 30, Length: 4, Type: &boolean, Body: boolNode(false)},
		},
	}
}

func boolNode(v bool) *frontend.Node {
	n := boolLiteral(v)
	return &n
}

func TestLowersBooleanProgram(t *testing.T) {
	module := lowerFacts(t, booleanFacts())
	invert := module.Functions[0]
	if invert.Result != nir.TypeBool || len(invert.Params) != 1 || invert.Params[0].Type != nir.TypeBool {
		t.Fatalf("invert 的签名不对：%+v", invert)
	}
	if got := invert.Body[0].Value; got == nil || got.Op != nir.OpNot || got.Operand == nil || got.Operand.Op != nir.OpParam {
		t.Fatalf("invert 的函数体应是 not(param)：%+v", got)
	}

	main := module.Functions[1]
	if len(main.Body) != 3 {
		t.Fatalf("main 应有 3 条语句，实际 %d：%+v", len(main.Body), main.Body)
	}
	set := main.Body[0]
	if set.Op != nir.OpSetGlobal || set.Name != "flag" || set.Value == nil || set.Value.Op != nir.OpBool {
		t.Fatalf("第一条应是 setGlobal flag = false：%+v", set)
	}
	value, ok := set.Value.BoolValue()
	if !ok || value {
		t.Fatalf("第一条应是 setGlobal flag = false：%+v", set)
	}
	print := main.Body[1]
	if print.Op != nir.OpPrint || print.Value == nil || print.Value.Op != nir.OpCall {
		t.Fatalf("第二条应是 print invert(flag)：%+v", print)
	}
	if arg := print.Value.Args[0]; arg.Op != nir.OpGlobal || arg.Name != "flag" {
		t.Fatalf("invert 的实参应是 global flag：%+v", arg)
	}
}

func TestRejectsBooleanMismatches(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*frontend.Facts)
		code   string
	}{
		{
			name: "bool 函数返回 number",
			mutate: func(f *frontend.Facts) {
				body := node("Block", node("ReturnStatement", literal("0x3ff0000000000000")))
				f.Declarations[0].Body = &body
			},
			code: "lower.bad-type",
		},
		{
			name: "! 作用在 number 上",
			mutate: func(f *frontend.Facts) {
				body := node("Block", node("ReturnStatement", notNode(ident("value", 2))))
				f.Declarations[0].Body = &body
				f.Declarations[1].Type = &frontend.Type{Kind: frontend.KindNumber}
			},
			code: "lower.bad-type",
		},
		{
			name: "boolean 常量用 number 初始化",
			mutate: func(f *frontend.Facts) {
				n := literal("0x3ff0000000000000")
				f.Declarations[2].Body = &n
			},
			code: "lower.bad-type",
		},
		{
			name: "boolean 参数收到 number",
			mutate: func(f *frontend.Facts) {
				module := *f.Module
				console := module.Children[1].Children[0]
				invert := console.Children[1]
				invert.Children[1] = literal("0x3ff0000000000000")
				f.Module = &module
			},
			code: "lower.bad-type",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			facts := booleanFacts()
			c.mutate(facts)
			module, err := Lower(snapshot(t), facts)
			if err == nil {
				t.Fatal("应被拒绝")
			}
			if module != nil {
				t.Fatal("失败时不应返回模块")
			}
			var d *diagnostic.Diagnostic
			if !errors.As(err, &d) || d.Code != c.code {
				t.Fatalf("错误码应为 %s，实际 %v", c.code, err)
			}
			if d.Category != diagnostic.Internal {
				t.Fatalf("降低失败属于内部故障，实际 %v", d.Category)
			}
		})
	}
}

// compareFacts 对应：
//
//	function mark(n: number): number { console.log(n); return n; }
//	console.log(mark(1) < mark(2));
//	console.log(1 === 1);
//	console.log(true !== false);
func compareFacts() *frontend.Facts {
	number := frontend.Type{Kind: frontend.KindNumber}
	markBody := node("Block",
		node("ExpressionStatement", consoleLog(ident("n", 2))),
		node("ReturnStatement", ident("n", 2)),
	)
	mark := func(v string) frontend.Node {
		return typed("CallExpression", frontend.KindNumber, ident("mark", 1), literal(v))
	}
	module := node("Block",
		node("ExpressionStatement", consoleLog(compareNode("<", mark("0x3ff0000000000000"), mark("0x4000000000000000")))),
		node("ExpressionStatement", consoleLog(compareNode("===", literal("0x3ff0000000000000"), literal("0x3ff0000000000000")))),
		node("ExpressionStatement", consoleLog(compareNode("!==", boolLiteral(true), boolLiteral(false)))),
	)
	return &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		Module:        &module,
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "mark", Start: 0, Length: 20, Result: &number, Parameters: []int{2}, Body: &markBody},
			{ID: 2, Kind: frontend.DeclParameter, Name: "n", Start: 4, Length: 1, Type: &number},
		},
	}
}

func TestLowersComparisonProgram(t *testing.T) {
	module := lowerFacts(t, compareFacts())
	main := module.Functions[1]
	if main.Name != "main" || len(main.Body) != 4 {
		t.Fatalf("main 的形状不对：%+v", main)
	}
	first := main.Body[0]
	if first.Op != nir.OpPrint || first.Value == nil || first.Value.Op != nir.OpCompare || first.Value.Operator != "<" {
		t.Fatalf("第一条应是 print(mark(1) < mark(2))：%+v", first)
	}
	if first.Value.Left == nil || first.Value.Left.Op != nir.OpCall || first.Value.Right == nil || first.Value.Right.Op != nir.OpCall {
		t.Fatalf("比较两侧应保留两个调用：%+v", first.Value)
	}
	if got := main.Body[1].Value; got == nil || got.Op != nir.OpCompare || got.Operator != "===" {
		t.Fatalf("第二条应是 number 的严格相等：%+v", got)
	}
	if got := main.Body[2].Value; got == nil || got.Op != nir.OpCompare || got.Operator != "!==" {
		t.Fatalf("第三条应是 boolean 的严格不等：%+v", got)
	}
}

// returnFacts 对应：
//
//	function pick(flag: boolean): number {
//	  if (flag) { return 1; } else { return 2; }
//	}
//	console.log(pick(true));
func returnFacts() *frontend.Facts {
	number := frontend.Type{Kind: frontend.KindNumber}
	boolean := frontend.Type{Kind: frontend.KindBoolean}
	body := node("Block", node("IfStatement", boolIdent("flag", 2),
		node("Block", node("ReturnStatement", literal("0x3ff0000000000000"))),
		node("Block", node("ReturnStatement", literal("0x4000000000000000"))),
	))
	call := typed("CallExpression", frontend.KindNumber, ident("pick", 1), boolLiteral(true))
	module := node("Block", node("ExpressionStatement", consoleLog(call)))
	return &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		Module:        &module,
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "pick", Start: 0, Length: 20, Result: &number, Parameters: []int{2}, Body: &body},
			{ID: 2, Kind: frontend.DeclParameter, Name: "flag", Start: 4, Length: 4, Type: &boolean},
		},
	}
}

func TestLowersCompleteReturnPaths(t *testing.T) {
	module := lowerFacts(t, returnFacts())
	pick := module.Functions[0]
	if len(pick.Body) != 1 || pick.Body[0].Op != nir.OpIf {
		t.Fatalf("pick 的函数体应只有一条 if：%+v", pick.Body)
	}
	if !nir.BlockReturns(pick.Body) {
		t.Fatal("两臂都返回的函数体应覆盖所有路径")
	}

	// 缺 else：降低按 if 的位置报 lower.missing-return。
	facts := returnFacts()
	ifNode := &facts.Declarations[0].Body.Children[0]
	ifNode.Children = ifNode.Children[:2]
	bad, err := Lower(snapshot(t), facts)
	if err == nil || bad != nil {
		t.Fatal("缺 else 的有值函数应被拒绝")
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "lower.missing-return" {
		t.Fatalf("应报 lower.missing-return，实际 %v", err)
	}
	if d.Line != 1 || d.Column != 11 {
		t.Fatalf("错误位置应指向 if（1:11），实际 %d:%d", d.Line, d.Column)
	}

	// 单臂提前返回，后面补一个 return。
	facts = returnFacts()
	facts.Declarations[0].Body.Children = []frontend.Node{
		node("IfStatement", boolIdent("flag", 2),
			node("Block", node("ReturnStatement", literal("0x3ff0000000000000"))),
		),
		node("ReturnStatement", literal("0x4000000000000000")),
	}
	module = lowerFacts(t, facts)
	if !nir.BlockReturns(module.Functions[0].Body) {
		t.Fatal("提前返回后补 return 应覆盖所有路径")
	}
}

func TestLowersVoidImplicitReturn(t *testing.T) {
	facts := returnFacts()
	voidType := frontend.Type{Kind: frontend.KindVoid}
	facts.Declarations[0].Result = &voidType
	facts.Module = nil
	// void 函数只留 if 的单臂，走到末尾是正常结束。
	facts.Declarations[0].Body.Children = []frontend.Node{
		node("IfStatement", boolIdent("flag", 2),
			node("Block", node("ExpressionStatement", consoleLog(literal("0x3ff0000000000000")))),
		),
	}
	module := lowerFacts(t, facts)
	body := module.Functions[0].Body
	if len(body) != 2 || body[1].Op != nir.OpReturn {
		t.Fatalf("void 函数末尾应补一条 return：%+v", body)
	}
}

// shortFacts 对应：
//
//	function mark(n: number, value: boolean): boolean { console.log(n); return value; }
//	console.log(mark(1, false) && mark(2, true));
//	const a: boolean = mark(3, true) || mark(4, false);
//	console.log(a);
func shortFacts() *frontend.Facts {
	number := frontend.Type{Kind: frontend.KindNumber}
	boolean := frontend.Type{Kind: frontend.KindBoolean}
	markBody := node("Block",
		node("ExpressionStatement", consoleLog(ident("n", 2))),
		node("ReturnStatement", boolIdent("value", 3)),
	)
	mark := func(bits string, v bool) frontend.Node {
		return typed("CallExpression", frontend.KindBoolean, ident("mark", 1), literal(bits), boolLiteral(v))
	}
	constNode := node("Const")
	constNode.Decl = 4
	module := node("Block",
		node("ExpressionStatement", consoleLog(shortNode("&&", mark("0x3ff0000000000000", false), mark("0x4000000000000000", true)))),
		constNode,
		node("ExpressionStatement", consoleLog(boolIdent("a", 4))),
	)
	init := shortNode("||", mark("0x4008000000000000", true), mark("0x4010000000000000", false))
	return &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		Module:        &module,
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "mark", Start: 0, Length: 20, Result: &boolean, Parameters: []int{2, 3}, Body: &markBody},
			{ID: 2, Kind: frontend.DeclParameter, Name: "n", Start: 4, Length: 1, Type: &number},
			{ID: 3, Kind: frontend.DeclParameter, Name: "value", Start: 6, Length: 5, Type: &boolean},
			{ID: 4, Kind: frontend.DeclConst, Name: "a", Start: 30, Length: 1, Type: &boolean, Body: &init},
		},
	}
}

func TestLowersShortCircuit(t *testing.T) {
	module := lowerFacts(t, shortFacts())
	main := module.Functions[1]
	if main.Name != "main" || len(main.Body) != 6 {
		t.Fatalf("main 的形状不对：%+v", main)
	}
	if got := main.Body[0]; got.Op != nir.OpShort || got.Operator != "&&" || got.Name == "" {
		t.Fatalf("第一条应是 && 的 short：%+v", got)
	}
	if got := main.Body[1]; got.Op != nir.OpPrint || got.Value == nil || got.Value.Op != nir.OpLocal {
		t.Fatalf("第二条应打印短路结果：%+v", got)
	}
	if got := main.Body[2]; got.Op != nir.OpShort || got.Operator != "||" {
		t.Fatalf("第三条应是 || 的 short：%+v", got)
	}
	if got := main.Body[3]; got.Op != nir.OpSetGlobal || got.Name != "a" {
		t.Fatalf("第四条应绑定全局 const a：%+v", got)
	}
}

func TestRejectsShortMismatch(t *testing.T) {
	facts := shortFacts()
	init := facts.Declarations[3].Body
	init.Children[0] = literal("0x3ff0000000000000")
	module, err := Lower(snapshot(t), facts)
	if err == nil || module != nil {
		t.Fatal("短路左侧为 number 时应被拒绝")
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "lower.bad-type" {
		t.Fatalf("应报 lower.bad-type，实际 %v", err)
	}
}

// ternaryFacts 对应：
//
//	function pick(n: number, value: number): number { console.log(n); return value; }
//	console.log(true ? pick(1, 10) : pick(2, 20));
func ternaryFacts() *frontend.Facts {
	number := frontend.Type{Kind: frontend.KindNumber}
	body := node("Block",
		node("ExpressionStatement", consoleLog(ident("n", 2))),
		node("ReturnStatement", ident("value", 3)),
	)
	module := node("Block",
		node("ExpressionStatement", consoleLog(
			ternaryNode(boolLiteral(true),
				typed("CallExpression", frontend.KindNumber, ident("pick", 1), literal("0x3ff0000000000000"), literal("0x4024000000000000")),
				typed("CallExpression", frontend.KindNumber, ident("pick", 1), literal("0x4000000000000000"), literal("0x4034000000000000")),
			),
		)),
	)
	return &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		Module:        &module,
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "pick", Start: 0, Length: 20, Result: &number, Parameters: []int{2, 3}, Body: &body},
			{ID: 2, Kind: frontend.DeclParameter, Name: "n", Start: 4, Length: 1, Type: &number},
			{ID: 3, Kind: frontend.DeclParameter, Name: "value", Start: 6, Length: 5, Type: &number},
		},
	}
}

func TestLowersSelect(t *testing.T) {
	module := lowerFacts(t, ternaryFacts())
	main := module.Functions[1]
	if len(main.Body) != 3 {
		t.Fatalf("main 的形状不对：%+v", main)
	}
	got := main.Body[0]
	if got.Op != nir.OpSelect || got.Type != nir.TypeNumber || got.Name == "" {
		t.Fatalf("第一条应是 number 的 select：%+v", got)
	}
	if got.ThenValue == nil || got.ThenValue.Op != nir.OpCall {
		t.Fatalf("thenValue 应是调用：%+v", got.ThenValue)
	}
	if got.ElseValue == nil || got.ElseValue.Op != nir.OpCall {
		t.Fatalf("elseValue 应是调用：%+v", got.ElseValue)
	}
	if main.Body[1].Op != nir.OpPrint || main.Body[1].Value == nil || main.Body[1].Value.Op != nir.OpLocal {
		t.Fatalf("第二条应打印 select 结果：%+v", main.Body[1])
	}
}

func TestRejectsSelectMismatch(t *testing.T) {
	facts := ternaryFacts()
	init := facts.Module.Children[0].Children[0].Children[1]
	init.Children[1] = boolLiteral(true)
	module, err := Lower(snapshot(t), facts)
	if err == nil || module != nil {
		t.Fatal("三元式分支类型不同应被拒绝")
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "lower.bad-type" {
		t.Fatalf("应报 lower.bad-type，实际 %v", err)
	}
}

// pairOrderFacts 对应：
//
//	function mark(n: number): number { console.log(n); return n; }
//	function identity(n: number): number { console.log(10); return n; }
//	console.log(identity(true ? mark(1) : mark(2)) + (true ? mark(3) : mark(4)));
//	console.log(identity(true ? mark(5) : mark(6)) < (true ? mark(7) : mark(8)));
//
// 两侧都带准备语句：左侧是实参为三元式的调用，右侧是三元式。左侧的最终
// 调用有副作用，必须在右侧准备之前算出来，顺序才是 TypeScript 的语义。
func pairOrderFacts() *frontend.Facts {
	number := frontend.Type{Kind: frontend.KindNumber}
	markBody := node("Block",
		node("ExpressionStatement", consoleLog(ident("n", 2))),
		node("ReturnStatement", ident("n", 2)),
	)
	identityBody := node("Block",
		node("ExpressionStatement", consoleLog(literal("0x4024000000000000"))),
		node("ReturnStatement", ident("n", 4)),
	)
	mark := func(bits string) frontend.Node {
		return typed("CallExpression", frontend.KindNumber, ident("mark", 1), literal(bits))
	}
	ternary := func(a, b string) frontend.Node {
		return ternaryNode(boolLiteral(true), mark(a), mark(b))
	}
	identity := func(arg frontend.Node) frontend.Node {
		return typed("CallExpression", frontend.KindNumber, ident("identity", 3), arg)
	}
	module := node("Block",
		node("ExpressionStatement", consoleLog(
			binary("+", identity(ternary("0x3ff0000000000000", "0x4000000000000000")),
				ternary("0x4008000000000000", "0x4010000000000000")))),
		node("ExpressionStatement", consoleLog(
			compareNode("<", identity(ternary("0x4014000000000000", "0x4018000000000000")),
				ternary("0x401c000000000000", "0x4020000000000000")))),
	)
	return &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s",
		File:          "/tmp/t.ts",
		Module:        &module,
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "mark", Start: 0, Length: 20, Result: &number, Parameters: []int{2}, Body: &markBody},
			{ID: 2, Kind: frontend.DeclParameter, Name: "n", Start: 4, Length: 1, Type: &number},
			{ID: 3, Kind: frontend.DeclFunction, Name: "identity", Start: 30, Length: 20, Result: &number, Parameters: []int{4}, Body: &identityBody},
			{ID: 4, Kind: frontend.DeclParameter, Name: "n", Start: 34, Length: 1, Type: &number},
		},
	}
}

// TestMaterializesLeftBeforeRightPrelude 锁住两侧都有准备语句时的求值顺序。
// 左侧最终调用必须物化成 let，且它排在右侧 select 之前；否则调用会推迟到
// 整个二元表达式求值时，跑到右侧副作用的后面。加法和比较走同一条路径。
func TestMaterializesLeftBeforeRightPrelude(t *testing.T) {
	module := lowerFacts(t, pairOrderFacts())
	main := module.Functions[len(module.Functions)-1]
	if main.Name != EntryName {
		t.Fatalf("最后一个函数应为 %s，实际 %q", EntryName, main.Name)
	}
	cases := []struct {
		name     string
		exprOp   string
		operator string
	}{
		{"加法", nir.OpBinary, "+"},
		{"比较", nir.OpCompare, "<"},
	}

	start := 0
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			idx := start
			for idx < len(main.Body) && main.Body[idx].Op != nir.OpPrint {
				idx++
			}
			if idx == len(main.Body) {
				t.Fatalf("没有找到 %s 的 print：%+v", c.name, main.Body)
			}
			print := main.Body[idx]
			if print.Value == nil || print.Value.Op != c.exprOp || print.Value.Operator != c.operator {
				t.Fatalf("%s 的 print 形状不对：%+v", c.name, print)
			}
			pre := main.Body[start:idx]
			start = idx + 1

			// 左侧实参三元式 → 实参物化 → 左侧最终调用物化 → 右侧三元式。
			if len(pre) != 4 {
				t.Fatalf("期望 4 条准备语句，实际 %d：%+v", len(pre), pre)
			}
			if pre[0].Op != nir.OpSelect || pre[1].Op != nir.OpLet || pre[3].Op != nir.OpSelect {
				t.Fatalf("准备语句的顺序不对：%+v", pre)
			}
			bound := pre[2]
			if bound.Op != nir.OpLet || bound.Value == nil || bound.Value.Op != nir.OpCall || bound.Value.Function != "identity" {
				t.Fatalf("左侧最终调用应在右侧 select 之前物化：%+v", pre)
			}
			if print.Value.Left == nil || print.Value.Left.Op != nir.OpLocal || print.Value.Left.Name != bound.Name {
				t.Fatalf("左操作数应读取物化结果 %q，实际 %+v", bound.Name, print.Value.Left)
			}
			if print.Value.Right == nil || print.Value.Right.Op != nir.OpLocal || print.Value.Right.Name != pre[3].Name {
				t.Fatalf("右操作数应读取右侧 select 的结果 %q，实际 %+v", pre[3].Name, print.Value.Right)
			}
		})
	}
}

func TestRejectsComparisonMismatches(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*frontend.Facts)
	}{
		{
			name: "有序比较收到 boolean",
			mutate: func(f *frontend.Facts) {
				cmp := f.Module.Children[0].Children[0].Children[1]
				cmp.Children[0] = boolLiteral(true)
			},
		},
		{
			name: "严格相等两侧类型不同",
			mutate: func(f *frontend.Facts) {
				cmp := f.Module.Children[1].Children[0].Children[1]
				cmp.Children[0] = boolLiteral(true)
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			facts := compareFacts()
			c.mutate(facts)
			module, err := Lower(snapshot(t), facts)
			if err == nil {
				t.Fatal("应被拒绝")
			}
			if module != nil {
				t.Fatal("失败时不应返回模块")
			}
			var d *diagnostic.Diagnostic
			if !errors.As(err, &d) || d.Code != "lower.bad-type" {
				t.Fatalf("错误码应为 lower.bad-type，实际 %v", err)
			}
		})
	}
}

// tempFacts 构造 function f(flag: boolean): boolean { body }，模块体打印
// f(true)。extra 是 body 或模块体引用的额外声明。
func tempFacts(body frontend.Node, extra ...frontend.Declaration) *frontend.Facts {
	boolean := frontend.Type{Kind: frontend.KindBoolean}
	fn := frontend.Declaration{ID: 1, Kind: frontend.DeclFunction, Name: "f", Start: 0, Length: 60, Result: &boolean, Parameters: []int{2}, Body: &body}
	param := frontend.Declaration{ID: 2, Kind: frontend.DeclParameter, Name: "flag", Start: 4, Length: 4, Type: &boolean}
	call := typed("CallExpression", frontend.KindBoolean, ident("f", 1), boolLiteral(true))
	module := node("Block", node("ExpressionStatement", consoleLog(call)))
	return &frontend.Facts{
		SchemaVersion: 1, Session: "s", File: "/tmp/t.ts", Module: &module,
		Declarations: append([]frontend.Declaration{fn, param}, extra...),
	}
}

// boolLocal 返回一个布尔局部 const 的声明和它的 VariableStatement 骨架。
func boolLocal(id int, name string, init frontend.Node) (frontend.Declaration, frontend.Node) {
	boolean := frontend.Type{Kind: frontend.KindBoolean}
	decl := frontend.Declaration{ID: id, Kind: frontend.DeclLocal, Name: name, Start: 20, Length: 12, Type: &boolean}
	stmt := node("VariableDeclaration", init)
	stmt.Decl = id
	return decl, node("VariableStatement", node("VariableDeclarationList", stmt))
}

func boolTernary(cond, then, els frontend.Node) frontend.Node {
	return typed("ConditionalExpression", frontend.KindBoolean, cond, then, els)
}

// collectTempNames 收集降低器生成的临时名（_tmp_ 前缀且不是用户声明名），
// 递归进入 if、while、short 右侧与 select 分支。
func collectTempNames(stmts []nir.Stmt, user map[string]bool, out *[]string) {
	for i := range stmts {
		s := &stmts[i]
		if (s.Op == nir.OpLet || s.Op == nir.OpShort || s.Op == nir.OpSelect) && strings.HasPrefix(s.Name, "_tmp_") && !user[s.Name] {
			*out = append(*out, s.Name)
		}
		collectTempNames(s.Then, user, out)
		collectTempNames(s.Else, user, out)
		collectTempNames(s.Right, user, out)
		collectTempNames(s.CondPre, user, out)
		collectTempNames(s.Body, user, out)
	}
}

// TestTempNamesAvoidUserNames 锁住临时名分配器：_tmp_1 是合法的用户标识符，
// 参数、局部值（先声明或后声明）、模块常量和嵌套块里的同名值都不能与临时名
// 冲突；连续生成的临时名之间也不能重名。旧实现固定从 _tmp_1 递增，这些用例
// 都会撞上 nir.duplicate-name，被包装成 lower.invalid-output 内部故障。
func TestTempNamesAvoidUserNames(t *testing.T) {
	cases := []struct {
		name      string
		facts     func() *frontend.Facts
		wantTemps int
	}{
		{
			name: "参数名占用 _tmp_1",
			facts: func() *frontend.Facts {
				body := node("Block", node("ReturnStatement", shortNode("&&", boolIdent("_tmp_1", 2), boolLiteral(true))))
				f := tempFacts(body)
				f.Declarations[1].Name = "_tmp_1"
				return f
			},
			wantTemps: 1,
		},
		{
			name: "局部值先于临时值声明",
			facts: func() *frontend.Facts {
				decl, stmt := boolLocal(3, "_tmp_1", boolLiteral(true))
				body := node("Block", stmt, node("ReturnStatement", shortNode("&&", boolIdent("flag", 2), boolIdent("_tmp_1", 3))))
				return tempFacts(body, decl)
			},
			wantTemps: 1,
		},
		{
			name: "局部值后于临时值声明",
			facts: func() *frontend.Facts {
				after, afterStmt := boolLocal(3, "_tmp_1", boolLiteral(true))
				y, yStmt := boolLocal(4, "y", shortNode("&&", boolIdent("flag", 2), boolLiteral(true)))
				body := node("Block", yStmt, afterStmt, node("ReturnStatement", boolIdent("y", 4)))
				return tempFacts(body, after, y)
			},
			wantTemps: 1,
		},
		{
			name: "连续短路与三元避开多个占用名",
			facts: func() *frontend.Facts {
				d1, s1 := boolLocal(3, "_tmp_1", boolLiteral(true))
				d2, s2 := boolLocal(4, "_tmp_2", boolLiteral(true))
				da, sa := boolLocal(5, "a", shortNode("&&", boolIdent("flag", 2), boolLiteral(true)))
				db, sb := boolLocal(6, "b", boolTernary(boolIdent("flag", 2), boolLiteral(true), boolLiteral(false)))
				body := node("Block", s1, s2, sa, sb,
					node("ReturnStatement", shortNode("||", boolIdent("a", 5), boolIdent("b", 6))))
				return tempFacts(body, d1, d2, da, db)
			},
			wantTemps: 3,
		},
		{
			name: "嵌套块局部占用后续序号",
			facts: func() *frontend.Facts {
				da, sa := boolLocal(3, "a", shortNode("&&", boolIdent("flag", 2), boolLiteral(true)))
				d4, s4 := boolLocal(4, "_tmp_2", boolLiteral(true))
				thenBlock := node("Block", s4, node("ReturnStatement", shortNode("&&", boolIdent("_tmp_2", 4), boolIdent("flag", 2))))
				elseBlock := node("Block", node("ReturnStatement", boolIdent("a", 3)))
				body := node("Block", sa, node("IfStatement", boolIdent("flag", 2), thenBlock, elseBlock))
				return tempFacts(body, da, d4)
			},
			wantTemps: 2,
		},
		{
			name: "模块常量占用 _tmp_1",
			facts: func() *frontend.Facts {
				boolean := frontend.Type{Kind: frontend.KindBoolean}
				init := boolLiteral(true)
				decl := frontend.Declaration{ID: 3, Kind: frontend.DeclConst, Name: "_tmp_1", Start: 0, Length: 20, Type: &boolean, Body: &init}
				constNode := node("Const")
				constNode.Decl = 3
				module := node("Block", constNode,
					node("ExpressionStatement", consoleLog(shortNode("&&", boolLiteral(true), boolLiteral(false)))))
				f := tempFacts(node("Block", node("ReturnStatement", boolLiteral(true))), decl)
				f.Module = &module
				return f
			},
			wantTemps: 1,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			facts := c.facts()
			module := lowerFacts(t, facts)
			user := map[string]bool{}
			for _, d := range facts.Declarations {
				user[d.Name] = true
			}
			var temps []string
			for i := range module.Functions {
				collectTempNames(module.Functions[i].Body, user, &temps)
			}
			if len(temps) != c.wantTemps {
				t.Fatalf("应生成 %d 个临时值，实际 %d：%v", c.wantTemps, len(temps), temps)
			}
			seen := map[string]bool{}
			for _, name := range temps {
				if user[name] {
					t.Fatalf("临时名 %q 与用户声明冲突", name)
				}
				if seen[name] {
					t.Fatalf("临时名 %q 重复", name)
				}
				seen[name] = true
			}
		})
	}
}

// TestMergedConstInitializedOnce 锁住跨模块导出 const 的运行时存储：依赖模块
// 的初始化表达式只求值一次，入口读取的是已经算好的局部值，而不是重新展开
// 初始化表达式。旧实现把每个模块体降成独立的 __init$N，入口读不到依赖的
// 常量存储，会重新降低 decl.Body，带副作用的初始化函数因此被执行两次。
func TestMergedConstInitializedOnce(t *testing.T) {
	number := frontend.Type{Kind: frontend.KindNumber}

	// dep.ts：function init(): number { return 41; } export const value = init();
	initBody := node("Block", node("ReturnStatement", literal("0x4044800000000000")))
	initCall := typed("CallExpression", frontend.KindNumber, ident("init", 1))
	constNode := node("Const")
	constNode.Decl = 2
	depModule := node("Block", constNode)
	dep := &frontend.Facts{
		SchemaVersion: 1, Session: "dep", File: "dep.ts", ModulePath: "dep.ts",
		Module: &depModule,
		Declarations: []frontend.Declaration{
			{ID: 1, Module: "dep.ts", Kind: frontend.DeclFunction, Name: "init", Start: 0, Length: 20, Result: &number, Body: &initBody},
			{ID: 2, Module: "dep.ts", Kind: frontend.DeclConst, Name: "value", Start: 30, Length: 20, Type: &number, Body: &initCall},
		},
		Exports: []frontend.Export{{Name: "value", ID: 2, Start: 30, Length: 20}},
		Calls:   []frontend.Call{{Start: 10, Length: 6, Callee: 1, Result: number}},
	}

	// main.ts：import { value } from "./dep.ts"; value;（丢弃结果，读取常量）
	valueIdent := ident("value", 0)
	mainModule := node("Block", node("ExpressionStatement", valueIdent))
	main := &frontend.Facts{
		SchemaVersion: 1, Session: "main", File: "main.ts", ModulePath: "main.ts",
		Module:       &mainModule,
		Imports:      []frontend.Import{{Local: "value", Imported: "value", Module: "dep.ts", Start: 0, Length: 1}},
		Dependencies: []frontend.Dependency{{Module: "dep.ts", Start: 0, Length: 1}},
		References:   []frontend.Reference{{Name: "value", Start: 10, Length: 5, TargetModule: "dep.ts", TargetName: "value"}},
	}

	merged, err := merge.Build([]merge.Unit{
		{Snapshot: snapshot(t), Facts: main},
		{Snapshot: snapshot(t), Facts: dep},
	}, []string{"dep.ts", "main.ts"})
	if err != nil {
		t.Fatalf("合并失败：%v", err)
	}
	module, err := LowerMerged(merged.Facts, merged.Snapshots, merged.Bodies, []string{"dep.ts", "main.ts"})
	if err != nil {
		t.Fatalf("合并降低失败：%v", err)
	}

	var initFn *nir.Function
	for i := range module.Functions {
		if module.Functions[i].Name == mergedInitName {
			initFn = &module.Functions[i]
		}
	}
	if initFn == nil {
		t.Fatalf("缺少共享初始化函数 %s：%+v", mergedInitName, module.Functions)
	}

	// 初始化函数里对 init 的调用只能有一次（依赖模块求值 value 时）。
	calls := 0
	var discard *nir.Stmt
	for i := range initFn.Body {
		s := &initFn.Body[i]
		if s.Op == nir.OpDiscard {
			discard = s
		}
		countInitCalls(s, &calls)
	}
	if calls != 1 {
		t.Fatalf("初始化函数里 init 应只调用一次，实际 %d 次：%+v", calls, initFn.Body)
	}
	if discard == nil || discard.Value == nil || discard.Value.Op != nir.OpGlobal {
		t.Fatalf("入口读取常量应是 global 读已存储的值，而不是重新求值：%+v", discard)
	}
}

// countInitCalls 递归统计语句里对初始化函数（名字含 $init）的调用次数。
func countInitCalls(s *nir.Stmt, calls *int) {
	if s.Value != nil {
		countInitCallsExpr(s.Value, calls)
	}
	for i := range s.Then {
		countInitCalls(&s.Then[i], calls)
	}
	for i := range s.Else {
		countInitCalls(&s.Else[i], calls)
	}
	for i := range s.Right {
		countInitCalls(&s.Right[i], calls)
	}
	for i := range s.Body {
		countInitCalls(&s.Body[i], calls)
	}
}

func countInitCallsExpr(e *nir.Expr, calls *int) {
	if e == nil {
		return
	}
	if e.Op == nir.OpCall && strings.HasSuffix(e.Function, "$init") {
		*calls++
	}
	countInitCallsExpr(e.Left, calls)
	countInitCallsExpr(e.Right, calls)
	countInitCallsExpr(e.Operand, calls)
	for i := range e.Args {
		countInitCallsExpr(&e.Args[i], calls)
	}
}

// TestBuiltinConsoleIdentity 确认降低阶段也按符号身份识别内置 console：全局
// console（名称引用解析到声明库）降成 print；导入遮蔽的 console（引用解析到
// 项目模块）不是受限输出，不能降成 print。旧实现只看 Target==0，会把命名
// 空间导入的 console 当成内置对象。
func TestBuiltinConsoleIdentity(t *testing.T) {
	build := func(refModule string) *frontend.Facts {
		call := consoleLog(literal("0x3ff0000000000000"))
		module := node("Block", node("ExpressionStatement", call))
		return &frontend.Facts{
			SchemaVersion: 1, Session: "s", File: "/tmp/t.ts", Module: &module,
			References: []frontend.Reference{{Name: "console", Start: 10, Length: 7, TargetModule: refModule, TargetName: "console"}},
		}
	}
	m := lowerFacts(t, build("bundled:///libs/lib.dom.d.ts"))
	main := m.Functions[len(m.Functions)-1]
	if main.Body[0].Op != nir.OpPrint {
		t.Fatalf("全局 console.log 应降成 print：%+v", main.Body[0])
	}
	_, err := Lower(snapshot(t), build("/proj/logger.ts"))
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "lower.unknown-callee" {
		t.Fatalf("导入遮蔽的 console 不应降成 print，实际 %v", err)
	}
}

func TestFunctionReadsModuleConstAndDetectsTDZ(t *testing.T) {
	// 函数读取模块常量，在常量初始化完成后调用：合法，生成 OpGlobal。
	number := frontend.Type{Kind: frontend.KindNumber}
	readBody := node("Block", node("ReturnStatement", binary("+", ident("x", 2), ident("offset", 3))))
	initVal := literal("0x4024000000000000")
	constNode := node("Const")
	constNode.Decl = 3
	callExpr := typed("CallExpression", frontend.KindNumber, ident("shift", 1), literal("0x4000000000000000"))
	module := node("Block", constNode, node("ExpressionStatement", consoleLog(callExpr)))
	facts := &frontend.Facts{
		SchemaVersion: 1, Session: "s", File: "/tmp/t.ts", Module: &module,
		Declarations: []frontend.Declaration{
			{ID: 1, Kind: frontend.DeclFunction, Name: "shift", Start: 0, Length: 20, Result: &number, Parameters: []int{2}, Body: &readBody},
			{ID: 2, Kind: frontend.DeclParameter, Name: "x", Start: 4, Length: 1, Type: &number},
			{ID: 3, Kind: frontend.DeclConst, Name: "offset", Start: 30, Length: 6, Type: &number, Body: &initVal},
		},
	}
	m := lowerFacts(t, facts)
	if len(m.Globals) != 1 || m.Globals[0].Name != "offset" {
		t.Fatalf("应注册全局 offset：%+v", m.Globals)
	}
	shift := m.Functions[0]
	if got := shift.Body[0].Value.Right; got == nil || got.Op != nir.OpGlobal || got.Name != "offset" {
		t.Fatalf("函数体应通过 OpGlobal 读取 offset：%+v", got)
	}

	// 初始化前通过函数间接读取同一模块常量：应报 lower.const-tdz（源码错误）。
	tdzFacts := base()
	tdzBody := node("Block", node("ReturnStatement", ident("answer", 4)))
	tdzFacts.Declarations[0].Body = &tdzBody
	_, err := Lower(snapshot(t), tdzFacts)
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "lower.const-tdz" || d.Category != diagnostic.Source {
		t.Fatalf("初始化期间接读取未完成常量应报源码错误 lower.const-tdz，实际 %v", err)
	}
}
