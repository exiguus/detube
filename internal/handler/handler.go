// Package handler provides the HTTP handlers for the detube service.
package handler

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/exiguus/detube/internal/api"
	"github.com/exiguus/detube/internal/ratelimit"
	"github.com/exiguus/detube/internal/version"
)

// ServiceName is reported by the /api/v1/status endpoint.
const ServiceName = "detube"

// Register registers the HTTP handlers on mux. A nil limiter disables rate
// limiting; nil trustedProxies disables header-based client IP extraction.
func Register(
	mux *http.ServeMux,
	limiter *ratelimit.Manager,
	trustedProxies []*net.IPNet,
	logger *slog.Logger,
) {
	mux.HandleFunc("/healthz", makeHealthHandler(logger))
	mux.HandleFunc("/health", makeHealthHandler(logger))
	mux.HandleFunc("/api/v1/status", makeStatusHandler(limiter, trustedProxies, logger))
}

func handleRateLimit(
	writer http.ResponseWriter,
	req *http.Request,
	limiter *ratelimit.Manager,
	trusted []*net.IPNet,
) bool {
	if limiter == nil {
		return true
	}
	if !limiter.Allow(ClientIP(req, trusted)) {
		writer.Header().Set("Retry-After", "1")
		writeError(writer, http.StatusTooManyRequests, "rate limit exceeded")
		return false
	}
	return true
}

func makeStatusHandler(
	limiter *ratelimit.Manager,
	trusted []*net.IPNet,
	logger *slog.Logger,
) http.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) {
		if !handleRateLimit(writer, req, limiter, trusted) {
			return
		}
		if logger != nil {
			logger.InfoContext(req.Context(), "http request",
				slog.String("method", req.Method),
				slog.String("remote", req.RemoteAddr),
				slog.String("path", req.URL.Path),
			)
		}
		if req.Method != http.MethodGet {
			writeError(writer, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(writer, http.StatusOK, api.StatusResponse{
			Status:    "ok",
			Service:   ServiceName,
			Version:   version.Version,
			Timestamp: time.Now().Format(time.RFC3339),
		})
	}
}

// makeHealthHandler responds 200 OK; requests log at debug level because
// probes fire every few seconds and would flood the info log.
func makeHealthHandler(logger *slog.Logger) http.HandlerFunc {
	return func(writer http.ResponseWriter, req *http.Request) {
		if logger != nil {
			logger.DebugContext(req.Context(), "http request",
				slog.String("method", req.Method),
				slog.String("remote", req.RemoteAddr),
				slog.String("path", req.URL.Path),
			)
		}
		writeJSON(writer, http.StatusOK, map[string]string{"status": "ok"})
	}
}

func writeError(writer http.ResponseWriter, status int, msg string) {
	writeJSON(writer, status, api.ErrorResponse{
		Status:    status,
		Error:     msg,
		Timestamp: time.Now().Format(time.RFC3339),
	})
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(value)
}
