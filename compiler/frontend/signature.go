package frontend

// Arity 是一次调用允许的实参数量范围。Required 是必填参数个数，Total 是形参
// 总数，Variadic 表示尾部带剩余参数（...args: T[]），不设上界。
//
// 这是事实校验与能力检查唯一的参数数量规则。两边都调用 ArityOf，不再各自
// 写一遍 len(args) != len(params)，免得一边放开、另一边还卡着。
type Arity struct {
	Required int
	Total    int
	Variadic bool
}

// Allows 报告 got 个实参是否落在允许范围内。
func (a Arity) Allows(got int) bool {
	if a.Variadic {
		return got >= a.Required
	}
	return got >= a.Required && got <= a.Total
}

// ArityOf 按声明表算出函数的实参数量范围。
//
// 下界取「最后一个必填参数的下标 + 1」。这样 `f(a: number = 1, b: number)`
// 的第一个参数虽然带默认值，后面还有必填参数，调用时仍要传两个值——
// TypeScript 要求显式传 undefined，不能省略。尾部剩余参数允许传 0 个及
// 以上实参，记为 Variadic=true。
func (f *Facts) ArityOf(callee *Declaration) Arity {
	total := len(callee.Parameters)
	required := 0
	variadic := false
	for i, id := range callee.Parameters {
		param, ok := f.Declaration(id)
		if ok && param.Rest {
			variadic = true
			continue
		}
		if ok && (param.Optional || param.HasDefault) {
			continue
		}
		required = i + 1
	}
	return Arity{Required: required, Total: total, Variadic: variadic}
}
