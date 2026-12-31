package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/exiguus/detube/internal/config"
)

// writeEnvFile creates a dotenv file with the given content in a temp dir.
func writeEnvFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}
	return path
}

func TestLoadDotEnvValues(t *testing.T) {
	path := writeEnvFile(t, "DETUBE_TEST_A=hello\n"+
		"DETUBE_TEST_B=\"quoted value\"\n"+
		"DETUBE_TEST_C='single'\n"+
		"export DETUBE_TEST_D=exported\n"+
		"# comment\n\n"+
		"DETUBE_TEST_E = spaced \n")

	keys := []string{"DETUBE_TEST_A", "DETUBE_TEST_B", "DETUBE_TEST_C", "DETUBE_TEST_D", "DETUBE_TEST_E"}
	for _, key := range keys {
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unsetenv: %v", err)
		}
	}

	if err := config.LoadDotEnv(path); err != nil {
		t.Fatalf("LoadDotEnv failed: %v", err)
	}

	cases := map[string]string{
		"DETUBE_TEST_A": "hello",
		"DETUBE_TEST_B": "quoted value",
		"DETUBE_TEST_C": "single",
		"DETUBE_TEST_D": "exported",
		"DETUBE_TEST_E": "spaced",
	}
	for key, want := range cases {
		if got := os.Getenv(key); got != want {
			t.Errorf("key %s: expected %q, got %q", key, want, got)
		}
	}
}

func TestLoadDotEnvDoesNotOverride(t *testing.T) {
	path := writeEnvFile(t, "DETUBE_TEST_KEEP=file-value\n")
	t.Setenv("DETUBE_TEST_KEEP", "real-env")

	if err := config.LoadDotEnv(path); err != nil {
		t.Fatalf("LoadDotEnv failed: %v", err)
	}
	if got := os.Getenv("DETUBE_TEST_KEEP"); got != "real-env" {
		t.Fatalf("expected real env to win, got %q", got)
	}
}

func TestLoadDotEnvMissingFile(t *testing.T) {
	t.Parallel()
	if err := config.LoadDotEnv(filepath.Join(t.TempDir(), "does-not-exist.env")); err != nil {
		t.Fatalf("missing file must not be an error, got: %v", err)
	}
}
