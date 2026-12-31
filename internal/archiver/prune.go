package archiver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

// pruneChannels deletes the oldest videos of every channel that holds more
// than cfg.MaxKeepPerChannel archived videos. A deleted video loses all its
// media files (video, thumbnail, info.json, subtitles, description) and its
// metadata file; its ID stays in the yt-dlp download archive, so it is never
// downloaded again and the self-heal does not re-queue it (the metadata file
// is gone). Disabled when MaxKeepPerChannel <= 0. Returns the number of
// pruned videos.
func (a *Archiver) pruneChannels(ctx context.Context) (int, error) {
	keep := a.cfg.MaxKeepPerChannel
	if keep <= 0 {
		return 0, nil
	}
	videos, err := a.store.ListVideos()
	if err != nil {
		return 0, fmt.Errorf("list videos: %w", err)
	}
	byChannel := make(map[string][]*model.Video)
	for _, video := range videos {
		if video.Section != model.SectionChannel || video.ChannelID == "" {
			continue
		}
		byChannel[video.ChannelID] = append(byChannel[video.ChannelID], video)
	}
	pruned := 0
	for channelID, list := range byChannel {
		if len(list) <= keep {
			continue
		}
		sortNewestFirst(list)
		for _, video := range list[keep:] {
			if derr := a.deleteVideo(video); derr != nil {
				return pruned, fmt.Errorf("prune video %s: %w", video.ID, derr)
			}
			pruned++
			if a.logger != nil {
				a.logger.InfoContext(ctx, "pruned oldest channel video",
					slog.String("channel", channelID),
					slog.String("video", video.ID),
					slog.String("title", video.Title))
			}
		}
	}
	return pruned, nil
}

// sortNewestFirst sorts videos by upload date descending, then download date
// descending, then ID ascending — the same order the site's newest lists
// use. Videos without an upload date sort last.
func sortNewestFirst(videos []*model.Video) {
	sort.Slice(videos, func(i, j int) bool {
		left, right := videos[i], videos[j]
		if left.UploadDate != right.UploadDate {
			return left.UploadDate > right.UploadDate
		}
		if left.DownloadedAt != right.DownloadedAt {
			return left.DownloadedAt > right.DownloadedAt
		}
		return left.ID < right.ID
	})
}

// deleteVideo removes every media file of one channel-section video (all
// files in the channel's media directory whose name starts with the video
// ID) and the video's metadata file. Missing files are not an error.
func (a *Archiver) deleteVideo(video *model.Video) error {
	dir := filepath.Join(a.store.MediaDir(), "channels", storage.SanitizeName(video.ChannelID))
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read media dir %s: %w", dir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		dot := strings.Index(name, ".")
		// YouTube video IDs contain no dots, so the ID is the file name up
		// to the first dot (same grouping as the media dir scan).
		if dot <= 0 || name[:dot] != video.ID {
			continue
		}
		if rerr := os.Remove(filepath.Join(dir, name)); rerr != nil {
			return fmt.Errorf("remove media file %s: %w", name, rerr)
		}
	}
	if rerr := os.Remove(a.store.VideoPath(video.ID)); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		return fmt.Errorf("remove video metadata: %w", rerr)
	}
	return nil
}
