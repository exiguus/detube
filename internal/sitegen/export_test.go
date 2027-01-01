package sitegen

import (
	"errors"
	"os"

	"github.com/exiguus/detube/internal/model"
)

const (
	MaxImageDimension    = maxImageDimension
	MaxImagePixels       = maxImagePixels
	ImageCacheMaxEntries = imageCacheMaxEntries
)

func FormatDuration(seconds int) string {
	return formatDuration(seconds)
}

func ShortDate(timestamp string) string {
	return shortDate(timestamp)
}

func SortNewest(videos []*model.Video) {
	sortNewest(videos)
}

func SortDownloaded(videos []*model.Video) {
	sortDownloaded(videos)
}

func ProcessImage(data []byte) ([]byte, bool, error) {
	return processImageWithLimit(data, maxThumbDimension)
}

func ProcessImageWithLimit(data []byte, maxDimension int) ([]byte, bool, error) {
	return processImageWithLimit(data, maxDimension)
}

func IsImageTooLarge(err error) bool {
	var tooLarge *imageTooLargeError
	return errors.As(err, &tooLarge)
}

func ImageCacheDir(root string) string {
	return imageCacheDir(root)
}

func (g *Generator) PruneImageCache() {
	g.pruneImageCache()
}

func WriteImage(
	generator *Generator,
	buildDir, sourceFile, targetDir, baseName string,
	maxDimension int,
) (string, error) {
	previous := generator.buildDir
	generator.buildDir = buildDir
	defer func() { generator.buildDir = previous }()
	return generator.writeImage(sourceFile, targetDir, baseName, maxDimension)
}

// SetRename replaces the activation rename operation; nil restores os.Rename.
func (g *Generator) SetRename(rename func(oldPath, newPath string) error) {
	if rename == nil {
		g.rename = os.Rename
		return
	}
	g.rename = rename
}
