package ytdlp_test

import (
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/ytdlp"
)

// TestDefaultConf locks the important defaults of the generated yt-dlp.conf:
// bandwidth limit, JS runtime, challenge solver, gentleness and the
// browser-friendly format selection.
func TestDefaultConf(t *testing.T) {
	t.Parallel()
	conf := ytdlp.DefaultConf
	for _, want := range []string{
		"--limit-rate 15M", // ~120 Mbit/s, cheap DSL class
		"--js-runtimes node",
		"--remote-components ejs:github",
		"--cache-dir .cache",
		"--sleep-requests 1.5",
		"--sleep-interval 5",
		"--max-sleep-interval 20",
		"--retry-sleep exp=2:20",
		"--ignore-errors",
		"--format bv*[height<=1080]",
		"--merge-output-format mp4",
		"--postprocessor-args \"Merger+ffmpeg_o:-movflags +faststart\"",
	} {
		if !strings.Contains(conf, want) {
			t.Errorf("DefaultConf missing %q", want)
		}
	}
	// The match filter is structural (runner command line), never in the
	// conf: multiple --match-filter flags OR together and would silently
	// weaken the minimum duration. Check active option lines only — the
	// header comment mentions the structural args on purpose.
	for _, line := range strings.Split(conf, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		for _, structural := range []string{"--match-filter", "--download-archive", "--output"} {
			if strings.HasPrefix(trimmed, structural) {
				t.Errorf("DefaultConf must not contain structural arg %q as an active option", structural)
			}
		}
	}
}
