//go:build !linux

package ytdlp

import (
	"os/exec"
	"time"
)

const processWaitDelay = 5 * time.Second

// configureCommand bounds pipe and shutdown waiting on non-Linux systems.
// CommandContext retains its default direct-child cancellation there.
func configureCommand(cmd *exec.Cmd, waitDelay time.Duration) {
	cmd.WaitDelay = waitDelay
}
