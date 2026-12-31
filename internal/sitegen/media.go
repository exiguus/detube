package sitegen

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/ytdlp"
)

// mediaMetadata contains optional intrinsic dimensions used by the HTML
// player and thumbnail markup. Missing or unreadable optional metadata leaves
// the corresponding dimensions empty rather than failing site generation.
type mediaMetadata struct {
	thumbnail dimensions
	video     dimensions
}

// loadMediaMetadata reads browser dimensions for every video. Thumbnails are
// measured after conversion so the attributes describe the served WebP file.
func (g *Generator) loadMediaMetadata(videos []*model.Video, thumbs map[string]string) map[string]mediaMetadata {
	metadata := make(map[string]mediaMetadata, len(videos))
	for _, video := range videos {
		metadata[video.ID] = mediaMetadata{
			thumbnail: g.readThumbnailDimensions(thumbs[video.ID]),
			video:     g.readVideoDimensions(video),
		}
	}
	return metadata
}

// readThumbnailDimensions measures one generated thumbnail. The path is
// site-absolute, while the read is rooted at the generated site directory.
func (g *Generator) readThumbnailDimensions(path string) dimensions {
	if path == "" {
		return noDimensions()
	}
	relative := strings.TrimPrefix(path, "/")
	data, err := os.ReadFile(filepath.Join(g.store.SiteDir(), filepath.FromSlash(relative)))
	if err != nil {
		g.logDimensionError("read thumbnail dimensions", path, err)
		return noDimensions()
	}
	measured, err := decodeImageDimensions(data)
	if err != nil {
		g.logDimensionError("decode thumbnail dimensions", path, err)
		return noDimensions()
	}
	return measured
}

// readVideoDimensions reads the sibling info.json written by yt-dlp. The
// markdown metadata remains authoritative; this file only supplies optional
// intrinsic video dimensions for the player element.
func (g *Generator) readVideoDimensions(video *model.Video) dimensions {
	path := infoJSONPath(video)
	if path == "" {
		return noDimensions()
	}
	data, err := os.ReadFile(filepath.Join(g.store.Root(), filepath.FromSlash(path)))
	if err != nil {
		g.logDimensionError("read video dimensions", path, err)
		return noDimensions()
	}
	info, err := ytdlp.ParseInfoJSON(data)
	if err != nil {
		g.logDimensionError("parse video dimensions", path, err)
		return noDimensions()
	}
	if info.Width <= 0 || info.Height <= 0 {
		return noDimensions()
	}
	return dimensions{width: info.Width, height: info.Height}
}

// infoJSONPath returns the yt-dlp info.json sibling for a video's media or
// thumbnail path. Either path is sufficient when the other file is absent.
func infoJSONPath(video *model.Video) string {
	source := video.MediaFile
	if source == "" {
		source = video.ThumbnailFile
	}
	if source == "" {
		return ""
	}
	extension := filepath.Ext(source)
	return strings.TrimSuffix(source, extension) + ".info.json"
}

// logDimensionError reports unexpected optional-metadata failures without
// making them fatal. Missing info.json files are normal for older archives.
func (g *Generator) logDimensionError(message, path string, err error) {
	if g.logger == nil || errors.Is(err, os.ErrNotExist) {
		return
	}
	g.logger.Warn(message, slog.String("path", path), slog.Any("err", err))
}
