package sitegen_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/sitegen"
	"github.com/exiguus/detube/internal/storage"
)

func testGenerator(store *storage.Store) *sitegen.Generator {
	return sitegen.NewGeneratorWithClock(store, nil, goldenClock, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    100,
		MaxKeepPerChannel: 0,
	})
}

func writePreviousSite(t *testing.T, root, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "site"), 0o755); err != nil {
		t.Fatalf("create previous site: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "site", "index.html"), []byte(content), 0o644); err != nil {
		t.Fatalf("write previous index: %v", err)
	}
}

func requireFileContent(t *testing.T, path, want string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(content) != want {
		t.Fatalf("content of %s = %q, want %q", path, content, want)
	}
}

func requireNoSwapDirs(t *testing.T, root string) {
	t.Helper()
	for _, pattern := range []string{".site-new-*", ".site-old-*"} {
		matches, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatalf("glob %s: %v", pattern, err)
		}
		if len(matches) != 0 {
			t.Fatalf("temporary swap directories remain: %v", matches)
		}
	}
}

func TestGenerateSwapsCompleteSiteAndRemovesStaleFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writePreviousSite(t, root, "previous")
	stale := filepath.Join(root, "site", "stale.html")
	if err := os.WriteFile(stale, []byte("stale"), 0o644); err != nil {
		t.Fatalf("write stale page: %v", err)
	}
	if err := testGenerator(storage.New(root)).Generate(); err != nil {
		t.Fatalf("generate site: %v", err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale page remains: %v", err)
	}
	content, err := os.ReadFile(filepath.Join(root, "site", "index.html"))
	if err != nil {
		t.Fatalf("read new index: %v", err)
	}
	if string(content) == "previous" || !strings.Contains(string(content), "Archive") {
		t.Fatal("complete new site was not activated")
	}
	requireNoSwapDirs(t, root)
}

func TestGenerateActivatesSiteWithReadableDirectoryPermissions(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := testGenerator(storage.New(root)).Generate(); err != nil {
		t.Fatalf("generate site: %v", err)
	}
	info, err := os.Stat(filepath.Join(root, "site"))
	if err != nil {
		t.Fatalf("stat activated site: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o755 {
		t.Fatalf("activated site permissions = %04o, want 0755", got)
	}
}

func TestGenerateBuildFailurePreservesPreviousSite(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writePreviousSite(t, root, "previous-site")
	store := storage.New(root)
	channel := new(model.Channel)
	channel.Type = model.TypeChannel
	channel.ID = "UCbad"
	channel.Name = "Bad avatar"
	channel.AvatarFile = "media/channels/UCbad"
	if err := store.SaveChannel(channel, ""); err != nil {
		t.Fatalf("save channel: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "media", "channels", "UCbad"), 0o755); err != nil {
		t.Fatalf("create avatar directory: %v", err)
	}
	if err := testGenerator(store).Generate(); err == nil {
		t.Fatal("expected avatar read failure")
	}
	requireFileContent(t, filepath.Join(root, "site", "index.html"), "previous-site")
	requireNoSwapDirs(t, root)
}

func TestGenerateActivationFailureRollsBack(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writePreviousSite(t, root, "previous-site")
	generator := testGenerator(storage.New(root))
	siteDir := filepath.Join(root, "site")
	injected := errors.New("injected activation failure")
	generator.SetRename(func(oldPath, newPath string) error {
		if newPath == siteDir && strings.HasPrefix(filepath.Base(oldPath), ".site-new-") {
			return injected
		}
		return os.Rename(oldPath, newPath)
	})
	if err := generator.Generate(); err == nil || !strings.Contains(err.Error(), "activate new site") {
		t.Fatalf("expected activation error, got %v", err)
	}
	requireFileContent(t, filepath.Join(siteDir, "index.html"), "previous-site")
	requireNoSwapDirs(t, root)
}

func TestGenerateRollbackFailureReportsRetainedSite(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writePreviousSite(t, root, "previous-site")
	generator := testGenerator(storage.New(root))
	siteDir := filepath.Join(root, "site")
	injected := errors.New("injected rename failure")
	generator.SetRename(func(oldPath, newPath string) error {
		if newPath == siteDir {
			return injected
		}
		return os.Rename(oldPath, newPath)
	})
	if err := generator.Generate(); err == nil || !strings.Contains(err.Error(), "restore previous site") {
		t.Fatalf("expected rollback error, got %v", err)
	}
	matches, err := filepath.Glob(filepath.Join(root, ".site-old-*"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("retained previous site directories = %v, %v", matches, err)
	}
	requireFileContent(t, filepath.Join(matches[0], "index.html"), "previous-site")
}
