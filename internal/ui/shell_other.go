//go:build !unix

package ui

import "os/exec"

// shellProcessGroup has nothing to do where process groups are not
// available; WaitDelay closes the pipes after the shell is killed.
func shellProcessGroup(cmd *exec.Cmd) {}
