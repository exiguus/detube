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
)

// videoIDSet provides constant-time ownership lookups at filename dot
// boundaries. It is built once per pruned channel, not once per file.
type videoIDSet map[string]struct{}

// pruneChannels deletes the oldest videos of every channel beyond
// cfg.MaxKeepPerChannel. A pruned video's ID stays in the yt-dlp download
// archive, so it is never downloaded again and self-heal does not re-queue it.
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
		videoIDs := make(videoIDSet, len(list))
		for _, video := range list {
			videoIDs[video.ID] = struct{}{}
		}
		sortNewestFirst(list)
		for _, video := range list[keep:] {
			if derr := a.deleteVideo(video, videoIDs); derr != nil {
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

// sortNewestFirst orders videos like the site's newest lists; videos without
// an upload date sort last.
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

// videoOwnsFile reports whether name belongs to videoID, matching the
// scanner: known names use mediaFileID, other sidecars the longest known
// video ID prefix within the same channel.
func videoOwnsFile(name, videoID string, channelIDs videoIDSet) bool {
	if owner, _, ok := mediaFileID(name); ok {
		return owner == videoID
	}
	if !strings.HasPrefix(name, videoID+".") {
		return false
	}
	owner := videoID
	for offset := 0; offset < len(name); {
		dot := strings.IndexByte(name[offset:], '.')
		if dot < 0 {
			break
		}
		dotIndex := offset + dot
		candidate := name[:dotIndex]
		if len(candidate) > len(owner) {
			if _, exists := channelIDs[candidate]; exists {
				owner = candidate
			}
		}
		offset = dotIndex + 1
	}
	return owner == videoID
}

// deleteVideo removes a video's media, sidecars and metadata from both
// canonical and legacy channel directories.
func (a *Archiver) deleteVideo(video *model.Video, channelIDs videoIDSet) error {
	for _, dir := range a.store.ChannelMediaDirs(video.ChannelID) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("read media dir %s: %w", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !videoOwnsFile(entry.Name(), video.ID, channelIDs) {
				continue
			}
			if rerr := os.Remove(filepath.Join(dir, entry.Name())); rerr != nil {
				return fmt.Errorf("remove media file %s: %w", entry.Name(), rerr)
			}
		}
	}
	if rerr := a.store.RemoveVideo(video.ID); rerr != nil {
		return fmt.Errorf("remove video metadata: %w", rerr)
	}
	return nil
}
