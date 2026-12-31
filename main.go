// Package detube provides the HTTP server startup logic. Command dispatch,
// configuration loading and logging setup live in internal/cli.
package detube

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/handler"
	"github.com/exiguus/detube/internal/ratelimit"
	"github.com/exiguus/detube/internal/storage"
)

const (
	shutdownTimeout   = 10 * time.Second
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	idleTimeout       = 60 * time.Second
	cleanupInterval   = 5 * time.Minute
)

// Run starts the HTTP server with the given configuration and blocks until
// an interrupt or SIGTERM arrives (or the server fails), then shuts down
// gracefully. Configuration loading and logger setup are the caller's job.
//
// The server deliberately has no WriteTimeout: video streaming responses
// must not be cut off mid-download.
func Run(cfg config.Config, logger *slog.Logger) error {
	// initialize rate limiter from configuration
	limiter := ratelimit.NewManager(cfg.Web.RateLimitRPS, cfg.Web.RateLimitBurst)
	stopCleanup := make(chan struct{})
	defer close(stopCleanup)
	go limiter.Cleanup(cleanupInterval, stopCleanup)

	srv := &http.Server{
		Addr:              ":" + cfg.Web.Port,
		Handler:           newMux(cfg, limiter, logger),
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      0,
		IdleTimeout:       idleTimeout,
	}

	serveErr := make(chan error, 1)
	go func() {
		logger.Info("server started", slog.String("addr", srv.Addr))
		if serr := srv.ListenAndServe(); serr != nil && !errors.Is(serr, http.ErrServerClosed) {
			serveErr <- fmt.Errorf("listen and serve: %w", serr)
			return
		}
		serveErr <- nil
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(quit)

	select {
	case <-quit:
	case err := <-serveErr:
		if err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	// call cancel before possible exit to ensure resources are released
	defer cancel()
	if derr := srv.Shutdown(ctx); derr != nil {
		return fmt.Errorf("server shutdown: %w", derr)
	}
	logger.Info("server exited properly")
	return nil
}

// newMux builds the request handler tree: the health and status endpoints,
// the generated static website at the root path and the archived media
// files below /media/.
func newMux(cfg config.Config, limiter *ratelimit.Manager, logger *slog.Logger) *http.ServeMux {
	mux := http.NewServeMux()
	// pass logger to handler for request-level logging
	handler.Register(mux, limiter, cfg.Web.TrustedProxies, logger)
	store := storage.New(cfg.DataDir)
	// serve the generated static website at the root path
	handler.RegisterStatic(mux, store.SiteDir())
	// serve the archived media files below /media/
	handler.RegisterMedia(mux, store.MediaDir())
	return mux
}
