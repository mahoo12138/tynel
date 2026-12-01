//go:build tynelgc

package tynel

import (
	"errors"
	"fmt"
	"os"

	"cmd/compile/internal/ir"
)

// Inject 在包加载完成与 ABI 包装生成后把 NIR 中的函数加入编译目标。没有设置
// TYNEL_NIR 或当前不是 main 包时什么也不做，普通 Go 构建因此不受影响。
func Inject(target *ir.Package) {
	path := os.Getenv("TYNEL_NIR")
	if path == "" {
		return
	}
	if debug := os.Getenv("TYNEL_DEBUG"); debug != "" {
		fmt.Fprintf(os.Stderr, "tynel bridge: pkgpath=%q pkgname=%q nir=%q\n", irPkgPath(), irLocalPkgName(), path)
	}
	if irLocalPkgName() != "main" {
		return
	}
	if err := inject(target, path); err != nil {
		// 输入不合法按普通编译错误上报，不用内部故障的措辞；若坏节点带合法
		// NIR Pos，则把错误定位到对应的源码文件与行列。
		errPos := irDefaultPos()
		var pe *posError
		if errors.As(err, &pe) {
			errPos = pe.pos
		}
		irReportError(errPos, "tynel bridge: %v", err)
	}
}

func inject(target *irPkg, path string) error {
	m, err := loadModuleFile(path)
	if err != nil {
		return err
	}

	defaultPos := irDefaultPos()
	pm := newPosMapper(m)

	support, err := loadSupport(m.Types)
	if err != nil {
		return err
	}

	profBegin, profEnd, err := lookupProfileHooks()
	if err != nil {
		return err
	}
	profEnabled := profBegin != nil && profEnd != nil
	needsMainWrapper := m.Entry != "main" || profEnabled || moduleHasThrow(m)

	// 先建全部包级全局常量槽位（由入口或 __init 按拓扑顺序初始化一次）。
	globals := make(map[string]*irName, len(m.Globals))
	for _, g := range m.Globals {
		gPos := pm.resolve(g.Pos, defaultPos)
		if g.Name == "" {
			return errAtf(gPos, "NIR 全局槽位缺少 name")
		}
		if _, dup := globals[g.Name]; dup {
			return errAtf(gPos, "NIR 全局槽位 %q 重复", g.Name)
		}
		gt, err := goType(g.Type, support)
		if err != nil {
			return errAtf(gPos, "NIR 全局槽位 %q 类型：%w", g.Name, err)
		}
		goName := "_tynel_g_" + g.Name
		sym := irLookupLocalSym(goName)
		if sym.Def != nil {
			return errAtf(gPos, "NIR 全局槽位 %q 与包内已有声明冲突", goName)
		}
		globals[g.Name] = irCreateGlobal(target, gPos, sym, gt)
	}

	// 先建全部签名：函数体里的调用可能指向后面才声明的函数。
	funcs := make(map[string]*irFunc, len(m.Functions))
	fnPosMap := make(map[string]irPos, len(m.Functions))
	for _, f := range m.Functions {
		fnPos := pm.funcPos(f)
		if _, dup := funcs[f.Name]; dup {
			return errAtf(fnPos, "NIR 函数 %q 重复", f.Name)
		}
		goName := f.Name
		if needsMainWrapper && f.Name == "main" && m.Entry == "main" {
			// 需要顶层异常拦截或采样启停包装时，保留 Go main 作为包装入口，NIR 原 main 迁至内部入口名。
			goName = "_tynel_entry_main"
		}
		sym := irLookupLocalSym(goName)
		if sym.Def != nil {
			return errAtf(fnPos, "NIR 函数 %q 与包内已有声明冲突", goName)
		}
		sig, err := signature(f, fnPos, pm, support)
		if err != nil {
			return errAt(fnPos, err)
		}
		fn := irCreateFunc(fnPos, sym, sig)
		irSetFuncEndPos(fn, pm.funcEndPos(f, fnPos))
		funcs[f.Name] = fn
		fnPosMap[f.Name] = fnPos
	}

	// bridge/go/run 不经 compiler/nir 验证，入口的最基本规则在这里兜底：
	// 存在、没有参数、返回 void。完整语义校验仍只在 compiler/nir。
	if m.Entry == "" {
		return fmt.Errorf("NIR 缺少 entry 字段")
	}
	entry, ok := funcs[m.Entry]
	if !ok {
		return fmt.Errorf("NIR 入口函数 %q 不存在", m.Entry)
	}
	if sig := entry.Type(); len(sig.Params()) != 0 || len(sig.Results()) != 0 {
		return errAtf(fnPosMap[m.Entry], "NIR 入口函数 %q 必须没有参数且返回 void", m.Entry)
	}

	for _, f := range m.Functions {
		fnPos := fnPosMap[f.Name]
		fn := funcs[f.Name]
		if err := buildBody(target, fn, f, funcs, globals, support, pm, fnPos, fn.Endlineno); err != nil {
			return errAt(fnPos, err)
		}
	}

	for _, f := range m.Functions {
		irFinalizeFunc(target, funcs[f.Name])
	}
	for _, fn := range support.collOrder {
		irFinalizeFunc(target, fn)
	}

	// Go 可执行程序从 main.main 开始。当 NIR 入口不叫 main、启用采样或模块包含 throw 时，
	// 生成 main 入口包装转发调用并通过 tynelErrorRunMain 拦截未捕获语言级 Error（退出码 8）；
	// 不含 throw 的普通程序保持零包装开销，保留原始 main.main 源码位置映射。
	if needsMainWrapper {
		if err := injectMain(target, entry, m.Entry, defaultPos, support, profBegin, profEnd); err != nil {
			return err
		}
	}
	return nil
}

func lookupProfileHooks() (begin, end *irName, err error) {
	b, hasBegin := irLookupSupportName("tynelProfBegin")
	e, hasEnd := irLookupSupportName("tynelProfEnd")
	if hasBegin != hasEnd {
		return nil, nil, fmt.Errorf("固定支持声明 tynelProfBegin 与 tynelProfEnd 必须成对存在")
	}
	if !hasBegin {
		return nil, nil, nil
	}
	return b, e, nil
}

// injectMain 生成 main.main：没有参数、没有返回；通过 tynelErrorRunMain 包裹
// NIR 入口函数，启用采样支持时在前后包裹 tynelProfBegin / tynelProfEnd。它和
// 用户函数一样直接建成 ir.Func，不生成 Go 源码。
func injectMain(target *irPkg, entry *irFunc, entryName string, pos irPos, support *supportSymbols, profBegin, profEnd *irName) error {
	sym := irLookupLocalSym("main")
	if sym.Def != nil {
		return fmt.Errorf("NIR 入口是 %q，但包内已有 main 声明，无法生成入口包装", entryName)
	}
	fn := irCreateFunc(pos, sym, irNewSignature(nil, nil))
	var body []irNode
	if profBegin != nil {
		body = append(body, irNewCall(pos, profBegin, nil))
	}
	body = append(body, irNewCall(pos, support.errorRunMain, []irNode{entry.Nname}))
	if profEnd != nil {
		body = append(body, irNewCall(pos, profEnd, nil))
	}
	fn.Body = body
	irFinalizeFunc(target, fn)
	return nil
}
