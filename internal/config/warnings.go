package config

import (
	"fmt"
	"os"
)

// nonNegativeIntKeys lists the keys whose getters accept zero ("disabled")
// and reject negative or unparseable values.
func nonNegativeIntKeys() []string {
	return []string{
		"DETUBE_MIN_DURATION_SECONDS",
		"DETUBE_MAX_KEEP_PER_CHANNEL",
		"DETUBE_MAX_CHANNELS_PER_RUN",
		"DETUBE_CHANNEL_DELAY_SECONDS",
	}
}

func positiveIntValid(raw string) bool {
	_, ok := parsePositiveInt(raw)
	return ok
}

func nonNegativeIntValid(raw string) bool {
	_, ok := parseNonNegativeInt(raw)
	return ok
}

func nonNegativeFloatValid(raw string) bool {
	_, ok := parseNonNegativeFloat(raw)
	return ok
}

func warnAll(warnings []error, keys []string, valid func(string) bool) []error {
	for _, key := range keys {
		if raw := os.Getenv(key); raw != "" && !valid(raw) {
			warnings = append(warnings, warnValue(key, raw))
		}
	}
	return warnings
}

// FallbackWarnings reports configuration problems that do not stop the
// command: invalid values that silently fell back to their default. Empty
// values never warn; the warnings mirror the getters via the shared parse
// helpers.
func FallbackWarnings(command string) []error {
	warnings := warnAll(nil,
		[]string{"DETUBE_MAX_VIDEOS", "RATE_LIMIT_BURST", "DETUBE_TELEGRAM_NEWEST"}, positiveIntValid)
	if raw := os.Getenv("DETUBE_MAX_VIDEOS"); raw != "" {
		if value, ok := parsePositiveInt(raw); ok && value > HardCapMaxVideos {
			warnings = append(warnings, fmt.Errorf(
				"DETUBE_MAX_VIDEOS=%q exceeds hard cap %d; using %d",
				raw, HardCapMaxVideos, HardCapMaxVideos,
			))
		}
	}
	warnings = warnAll(warnings, nonNegativeIntKeys(), nonNegativeIntValid)
	warnings = warnAll(warnings,
		[]string{"DETUBE_MAX_TOTAL_SIZE_GB", "RATE_LIMIT_RPS"}, nonNegativeFloatValid)
	if !commandUsesWeb(command) {
		// Report proxy misconfiguration once so it stays visible without
		// breaking the run.
		if _, err := LoadTrustedProxies(); err != nil {
			warnings = append(warnings, fmt.Errorf("TRUSTED_PROXIES: %w", err))
		}
	}
	return warnings
}
