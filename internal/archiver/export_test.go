package archiver

import (
	"context"
	"time"
)

// SetSleep replaces the archiver's sleep function (used in tests to avoid
// real waiting and to record the requested delays).
func (a *Archiver) SetSleep(sleep func(ctx context.Context, d time.Duration) error) {
	a.sleep = sleep
}
