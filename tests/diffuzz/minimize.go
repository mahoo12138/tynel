package diffuzz

// Minimize 使用 1-minimal Delta Debugging（ddmin）对失败的程序执行语句级与顶层声明级最小化，
// 保持失败预言 fails(candidate.Render()) == true，同时输出尽可能短小的复现用例。
func Minimize(prog Program, fails func(src string) bool) Program {
	if !fails(prog.Render()) {
		return prog
	}
	cur := cloneProgram(prog)

	// 阶段 1：对 MainStmts 执行经典 ddmin（二分块裁剪 -> 粒度细化直到 1-minimal）
	if len(cur.MainStmts) > 0 {
		cur.MainStmts = ddminSlice(cur.MainStmts, func(sub []string) bool {
			cand := cloneProgram(cur)
			cand.MainStmts = sub
			return fails(cand.Render())
		})
	}

	// 阶段 2：裁剪不再被 MainStmts / Epilogue 引用的顶层声明
	for i := len(cur.TopDecls) - 1; i >= 0; i-- {
		cand := cloneProgram(cur)
		cand.TopDecls = append(append([]TopDecl(nil), cur.TopDecls[:i]...), cur.TopDecls[i+1:]...)
		if fails(cand.Render()) {
			cur = cand
		}
	}

	return cur
}

func ddminSlice(items []string, test func([]string) bool) []string {
	cur := append([]string(nil), items...)
	// 先尝试空切片
	if test(nil) {
		return nil
	}
	n := 2
	for len(cur) >= 2 {
		if n > len(cur) {
			n = len(cur)
		}
		chunkSize := (len(cur) + n - 1) / n
		reduced := false

		// 1. 尝试保留单个子块
		for i := 0; i < len(cur); i += chunkSize {
			end := i + chunkSize
			if end > len(cur) {
				end = len(cur)
			}
			sub := append([]string(nil), cur[i:end]...)
			if len(sub) < len(cur) && test(sub) {
				cur = sub
				n = 2
				reduced = true
				break
			}
		}
		if reduced {
			continue
		}

		// 2. 尝试移除单个子块（保留补集）
		for i := 0; i < len(cur); i += chunkSize {
			end := i + chunkSize
			if end > len(cur) {
				end = len(cur)
			}
			comp := make([]string, 0, len(cur)-(end-i))
			comp = append(comp, cur[:i]...)
			comp = append(comp, cur[end:]...)
			if len(comp) < len(cur) && test(comp) {
				cur = comp
				if n > 2 {
					n--
				}
				reduced = true
				break
			}
		}
		if reduced {
			continue
		}

		if n >= len(cur) {
			break
		}
		n *= 2
	}
	return cur
}

func cloneProgram(p Program) Program {
	return Program{
		Seed:      p.Seed,
		TopDecls:  append([]TopDecl(nil), p.TopDecls...),
		Prelude:   append([]string(nil), p.Prelude...),
		MainStmts: append([]string(nil), p.MainStmts...),
		Epilogue:  append([]string(nil), p.Epilogue...),
	}
}
