package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/cli"
)

// captureOutput runs run with stdout and stderr redirected to temporary
// files; CLI tests do not run in parallel, so replacing them is isolated.
func captureOutput(t *testing.T, run func() int) (int, string, string) {
	t.Helper()
	dir := t.TempDir()
	stdoutPath := filepath.Join(dir, "stdout.log")
	stderrPath := filepath.Join(dir, "stderr.log")
	stdoutFile, err := os.Create(stdoutPath)
	if err != nil {
		t.Fatalf("create stdout capture: %v", err)
	}
	stderrFile, err := os.Create(stderrPath)
	if err != nil {
		_ = stdoutFile.Close()
		t.Fatalf("create stderr capture: %v", err)
	}
	originalStdout := os.Stdout
	originalStderr := os.Stderr
	restore := func() {
		os.Stdout = originalStdout //nolint:reassign // Restore process stdout.
		os.Stderr = originalStderr //nolint:reassign // Restore process stderr.
	}
	os.Stdout = stdoutFile //nolint:reassign // Capture the public CLI's stdout.
	os.Stderr = stderrFile //nolint:reassign // Capture the public CLI's stderr.
	defer func() {
		restore()
		_ = stdoutFile.Close()
		_ = stderrFile.Close()
	}()
	code := run()
	restore()
	stdoutCloseErr := stdoutFile.Close()
	stderrCloseErr := stderrFile.Close()
	if stdoutCloseErr != nil {
		t.Fatalf("close stdout capture: %v", stdoutCloseErr)
	}
	if stderrCloseErr != nil {
		t.Fatalf("close stderr capture: %v", stderrCloseErr)
	}
	stdoutData, readErr := os.ReadFile(stdoutPath)
	if readErr != nil {
		t.Fatalf("read stdout capture: %v", readErr)
	}
	stderrData, readErr := os.ReadFile(stderrPath)
	if readErr != nil {
		t.Fatalf("read stderr capture: %v", readErr)
	}
	return code, string(stdoutData), string(stderrData)
}

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	value, present := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatalf("unset %s: %v", key, err)
	}
	t.Cleanup(func() {
		if present {
			//nolint:usetesting // Cleanup must restore the original process environment.
			_ = os.Setenv(key, value)
		} else {
			_ = os.Unsetenv(key)
		}
	})
}

func TestMainWritesLogsToStdoutWithDotEnvLevel(t *testing.T) {
	dataDir := setupEnv(t, "https://www.youtube.com/@fake\n")
	envPath := filepath.Join(dataDir, "logging.env")
	if err := os.WriteFile(envPath, []byte("LOG_LEVEL=debug\n"), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}
	t.Setenv("ENV_FILE", envPath)
	unsetEnv(t, "LOG_LEVEL")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"archive"}) })
	if code != 0 {
		t.Fatalf("archive exit code = %d, output:\n%s", code, output)
	}
	for _, want := range []string{
		"level=DEBUG",
		`msg="running yt-dlp"`,
		`msg="command started"`,
		`msg="archive entry started"`,
		`msg="archive finished"`,
		`msg="command finished"`,
		"command=archive",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("stdout missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "https://www.youtube.com/@fake") {
		t.Errorf("successful progress logs expose the URL list entry:\n%s", output)
	}
}

func TestMainLogsCommandFailure(t *testing.T) {
	setupEnv(t, "")
	t.Setenv("LOG_LEVEL", "info")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"archive"}) })
	if code != 1 {
		t.Fatalf("archive exit code = %d, want 1; output:\n%s", code, output)
	}
	for _, want := range []string{
		"level=ERROR",
		`msg="command started"`,
		`msg="command failed"`,
		"command=archive",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("stdout missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, `msg="command finished"`) {
		t.Errorf("failed command also logged a successful finish:\n%s", output)
	}
}

func TestMainPipelineLogsSteps(t *testing.T) {
	setupEnv(t, "https://www.youtube.com/@fake\n")
	t.Setenv("LOG_LEVEL", "info")

	code, output, _ := captureOutput(t, func() int { return cli.Main([]string{"run"}) })
	if code != 0 {
		t.Fatalf("pipeline exit code = %d, output:\n%s", code, output)
	}
	for _, want := range []string{
		`msg="pipeline step started"`,
		`msg="pipeline step finished"`,
		"step=archive",
		"step=sitegen",
		`msg="site generation started"`,
		`msg="generated static site"`,
		`msg="pipeline finished"`,
		`msg="command finished"`,
	} {
		if !strings.Contains(output, want) {
			t.Errorf("stdout missing %q:\n%s", want, output)
		}
	}
	if count := strings.Count(output, `msg="generated static site"`); count != 1 {
		t.Errorf("sitegen completion logged %d times, want once:\n%s", count, output)
	}
	if strings.Contains(output, `msg="site generated"`) {
		t.Errorf("duplicate legacy sitegen completion remains:\n%s", output)
	}
}

func TestMainLogsUnknownCommandFailure(t *testing.T) {
	setupEnv(t, "")

	code, output, errorOutput := captureOutput(t, func() int {
		return cli.Main([]string{"bogus"})
	})
	if code != 2 {
		t.Fatalf("unknown command exit code = %d, want 2", code)
	}
	for _, want := range []string{
		`msg="command started"`,
		`msg="command failed"`,
		"command=bogus",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("stdout missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, `msg="command finished"`) {
		t.Errorf("unknown command also logged a successful finish:\n%s", output)
	}
	for _, want := range []string{`unknown command "bogus"`, "Usage: detube"} {
		if !strings.Contains(errorOutput, want) {
			t.Errorf("stderr missing %q:\n%s", want, errorOutput)
		}
	}
}
