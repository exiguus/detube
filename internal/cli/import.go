package cli

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/miniflux"
)

// runImport adds new YouTube URLs from Miniflux feed subscriptions to the
// existing URL file. It deliberately only updates the file: the normal
// archive/run command remains the single place that starts downloads.
func runImport(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	client := miniflux.NewClient(cfg.Miniflux.URL, cfg.Miniflux.APIKey)
	result, err := miniflux.Import(ctx, client, cfg.Archive.URLFile, miniflux.MaxImportURLs)
	if err != nil {
		return fmt.Errorf("miniflux import: %w", err)
	}
	logger.InfoContext(ctx, "miniflux import finished",
		slog.Int("added", result.Added),
		slog.Int("deferred", result.Deferred),
		slog.Int("skipped", result.Skipped),
		slog.Int("limit", miniflux.MaxImportURLs))
	return nil
}
