package sourcetest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/frontend"
	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/sema"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestTypeLevelProgrammingEndToEnd(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	src := `// 1. 条件类型 + infer（含联合分布）
type Unwrap<T> = T extends Promise<infer U> ? U : T;
type ElemOf<T> = T extends Array<infer E> ? E : T;
type IsString<T> = T extends string ? "yes" : "no";

// 2. 递归条件 + 映射类型
type DeepReadonly<T> = {
  readonly [K in keyof T]:
    T[K] extends object
      ? DeepReadonly<T[K]>
      : T[K];
};

// 3. 映射类型 + Key Remapping + 模板字面量类型 + Capitalize
type Getters<T> = {
  [K in keyof T as K extends string ? ` + "`get${Capitalize<K>}`" + ` : never]: () => T[K];
};

// 4. Key Remapping 过滤（never 剔除）
type StringFieldsOnly<T> = {
  [K in keyof T as T[K] extends string ? K : never]: T[K];
};

// 5. 模板字面量类型组合
type HttpMethod = "get" | "post";
type Resource = "user" | "order";
type RouteKey = ` + "`${Uppercase<HttpMethod>}_${Capitalize<Resource>}`" + `;

interface Config {
  app: string;
  db: {
    host: string;
    port: number;
  };
}

interface User {
  name: string;
  age: number;
}

type ReadonlyConfig = DeepReadonly<Config>;
type UserGetters = Getters<User>;
type UserStrings = StringFieldsOnly<User>;

const unwrappedNum: Unwrap<Promise<number>> = 42;
const unwrappedStr: Unwrap<string> = "hello";
const elemVal: ElemOf<number[]> = 99;
const yesFlag: IsString<"abc"> = "yes";
const noFlag: IsString<number> = "no";

const cfg: ReadonlyConfig = {
  app: "tynel",
  db: { host: "localhost", port: 5432 },
};

const userGetters: UserGetters = {
  getName: () => "alice",
  getAge: () => 28,
};

const onlyStrings: UserStrings = {
  name: "bob",
};

const route: RouteKey = "GET_User";

