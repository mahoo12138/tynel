package tyneladapter

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/microsoft/typescript-go/internal/ast"
	"github.com/microsoft/typescript-go/internal/core"
	"github.com/microsoft/typescript-go/internal/format"
	"github.com/microsoft/typescript-go/internal/ls/lsutil"
	"github.com/microsoft/typescript-go/internal/parser"
	"github.com/microsoft/typescript-go/internal/tspath"
)

// canonicalFormatSettings 返回 Tynel 固定采用的规范 TypeScript 格式化配置（2 空格、LF、保留注释与字面量）。
func canonicalFormatSettings() lsutil.FormatCodeSettings {
	s := lsutil.GetDefaultFormatCodeSettings()
	s.BaseIndentSize = 0
	s.IndentSize = 2
	s.TabSize = 2
	s.NewLineCharacter = "\n"
	s.ConvertTabsToSpaces = core.TSTrue
	s.IndentStyle = lsutil.IndentStyleSmart
	s.TrimTrailingWhitespace = core.TSTrue
	s.InsertSpaceAfterCommaDelimiter = core.TSTrue
	s.InsertSpaceAfterSemicolonInForStatements = core.TSTrue
	s.InsertSpaceBeforeAndAfterBinaryOperators = core.TSTrue
	s.InsertSpaceAfterKeywordsInControlFlowStatements = core.TSTrue
	s.InsertSpaceAfterFunctionKeywordForAnonymousFunctions = core.TSTrue
	s.InsertSpaceAfterOpeningAndBeforeClosingNonemptyParenthesis = core.TSFalse
	s.InsertSpaceAfterOpeningAndBeforeClosingNonemptyBrackets = core.TSFalse
	s.InsertSpaceAfterOpeningAndBeforeClosingNonemptyBraces = core.TSTrue
	s.InsertSpaceAfterOpeningAndBeforeClosingEmptyBraces = core.TSFalse
	s.InsertSpaceBeforeFunctionParenthesis = core.TSFalse
	s.PlaceOpenBraceOnNewLineForFunctions = core.TSFalse
	s.PlaceOpenBraceOnNewLineForControlBlocks = core.TSFalse
	s.InsertSpaceBeforeTypeAnnotation = core.TSFalse
	return s
}

// Format 对单份 TypeScript 源码做语法校验并按 Tynel 规范格式化。
//
// 若存在语法错误，返回非空 []Diagnostic 且不产出格式化字节；
// 若无语法错误，基于 AST 空白增量编辑产出格式化文本，并执行二次语法解析自检，
// 确保格式化永远不会破坏合法源码的语法有效性。
func Format(fileName string, source []byte) ([]byte, []Diagnostic, error) {
	if fileName == "" {
		return nil, nil, errors.New("tyneladapter: Format fileName 不能为空")
	}
	virtualName := tspath.NormalizeSlashes(fileName)
	if !strings.HasPrefix(virtualName, "/") {
		virtualName = "/" + virtualName
	}

	text := string(source)
	sf := parser.ParseSourceFile(ast.SourceFileParseOptions{
		FileName: virtualName,
		Path:     tspath.Path(virtualName),
	}, text, core.ScriptKindTS)

	rawDiags := sf.Diagnostics()
	if len(rawDiags) > 0 {
		out := make([]Diagnostic, 0, len(rawDiags))
		for _, d := range rawDiags {
			out = append(out, Diagnostic{
				File:     fileName,
				Code:     d.Code(),
				Category: d.Category().Name(),
				Message:  d.String(),
				Start:    d.Pos(),
				Length:   d.Len(),
			})
		}
		return nil, out, nil
	}

	ctx := format.WithFormatCodeSettings(context.Background(), canonicalFormatSettings(), "\n")
	edits := format.FormatDocument(ctx, sf)
	formatted, err := applyFormatEdits(text, edits)
	if err != nil {
		return nil, nil, err
	}

	// 二次语法自检：防止任何底层编辑区间异常破坏合法源码。
	verifySF := parser.ParseSourceFile(ast.SourceFileParseOptions{
		FileName: virtualName,
		Path:     tspath.Path(virtualName),
	}, formatted, core.ScriptKindTS)
	if len(verifySF.Diagnostics()) > 0 {
		return nil, nil, fmt.Errorf("tyneladapter: 格式化自检失败，输出产生了语法诊断：%s", verifySF.Diagnostics()[0].String())
	}
	return []byte(formatted), nil, nil
}

func applyFormatEdits(text string, edits []core.TextChange) (string, error) {
	if len(edits) == 0 {
		return text, nil
	}
	var b strings.Builder
	b.Grow(len(text))
	lastEnd := 0
	for _, e := range edits {
		start := e.TextRange.Pos()
		end := e.TextRange.End()
		if start < lastEnd || end < start || end > len(text) {
			return "", fmt.Errorf("tyneladapter: 非法编辑区间 [%d, %d)（上一段结束于 %d，总长 %d）", start, end, lastEnd, len(text))
		}
		if start > lastEnd {
			b.WriteString(text[lastEnd:start])
		}
		b.WriteString(e.NewText)
		lastEnd = end
	}
	b.WriteString(text[lastEnd:])
	return b.String(), nil
}
