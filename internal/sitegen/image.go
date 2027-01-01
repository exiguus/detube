package sitegen

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // Registers GIF decoding.
	_ "image/jpeg" // Registers JPEG decoding.
	_ "image/png"  // Registers PNG decoding.
	"log/slog"
	"os"
	"path/filepath"

	"github.com/deepteams/webp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // Registers WebP decoding.

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

const (
	// Cards display thumbnails at ~15-24rem; 640px gives high-DPI headroom.
	maxThumbDimension = 640

	// The largest display is 8rem, so 256px covers high-DPI screens.
	// Keep it in sync with ytdlp's avatarTargetWidth.
	maxAvatarDimension = 256

	// maxImageDimension and maxImagePixels bound decoder allocations before
	// a full image decode.
	maxImageDimension = 8192
	maxImagePixels    = 16_000_000

	thumbWebPQuality = 80

	// thumbWebPMethod is the WebP encoding effort (0-6).
	thumbWebPMethod = 4
)

// dimensions is an intrinsic image or video size in pixels.
type dimensions struct {
	width  int
	height int
}

// imageTooLargeError reports dimensions rejected before a full decode.
type imageTooLargeError struct {
	width  int
	height int
}

func (e *imageTooLargeError) Error() string {
	return fmt.Sprintf("image dimensions %dx%d exceed the decode safety budget", e.width, e.height)
}

func noDimensions() dimensions {
	return dimensions{width: 0, height: 0}
}

// decodeImageDimensions reads the intrinsic size of an encoded image without
// decoding its pixels.
func decodeImageDimensions(data []byte) (dimensions, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return noDimensions(), fmt.Errorf("decode image dimensions: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 {
		return noDimensions(), nil
	}
	return dimensions{width: config.Width, height: config.Height}, nil
}

// exceedsImageBudget reports whether dimensions exceed either decoder limit.
// Invalid dimensions are left to the decoder's normal error handling.
func exceedsImageBudget(width, height int) bool {
	if width <= 0 || height <= 0 {
		return false
	}
	return width > maxImageDimension || height > maxImageDimension ||
		int64(width)*int64(height) > int64(maxImagePixels)
}

// writeThumbs converts video thumbnails to WebP below thumbs/ and returns a
// map of video ID to site-absolute path. Videos without a thumbnail, with a
// missing source file, or over the safety budget are skipped.
func (g *Generator) writeThumbs(videos []*model.Video) (map[string]string, error) {
	thumbs := make(map[string]string)
	for _, video := range videos {
		path, err := g.writeImage(
			video.ThumbnailFile, thumbsDirName, storage.SanitizeName(video.ID), maxThumbDimension,
		)
		if err != nil {
			return nil, fmt.Errorf("write thumbnail for %s: %w", video.ID, err)
		}
		if path != "" {
			thumbs[video.ID] = path
		}
	}
	return thumbs, nil
}

// writeAvatars converts channel avatars into the site below avatars/ and
// returns a map of channel ID to site-absolute path. Channels without an
// avatar, with a missing source file, or over the safety budget are skipped.
func (g *Generator) writeAvatars(channels []*model.Channel) (map[string]string, error) {
	avatars := make(map[string]string)
	for _, channel := range channels {
		path, err := g.writeImage(
			channel.AvatarFile, avatarsDirName, storage.SanitizeName(channel.ID), maxAvatarDimension,
		)
		if err != nil {
			return nil, fmt.Errorf("write avatar for %s: %w", channel.ID, err)
		}
		if path != "" {
			avatars[channel.ID] = path
		}
	}
	return avatars, nil
}

// writeImage converts one source image and writes it below targetDir in the
// site. baseName must already be sanitized. An empty source, missing file or
// oversized image returns an empty path without an error.
func (g *Generator) writeImage(sourceFile, targetDir, baseName string, maxDimension int) (string, error) {
	if sourceFile == "" {
		return "", nil
	}
	source := filepath.Join(g.store.Root(), filepath.FromSlash(sourceFile))
	data, err := os.ReadFile(source)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("read image %s: %w", sourceFile, err)
	}
	processed, converted, perr := g.processImageCached(data, maxDimension)
	if perr != nil {
		var tooLarge *imageTooLargeError
		if errors.As(perr, &tooLarge) {
			if g.logger != nil {
				g.logger.Warn("skip oversized image",
					slog.String("source", sourceFile),
					slog.Int("width", tooLarge.width),
					slog.Int("height", tooLarge.height))
			}
			return "", nil
		}
		return "", fmt.Errorf("process image %s: %w", sourceFile, perr)
	}
	name := baseName + filepath.Ext(sourceFile)
	if converted {
		name = baseName + ".webp"
	}
	target := filepath.Join(g.siteDir(), targetDir)
	if merr := os.MkdirAll(target, dirPerm); merr != nil {
		return "", fmt.Errorf("create %s directory: %w", targetDir, merr)
	}
	//nolint:gosec // The directory is fixed and the base name is sanitized by the caller.
	if werr := os.WriteFile(filepath.Join(target, name), processed, filePerm); werr != nil {
		return "", fmt.Errorf("write image %s: %w", name, werr)
	}
	return "/" + targetDir + "/" + name, nil
}

// processImageWithLimit validates dimensions before decoding, downscales the
// image if either dimension exceeds maxDimension, and encodes lossy WebP. The
// second return value reports whether conversion succeeded; undecodable or
// unencodable data is returned unchanged with false. Oversized images return
// an *imageTooLargeError before pixel decoding.
//
//nolint:nilerr // Undecodable and unencodable sources intentionally fall back to unchanged bytes.
func processImageWithLimit(data []byte, maxDimension int) ([]byte, bool, error) {
	if maxDimension <= 0 {
		return data, false, fmt.Errorf("invalid maximum image dimension %d", maxDimension)
	}
	config, _, configErr := image.DecodeConfig(bytes.NewReader(data))
	if configErr != nil {
		return data, false, nil
	}
	if exceedsImageBudget(config.Width, config.Height) {
		return nil, false, &imageTooLargeError{width: config.Width, height: config.Height}
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, false, nil
	}
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if exceedsImageBudget(width, height) {
		return nil, false, &imageTooLargeError{width: width, height: height}
	}

	img := src
	if width > maxDimension || height > maxDimension {
		var newW, newH int
		if width >= height {
			newW = maxDimension
			newH = max(1, height*maxDimension/width)
		} else {
			newH = maxDimension
			newW = max(1, width*maxDimension/height)
		}
		dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)
		img = dst
	}

	var buf bytes.Buffer
	opts := webp.DefaultOptions()
	opts.Quality = thumbWebPQuality
	opts.Method = thumbWebPMethod
	if encErr := webp.Encode(&buf, img, opts); encErr != nil {
		return data, false, nil
	}
	return buf.Bytes(), true, nil
}
