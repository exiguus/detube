package sitegen

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/exiguus/detube/internal/atomicfile"
)

const (
	imageCacheVersion    = "detube-sitegen-image-v1"
	imageCacheMaxEntries = 256
	imageCacheRootName   = ".cache"
	imageCacheDirName    = "sitegen-images"
	imageCacheExtension  = ".webp"
)

// cacheEntry identifies one content-addressed image and its eviction time.
type cacheEntry struct {
	name    string
	modTime time.Time
}

func imageCacheDir(root string) string {
	return filepath.Join(root, imageCacheRootName, imageCacheDirName)
}

// imageCacheKey hashes the source bytes and every processing setting that
// affects output. Encoder changes require a version bump.
func imageCacheKey(data []byte, maxDimension int) string {
	prefix := imageCacheVersion + "\x00" + strconv.Itoa(maxDimension) + "\x00" +
		strconv.Itoa(thumbWebPQuality) + "\x00" + strconv.Itoa(thumbWebPMethod) + "\x00"
	sum := sha256.Sum256(append([]byte(prefix), data...))
	return hex.EncodeToString(sum[:])
}

// processImageCached returns a validated cache hit or converts the source and
// stores the result best-effort. Cache failures never block site generation.
func (g *Generator) processImageCached(data []byte, maxDimension int) ([]byte, bool, error) {
	name := imageCacheKey(data, maxDimension) + imageCacheExtension
	path := filepath.Join(imageCacheDir(g.store.Root()), name)
	if cached, ok := g.readImageCache(path, maxDimension); ok {
		return cached, true, nil
	}
	processed, converted, err := processImageWithLimit(data, maxDimension)
	if err != nil || !converted {
		return processed, converted, err
	}
	g.writeImageCache(path, processed)
	return processed, true, nil
}

// readImageCache reads one cache entry and validates its dimensions before
// use. Missing, unreadable and invalid entries all fall back to conversion.
func (g *Generator) readImageCache(path string, maxDimension int) ([]byte, bool) {
	//nolint:gosec // G703: path is the data-root cache plus a SHA-256 file name.
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			g.logCacheWarning("read image cache", path, err)
		}
		return nil, false
	}
	measured, decodeErr := decodeImageDimensions(data)
	if decodeErr != nil {
		g.logCacheWarning("decode image cache", path, decodeErr)
		return nil, false
	}
	if measured.width <= 0 || measured.height <= 0 ||
		measured.width > maxDimension || measured.height > maxDimension {
		if g.logger != nil {
			g.logger.Warn("ignore cached image with invalid dimensions",
				slog.String("path", path), slog.Int("width", measured.width),
				slog.Int("height", measured.height))
		}
		return nil, false
	}
	return data, true
}

// writeImageCache atomically stores one converted image, logging but not
// returning cache failures.
func (g *Generator) writeImageCache(path string, data []byte) {
	if err := atomicfile.WriteFile(path, data, filePerm); err != nil {
		g.logCacheWarning("write image cache", path, err)
	}
}

// pruneImageCache evicts oldest entries beyond the entry bound. It is
// best-effort and runs after each build, including failed builds.
func (g *Generator) pruneImageCache() {
	dir := imageCacheDir(g.store.Root())
	entries, err := readCacheEntries(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			g.logCacheWarning("list image cache", dir, err)
		}
		return
	}
	if len(entries) <= imageCacheMaxEntries {
		return
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].modTime.Equal(entries[j].modTime) {
			return entries[i].name < entries[j].name
		}
		return entries[i].modTime.Before(entries[j].modTime)
	})
	for _, entry := range entries[:len(entries)-imageCacheMaxEntries] {
		path := filepath.Join(dir, entry.name)
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			g.logCacheWarning("evict image cache entry", path, removeErr)
		}
	}
}

func readCacheEntries(dir string) ([]cacheEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read image cache directory: %w", err)
	}
	files := make([]cacheEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != imageCacheExtension {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return nil, fmt.Errorf("stat image cache entry %s: %w", entry.Name(), infoErr)
		}
		files = append(files, cacheEntry{name: entry.Name(), modTime: info.ModTime()})
	}
	return files, nil
}

func (g *Generator) logCacheWarning(message, path string, err error) {
	if g.logger != nil {
		g.logger.Warn(message, slog.String("path", path), slog.Any("err", err))
	}
}
