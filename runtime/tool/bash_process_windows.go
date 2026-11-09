//go:build windows

package tool

import (
	"os/exec"
	"time"
)

func configureBashProcess(cmd *exec.Cmd) {
	// Keep the existing Windows cancellation path and bound inherited pipe reads.
	cmd.WaitDelay = 250 * time.Millisecond
}
