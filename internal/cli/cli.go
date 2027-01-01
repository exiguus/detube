// Package cli implements the detube command-line interface: subcommand
// dispatch, dotenv and configuration loading, and logger setup.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/exiguus/detube"
	"github.com/exiguus/detube/internal/archiver"
	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/sitegen"
	"github.com/exiguus/detube/internal/storage"
)

const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2

	logLevelDebug = "debug"
	logLevelWarn  = "warn"
	logLevelError = "error"

	usageText = `detube — personal YouTube archiver

Downloads channels and single videos with yt-dlp and generates a static
website to watch the archive locally, without opening youtube.com.

Usage: detube <command>

Commands:
  serve     Start the HTTP server (default when no command is given).
  archive   Download new videos for all URLs in the URL list file, prune
            channels over their keep limit, check the total size cap.
  sitegen   Generate the static website from the markdown data.
  run       Pipeline: archive -> sitegen.
  notify    Send the newest not-yet-notified videos via Telegram.
  import    Add up to 10 new YouTube URLs from Miniflux feeds to the URL list.
            Playlists with deterministic IDs (UU, UULF, UUSH, UULV, UUMO) resolve
            to channels instantly; others need a verified single-channel lookup.
  help      Show this help text.

The URL list file (DETUBE_URL_FILE, default <data>/urls.txt) holds one URL
per line: channel URLs are archived as channels (newest videos window,
DETUBE_MAX_VIDEOS, default 10), every other URL (single video, playlist)
is downloaded into the "other" section. Lines starting with # are comments.
Videos shorter than DETUBE_MIN_DURATION_SECONDS (default 600) are skipped.

Configuration is read from the environment and the gitignored .env file
(see .env.example for the full reference).`
)

// unknownCommandError marks an unrecognized subcommand so Main can print
// usage and exit with a usage error code.
type unknownCommandError struct {
	Command string
}

func (e *unknownCommandError) Error() string {
	return fmt.Sprintf("unknown command %q", e.Command)
}

// Main is the entrypoint of the detube executable; it returns the process
// exit code.
func Main(args []string) int {
	return mainWithLogWriter(args, os.Stdout)
}

