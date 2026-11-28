//go:build tynelapp && tynelprof && tynelprof_mem

package main

import rtprof "github.com/Mahoo12138/tynel/runtime/prof"

func tynelProfBegin() { rtprof.Begin(rtprof.ModeMem) }
func tynelProfEnd()   { rtprof.End() }
