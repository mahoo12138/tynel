package sourcetest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/nir"
	"github.com/Mahoo12138/tynel/compiler/sema"
	"github.com/Mahoo12138/tynel/compiler/source"
	"github.com/Mahoo12138/tynel/internal/build"
	"github.com/Mahoo12138/tynel/internal/toolchain"
)

func TestS93AdvancedTypesAndUtilities(t *testing.T) {
	root := repoRoot(t)
	h := ensureHost(t, root)
	dir := t.TempDir()
	outDir := t.TempDir()

	src := `interface Base {
  id: number;
}

interface Named {
  name: string;
}

interface Tagged {
  tag: string;
}

type Entity = Base & Named;
type FullEntity = Entity & Tagged;

interface User {
  id: number;
  name: string;
  age?: number;
}

type UserKeys = keyof User;
type UserName = User["name"];
type PartialUser = Partial<User>;
type RequiredUser = Required<User>;
type ReadonlyUser = Readonly<User>;
type UserSummary = Pick<User, "id" | "name">;
type UserWithoutAge = Omit<User, "age">;
type Scores = Record<"math" | "eng", number>;

function getId<T extends Base>(item: T): number {
  return item.id;
}

function formatEntity<T extends Base & Named>(item: T): string {
  return item.name + ":" + (item.id > 0 ? "ok" : "zero");
}

function wrap<T = number>(x: T): { value: T } {
  return { value: x };
}

function runStress(): number {
  let acc = 0;
  for (let i = 0; i < 40; i++) {
    const fe: FullEntity = { id: i, name: "u", tag: "t" };
    const sc: Scores = { math: i, eng: i + 1 };
    acc += getId(fe) + sc.math + sc.eng;
  }
  return acc;
}

const e: Entity = { id: 1, name: "alice" };
const fe: FullEntity = { id: 7, name: "bob", tag: "vip" };
const k: UserKeys = "name";
const un: UserName = e.name;
const pu: PartialUser = { id: 2 };
const ru: RequiredUser = { id: 3, name: "carol", age: 30 };
const ro: ReadonlyUser = { id: 4, name: "dave" };
const sum: UserSummary = { id: 5, name: "eve" };
const wo: UserWithoutAge = { id: 6, name: "frank" };
const sc: Scores = { math: 95, eng: 88 };

console.log(e.id);
console.log(e.name);
console.log(fe.tag);
console.log(k);
console.log(un);
console.log(pu.id ?? 0);
console.log(ru.age);
console.log(ro.id);
console.log(sum.name);
console.log(wo.id);
console.log(sc.math + sc.eng);
console.log(getId(e));
console.log(getId(fe));
console.log(getId(ru));
console.log(formatEntity(e));
console.log(wrap(42).value);
console.log(wrap("ok").value);
console.log(runStress());
`

	srcPath := filepath.Join(dir, "advanced.ts")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatalf("写入 advanced.ts 失败：%v", err)
	}

	factsRes, err := h.Analyze(srcPath, "facts", toolchain.Exec{})
	if err != nil {
		t.Fatalf("提取 facts 失败：%v", err)
	}
	snap, err := source.Read(srcPath, source.DefaultLimits())
	if err != nil {
		t.Fatalf("读取源码快照失败：%v", err)
	}
	if findings := sema.Check(snap, factsRes.Facts); len(findings) != 0 {
		t.Fatalf("独立 sema.Check 对合法高级类型程序报错：%+v", findings)
	}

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
	exePath := filepath.Join(outDir, "advanced")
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
		t.Fatalf("运行失败：%v\nstderr=%s", err, stderr.String())
	}

	// runStress: sum_{i=0..39} (i + i + i + 1) = 3 * (39*40/2) + 40 = 3*780 + 40 = 2380
	want := strings.Join([]string{
		"1",
		"alice",
		"vip",
		"name",
		"alice",
		"2",
		"30",
		"4",
		"eve",
		"6",
		"183",
		"1",
		"7",
		"3",
		"alice:ok",
		"42",
		"ok",
		"2380",
	}, "\n") + "\n"
	if got := stdout.String(); got != want {
		t.Fatalf("输出不匹配：\ngot:\n%s\nwant:\n%s", got, want)
	}

	// 负面用例：属性冲突的交叉类型
	conflictSrc := `type Bad = { x: number } & { x: string };
const b: Bad = { x: 1 as never };
console.log(b.x);
`
	conflictPath := filepath.Join(dir, "conflict.ts")
	if err := os.WriteFile(conflictPath, []byte(conflictSrc), 0o600); err != nil {
		t.Fatalf("写入 conflict.ts 失败：%v", err)
	}
	resConflict, err := h.Analyze(conflictPath, "check", toolchain.Exec{})
	if err != nil {
		t.Fatalf("分析 conflict.ts 失败：%v", err)
	}
	if code := resConflict.ExitCode(); code == 0 {
		t.Fatal("冲突交叉类型应被拒绝，实际返回退出码 0")
	}
}
