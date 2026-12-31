package sitegen

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // Registers GIF decoding.
	_ "image/jpeg" // Registers JPEG decoding.
	_ "image/png"  // Registers PNG decoding.
	"os"
	"path/filepath"

	"github.com/deepteams/webp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // Registers WebP decoding.

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

// Thumbnails are displayed as video posters and landing page cards. This
// file converts the source images yt-dlp downloaded to lossy WebP (via
// deepteams/webp, pure Go) and downscales larger images to
// maxThumbDimension pixels on the longest side, preserving aspect ratio.
// Source files in the data directory are never modified. Undecodable data
// is copied unchanged with its original extension so it never breaks
// sitegen.

const (
	// maxThumbDimension is the maximum width or height in pixels for
	// thumbnails copied into the generated site. Cards display thumbnails
	// at ~15-24rem; 640px gives headroom for high-DPI screens.
	maxThumbDimension = 640

	// thumbWebPQuality is the lossy WebP encoding quality for thumbnails.
	thumbWebPQuality = 80

	// thumbWebPMethod is the WebP encoding effort (0-6).
	thumbWebPMethod = 4
)

// writeThumbs converts the thumbnails of all videos to WebP and copies them
// into the site below thumbs/. It returns a map of video ID to the
// site-absolute path of the converted thumbnail. Videos without a thumbnail
// or with a missing source file are skipped.
func (g *Generator) writeThumbs(videos []*model.Video) (map[string]string, error) {
	thumbs := make(map[string]string)
	target := filepath.Join(g.store.SiteDir(), thumbsDirName)
	for _, video := range videos {
		if video.ThumbnailFile == "" {
			continue
		}
		source := filepath.Join(g.store.Root(), filepath.FromSlash(video.ThumbnailFile))
		data, err := os.ReadFile(source)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read thumbnail %s: %w", video.ThumbnailFile, err)
		}
		processed, converted := processImage(data)
		name := storage.SanitizeName(video.ID) + filepath.Ext(video.ThumbnailFile)
		if converted {
			name = storage.SanitizeName(video.ID) + ".webp"
		}
		if merr := os.MkdirAll(target, dirPerm); merr != nil {
			return nil, fmt.Errorf("create thumbs directory: %w", merr)
		}
		//nolint:gosec // The name is a sanitized video ID plus a fixed extension.
		if werr := os.WriteFile(filepath.Join(target, name), processed, filePerm); werr != nil {
			return nil, fmt.Errorf("write thumbnail %s: %w", name, werr)
		}
		thumbs[video.ID] = "/" + thumbsDirName + "/" + name
	}
	return thumbs, nil
}

// processImage decodes the source image, downscales it if either dimension
// exceeds maxThumbDimension, and encodes the result as lossy WebP. The
// second return value reports whether the conversion succeeded; undecodable
// or unencodable data is returned unchanged with false.
func processImage(data []byte) ([]byte, bool) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, false
	}
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()

	img := src
	if width > maxThumbDimension || height > maxThumbDimension {
		var newW, newH int
		if width >= height {
			newW = maxThumbDimension
			newH = max(1, height*maxThumbDimension/width)
		} else {
			newH = maxThumbDimension
			newW = max(1, width*maxThumbDimension/height)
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
		return data, false
	}
	return buf.Bytes(), true
}
