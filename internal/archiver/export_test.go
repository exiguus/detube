package archiver

import (
	"context"
	"time"

	"github.com/exiguus/detube/internal/model"
)

func (a *Archiver) SetSleep(sleep func(ctx context.Context, d time.Duration) error) {
	a.sleep = sleep
}

const MaxAvatarBytes = maxAvatarBytes

func (a *Archiver) ArchiveAvatar(
	ctx context.Context,
	channelID string,
	rawURL string,
	existing *model.Channel,
) (string, error) {
	return a.archiveAvatar(ctx, channelID, rawURL, existing)
}

func (a *Archiver) HealArchive(videos []*model.Video) error {
	return a.healArchive(videos)
}

func (a *Archiver) ScanDir(ctx context.Context, dir, section string) error {
	return a.scanDir(ctx, dir, section)
}

type VideoIDSet = videoIDSet

func NewVideoIDSet(ids []string) VideoIDSet {
	set := make(VideoIDSet, len(ids))
	for _, videoID := range ids {
		set[videoID] = struct{}{}
	}
	return set
}

func VideoOwnsFile(name, videoID string, channelIDs VideoIDSet) bool {
	return videoOwnsFile(name, videoID, channelIDs)
}

func (a *Archiver) DeleteVideo(video *model.Video, channelIDs []string) error {
	return a.deleteVideo(video, NewVideoIDSet(channelIDs))
}

func SleepContext(ctx context.Context, delay time.Duration) error {
	return sleepContext(ctx, delay)
}
