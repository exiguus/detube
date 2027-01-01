package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/exiguus/detube/internal/archiver"
	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/notify"
	"github.com/exiguus/detube/internal/storage"
)

// runNotify sends the daily Telegram digest of the newest not-yet-notified
// videos; Telegram or state failures fail the command — sending is its
// purpose.
func runNotify(ctx context.Context, cfg config.Config, store *storage.Store, logger *slog.Logger) error {
	sender := notify.NewSender(cfg.Notify, logger)
	if !sender.Configured() {
		return errors.New("telegram not configured: set TELEGRAM_TOKEN and TELEGRAM_CHAT_ID in .env")
	}
	state, _, err := store.LoadNotifyState()
	if err != nil {
		return fmt.Errorf("load notify state: %w", err)
	}
	videos, err := store.ListVideos()
	if err != nil {
		return fmt.Errorf("list videos: %w", err)
	}
	fresh := notify.NewestUnsent(videos, notify.SentSet(state), cfg.Notify.NewestN)
	if len(fresh) == 0 {
		logger.InfoContext(ctx, "no new videos to notify")
		return nil
	}
	if serr := sender.Send(ctx, notify.BuildDigest(fresh, cfg.Web.BaseURL)); serr != nil {
		return fmt.Errorf("send digest: %w", serr)
	}
	ids := make([]string, 0, len(fresh))
	for _, video := range fresh {
		ids = append(ids, video.ID)
	}
	if werr := store.SaveNotifyState(notify.RememberSent(state, ids, time.Now())); werr != nil {
		return fmt.Errorf("save notify state: %w", werr)
	}
	logger.InfoContext(ctx, "digest sent", slog.Int("videos", len(fresh)))
	return nil
}

// checkArchiveSize warns (log plus optional Telegram, at most once per 24h)
// when the media size exceeds the cap; failures are logged and never fail
// the archive run.
func checkArchiveSize(
	ctx context.Context,
	cfg config.Config,
	store *storage.Store,
	runner *archiver.Archiver,
	logger *slog.Logger,
) {
	if cfg.Archive.MaxTotalSizeGB <= 0 {
		return
	}
	total, err := runner.MediaSizeBytes()
	if err != nil {
		logger.WarnContext(ctx, "measure media size failed", slog.Any("err", err))
		return
	}
	capBytes := cfg.Archive.MaxTotalSizeGB * float64(config.BytesPerGiB)
	logger.InfoContext(ctx, "archive media size",
		slog.Int64("bytes", total), slog.Float64("cap_gb", cfg.Archive.MaxTotalSizeGB))
	if float64(total) <= capBytes {
		return
	}
	logger.WarnContext(ctx, "archive size above cap",
		slog.Int64("bytes", total), slog.Float64("cap_gb", cfg.Archive.MaxTotalSizeGB))
	sender := notify.NewSender(cfg.Notify, logger)
	if !sender.Configured() {
		return
	}
	state, _, lerr := store.LoadNotifyState()
	if lerr != nil {
		logger.WarnContext(ctx, "load notify state failed", slog.Any("err", lerr))
		return
	}
	now := time.Now()
	if !notify.SizeWarningDue(state, now) {
		return
	}
	message := notify.BuildSizeWarning(total, cfg.Archive.MaxTotalSizeGB, cfg.Archive.MaxKeepPerChannel)
	if serr := sender.Send(ctx, message); serr != nil {
		logger.WarnContext(ctx, "send size warning failed", slog.Any("err", serr))
		return
	}
	if werr := store.SaveNotifyState(notify.RememberSizeWarning(state, now)); werr != nil {
		logger.WarnContext(ctx, "save notify state failed", slog.Any("err", werr))
	}
}
