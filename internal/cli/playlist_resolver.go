package cli

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"

	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/miniflux"
	"github.com/exiguus/detube/internal/storage"
	"github.com/exiguus/detube/internal/urls"
	"github.com/exiguus/detube/internal/ytdlp"
)

type playlistResolver struct {
	cfg         config.ArchiveConfig
	store       *storage.Store
	logger      *slog.Logger
	cache       *resolutionCache
	lookupLimit int
	lookups     int
	runner      *ytdlp.Runner
	setupErr    error
}

func newPlaylistResolver(
	cfg config.ArchiveConfig,
	store *storage.Store,
	logger *slog.Logger,
	cache *resolutionCache,
	lookupLimit int,
) *playlistResolver {
	return &playlistResolver{
		cfg: cfg, store: store, logger: logger, cache: cache,
		lookupLimit: lookupLimit, lookups: 0, runner: nil, setupErr: nil,
	}
}

func (r *playlistResolver) resolve(ctx context.Context, playlistURL string) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, fmt.Errorf("playlist resolution: %w", err)
	}
	if channelID, ok := r.cache.get(playlistURL); ok {
		if miniflux.ValidChannelID(channelID) {
			return channelID, true, nil
		}
		r.cache.delete(playlistURL)
	}
	if channelID := resolveDeterministicPlaylist(playlistURL); channelID != "" {
		r.cache.put(playlistURL, channelID)
		return channelID, true, nil
	}
	if r.lookups >= r.lookupLimit {
		return "", false, urls.ErrResolutionDeferred
	}
	if err := r.prepare(ctx); err != nil {
		return "", false, err
	}
	if err := ctx.Err(); err != nil {
		return "", false, fmt.Errorf("playlist resolution: %w", err)
	}
	r.lookups++
	channelID, resolved, err := r.runner.PlaylistChannelID(ctx, playlistURL)
	if err != nil {
		if ctx.Err() == nil {
			r.logger.WarnContext(ctx, "playlist owner resolution failed",
				slog.String("url", playlistURL), slog.Any("err", err))
		}
		return "", false, fmt.Errorf("resolve playlist metadata: %w", err)
	}
	if resolved && miniflux.ValidChannelID(channelID) {
		r.cache.put(playlistURL, channelID)
	}
	return channelID, resolved, nil
}

func (r *playlistResolver) prepare(ctx context.Context) error {
	if r.runner != nil {
		return nil
	}
	if r.setupErr != nil {
		return r.setupErr
	}
	candidate := ytdlp.NewRunner(
		r.cfg.YtdlpBin, r.store.ConfPath(), r.store.ArchivePath(), r.store.Root(), 0, r.logger,
	)
	if err := candidate.Check(); err != nil {
		r.setupErr = fmt.Errorf("check yt-dlp: %w", err)
		r.logger.WarnContext(ctx, "playlist resolver setup failed", slog.Any("err", r.setupErr))
		return r.setupErr
	}
	if err := ytdlp.EnsureConf(r.store.ConfPath(), r.logger); err != nil {
		r.setupErr = fmt.Errorf("ensure yt-dlp config: %w", err)
		r.logger.WarnContext(ctx, "playlist resolver setup failed", slog.Any("err", r.setupErr))
		return r.setupErr
	}
	r.runner = candidate
	return nil
}

// resolveDeterministicPlaylist extracts a channel ID from playlist URLs whose
// ID deterministically encodes it (UU, UULF, UUSH, UULV, UUMO). Returns empty
// string when the pattern is unrecognized or the result is invalid.
func resolveDeterministicPlaylist(playlistURL string) string {
	parsed, err := url.Parse(playlistURL)
	if err != nil {
		return ""
	}
	playlistID := parsed.Query().Get("list")
	if playlistID == "" {
		return ""
	}
	channelID := urls.ChannelIDFromPlaylistID(playlistID)
	if !miniflux.ValidChannelID(channelID) {
		return ""
	}
	return channelID
}
