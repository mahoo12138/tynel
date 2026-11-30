package nir

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/natives"
)

func num(f float64) Expr     { return Number(f) }
func boolLit(v bool) Expr    { return Bool(v) }
func param(name string) Expr { return Expr{Op: OpParam, Name: name} }
func not(e Expr) Expr        { return Expr{Op: OpNot, Operand: &e} }
func call(name string, args ...Expr) Expr {
	return Expr{Op: OpCall, Function: name, Args: args}
}
func binary(op string, left, right Expr) Expr {
	return Expr{Op: OpBinary, Operator: op, Left: &left, Right: &right}
}
func compare(op string, left, right Expr) Expr {
	return Expr{Op: OpCompare, Operator: op, Left: &left, Right: &right}
}
func ret(e Expr) Stmt       { return Stmt{Op: OpReturn, Value: &e} }
func retVoid() Stmt         { return Stmt{Op: OpReturn} }
func printStmt(e Expr) Stmt { return Stmt{Op: OpPrint, Value: &e} }
func discard(e Expr) Stmt   { return Stmt{Op: OpDiscard, Value: &e} }
func letStmt(name string, e Expr) Stmt {
	return Stmt{Op: OpLet, Name: name, Value: &e}
}
func mutableLetStmt(name string, e Expr) Stmt {
	return Stmt{Op: OpLet, Name: name, Value: &e, Mutable: true}
}
func setStmt(name string, e Expr) Stmt {
	return Stmt{Op: OpSet, Name: name, Value: &e}
}
func whileStmt(id int, cond Expr, condPre, body []Stmt) Stmt {
	return Stmt{Op: OpWhile, ID: id, Cond: &cond, CondPre: condPre, Body: body}
}
func breakStmt(target int) Stmt    { return Stmt{Op: OpBreak, Target: target} }
func continueStmt(target int) Stmt { return Stmt{Op: OpContinue, Target: target} }
func local(name string) Expr       { return Expr{Op: OpLocal, Name: name} }
func ifStmt(cond Expr, then, els []Stmt) Stmt {
	return Stmt{Op: OpIf, Cond: &cond, Then: then, Else: els}
}
func shortStmt(name, op string, left Expr, right []Stmt, value Expr) Stmt {
	return Stmt{Op: OpShort, Name: name, Operator: op, Left: &left, Right: right, Value: &value}
}
func selectStmt(name string, cond Expr, then []Stmt, thenValue Expr, els []Stmt, elseValue Expr, typ int) Stmt {
	return Stmt{Op: OpSelect, Name: name, Cond: &cond, Then: then, ThenValue: &thenValue, Else: els, ElseValue: &elseValue, Type: typ}
}

func fn(name string, result int, params []string, body ...Stmt) Function {
	f := Function{Name: name, Result: result, Body: body}
	for _, p := range params {
		f.Params = append(f.Params, Param{Name: p, Type: TypeNumber})
	}
	return f
}

func mainWith(body ...Stmt) Function { return fn("main", TypeVoid, nil, body...) }

func module(entry string, functions ...Function) *Module {
	return &Module{SchemaVersion: SchemaVersion, Types: []TypeDef{}, Entry: entry, Functions: functions}
}

func TestVerifyExampleModule(t *testing.T) {
	path := filepath.Join("..", "..", "examples", "ir", "add.nir.json")
	m, err := LoadFile(path, DefaultLimits())
	if err != nil {
		t.Fatalf("读取示例失败：%v", err)
	}
	if err := Verify(m); err != nil {
		t.Fatalf("示例应通过验证：%v", err)
	}
}

func TestVerifyNestedCall(t *testing.T) {
	m := module("main",
		fn("double", TypeNumber, []string{"x"}, ret(binary("+", param("x"), param("x")))),
		fn("main", TypeVoid, nil, printStmt(call("double", call("double", num(1))))),
	)
	if err := Verify(m); err != nil {
		t.Fatalf("嵌套调用应通过验证：%v", err)
	}
}

func TestVerifyLabeledJump(t *testing.T) {
	m := module("main", mainWith(
		whileStmt(1, boolLit(false), nil, []Stmt{
			whileStmt(2, boolLit(false), nil, []Stmt{
				breakStmt(1),
				continueStmt(1),
			}),
		}),
	))
	if err := Verify(m); err != nil {
		t.Fatalf("跳向外层循环应通过验证：%v", err)
	}
}

func TestVerifyEmptyVoidEntry(t *testing.T) {
	if err := Verify(module("main", fn("main", TypeVoid, nil))); err != nil {
		t.Fatalf("空 void 入口应通过验证：%v", err)
	}
	if err := Verify(module("main", fn("main", TypeVoid, nil, retVoid()))); err != nil {
		t.Fatalf("void 函数里的裸 return 应通过验证：%v", err)
	}
}

// TestVerifyDiscard 确认「求值但丢弃」对两种结果都成立：number 表达式可以丢，
// void 调用也可以丢，而且丢弃不改变函数的返回要求。
func TestVerifyDiscard(t *testing.T) {
	logFn := fn("log", TypeVoid, nil, printStmt(num(1)))
	sevenFn := fn("seven", TypeNumber, nil, ret(num(7)))
	m := module("main", mainWith(discard(num(1)), discard(call("seven")), discard(call("log"))), logFn, sevenFn)
	if err := Verify(m); err != nil {
		t.Fatalf("丢弃 number 与 void 调用都应通过验证：%v", err)
	}
}

// TestVerifyBooleanModule 走一遍完整链路：bool 参数、not、bool 返回、bool
// 实参、let 与丢弃。参数和结果都不经过数字真假转换。
func TestVerifyBooleanModule(t *testing.T) {
	invert := Function{
		Name:   "invert",
		Result: TypeBool,
		Params: []Param{{Name: "value", Type: TypeBool}},
		Body:   []Stmt{ret(not(param("value")))},
	}
	flag := Expr{Op: OpLocal, Name: "flag"}
	m := module("main",
		invert,
		mainWith(
			letStmt("flag", Bool(false)),
			printStmt(call("invert", flag)),
			discard(flag),
		),
	)
	if err := Verify(m); err != nil {
		t.Fatalf("boolean 模块应通过验证：%v", err)
	}
}

