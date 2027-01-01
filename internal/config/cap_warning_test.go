package config_test

import (
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/config"
)

func TestMaxVideosCapWarning(t *testing.T) {
	clearEnv(t)
	t.Setenv("DETUBE_MAX_VIDEOS", "5000")
	warnings := config.FallbackWarnings(config.CommandArchive)
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want one cap warning", warnings)
	}
	message := warnings[0].Error()
	if !strings.Contains(message, "exceeds hard cap 100") || !strings.Contains(message, "using 100") {
		t.Fatalf("cap warning does not describe the actual fallback: %q", message)
	}
}
