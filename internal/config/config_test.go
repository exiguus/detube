package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/config"
)

// clearEnv empties all configuration keys so tests do not depend on the
// developer's shell environment.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"DETUBE_DATA_DIR", "DETUBE_URL_FILE", "DETUBE_MAX_VIDEOS", "DETUBE_YTDLP",
		"DETUBE_MIN_DURATION_SECONDS", "DETUBE_MAX_KEEP_PER_CHANNEL",
		"DETUBE_MAX_CHANNELS_PER_RUN", "DETUBE_CHANNEL_DELAY_SECONDS",
		"DETUBE_MAX_TOTAL_SIZE_GB", "DETUBE_TELEGRAM_NEWEST",
		"TELEGRAM_TOKEN", "TELEGRAM_CHAT_ID", "MINIFLUX_URL", "MINIFLUX_API_KEY",
		"PORT", "RATE_LIMIT_RPS", "RATE_LIMIT_BURST", "WEB_BASE_URL", "TRUSTED_PROXIES",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)
	cfg := config.Load()
	if cfg.DataDir != "./data" {
		t.Errorf("data dir = %q", cfg.DataDir)
	}
	if cfg.Archive.URLFile != filepath.Join("./data", "urls.txt") {
		t.Errorf("url file = %q", cfg.Archive.URLFile)
	}
	if cfg.Archive.MaxVideos != 10 {
		t.Errorf("max videos = %d", cfg.Archive.MaxVideos)
	}
	if cfg.Archive.YtdlpBin != "yt-dlp" {
		t.Errorf("ytdlp bin = %q", cfg.Archive.YtdlpBin)
	}
	if cfg.Archive.MinDurationSeconds != 600 {
		t.Errorf("min duration = %d, want 600", cfg.Archive.MinDurationSeconds)
	}
	if cfg.Archive.MaxKeepPerChannel != 0 {
		t.Errorf("max keep per channel = %d, want 0 (disabled)", cfg.Archive.MaxKeepPerChannel)
	}
	if cfg.Archive.MaxChannelsPerRun != 10 {
		t.Errorf("max channels per run = %d, want 10", cfg.Archive.MaxChannelsPerRun)
	}
	if cfg.Archive.ChannelDelaySeconds != 10 {
		t.Errorf("channel delay = %d, want 10", cfg.Archive.ChannelDelaySeconds)
	}
	if cfg.Archive.MaxTotalSizeGB != 100 {
		t.Errorf("max total size = %f, want 100", cfg.Archive.MaxTotalSizeGB)
	}
	if cfg.Notify.NewestN != 3 {
		t.Errorf("telegram newest = %d, want 3", cfg.Notify.NewestN)
	}
	if cfg.Notify.Configured() {
		t.Error("notify should not be configured without token/chat id")
	}
	if cfg.Web.Port != "8080" {
		t.Errorf("port = %q", cfg.Web.Port)
	}
}

func TestMaxVideosCap(t *testing.T) {
	clearEnv(t)
	t.Setenv("DETUBE_MAX_VIDEOS", "5000")
	if got := config.Load().Archive.MaxVideos; got != config.HardCapMaxVideos {
		t.Errorf("max videos = %d, want cap %d", got, config.HardCapMaxVideos)
	}
	t.Setenv("DETUBE_MAX_VIDEOS", "5")
	if got := config.Load().Archive.MaxVideos; got != 5 {
		t.Errorf("max videos = %d, want 5", got)
	}
	t.Setenv("DETUBE_MAX_VIDEOS", "abc")
	if got := config.Load().Archive.MaxVideos; got != 10 {
		t.Errorf("max videos = %d, want default 10", got)
	}
}

