package docgen

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/natives"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/compiler/stdlib"
)

func TestJSDocParsingEdgeCasesAndPrivacy(t *testing.T) {
	src := []byte(`/**
 * 模块说明：数学工具集 😀
 *
 * 第二段详细说明。
 */

/** 私有函数注释不应被提取为模块说明 */
function hiddenHelper(x: number): number {
  const decoy = "/** 假注释 */";
  return x + 1;
}

/**
 * 公开常量说明
 */
export const VERSION = 1;

/**
 * 计算两数之和
 *
 * 保留中文与 emoji 💡 注释说明。
 * @param a - 第一个加数
 * @param {number} b 第二个加数，
 *                   支持换行续写
 * @returns 两数之和
 * @example
 *   const sum = add(1, 2);
 *   console.log(sum);
 * @deprecated 请改用 addExact
 */
export function add(a: number, b: number): number {
  return hiddenHelper(a) + b;
}
`)

	comments := scanComments(src)
	modDoc, modSpan, ok := ExtractModuleJSDoc(src, comments)
	if !ok {
		t.Fatal("带后续 JSDoc 块的顶层注释应识别为模块文档")
	}
	if modDoc.Summary != "模块说明：数学工具集 😀" || modDoc.Description != "第二段详细说明。" {
		t.Fatalf("模块文档解析异常：%+v", modDoc)
	}

	// 检查 VERSION：decl.Start 在 Facts 中落在 `VERSION` 标识符位置，必须越过 `export const` 找到上方注释。
	verIdentIdx := bytes.Index(src, []byte("VERSION"))
	verDoc, ok := ExtractLeadingJSDoc(src, comments, verIdentIdx, true, modSpan)
	if !ok || verDoc.Summary != "公开常量说明" {
		t.Fatalf("export const 前导 JSDoc 提取失败：ok=%v doc=%+v", ok, verDoc)
	}

	addIdx := bytes.Index(src, []byte("export function add"))
	addDoc, ok := ExtractLeadingJSDoc(src, comments, addIdx, false, modSpan)
	if !ok {
		t.Fatal("export function add JSDoc 提取失败")
	}
	if addDoc.Summary != "计算两数之和" || addDoc.Description != "保留中文与 emoji 💡 注释说明。" {
		t.Fatalf("函数文档摘要/描述解析异常：%+v", addDoc)
	}
	if addDoc.Params["a"] != "第一个加数" || addDoc.Params["b"] != "第二个加数， 支持换行续写" {
		t.Fatalf("参数文档解析异常：%+v", addDoc.Params)
	}
	if addDoc.Returns != "两数之和" || addDoc.Deprecated != "请改用 addExact" {
		t.Fatalf("返回值或废弃说明异常：%+v", addDoc)
	}
	if len(addDoc.Examples) != 1 || !strings.Contains(addDoc.Examples[0], "  const sum = add(1, 2);") {
		t.Fatalf("示例代码保留缩进失败：%+v", addDoc.Examples)
	}

	// 若文件顶部直接紧贴未导出的私有函数且无 @module，绝不把私有注释升格为模块文档。
	privateFirst := []byte(`/** 内部实现细节，不可泄漏 */
function secret(): number { return 42; }
export function pub(): number { return secret(); }
`)
	pComments := scanComments(privateFirst)
	if _, _, leaked := ExtractModuleJSDoc(privateFirst, pComments); leaked {
		t.Fatal("直接修饰私有函数的顶层注释不应被提取为模块文档")
	}

	// 多行 /** \n * @module ... \n */ 必须能提取 @module 后紧跟的摘要与段落。
	multiMod := []byte("/**\n * @module 多行模块\n *\n * 第二段说明。\n */\nexport const X = 1;\n")
	mComments := scanComments(multiMod)
	mDoc, _, mOk := ExtractModuleJSDoc(multiMod, mComments)
	if !mOk || mDoc.Summary != "多行模块" || mDoc.Description != "第二段说明。" {
		t.Fatalf("多行 @module 提取失败：ok=%v doc=%+v", mOk, mDoc)
	}
}

