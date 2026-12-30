//go:build !windows

package engine

import (
	"os/exec"
	"syscall"
)

func quiet(*exec.Cmd) {}

// killTree also stops the programs that c started.
func killTree(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
}
