// Package rtpath 提供 Native ABI v1 @tynel/path 的 POSIX 纯词法 UTF-16 路径实现。
package rtpath

import "github.com/Mahoo12138/tynel/runtime/tynelrt"

var (
	unitsDot    = []uint16{'.'}
	unitsDotDot = []uint16{'.', '.'}
	unitsSlash  = []uint16{'/'}
)

func IsAbsolute(p tynelrt.String) bool {
	u := p.Units()
	return len(u) > 0 && u[0] == '/'
}

func splitSegments(u []uint16) (isAbs bool, trailingSlash bool, stack [][]uint16) {
	if len(u) == 0 {
		return false, false, nil
	}
	isAbs = u[0] == '/'
	trailingSlash = u[len(u)-1] == '/'
	start := 0
	for i := 0; i <= len(u); i++ {
		if i == len(u) || u[i] == '/' {
			seg := u[start:i]
			start = i + 1
			if len(seg) == 0 || tynelrt.UnitsEqual(seg, unitsDot) {
				continue
			}
			if tynelrt.UnitsEqual(seg, unitsDotDot) {
				if len(stack) > 0 && !tynelrt.UnitsEqual(stack[len(stack)-1], unitsDotDot) {
					stack = stack[:len(stack)-1]
				} else if !isAbs {
					stack = append(stack, unitsDotDot)
				}
				continue
			}
			stack = append(stack, seg)
		}
	}
	return isAbs, trailingSlash, stack
}

func buildNormalized(isAbs, keepTrailing bool, stack [][]uint16) []uint16 {
	var out []uint16
	if isAbs {
		out = append(out, '/')
		for i, seg := range stack {
			if i > 0 {
				out = append(out, '/')
			}
			out = append(out, seg...)
		}
		if len(stack) > 0 && keepTrailing {
			out = append(out, '/')
		}
		return out
	}
	if len(stack) == 0 {
		if keepTrailing {
			return []uint16{'.', '/'}
		}
		return []uint16{'.'}
	}
	for i, seg := range stack {
		if i > 0 {
			out = append(out, '/')
		}
		out = append(out, seg...)
	}
	if keepTrailing {
		out = append(out, '/')
	}
	return out
}

func Normalize(p tynelrt.String) tynelrt.String {
	u := p.Units()
	if len(u) == 0 {
		return tynelrt.StringFromUTF8(".")
	}
	isAbs, trailing, stack := splitSegments(u)
	return tynelrt.StringFromUnits(buildNormalized(isAbs, trailing, stack))
}

func joinSlice(parts []tynelrt.String) tynelrt.String {
	var joined []uint16
	for _, part := range parts {
		u := part.Units()
		if len(u) == 0 {
			continue
		}
		if len(joined) > 0 {
			joined = append(joined, '/')
		}
		joined = append(joined, u...)
	}
	if len(joined) == 0 {
		return tynelrt.StringFromUTF8(".")
	}
	isAbs, trailing, stack := splitSegments(joined)
	return tynelrt.StringFromUnits(buildNormalized(isAbs, trailing, stack))
}

func Join(a, b tynelrt.String) tynelrt.String {
	return joinSlice([]tynelrt.String{a, b})
}

func JoinAll(parts []tynelrt.String) tynelrt.String {
	return joinSlice(parts)
}

func Dirname(p tynelrt.String) tynelrt.String {
	u := p.Units()
	if len(u) == 0 {
		return tynelrt.StringFromUTF8(".")
	}
	hasRoot := u[0] == '/'
	end := -1
	matchedSlash := true
	for i := len(u) - 1; i >= 1; i-- {
		if u[i] == '/' {
			if !matchedSlash {
				end = i
				break
			}
		} else {
			matchedSlash = false
		}
	}
	if end == -1 {
		if hasRoot {
			return tynelrt.StringFromUTF8("/")
		}
		return tynelrt.StringFromUTF8(".")
	}
	return tynelrt.CopyUnits(u[:end])
}

func baseRange(u []uint16) (start, end int) {
	if len(u) == 0 {
		return 0, 0
	}
	end = -1
	start = 0
	matchedSlash := true
	for i := len(u) - 1; i >= 0; i-- {
		if u[i] == '/' {
			if !matchedSlash {
				start = i + 1
				break
			}
		} else if end == -1 {
			matchedSlash = false
			end = i + 1
		}
	}
	if end == -1 {
		return 0, 0
	}
	return start, end
}

func Basename(p tynelrt.String) tynelrt.String {
	u := p.Units()
	start, end := baseRange(u)
	return tynelrt.CopyUnits(u[start:end])
}

func BasenameWithoutExt(p, ext tynelrt.String) tynelrt.String {
	u := p.Units()
	start, end := baseRange(u)
	base := u[start:end]
	eu := ext.Units()
	if len(eu) > 0 && len(base) >= len(eu) && tynelrt.UnitsEqual(base[len(base)-len(eu):], eu) {
		return tynelrt.CopyUnits(base[:len(base)-len(eu)])
	}
	return tynelrt.CopyUnits(base)
}

