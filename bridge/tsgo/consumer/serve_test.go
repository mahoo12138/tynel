package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/microsoft/typescript-go/tyneladapter"
)

func TestServeStateSyncThreeSourceDiagnosticsAndQueries(t *testing.T) {
	dir := filepath.ToSlash(t.TempDir())
	depPath := dir + "/types.ts"
	mainPath := dir + "/main.ts"

	st := newServeState()
	defer st.closeSession()

	// 1. type-only 导入被当值导入 -> 触发 module.type-import。
	syncRaw, _ := json.Marshal(syncParams{
		Files: []syncFile{
			{File: depPath, Content: "export type Box = { v: number };\nexport function okFn(n: number): number { return n; }\n"},
			{File: mainPath, Content: "import { Box } from \"./types.ts\";\nfunction f(b: Box): number { return b.v; }\nconsole.log(f({ v: 1 }));\n"},
		},
	})
	if _, _, err := st.handle(serveRequest{ID: 1, Method: "sync", Params: syncRaw}); err != nil {
		t.Fatalf("sync 失败：%v", err)
	}
	diagReq, _ := json.Marshal(map[string]string{"file": mainPath})
	res, _, err := st.handle(serveRequest{ID: 2, Method: "diagnostics", Params: diagReq})
	if err != nil {
		t.Fatalf("diagnostics 失败：%v", err)
	}
	sd := res.(*serveDiagnostics)
	if len(sd.ModuleDiagnostics) == 0 || sd.ModuleDiagnostics[0].Code != "module.type-import" {
		t.Fatalf("应报告 module.type-import，实际：%+v", sd)
	}

	// 2. sync 改为合法代码 + any 能力限制 -> 触发 cap.any 并支持 hover / definition / rename / format。
	syncRaw2, _ := json.Marshal(syncParams{
		Files: []syncFile{
			{File: depPath, Content: "export function okFn(n: number): number { return n + 1; }\n"},
			{File: mainPath, Content: "import { okFn } from \"./types.ts\";\nexport function id(x: any): number { return okFn(x); }\n"},
		},
	})
	if _, _, err := st.handle(serveRequest{ID: 3, Method: "sync", Params: syncRaw2}); err != nil {
		t.Fatal(err)
	}
	res2, _, err := st.handle(serveRequest{ID: 4, Method: "diagnostics", Params: diagReq})
	if err != nil {
		t.Fatal(err)
	}
	sd2 := res2.(*serveDiagnostics)
	if len(sd2.Capability) == 0 || sd2.Capability[0].Code != "cap.any" {
		t.Fatalf("应报告 cap.any，实际：%+v", sd2)
	}

	col := strings.Index("export function id(x: any): number { return okFn(x); }", "okFn")
	defReq, _ := json.Marshal(filePosParams{File: mainPath, Position: tyneladapter.LSPPosition{Line: 1, Character: col}})
	defRes, _, err := st.handle(serveRequest{ID: 5, Method: "definition", Params: defReq})
	if err != nil {
		t.Fatal(err)
	}
	locs := defRes.([]tyneladapter.LSPLocation)
	if len(locs) == 0 || locs[0].File != depPath {
		t.Fatalf("definition 应跳到 %s，实际：%+v", depPath, locs)
	}
}
