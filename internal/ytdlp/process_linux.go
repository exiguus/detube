//go:build linux

package ytdlp

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const processWaitDelay = 5 * time.Second

// configureCommand places yt-dlp and its post-processors in a separate
// process group so cancellation reaches ffmpeg and other children as well.
func configureCommand(cmd *exec.Cmd, waitDelay time.Duration) {
	cmd.WaitDelay = waitDelay
	procAttr := new(syscall.SysProcAttr)
	procAttr.Setpgid = true
	cmd.SysProcAttr = procAttr
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			if errors.Is(err, syscall.ESRCH) {
				return os.ErrProcessDone
			}
			return fmt.Errorf("kill yt-dlp process group: %w", err)
		}
		return nil
	}
}
