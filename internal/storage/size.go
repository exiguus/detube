package storage

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// IsVideoAudioExt reports whether ext is a downloaded video or audio file
// extension. The extension is case-insensitive and may include a leading dot.
func IsVideoAudioExt(ext string) bool {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	switch ext {
	case "mp4", "m4v", "webm", "mkv", "mov", "avi", "ts", "flv", "mpg", "mpeg", "3gp",
		"m4a", "mp3", "opus", "ogg", "oga", "wav", "flac", "aac":
		return true
	default:
		return false
	}
}

// DataSizeBytes returns the logical size in bytes of all files below the data
// directory, including metadata, media, caches and any previously generated
// site. It is a file-size sum, not an allocated-disk-block measurement. A
// missing data directory yields 0.
func (s *Store) DataSizeBytes() (int64, error) {
	total, _, err := measureTree(s.root, false)
	if err != nil {
		return 0, fmt.Errorf("measure data directory: %w", err)
	}
	return total, nil
}

// MediaSizeBytes returns the total size in bytes of downloaded video and
// audio files below the media directory. Metadata sidecars, subtitles,
// thumbnails and avatars are excluded. A missing media directory yields 0.
func (s *Store) MediaSizeBytes() (int64, error) {
	total, _, err := measureTree(s.MediaDir(), true)
	if err != nil {
		return 0, fmt.Errorf("measure media directory: %w", err)
	}
	return total, nil
}

// ChannelMediaSizes returns downloaded video/audio bytes keyed by the
// sanitized channel directory name below media/channels. Other-section media
// is not included. A missing channel media directory yields an empty map.
func (s *Store) ChannelMediaSizes() (map[string]int64, error) {
	root := filepath.Join(s.MediaDir(), "channels")
	_, sizes, err := measureTree(root, true)
	if err != nil {
		return nil, fmt.Errorf("measure channel media: %w", err)
	}
	return sizes, nil
}

// measureTree sums file sizes below root and groups them by their first
// relative path component. When mediaOnly is true, only video/audio files are
// counted. A missing root is an empty tree, not an error.
func measureTree(root string, mediaOnly bool) (int64, map[string]int64, error) {
	total := int64(0)
	byTopDir := make(map[string]int64)
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		ext := strings.TrimPrefix(filepath.Ext(path), ".")
		if mediaOnly && !IsVideoAudioExt(ext) {
			return nil
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return fmt.Errorf("stat %s: %w", path, infoErr)
		}
		size := info.Size()
		total += size
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return fmt.Errorf("relative path for %s: %w", path, relErr)
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) > 1 {
			byTopDir[parts[0]] += size
		}
		return nil
	})
	if walkErr != nil {
		if errors.Is(walkErr, os.ErrNotExist) {
			return 0, byTopDir, nil
		}
		return 0, nil, fmt.Errorf("walk %s: %w", root, walkErr)
	}
	return total, byTopDir, nil
}
