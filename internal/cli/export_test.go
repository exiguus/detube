package cli

import (
	"context"
	"log/slog"

	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/storage"
)

// RunImportForTest exposes runImport to external CLI tests.
func RunImportForTest(ctx context.Context, cfg config.Config, store *storage.Store, logger *slog.Logger) error {
	return runImport(ctx, cfg, store, logger)
}
