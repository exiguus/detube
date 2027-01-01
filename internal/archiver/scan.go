package archiver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
	"github.com/exiguus/detube/internal/ytdlp"
)

type scannedFile struct {
	infoPath  string
	mediaPath string
	thumbPath string
}

func (a *Archiver) scanDir(ctx context.Context, dir string, section string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read media dir %s: %w", dir, err)
	}
	for videoID, group := range groupByVideoID(entries) {
		if group.infoPath == "" {
			continue
		}
		if uerr := a.upsertVideo(ctx, videoID, group, dir, section); uerr != nil {
			return uerr
		}
	}
	return nil
}

type mediaFileKind uint8

const (
	mediaFileUnknown mediaFileKind = iota
	mediaFileInfo
	mediaFileAudioVideo
	mediaFileThumbnail
)

// mediaFileID extracts the complete video ID by removing a known suffix;
// unlike first-dot splitting this also works for IDs containing dots.
func mediaFileID(name string) (string, mediaFileKind, bool) {
	if strings.HasSuffix(name, ".info.json") {
		videoID := strings.TrimSuffix(name, ".info.json")
		if videoID == "" {
			return "", mediaFileUnknown, false
		}
		return videoID, mediaFileInfo, true
	}
	extension := filepath.Ext(name)
	videoID := strings.TrimSuffix(name, extension)
	if videoID == "" {
		return "", mediaFileUnknown, false
	}
	ext := strings.ToLower(strings.TrimPrefix(extension, "."))
	switch {
	case storage.IsVideoAudioExt(ext):
		return videoID, mediaFileAudioVideo, true
	case isImageExt(ext):
		return videoID, mediaFileThumbnail, true
	default:
		return "", mediaFileUnknown, false
	}
}

func groupByVideoID(entries []os.DirEntry) map[string]*scannedFile {
	groups := make(map[string]*scannedFile)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		videoID, kind, ok := mediaFileID(name)
		if !ok {
			continue
		}
		group := groups[videoID]
		if group == nil {
			group = &scannedFile{infoPath: "", mediaPath: "", thumbPath: ""}
			groups[videoID] = group
		}
		switch kind {
		case mediaFileUnknown:
			continue
		case mediaFileInfo:
			group.infoPath = name
		case mediaFileAudioVideo:
			group.mediaPath = name
		case mediaFileThumbnail:
			group.thumbPath = name
		}
	}
	return groups
}

func isImageExt(ext string) bool {
	switch ext {
	case "jpg", "jpeg", "png", "webp", "avif", "gif":
		return true
	default:
		return false
	}
}

// The first archive wins: an existing video keeps its original section and
// download timestamp. New metadata without a complete media file is skipped.
func (a *Archiver) upsertVideo(
	ctx context.Context,
	fallbackID string,
	group *scannedFile,
	dir string,
	section string,
) error {
	data, err := os.ReadFile(filepath.Join(dir, group.infoPath))
	if err != nil {
		return fmt.Errorf("read info json %s: %w", group.infoPath, err)
	}
	info, err := ytdlp.ParseInfoJSON(data)
	if err != nil {
		a.logWarn(ctx, "skipping unparseable info json",
			slog.String("file", group.infoPath), slog.Any("err", err))
		return nil
	}
	// Playlist-level info.json files (_type "playlist") are not videos: skip
	// them defensively; existing data directories may still contain them
	// although the runner passes --no-write-playlist-metafiles.
	if info.Type != "" && info.Type != "video" {
		a.logWarn(ctx, "skipping non-video info json",
			slog.String("file", group.infoPath), slog.String("type", info.Type))
		return nil
	}
	videoID := info.ID
	if videoID == "" {
		videoID = fallbackID
	}
	existing, existingBody, err := a.store.LoadVideo(videoID)
	if err != nil {
		return fmt.Errorf("load video %s: %w", videoID, err)
	}
	if group.mediaPath == "" && existing == nil {
		a.logWarn(ctx, "skipping video metadata without complete media file",
			slog.String("video_id", videoID), slog.String("info_file", group.infoPath))
		return nil
	}
	video := &model.Video{
		Type:          model.TypeVideo,
		ID:            videoID,
		Title:         info.Title,
		Section:       section,
		ChannelID:     info.ChannelID,
		Channel:       info.Name(),
		UploadDate:    info.Date(),
		Duration:      int(math.Round(info.Duration)),
		WebpageURL:    info.WebpageURL,
		MediaFile:     "",
		ThumbnailFile: "",
		DownloadedAt:  a.now().UTC().Format(time.RFC3339),
	}
	if video.WebpageURL == "" {
		video.WebpageURL = info.OriginalURL
	}
	if video.Title == "" {
		video.Title = videoID
	}
	if group.mediaPath != "" {
		video.MediaFile = relativeToRoot(a.store.Root(), filepath.Join(dir, group.mediaPath))
	}
	if group.thumbPath != "" {
		video.ThumbnailFile = relativeToRoot(a.store.Root(), filepath.Join(dir, group.thumbPath))
	}
	if existing != nil {
		video.Section = existing.Section
		video.DownloadedAt = existing.DownloadedAt
		if video.MediaFile == "" {
			video.MediaFile = existing.MediaFile
		}
		if video.ThumbnailFile == "" {
			video.ThumbnailFile = existing.ThumbnailFile
		}
	}
	if existing != nil && *existing == *video &&
		strings.TrimSpace(existingBody) == strings.TrimSpace(info.Description) {
		return nil
	}
	if serr := a.store.SaveVideo(video, info.Description); serr != nil {
		return fmt.Errorf("save video %s: %w", videoID, serr)
	}
	return nil
}

// relativeToRoot returns path relative to the data root, with forward
// slashes so metadata files stay portable across operating systems.
func relativeToRoot(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}
