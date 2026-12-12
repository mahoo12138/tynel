package stdlib

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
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
			switch exp.TypeKind {
			case frontend.KindNumber:
				bits, err := strconv.ParseUint(exp.Bits, 0, 64)
				if err != nil || math.IsNaN(math.Float64frombits(bits)) {
					t.Errorf("%s 常量 %s 位模式无效：%q (%v)", specifier, exp.Name, exp.Bits, err)
				}
			case frontend.KindString:
				if exp.Bits != "" || exp.StringValue == "" {
					t.Errorf("%s 字符串常量 %s 配置无效（Bits=%q StringValue=%q）", specifier, exp.Name, exp.Bits, exp.StringValue)
				}
			default:
				t.Errorf("%s 常量 %s 类型不支持：%s", specifier, exp.Name, exp.TypeKind)
			}
		}
	}

	type ifaceDef struct {
		typeParams []string
		body       string
	}
	reConst := regexp.MustCompile(`export declare const (\w+): (\w+);`)
	reType := regexp.MustCompile(`export interface (\w+)(?:<([^>]+)>)?\s*\{([^}]*)\}`)
	reTypeAlias := regexp.MustCompile(`export type (\w+)(?:<([^>]+)>)?\s*=`)
	reFunc := regexp.MustCompile(`export declare function (\w+)(?:<([^>]+)>)?\(((?:[^()]|\([^)]*\))*)\): ([^;]+);`)
	text := string(mod.Declaration)

	parseTypeParamName := func(raw string) string {
		fields := strings.Fields(strings.TrimSpace(raw))
		if len(fields) == 0 {
			return ""
		}
		return fields[0]
	}

	ifaces := make(map[string]ifaceDef)
	declared := make(map[string]ExportKind)
	for _, m := range reConst.FindAllStringSubmatch(text, -1) {
		declared[m[1]] = ExportConstant
		exp, ok := mod.Export(m[1])
		if ok && string(exp.TypeKind) != m[2] {
			t.Errorf("%s.%s 声明为 %s，导出表 TypeKind 为 %s", specifier, m[1], m[2], exp.TypeKind)
		}
	}
	for _, m := range reType.FindAllStringSubmatch(text, -1) {
		name := m[1]
		var tps []string
		if raw := strings.TrimSpace(m[2]); raw != "" {
			for _, tp := range strings.Split(raw, ",") {
				if p := parseTypeParamName(tp); p != "" {
					tps = append(tps, p)
				}
			}
		}
		ifaces[name] = ifaceDef{typeParams: tps, body: m[3]}
		declared[name] = ExportType
		exp, ok := mod.Export(name)
		if ok && !exp.TypeOnly {
			t.Errorf("%s.%s 为类型导出，TypeOnly 应为 true", specifier, name)
		}
	}
	for _, m := range reTypeAlias.FindAllStringSubmatch(text, -1) {
		name := m[1]
		declared[name] = ExportType
		exp, ok := mod.Export(name)
		if ok && !exp.TypeOnly {
			t.Errorf("%s.%s 为类型导出，TypeOnly 应为 true", specifier, name)
		}
	}
	var resolveTS func(raw string, typeParams []string, ifaceSubst map[string]natives.TypePattern, allowVoid bool) (natives.TypePattern, error)
	resolveTS = func(raw string, typeParams []string, ifaceSubst map[string]natives.TypePattern, allowVoid bool) (natives.TypePattern, error) {
		s := strings.TrimSpace(raw)
		if pat, ok := ifaceSubst[s]; ok {
			return pat, nil
		}
		if s == "boolean" {
			s = "bool"
		}
		if strings.HasPrefix(s, "NoInfer<") && strings.HasSuffix(s, ">") {
			return resolveTS(s[len("NoInfer<"):len(s)-1], typeParams, ifaceSubst, allowVoid)
		}
		if strings.HasSuffix(s, " | undefined") {
			elem, err := resolveTS(strings.TrimSuffix(s, " | undefined"), typeParams, ifaceSubst, false)
			if err != nil {
				return natives.TypePattern{}, err
			}
			return natives.TypePattern{Kind: natives.PatternOptional, Element: &elem}, nil
		}
		if strings.HasPrefix(s, "(") {
			if arrow := strings.Index(s, ") => "); arrow > 0 {
				inner := s[1:arrow]
				retStr := s[arrow+len(") => "):]
				parts, err := natives.SplitTopLevelArgs(inner)
				if err != nil {
					return natives.TypePattern{}, err
				}
				var params []natives.TypePattern
				if len(parts) > 0 {
					params = make([]natives.TypePattern, len(parts))
				}
				for i, part := range parts {
					kv := strings.SplitN(strings.TrimSpace(part), ":", 2)
					if len(kv) != 2 {
						return natives.TypePattern{}, err
					}
					pp, err := resolveTS(strings.TrimSpace(kv[1]), typeParams, ifaceSubst, false)
					if err != nil {
						return natives.TypePattern{}, err
					}
					params[i] = pp
				}
				res, err := resolveTS(retStr, typeParams, ifaceSubst, true)
				if err != nil {
					return natives.TypePattern{}, err
				}
				return natives.TypePattern{Kind: natives.PatternFunc, Params: params, Result: &res}, nil
			}
		}
		if strings.HasSuffix(s, "[]") {
			elem, err := resolveTS(strings.TrimSuffix(s, "[]"), typeParams, ifaceSubst, false)
			if err != nil {
				return natives.TypePattern{}, err
			}
			return natives.TypePattern{Kind: natives.PatternArray, Element: &elem}, nil
		}
		if strings.HasPrefix(s, "List<") && strings.HasSuffix(s, ">") {
			elem, err := resolveTS(s[len("List<"):len(s)-1], typeParams, ifaceSubst, false)
			if err != nil {
				return natives.TypePattern{}, err
			}
			return natives.TypePattern{Kind: natives.PatternList, Element: &elem}, nil
		}
		if strings.HasPrefix(s, "Map<") && strings.HasSuffix(s, ">") {
			parts, err := natives.SplitTopLevelArgs(s[len("Map<"):len(s)-1])
			if err != nil || len(parts) != 2 {
				return natives.TypePattern{}, err
			}
			key, err := resolveTS(parts[0], typeParams, ifaceSubst, false)
			if err != nil {
				return natives.TypePattern{}, err
			}
			elem, err := resolveTS(parts[1], typeParams, ifaceSubst, false)
			if err != nil {
				return natives.TypePattern{}, err
			}
			return natives.TypePattern{Kind: natives.PatternMap, Key: &key, Element: &elem}, nil
		}
		if strings.HasPrefix(s, "Set<") && strings.HasSuffix(s, ">") {
			elem, err := resolveTS(s[len("Set<"):len(s)-1], typeParams, ifaceSubst, false)
			if err != nil {
				return natives.TypePattern{}, err
			}
			return natives.TypePattern{Kind: natives.PatternSet, Element: &elem}, nil
		}
		if s == "StringBuilder" {
			return natives.TypePattern{Kind: natives.PatternStringBuilder}, nil
		}
		if s == "Bytes" {
			return natives.TypePattern{Kind: natives.PatternBytes}, nil
		}
		if s == "JsonValue" {
			return natives.TypePattern{Kind: natives.PatternJsonValue}, nil
		}
		if s == "Error" {
			return natives.TypePattern{Kind: natives.PatternError}, nil
		}
		if strings.HasPrefix(s, "Promise<") && strings.HasSuffix(s, ">") {
			elem, err := resolveTS(s[len("Promise<"):len(s)-1], typeParams, ifaceSubst, true)
			if err != nil {
				return natives.TypePattern{}, err
			}
			return natives.TypePattern{Kind: natives.PatternPromise, Element: &elem}, nil
		}
		baseName := s
		var argStr string
		if open := strings.IndexByte(s, '<'); open > 0 && strings.HasSuffix(s, ">") {
			baseName = strings.TrimSpace(s[:open])
			argStr = s[open+1 : len(s)-1]
		}
		// @tynel/sync 与 @tynel/async 的不透明句柄在 .d.ts 中使用 unexported unique symbol 品牌，
		// 在 Native ABI 内部映射为规范句柄布局。
		if baseName == "Channel" && argStr != "" {
			elem, err := resolveTS(argStr, typeParams, ifaceSubst, false)
			if err != nil {
				return natives.TypePattern{}, err
			}
			elemCopy := elem
			return natives.TypePattern{
				Kind: natives.PatternObject,
				Fields: []natives.PatternField{
					{Name: "_channelBrand", Type: natives.TypePattern{Kind: natives.PatternBuiltin, Builtin: natives.TypeString}},
					{Name: "_id", Type: natives.TypePattern{Kind: natives.PatternBuiltin, Builtin: natives.TypeNumber}},
					{Name: "_phantom", Type: natives.TypePattern{Kind: natives.PatternFunc, Params: []natives.TypePattern{elem}, Result: &elemCopy}},
				},
			}, nil
		}
		if opaqueSpec, ok := map[string]string{
			"SelectCase": "object{_caseBrand:string,_id:number}",
			"Mutex":      "object{_id:number,_mutexBrand:string}",
			"RWMutex":    "object{_id:number,_rwMutexBrand:string}",
			"WaitGroup":  "object{_id:number,_waitGroupBrand:string}",
			"Once":       "object{_id:number,_onceBrand:string}",
			"Semaphore":  "object{_id:number,_semaphoreBrand:string}",
			"Cond":       "object{_condBrand:string,_id:number}",
			"AtomicInt":  "object{_atomicIntBrand:string,_id:number}",
			"AtomicBool": "object{_atomicBoolBrand:string,_id:number}",
			"TaskGroup":  "object{_groupBrand:string,_id:number,_signal:promise<void>}",
			"Timer":      "object{_id:number,_timerBrand:string}",
			"Ticker":     "object{_id:number,_tickerBrand:string}",
		}[baseName]; ok && argStr == "" {
			return natives.ParsePattern(opaqueSpec, typeParams, false)
		}
		if def, ok := ifaces[baseName]; ok && baseName != "List" && baseName != "Map" && baseName != "Set" && baseName != "StringBuilder" && baseName != "Bytes" {
			var nextSubst map[string]natives.TypePattern
			if len(def.typeParams) > 0 {
				rawArgs, err := natives.SplitTopLevelArgs(argStr)
				if err != nil || len(rawArgs) != len(def.typeParams) {
					return natives.TypePattern{}, err
				}
				nextSubst = make(map[string]natives.TypePattern, len(def.typeParams))
				for i, tp := range def.typeParams {
					argPat, err := resolveTS(rawArgs[i], typeParams, ifaceSubst, false)
					if err != nil {
						return natives.TypePattern{}, err
					}
					nextSubst[tp] = argPat
				}
			}
			var fields []natives.PatternField
			for _, line := range strings.Split(def.body, ";") {
				line = strings.TrimSpace(line)
				if line == "" {
					continue
				}
				line = strings.TrimSpace(strings.TrimPrefix(line, "readonly "))
				kv := strings.SplitN(line, ":", 2)
				if len(kv) != 2 {
					continue
				}
				fname := strings.TrimSpace(kv[0])
				ft, err := resolveTS(kv[1], typeParams, nextSubst, false)
				if err != nil {
					return natives.TypePattern{}, err
				}
				fields = append(fields, natives.PatternField{Name: fname, Type: ft})
			}
			sort.Slice(fields, func(i, j int) bool { return fields[i].Name < fields[j].Name })
			return natives.TypePattern{Kind: natives.PatternObject, Fields: fields}, nil
		}
		return natives.ParsePattern(s, typeParams, allowVoid)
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
				if p := parseTypeParamName(tp); p != "" {
					declTypeParams = append(declTypeParams, p)
				}
			}
		}
		if !reflect.DeepEqual(declTypeParams, b.TypeParams) {
			t.Errorf("%s.%s 声明类型参数 %v，natives 注册为 %v", specifier, name, declTypeParams, b.TypeParams)
		}
		wantResult, err := resolveTS(rawResult, declTypeParams, nil, true)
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
		parts, err := natives.SplitTopLevelArgs(rawParams)
		if err != nil {
			t.Errorf("%s.%s 参数列表无法拆分：%v", specifier, name, err)
			continue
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
			wantParam, err := resolveTS(strings.TrimSpace(kv[1]), declTypeParams, nil, false)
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

func TestStdlibModulesMatchNativeAndDeclaration(t *testing.T) {
	if got := len(Modules()); got != 20 {
		t.Fatalf("内置标准库模块总数应为 20，实际 %d", got)
	}
	if VersionString() != "tynel-stdlib/1" {
		t.Fatalf("标准库版本标识应为 tynel-stdlib/1，实际 %q", VersionString())
	}
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/math", 30)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/text", 46)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/process", 11)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/io", 8)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/collections", 41)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/path", 15)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/fs", 21)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/time", 16)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/test", 10)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/bytes", 24)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/crypto", 3)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/json", 17)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/async", 46)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/encoding", 16)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/regex", 13)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/net", 25)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/sync", 72)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/app", 51)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/gfx", 22)
	verifyModuleMatchesNativeAndDeclaration(t, "@tynel/font", 19)
}

func TestSnapshotMatchesFixture(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("testdata", "stdlib-v1.json"))
	if err != nil {
		t.Fatalf("读取标准库快照失败：%v", err)
	}
	got, err := Encode()
	if err != nil {
		t.Fatalf("编码标准库快照失败：%v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("标准库快照与夹具不一致；标准库契约变化需同步更新夹具。\n实际：\n%s", got)
	}
}

func TestIsSpecifier(t *testing.T) {
	if !IsSpecifier("@tynel/math") || !IsSpecifier("@tynel/text") ||
		!IsSpecifier("@tynel/process") || !IsSpecifier("@tynel/io") ||
		!IsSpecifier("@tynel/collections") || !IsSpecifier("@tynel/path") ||
		!IsSpecifier("@tynel/fs") || !IsSpecifier("@tynel/time") || !IsSpecifier("@tynel/nope") {
		t.Fatal("@tynel/* 应被识别为标准库说明符")
	}
	if IsSpecifier("./math.ts") || IsSpecifier("lodash") || IsSpecifier("@other/pkg") {
		t.Fatal("非 @tynel/* 说明符不应被识别为标准库")
	}
}