func TestNonNegativeIntKeys(t *testing.T) {
	clearEnv(t)
	t.Setenv("DETUBE_MIN_DURATION_SECONDS", "0")
	t.Setenv("DETUBE_MAX_KEEP_PER_CHANNEL", "25")
	t.Setenv("DETUBE_MAX_CHANNELS_PER_RUN", "3")
	t.Setenv("DETUBE_CHANNEL_DELAY_SECONDS", "0")
	cfg := config.Load()
	if cfg.Archive.MinDurationSeconds != 0 {
		t.Errorf("min duration = %d, want 0 (filter disabled)", cfg.Archive.MinDurationSeconds)
	}
	if cfg.Archive.MaxKeepPerChannel != 25 {
		t.Errorf("max keep = %d, want 25", cfg.Archive.MaxKeepPerChannel)
	}
	if cfg.Archive.MaxChannelsPerRun != 3 {
		t.Errorf("max channels = %d, want 3", cfg.Archive.MaxChannelsPerRun)
	}
	if cfg.Archive.ChannelDelaySeconds != 0 {
		t.Errorf("delay = %d, want 0 (no pause)", cfg.Archive.ChannelDelaySeconds)
	}
	t.Setenv("DETUBE_MAX_KEEP_PER_CHANNEL", "-5")
	t.Setenv("DETUBE_MAX_CHANNELS_PER_RUN", "abc")
	cfg = config.Load()
	if cfg.Archive.MaxKeepPerChannel != 0 {
		t.Errorf("max keep = %d, want default 0", cfg.Archive.MaxKeepPerChannel)
	}
	if cfg.Archive.MaxChannelsPerRun != 10 {
		t.Errorf("max channels = %d, want default 10", cfg.Archive.MaxChannelsPerRun)
	}
}

func TestMaxTotalSizeGB(t *testing.T) {
	clearEnv(t)
	t.Setenv("DETUBE_MAX_TOTAL_SIZE_GB", "2.5")
	if got := config.Load().Archive.MaxTotalSizeGB; got != 2.5 {
		t.Errorf("max total size = %f, want 2.5", got)
	}
	t.Setenv("DETUBE_MAX_TOTAL_SIZE_GB", "0")
	if got := config.Load().Archive.MaxTotalSizeGB; got != 0 {
		t.Errorf("max total size = %f, want 0 (check disabled)", got)
	}
	t.Setenv("DETUBE_MAX_TOTAL_SIZE_GB", "-1")
	if got := config.Load().Archive.MaxTotalSizeGB; got != 100 {
		t.Errorf("max total size = %f, want default 100", got)
	}
}

// TestNonFiniteFloatKeys verifies that NaN and infinities, which
// strconv.ParseFloat accepts, are rejected so they cannot silently disable
// the rate limit or size cap.
func TestNonFiniteFloatKeys(t *testing.T) {
	for _, value := range []string{"NaN", "+Inf", "-Inf"} {
		t.Run(value, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("RATE_LIMIT_RPS", value)
			t.Setenv("DETUBE_MAX_TOTAL_SIZE_GB", value)
			cfg := config.Load()
			if cfg.Web.RateLimitRPS != 10 {
				t.Errorf("rate limit rps = %f, want default 10 for %q", cfg.Web.RateLimitRPS, value)
			}
			if cfg.Archive.MaxTotalSizeGB != 100 {
				t.Errorf("max total size = %f, want default 100 for %q", cfg.Archive.MaxTotalSizeGB, value)
			}
			warnings := config.FallbackWarnings(config.CommandServe)
			if len(warnings) != 2 {
				t.Fatalf("warnings = %d, want 2 for %q: %v", len(warnings), value, warnings)
			}
			var joined strings.Builder
			for _, warning := range warnings {
				joined.WriteString(warning.Error() + "\n")
			}
			for _, key := range []string{"RATE_LIMIT_RPS", "DETUBE_MAX_TOTAL_SIZE_GB"} {
				if !strings.Contains(joined.String(), key) {
					t.Errorf("warnings should mention %s for %q:\n%s", key, value, joined.String())
				}
			}
		})
	}
}

