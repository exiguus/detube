package config

import (
	"fmt"
	"os"
)

// nonNegativeIntKeys returns the configuration keys whose getters accept
// zero (zero means "disabled" for them) and reject negative or unparseable
// values with a silent fallback to the default.
func nonNegativeIntKeys() []string {
	return []string{
		"DETUBE_MIN_DURATION_SECONDS",
		"DETUBE_MAX_KEEP_PER_CHANNEL",
		"DETUBE_MAX_CHANNELS_PER_RUN",
		"DETUBE_CHANNEL_DELAY_SECONDS",
	}
}

// positiveIntValid reports whether raw parses as a positive integer.
func positiveIntValid(raw string) bool {
	_, ok := parsePositiveInt(raw)
	return ok
}

// nonNegativeIntValid reports whether raw parses as a non-negative integer.
func nonNegativeIntValid(raw string) bool {
	_, ok := parseNonNegativeInt(raw)
	return ok
}

// nonNegativeFloatValid reports whether raw parses as a non-negative float.
func nonNegativeFloatValid(raw string) bool {
	_, ok := parseNonNegativeFloat(raw)
	return ok
}

// warnAll appends one fallback warning per key whose environment value is
// non-empty but invalid according to valid.
func warnAll(warnings []error, keys []string, valid func(string) bool) []error {
	for _, key := range keys {
		if raw := os.Getenv(key); raw != "" && !valid(raw) {
			warnings = append(warnings, warnValue(key, raw))
		}
	}
	return warnings
}

// FallbackWarnings returns warnings for configuration problems that do not
// stop the command: invalid values that silently fell back to their default,
// and invalid settings the given command does not use. Empty values never
// warn — they mean "use the default" by design. The warnings mirror the
// getters in config.go exactly via the shared parse helpers.
func FallbackWarnings(command string) []error {
	warnings := warnAll(nil,
		[]string{"DETUBE_MAX_VIDEOS", "RATE_LIMIT_BURST", "DETUBE_TELEGRAM_NEWEST"}, positiveIntValid)
	warnings = warnAll(warnings, nonNegativeIntKeys(), nonNegativeIntValid)
	warnings = warnAll(warnings,
		[]string{"DETUBE_MAX_TOTAL_SIZE_GB", "RATE_LIMIT_RPS"}, nonNegativeFloatValid)
	if !commandUsesWeb(command) {
		// The command does not serve web content: report proxy
		// misconfiguration once so it stays visible without breaking
		// the run.
		if _, err := LoadTrustedProxies(); err != nil {
			warnings = append(warnings, fmt.Errorf("TRUSTED_PROXIES: %w", err))
		}
	}
	return warnings
}
