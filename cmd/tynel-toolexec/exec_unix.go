//go:build unix

package main

import (
	"os"
	"syscall"
)

func execRouted(execPath string, args []string) error {
	argv := make([]string, 0, len(args)+1)
	argv = append(argv, execPath)
	argv = append(argv, args...)
	return syscall.Exec(execPath, argv, os.Environ())
}
