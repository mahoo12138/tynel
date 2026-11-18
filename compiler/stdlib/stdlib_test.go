package stdlib

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/natives"
)

func verifyModuleMatchesNativeAndDeclaration(t *testing.T, specifier string, wantExports int) {
	t.Helper()
	mod, ok := Lookup(specifier)
	if !ok {
		t.Fatalf("缺少内置模块 %s", specifier)
	}
	if len(mod.SHA256) != 64 || len(Digest()) != 64 {
		t.Fatalf("%s 摘要长度不对：%q / %q", specifier, mod.SHA256, Digest())
	}
	if len(mod.Exports) != wantExports {
		t.Fatalf("%s 导出数应为 %d，实际 %d", specifier, wantExports, len(mod.Exports))
	}

	for _, exp := range mod.Exports {
		if exp.Kind == ExportNative {
			if _, ok := natives.Lookup(exp.NativeID); !ok {
				t.Errorf("%s.%s 指向未注册的 Native ID %q", specifier, exp.Name, exp.NativeID)
			}
		} else if exp.Kind == ExportConstant {
			bits, err := strconv.ParseUint(exp.Bits, 0, 64)
			if err != nil || math.IsNaN(math.Float64frombits(bits)) {
				t.Errorf("%s 常量 %s 位模式无效：%q (%v)", specifier, exp.Name, exp.Bits, err)
			}
		}
	}

	reConst := regexp.MustCompile(`export declare const (\w+): (\w+);`)
	reFunc := regexp.MustCompile(`export declare function (\w+)\(([^)]*)\): (\w+);`)
	text := string(mod.Declaration)

	declared := make(map[string]ExportKind)
	for _, m := range reConst.FindAllStringSubmatch(text, -1) {
		declared[m[1]] = ExportConstant
	}
	for _, m := range reFunc.FindAllStringSubmatch(text, -1) {
		name, rawParams, rawResult := m[1], strings.TrimSpace(m[2]), m[3]
		declared[name] = ExportNative
		exp, ok := mod.Export(name)
		if !ok {
			continue
		}
		b, ok := natives.Lookup(exp.NativeID)
		if !ok {
			continue
		}
		if gotResult := nativeTypeName(b.Result); gotResult != rawResult {
			t.Errorf("%s.%s 声明返回 %q，natives 注册返回 %q", specifier, name, rawResult, gotResult)
		}
		var paramCount int
		if rawParams != "" {
			paramCount = len(strings.Split(rawParams, ","))
		}
		if paramCount != len(b.Params) {
			t.Errorf("%s.%s 声明有 %d 个参数，natives 注册有 %d 个", specifier, name, paramCount, len(b.Params))
			continue
		}
		if rawParams != "" {
			for i, part := range strings.Split(rawParams, ",") {
				kv := strings.SplitN(strings.TrimSpace(part), ":", 2)
				if len(kv) != 2 {
					t.Errorf("%s.%s 参数声明格式无法解析：%q", specifier, name, part)
					continue
				}
				wantParam := strings.TrimSpace(kv[1])
				if gotParam := nativeTypeName(b.Params[i]); gotParam != wantParam {
					t.Errorf("%s.%s 第 %d 个参数声明为 %q，natives 为 %q", specifier, name, i+1, wantParam, gotParam)
				}
			}
		}
	}

	if len(declared) != len(mod.Exports) {
		t.Fatalf("%s 声明数 %d 与导出表 %d 不一致", specifier, len(declared), len(mod.Exports))
	}
	for name, kind := range declared {
		exp, ok := mod.Export(name)
		if !ok {
			t.Errorf("%s 声明了 %q，但导出表缺失", specifier, name)
			continue
		}
		if exp.Kind != kind {
			t.Errorf("%s.%q 在声明中为 %s，导出表为 %s", specifier, name, kind, exp.Kind)
		}
	}
}

func nativeTypeName(id int) string {
	switch id {
	case natives.TypeNumber:
		return "number"
	case natives.TypeBool:
		return "boolean"
	case natives.TypeString:
		return "string"
	case natives.TypeVoid:
		return "void"
	}
	return ""
}

func TestStdlibModulesMatchNativeAndDeclaration(t *testing.T) {
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/math", 30)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/text", 21)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/process", 3)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/io", 4)
}

func TestIsSpecifier(t *testing.T) {
	if !IsSpecifier("@tynel/math") || !IsSpecifier("@tynel/text") ||
		!IsSpecifier("@tynel/process") || !IsSpecifier("@tynel/io") ||
		!IsSpecifier("@tynel/nope") {
		t.Fatal("@tynel/* 应被识别为标准库说明符")
	}
	if IsSpecifier("./math.ts") || IsSpecifier("lodash") || IsSpecifier("@other/pkg") {
		t.Fatal("非 @tynel/* 说明符不应被识别为标准库")
	}
}
