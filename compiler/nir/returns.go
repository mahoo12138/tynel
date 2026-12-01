package nir

// BlockReturns 报告一个语句块是否在每条路径上都以 return 结束。
//
// 判定是结构性的：一条 return 直接结束；if 只有在 then 与 else 都存在且都
// 结束时才结束。let、print、discard 不改变控制流。return 之后还有语句时，
// 后面的语句不可达，但块本身已经结束——不可达语句仍保留在 NIR 里，由后端
// 决定是否生成。
func BlockReturns(stmts []Stmt) bool {
	for i := range stmts {
		if stmtReturns(&stmts[i]) {
			return true
		}
	}
	return false
}

func stmtReturns(s *Stmt) bool {
	switch s.Op {
	case OpReturn, OpThrow:
		return true
	case OpIf:
		return len(s.Then) > 0 && len(s.Else) > 0 &&
			BlockReturns(s.Then) && BlockReturns(s.Else)
	case OpWhile:
		// 条件恒为真的循环不会自然结束；如果循环体每条路径都 return 且不通过
		// break 跳出当前循环，这个循环本身也一定以 return 结束。源级返回路径由
		// TypeScript 先行检查；这里补上降低后 while(true) 与 switch 的静态形状。
		return conditionTrue(s.Cond) && BlockReturns(s.Body) && !blockBreaksTo(s.Body, s.ID)
	case OpTry:
		if s.HasFinally && BlockReturns(s.Finally) {
			return true
		}
		if s.HasCatch {
			return BlockReturns(s.Body) && BlockReturns(s.Catch)
		}
		return BlockReturns(s.Body)
	}
	return false
}

// blockBreaksTo 报告语句块在可达路径上是否存在指向 target 的 break。
// 一旦某条语句必然 return，其后的不可达语句不再检查。
func blockBreaksTo(stmts []Stmt, target int) bool {
	for i := range stmts {
		s := &stmts[i]
		if stmtBreaksTo(s, target) {
			return true
		}
		if stmtReturns(s) {
			return false
		}
	}
	return false
}

func stmtBreaksTo(s *Stmt, target int) bool {
	switch s.Op {
	case OpBreak:
		return s.Target == target
	case OpIf:
		return blockBreaksTo(s.Then, target) || blockBreaksTo(s.Else, target)
	case OpWhile:
		return blockBreaksTo(s.Body, target)
	case OpTry:
		if blockBreaksTo(s.Body, target) {
			return true
		}
		if s.HasCatch && blockBreaksTo(s.Catch, target) {
			return true
		}
		if s.HasFinally && blockBreaksTo(s.Finally, target) {
			return true
		}
	}
	return false
}

// conditionTrue 报告一个条件表达式是否恒为 true。降低器生成的 do...while
// 外层循环使用 bool true，这里只需识别这个形状。
func conditionTrue(e *Expr) bool {
	return e != nil && e.Op == OpBool && string(e.Value) == "true"
}

// FirstMissingReturn 返回第一条没有 return 的路径上的位置。nil 表示所有路径
// 都以 return 结束。空块没有位置，调用方应先用 BlockReturns 判断。
func FirstMissingReturn(stmts []Stmt) *Pos {
	for i := range stmts {
		s := &stmts[i]
		switch s.Op {
		case OpReturn, OpThrow:
			return nil
		case OpIf:
			if len(s.Then) == 0 || len(s.Else) == 0 {
				return s.Pos
			}
			if p := FirstMissingReturn(s.Then); p != nil {
				return p
			}
			if p := FirstMissingReturn(s.Else); p != nil {
				return p
			}
			return nil
		case OpTry:
			if stmtReturns(s) {
				return nil
			}
			if !BlockReturns(s.Body) {
				if p := FirstMissingReturn(s.Body); p != nil {
					return p
				}
				return s.Pos
			}
			if s.HasCatch && !BlockReturns(s.Catch) {
				if p := FirstMissingReturn(s.Catch); p != nil {
					return p
				}
				return s.Pos
			}
		}
	}
	if len(stmts) > 0 {
		return stmts[len(stmts)-1].Pos
	}
	return nil
}
