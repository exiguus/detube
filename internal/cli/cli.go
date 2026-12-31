// Package cli implements the detube command-line interface: subcommand
// dispatch, dotenv and configuration loading, and logger setup.
package cli

import (
	"context"
	"errors"
	"fmt"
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
// the usage text and exit with a usage error code.
type unknownCommandError struct {
	Command string
}

func (e *unknownCommandError) Error() string {
	return fmt.Sprintf("unknown command %q", e.Command)
}

// Main is the entrypoint of the detube executable. It loads the dotenv
// file and the configuration, then runs the requested subcommand (serve by
// default). It returns the process exit code.
func Main(args []string) int {
	logger := newLogger()
	loadEnvFile(logger)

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
	runErr := runCommand(ctx, command, cfg, store, logger, started)
	for _, file := range store.CorruptFiles() {
		logger.WarnContext(ctx, "quarantined corrupt markdown file",
			slog.String("path", file.Path), slog.Any("err", file.Err))
	}
	result := commandResult{Command: command, Err: runErr, Started: started}
	return finishCommand(ctx, store, logger, result, time.Now)
}

// commandResult bundles the outcome of one dispatched command for
// finishCommand.
type commandResult struct {
	Command string
	Err     error
	Started time.Time
}

// finishCommand records the outcome of a finished command and returns the
// process exit code: it writes the run status file (except for usage
// errors) and logs failures. Status writing is best effort — it never
// changes the exit code.
func finishCommand(
	ctx context.Context,
	store *storage.Store,
	logger *slog.Logger,
	result commandResult,
	now func() time.Time,
) int {
	var usageErr *unknownCommandError
	if errors.As(result.Err, &usageErr) {
		fmt.Fprintf(os.Stderr, "%v\n\n", result.Err)
		fmt.Fprint(os.Stderr, usageText)
		return exitUsage
	}
	writeRunStatus(ctx, store, logger, result, now())
	if result.Err == nil {
		return exitOK
	}
	logger.ErrorContext(ctx, "command failed",
		slog.String("command", result.Command), slog.Any("err", result.Err))
	return exitError
}

// writeRunStatus saves the outcome of a command as status.md in the data
// directory so failed cron runs stay visible after the fact. Write failures
// are logged and otherwise ignored: observability must not break the work.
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

// logConfigWarnings logs configuration problems that do not stop the command
// (silent fallbacks to defaults, invalid settings the command does not use)
// as warnings, so misconfiguration stays visible without breaking the run.
func logConfigWarnings(ctx context.Context, command string, logger *slog.Logger) {
	for _, warning := range config.FallbackWarnings(command) {
		logger.WarnContext(ctx, "configuration warning", slog.Any("err", warning))
	}
}

// runCommand validates the configuration for the given command and then
// dispatches it. Validation failures are returned like any other command
// failure so they are recorded in status.md; archive/run validation failures
// also update archive-status.md. Unknown commands pass validation and are
// reported by dispatch as usage errors.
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
			result := commandResult{Command: config.CommandArchive, Err: wrapped, Started: started}
			writeArchiveStatus(ctx, store, logger, result, time.Now(), nil)
		}
		return wrapped
	}
	return dispatch(ctx, command, cfg, store, logger)
}

// dispatch runs a single subcommand.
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
		return runImport(ctx, cfg, logger)
	default:
		return &unknownCommandError{Command: command}
	}
}

// runArchive downloads new videos for all URLs in the URL list file,
// updates the markdown metadata and checks the total media size against the
// configured cap (warning log + optional Telegram warning). It persists the
// report before returning so a following sitegen step can render it.
func runArchive(ctx context.Context, cfg config.Config, store *storage.Store, logger *slog.Logger) error {
	started := time.Now()
	report, err := executeArchive(ctx, cfg, store, logger)
	result := commandResult{Command: config.CommandArchive, Err: err, Started: started}
	writeArchiveStatus(ctx, store, logger, result, time.Now(), report)
	return err
}

// executeArchive performs one archive run and its best-effort size check.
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

// writeArchiveStatus saves the last archive report separately from status.md
// so sitegen and notify commands cannot erase it. Write failures are logged
// and otherwise ignored: observability must not break the archive run.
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

// setArchiveReport copies the counters of one archive run into its status.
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

// archiveStatusBody renders the human-readable body of archive-status.md.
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

// runSitegen generates the static website from the markdown data.
func runSitegen(ctx context.Context, cfg config.Config, store *storage.Store, logger *slog.Logger) error {
	generator := sitegen.NewGenerator(store, logger, cfg.Web.BaseURL, sitegen.Limits{
		MaxTotalSizeGB:    cfg.Archive.MaxTotalSizeGB,
		MaxKeepPerChannel: cfg.Archive.MaxKeepPerChannel,
	})
	if err := generator.Generate(); err != nil {
		return fmt.Errorf("generate site: %w", err)
	}
	logger.InfoContext(ctx, "site generated", slog.String("dir", store.SiteDir()))
	return nil
}

// runPipeline runs the archive pipeline: archive, then sitegen.
func runPipeline(ctx context.Context, cfg config.Config, store *storage.Store, logger *slog.Logger) error {
	steps := []pipelineStep{
		{name: "archive", run: func() error { return runArchive(ctx, cfg, store, logger) }},
		{name: "sitegen", run: func() error { return runSitegen(ctx, cfg, store, logger) }},
	}
	for _, step := range steps {
		logger.InfoContext(ctx, "pipeline step started", slog.String("step", step.name))
		if err := step.run(); err != nil {
			return fmt.Errorf("pipeline step %s: %w", step.name, err)
		}
	}
	logger.InfoContext(ctx, "pipeline finished")
	return nil
}

// pipelineStep is a named step of the archive pipeline.
type pipelineStep struct {
	name string
	run  func() error
}

// newLogger builds the application logger from the LOG_LEVEL environment
// variable (debug, info, warn, error; default info).
func newLogger() *slog.Logger {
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
	return slog.New(slog.NewTextHandler(os.Stderr, options))
}

// loadEnvFile loads the dotenv file (ENV_FILE or .env). A missing file is
// not an error; real environment variables take precedence.
func loadEnvFile(logger *slog.Logger) {
	envFile := os.Getenv("ENV_FILE")
	if envFile == "" {
		envFile = config.DefaultEnvFile
	}
	if err := config.LoadDotEnv(envFile); err != nil {
		logger.Warn("failed to load env file", slog.String("path", envFile), slog.Any("err", err))
	}
}
