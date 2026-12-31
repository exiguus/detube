// Package config loads the detube configuration from the environment
// (and the gitignored .env file, see dotenv.go). Empty, invalid or negative
// values fall back to the defaults documented in .env.example; problems that
// must not stay silent are reported via Validate (hard errors) and
// FallbackWarnings (warnings).
package config

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
)

// HardCapMaxVideos is the hard upper bound for the per-channel videos
// window (DETUBE_MAX_VIDEOS). Configuration may lower it, never raise it.
const HardCapMaxVideos = 100

// BytesPerGiB is the number of bytes in one gibibyte. Size caps configured
// in "GB" (DETUBE_MAX_TOTAL_SIZE_GB) are interpreted as GiB, matching what
// disk tools report.
const BytesPerGiB = 1024 * 1024 * 1024

// Default values for all configuration keys. Empty, invalid or negative
// environment values fall back to these defaults.
const (
	defaultPort                = "8080"
	defaultRateLimitRPS        = 10.0
	defaultRateLimitBurst      = 20
	defaultDataDir             = "./data"
	defaultWebBaseURL          = "http://localhost:8080"
	defaultMaxVideos           = 10
	defaultMinDurationSeconds  = 600
	defaultMaxKeepPerChannel   = 0
	defaultMaxChannelsPerRun   = 10
	defaultChannelDelaySeconds = 10
	defaultMaxTotalSizeGB      = 100.0
	defaultYtdlpBin            = "yt-dlp"
	defaultTelegramNewest      = 3

	// urlsFileName is the default name of the URL list file inside the data
	// directory.
	urlsFileName = "urls.txt"
)

// Config holds the whole application configuration, loaded from the
// environment (see .env.example for the full reference).
type Config struct {
	DataDir  string
	Web      WebConfig
	Archive  ArchiveConfig
	Notify   NotifyConfig
	Miniflux MinifluxConfig
}

// WebConfig configures the HTTP server.
type WebConfig struct {
	Port           string
	RateLimitRPS   float64
	RateLimitBurst int
	BaseURL        string
	TrustedProxies []*net.IPNet
}

// ArchiveConfig configures the archive runs (yt-dlp invocation and the URL
// list file).
type ArchiveConfig struct {
	// URLFile is the path of the URL list file (DETUBE_URL_FILE, default
	// <data>/urls.txt).
	URLFile string
	// MaxVideos is the number of newest channel videos considered per
	// archive run (DETUBE_MAX_VIDEOS, default 10, capped at
	// HardCapMaxVideos).
	MaxVideos int
	// YtdlpBin is the yt-dlp binary name or path (DETUBE_YTDLP).
	YtdlpBin string
	// MinDurationSeconds is the minimum video duration in seconds; shorter
	// videos are skipped by a yt-dlp match filter
	// (DETUBE_MIN_DURATION_SECONDS, default 600 = 10 minutes). Values <= 0
	// disable the duration filter.
	MinDurationSeconds int
	// MaxKeepPerChannel is the maximum number of videos kept per channel
	// (DETUBE_MAX_KEEP_PER_CHANNEL, default 0 = disabled). When a channel
	// holds more archived videos, the oldest ones are deleted (media files
	// and metadata); their IDs stay in the download archive so they are
	// never downloaded again.
	MaxKeepPerChannel int
	// MaxChannelsPerRun caps how many channel URLs one archive run
	// processes (DETUBE_MAX_CHANNELS_PER_RUN, default 10). Values <= 0
	// mean unlimited.
	MaxChannelsPerRun int
	// ChannelDelaySeconds is the pause between processing two URL list
	// entries (DETUBE_CHANNEL_DELAY_SECONDS, default 10). Values <= 0
	// disable the pause.
	ChannelDelaySeconds int
	// MaxTotalSizeGB is the total media size cap in GiB
	// (DETUBE_MAX_TOTAL_SIZE_GB, default 100). Above the cap a warning is
	// logged and, when Telegram is configured, sent as a message (at most
	// once per 24 hours). Values <= 0 disable the check.
	MaxTotalSizeGB float64
}

// NotifyConfig configures the Telegram notifications (daily digest of the
// newest videos and the archive size warning).
type NotifyConfig struct {
	// Token is the Telegram bot token (TELEGRAM_TOKEN).
	Token string
	// ChatID is the Telegram chat ID (TELEGRAM_CHAT_ID).
	ChatID string
	// NewestN is how many newest not-yet-notified videos the daily digest
	// lists (DETUBE_TELEGRAM_NEWEST, default 3).
	NewestN int
}