// TestVerifyComparisonModule 覆盖有序比较与严格相等：number 比较、boolean
// 相等、比较结果作为 print 与 let 的值。
func TestVerifyComparisonModule(t *testing.T) {
	less := Function{
		Name:   "less",
		Result: TypeBool,
		Params: []Param{{Name: "a", Type: TypeNumber}, {Name: "b", Type: TypeNumber}},
		Body:   []Stmt{ret(compare("<", param("a"), param("b")))},
	}
	same := Function{
		Name:   "same",
		Result: TypeBool,
		Params: []Param{{Name: "a", Type: TypeBool}, {Name: "b", Type: TypeBool}},
		Body:   []Stmt{ret(compare("===", param("a"), param("b")))},
	}
	result := Expr{Op: OpLocal, Name: "result"}
	two, one := num(2), num(1)
	m := module("main",
		less, same,
		mainWith(
			Stmt{Op: OpLet, Name: "result", Value: &Expr{Op: OpCompare, Operator: ">=", Left: &two, Right: &one}},
			printStmt(result),
			printStmt(call("less", num(1), num(2))),
			printStmt(call("same", boolLit(true), boolLit(false))),
			discard(compare("!==", num(1), num(1))),
		),
	)
	if err := Verify(m); err != nil {
		t.Fatalf("比较模块应通过验证：%v", err)
	}
}

// TestVerifyIfScopes 覆盖分支作用域：两条分支各自定义同名的 x，互不影响；
// 嵌套块可以遮蔽外层的 x。
func TestVerifyIfScopes(t *testing.T) {
	branch := Function{
		Name:   "branch",
		Result: TypeVoid,
		Params: []Param{{Name: "flag", Type: TypeBool}},
		Body: []Stmt{
			ifStmt(param("flag"),
				[]Stmt{letStmt("x", num(1)), printStmt(local("x"))},
				[]Stmt{letStmt("x", num(2)), printStmt(local("x"))},
			),
			letStmt("x", num(3)),
			ifStmt(boolLit(true),
				[]Stmt{letStmt("x", num(4)), printStmt(local("x"))},
				nil,
			),
			printStmt(local("x")),
			retVoid(),
		},
	}
	m := module("main", branch,
		mainWith(discard(call("branch", boolLit(true))), retVoid()),
	)
	if err := Verify(m); err != nil {
		t.Fatalf("分支作用域模块应通过验证：%v", err)
	}
}

// TestVerifyReturnPaths 覆盖完整返回路径：两臂都返回、提前返回后补 return、
// 嵌套分支、void 正常结束，以及缺一臂时按 if 的位置报错。
func TestVerifyReturnPaths(t *testing.T) {
	both := Function{
		Name:   "both",
		Result: TypeNumber,
		Body: []Stmt{
			ifStmt(boolLit(true), []Stmt{ret(num(1))}, []Stmt{ret(num(2))}),
		},
	}
	early := Function{
		Name:   "early",
		Result: TypeNumber,
		Body: []Stmt{
			ifStmt(boolLit(true), []Stmt{ret(num(1))}, nil),
			ret(num(2)),
		},
	}
	nested := Function{
		Name:   "nested",
		Result: TypeNumber,
		Body: []Stmt{
			ifStmt(boolLit(true),
				[]Stmt{ifStmt(boolLit(false), []Stmt{ret(num(1))}, []Stmt{ret(num(2))})},
				[]Stmt{ret(num(3))},
			),
		},
	}
	voidIf := Function{
		Name:   "voidIf",
		Result: TypeVoid,
		Body: []Stmt{
			ifStmt(boolLit(true), []Stmt{printStmt(num(1))}, nil),
		},
	}
	dead := Function{
		Name:   "dead",
		Result: TypeNumber,
		Body: []Stmt{
			ret(num(1)),
			letStmt("unused", num(2)),
		},
	}
	m := module("main", both, early, nested, voidIf, dead,
		mainWith(
			printStmt(call("both")),
			printStmt(call("early")),
			printStmt(call("nested")),
			discard(call("voidIf")),
			printStmt(call("dead")),
			retVoid(),
		),
	)
	if err := Verify(m); err != nil {
		t.Fatalf("完整返回路径应通过验证：%v", err)
	}

	// 缺 else：报在 if 上。
	pos := &Pos{File: "f.ts", Line: 7, Column: 3}
	cond := boolLit(true)
	missing := Stmt{Op: OpIf, Cond: &cond, Then: []Stmt{ret(num(1))}, Pos: pos}
	f := Function{Name: "missing", Result: TypeNumber, Body: []Stmt{missing}}
	err := Verify(module("main", f, mainWith(retVoid())))
	if err == nil {
		t.Fatal("缺返回路径应被拒绝")
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) || d.Code != "nir.missing-return" {
		t.Fatalf("应报 nir.missing-return，实际 %v", err)
	}
	if d.Line != 7 || d.Column != 3 {
		t.Fatalf("错误位置应指向 if（7:3），实际 %d:%d", d.Line, d.Column)
	}
}

// TestVerifyShortCircuit 覆盖短路结果绑定：&& 与 || 的结果是 bool，右侧的
// 局部值只在 right 块里可见，嵌套 short 的结果可以继续使用。
func TestVerifyShortCircuit(t *testing.T) {
	m := module("main", mainWith(
		shortStmt("t1", "&&", boolLit(true), nil, boolLit(false)),
		printStmt(local("t1")),
		ifStmt(local("t1"), []Stmt{printStmt(num(1))}, nil),
		shortStmt("t2", "||", boolLit(false),
			[]Stmt{shortStmt("t3", "&&", boolLit(true), nil, boolLit(true))},
			local("t3"),
		),
		printStmt(local("t2")),
		retVoid(),
	))
	if err := Verify(m); err != nil {
		t.Fatalf("短路模块应通过验证：%v", err)
	}
}

// TestVerifySelect 覆盖三元式的结果绑定：条件为 bool，两条分支同类型，
// 分支内的准备块各自在子作用域里，结果名供后续 local 使用。
func TestVerifySelect(t *testing.T) {
	m := module("main", mainWith(
		selectStmt("t1", boolLit(true), nil, num(1), nil, num(2), TypeNumber),
		printStmt(local("t1")),
		selectStmt("t2", boolLit(false),
			[]Stmt{shortStmt("s", "||", boolLit(false), nil, boolLit(true))},
			local("s"),
			nil, boolLit(false), TypeBool,
		),
		printStmt(local("t2")),
		retVoid(),
	))
	if err := Verify(m); err != nil {
		t.Fatalf("三元式模块应通过验证：%v", err)
	}
}

// TestVerifyAssignment 覆盖 set：目标必须是可变的 let，右值与目标同类型。
func TestVerifyAssignment(t *testing.T) {
	m := module("main", mainWith(
		mutableLetStmt("x", num(1)),
		setStmt("x", binary("+", local("x"), num(1))),
		printStmt(local("x")),
		retVoid(),
	))
	if err := Verify(m); err != nil {
		t.Fatalf("赋值模块应通过验证：%v", err)
	}
}

// TestVerifyWhile 覆盖循环：条件每轮重新检查，循环体可以写外层 let。
func TestVerifyWhile(t *testing.T) {
	m := module("main", mainWith(
		mutableLetStmt("i", num(0)),
		mutableLetStmt("total", num(0)),
		whileStmt(1, compare("<", local("i"), num(3)), nil, []Stmt{
			setStmt("total", binary("+", local("total"), local("i"))),
			setStmt("i", binary("+", local("i"), num(1))),
		}),
		printStmt(local("total")),
		retVoid(),
	))
	if err := Verify(m); err != nil {
		t.Fatalf("while 模块应通过验证：%v", err)
	}
}

