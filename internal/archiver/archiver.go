// Package archiver orchestrates archive runs: it reads the URL list file,
// downloads new videos with yt-dlp and updates the markdown metadata the
// static website is generated from. Per-URL failures are logged and counted;
// only systemic failures abort the run.
package archiver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/exiguus/detube/internal/atomicfile"
	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
	"github.com/exiguus/detube/internal/urls"
	"github.com/exiguus/detube/internal/ytdlp"
)

const (
	dirPerm  = 0o755
	filePerm = 0o644
)

type Archiver struct {
	cfg    config.ArchiveConfig
	store  *storage.Store
	runner *ytdlp.Runner
	logger *slog.Logger
	now    func() time.Time
	sleep  func(ctx context.Context, d time.Duration) error
}

type Report struct {
	Channels         int
	ChannelsDeferred int
	OtherURLs        int
	VideosBefore     int
	VideosAfter      int
	VideosNew        int
	VideosPruned     int
	FailedURLs       int
	SkippedLines     int
}

func New(cfg config.ArchiveConfig, store *storage.Store, logger *slog.Logger) *Archiver {
	return NewWithClock(cfg, store, logger, time.Now)
}

func NewWithClock(
	cfg config.ArchiveConfig,
	store *storage.Store,
	logger *slog.Logger,
	now func() time.Time,
) *Archiver {
	if now == nil {
		now = time.Now
	}
	runner := ytdlp.NewRunner(
		cfg.YtdlpBin, store.ConfPath(), store.ArchivePath(), store.Root(),
		cfg.MinDurationSeconds, logger,
	)
	return &Archiver{
		cfg:    cfg,
		store:  store,
		runner: runner,
		logger: logger,
		now:    now,
		sleep:  sleepContext,
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("sleep canceled: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}

func (a *Archiver) Run(ctx context.Context) (*Report, error) {
	report := &Report{
		Channels: 0, ChannelsDeferred: 0, OtherURLs: 0,
		VideosBefore: 0, VideosAfter: 0, VideosNew: 0, VideosPruned: 0,
		FailedURLs: 0, SkippedLines: 0,
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, fmt.Errorf("archive canceled: %w", ctxErr)
	}
	a.logInfo(ctx, "archive run started", slog.String("url_file", a.cfg.URLFile))
	if err := a.ensureConf(); err != nil {
		return nil, err
	}
	entries, lineErrors, err := urls.Load(a.cfg.URLFile)
	if err != nil {
		return nil, fmt.Errorf("load url file: %w", err)
	}
	report.SkippedLines = len(lineErrors)
	a.logInfo(ctx, "archive url entries loaded",
		slog.Int("entries", len(entries)), slog.Int("skipped_lines", len(lineErrors)))
	for _, lineErr := range lineErrors {
		a.logWarn(ctx, "skipping unusable url file line", slog.Any("err", lineErr))
	}
	before, err := a.store.ListVideos()
	if err != nil {
		return nil, fmt.Errorf("list videos: %w", err)
	}
	report.VideosBefore = len(before)
	if herr := a.healArchive(before); herr != nil {
		return nil, herr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, fmt.Errorf("archive canceled: %w", ctxErr)
	}
	if perr := a.processEntries(ctx, entries, report); perr != nil {
		return nil, perr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, fmt.Errorf("archive canceled: %w", ctxErr)
	}
	pruned, perr := a.pruneChannels(ctx)
	if perr != nil {
		return nil, perr
	}
	report.VideosPruned = pruned
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, fmt.Errorf("archive canceled: %w", ctxErr)
	}
	if uerr := a.updateChannelCounts(); uerr != nil {
		return nil, uerr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, fmt.Errorf("archive canceled: %w", ctxErr)
	}
	after, err := a.store.ListVideos()
	if err != nil {
		return nil, fmt.Errorf("list videos: %w", err)
	}
	report.VideosAfter = len(after)
	report.VideosNew = countNew(before, after)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, fmt.Errorf("archive canceled: %w", ctxErr)
	}
	return report, nil
}

// Deferred channels do not consume a pause and remain eligible for the next run.
func (a *Archiver) processEntries(ctx context.Context, entries []urls.Entry, report *Report) error {
	selection, err := a.selectChannels(ctx, entries)
	if err != nil {
		return err
	}
	processed := 0
	for index, entry := range entries {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("archive entry canceled: %w", ctxErr)
		}
		if selection.enabled && entry.Kind == urls.KindChannel && !selection.selected[index] {
			report.ChannelsDeferred++
			a.logWarn(ctx, "channel deferred: per-run channel cap reached",
				slog.String("url", entry.URL), slog.Int("cap", a.cfg.MaxChannelsPerRun))
			continue
		}
		if processed > 0 && a.cfg.ChannelDelaySeconds > 0 {
			delay := time.Duration(a.cfg.ChannelDelaySeconds) * time.Second
			if serr := a.sleep(ctx, delay); serr != nil {
				return fmt.Errorf("pause between url entries: %w", serr)
			}
		}
		processed++
		if perr := a.processEntry(ctx, entry, report); perr != nil {
			return perr
		}
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("archive canceled: %w", ctxErr)
	}
	return a.saveChannelSelection(selection)
}