func TestExtractSourceModuleTypesAndNoPrivateLeak(t *testing.T) {
	srcText := `/** @module 几何核心模块 */
function privateFn(x: number): number { return x * 2; }
const privateSecret = 99;
interface PrivateBox { secret: number; }

/** 默认缩放倍数 */
export const SCALE: number = 2;

export interface Pair<T> {
  /** 左值 */
  readonly left: T;
  right?: string;
}

export type Callback = (value: number) => boolean;

/**
 * 包装成结果对象
 * @param value 载荷值
 * @returns 带状态的结果对象
 */
export function wrap<T>(value: T): { ok: boolean; value: T; pair: Pair<T> } {
  return { ok: true, value, pair: { left: value } };
}
`
	snap, err := source.New("src/geo.ts", []byte(srcText), source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}

	offsetOf := func(sub string) (int, int) {
		idx := strings.Index(srcText, sub)
		if idx < 0 {
			t.Fatalf("源码找不到片段 %q", sub)
		}
		return idx, len(sub)
	}
	constStart := strings.Index(srcText, "SCALE:")
	wrapStart, wrapLen := offsetOf("export function wrap<T>(value: T): { ok: boolean; value: T; pair: Pair<T> } {\n  return { ok: true, value, pair: { left: value } };\n}")
	pairStart, pairLen := offsetOf("export interface Pair<T> {\n  /** 左值 */\n  readonly left: T;\n  right?: string;\n}")
	cbStart, cbLen := offsetOf("export type Callback = (value: number) => boolean;")

	tParamT := frontend.Type{Kind: frontend.KindTypeParameter, Name: "T"}
	pairGenericType := frontend.Type{
		Kind:     frontend.KindObject,
		Name:     "Pair",
		TypeArgs: []frontend.Type{tParamT},
	}
	anonReturn := frontend.Type{
		Kind: frontend.KindObject,
		Properties: []frontend.Property{
			{Name: "ok", Type: frontend.Type{Kind: frontend.KindBoolean}},
			{Name: "value", Type: tParamT},
			{Name: "pair", Type: pairGenericType},
		},
	}

	facts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "test-sess",
		File:          "src/geo.ts",
		ModulePath:    "src/geo.ts",
		Exports: []frontend.Export{
			{Name: "SCALE", ID: 2, Start: constStart, Length: 5},
			{Name: "Pair", TypeOnly: true, Start: pairStart, Length: pairLen},
			{Name: "Callback", TypeOnly: true, Start: cbStart, Length: cbLen},
			{Name: "wrap", ID: 4, Start: wrapStart, Length: wrapLen},
		},
		Declarations: []frontend.Declaration{
			{ID: 1, Module: "src/geo.ts", Kind: frontend.DeclFunction, Name: "privateFn", Start: 20, Length: 10, Result: &frontend.Type{Kind: frontend.KindNumber}},
			{ID: 2, Module: "src/geo.ts", Exported: true, Kind: frontend.DeclConst, Name: "SCALE", Start: constStart, Length: 5, Type: &frontend.Type{Kind: frontend.KindNumber}},
			{ID: 3, Module: "src/geo.ts", Kind: frontend.DeclParameter, Name: "value", Start: wrapStart, Length: 5, Type: &tParamT},
			{ID: 4, Module: "src/geo.ts", Exported: true, Kind: frontend.DeclFunction, Name: "wrap", Start: wrapStart, Length: wrapLen, Parameters: []int{3}, Result: &anonReturn},
		},
		Aliases: []frontend.Alias{
			{Name: "PrivateBox", Kind: "interface", Start: 80, Length: 20},
			{
				Name: "Pair", Kind: "interface", Start: pairStart, Length: pairLen,
				Type: &frontend.Type{
					Kind: frontend.KindObject,
					Name: "Pair",
					Properties: []frontend.Property{
						{Name: "left", Type: tParamT},
						{Name: "right", Optional: true, Type: frontend.Type{Kind: frontend.KindString}},
					},
				},
			},
			{
				Name: "Callback", Kind: frontend.KindFunction, Start: cbStart, Length: cbLen,
				Type: &frontend.Type{
					Kind:   frontend.KindFunction,
					Params: []frontend.Field{{Name: "value", Type: frontend.Type{Kind: frontend.KindNumber}}},
					Result: &frontend.Type{Kind: frontend.KindBoolean},
				},
			},
		},
	}

	mod, err := ExtractSourceModule("src/geo.ts", snap, facts)
	if err != nil {
		t.Fatal(err)
	}
	if mod.Summary != "几何核心模块" {
		t.Fatalf("@module 摘要缺失：%+v", mod)
	}
	doc := Document{SchemaVersion: SchemaVersion, Kind: "project", Title: "geo", Modules: []Module{mod}}
	Finalize(&doc)

	md := string(RenderMarkdown(doc))
	jsonBytes, err := RenderJSON(doc)
	if err != nil {
		t.Fatal(err)
	}
	jsonText := string(jsonBytes)

	for _, secret := range []string{"privateFn", "privateSecret", "PrivateBox"} {
		if strings.Contains(md, secret) || strings.Contains(jsonText, secret) {
			t.Fatalf("文档意外泄漏了未导出私有符号 %q", secret)
		}
	}
	for _, want := range []string{
		"export const SCALE: number",
		"默认缩放倍数",
		"export interface Pair<T>",
		"readonly left: T",
		"right?: string",
		"export type Callback = (value: number) => boolean",
		"export function wrap<T>(value: T): { ok: boolean; value: T; pair: Pair<T> }",
	} {
		if !strings.Contains(md, want) || !strings.Contains(jsonText, want) {
			t.Fatalf("输出缺少预期内容 %q\nMD:\n%s\nJSON:\n%s", want, md, jsonText)
		}
	}
}