// TestVerifyJumps 覆盖循环目标身份：内层 break / continue 指向最近循环。
func TestVerifyJumps(t *testing.T) {
	m := module("main", mainWith(
		mutableLetStmt("i", num(0)),
		mutableLetStmt("j", num(0)),
		whileStmt(1, compare("<", local("i"), num(2)), nil, []Stmt{
			whileStmt(2, compare("<", local("j"), num(2)), nil, []Stmt{
				breakStmt(2),
				continueStmt(2),
			}),
			setStmt("i", binary("+", local("i"), num(1))),
		}),
		retVoid(),
	))
	if err := Verify(m); err != nil {
		t.Fatalf("嵌套跳转模块应通过验证：%v", err)
	}
}

// TestVerifyMutualRecursion 覆盖前向递归调用：验证器先登记全部函数签名，
// 再检查函数体，因此 even 可以调用后面声明的 odd。
func TestVerifyMutualRecursion(t *testing.T) {
	even := fn("even", TypeBool, []string{"n"}, ifStmt(
		compare("===", param("n"), num(0)),
		[]Stmt{ret(boolLit(true))},
		[]Stmt{ret(call("odd", binary("-", param("n"), num(1))))},
	))
	odd := fn("odd", TypeBool, []string{"n"}, ifStmt(
		compare("===", param("n"), num(0)),
		[]Stmt{ret(boolLit(false))},
		[]Stmt{ret(call("even", binary("-", param("n"), num(1))))},
	))
	m := module("main", mainWith(printStmt(call("even", num(4))), retVoid()), even, odd)
	if err := Verify(m); err != nil {
		t.Fatalf("相互递归模块应通过验证：%v", err)
	}
}

