//go:build linux || darwin

package main

import (
	"os"
	"syscall"
)

func execReplace(path string, args []string) error {
	argv := append([]string{path}, args...)
	return syscall.Exec(path, argv, os.Environ())
}