func extSpan(u []uint16, startPart int) (extStart, extEnd int) {
	startDot := -1
	end := -1
	matchedSlash := true
	preDotState := 0
	for i := len(u) - 1; i >= startPart; i-- {
		c := u[i]
		if c == '/' {
			if !matchedSlash {
				startPart = i + 1
				break
			}
			continue
		}
		if end == -1 {
			matchedSlash = false
			end = i + 1
		}
		if c == '.' {
			if startDot == -1 {
				startDot = i
			} else if preDotState != 1 {
				preDotState = 1
			}
		} else if startDot != -1 {
			preDotState = -1
		}
	}
	if startDot == -1 || end == -1 || preDotState == 0 ||
		(preDotState == 1 && startDot == end-1 && startDot == startPart+1) {
		return end, end
	}
	return startDot, end
}

func Extname(p tynelrt.String) tynelrt.String {
	u := p.Units()
	s, e := extSpan(u, 0)
	if s < 0 || s >= e {
		return tynelrt.String{}
	}
	return tynelrt.CopyUnits(u[s:e])
}

func ResolveFrom(base, target tynelrt.String) tynelrt.String {
	bu, tu := base.Units(), target.Units()
	var src []uint16
	if len(tu) > 0 && tu[0] == '/' {
		src = tu
	} else {
		switch {
		case len(bu) > 0 && len(tu) > 0:
			src = make([]uint16, 0, len(bu)+1+len(tu))
			src = append(src, bu...)
			src = append(src, '/')
			src = append(src, tu...)
		case len(bu) > 0:
			src = bu
		default:
			src = tu
		}
	}
	if len(src) == 0 {
		return tynelrt.StringFromUTF8(".")
	}
	isAbs, _, stack := splitSegments(src)
	return tynelrt.StringFromUnits(buildNormalized(isAbs, false, stack))
}

func Relative(from, to tynelrt.String) tynelrt.String {
	fu, tu := from.Units(), to.Units()
	absFrom, _, fromStack := splitSegments(fu)
	absTo, _, toStack := splitSegments(tu)
	if absFrom != absTo || (!absFrom && len(fromStack) > 0 && tynelrt.UnitsEqual(fromStack[0], unitsDotDot)) {
		return tynelrt.StringFromUnits(buildNormalized(absTo, false, toStack))
	}
	common := 0
	for common < len(fromStack) && common < len(toStack) && tynelrt.UnitsEqual(fromStack[common], toStack[common]) {
		common++
	}
	var out []uint16
	for i := common; i < len(fromStack); i++ {
		if len(out) > 0 {
			out = append(out, '/')
		}
		out = append(out, unitsDotDot...)
	}
	for i := common; i < len(toStack); i++ {
		if len(out) > 0 {
			out = append(out, '/')
		}
		out = append(out, toStack[i]...)
	}
	return tynelrt.StringFromUnits(out)
}

func Parse(p tynelrt.String) (root, dir, base, ext, name tynelrt.String) {
	u := p.Units()
	if len(u) == 0 {
		return
	}
	isAbs := u[0] == '/'
	startPart := 0
	if isAbs {
		root = tynelrt.StringFromUnits(append([]uint16(nil), unitsSlash...))
		startPart = 1
	}
	end := -1
	startDot := -1
	startSlash := 0
	preDotState := 0
	matchedSlash := true
	for i := len(u) - 1; i >= startPart; i-- {
		c := u[i]
		if c == '/' {
			if !matchedSlash {
				startSlash = i + 1
				break
			}
			continue
		}
		if end == -1 {
			matchedSlash = false
			end = i + 1
		}
		if c == '.' {
			if startDot == -1 {
				startDot = i
			} else if preDotState != 1 {
				preDotState = 1
			}
		} else if startDot != -1 {
			preDotState = -1
		}
	}
	if end != -1 {
		baseStart := startSlash
		if baseStart < startPart {
			baseStart = startPart
		}
		hasValidExt := startDot != -1 && preDotState != 0 && !(preDotState == 1 && startDot == end-1 && startDot == baseStart+1)
		if hasValidExt {
			name = tynelrt.CopyUnits(u[baseStart:startDot])
			ext = tynelrt.CopyUnits(u[startDot:end])
		} else {
			name = tynelrt.CopyUnits(u[baseStart:end])
		}
		base = tynelrt.CopyUnits(u[baseStart:end])
	}
	if isAbs && startSlash <= 1 {
		dir = tynelrt.StringFromUnits(append([]uint16(nil), unitsSlash...))
	} else if startSlash > startPart {
		dir = tynelrt.CopyUnits(u[:startSlash-1])
	}
	return root, dir, base, ext, name
}

func Format(root, dir, base, ext, name tynelrt.String) tynelrt.String {
	du := dir.Units()
	if len(du) == 0 {
		du = root.Units()
	}
	bu := base.Units()
	if len(bu) == 0 {
		nu, eu := name.Units(), ext.Units()
		bu = make([]uint16, 0, len(nu)+1+len(eu))
		bu = append(bu, nu...)
		if len(eu) > 0 {
			if eu[0] != '.' {
				bu = append(bu, '.')
			}
			bu = append(bu, eu...)
		}
	}
	if len(du) == 0 {
		return tynelrt.CopyUnits(bu)
	}
	ru := root.Units()
	if tynelrt.UnitsEqual(du, ru) {
		out := make([]uint16, 0, len(du)+len(bu))
		out = append(out, du...)
		out = append(out, bu...)
		return tynelrt.StringFromUnits(out)
	}
	out := make([]uint16, 0, len(du)+1+len(bu))
	out = append(out, du...)
	out = append(out, '/')
	out = append(out, bu...)
	return tynelrt.StringFromUnits(out)
}
