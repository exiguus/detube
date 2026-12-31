package archiver

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/exiguus/detube/internal/model"
)

// healArchive re-queues videos whose media file went missing: their IDs are
// removed from the yt-dlp download archive file so the next run downloads
// them again. Videos without a recorded media file are skipped. A missing
// download archive file is not an error.
func (a *Archiver) healArchive(videos []*model.Video) error {
	missing := make(map[string]bool)
	for _, video := range videos {
		if video.MediaFile == "" {
			continue
		}
		path := filepath.Join(a.store.Root(), filepath.FromSlash(video.MediaFile))
		if _, err := os.Stat(path); err != nil {
			missing[video.ID] = true
		}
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
	kept := make([]string, 0)
	removed := 0
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		// Download archive lines have the form "<extractor> <id>"; the
		// video ID is the last field.
		if missing[fields[len(fields)-1]] {
			removed++
			continue
		}
		kept = append(kept, line)
	}
	if removed == 0 {
		return nil
	}
	content := strings.Join(kept, "\n")
	if content != "" {
		content += "\n"
	}
	if werr := writeFileAtomic(a.store.ArchivePath(), []byte(content)); werr != nil {
		return fmt.Errorf("rewrite download archive: %w", werr)
	}
	if a.logger != nil {
		a.logger.Info("re-queued videos with missing media files",
			slog.Int("count", removed))
	}
	return nil
}

// writeFileAtomic writes data to path atomically (temporary file + rename).
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return fmt.Errorf("mkdir for %s: %w", path, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".detube-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, werr := tmp.Write(data); werr != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", tmpName, werr)
	}
	if cerr := tmp.Chmod(filePerm); cerr != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod %s: %w", tmpName, cerr)
	}
	if cerr := tmp.Close(); cerr != nil {
		return fmt.Errorf("close %s: %w", tmpName, cerr)
	}
	if rerr := os.Rename(tmpName, path); rerr != nil {
		return fmt.Errorf("rename %s: %w", tmpName, rerr)
	}
	return nil
}
