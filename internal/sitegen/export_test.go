package sitegen

import "github.com/exiguus/detube/internal/model"

// FormatDuration exports formatDuration for tests.
func FormatDuration(seconds int) string {
	return formatDuration(seconds)
}

// ShortDate exports shortDate for tests.
func ShortDate(timestamp string) string {
	return shortDate(timestamp)
}

// SortNewest exports sortNewest for tests.
func SortNewest(videos []*model.Video) {
	sortNewest(videos)
}

// SortDownloaded exports sortDownloaded for tests.
func SortDownloaded(videos []*model.Video) {
	sortDownloaded(videos)
}

// ProcessImage exports the thumbnail-limited image conversion for tests.
func ProcessImage(data []byte) ([]byte, bool) {
	return processImageWithLimit(data, maxThumbDimension)
}