console.log(unwrappedNum);
console.log(unwrappedStr);
console.log(elemVal);
console.log(yesFlag);
console.log(noFlag);
console.log(cfg.app);
console.log(cfg.db.host);
console.log(cfg.db.port);
console.log(userGetters.getName());
console.log(userGetters.getAge());
console.log(onlyStrings.name);
console.log(route);
`

	srcPath := filepath.Join(dir, "type_level.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入 type_level.ts 失败：%v", err)
	}

	// 1. 验证前端提取的 Facts 保留结构化类型级 AST，且独立 sema.Check 零报错
	factsRes, err := h.Analyze(srcPath, "facts", toolchain.Exec{})
	if err != nil {
		t.Fatalf("提取 facts 失败：%v", err)
	}
	if code := factsRes.ExitCode(); code != 0 {
		t.Fatalf("提取 facts 返回退出码 %d：diag=%+v cap=%+v", code, factsRes.Diagnostics, factsRes.Capability)
	}
	aliasKinds := make(map[string]frontend.Kind)
	for _, a := range factsRes.Facts.Aliases {
		aliasKinds[a.Name] = a.Kind
	}
	if aliasKinds["Unwrap"] != frontend.KindConditional {
		t.Fatalf("Unwrap 别名应提取为 conditional，实际 %q", aliasKinds["Unwrap"])
	}
	if aliasKinds["DeepReadonly"] != frontend.KindMapped {
		t.Fatalf("DeepReadonly 别名应提取为 mapped，实际 %q", aliasKinds["DeepReadonly"])
	}
	if aliasKinds["Getters"] != frontend.KindMapped {
		t.Fatalf("Getters 别名应提取为 mapped，实际 %q", aliasKinds["Getters"])
	}

	// 验证独立 sema.Evaluator 能直接基于 Facts.Aliases 求值 DeepReadonly<Config> 与 Getters<User>
	eval := sema.NewEvaluator(factsRes.Facts)
	roEval, err := eval.Evaluate(&frontend.Type{
		Kind:     frontend.KindNamed,
		Name:     "DeepReadonly",
		TypeArgs: []frontend.Type{{Kind: frontend.KindNamed, Name: "Config"}},
	})
	if err != nil || roEval == nil || roEval.Kind != frontend.KindObject {
		t.Fatalf("独立 sema.Evaluator 求值 DeepReadonly<Config> 失败: res=%+v err=%v", roEval, err)
	}

	snap, err := source.Read(srcPath, source.DefaultLimits())
	if err != nil {
		t.Fatalf("读取源码快照失败：%v", err)
	}
	if findings := sema.Check(snap, factsRes.Facts); len(findings) != 0 {
		t.Fatalf("独立 sema.Check 对合法类型级程序报错：%+v", findings)
	}

	// 2. 验证完整原生编译与运行
	buildRes, err := h.Analyze(srcPath, "build", toolchain.Exec{})
	if err != nil {
		t.Fatalf("前端 build 分析失败：%v", err)
	}
	if code := buildRes.ExitCode(); code != 0 {
		t.Fatalf("应能编译，实际退出码 %d：diag=%+v cap=%+v", code, buildRes.Diagnostics, buildRes.Capability)
	}
	if buildRes.NIR.SchemaVersion != nir.SchemaVersion {
		t.Fatalf("NIR SchemaVersion = %d，期望 %d", buildRes.NIR.SchemaVersion, nir.SchemaVersion)
	}
	data, err := nir.EncodeBytes(buildRes.NIR)
	if err != nil {
		t.Fatalf("NIR 编码失败：%v", err)
	}
	exePath := filepath.Join(outDir, "type_level")
	record, err := build.Run(build.Options{
		Root:      root,
		InputData: data,
		Output:    toolchain.HostBinaryRelPath(exePath),
	}, toolchain.Exec{})
	if err != nil {
		t.Fatalf("原生编译失败：%v", err)
	}

	cmd := exec.Command(record.Output.Path)
	cmd.Env = []string{"GOGC=1", "GOMAXPROCS=1"}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("原生运行失败：%v\nstderr=%s", err, stderr.String())
	}

	want := strings.Join([]string{
		"42",
		"hello",
		"99",
		"yes",
		"no",
		"tynel",
		"localhost",
		"5432",
		"alice",
		"28",
		"bob",
		"GET_User",
	}, "\n") + "\n"
	if got := stdout.String(); got != want {
		t.Fatalf("原生运行输出不匹配：\ngot:\n%s\nwant:\n%s", got, want)
	}

	// 3. 负面用例：修改 DeepReadonly<Config> 嵌套属性必须被拒绝
	mutSrc := `type DeepReadonly<T> = {
  readonly [K in keyof T]: T[K] extends object ? DeepReadonly<T[K]> : T[K];
};
interface Config { db: { port: number }; }
function bad(c: DeepReadonly<Config>): void {
  c.db.port = 9999;
}
`
	mutPath := filepath.Join(dir, "mut_deep_readonly.ts")
	if err := os.WriteFile(mutPath, []byte(mutSrc), 0o600); err != nil {
		t.Fatalf("写入 mut_deep_readonly.ts 失败：%v", err)
	}
	mutRes, err := h.Analyze(mutPath, "check", toolchain.Exec{})
	if err != nil {
		t.Fatalf("分析 mut_deep_readonly.ts 失败：%v", err)
	}
	if mutRes.ExitCode() == 0 {
		t.Fatal("写入 DeepReadonly 嵌套属性应被拒绝，实际返回退出码 0")
	}

	// 4. 负面用例：模板字面量类型不匹配必须被拒绝
	badRouteSrc := `type HttpMethod = "get" | "post";
type RouteKey = ` + "`${Uppercase<HttpMethod>}_User`" + `;
const badRoute: RouteKey = "DELETE_User";
console.log(badRoute);
`
	badRoutePath := filepath.Join(dir, "bad_route.ts")
	if err := os.WriteFile(badRoutePath, []byte(badRouteSrc), 0o600); err != nil {
		t.Fatalf("写入 bad_route.ts 失败：%v", err)
	}
	badRouteRes, err := h.Analyze(badRoutePath, "check", toolchain.Exec{})
	if err != nil {
		t.Fatalf("分析 bad_route.ts 失败：%v", err)
	}
	if badRouteRes.ExitCode() == 0 {
		t.Fatal("不匹配的模板字面量类型应被拒绝，实际返回退出码 0")
	}
}