func mainWithLogWriter(args []string, logWriter io.Writer) int {
	envFile, envErr := loadEnvFile()
	logger := newLoggerWithWriter(logWriter)
	if envErr != nil {
		logger.Warn("failed to load env file", slog.String("path", envFile), slog.Any("err", envErr))
	}

	cfg := config.Load()

	command := config.CommandServe
	if len(args) > 0 {
		command = args[0]
	}
	if command == "help" || command == "-h" || command == "--help" {
		fmt.Fprint(os.Stderr, usageText)
		return exitOK
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store := storage.New(cfg.DataDir)
	logConfigWarnings(ctx, command, logger)
	started := time.Now()
	logger.InfoContext(ctx, "command started", slog.String("command", command))
	runErr := runCommand(ctx, command, cfg, store, logger, started)
	for _, file := range store.CorruptFiles() {
		logger.WarnContext(ctx, "quarantined corrupt markdown file",
			slog.String("path", file.Path), slog.Any("err", file.Err))
	}
	result := commandResult{Command: command, Err: runErr, Started: started}
	return finishCommand(ctx, store, logger, result, time.Now)
}

type commandResult struct {
	Command string
	Err     error
	Started time.Time
}

// finishCommand writes the run status file (except for usage errors), logs
// the outcome and returns the exit code; status writing is best effort and
// never changes the exit code.
func finishCommand(
	ctx context.Context,
	store *storage.Store,
	logger *slog.Logger,
	result commandResult,
	now func() time.Time,
) int {
	finished := now()
	duration := finished.Sub(result.Started)
	var usageErr *unknownCommandError
	if errors.As(result.Err, &usageErr) {
		logCommandFailure(ctx, logger, result, duration)
		fmt.Fprintf(os.Stderr, "%v\n\n", result.Err)
		fmt.Fprint(os.Stderr, usageText)
		return exitUsage
	}
	writeRunStatus(ctx, store, logger, result, finished)
	if result.Err == nil {
		logger.InfoContext(ctx, "command finished",
			slog.String("command", result.Command), slog.Duration("duration", duration))
		return exitOK
	}
	logCommandFailure(ctx, logger, result, duration)
	return exitError
}

func logCommandFailure(
	ctx context.Context,
	logger *slog.Logger,
	result commandResult,
	duration time.Duration,
) {
	logger.ErrorContext(ctx, "command failed",
		slog.String("command", result.Command), slog.Any("err", result.Err),
		slog.Duration("duration", duration))
}

// writeRunStatus saves the command outcome as status.md so failed cron runs
// stay visible; write failures are logged and ignored (observability must
// not break the work).
func writeRunStatus(
	ctx context.Context,
	store *storage.Store,
	logger *slog.Logger,
	result commandResult,
	finished time.Time,
) {
	status := &model.RunStatus{
		Type:             model.TypeRunStatus,
		Command:          result.Command,
		Started:          result.Started.UTC().Format(time.RFC3339),
		Finished:         finished.UTC().Format(time.RFC3339),
		OK:               result.Err == nil,
		Error:            "",
		Channels:         0,
		ChannelsDeferred: 0,
		OtherURLs:        0,
		VideosBefore:     0,
		VideosAfter:      0,
		VideosNew:        0,
		VideosPruned:     0,
		FailedURLs:       0,
		SkippedLines:     0,
	}
	outcome := "ok"
	if result.Err != nil {
		status.Error = result.Err.Error()
		outcome = "failed: " + result.Err.Error()
	}
	body := "# detube run status\n\n" +
		"- Command: `" + result.Command + "`\n" +
		"- Started: " + status.Started + "\n" +
		"- Finished: " + status.Finished + "\n" +
		"- Result: " + outcome + "\n"
	if serr := store.SaveRunStatus(status, body); serr != nil {
		logger.WarnContext(ctx, "write run status failed", slog.Any("err", serr))
	}
}

func logConfigWarnings(ctx context.Context, command string, logger *slog.Logger) {
	for _, warning := range config.FallbackWarnings(command) {
		logger.WarnContext(ctx, "configuration warning", slog.Any("err", warning))
	}
}

// runCommand validates the configuration and dispatches the command;
// archive/run validation failures also update archive-status.md.
func runCommand(
	ctx context.Context,
	command string,
	cfg config.Config,
	store *storage.Store,
	logger *slog.Logger,
	started time.Time,
) error {
	if err := cfg.Validate(command); err != nil {
		wrapped := fmt.Errorf("invalid configuration: %w", err)
		if command == config.CommandArchive || command == config.CommandRun {
			result := commandResult{Command: command, Err: wrapped, Started: started}
			writeArchiveStatus(ctx, store, logger, result, time.Now(), nil)
		}
		return wrapped
	}
	return dispatch(ctx, command, cfg, store, logger)
}

func dispatch(
	ctx context.Context,
	command string,
	cfg config.Config,
	store *storage.Store,
	logger *slog.Logger,
) error {
	switch command {
	case config.CommandServe:
		if err := detube.Run(cfg, logger); err != nil {
			return fmt.Errorf("serve: %w", err)
		}
		return nil
	case config.CommandArchive:
		return runArchive(ctx, cfg, store, logger)
	case config.CommandSitegen:
		return runSitegen(ctx, cfg, store, logger)
	case config.CommandRun:
		return runPipeline(ctx, cfg, store, logger)
	case config.CommandNotify:
		return runNotify(ctx, cfg, store, logger)
	case config.CommandImport:
		return runImport(ctx, cfg, store, logger)
	default:
		return &unknownCommandError{Command: command}
	}
}

// runArchive runs one archive pass and persists the report so a following
// sitegen step can render it.
func runArchive(ctx context.Context, cfg config.Config, store *storage.Store, logger *slog.Logger) error {
	started := time.Now()
	report, err := executeArchive(ctx, cfg, store, logger)
	result := commandResult{Command: config.CommandArchive, Err: err, Started: started}
	writeArchiveStatus(ctx, store, logger, result, time.Now(), report)
	return err
}

func executeArchive(
	ctx context.Context,
	cfg config.Config,
	store *storage.Store,
	logger *slog.Logger,
) (*archiver.Report, error) {
	runner := archiver.New(cfg.Archive, store, logger)
	report, err := runner.Run(ctx)
	if err != nil {
		return report, fmt.Errorf("archive: %w", err)
	}
	logger.InfoContext(ctx, "archive finished",
		slog.Int("channels", report.Channels),
		slog.Int("channels_deferred", report.ChannelsDeferred),
		slog.Int("other_urls", report.OtherURLs),
		slog.Int("videos_before", report.VideosBefore),
		slog.Int("videos_after", report.VideosAfter),
		slog.Int("videos_new", report.VideosNew),
		slog.Int("videos_pruned", report.VideosPruned),
		slog.Int("failed_urls", report.FailedURLs),
		slog.Int("skipped_lines", report.SkippedLines))
	checkArchiveSize(ctx, cfg, store, runner, logger)
	return report, nil
}

// writeArchiveStatus saves the archive report separately from status.md so
// sitegen and notify cannot erase it; write failures are logged and ignored.
func writeArchiveStatus(
	ctx context.Context,
	store *storage.Store,
	logger *slog.Logger,
	result commandResult,
	finished time.Time,
	report *archiver.Report,
) {
	status := &model.RunStatus{
		Type:             model.TypeArchiveStatus,
		Command:          result.Command,
		Started:          result.Started.UTC().Format(time.RFC3339),
		Finished:         finished.UTC().Format(time.RFC3339),
		OK:               result.Err == nil,
		Error:            "",
		Channels:         0,
		ChannelsDeferred: 0,
		OtherURLs:        0,
		VideosBefore:     0,
		VideosAfter:      0,
		VideosNew:        0,
		VideosPruned:     0,
		FailedURLs:       0,
		SkippedLines:     0,
	}
	if result.Err != nil {
		status.Error = result.Err.Error()
	}
	setArchiveReport(status, report)
	if serr := store.SaveArchiveStatus(status, archiveStatusBody(status)); serr != nil {
		logger.WarnContext(ctx, "write archive status failed", slog.Any("err", serr))
	}
}

func setArchiveReport(status *model.RunStatus, report *archiver.Report) {
	if report == nil {
		return
	}
	status.Channels = report.Channels
	status.ChannelsDeferred = report.ChannelsDeferred
	status.OtherURLs = report.OtherURLs
	status.VideosBefore = report.VideosBefore
	status.VideosAfter = report.VideosAfter
	status.VideosNew = report.VideosNew
	status.VideosPruned = report.VideosPruned
	status.FailedURLs = report.FailedURLs
	status.SkippedLines = report.SkippedLines
}

func archiveStatusBody(status *model.RunStatus) string {
	outcome := "ok"
	if !status.OK {
		outcome = "failed: " + status.Error
	}
	return "# detube archive status\n\n" +
		"- Command: `" + status.Command + "`\n" +
		"- Started: " + status.Started + "\n" +
		"- Finished: " + status.Finished + "\n" +
		"- Result: " + outcome + "\n" +
		"- Channels: " + strconv.Itoa(status.Channels) + "\n" +
		"- Channels deferred: " + strconv.Itoa(status.ChannelsDeferred) + "\n" +
		"- Other URLs: " + strconv.Itoa(status.OtherURLs) + "\n" +
		"- Videos before: " + strconv.Itoa(status.VideosBefore) + "\n" +
		"- Videos after: " + strconv.Itoa(status.VideosAfter) + "\n" +
		"- New videos: " + strconv.Itoa(status.VideosNew) + "\n" +
		"- Pruned videos: " + strconv.Itoa(status.VideosPruned) + "\n" +
		"- Failed URLs: " + strconv.Itoa(status.FailedURLs) + "\n" +
		"- Skipped lines: " + strconv.Itoa(status.SkippedLines) + "\n"
}

func runSitegen(ctx context.Context, cfg config.Config, store *storage.Store, logger *slog.Logger) error {
	logger.InfoContext(ctx, "site generation started", slog.String("dir", store.SiteDir()))
	generator := sitegen.NewGenerator(store, logger, cfg.Web.BaseURL, sitegen.Limits{
		MaxTotalSizeGB:    cfg.Archive.MaxTotalSizeGB,
		MaxKeepPerChannel: cfg.Archive.MaxKeepPerChannel,
	})
	if err := generator.Generate(); err != nil {
		return fmt.Errorf("generate site: %w", err)
	}
	return nil
}

func runPipeline(ctx context.Context, cfg config.Config, store *storage.Store, logger *slog.Logger) error {
	steps := []pipelineStep{
		{name: "archive", run: func() error { return runArchive(ctx, cfg, store, logger) }},
		{name: "sitegen", run: func() error { return runSitegen(ctx, cfg, store, logger) }},
	}
	for _, step := range steps {
		logger.InfoContext(ctx, "pipeline step started", slog.String("step", step.name))
		if err := step.run(); err != nil {
			logger.ErrorContext(ctx, "pipeline step failed",
				slog.String("step", step.name), slog.Any("err", err))
			return fmt.Errorf("pipeline step %s: %w", step.name, err)
		}
		logger.InfoContext(ctx, "pipeline step finished", slog.String("step", step.name))
	}
	logger.InfoContext(ctx, "pipeline finished")
	return nil
}

type pipelineStep struct {
	name string
	run  func() error
}

// newLoggerWithWriter builds the application logger from LOG_LEVEL (default
// info); logs go to stdout by default so foreground runs and Docker logs show
// them.
func newLoggerWithWriter(writer io.Writer) *slog.Logger {
	level := new(slog.LevelVar)
	switch strings.ToLower(os.Getenv("LOG_LEVEL")) {
	case logLevelDebug:
		level.Set(slog.LevelDebug)
	case logLevelWarn:
		level.Set(slog.LevelWarn)
	case logLevelError:
		level.Set(slog.LevelError)
	default:
		level.Set(slog.LevelInfo)
	}
	options := &slog.HandlerOptions{Level: level, AddSource: false, ReplaceAttr: nil}
	return slog.New(slog.NewTextHandler(writer, options))
}

// loadEnvFile loads the dotenv file (ENV_FILE or .env); a missing file is
// not an error. The caller creates the logger afterwards so LOG_LEVEL from
// the file is honored.
func loadEnvFile() (string, error) {
	envFile := os.Getenv("ENV_FILE")
	if envFile == "" {
		envFile = config.DefaultEnvFile
	}
	if err := config.LoadDotEnv(envFile); err != nil {
		return envFile, fmt.Errorf("load env file: %w", err)
	}
	return envFile, nil
}
