//go:build !windows

package tool

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Bash children share a dedicated process group, so cancellation also closes
// their inherited stdout/stderr pipes. Bound pipe draining if a child detached.
func configureBashProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = 250 * time.Millisecond
}