// MinifluxConfig configures the optional Miniflux feed import.
type MinifluxConfig struct {
	// URL is the Miniflux base URL (MINIFLUX_URL).
	URL string
	// APIKey is the Miniflux API token (MINIFLUX_API_KEY).
	APIKey string
}

// Configured reports whether Telegram notifications can be sent (both token
// and chat ID are set).
func (n NotifyConfig) Configured() bool {
	return n.Token != "" && n.ChatID != ""
}

// Load reads the configuration from the environment. Empty, invalid or
// negative values fall back to the defaults (see the getters below).
func Load() Config {
	dataDir := getEnv("DETUBE_DATA_DIR", defaultDataDir)
	cfg := Config{
		DataDir: dataDir,
		Web:     loadWeb(),
		Archive: ArchiveConfig{
			URLFile:            getEnv("DETUBE_URL_FILE", filepath.Join(dataDir, urlsFileName)),
			MaxVideos:          min(getInt("DETUBE_MAX_VIDEOS", defaultMaxVideos), HardCapMaxVideos),
			YtdlpBin:           getEnv("DETUBE_YTDLP", defaultYtdlpBin),
			MinDurationSeconds: getNonNegativeInt("DETUBE_MIN_DURATION_SECONDS", defaultMinDurationSeconds),
			MaxKeepPerChannel:  getNonNegativeInt("DETUBE_MAX_KEEP_PER_CHANNEL", defaultMaxKeepPerChannel),
			MaxChannelsPerRun:  getNonNegativeInt("DETUBE_MAX_CHANNELS_PER_RUN", defaultMaxChannelsPerRun),
			ChannelDelaySeconds: getNonNegativeInt(
				"DETUBE_CHANNEL_DELAY_SECONDS", defaultChannelDelaySeconds),
			MaxTotalSizeGB: getFloat("DETUBE_MAX_TOTAL_SIZE_GB", defaultMaxTotalSizeGB),
		},
		Notify: NotifyConfig{
			Token:   os.Getenv("TELEGRAM_TOKEN"),
			ChatID:  os.Getenv("TELEGRAM_CHAT_ID"),
			NewestN: getInt("DETUBE_TELEGRAM_NEWEST", defaultTelegramNewest),
		},
		Miniflux: MinifluxConfig{
			URL:    os.Getenv("MINIFLUX_URL"),
			APIKey: os.Getenv("MINIFLUX_API_KEY"),
		},
	}
	// Proxy parse problems are reported by Validate (serve) and
	// FallbackWarnings (all other commands), not here.
	proxies, _ := LoadTrustedProxies()
	cfg.Web.TrustedProxies = proxies
	return cfg
}

// loadWeb reads the HTTP server configuration.
func loadWeb() WebConfig {
	return WebConfig{
		Port:           getEnv("PORT", defaultPort),
		RateLimitRPS:   getFloat("RATE_LIMIT_RPS", defaultRateLimitRPS),
		RateLimitBurst: getInt("RATE_LIMIT_BURST", defaultRateLimitBurst),
		BaseURL:        getEnv("WEB_BASE_URL", defaultWebBaseURL),
		TrustedProxies: nil,
	}
}

// parsePositiveInt parses a positive integer; ok is false when the value is
// unparseable or not positive (the getters fall back to the default then).
func parsePositiveInt(raw string) (int, bool) {
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return 0, false
	}
	return parsed, true
}

// parseNonNegativeInt parses a non-negative integer; ok is false when the
// value is unparseable or negative. Zero is accepted: for several keys it
// means "disabled".
func parseNonNegativeInt(raw string) (int, bool) {
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 {
		return 0, false
	}
	return parsed, true
}

// parseNonNegativeFloat parses a non-negative float; ok is false when the
// value is unparseable or negative. NaN and infinities parse successfully and
// are accepted here — Validate rejects them where they matter.
func parseNonNegativeFloat(raw string) (float64, bool) {
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil || parsed < 0 {
		return 0, false
	}
	return parsed, true
}

// getEnv returns the environment value or the fallback when unset or empty.
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// getInt returns a positive integer environment value or the fallback.
func getInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	if parsed, ok := parsePositiveInt(value); ok {
		return parsed
	}
	return fallback
}

// getNonNegativeInt returns a non-negative integer environment value or the
// fallback (zero is a valid value and means "disabled" for several keys).
func getNonNegativeInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	if parsed, ok := parseNonNegativeInt(value); ok {
		return parsed
	}
	return fallback
}

// getFloat returns a non-negative float environment value or the fallback.
func getFloat(key string, fallback float64) float64 {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	if parsed, ok := parseNonNegativeFloat(value); ok {
		return parsed
	}
	return fallback
}
