//go:build darwin && arm64

package app

import (
	"github.com/Mahoo12138/tynel/runtime/platform"
	"github.com/Mahoo12138/tynel/runtime/platform/darwin"
)

func init() {
	RegisterDefaultBackend(func() platform.Backend {
		return darwin.New()
	})
}