func TestNotifyConfig(t *testing.T) {
	clearEnv(t)
	t.Setenv("TELEGRAM_TOKEN", "test-token")
	t.Setenv("TELEGRAM_CHAT_ID", "test-chat")
	t.Setenv("DETUBE_TELEGRAM_NEWEST", "5")
	cfg := config.Load()
	if !cfg.Notify.Configured() {
		t.Error("notify should be configured with token and chat id")
	}
	if cfg.Notify.NewestN != 5 {
		t.Errorf("newest n = %d, want 5", cfg.Notify.NewestN)
	}
	t.Setenv("TELEGRAM_CHAT_ID", "")
	if config.Load().Notify.Configured() {
		t.Error("notify should not be configured with only a token")
	}
}

func TestURLFileDerivation(t *testing.T) {
	clearEnv(t)
	t.Setenv("DETUBE_DATA_DIR", "/tmp/detube-test-data")
	if got := config.Load().Archive.URLFile; got != "/tmp/detube-test-data/urls.txt" {
		t.Errorf("url file = %q", got)
	}
	t.Setenv("DETUBE_URL_FILE", "/tmp/custom.txt")
	if got := config.Load().Archive.URLFile; got != "/tmp/custom.txt" {
		t.Errorf("url file override = %q", got)
	}
}

func TestValidateArchive(t *testing.T) {
	clearEnv(t)
	dir := t.TempDir()
	urlsFile := filepath.Join(dir, "urls.txt")
	if err := os.WriteFile(urlsFile, []byte("https://youtu.be/abc\n"), 0o644); err != nil {
		t.Fatalf("write urls file: %v", err)
	}
	cfg := config.Load()
	cfg.Archive.URLFile = urlsFile
	cfg.Archive.YtdlpBin = "sh"
	if err := cfg.Validate(config.CommandArchive); err != nil {
		t.Errorf("valid archive config rejected: %v", err)
	}

	cfg.Archive.URLFile = filepath.Join(dir, "missing.txt")
	if err := cfg.Validate(config.CommandArchive); err == nil {
		t.Error("missing url file accepted")
	}
	cfg.Archive.URLFile = urlsFile
	cfg.Archive.YtdlpBin = "detube-no-such-binary-xyz"
	if err := cfg.Validate(config.CommandRun); err == nil {
		t.Error("missing yt-dlp binary accepted")
	}
}

func TestValidateServe(t *testing.T) {
	clearEnv(t)
	cfg := config.Load()
	if err := cfg.Validate(config.CommandServe); err != nil {
		t.Errorf("default serve config rejected: %v", err)
	}
	cfg.Web.Port = "not-a-port"
	if err := cfg.Validate(config.CommandServe); err == nil {
		t.Error("bad port accepted")
	}
	cfg.Web.Port = "8080"
	cfg.Web.BaseURL = "ftp://example.com"
	if err := cfg.Validate(config.CommandServe); err == nil {
		t.Error("bad base url accepted")
	}
	if err := cfg.Validate(config.CommandSitegen); err == nil {
		t.Error("bad base url accepted for sitegen")
	}
}

func TestValidateNotify(t *testing.T) {
	clearEnv(t)
	cfg := config.Load()
	if err := cfg.Validate(config.CommandNotify); err == nil {
		t.Fatal("notify without telegram credentials accepted")
	} else {
		for _, want := range []string{"TELEGRAM_TOKEN", "TELEGRAM_CHAT_ID"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error should mention %s: %v", want, err)
			}
		}
	}
	cfg.Notify.Token = "test-token"
	cfg.Notify.ChatID = "test-chat"
	if err := cfg.Validate(config.CommandNotify); err != nil {
		t.Errorf("valid notify config rejected: %v", err)
	}
	cfg.Web.BaseURL = "not-a-url"
	if err := cfg.Validate(config.CommandNotify); err == nil {
		t.Error("bad base url accepted for notify")
	}
}

func TestMinifluxConfig(t *testing.T) {
	clearEnv(t)
	t.Setenv("MINIFLUX_URL", "https://miniflux.example.com")
	t.Setenv("MINIFLUX_API_KEY", "test-key")
	cfg := config.Load()
	if cfg.Miniflux.URL != "https://miniflux.example.com" || cfg.Miniflux.APIKey != "test-key" {
		t.Errorf("miniflux config = %+v", cfg.Miniflux)
	}
}

