package archiver

import (
	"context"
	"time"

	"github.com/exiguus/detube/internal/model"
)

// SetSleep replaces the archiver's sleep function (used in tests to avoid
// real waiting and to record the requested delays).
func (a *Archiver) SetSleep(sleep func(ctx context.Context, d time.Duration) error) {
	a.sleep = sleep
}

// MaxAvatarBytes exposes the avatar size cap for tests.
const MaxAvatarBytes = maxAvatarBytes

// ArchiveAvatar exposes the avatar archiving operation for focused tests.
func (a *Archiver) ArchiveAvatar(
	ctx context.Context,
	channelID string,
	rawURL string,
	existing *model.Channel,
) (string, error) {
	return a.archiveAvatar(ctx, channelID, rawURL, existing)
}
