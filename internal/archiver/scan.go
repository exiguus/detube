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
	"github.com/exiguus/detube/internal/ytdlp"
)

// scannedFile groups the files yt-dlp wrote for one video ID inside one
// media directory: the info.json metadata, the media file itself and the
// thumbnail image.
type scannedFile struct {
	infoPath  string
	mediaPath string
	thumbPath string
}

// scanDir scans one media directory for yt-dlp info.json files and upserts
// the video metadata of every file found. A missing directory is not an
// error (nothing downloaded there yet).
func (a *Archiver) scanDir(ctx context.Context, dir string, section string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read media dir %s: %w", dir, err)
	}
	for id, group := range groupByVideoID(entries) {
		if group.infoPath == "" {
			continue
		}
		if uerr := a.upsertVideo(ctx, id, group, dir, section); uerr != nil {
			return uerr
		}
	}
	return nil
}

// groupByVideoID groups directory entries by video ID. YouTube video IDs
// contain no dots, so the ID is the file name up to the first dot; the file
// kind is decided by the last extension (.info.json, media, image).
// Subtitle (.vtt) and description files are ignored.
func groupByVideoID(entries []os.DirEntry) map[string]*scannedFile {
	groups := make(map[string]*scannedFile)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		dot := strings.Index(name, ".")
		if dot <= 0 {
			continue
		}
		group := groups[name[:dot]]
		if group == nil {
			group = &scannedFile{infoPath: "", mediaPath: "", thumbPath: ""}
			groups[name[:dot]] = group
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
		switch {
		case strings.HasSuffix(name, ".info.json"):
			group.infoPath = name
		case isMediaExt(ext):
			group.mediaPath = name
		case isImageExt(ext):
			group.thumbPath = name
		}
	}
	return groups
}

// isMediaExt reports whether ext is a video or audio file extension.
func isMediaExt(ext string) bool {
	switch ext {
	case "mp4", "m4v", "webm", "mkv", "mov", "avi", "ts", "flv", "mpg", "mpeg", "3gp",
		"m4a", "mp3", "opus", "ogg", "oga", "wav", "flac", "aac":
		return true
	default:
		return false
	}
}

// isImageExt reports whether ext is an image file extension.
func isImageExt(ext string) bool {
	switch ext {
	case "jpg", "jpeg", "png", "webp", "avif", "gif":
		return true
	default:
		return false
	}
}

// upsertVideo parses one info.json file and creates or updates the video
// metadata. The first archive wins: an existing video keeps its original
// section and download timestamp, everything else is refreshed from the
// info.json document.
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
	// Playlist-level info.json files (channel or playlist documents, _type
	// "playlist") are not videos: skip them defensively. The runner passes
	// --no-write-playlist-metafiles so they are not written at all, but
	// existing data directories may still contain them.
	if info.Type != "" && info.Type != "video" {
		a.logWarn(ctx, "skipping non-video info json",
			slog.String("file", group.infoPath), slog.String("type", info.Type))
		return nil
	}
	videoID := info.ID
	if videoID == "" {
		videoID = fallbackID
	}
	existing, _, err := a.store.LoadVideo(videoID)
	if err != nil {
		return fmt.Errorf("load video %s: %w", videoID, err)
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
