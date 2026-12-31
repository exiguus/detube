package archiver

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// MediaSizeBytes returns the total size in bytes of all downloaded media
// files (video and audio) below the media directory — the number the total
// size cap (DETUBE_MAX_TOTAL_SIZE_GB) is checked against. Metadata sidecar
// files (info.json, subtitles, descriptions) and thumbnails are not
// counted. A missing media directory yields 0.
func (a *Archiver) MediaSizeBytes() (int64, error) {
	var total int64
	root := a.store.MediaDir()
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
		if !isMediaExt(ext) {
			return nil
		}
		info, ierr := entry.Info()
		if ierr != nil {
			return fmt.Errorf("stat %s: %w", path, ierr)
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("walk media dir: %w", err)
	}
	return total, nil
}
