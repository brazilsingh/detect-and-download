package engine

import (
	"os/exec"
	"strconv"
	"syscall"
)

// quiet keeps a console window from flashing up.
func quiet(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// killTree also stops the programs that c started.
func killTree(c *exec.Cmd) {
	c.Cancel = func() error {
		k := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(c.Process.Pid))
		quiet(k)
		if k.Run() != nil {
			return c.Process.Kill()
		}
		return nil
	}
}
