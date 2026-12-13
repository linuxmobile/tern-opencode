//go:build !linux && !darwin

package main

import "errors"

func execReplace(path string, args []string) error {
	return errors.New("native shim unsupported on this platform; run opencode directly")
}
