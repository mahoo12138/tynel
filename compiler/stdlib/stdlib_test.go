package stdlib

import (
	"math"
	"reflect"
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
	reType := regexp.MustCompile(`export interface (\w+)(?:<([^>]+)>)?`)
	reFunc := regexp.MustCompile(`export declare function (\w+)(?:<([^>]+)>)?\(([^)]*)\): ([^;]+);`)
	text := string(mod.Declaration)

	declared := make(map[string]ExportKind)
	for _, m := range reConst.FindAllStringSubmatch(text, -1) {
		declared[m[1]] = ExportConstant
	}
	for _, m := range reType.FindAllStringSubmatch(text, -1) {
		name := m[1]
		declared[name] = ExportType
		exp, ok := mod.Export(name)
		if ok && !exp.TypeOnly {
			t.Errorf("%s.%s 为类型导出，TypeOnly 应为 true", specifier, name)
		}
	}
	for _, m := range reFunc.FindAllStringSubmatch(text, -1) {
		name, rawTypeParams, rawParams, rawResult := m[1], strings.TrimSpace(m[2]), strings.TrimSpace(m[3]), strings.TrimSpace(m[4])
		declared[name] = ExportNative
		exp, ok := mod.Export(name)
		if !ok {
			continue
		}
		b, ok := natives.Lookup(exp.NativeID)
		if !ok {
			continue
		}
		var declTypeParams []string
		if rawTypeParams != "" {
			for _, tp := range strings.Split(rawTypeParams, ",") {
				declTypeParams = append(declTypeParams, strings.TrimSpace(tp))
			}
		}
		if !reflect.DeepEqual(declTypeParams, b.TypeParams) {
			t.Errorf("%s.%s 声明类型参数 %v，natives 注册为 %v", specifier, name, declTypeParams, b.TypeParams)
		}
		wantResult, err := tsTypeToPattern(rawResult, declTypeParams, true)
		if err != nil {
			t.Errorf("%s.%s 返回类型 %q 无法映射为模式：%v", specifier, name, rawResult, err)
			continue
		}
		gotResult, err := b.ResultPattern()
		if err != nil || !reflect.DeepEqual(wantResult, gotResult) {
			t.Errorf("%s.%s 声明返回 %q，natives 注册返回 %+v (%v)", specifier, name, rawResult, gotResult, err)
		}
		paramPats, err := b.ParamPatterns()
		if err != nil {
			t.Errorf("%s.%s ParamPatterns 失败：%v", specifier, name, err)
			continue
		}
		var parts []string
		if rawParams != "" {
			parts = strings.Split(rawParams, ",")
		}
		if len(parts) != len(paramPats) {
			t.Errorf("%s.%s 声明有 %d 个参数，natives 注册有 %d 个", specifier, name, len(parts), len(paramPats))
			continue
		}
		for i, part := range parts {
			kv := strings.SplitN(strings.TrimSpace(part), ":", 2)
			if len(kv) != 2 {
				t.Errorf("%s.%s 参数声明格式无法解析：%q", specifier, name, part)
				continue
			}
			wantParam, err := tsTypeToPattern(strings.TrimSpace(kv[1]), declTypeParams, false)
			if err != nil {
				t.Errorf("%s.%s 第 %d 个参数声明 %q 无法映射：%v", specifier, name, i+1, kv[1], err)
				continue
			}
			if !reflect.DeepEqual(wantParam, paramPats[i]) {
				t.Errorf("%s.%s 第 %d 个参数声明为 %q，natives 为 %+v", specifier, name, i+1, kv[1], paramPats[i])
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

func tsTypeToPattern(raw string, typeParams []string, allowVoid bool) (natives.TypePattern, error) {
	s := strings.TrimSpace(raw)
	switch {
	case s == "boolean":
		s = "bool"
	case strings.HasPrefix(s, "NoInfer<") && strings.HasSuffix(s, ">"):
		return tsTypeToPattern(s[len("NoInfer<"):len(s)-1], typeParams, allowVoid)
	case strings.HasSuffix(s, "[]"):
		elem, err := tsTypeToPattern(strings.TrimSuffix(s, "[]"), typeParams, false)
		if err != nil {
			return natives.TypePattern{}, err
		}
		return natives.TypePattern{Kind: natives.PatternArray, Element: &elem}, nil
	case strings.HasPrefix(s, "List<") && strings.HasSuffix(s, ">"):
		elem, err := tsTypeToPattern(s[len("List<"):len(s)-1], typeParams, false)
		if err != nil {
			return natives.TypePattern{}, err
		}
		return natives.TypePattern{Kind: natives.PatternList, Element: &elem}, nil
	}
	return natives.ParsePattern(s, typeParams, allowVoid)
}

func TestStdlibModulesMatchNativeAndDeclaration(t *testing.T) {
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/math", 30)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/text", 21)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/process", 3)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/io", 4)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/collections", 18)
}

func TestIsSpecifier(t *testing.T) {
	if !IsSpecifier("@tynel/math") || !IsSpecifier("@tynel/text") ||
		!IsSpecifier("@tynel/process") || !IsSpecifier("@tynel/io") ||
		!IsSpecifier("@tynel/collections") || !IsSpecifier("@tynel/nope") {
		t.Fatal("@tynel/* 应被识别为标准库说明符")
	}
	if IsSpecifier("./math.ts") || IsSpecifier("lodash") || IsSpecifier("@other/pkg") {
		t.Fatal("非 @tynel/* 说明符不应被识别为标准库")
	}
}
