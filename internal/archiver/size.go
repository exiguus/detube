package archiver

import "fmt"

// MediaSizeBytes returns the total size in bytes of all downloaded video and
// audio files below the media directory — the number the total size cap
// (DETUBE_MAX_TOTAL_SIZE_GB) is checked against. The storage package owns the
// measurement so the size cap and the generated statistics use identical
// semantics. A missing media directory yields 0.
func (a *Archiver) MediaSizeBytes() (int64, error) {
	total, err := a.store.MediaSizeBytes()
	if err != nil {
		return 0, fmt.Errorf("measure archive media: %w", err)
	}
	return total, nil
}
