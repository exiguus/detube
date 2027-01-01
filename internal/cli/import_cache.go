package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/exiguus/detube/internal/atomicfile"
)

const (
	playlistCacheDirName  = ".cache"
	playlistCacheFileName = "miniflux-playlists.json"
	playlistCacheDirPerm  = 0o755
	playlistCacheFilePerm = 0o600
)

type resolutionCache struct {
	path        string
	resolutions map[string]string
	dirty       bool
}

func playlistCachePath(root string) string {
	return filepath.Join(root, playlistCacheDirName, playlistCacheFileName)
}

func loadResolutionCache(path string, logger *slog.Logger) *resolutionCache {
	cache := &resolutionCache{path: path, resolutions: make(map[string]string), dirty: false}
	data, readErr := os.ReadFile(path)
	if errors.Is(readErr, os.ErrNotExist) {
		return cache
	}
	if readErr != nil {
		logger.Warn("playlist resolution cache read failed", slog.String("path", path), slog.Any("err", readErr))
		return cache
	}
	if decodeErr := json.Unmarshal(data, &cache.resolutions); decodeErr != nil {
		logger.Warn("playlist resolution cache decode failed",
			slog.String("path", path), slog.Any("err", decodeErr))
		cache.resolutions = make(map[string]string)
		cache.dirty = true
	}
	if cache.resolutions == nil {
		cache.resolutions = make(map[string]string)
		cache.dirty = true
	}
	return cache
}

func (c *resolutionCache) get(playlistURL string) (string, bool) {
	channelID, ok := c.resolutions[playlistURL]
	return channelID, ok
}

func (c *resolutionCache) put(playlistURL, channelID string) {
	c.resolutions[playlistURL] = channelID
	c.dirty = true
}

func (c *resolutionCache) delete(playlistURL string) {
	delete(c.resolutions, playlistURL)
	c.dirty = true
}

func (c *resolutionCache) save() error {
	if !c.dirty {
		return nil
	}
	data, err := json.Marshal(c.resolutions)
	if err != nil {
		return fmt.Errorf("encode playlist resolution cache: %w", err)
	}
	if mkdirErr := os.MkdirAll(filepath.Dir(c.path), playlistCacheDirPerm); mkdirErr != nil {
		return fmt.Errorf("create playlist cache dir: %w", mkdirErr)
	}
	if writeErr := atomicfile.WriteFile(c.path, data, playlistCacheFilePerm); writeErr != nil {
		return fmt.Errorf("write playlist resolution cache: %w", writeErr)
	}
	c.dirty = false
	return nil
}