func TestVerifyRejectsSemanticErrors(t *testing.T) {
	ok := fn("main", TypeVoid, nil)
	logFn := fn("log", TypeVoid, nil, printStmt(num(1)))
	addFn := fn("add", TypeNumber, []string{"a", "b"}, ret(binary("+", param("a"), param("b"))))
	invertFn := Function{
		Name:   "invert",
		Result: TypeBool,
		Params: []Param{{Name: "value", Type: TypeBool}},
		Body:   []Stmt{ret(not(param("value")))},
	}
	ifWithValueCond := boolLit(true)
	ifWithValue := num(1)

	cases := []struct {
		name   string
		module *Module
		code   string
	}{
		{"入口不存在", module("nope", ok), "nir.entry-missing"},
		{"入口带参数", module("main", fn("main", TypeVoid, []string{"x"})), "nir.entry-signature"},
		{"入口返回 number", module("main", fn("main", TypeNumber, nil, ret(num(1)))), "nir.entry-signature"},
		{"函数重名", module("main", ok, fn("dup", TypeVoid, nil), fn("dup", TypeVoid, nil)), "nir.duplicate-name"},
		{"参数重名", module("main", ok, fn("f", TypeVoid, []string{"x", "x"})), "nir.duplicate-name"},
		{"未知参数", module("main", ok, fn("f", TypeVoid, []string{"x"}, printStmt(param("y")))), "nir.unknown-param"},
		{"未知函数", module("main", mainWith(printStmt(call("nope", num(1))))), "nir.unknown-function"},
		{"实参数量不符", module("main", mainWith(printStmt(call("add", num(1)))), addFn), "nir.arg-count"},
		{"实参类型不符", module("main", mainWith(printStmt(call("add", num(1), call("log")))), logFn, addFn), "nir.arg-type"},
		{"返回类型不符", module("main", ok, logFn, fn("f", TypeNumber, nil, ret(call("log")))), "nir.result-type"},
		{"void 函数带返回值", module("main", ok, fn("f", TypeVoid, nil, ret(num(1)))), "nir.result-type"},
		{"number 函数没有 return", module("main", ok, fn("f", TypeNumber, nil, printStmt(num(1)))), "nir.missing-return"},
		{"number 函数空函数体", module("main", ok, fn("f", TypeNumber, nil)), "nir.missing-return"},
		{"print 一个 void 调用", module("main", mainWith(printStmt(call("log"))), logFn), "nir.print-type"},
		{"运算符操作数是 void 调用", module("main", mainWith(printStmt(binary("+", call("log"), num(1)))), logFn), "nir.operand-type"},
		{"not 的操作数是 number", module("main", mainWith(printStmt(not(num(1))))), "nir.operand-type"},
		{"有序比较收到 boolean", module("main", mainWith(printStmt(compare("<", boolLit(true), num(1))))), "nir.operand-type"},
		{"严格相等两侧类型不同", module("main", mainWith(printStmt(compare("===", num(1), boolLit(true))))), "nir.operand-type"},
		{"宽松相等不是 NIR 运算符", module("main", mainWith(printStmt(compare("==", num(1), num(1))))), "nir.bad-op"},
		{"if 的条件不是 bool", module("main", mainWith(ifStmt(num(1), []Stmt{retVoid()}, nil))), "nir.condition-type"},
		{"分支内局部值在块外不可见", module("main", mainWith(
			ifStmt(boolLit(true), []Stmt{letStmt("x", num(1))}, nil),
			printStmt(local("x")),
		)), "nir.unknown-local"},
		{"同一个块里重复定义", module("main", mainWith(
			letStmt("x", num(1)),
			letStmt("x", num(2)),
		)), "nir.duplicate-name"},
		{"if 缺少条件", module("main", mainWith(Stmt{Op: OpIf, Then: []Stmt{retVoid()}})), "nir.missing"},
		{"if 不接受 value", module("main", mainWith(Stmt{Op: OpIf, Cond: &ifWithValueCond, Value: &ifWithValue})), "nir.unexpected-field"},
		{"short 左侧不是 bool", module("main", mainWith(shortStmt("t", "&&", num(1), nil, boolLit(true)))), "nir.operand-type"},
		{"short 右侧不是 bool", module("main", mainWith(shortStmt("t", "&&", boolLit(true), nil, num(1)))), "nir.operand-type"},
		{"short 的结果名重复", module("main", mainWith(
			letStmt("t", num(1)),
			shortStmt("t", "&&", boolLit(true), nil, boolLit(false)),
		)), "nir.duplicate-name"},
		{"short 右侧局部值泄漏", module("main", mainWith(
			shortStmt("t", "&&", boolLit(true), []Stmt{letStmt("x", boolLit(true))}, local("x")),
			printStmt(local("x")),
		)), "nir.unknown-local"},
		{"short 右侧不接受 return", module("main", mainWith(
			shortStmt("t", "&&", boolLit(true), []Stmt{retVoid()}, boolLit(true)),
		)), "nir.bad-op"},
		{"short 缺少 value", module("main", mainWith(
			Stmt{Op: OpShort, Name: "t", Operator: "&&", Left: &ifWithValueCond},
		)), "nir.missing"},
		{"select 条件不是 bool", module("main", mainWith(
			selectStmt("t", num(1), nil, num(1), nil, num(2), TypeNumber),
		)), "nir.condition-type"},
		{"select 两臂类型不同", module("main", mainWith(
			selectStmt("t", boolLit(true), nil, num(1), nil, boolLit(false), TypeNumber),
		)), "nir.result-type"},
		{"select 声明类型与分支不同", module("main", mainWith(
			selectStmt("t", boolLit(true), nil, num(1), nil, num(2), TypeBool),
		)), "nir.result-type"},
		{"select 缺少 elseValue", module("main", mainWith(
			Stmt{Op: OpSelect, Name: "t", Cond: &ifWithValueCond, ThenValue: &ifWithValue, Type: TypeNumber},
		)), "nir.missing"},
		{"select 分支局部值泄漏", module("main", mainWith(
			selectStmt("t", boolLit(true),
				[]Stmt{letStmt("x", num(1))}, local("x"),
				nil, num(2), TypeNumber,
			),
			printStmt(local("x")),
		)), "nir.unknown-local"},
		{"select 结果名重复", module("main", mainWith(
			letStmt("t", num(0)),
			selectStmt("t", boolLit(true), nil, num(1), nil, num(2), TypeNumber),
		)), "nir.duplicate-name"},
		{"set 目标不可变", module("main", mainWith(
			letStmt("x", num(1)),
			setStmt("x", num(2)),
		)), "nir.immutable-local"},
		{"set 目标不存在", module("main", mainWith(
			setStmt("x", num(2)),
		)), "nir.unknown-local"},
		{"set 类型不符", module("main", mainWith(
			mutableLetStmt("x", num(1)),
			setStmt("x", boolLit(true)),
		)), "nir.assign-type"},
		{"set 缺少 value", module("main", mainWith(
			Stmt{Op: OpSet, Name: "x"},
		)), "nir.missing"},
		{"while 条件不是 bool", module("main", mainWith(
			whileStmt(1, num(1), nil, nil),
		)), "nir.condition-type"},
		{"while 缺少 cond", module("main", mainWith(
			Stmt{Op: OpWhile, Body: []Stmt{retVoid()}},
		)), "nir.missing"},
		{"while 体局部值泄漏", module("main", mainWith(
			whileStmt(1, boolLit(false), nil, []Stmt{letStmt("x", num(1))}),
			printStmt(local("x")),
		)), "nir.unknown-local"},
		{"while 条件准备不接受 set", module("main", mainWith(
			mutableLetStmt("x", num(1)),
			whileStmt(1, boolLit(false), []Stmt{setStmt("x", num(2))}, nil),
		)), "nir.bad-op"},
		{"while 体 return 不算完整返回", module("main", mainWith(retVoid()),
			fn("f", TypeNumber, nil, whileStmt(1, boolLit(false), nil, []Stmt{ret(num(1))})),
		), "nir.missing-return"},
		{"break 在循环外", module("main", mainWith(breakStmt(1))), "nir.loop-target"},
		{"break 目标不在外层循环", module("main", mainWith(
			whileStmt(1, boolLit(false), nil, []Stmt{
				whileStmt(2, boolLit(false), nil, []Stmt{breakStmt(3)}),
			}),
		)), "nir.loop-target"},
		{"循环 id 重复", module("main", mainWith(
			whileStmt(1, boolLit(false), nil, []Stmt{
				whileStmt(1, boolLit(false), nil, nil),
			}),
		)), "nir.duplicate-loop"},
		{"break 缺少 target", module("main", mainWith(Stmt{Op: OpBreak})), "nir.missing"},
		{"while 缺少 id", module("main", mainWith(
			Stmt{Op: OpWhile, Cond: &ifWithValueCond},
		)), "nir.missing"},
		{"bool 参数收到 number", module("main", mainWith(printStmt(call("invert", num(1)))), invertFn), "nir.arg-type"},
		{"bool 函数返回 number", module("main", ok, fn("f", TypeBool, nil, ret(num(1)))), "nir.result-type"},
		{"内存里构造的未知 op", module("main", mainWith(printStmt(Expr{Op: "magic"}))), "nir.bad-op"},
		{"discard 引用未知局部值", module("main", mainWith(discard(Expr{Op: OpLocal, Name: "x"}))), "nir.unknown-local"},
	}

	for _, c := range cases {
		err := Verify(c.module)
		if err == nil {
			t.Errorf("%s：应被拒绝，却通过验证", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.code) {
			t.Errorf("%s：错误码不是 %s，实际为 %v", c.name, c.code, err)
		}
	}
}

func TestVerifyErrorCarriesPosition(t *testing.T) {
	bad := param("missing")
	bad.Pos = &Pos{File: "examples/add.ts", Line: 7, Column: 9}
	m := module("main", fn("main", TypeVoid, nil, printStmt(bad)))

	err := Verify(m)
	if err == nil {
		t.Fatal("引用不存在的参数应被拒绝")
	}
	var d *diagnostic.Diagnostic
	if !errors.As(err, &d) {
		t.Fatalf("错误不是诊断：%v", err)
	}
	if d.File != "examples/add.ts" || d.Line != 7 || d.Column != 9 {
		t.Fatalf("位置为 %s:%d:%d，期望 examples/add.ts:7:9", d.File, d.Line, d.Column)
	}
	if d.Category != diagnostic.Source {
		t.Errorf("类别为 %v，期望源码错误", d.Category)
	}
}

func TestVerifyRejectsCycleWithoutHanging(t *testing.T) {
	cycle := &Expr{Op: OpBinary, Operator: "+"}
	cycle.Left = cycle
	cycle.Right = cycle
	m := module("main", fn("main", TypeVoid, nil, printStmt(*cycle)))

	done := make(chan error, 1)
	go func() { done <- Verify(m) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("循环引用应被拒绝")
		}
		if !strings.Contains(err.Error(), "nir.cycle") {
			t.Fatalf("错误码不是 nir.cycle：%v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("验证循环引用时没有在 2 秒内返回，说明遍历不终止")
	}
}

func TestVerifyRejectsSharedNode(t *testing.T) {
	shared := num(1)
	expr := Expr{Op: OpBinary, Operator: "+", Left: &shared, Right: &shared}
	m := module("main", fn("main", TypeVoid, nil, printStmt(expr)))

	err := Verify(m)
	if err == nil {
		t.Fatal("同一个节点被引用两次应被拒绝")
	}
	if !strings.Contains(err.Error(), "nir.cycle") {
		t.Fatalf("错误码不是 nir.cycle：%v", err)
	}
}

func TestVerifyRejectsOverDepthInMemory(t *testing.T) {
	expr := &Expr{Op: OpNumber, Bits: BitsOf(1)}
	for i := 0; i < DefaultLimits().MaxDepth+6; i++ {
		expr = &Expr{Op: OpBinary, Operator: "+", Left: expr, Right: &Expr{Op: OpNumber, Bits: BitsOf(1)}}
	}
	m := module("main", fn("main", TypeVoid, nil, printStmt(*expr)))

	err := VerifyWithLimits(m, DefaultLimits())
	if err == nil {
		t.Fatal("超过深度预算应被拒绝")
	}
	if !strings.Contains(err.Error(), "nir.budget") {
		t.Fatalf("错误码不是 nir.budget：%v", err)
	}
}

func TestVerifyRejectsNilModule(t *testing.T) {
	if err := Verify(nil); err == nil {
		t.Fatal("空模块应被拒绝")
	}
}

func TestNativeTypeAlignmentAndVerify(t *testing.T) {
	if natives.TypeNumber != TypeNumber || natives.TypeBool != TypeBool ||
		natives.TypeVoid != TypeVoid || natives.TypeString != TypeString {
		t.Fatalf("natives 类型标签与 NIR 内置 ID 不一致")
	}

	valid := module("main", mainWith(
		printStmt(Expr{Op: OpNative, Function: "tynel.math.abs", Args: []Expr{num(-5)}, Type: TypeNumber}),
		printStmt(Expr{Op: OpNative, Function: "tynel.math.pow", Args: []Expr{num(2), num(3)}, Type: TypeNumber}),
		printStmt(Expr{Op: OpNative, Function: "tynel.text.slice", Args: []Expr{String("abc"), num(0), num(2)}, Type: TypeString}),
		printStmt(Expr{Op: OpNative, Function: "tynel.text.starts_with", Args: []Expr{String("abc"), String("a")}, Type: TypeBool}),
		printStmt(Expr{Op: OpNative, Function: "tynel.text.trim", Args: []Expr{String(" hi ")}, Type: TypeString}),
		printStmt(Expr{Op: OpNative, Function: "tynel.process.arg_count", Type: TypeNumber}),
		discard(Expr{Op: OpNative, Function: "tynel.io.write_stdout", Args: []Expr{String("ok")}, Type: TypeVoid}),
		discard(Expr{Op: OpNative, Function: "tynel.process.exit", Args: []Expr{num(0)}, Type: TypeVoid}),
	))
	if err := Verify(valid); err != nil {
		t.Fatalf("合法 native 调用应通过验证：%v", err)
	}

	badCases := []struct {
		name string
		expr Expr
		code string
	}{
		{"未知原生 ID", Expr{Op: OpNative, Function: "tynel.math.nope", Args: []Expr{num(1)}, Type: TypeNumber}, "nir.unknown-native"},
		{"实参数量不对", Expr{Op: OpNative, Function: "tynel.math.abs", Args: []Expr{num(1), num(2)}, Type: TypeNumber}, "nir.arg-count"},
		{"实参类型不对", Expr{Op: OpNative, Function: "tynel.math.abs", Args: []Expr{boolLit(true)}, Type: TypeNumber}, "nir.arg-type"},
		{"结果类型不对", Expr{Op: OpNative, Function: "tynel.math.abs", Args: []Expr{num(1)}, Type: TypeBool}, "nir.result-type"},
		{"文本绑定实参类型不对", Expr{Op: OpNative, Function: "tynel.text.trim", Args: []Expr{num(1)}, Type: TypeString}, "nir.arg-type"},
		{"文本绑定结果类型不对", Expr{Op: OpNative, Function: "tynel.text.starts_with", Args: []Expr{String("a"), String("a")}, Type: TypeNumber}, "nir.result-type"},
		{"零参数原生误传实参", Expr{Op: OpNative, Function: "tynel.process.arg_count", Args: []Expr{num(1)}, Type: TypeNumber}, "nir.arg-count"},
		{"IO绑定结果类型不对", Expr{Op: OpNative, Function: "tynel.io.write_stdout", Args: []Expr{String("x")}, Type: TypeString}, "nir.result-type"},
	}
	for _, c := range badCases {
		err := Verify(module("main", mainWith(printStmt(c.expr))))
		if err == nil || !strings.Contains(err.Error(), c.code) {
			t.Errorf("%s：期望 %s，实际 %v", c.name, c.code, err)
		}
	}
	if err := Verify(module("main", mainWith(letStmt("x", Expr{Op: OpNative, Function: "tynel.io.write_stdout", Args: []Expr{String("x")}, Type: TypeVoid})))); err == nil || !strings.Contains(err.Error(), "nir.local-type") {
		t.Fatalf("void 原生调用赋给 let 应报 nir.local-type，实际 %v", err)
	}

	// 多态 collections OpNative（TypeArgs + list / array 类型表）正反向验证。
	collMod := &Module{
		SchemaVersion: SchemaVersion,
		Entry:         "main",
		Types: []TypeDef{
			{ID: 8, Kind: TypeKindList, Element: TypeNumber},
			{ID: 9, Kind: TypeKindArray, Element: TypeNumber},
		},
		Functions: []Function{
			mainWith(
				letStmt("xs", Expr{Op: OpNative, Function: "tynel.collections.list_new", TypeArgs: []int{TypeNumber}, Type: 8}),
				letStmt("len", Expr{Op: OpNative, Function: "tynel.collections.list_push", TypeArgs: []int{TypeNumber}, Args: []Expr{local("xs"), num(10)}, Type: TypeNumber}),
				letStmt("same", Expr{Op: OpCompare, Operator: "===", Left: ptrExpr(local("xs")), Right: ptrExpr(local("xs"))}),
				letStmt("rng", Expr{Op: OpNative, Function: "tynel.collections.array_range", Args: []Expr{num(0), local("len")}, Type: 9}),
				letStmt("arr", Expr{Op: OpNative, Function: "tynel.collections.list_to_array", TypeArgs: []int{TypeNumber}, Args: []Expr{local("xs")}, Type: 9}),
				printStmt(Expr{Op: OpLen, Operand: ptrExpr(local("rng"))}),
				printStmt(Expr{Op: OpCompare, Operator: "===", Left: ptrExpr(local("same")), Right: ptrExpr(boolLit(true))}),
				discard(Expr{Op: OpNative, Function: "tynel.collections.list_set", TypeArgs: []int{TypeNumber}, Args: []Expr{local("xs"), num(0), num(20)}, Type: TypeVoid}),
				printStmt(Expr{Op: OpIndex, Value: nil}),
			),
		},
	}
	// OpIndex 是语句而不是 Expr；改用 print(list_get) 验证取值结果类型。
	collMod.Functions[0].Body[len(collMod.Functions[0].Body)-1] = printStmt(Expr{Op: OpNative, Function: "tynel.collections.list_get", TypeArgs: []int{TypeNumber}, Args: []Expr{local("xs"), num(0)}, Type: TypeNumber})
	// 再确保 array 别名 arr 也通过一次 array_append。
	collMod.Functions[0].Body = append(collMod.Functions[0].Body,
		printStmt(Expr{Op: OpLen, Operand: &Expr{Op: OpNative, Function: "tynel.collections.array_append", TypeArgs: []int{TypeNumber}, Args: []Expr{local("arr"), num(3)}, Type: 9}}),
	)
	if err := Verify(collMod); err != nil {
		t.Fatalf("合法多态 collections 调用应通过验证：%v", err)
	}

	collBad := []struct {
		name string
		expr Expr
		code string
	}{
		{"多态绑定缺少 TypeArgs", Expr{Op: OpNative, Function: "tynel.collections.list_new", Type: 8}, "nir.arg-count"},
		{"非多态绑定多传 TypeArgs", Expr{Op: OpNative, Function: "tynel.math.abs", TypeArgs: []int{TypeNumber}, Args: []Expr{num(1)}, Type: TypeNumber}, "nir.arg-count"},
		{"TypeArgs 为 void", Expr{Op: OpNative, Function: "tynel.collections.list_new", TypeArgs: []int{TypeVoid}, Type: 8}, "nir.type-void"},
		{"TypeArgs 不存在", Expr{Op: OpNative, Function: "tynel.collections.list_new", TypeArgs: []int{99}, Type: 8}, "nir.type-ref"},
		{"list_new 结果不是 list<T>", Expr{Op: OpNative, Function: "tynel.collections.list_new", TypeArgs: []int{TypeNumber}, Type: 9}, "nir.result-type"},
		{"list_push 实参类型不匹配 TypeArgs", Expr{Op: OpNative, Function: "tynel.collections.list_push", TypeArgs: []int{TypeString}, Args: []Expr{local("xs"), String("a")}, Type: TypeNumber}, "nir.arg-type"},
	}
	for _, c := range collBad {
		bad := &Module{
			SchemaVersion: SchemaVersion,
			Entry:         "main",
			Types: []TypeDef{
				{ID: 8, Kind: TypeKindList, Element: TypeNumber},
				{ID: 9, Kind: TypeKindArray, Element: TypeNumber},
			},
			Functions: []Function{mainWith(
				letStmt("xs", Expr{Op: OpNative, Function: "tynel.collections.list_new", TypeArgs: []int{TypeNumber}, Type: 8}),
				letStmt("v", c.expr),
			)},
		}
		if err := Verify(bad); err == nil || !strings.Contains(err.Error(), c.code) {
			t.Errorf("%s：期望 %s，实际 %v", c.name, c.code, err)
		}
	}

	// 结构化对象 OpNative（path.parse / path.format / fs.stat 返回与参数）正反向校验。
	parsedType := TypeDef{
		ID:   8,
		Kind: TypeKindObject,
		Properties: []TypeProperty{
			{Name: "base", Type: TypeString},
			{Name: "dir", Type: TypeString},
			{Name: "ext", Type: TypeString},
			{Name: "name", Type: TypeString},
			{Name: "root", Type: TypeString},
		},
	}
	statType := TypeDef{
		ID:   9,
		Kind: TypeKindObject,
		Properties: []TypeProperty{
			{Name: "isDir", Type: TypeBool},
			{Name: "isFile", Type: TypeBool},
			{Name: "size", Type: TypeNumber},
		},
	}
	statResType := TypeDef{
		ID:   10,
		Kind: TypeKindObject,
		Properties: []TypeProperty{
			{Name: "code", Type: TypeString},
			{Name: "error", Type: TypeString},
			{Name: "ok", Type: TypeBool},
			{Name: "value", Type: 9},
		},
	}
	objMod := &Module{
		SchemaVersion: SchemaVersion,
		Entry:         "main",
		Types:         []TypeDef{parsedType, statType, statResType},
		Functions: []Function{
			mainWith(
				letStmt("p", Expr{Op: OpNative, Function: "tynel.path.parse", Args: []Expr{String("/tmp/a.ts")}, Type: 8}),
				printStmt(Expr{Op: OpNative, Function: "tynel.path.format", Args: []Expr{local("p")}, Type: TypeString}),
				letStmt("st", Expr{Op: OpNative, Function: "tynel.fs.stat", Args: []Expr{String("/tmp/a.ts")}, Type: 10}),
				printStmt(Expr{Op: OpField, Name: "ok", Operand: ptrExpr(local("st"))}),
			),
		},
	}
	if err := Verify(objMod); err != nil {
		t.Fatalf("合法结构化对象 OpNative 应通过验证：%v", err)
	}
	badObj := &Module{
		SchemaVersion: SchemaVersion,
		Entry:         "main",
		Types:         []TypeDef{parsedType, statType, statResType},
		Functions: []Function{
			mainWith(letStmt("bad", Expr{Op: OpNative, Function: "tynel.path.parse", Args: []Expr{String("/a")}, Type: 9})),
		},
	}
	if err := Verify(badObj); err == nil || !strings.Contains(err.Error(), "nir.result-type") {
		t.Fatalf("错误对象返回形状应报 nir.result-type，实际 %v", err)
	}
}

func TestVerifySetFieldAndSetIndex(t *testing.T) {
	pointType := TypeDef{
		ID:   8,
		Kind: TypeKindObject,
		Name: "Point",
		Properties: []TypeProperty{
			{Name: "x", Type: TypeNumber},
			{Name: "opt", Type: 10, Optional: true},
		},
	}
	arrType := TypeDef{ID: 9, Kind: TypeKindArray, Element: TypeNumber}
	optNumType := TypeDef{ID: 10, Kind: TypeKindUnion, Members: []int{TypeNumber, TypeUndefined}}
	tupleType := TypeDef{ID: 11, Kind: TypeKindTuple, Elements: []int{TypeNumber, TypeString}}

	valid := &Module{
		SchemaVersion: SchemaVersion,
		Entry:         "main",
		Types:         []TypeDef{pointType, arrType, optNumType, tupleType},
		Functions: []Function{
			mainWith(
				Stmt{Op: OpWrap, Name: "u", Type: 10, Value: ptrExpr(Expr{Op: OpUndefined})},
				Stmt{Op: OpObject, Name: "p", Type: 8, Fields: []ObjectField{
					{Name: "x", Value: num(1)},
					{Name: "opt", Value: local("u")},
				}},
				Stmt{Op: OpSetField, Object: ptrExpr(local("p")), Name: "x", Value: ptrExpr(num(2))},
				Stmt{Op: OpWrap, Name: "v", Type: 10, Value: ptrExpr(num(9))},
				Stmt{Op: OpSetField, Object: ptrExpr(local("p")), Name: "opt", Value: ptrExpr(local("v"))},
				Stmt{Op: OpArray, Name: "xs", Type: 9, Items: []Expr{num(1), num(2)}},
				Stmt{Op: OpSetIndex, Object: ptrExpr(local("xs")), Index: ptrExpr(num(0)), Value: ptrExpr(num(42))},
				retVoid(),
			),
		},
	}
	if err := Verify(valid); err != nil {
		t.Fatalf("合法的 setField/setIndex 应通过验证：%v", err)
	}
	data, err := EncodeBytes(valid)
	if err != nil {
		t.Fatalf("编码 setField/setIndex 失败：%v", err)
	}
	if _, err := DecodeBytes(data, DefaultLimits()); err != nil {
		t.Fatalf("解码 setField/setIndex 失败：%v", err)
	}

	makeMod := func(body ...Stmt) *Module {
		return &Module{
			SchemaVersion: SchemaVersion,
			Entry:         "main",
			Types:         []TypeDef{pointType, arrType, optNumType, tupleType},
			Functions:     []Function{mainWith(body...)},
		}
	}
	setup := []Stmt{
		{Op: OpWrap, Name: "u", Type: 10, Value: ptrExpr(Expr{Op: OpUndefined})},
		{Op: OpObject, Name: "p", Type: 8, Fields: []ObjectField{{Name: "x", Value: num(1)}, {Name: "opt", Value: local("u")}}},
		{Op: OpArray, Name: "xs", Type: 9, Items: []Expr{num(1)}},
		{Op: OpTuple, Name: "tp", Type: 11, Items: []Expr{num(1), String("a")}},
	}
	badCases := []struct {
		name string
		stmt Stmt
		code string
	}{
		{"setField 缺少 object", Stmt{Op: OpSetField, Name: "x", Value: ptrExpr(num(1))}, "nir.missing"},
		{"setField 缺少 name", Stmt{Op: OpSetField, Object: ptrExpr(local("p")), Value: ptrExpr(num(1))}, "nir.missing"},
		{"setField 缺少 value", Stmt{Op: OpSetField, Object: ptrExpr(local("p")), Name: "x"}, "nir.missing"},
		{"setField 目标非对象", Stmt{Op: OpSetField, Object: ptrExpr(local("xs")), Name: "x", Value: ptrExpr(num(1))}, "nir.unknown-field"},
		{"setField 未知字段", Stmt{Op: OpSetField, Object: ptrExpr(local("p")), Name: "nope", Value: ptrExpr(num(1))}, "nir.unknown-field"},
		{"setField 值类型不符", Stmt{Op: OpSetField, Object: ptrExpr(local("p")), Name: "x", Value: ptrExpr(boolLit(true))}, "nir.assign-type"},
		{"setIndex 缺少 object", Stmt{Op: OpSetIndex, Index: ptrExpr(num(0)), Value: ptrExpr(num(1))}, "nir.missing"},
		{"setIndex 缺少 index", Stmt{Op: OpSetIndex, Object: ptrExpr(local("xs")), Value: ptrExpr(num(1))}, "nir.missing"},
		{"setIndex 缺少 value", Stmt{Op: OpSetIndex, Object: ptrExpr(local("xs")), Index: ptrExpr(num(0))}, "nir.missing"},
		{"setIndex 目标是元组", Stmt{Op: OpSetIndex, Object: ptrExpr(local("tp")), Index: ptrExpr(num(0)), Value: ptrExpr(num(1))}, "nir.index-type"},
		{"setIndex 下标不是 number", Stmt{Op: OpSetIndex, Object: ptrExpr(local("xs")), Index: ptrExpr(boolLit(true)), Value: ptrExpr(num(1))}, "nir.index-type"},
		{"setIndex 值类型不符", Stmt{Op: OpSetIndex, Object: ptrExpr(local("xs")), Index: ptrExpr(num(0)), Value: ptrExpr(String("a"))}, "nir.assign-type"},
	}
	for _, c := range badCases {
		body := append(append([]Stmt{}, setup...), c.stmt, retVoid())
		err := Verify(makeMod(body...))
		if err == nil || !strings.Contains(err.Error(), c.code) {
			t.Errorf("%s：期望 %s，实际 %v", c.name, c.code, err)
		}
	}
}

func TestVerifyUnaryAndBitwise(t *testing.T) {
	valid := module("main", mainWith(
		printStmt(Expr{Op: OpUnary, Operator: "-", Operand: ptrExpr(num(3))}),
		printStmt(Expr{Op: OpUnary, Operator: "~", Operand: ptrExpr(num(0))}),
		printStmt(binary("%", num(7), num(2))),
		printStmt(binary("&", num(7), num(3))),
		printStmt(binary("|", num(4), num(1))),
		printStmt(binary("^", num(5), num(3))),
		printStmt(binary("<<", num(1), num(3))),
		printStmt(binary(">>", num(-8), num(1))),
		printStmt(binary(">>>", num(-1), num(1))),
		retVoid(),
	))
	if err := Verify(valid); err != nil {
		t.Fatalf("合法的 unary/取余/位运算应通过验证：%v", err)
	}
	data, err := EncodeBytes(valid)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	if _, err := DecodeBytes(data, DefaultLimits()); err != nil {
		t.Fatalf("解码失败：%v", err)
	}

	badCases := []struct {
		name string
		expr Expr
		code string
	}{
		{"unary 未知运算符", Expr{Op: OpUnary, Operator: "+", Operand: ptrExpr(num(1))}, "nir.bad-op"},
		{"unary 缺少操作数", Expr{Op: OpUnary, Operator: "-"}, "nir.missing"},
		{"unary 非 number 操作数", Expr{Op: OpUnary, Operator: "~", Operand: ptrExpr(boolLit(true))}, "nir.operand-type"},
		{"位运算非 number 操作数", binary("&", num(1), boolLit(true)), "nir.operand-type"},
	}
	for _, c := range badCases {
		err := Verify(module("main", mainWith(printStmt(c.expr), retVoid())))
		if err == nil || !strings.Contains(err.Error(), c.code) {
			t.Errorf("%s：期望 %s，实际 %v", c.name, c.code, err)
		}
	}
}

func TestVerifyGlobals(t *testing.T) {
	globalExpr := func(name string) Expr { return Expr{Op: OpGlobal, Name: name} }
	setGlobal := func(name string, v Expr) Stmt { return Stmt{Op: OpSetGlobal, Name: name, Value: &v} }

	valid := &Module{
		SchemaVersion: SchemaVersion,
		Types:         []TypeDef{},
		Globals: []Global{
			{Name: "base", Type: TypeNumber},
			{Name: "flag", Type: TypeBool},
		},
		Entry: "main",
		Functions: []Function{
			fn("readBase", TypeNumber, nil, ret(globalExpr("base"))),
			mainWith(
				setGlobal("base", num(10)),
				setGlobal("flag", boolLit(true)),
				printStmt(call("readBase")),
				printStmt(globalExpr("flag")),
				retVoid(),
			),
		},
	}
	if err := Verify(valid); err != nil {
		t.Fatalf("合法的 Globals/setGlobal/global 应通过验证：%v", err)
	}
	data, err := EncodeBytes(valid)
	if err != nil {
		t.Fatalf("编码 Globals 失败：%v", err)
	}
	if _, err := DecodeBytes(data, DefaultLimits()); err != nil {
		t.Fatalf("解码 Globals 失败：%v", err)
	}

	badCases := []struct {
		name string
		mod  *Module
		code string
	}{
		{
			name: "重复声明全局",
			mod: &Module{
				SchemaVersion: SchemaVersion, Entry: "main",
				Globals:   []Global{{Name: "g", Type: TypeNumber}, {Name: "g", Type: TypeNumber}},
				Functions: []Function{mainWith(retVoid())},
			},
			code: "nir.duplicate-name",
		},
		{
			name: "全局类型为 void",
			mod: &Module{
				SchemaVersion: SchemaVersion, Entry: "main",
				Globals:   []Global{{Name: "g", Type: TypeVoid}},
				Functions: []Function{mainWith(retVoid())},
			},
			code: "nir.type-void",
		},
		{
			name: "读取未声明全局",
			mod:  module("main", mainWith(printStmt(globalExpr("nope")), retVoid())),
			code: "nir.unknown-global",
		},
		{
			name: "写入未声明全局",
			mod:  module("main", mainWith(setGlobal("nope", num(1)), retVoid())),
			code: "nir.unknown-global",
		},
		{
			name: "普通函数内 setGlobal",
			mod: &Module{
				SchemaVersion: SchemaVersion, Entry: "main",
				Globals: []Global{{Name: "g", Type: TypeNumber}},
				Functions: []Function{
					fn("helper", TypeVoid, nil, setGlobal("g", num(1)), retVoid()),
					mainWith(discard(call("helper")), retVoid()),
				},
			},
			code: "nir.immutable-global",
		},
		{
			name: "重复写入同一全局",
			mod: &Module{
				SchemaVersion: SchemaVersion, Entry: "main",
				Globals: []Global{{Name: "g", Type: TypeNumber}},
				Functions: []Function{
					mainWith(setGlobal("g", num(1)), setGlobal("g", num(2)), retVoid()),
				},
			},
			code: "nir.immutable-global",
		},
		{
			name: "setGlobal 类型不符",
			mod: &Module{
				SchemaVersion: SchemaVersion, Entry: "main",
				Globals: []Global{{Name: "g", Type: TypeNumber}},
				Functions: []Function{
					mainWith(setGlobal("g", boolLit(true)), retVoid()),
				},
			},
			code: "nir.assign-type",
		},
	}
	for _, c := range badCases {
		err := Verify(c.mod)
		if err == nil || !strings.Contains(err.Error(), c.code) {
			t.Errorf("%s：期望 %s，实际 %v", c.name, c.code, err)
		}
	}
}

func TestVerifyClosure(t *testing.T) {
	fnType := TypeDef{
		ID:     8,
		Kind:   TypeKindFunction,
		Params: []int{TypeNumber},
		Result: TypeNumber,
	}
	voidFnType := TypeDef{
		ID:     9,
		Kind:   TypeKindFunction,
		Params: []int{},
		Result: TypeVoid,
	}
	addCap := Function{
		Name:   "_arrow_1",
		Result: TypeNumber,
		Params: []Param{{Name: "$cap_base", Type: TypeNumber}, {Name: "x", Type: TypeNumber}},
		Body:   []Stmt{ret(binary("+", param("$cap_base"), param("x")))},
	}
	logCap := Function{
		Name:   "_arrow_2",
		Result: TypeVoid,
		Params: []Param{{Name: "$cap_msg", Type: TypeString}},
		Body:   []Stmt{printStmt(param("$cap_msg")), retVoid()},
	}
	valid := &Module{
		SchemaVersion: SchemaVersion,
		Entry:         "main",
		Types:         []TypeDef{fnType, voidFnType},
		Functions: []Function{
			addCap,
			logCap,
			mainWith(
				Stmt{Op: OpClosure, Name: "f", Function: "_arrow_1", Type: 8, Items: []Expr{num(10)}},
				printStmt(Expr{Op: OpInvoke, Callee: ptrExpr(local("f")), Args: []Expr{num(5)}, Type: TypeNumber}),
				Stmt{Op: OpClosure, Name: "g", Function: "_arrow_2", Type: 9, Items: []Expr{String("hi")}},
				discard(Expr{Op: OpInvoke, Callee: ptrExpr(local("g")), Type: TypeVoid}),
				retVoid(),
			),
		},
	}
	if err := Verify(valid); err != nil {
		t.Fatalf("合法的 closure 应通过验证：%v", err)
	}
	data, err := EncodeBytes(valid)
	if err != nil {
		t.Fatalf("编码 closure 失败：%v", err)
	}
	if _, err := DecodeBytes(data, DefaultLimits()); err != nil {
		t.Fatalf("解码 closure 失败：%v", err)
	}

	badCases := []struct {
		name string
		stmt Stmt
		code string
	}{
		{"缺少 name", Stmt{Op: OpClosure, Function: "_arrow_1", Type: 8, Items: []Expr{num(1)}}, "nir.missing"},
		{"缺少 function", Stmt{Op: OpClosure, Name: "f", Type: 8, Items: []Expr{num(1)}}, "nir.missing"},
		{"未知目标函数", Stmt{Op: OpClosure, Name: "f", Function: "nope", Type: 8, Items: []Expr{num(1)}}, "nir.unknown-function"},
		{"类型不是 function", Stmt{Op: OpClosure, Name: "f", Function: "_arrow_1", Type: TypeNumber, Items: []Expr{num(1)}}, "nir.type-kind"},
		{"捕获数量不对", Stmt{Op: OpClosure, Name: "f", Function: "_arrow_1", Type: 8, Items: []Expr{}}, "nir.missing"},
		{"捕获类型不符", Stmt{Op: OpClosure, Name: "f", Function: "_arrow_1", Type: 8, Items: []Expr{boolLit(true)}}, "nir.arg-type"},
		{"返回类型不匹配", Stmt{Op: OpClosure, Name: "f", Function: "_arrow_2", Type: 8, Items: []Expr{String("x")}}, "nir.function-signature"},
	}
	for _, c := range badCases {
		bad := &Module{
			SchemaVersion: SchemaVersion,
			Entry:         "main",
			Types:         []TypeDef{fnType, voidFnType},
			Functions:     []Function{addCap, logCap, mainWith(c.stmt, retVoid())},
		}
		if err := Verify(bad); err == nil || !strings.Contains(err.Error(), c.code) {
			t.Errorf("%s：期望 %s，实际 %v", c.name, c.code, err)
		}
	}
}
