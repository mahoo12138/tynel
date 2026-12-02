// Package regex 提供 @tynel/regex 标准库的线性时间（RE2）正则引擎运行时实现。
//
// 本包仅依赖 Go 标准库，零 any、零 reflect、零 unsafe.Pointer，
// 所有偏移按 UTF-16 code unit 精确映射，所有内存对 Go GC 100% 可见。
package regex

import (
	"math"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

const maxCacheEntries = 256

var (
	cacheMu sync.RWMutex
	cache   = make(map[string]*regexp.Regexp, 64)
)

func getCompiled(pattern string) (*regexp.Regexp, error) {
	cacheMu.RLock()
	re, ok := cache[pattern]
	cacheMu.RUnlock()
	if ok {
		return re, nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	cacheMu.Lock()
	if len(cache) >= maxCacheEntries {
		// 简单清空重建，避免无界增长且无额外链表开销。
		cache = make(map[string]*regexp.Regexp, 64)
	}
	cache[pattern] = re
	cacheMu.Unlock()
	return re, nil
}

// utf8ByteToUTF16Unit 将 UTF-8 字符串的字节偏移映射为 UTF-16 code unit 偏移。
func utf8ByteToUTF16Unit(s string, byteOff int) int {
	if byteOff <= 0 {
		return 0
	}
	if byteOff > len(s) {
		byteOff = len(s)
	}
	units := 0
	for i := 0; i < byteOff; {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
		i += size
	}
	return units
}

// Compile 按 RE2 语法编译正则模式，返回 (ok, canonicalPattern, errMsg)。
func Compile(pattern string) (bool, string, string) {
	if _, err := getCompiled(pattern); err != nil {
		return false, "", "invalid regex pattern: " + err.Error()
	}
	return true, pattern, ""
}

// CompileWithFlags 按 RE2 语法与标准标志（i/m/s）编译正则模式。
func CompileWithFlags(pattern, flags string) (bool, string, string) {
	seenI, seenM, seenS := false, false, false
	var flagBuf strings.Builder
	for i := 0; i < len(flags); i++ {
		switch flags[i] {
		case 'i':
			if seenI {
				return false, "", "duplicate regex flag: i"
			}
			seenI = true
			flagBuf.WriteByte('i')
		case 'm':
			if seenM {
				return false, "", "duplicate regex flag: m"
			}
			seenM = true
			flagBuf.WriteByte('m')
		case 's':
			if seenS {
				return false, "", "duplicate regex flag: s"
			}
			seenS = true
			flagBuf.WriteByte('s')
		default:
			return false, "", "unsupported regex flag: " + flags[i:i+1]
		}
	}
	canonical := pattern
	if flagBuf.Len() > 0 {
		canonical = "(?" + flagBuf.String() + ")" + pattern
	}
	return Compile(canonical)
}

// Pattern 返回正则对象的规范模式。
func Pattern(pattern string) string {
	return pattern
}

// Test 判定输入字符串中是否存在匹配。
func Test(pattern, input string) bool {
	re, err := getCompiled(pattern)
	if err != nil {
		return false
	}
	return re.MatchString(input)
}

// Find 返回首个匹配结果：(matched, text, utf16Start, utf16End, groups)。
func Find(pattern, input string) (bool, string, float64, float64, []string) {
	re, err := getCompiled(pattern)
	if err != nil {
		return false, "", -1, -1, []string{}
	}
	loc := re.FindStringSubmatchIndex(input)
	if loc == nil {
		return false, "", -1, -1, []string{}
	}
	return extractMatch(input, loc)
}

func extractMatch(input string, loc []int) (bool, string, float64, float64, []string) {
	start := utf8ByteToUTF16Unit(input, loc[0])
	end := utf8ByteToUTF16Unit(input, loc[1])
	text := input[loc[0]:loc[1]]
	groupCount := len(loc) / 2
	groups := make([]string, groupCount)
	for i := 0; i < groupCount; i++ {
		gs, ge := loc[2*i], loc[2*i+1]
		if gs >= 0 && ge >= gs {
			groups[i] = input[gs:ge]
		}
	}
	return true, text, float64(start), float64(end), groups
}

// FindAll 返回最多 limit 个非重叠匹配（limit < 0 或 NaN/+Inf 表示全部，limit == 0 返回空）。
// 为保持零反射零嵌套结构体的扁平 ABI，返回平行切片与展平捕获组（groupsFlat + groupLens）。
func FindAll(pattern, input string, limit float64) ([]string, []float64, []float64, []string, []int) {
	re, err := getCompiled(pattern)
	if err != nil {
		return nil, nil, nil, nil, nil
	}
	n := -1
	if !math.IsNaN(limit) && !math.IsInf(limit, 1) {
		if limit <= 0 {
			if limit == 0 {
				return nil, nil, nil, nil, nil
			}
			n = -1
		} else {
			n = int(math.Trunc(limit))
			if n == 0 {
				return nil, nil, nil, nil, nil
			}
		}
	}
	locs := re.FindAllStringSubmatchIndex(input, n)
	if len(locs) == 0 {
		return nil, nil, nil, nil, nil
	}
	texts := make([]string, len(locs))
	starts := make([]float64, len(locs))
	ends := make([]float64, len(locs))
	groupLens := make([]int, len(locs))
	var groupsFlat []string
	for i, loc := range locs {
		_, txt, st, ed, grps := extractMatch(input, loc)
		texts[i] = txt
		starts[i] = st
		ends[i] = ed
		groupLens[i] = len(grps)
		groupsFlat = append(groupsFlat, grps...)
	}
	return texts, starts, ends, groupsFlat, groupLens
}

// Replace 仅替换首个匹配（支持 $1/${1}/$$ 捕获组展开）。
func Replace(pattern, input, replacement string) string {
	re, err := getCompiled(pattern)
	if err != nil {
		return input
	}
	loc := re.FindStringSubmatchIndex(input)
	if loc == nil {
		return input
	}
	var dst []byte
	dst = re.ExpandString(dst, replacement, input, loc)
	return input[:loc[0]] + string(dst) + input[loc[1]:]
}

// ReplaceAll 替换全部非重叠匹配（支持 $1/${1}/$$ 捕获组展开）。
func ReplaceAll(pattern, input, replacement string) string {
	re, err := getCompiled(pattern)
	if err != nil {
		return input
	}
	return re.ReplaceAllString(input, replacement)
}

// Split 按正则拆分输入字符串（limit <= 0 表示全部，否则最多返回 limit 段）。
func Split(pattern, input string, limit float64) []string {
	re, err := getCompiled(pattern)
	if err != nil {
		return []string{input}
	}
	n := -1
	if !math.IsNaN(limit) && !math.IsInf(limit, 1) && limit > 0 {
		n = int(math.Trunc(limit))
		if n < 1 {
			n = -1
		}
	}
	return re.Split(input, n)
}

// Escape 转义字面量中的所有正则元字符。
func Escape(literal string) string {
	return regexp.QuoteMeta(literal)
}
