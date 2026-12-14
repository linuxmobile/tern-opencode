//go:build unix

package ui

import (
	"os/exec"
	"syscall"
)

// shellProcessGroup puts the shell in its own process group and makes
// a timeout kill the whole group, grandchildren included.
func shellProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
