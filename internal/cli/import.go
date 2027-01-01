package cli

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/miniflux"
	"github.com/exiguus/detube/internal/storage"
)

// runImport adds YouTube URLs from Miniflux feeds to the URL file. Playlist
// metadata lookups are simulate-only; archive/run remains the only downloader.
func runImport(ctx context.Context, cfg config.Config, store *storage.Store, logger *slog.Logger) error {
	cache := loadResolutionCache(playlistCachePath(store.Root()), logger)
	resolver := newPlaylistResolver(cfg.Archive, store, logger, cache, miniflux.MaxImportURLs)
	client := miniflux.NewClient(cfg.Miniflux.URL, cfg.Miniflux.APIKey)
	result, importErr := miniflux.ImportWithResolver(
		ctx, client, cfg.Archive.URLFile, miniflux.MaxImportURLs, resolver.resolve,
	)
	if ctx.Err() == nil {
		if err := cache.save(); err != nil {
			logger.WarnContext(ctx, "playlist resolution cache write failed", slog.Any("err", err))
		}
	}
	if importErr != nil {
		return fmt.Errorf("miniflux import: %w", importErr)
	}
	logger.InfoContext(ctx, "miniflux import finished",
		slog.Int("added", result.Added),
		slog.Int("deferred", result.Deferred),
		slog.Int("skipped", result.Skipped),
		slog.Int("resolved", result.Resolved),
		slog.Int("unresolved", result.Unresolved),
		slog.Int("limit", miniflux.MaxImportURLs))
	return nil
}
