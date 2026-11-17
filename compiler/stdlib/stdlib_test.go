package stdlib

import (
	"math"
	"regexp"
	"strconv"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/natives"
)

func TestMathModuleMatchesNativeAndDeclaration(t *testing.T) {
	mod, ok := Lookup("@tynel/math")
	if !ok {
		t.Fatal("缺少内置模块 @tynel/math")
	}
	if len(mod.SHA256) != 64 || len(Digest()) != 64 {
		t.Fatalf("摘要长度不对：%q / %q", mod.SHA256, Digest())
	}

	// 验证所有原生导出都存在于 compiler/natives 中。
	for _, exp := range mod.Exports {
		if exp.Kind == ExportNative {
			b, ok := natives.Lookup(exp.NativeID)
			if !ok {
				t.Errorf("%s 指向未注册的 Native ID %q", exp.Name, exp.NativeID)
			}
			if b.Result != natives.TypeNumber {
				t.Errorf("%s 的返回类型应为 number", exp.Name)
			}
		} else if exp.Kind == ExportConstant {
			bits, err := strconv.ParseUint(exp.Bits, 0, 64)
			if err != nil || math.IsNaN(math.Float64frombits(bits)) {
				t.Errorf("常量 %s 位模式无效：%q (%v)", exp.Name, exp.Bits, err)
			}
		}
	}

	// 验证 math.d.ts 中每一条 export declare 与导出表完全一致（双向无遗漏）。
	reConst := regexp.MustCompile(`export declare const (\w+):`)
	reFunc := regexp.MustCompile(`export declare function (\w+)\(`)
	text := string(mod.Declaration)

	declared := make(map[string]ExportKind)
	for _, m := range reConst.FindAllStringSubmatch(text, -1) {
		declared[m[1]] = ExportConstant
	}
	for _, m := range reFunc.FindAllStringSubmatch(text, -1) {
		declared[m[1]] = ExportNative
	}
	if len(declared) != len(mod.Exports) {
		t.Fatalf("math.d.ts 声明数 %d 与导出表 %d 不一致", len(declared), len(mod.Exports))
	}
	for name, kind := range declared {
		exp, ok := mod.Export(name)
		if !ok {
			t.Errorf("math.d.ts 声明了 %q，但导出表缺失", name)
			continue
		}
		if exp.Kind != kind {
			t.Errorf("%q 在声明中为 %s，导出表为 %s", name, kind, exp.Kind)
		}
	}
}

func TestIsSpecifier(t *testing.T) {
	if !IsSpecifier("@tynel/math") || !IsSpecifier("@tynel/nope") {
		t.Fatal("@tynel/* 应被识别为标准库说明符")
	}
	if IsSpecifier("./math.ts") || IsSpecifier("lodash") || IsSpecifier("@other/pkg") {
		t.Fatal("非 @tynel/* 说明符不应被识别为标准库")
	}
}
