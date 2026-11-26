// Package format 定义 Tynel TypeScript 子集的源码格式化、行尾规范化、统一差异计算与目录发现。
//
// 具体语法解析和 AST 空白重排由 Engine（前端适配层）完成；本包负责源码读入预算校验、
// UTF-8 与 BOM 处理、文件尾规范化、LCS 统一 diff 生成以及同目录原子写回，不导入
// 任何上游 TypeScript 内部包或原生构建后端。
package format

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/Mahoo12138/tynel/compiler/diagnostic"
	"github.com/Mahoo12138/tynel/compiler/pipeline"
	"github.com/Mahoo12138/tynel/compiler/source"
)

// Input 是交给底层格式化引擎的一份已归一化源码。
type Input struct {
	Path   string `json:"path"`
	Source []byte `json:"source"`
}

// Output 是底层格式化引擎返回的单文件结果。
type Output struct {
	Path        string                      `json:"path"`
	Formatted   []byte                      `json:"formatted,omitempty"`
	Diagnostics []source.FrontendDiagnostic `json:"diagnostics,omitempty"`
}

// Engine 抽象前端适配层提供的批量 TypeScript 语法校验与格式化能力。
type Engine interface {
	FormatBatch(inputs []Input) ([]Output, error)
}

// FileInput 是调用方传入的原始文件及字节。
type FileInput struct {
	Path  string
	Bytes []byte
}

// FileResult 是单个文件完成校验与规范格式化后的完整结果。
type FileResult struct {
	Path        string                `json:"path"`
	Original    []byte                `json:"-"`
	Formatted   []byte                `json:"-"`
	Changed     bool                  `json:"changed"`
	Diagnostics []pipeline.Diagnostic `json:"diagnostics,omitempty"`
}

// FormatFiles 对一组文件执行统一的预算/编码检查、语法校验和规范格式化。
// 任意文件违反 source.Limits 或 UTF-8 编码时立即返回对应源码诊断；
// 存在 TypeScript 语法错误时在 FileResult.Diagnostics 中记录精确行列位置，不生成写入内容。
func FormatFiles(engine Engine, files []FileInput, limits source.Limits) ([]FileResult, bool, error) {
	if engine == nil {
		return nil, false, diagnostic.New(diagnostic.Internal, "fmt.no-engine", "缺少格式化引擎")
	}
	if len(files) == 0 {
		return []FileResult{}, false, nil
	}

	snapshots := make([]*source.Snapshot, len(files))
	engineInputs := make([]Input, 0, len(files))
	nonEmptyIdx := make([]int, 0, len(files))
	results := make([]FileResult, len(files))

	for i, f := range files {
		if f.Path == "" {
			return nil, false, diagnostic.New(diagnostic.Internal, "fmt.no-path", "格式化输入缺少路径")
		}
		normalizedInput := normalizeLineEndings(f.Bytes)
		snap, err := source.New(f.Path, normalizedInput, limits)
		if err != nil {
			return nil, false, err
		}
		snapshots[i] = snap
		results[i] = FileResult{
			Path:     f.Path,
			Original: bytes.Clone(f.Bytes),
		}
		if len(bytes.TrimSpace(snap.Bytes())) == 0 {
			results[i].Formatted = []byte{}
			results[i].Changed = len(f.Bytes) != 0
			continue
		}
		nonEmptyIdx = append(nonEmptyIdx, i)
		engineInputs = append(engineInputs, Input{
			Path:   f.Path,
			Source: snap.Bytes(),
		})
	}

	hasSyntaxErrors := false
	if len(engineInputs) > 0 {
		outputs, err := engine.FormatBatch(engineInputs)
		if err != nil {
			return nil, false, err
		}
		if len(outputs) != len(engineInputs) {
			return nil, false, diagnostic.New(diagnostic.Internal, "fmt.bad-batch",
				"格式化引擎返回 %d 条结果，期望 %d 条", len(outputs), len(engineInputs))
		}
		for batchPos, fileIdx := range nonEmptyIdx {
			out := outputs[batchPos]
			snap := snapshots[fileIdx]
			if len(out.Diagnostics) > 0 {
				hasSyntaxErrors = true
				mapped, err := snap.MapDiagnostics(out.Diagnostics)
				if err != nil {
					return nil, false, err
				}
				for _, d := range mapped {
					results[fileIdx].Diagnostics = append(results[fileIdx].Diagnostics, pipeline.Diagnostic{
						File:      d.Location.Path,
						Line:      d.Location.Start.Line,
						Column:    d.Location.Start.Column,
						EndLine:   d.Location.End.Line,
						EndColumn: d.Location.End.Column,
						Start:     d.Location.Bytes.Start,
						Length:    d.Location.Bytes.End - d.Location.Bytes.Start,
						Severity:  string(d.Severity),
						Code:      d.Code,
						Message:   d.Message,
					})
				}
				continue
			}
			canonical := finalizeFormattedBytes(out.Formatted)
			results[fileIdx].Formatted = canonical
			results[fileIdx].Changed = !bytes.Equal(results[fileIdx].Original, canonical)
		}
	}

	return results, hasSyntaxErrors, nil
}

// normalizeLineEndings 将 CRLF 与孤立 CR 统一转换为 LF，确保字节偏移与规范输出一致。
func normalizeLineEndings(data []byte) []byte {
	if !bytes.ContainsRune(data, '\r') {
		return data
	}
	replaced := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(replaced, []byte("\r"), []byte("\n"))
}

// finalizeFormattedBytes 规范化文件末尾换行：非空内容固定以单个 \n 结尾，空内容保持为空。
func finalizeFormattedBytes(data []byte) []byte {
	normalized := normalizeLineEndings(data)
	if len(bytes.TrimSpace(normalized)) == 0 {
		return []byte{}
	}
	trimmedRight := strings.TrimRight(string(normalized), " \t\n")
	return []byte(trimmedRight + "\n")
}

// WriteAtomic 使用同目录临时文件、刷盘与原子重命名写回格式化结果，保留原文件权限位。
func WriteAtomic(path string, content []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tynel-fmt-*")
	if err != nil {
		return diagnostic.New(diagnostic.Environment, "fmt.write-failed", "无法在 %s 创建临时文件", dir).WithDetail(err.Error())
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return diagnostic.New(diagnostic.Environment, "fmt.write-failed", "写入格式化结果失败：%s", path).WithDetail(err.Error())
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return diagnostic.New(diagnostic.Environment, "fmt.write-failed", "刷新格式化结果失败：%s", path).WithDetail(err.Error())
	}
	if err := tmp.Close(); err != nil {
		return diagnostic.New(diagnostic.Environment, "fmt.write-failed", "关闭临时文件失败：%s", path).WithDetail(err.Error())
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return diagnostic.New(diagnostic.Environment, "fmt.write-failed", "设置文件权限失败：%s", path).WithDetail(err.Error())
	}
	if err := os.Rename(tmpName, path); err != nil {
		return diagnostic.New(diagnostic.Environment, "fmt.write-failed", "替换文件失败：%s", path).WithDetail(err.Error())
	}
	cleanup = false
	return nil
}
