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

	// 先建全部签名：函数体里的调用可能指向后面才声明的函数。
	funcs := make(map[string]*irFunc, len(m.Functions))
	fnPosMap := make(map[string]irPos, len(m.Functions))
	for _, f := range m.Functions {
		fnPos := pm.funcPos(f)
		if _, dup := funcs[f.Name]; dup {
			return errAtf(fnPos, "NIR 函数 %q 重复", f.Name)
		}
		sym := irLookupLocalSym(f.Name)
		if sym.Def != nil {
			return errAtf(fnPos, "NIR 函数 %q 与包内已有声明冲突", f.Name)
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
		if err := buildBody(fn, f, funcs, support, pm, fnPos, fn.Endlineno); err != nil {
			return errAt(fnPos, err)
		}
	}

	for _, f := range m.Functions {
		irFinalizeFunc(target, funcs[f.Name])
	}
	for _, fn := range support.collOrder {
		irFinalizeFunc(target, fn)
	}

	// Go 可执行程序从 main.main 开始。NIR 入口不叫 main 时生成一个包装
	// 函数转发调用，entry 字段因此真正决定程序从哪里开始。
	if m.Entry != "main" {
		if err := injectMain(target, entry, m.Entry, defaultPos); err != nil {
			return err
		}
	}
	return nil
}

// injectMain 生成 main.main：没有参数、没有返回，函数体只有对 NIR 入口的
// 一次调用。它和用户函数一样直接建成 ir.Func，不生成 Go 源码。
func injectMain(target *irPkg, entry *irFunc, entryName string, pos irPos) error {
	sym := irLookupLocalSym("main")
	if sym.Def != nil {
		return fmt.Errorf("NIR 入口是 %q，但包内已有 main 声明，无法生成入口包装", entryName)
	}
	fn := irCreateFunc(pos, sym, irNewSignature(nil, nil))
	fn.Body = []irNode{irNewCall(pos, entry.Nname, nil)}
	irFinalizeFunc(target, fn)
	return nil
}
