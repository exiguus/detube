package detube

import (
	"log/slog"
	"net/http"

	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/ratelimit"
)

// NewMux exports newMux for tests.
func NewMux(cfg config.Config, limiter *ratelimit.Manager, logger *slog.Logger) *http.ServeMux {
	return newMux(cfg, limiter, logger)
}
