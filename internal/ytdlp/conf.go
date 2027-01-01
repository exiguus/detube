package ytdlp

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/exiguus/detube/internal/atomicfile"
)

const (
	confDirPerm  = 0o755
	confFilePerm = 0o644
)

// DefaultConf is the yt-dlp configuration file content written to
// <data>/yt-dlp.conf when the file does not exist yet. The archiver passes
// it via --config-locations together with --ignore-config; options the
// archiver needs itself are passed on the command line and override this
// file.
const DefaultConf = `# yt-dlp configuration for detube.
#
# This file is passed to yt-dlp via --config-locations on every archive run,
# together with --ignore-config: no other yt-dlp config files (user or
# system) are loaded, so nothing overrides these settings silently.
# Edit it to change download behavior; lines starting with # are comments.
# The archiver itself always enforces: --write-info-json, --write-thumbnail,
# --download-archive <data>/archive.txt, the output templates, the minimum
# video duration (DETUBE_MIN_DURATION_SECONDS), --playlist-end and
# --max-downloads, so metadata and files stay where the archive expects them.
# Other playlists continue from the download archive on later runs.

# --- JavaScript runtime (required for YouTube with yt-dlp 2026+) ---
# YouTube extraction needs a JS runtime to solve challenges; without one,
# downloads fail with HTTP 403. deno is enabled by default (the Docker image
# ships it); this line additionally enables node, which most dev machines
# have. A requested runtime that is not installed is skipped with a warning.
--js-runtimes node
# The challenge solver script (EJS) is fetched from the yt-dlp/ejs GitHub
# release on first use; without it some formats are missing or their URLs
# return 403.
--remote-components ejs:github
# Keep the yt-dlp cache (including the solver script) inside the data
# directory so it survives one-shot container runs. The path is relative to
# the data directory, which is yt-dlp's working directory.
--cache-dir .cache

# --- Gentleness toward YouTube ---
# Cap the download bandwidth: 15 MiB/s is about 120 Mbit/s, like a cheap
# DSL line — downloads stay gentle on your connection and leave room for
# other traffic. Raise it (e.g. 50M) or comment it out for faster links.
--limit-rate 15M
# Sleep between requests and before each download; retry failed requests
# with exponential backoff (HTTP errors including 429 are retried by
# yt-dlp by default; these settings make the backoff explicit and gentle).
--sleep-requests 1.5
--sleep-interval 5
--max-sleep-interval 20
--retries 10
--fragment-retries 10
--extractor-retries 3
--retry-sleep exp=2:20

# If errors are not ignored, downloading playlists/channels stops on an
# error, which means the rest won't be downloaded if one video is deleted,
# privated, or otherwise broken.
--ignore-errors

# Write subtitles (manual subs only, no auto-generated ones) and the video
# description next to the video file.
--write-subs
--sub-langs all,-live_chat
--write-description

# --- Format: small files, good browser quality ---
# h264 (avc1) + aac (mp4a) in an mp4 container plays in every browser.
# Video is capped at 1080p, audio at 160 kbit/s: roughly 1-2.5 GB per hour
# of video. Lower the height cap to 720 (about half the size) or 480 for
# smaller files. AV1/VP9 formats are smaller but not playable in every
# browser, so they are only a last-resort fallback here.
--format bv*[height<=1080][vcodec^=avc1]+ba[acodec^=mp4a][abr<=160]/bv*[height<=1080][ext=mp4]+ba[ext=m4a][abr<=160]/b[height<=1080][ext=mp4]/bv*[height<=720][vcodec^=avc1]+ba[acodec^=mp4a]/b[height<=720]/b
--merge-output-format mp4

# Faststart: move the moov atom to the front of merged files so browsers
# can start playback before the file is fully downloaded.
--postprocessor-args "Merger+ffmpeg_o:-movflags +faststart"

# Not using ipv6 can sometimes prevent 429 bans.
#--force-ipv4

# Use cookies to bypass age-restrictions and paid/member content.
#--cookies cookies.txt
#--cookies-from-browser chrome
`

// EnsureConf creates the user-editable yt-dlp config when it is missing.
func EnsureConf(path string, logger *slog.Logger) error {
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
	if mkdirErr := os.MkdirAll(filepath.Dir(path), confDirPerm); mkdirErr != nil {
		return fmt.Errorf("create data dir: %w", mkdirErr)
	}
	if werr := atomicfile.WriteFile(path, []byte(DefaultConf), confFilePerm); werr != nil {
		return fmt.Errorf("write default yt-dlp.conf: %w", werr)
	}
	if logger != nil {
		logger.Info("wrote default yt-dlp.conf", slog.String("path", path))
	}
	return nil
}
