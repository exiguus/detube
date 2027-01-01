package archiver

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/exiguus/detube/internal/atomicfile"
	"github.com/exiguus/detube/internal/model"
)

// healArchive re-queues videos whose media file went missing by removing
// their IDs from the yt-dlp download archive so the next run downloads them
// again.
func (a *Archiver) healArchive(videos []*model.Video) error {
	missing, err := a.missingMediaIDs(videos)
	if err != nil {
		return err
	}
	if len(missing) == 0 {
		return nil
	}
	data, err := os.ReadFile(a.store.ArchivePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read download archive: %w", err)
	}
	content, removed := filterArchive(data, missing)
	if removed == 0 {
		return nil
	}
	if werr := atomicfile.WriteFile(a.store.ArchivePath(), []byte(content), filePerm); werr != nil {
		return fmt.Errorf("rewrite download archive: %w", werr)
	}
	if a.logger != nil {
		a.logger.Info("re-queued videos with missing media files",
			slog.Int("count", removed))
	}
	return nil
}

// Stat failures other than NotExist abort healing instead of silently
// re-queueing or ignoring videos.
func (a *Archiver) missingMediaIDs(videos []*model.Video) (map[string]bool, error) {
	missing := make(map[string]bool)
	for _, video := range videos {
		if video.MediaFile == "" {
			continue
		}
		path := filepath.Join(a.store.Root(), filepath.FromSlash(video.MediaFile))
		if _, err := os.Stat(path); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("stat media for video %s: %w", video.ID, err)
			}
			missing[video.ID] = true
		}
	}
	return missing, nil
}

// Download archive lines have the form "<extractor> <id>"; the video ID is
// the last field.
func filterArchive(data []byte, missing map[string]bool) (string, int) {
	kept := make([]string, 0)
	removed := 0
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if missing[fields[len(fields)-1]] {
			removed++
			continue
		}
		kept = append(kept, line)
	}
	content := strings.Join(kept, "\n")
	if content != "" {
		content += "\n"
	}
	return content, removed
}