// Context cancellation is never converted into an ordinary per-URL failure.
func (a *Archiver) processEntry(ctx context.Context, entry urls.Entry, report *Report) error {
	failedBefore := report.FailedURLs
	a.logInfo(ctx, "archive entry started",
		slog.Int("line", entry.Line), slog.String("kind", entry.Kind))
	var processErr error
	if entry.Kind != urls.KindChannel {
		report.OtherURLs++
		processErr = a.processOther(ctx, entry, report)
	} else {
		report.Channels++
		processErr = a.processChannel(ctx, entry, report)
	}
	if processErr != nil {
		return processErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("archive entry canceled: %w", ctxErr)
	}
	a.logInfo(ctx, "archive entry finished",
		slog.Int("line", entry.Line), slog.String("kind", entry.Kind),
		slog.Bool("ok", report.FailedURLs == failedBefore))
	return nil
}

func (a *Archiver) ensureConf() error {
	path := a.store.ConfPath()
	info, err := os.Stat(path)
	if err == nil {
		if info.IsDir() {
			return fmt.Errorf("yt-dlp config %s is a directory", path)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat yt-dlp config %s: %w", path, err)
	}
	if mkdirErr := os.MkdirAll(filepath.Dir(path), dirPerm); mkdirErr != nil {
		return fmt.Errorf("create data dir: %w", mkdirErr)
	}
	if werr := atomicfile.WriteFile(path, []byte(ytdlp.DefaultConf), filePerm); werr != nil {
		return fmt.Errorf("write default yt-dlp.conf: %w", werr)
	}
	if a.logger != nil {
		a.logger.Info("wrote default yt-dlp.conf", slog.String("path", path))
	}
	return nil
}

func (a *Archiver) processChannel(ctx context.Context, entry urls.Entry, report *Report) error {
	a.logInfo(ctx, "channel listing started", slog.Int("line", entry.Line))
	listing, err := a.runner.ListChannel(ctx, entry.ArchiveURL, a.cfg.MaxVideos)
	if err != nil {
		report.FailedURLs++
		a.logError(ctx, "channel listing failed", slog.String("url", entry.URL), slog.Any("err", err))
		return nil
	}
	channelID := listing.ChannelIDOr()
	if channelID == "" {
		report.FailedURLs++
		a.logError(ctx, "channel listing without channel id", slog.String("url", entry.URL))
		return nil
	}
	if storage.SanitizeName(channelID) != channelID {
		report.FailedURLs++
		a.logError(ctx, "channel listing with unsafe channel id",
			slog.String("url", entry.URL), slog.String("channel_id", channelID))
		return nil
	}
	a.logInfo(ctx, "channel listing finished",
		slog.Int("line", entry.Line), slog.String("channel_id", channelID),
		slog.Int("listed_videos", len(listing.Entries)))
	if uerr := a.upsertChannel(ctx, entry, listing, channelID); uerr != nil {
		return uerr
	}
	a.logInfo(ctx, "channel download started",
		slog.Int("line", entry.Line), slog.String("channel_id", channelID))
	downloadErr := a.runner.DownloadChannel(ctx, entry.ArchiveURL, a.cfg.MaxVideos)
	if downloadErr != nil {
		report.FailedURLs++
		a.logError(ctx, "channel download failed", slog.String("url", entry.URL), slog.Any("err", downloadErr))
	}
	a.logInfo(ctx, "channel download finished",
		slog.Int("line", entry.Line), slog.String("channel_id", channelID),
		slog.Bool("ok", downloadErr == nil))
	// Scan even after a failed download: with --ignore-errors partial
	// results may have been downloaded before the failure.
	dir, dirErr := a.store.ChannelMediaDir(channelID)
	if dirErr != nil {
		return fmt.Errorf("select channel media directory: %w", dirErr)
	}
	if serr := a.scanDir(ctx, dir, model.SectionChannel); serr != nil {
		return serr
	}
	return nil
}

func (a *Archiver) processOther(ctx context.Context, entry urls.Entry, report *Report) error {
	a.logInfo(ctx, "other download started", slog.Int("line", entry.Line))
	downloadErr := a.runner.DownloadOther(ctx, entry.URL, a.cfg.MaxVideos)
	if downloadErr != nil {
		report.FailedURLs++
		a.logError(ctx, "download failed", slog.String("url", entry.URL), slog.Any("err", downloadErr))
	}
	a.logInfo(ctx, "other download finished",
		slog.Int("line", entry.Line), slog.Bool("ok", downloadErr == nil))
	dir := filepath.Join(a.store.MediaDir(), "other")
	if err := a.scanDir(ctx, dir, model.SectionOther); err != nil {
		return err
	}
	return nil
}

// FirstSeen is preserved once set; avatar failures are non-fatal and keep
// any previously archived avatar.
func (a *Archiver) upsertChannel(
	ctx context.Context,
	entry urls.Entry,
	listing *ytdlp.PlaylistJSON,
	channelID string,
) error {
	existing, _, err := a.store.LoadChannel(channelID)
	if err != nil {
		return fmt.Errorf("load channel %s: %w", channelID, err)
	}
	now := a.now().UTC().Format(time.RFC3339)
	name := listing.ChannelName()
	description := listing.Description
	webpageURL := listing.ChannelURL
	avatarURL := ""
	avatarFile := ""
	if webpageURL == "" {
		webpageURL = listing.WebpageURL
	}
	firstSeen := now
	videoCount := 0
	if existing != nil {
		firstSeen = existing.FirstSeen
		videoCount = existing.VideoCount
		avatarURL = existing.AvatarURL
		avatarFile = existing.AvatarFile
		if name == "" {
			name = existing.Name
		}
		if description == "" {
			description = existing.Description
		}
		if webpageURL == "" {
			webpageURL = existing.WebpageURL
		}
	}
	if listedAvatar := listing.AvatarURL(); listedAvatar != "" {
		file, aerr := a.archiveAvatar(ctx, channelID, listedAvatar, existing)
		if aerr != nil {
			a.logWarn(ctx, "channel avatar download failed",
				slog.String("channel", channelID), slog.Any("err", aerr))
		} else {
			avatarURL = listedAvatar
			avatarFile = file
		}
	}
	channel := &model.Channel{
		Type:           model.TypeChannel,
		ID:             channelID,
		Name:           name,
		Description:    description,
		URL:            entry.URL,
		WebpageURL:     webpageURL,
		VideosTabURL:   entry.ArchiveURL,
		AvatarURL:      avatarURL,
		AvatarFile:     avatarFile,
		VideoCount:     videoCount,
		FirstSeen:      firstSeen,
		LastArchivedAt: now,
	}
	if serr := a.store.SaveChannel(channel, channelBody(name)); serr != nil {
		return fmt.Errorf("save channel %s: %w", channelID, serr)
	}
	return nil
}

func channelBody(name string) string {
	return "# " + name + "\n"
}

func (a *Archiver) updateChannelCounts() error {
	channels, err := a.store.ListChannels()
	if err != nil {
		return fmt.Errorf("list channels: %w", err)
	}
	videos, err := a.store.ListVideos()
	if err != nil {
		return fmt.Errorf("list videos: %w", err)
	}
	counts := make(map[string]int)
	for _, video := range videos {
		// Only channel-section videos count toward a channel.
		if video.ChannelID != "" && video.Section == model.SectionChannel {
			counts[video.ChannelID]++
		}
	}
	for _, channel := range channels {
		count := counts[channel.ID]
		if count == channel.VideoCount {
			continue
		}
		channel.VideoCount = count
		if serr := a.store.SaveChannel(channel, channelBody(channel.Name)); serr != nil {
			return fmt.Errorf("save channel %s: %w", channel.ID, serr)
		}
	}
	return nil
}

func countNew(before, after []*model.Video) int {
	seen := make(map[string]bool, len(before))
	for _, video := range before {
		seen[video.ID] = true
	}
	count := 0
	for _, video := range after {
		if !seen[video.ID] {
			count++
		}
	}
	return count
}

// Nil-safe so domain tests and library users can omit logging.
func (a *Archiver) logInfo(ctx context.Context, msg string, args ...any) {
	if a.logger != nil {
		a.logger.InfoContext(ctx, msg, args...)
	}
}

func (a *Archiver) logWarn(ctx context.Context, msg string, args ...any) {
	if a.logger != nil {
		a.logger.WarnContext(ctx, msg, args...)
	}
}

func (a *Archiver) logError(ctx context.Context, msg string, args ...any) {
	if a.logger != nil {
		a.logger.ErrorContext(ctx, msg, args...)
	}
}
