package build

import (
	"github.com/Mahoo12138/tynel/internal/backend/c99"
	"github.com/Mahoo12138/tynel/internal/backend/gofork"
)

func registerBuiltinBackends() {
	gofork.Register()
	c99.Register()
}
