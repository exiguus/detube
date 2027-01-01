package archiver

import "fmt"

// MediaSizeBytes returns the total size in bytes of all downloaded media
// files — the number the total size cap (DETUBE_MAX_TOTAL_SIZE_GB) is checked
// against.
func (a *Archiver) MediaSizeBytes() (int64, error) {
	total, err := a.store.MediaSizeBytes()
	if err != nil {
		return 0, fmt.Errorf("measure archive media: %w", err)
	}
	return total, nil
}