func TestValidateImport(t *testing.T) {
	clearEnv(t)
	dir := t.TempDir()
	cfg := config.Load()
	cfg.Archive.URLFile = filepath.Join(dir, "new-urls.txt")
	cfg.Miniflux.URL = "https://miniflux.example.com"
	cfg.Miniflux.APIKey = "test-key"
	if err := cfg.Validate(config.CommandImport); err != nil {
		t.Errorf("valid import config with missing URL file rejected: %v", err)
	}
	cfg.Miniflux.APIKey = ""
	if err := cfg.Validate(config.CommandImport); err == nil || !strings.Contains(err.Error(), "MINIFLUX_API_KEY") {
		t.Errorf("missing API key error = %v", err)
	}
	cfg.Miniflux.APIKey = "test-key"
	cfg.Miniflux.URL = "ftp://miniflux.example.com"
	if err := cfg.Validate(config.CommandImport); err == nil || !strings.Contains(err.Error(), "MINIFLUX_URL") {
		t.Errorf("invalid Miniflux URL error = %v", err)
	}
	cfg.Miniflux.URL = "https://miniflux.example.com"
	cfg.Archive.URLFile = dir
	if err := cfg.Validate(config.CommandImport); err == nil || !strings.Contains(err.Error(), "DETUBE_URL_FILE") {
		t.Errorf("directory URL file error = %v", err)
	}
}

func TestValidateUnknownCommand(t *testing.T) {
	clearEnv(t)
	cfg := config.Load()
	cfg.Web.Port = "not-a-port"
	if err := cfg.Validate("bogus"); err != nil {
		t.Errorf("unknown command should skip validation: %v", err)
	}
}

func TestFallbackWarnings(t *testing.T) {
	clearEnv(t)
	t.Setenv("DETUBE_MAX_VIDEOS", "abc")
	warnings := config.FallbackWarnings(config.CommandArchive)
	if len(warnings) != 1 {
		t.Fatalf("warnings = %d, want 1", len(warnings))
	}
	if !strings.Contains(warnings[0].Error(), "DETUBE_MAX_VIDEOS") {
		t.Errorf("warning = %q", warnings[0])
	}
	clearEnv(t)
	if again := config.FallbackWarnings(config.CommandArchive); len(again) != 0 {
		t.Errorf("warnings = %d, want 0", len(again))
	}
}

func TestFallbackWarningsNewKeys(t *testing.T) {
	clearEnv(t)
	t.Setenv("DETUBE_MAX_KEEP_PER_CHANNEL", "-1")
	t.Setenv("DETUBE_MAX_TOTAL_SIZE_GB", "abc")
	t.Setenv("DETUBE_TELEGRAM_NEWEST", "0")
	t.Setenv("DETUBE_CHANNEL_DELAY_SECONDS", "x")
	warnings := config.FallbackWarnings(config.CommandArchive)
	if len(warnings) != 4 {
		t.Fatalf("warnings = %d, want 4: %v", len(warnings), warnings)
	}
	var joined strings.Builder
	for _, warning := range warnings {
		joined.WriteString(warning.Error() + "\n")
	}
	for _, want := range []string{
		"DETUBE_MAX_KEEP_PER_CHANNEL", "DETUBE_MAX_TOTAL_SIZE_GB",
		"DETUBE_TELEGRAM_NEWEST", "DETUBE_CHANNEL_DELAY_SECONDS",
	} {
		if !strings.Contains(joined.String(), want) {
			t.Errorf("warnings should mention %s:\n%s", want, joined.String())
		}
	}
	clearEnv(t)
	t.Setenv("DETUBE_MAX_KEEP_PER_CHANNEL", "0")
	t.Setenv("DETUBE_CHANNEL_DELAY_SECONDS", "0")
	t.Setenv("DETUBE_MIN_DURATION_SECONDS", "0")
	if again := config.FallbackWarnings(config.CommandArchive); len(again) != 0 {
		t.Errorf("warnings = %d, want 0 for zero values: %v", len(again), again)
	}
}
