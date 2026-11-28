//go:build tynelapp && tynelprof && tynelprof_cpu

package main

import rtprof "github.com/Mahoo12138/tynel/runtime/prof"

func tynelProfBegin() { rtprof.Begin(rtprof.ModeCPU) }
func tynelProfEnd()   { rtprof.End() }
