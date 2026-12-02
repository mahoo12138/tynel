package main

import (
	"github.com/Mahoo12138/tynel/internal/backend/c99"
	"github.com/Mahoo12138/tynel/internal/backend/gofork"
)

// registerBuiltinBackends 显式注册编译进正式 CLI 的全部内置原生后端。
func registerBuiltinBackends() {
	gofork.Register()
	c99.Register()
}
