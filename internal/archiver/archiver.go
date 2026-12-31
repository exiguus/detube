// Package archiver orchestrates archive runs: it reads the URL list file,
// downloads new videos with yt-dlp and updates the markdown metadata the
// static website is generated from.
//
// Error philosophy: per-URL failures (broken link, deleted video, network
// error) are logged and counted in the Report, and the run continues with
// the remaining URLs. Only systemic failures (unreadable URL file,
// unwritable data directory) abort the run with an error.
package archiver

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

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

// Archiver executes one archive run over the URL list file.
type Archiver struct {
	cfg    config.ArchiveConfig
	store  *storage.Store
	runner *ytdlp.Runner
	logger *slog.Logger
	now    func() time.Time
	sleep  func(ctx context.Context, d time.Duration) error
}

// Report summarizes one archive run.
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

// New returns an Archiver using the current time.
func New(cfg config.ArchiveConfig, store *storage.Store, logger *slog.Logger) *Archiver {
	return NewWithClock(cfg, store, logger, time.Now)
}

// NewWithClock returns an Archiver with a custom clock (used in tests).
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

// sleepContext sleeps for d, returning early when the context is canceled.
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

// Run executes one archive run: it ensures the yt-dlp configuration file
// exists, reads the URL list, re-queues videos whose media files went
// missing, processes every URL (with a per-run channel cap and a pause
// between entries), prunes channels over their keep limit and refreshes the
// channel video counts.
func (a *Archiver) Run(ctx context.Context) (*Report, error) {
	report := &Report{
		Channels: 0, ChannelsDeferred: 0, OtherURLs: 0,
		VideosBefore: 0, VideosAfter: 0, VideosNew: 0, VideosPruned: 0,
		FailedURLs: 0, SkippedLines: 0,
	}
	if err := a.ensureConf(); err != nil {
		return nil, err
	}
	entries, lineErrors, err := urls.Load(a.cfg.URLFile)
	if err != nil {
		return nil, fmt.Errorf("load url file: %w", err)
	}
	report.SkippedLines = len(lineErrors)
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
	if perr := a.processEntries(ctx, entries, report); perr != nil {
		return nil, perr
	}
	pruned, perr := a.pruneChannels(ctx)
	if perr != nil {
		return nil, perr
	}
	report.VideosPruned = pruned
	if uerr := a.updateChannelCounts(); uerr != nil {
		return nil, uerr
	}
	after, err := a.store.ListVideos()
	if err != nil {
		return nil, fmt.Errorf("list videos: %w", err)
	}
	report.VideosAfter = len(after)
	report.VideosNew = countNew(before, after)
	return report, nil
}

// processEntries processes every URL list entry in order: a pause of
// ChannelDelaySeconds between entries (gentleness toward YouTube), at most
// MaxChannelsPerRun channel URLs per run (further channels are deferred to
// the next run), channels via listing + download, everything else as a
// direct download.
func (a *Archiver) processEntries(ctx context.Context, entries []urls.Entry, report *Report) error {
	channelsDone := 0
	for index, entry := range entries {
		if index > 0 && a.cfg.ChannelDelaySeconds > 0 {
			delay := time.Duration(a.cfg.ChannelDelaySeconds) * time.Second
			if serr := a.sleep(ctx, delay); serr != nil {
				return fmt.Errorf("pause between url entries: %w", serr)
			}
		}
		if entry.Kind != urls.KindChannel {
			report.OtherURLs++
			if perr := a.processOther(ctx, entry, report); perr != nil {
				return perr
			}
			continue
		}
		if a.cfg.MaxChannelsPerRun > 0 && channelsDone >= a.cfg.MaxChannelsPerRun {
			report.ChannelsDeferred++
			a.logWarn(ctx, "channel deferred: per-run channel cap reached",
				slog.String("url", entry.URL), slog.Int("cap", a.cfg.MaxChannelsPerRun))
			continue
		}
		channelsDone++
		report.Channels++
		if perr := a.processChannel(ctx, entry, report); perr != nil {
			return perr
		}
	}
	return nil
}

// ensureConf writes the default yt-dlp.conf when the file does not exist
// yet, so every run has a defined download behavior to start from.
func (a *Archiver) ensureConf() error {
	path := a.store.ConfPath()
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if mkdirErr := os.MkdirAll(filepath.Dir(path), dirPerm); mkdirErr != nil {
		return fmt.Errorf("create data dir: %w", mkdirErr)
	}
	if err := os.WriteFile(path, []byte(ytdlp.DefaultConf), filePerm); err != nil {
		return fmt.Errorf("write default yt-dlp.conf: %w", err)
	}
	if a.logger != nil {
		a.logger.Info("wrote default yt-dlp.conf", slog.String("path", path))
	}
	return nil
}

// processChannel archives one channel URL: it lists the channel's newest
// videos, refreshes the channel metadata, downloads new videos and scans
// the channel's media directory for metadata updates.
func (a *Archiver) processChannel(ctx context.Context, entry urls.Entry, report *Report) error {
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
	if uerr := a.upsertChannel(ctx, entry, listing, channelID); uerr != nil {
		return uerr
	}
	if derr := a.runner.DownloadChannel(ctx, entry.ArchiveURL, a.cfg.MaxVideos); derr != nil {
		report.FailedURLs++
		a.logError(ctx, "channel download failed", slog.String("url", entry.URL), slog.Any("err", derr))
	}
	// Scan even after a failed download: with --ignore-errors partial
	// results may have been downloaded before the failure.
	// YouTube channel IDs are filename-safe, so the sanitized name matches
	// the directory yt-dlp's %(channel_id)s template created.
	dir := filepath.Join(a.store.MediaDir(), "channels", storage.SanitizeName(channelID))
	if serr := a.scanDir(ctx, dir, model.SectionChannel); serr != nil {
		return serr
	}
	return nil
}

// processOther archives one single-video or playlist URL into the other
// section and scans the other media directory for metadata updates.
func (a *Archiver) processOther(ctx context.Context, entry urls.Entry, report *Report) error {
	if err := a.runner.DownloadOther(ctx, entry.URL); err != nil {
		report.FailedURLs++
		a.logError(ctx, "download failed", slog.String("url", entry.URL), slog.Any("err", err))
	}
	dir := filepath.Join(a.store.MediaDir(), "other")
	if err := a.scanDir(ctx, dir, model.SectionOther); err != nil {
		return err
	}
	return nil
}

// upsertChannel creates or updates the channel metadata from a listing.
// FirstSeen is preserved once set; LastArchivedAt is refreshed on every
// successful processing. Avatar failures are non-fatal and preserve any
// previously archived avatar.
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

// channelBody returns the markdown body of a channel file.
func channelBody(name string) string {
	return "# " + name + "\n"
}

// updateChannelCounts refreshes the video count of every stored channel
// from the current video metadata.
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
		// Only channel-section videos count toward a channel: a video
		// posted via the other section belongs to that section alone.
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

// countNew returns how many video IDs in after are not present in before.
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

// logWarn logs a warning when a logger is configured.
func (a *Archiver) logWarn(ctx context.Context, msg string, args ...any) {
	if a.logger != nil {
		a.logger.WarnContext(ctx, msg, args...)
	}
}

// logError logs an error when a logger is configured.
func (a *Archiver) logError(ctx context.Context, msg string, args ...any) {
	if a.logger != nil {
		a.logger.ErrorContext(ctx, msg, args...)
	}
}
