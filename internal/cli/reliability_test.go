package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/cli"
)

func TestRunValidationFailureRecordsRunCommand(t *testing.T) {
	dataDir := setupEnv(t, "")
	if code := cli.Main([]string{"run"}); code != 1 {
		t.Fatalf("run exit code = %d, want 1", code)
	}
	content, err := os.ReadFile(filepath.Join(dataDir, "archive-status.md"))
	if err != nil {
		t.Fatalf("read archive status: %v", err)
	}
	if !strings.Contains(string(content), "command: run") ||
		!strings.Contains(string(content), "- Command: `run`") {
		t.Fatalf("validation failure recorded under wrong command: %s", content)
	}
}