func TestBuildStdlibCompletenessDeterminismAndNoHTMLSanitize(t *testing.T) {
	doc1, err := BuildStdlib("")
	if err != nil {
		t.Fatal(err)
	}
	doc2, err := BuildStdlib("")
	if err != nil {
		t.Fatal(err)
	}
	if len(doc1.Modules) != len(stdlib.Modules()) || len(doc1.Modules) != 14 {
		t.Fatalf("标准库模块数为 %d，期望 14", len(doc1.Modules))
	}

	nativeCount := 0
	for _, m := range doc1.Modules {
		if m.Summary == "" {
			t.Fatalf("标准库模块 %s 缺少摘要", m.Name)
		}
		for _, s := range m.Symbols {
			if s.Signature == "" || s.Summary == "" {
				t.Fatalf("标准库符号 %s.%s 缺少签名或摘要：%+v", m.Name, s.Name, s)
			}
			if s.Name == "_tynelListBrand" || strings.Contains(s.Signature, "_tynelListBrand") {
				t.Fatalf("标准库输出不应泄漏内部品牌字段 _tynelListBrand：%s", s.Signature)
			}
			if s.NativeID != "" {
				nativeCount++
				if s.Effect == "" || len(s.Targets) == 0 {
					t.Fatalf("标准库原生绑定 %s 缺少 effect/targets：%+v", s.NativeID, s)
				}
			}
		}
	}
	if nativeCount != len(natives.All()) {
		t.Fatalf("标准库覆盖的 Native ID 数为 %d，期望 %d", nativeCount, len(natives.All()))
	}

	md1, err := Render(doc1, FormatMarkdown)
	if err != nil {
		t.Fatal(err)
	}
	md2, err := Render(doc2, FormatMarkdown)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(md1, md2) {
		t.Fatal("重复渲染标准库 Markdown 不一致")
	}
	if strings.Contains(string(md1), "_tynelListBrand") {
		t.Fatal("标准库 Markdown 不应泄漏内部品牌字段 _tynelListBrand")
	}

	j1, err := Render(doc1, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	j2, err := Render(doc2, FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(j1, j2) {
		t.Fatal("重复渲染标准库 JSON 不一致")
	}
	if strings.Contains(string(j1), `\u003c`) || strings.Contains(string(j1), `\u003e`) {
		t.Fatal("JSON 不应对泛型 <T> 执行 HTML 转义")
	}
	var decoded Document
	if err := json.Unmarshal(j1, &decoded); err != nil {
		t.Fatalf("JSON 不可解析：%v", err)
	}
	if !reflect.DeepEqual(doc1, decoded) {
		t.Fatal("JSON 反序列化往返不一致")
	}

	if _, err := BuildStdlib("@tynel/nonexistent"); err == nil {
		t.Fatal("未知标准库模块应返回错误")
	}
}

func TestDiscoverSourceFilesSkipsTestsAndDeclarations(t *testing.T) {
	dir := t.TempDir()
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for rel, content := range map[string]string{
		"src/a.ts":              "export const a = 1;\n",
		"src/types.d.ts":        "export declare const x: number;\n",
		"tests/a.test.ts":       "export function testA(): void {}\n",
		".work/ignored.ts":      "export const ig = 1;\n",
		"node_modules/bad.ts":   "export const ig2 = 1;\n",
		"out/compiled.ts":       "export const ig3 = 1;\n",
	} {
		p := filepath.Join(realDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := DiscoverSourceFiles([]string{realDir})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(realDir, "src", "a.ts")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DiscoverSourceFiles = %v，期望 %v", got, want)
	}
}

func TestExtractSourceModuleStage7ClassEnumDefault(t *testing.T) {
	srcText := `/** 颜色枚举 */
export enum Color {
  Red = 0,
  Blue = 2,
}

/** 计数器类 */
export class Counter extends Base {
  readonly step: number = 1;
  static total: number = 0;
  constructor(step: number) {}
  inc(n: number): number { return n; }
}

/** 默认导出函数 */
export default function run(x: number): number {
  return x;
}
`
	snap, err := source.New("src/s7.ts", []byte(srcText), source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	enumStart := strings.Index(srcText, "export enum Color")
	clsStart := strings.Index(srcText, "export class Counter")
	fnStart := strings.Index(srcText, "export default function run")

	facts := &frontend.Facts{
		SchemaVersion: 1,
		Session:       "s7-doc",
		File:          "src/s7.ts",
		ModulePath:    "src/s7.ts",
		Exports: []frontend.Export{
			{Name: "Color", ID: 1, Start: enumStart, Length: 20},
			{Name: "Counter", ID: 2, Start: clsStart, Length: 20},
			{Name: "default", ID: 8, Start: fnStart, Length: 20},
		},
		Declarations: []frontend.Declaration{
			{
				ID: 1, Module: "src/s7.ts", Exported: true, Kind: frontend.DeclEnum, Name: "Color",
				Start: enumStart, Length: 20,
				EnumMembers: []frontend.EnumMember{
					{Name: "Red", Kind: frontend.KindNumber, Bits: "0x0000000000000000"},
					{Name: "Blue", Kind: frontend.KindNumber, Bits: "0x4000000000000000"},
				},
			},
			{
				ID: 2, Module: "src/s7.ts", Exported: true, Kind: frontend.DeclClass, Name: "Counter",
				BaseName: "Base", Start: clsStart, Length: 20,
			},
			{ID: 3, Module: "src/s7.ts", Owner: 2, Kind: frontend.DeclField, Name: "step", Mutable: false, Type: &frontend.Type{Kind: frontend.KindNumber}},
			{ID: 4, Module: "src/s7.ts", Owner: 2, Static: true, Kind: frontend.DeclStaticField, Name: "total", Mutable: true, Type: &frontend.Type{Kind: frontend.KindNumber}},
			{ID: 5, Module: "src/s7.ts", Kind: frontend.DeclParameter, Name: "step", Type: &frontend.Type{Kind: frontend.KindNumber}},
			{ID: 6, Module: "src/s7.ts", Owner: 2, Kind: frontend.DeclConstructor, Name: "constructor", Parameters: []int{5}},
			{ID: 7, Module: "src/s7.ts", Owner: 2, Kind: frontend.DeclMethod, Name: "inc", Parameters: []int{5}, Result: &frontend.Type{Kind: frontend.KindNumber}},
			{ID: 8, Module: "src/s7.ts", Exported: true, Kind: frontend.DeclFunction, Name: "run", Start: fnStart, Length: 20, Parameters: []int{5}, Result: &frontend.Type{Kind: frontend.KindNumber}},
		},
	}

	mod, err := ExtractSourceModule("src/s7.ts", snap, facts)
	if err != nil {
		t.Fatal(err)
	}
	doc := Document{SchemaVersion: SchemaVersion, Kind: "project", Title: "s7", Modules: []Module{mod}}
	Finalize(&doc)
	md := string(RenderMarkdown(doc))

	for _, want := range []string{
		"export enum Color",
		"Red = 0,",
		"Blue = 2,",
		"颜色枚举",
		"export class Counter extends Base",
		"readonly step: number;",
		"static total: number;",
		"constructor(step: number);",
		"inc(step: number): number;",
		"计数器类",
		"export default function run(step: number): number",
		"默认导出函数",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("Stage 7 文档输出缺少 %q\nMD:\n%s", want, md)
		}
	}
}
