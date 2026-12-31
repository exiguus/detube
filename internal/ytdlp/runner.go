package ytdlp

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Output templates, relative to the data directory (the working directory of
// every yt-dlp invocation). YouTube channel and video IDs are filename-safe,
// so %(channel_id)s and %(id)s map directly to directory and file names.
const (
	channelOutputTemplate = "media/channels/%(channel_id)s/%(id)s.%(ext)s"
	otherOutputTemplate   = "media/other/%(id)s.%(ext)s"
)

// maxStderrTail caps the stderr snippet included in error messages.
const maxStderrTail = 2000

// Runner invokes the yt-dlp binary with the archive's fixed arguments.
// Download behavior beyond these fixed arguments comes from the
// user-editable yt-dlp.conf file (see DefaultConf).
type Runner struct {
	bin                string
	confFile           string
	archiveFile        string
	workDir            string
	minDurationSeconds int
	logger             *slog.Logger
}

// NewRunner returns a Runner. All paths are absolutized so they stay valid
// regardless of the working directory of the yt-dlp process.
// minDurationSeconds is the minimum video duration for downloads (shorter
// videos are skipped via a match filter); values <= 0 disable the filter.
func NewRunner(
	bin, confFile, archiveFile, workDir string,
	minDurationSeconds int,
	logger *slog.Logger,
) *Runner {
	abs := func(path string) string {
		resolved, err := filepath.Abs(path)
		if err != nil {
			return path
		}
		return resolved
	}
	return &Runner{
		bin:                bin,
		confFile:           abs(confFile),
		archiveFile:        abs(archiveFile),
		workDir:            abs(workDir),
		minDurationSeconds: minDurationSeconds,
		logger:             logger,
	}
}

// Check reports whether the yt-dlp binary is found in PATH.
func (r *Runner) Check() error {
	if _, err := exec.LookPath(r.bin); err != nil {
		return fmt.Errorf("yt-dlp binary %q: %w", r.bin, err)
	}
	return nil
}

// baseArgs returns the arguments every invocation shares. These override the
// user configuration file on purpose: the archiver depends on them.
// --ignore-config makes yt-dlp load ONLY the archive's own configuration
// file: without it, user (~/.config/yt-dlp/config) and system
// (/etc/yt-dlp.conf) configs are loaded as well and could silently override
// the archive's settings (bandwidth limit, gentleness, format).
// --no-write-playlist-metafiles keeps playlist-level info.json/thumbnail
// files out of the media directories (the scanner would otherwise mistake
// them for videos); per-video metadata is still written.
func (r *Runner) baseArgs() []string {
	return []string{
		"--ignore-config",
		"--config-locations", r.confFile,
		"--download-archive", r.archiveFile,
		"--write-info-json",
		"--write-thumbnail",
		"--no-write-playlist-metafiles",
		"--no-progress",
	}
}

// matchFilterArgs returns the --match-filter argument pair applied to
// downloads: no active livestreams, and — when configured — only videos
// longer than the minimum duration. It is deliberately not applied to flat
// playlist listings, whose entries carry no reliable duration.
func (r *Runner) matchFilterArgs() []string {
	filter := "!is_live"
	if r.minDurationSeconds > 0 {
		filter = fmt.Sprintf("duration > %d & !is_live", r.minDurationSeconds)
	}
	return []string{"--match-filter", filter}
}

// ListChannel runs a flat-playlist listing of a channel tab and parses the
// result. maxVideos limits the listing to the newest entries.
func (r *Runner) ListChannel(ctx context.Context, tabURL string, maxVideos int) (*PlaylistJSON, error) {
	args := append(r.baseArgs(),
		"--flat-playlist",
		"--dump-single-json",
		"--playlist-end", strconv.Itoa(maxVideos),
		tabURL,
	)
	stdout, err := r.run(ctx, args)
	if err != nil {
		return nil, err
	}
	listing, perr := ParsePlaylistJSON(stdout)
	if perr != nil {
		return nil, perr
	}
	return listing, nil
}

// DownloadChannel downloads the newest maxVideos videos of a channel tab
// into media/channels/<channel_id>/. Already archived videos are skipped via
// the download archive file; videos not matching the match filter (livestreams,
// too short) are skipped as well.
func (r *Runner) DownloadChannel(ctx context.Context, tabURL string, maxVideos int) error {
	args := append(r.baseArgs(),
		"--playlist-end", strconv.Itoa(maxVideos),
		"--output", channelOutputTemplate,
	)
	args = append(args, r.matchFilterArgs()...)
	args = append(args, tabURL)
	_, err := r.run(ctx, args)
	return err
}

// DownloadOther downloads a single video or a whole playlist into
// media/other/. Already archived videos are skipped via the download
// archive file; videos not matching the match filter are skipped as well.
func (r *Runner) DownloadOther(ctx context.Context, rawURL string) error {
	args := append(r.baseArgs(),
		"--output", otherOutputTemplate,
	)
	args = append(args, r.matchFilterArgs()...)
	args = append(args, rawURL)
	_, err := r.run(ctx, args)
	return err
}

// run executes yt-dlp with the given arguments in the data directory and
// returns its stdout. Non-zero exit codes are returned as errors carrying a
// tail of stderr.
func (r *Runner) run(ctx context.Context, args []string) ([]byte, error) {
	//nolint:gosec // G204: the binary and arguments come from the operator's own configuration, not untrusted input.
	cmd := exec.CommandContext(ctx, r.bin, args...)
	cmd.Dir = r.workDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if r.logger != nil {
		r.logger.DebugContext(ctx, "running yt-dlp", slog.String("args", strings.Join(args, " ")))
	}
	if err := cmd.Run(); err != nil {
		tail := stderrTail(stderr.String())
		return nil, fmt.Errorf("yt-dlp failed: %w: %s", err, tail)
	}
	return stdout.Bytes(), nil
}

// stderrTail returns the last maxStderrTail characters of s, trimmed.
func stderrTail(s string) string {
	trimmed := strings.TrimSpace(s)
	if len(trimmed) > maxStderrTail {
		return "..." + trimmed[len(trimmed)-maxStderrTail:]
	}
	return trimmed
}
