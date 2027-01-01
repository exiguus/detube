package ytdlp_test

import (
	"errors"
	"syscall"
	"time"
)

const (
	execAttempts   = 50
	execRetryDelay = 10 * time.Millisecond
)

// runWithExecRetry retries only a transient failure to exec a just-written
// test script. Once the script starts, its result is returned unchanged.
func runWithExecRetry(run func() error) error {
	var err error
	for range execAttempts {
		err = run()
		if !errors.Is(err, syscall.ETXTBSY) {
			return err
		}
		time.Sleep(execRetryDelay)
	}
	return err
}
