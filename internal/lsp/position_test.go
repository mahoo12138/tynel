package lsp

import (
	"bufio"
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/Mahoo12138/tynel/compiler/source"
)

func TestUTF16PositionConversionChineseAndEmojiSurrogates(t *testing.T) {
	// `// 中文 😀` 含 2 个汉字（UTF-16 各占 1，UTF-8 各占 3）+ 1 个代理对 emoji（UTF-16 占 2，UTF-8 占 4）。
	text := "// 中文 😀 const\nexport function greet(): number { return 1; }\n"
	snap, err := source.New("emoji.ts", []byte(text), source.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}

	constByte := strings.Index(text, "const")
	gotPos := ByteOffsetToUTF16Position(snap, constByte)
	// `// ` (3) + `中文` (2) + ` ` (1) + `😀` (2 UTF-16 units) + ` ` (1) = 9
	wantPos := Position{Line: 0, Character: 9}
	if gotPos != wantPos {
		t.Fatalf("ByteOffsetToUTF16Position = %+v，期望 %+v", gotPos, wantPos)
	}

	roundTripByte := UTF16PositionToByteOffset(snap, wantPos)
	if roundTripByte != constByte {
		t.Fatalf("UTF16PositionToByteOffset = %d，期望 %d", roundTripByte, constByte)
	}

	// capability/modules 给出的 1 起始 Unicode 码点行列：第 1 行第 9 列恰好指向 `const`（emoji 只占 1 个 rune）。
	// 换算到 LSP UTF-16 区间应准确覆盖 [0:9, 0:14]。
	rng := LineColToLSPRange(snap, 1, 9)
	if rng != (Range{Start: Position{Line: 0, Character: 9}, End: Position{Line: 0, Character: 14}}) {
		t.Fatalf("LineColToLSPRange = %+v，期望 {0:9 -> 0:14}", rng)
	}
}

func TestApplyIncrementalUTF16ContentChangesAndURIRoundTrip(t *testing.T) {
	initial := "const label = \"😀\";\nconst x: number = 1;\n"
	updated, err := ApplyContentChanges(initial, []TextDocumentContentChangeEvent{
		{
			Range: &Range{
				Start: Position{Line: 0, Character: 18}, // 在 `"` 与 `;` 之间：`"😀"` 的闭引号后
				End:   Position{Line: 0, Character: 18},
			},
			Text: " + \"ok\"",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "const label = \"😀\" + \"ok\";\nconst x: number = 1;\n"
	if updated != want {
		t.Fatalf("增量编辑结果=%q，期望 %q", updated, want)
	}

	dir := t.TempDir()
	pathWithChinese := dir + "/中文 路径/测试.ts"
	uri := FilePathToURI(pathWithChinese)
	decoded, err := URIToFilePath(uri)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(decoded, "/中文 路径/测试.ts") {
		t.Fatalf("URI 往返路径异常：uri=%s decoded=%s", uri, decoded)
	}
}

func TestReadFrameRejectsMalformedHeadersSafely(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"缺冒号头", "BadHeader\r\n\r\n{}"},
		{"负长度", "Content-Length: -5\r\n\r\n"},
		{"非数字长度", "Content-Length: abc\r\n\r\n"},
		{"缺少Content-Length", "Content-Type: application/json\r\n\r\n{}"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readFrame(bufio.NewReader(strings.NewReader(tc.raw)))
			var fe *frameError
			if !errors.As(err, &fe) {
				t.Fatalf("期望返回 *frameError，实际：%v", err)
			}
		})
	}

	var buf bytes.Buffer
	if err := writeFrame(&buf, map[string]any{"ok": true}); err != nil {
		t.Fatal(err)
	}
	got, err := readFrame(bufio.NewReader(&buf))
	if err != nil || string(got) != `{"ok":true}` {
		t.Fatalf("正常帧读写异常：got=%q err=%v", got, err)
	}
}
