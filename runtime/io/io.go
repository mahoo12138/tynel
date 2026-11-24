// Package rtio 提供 Native ABI v1 @tynel/io 的受控标准流输出实现。
package rtio

import "github.com/Mahoo12138/tynel/runtime/tynelrt"

func WriteStdout(s tynelrt.String)     { tynelrt.WriteStream(tynelrt.Stdout(), s, false) }
func WriteStdoutLine(s tynelrt.String) { tynelrt.WriteStream(tynelrt.Stdout(), s, true) }
func WriteStderr(s tynelrt.String)     { tynelrt.WriteStream(tynelrt.Stderr(), s, false) }
func WriteStderrLine(s tynelrt.String) { tynelrt.WriteStream(tynelrt.Stderr(), s, true) }
