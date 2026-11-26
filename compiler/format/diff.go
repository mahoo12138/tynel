package format

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
)

const diffContextLines = 3

type editKind uint8

const (
	editEqual editKind = iota
	editDelete
	editInsert
)

type lineEdit struct {
	kind editKind
	text string
	oldN int // 1-based line number
	newN int // 1-based line number
}

// UnifiedDiff 生成标准的统一差异文本（Unified Diff，默认上下 3 行上下文）；无差异时返回空串。
func UnifiedDiff(label string, before, after []byte) string {
	if bytes.Equal(before, after) {
		return ""
	}
	slash := filepath.ToSlash(label)
	oldLines := splitLines(before)
	newLines := splitLines(after)
	edits := computeLineEdits(oldLines, newLines)

	var hunks [][2]int
	inHunk := false
	hunkStart := 0
	lastChange := -1
	for i, e := range edits {
		if e.kind != editEqual {
			if !inHunk {
				hunkStart = max(0, i-diffContextLines)
				inHunk = true
			}
			lastChange = i
		} else if inHunk && i-lastChange > diffContextLines*2 {
			hunks = append(hunks, [2]int{hunkStart, min(len(edits), lastChange+diffContextLines+1)})
			inHunk = false
		}
	}
	if inHunk {
		hunks = append(hunks, [2]int{hunkStart, min(len(edits), lastChange+diffContextLines+1)})
	}
	if len(hunks) == 0 {
		return ""
	}

	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n", slash, slash)
	for _, h := range hunks {
		slice := edits[h[0]:h[1]]
		oldStart, oldCount := 0, 0
		newStart, newCount := 0, 0
		for _, e := range slice {
			switch e.kind {
			case editEqual:
				if oldStart == 0 {
					oldStart = e.oldN
				}
				if newStart == 0 {
					newStart = e.newN
				}
				oldCount++
				newCount++
			case editDelete:
				if oldStart == 0 {
					oldStart = e.oldN
				}
				oldCount++
			case editInsert:
				if newStart == 0 {
					newStart = e.newN
				}
				newCount++
			}
		}
		if oldCount == 0 {
			oldStart = 0
		}
		if newCount == 0 {
			newStart = 0
		}
		fmt.Fprintf(&b, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, e := range slice {
			switch e.kind {
			case editEqual:
				b.WriteByte(' ')
			case editDelete:
				b.WriteByte('-')
			case editInsert:
				b.WriteByte('+')
			}
			b.WriteString(e.text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	s := string(normalizeLineEndings(data))
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

func computeLineEdits(a, b []string) []lineEdit {
	// 剥离首尾完全相同的公共前后缀，避免大文件 LCS DP 膨胀。
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}

	midA := a[prefix : len(a)-suffix]
	midB := b[prefix : len(b)-suffix]

	out := make([]lineEdit, 0, len(a)+len(b))
	for i := 0; i < prefix; i++ {
		out = append(out, lineEdit{kind: editEqual, text: a[i], oldN: i + 1, newN: i + 1})
	}

	m, n := len(midA), len(midB)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if midA[i] == midB[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	i, j := 0, 0
	for i < m || j < n {
		switch {
		case i < m && j < n && midA[i] == midB[j]:
			out = append(out, lineEdit{kind: editEqual, text: midA[i], oldN: prefix + i + 1, newN: prefix + j + 1})
			i++
			j++
		case i < m && (j == n || dp[i+1][j] >= dp[i][j+1]):
			out = append(out, lineEdit{kind: editDelete, text: midA[i], oldN: prefix + i + 1})
			i++
		default:
			out = append(out, lineEdit{kind: editInsert, text: midB[j], newN: prefix + j + 1})
			j++
		}
	}

	for k := 0; k < suffix; k++ {
		ai := len(a) - suffix + k
		bi := len(b) - suffix + k
		out = append(out, lineEdit{kind: editEqual, text: a[ai], oldN: ai + 1, newN: bi + 1})
	}
	return out
}
