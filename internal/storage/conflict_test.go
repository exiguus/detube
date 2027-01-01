package storage_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

func TestCanonicalVideoIDMismatchQuarantinesAndAllowsRebuild(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	store := storage.New(root)
	legacy := testVideoDocument("a/b", "legacy")
	collisionPath := filepath.Join(store.VideosDir(), "a_b.md")
	if writeErr := store.WriteMarkdown(collisionPath, legacy, "legacy body"); writeErr != nil {
		t.Fatalf("write legacy collision: %v", writeErr)
	}
	loaded, _, loadErr := store.LoadVideo("a_b")
	if loadErr != nil || loaded != nil {
		t.Fatalf("conflicting canonical load = %+v, %v; want missing without error", loaded, loadErr)
	}
	if len(store.CorruptFiles()) != 1 {
		t.Fatalf("quarantine records = %d, want 1", len(store.CorruptFiles()))
	}
	quarantined := filepath.Join(root, "corrupt", "videos", "a_b.md")
	content, readErr := os.ReadFile(quarantined)
	if readErr != nil {
		t.Fatalf("read quarantined document: %v", readErr)
	}
	if !strings.Contains(string(content), "id: a/b") {
		t.Fatalf("quarantined document lost its original ID: %s", content)
	}
	replacement := testVideoDocument("a_b", "replacement")
	if saveErr := store.SaveVideo(replacement, "replacement body"); saveErr != nil {
		t.Fatalf("save replacement: %v", saveErr)
	}
	loaded, _, loadErr = store.LoadVideo("a_b")
	if loadErr != nil || loaded == nil || loaded.ID != "a_b" || loaded.Title != "replacement" {
		t.Fatalf("rebuilt video = %+v, %v", loaded, loadErr)
	}
}

func TestCanonicalChannelIDMismatchQuarantinesAndAllowsRebuild(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	store := storage.New(root)
	legacy := new(model.Channel)
	legacy.Type = model.TypeChannel
	legacy.ID = "UC/bad"
	legacy.Name = "legacy"
	collisionPath := filepath.Join(store.ChannelsDir(), "UC_bad.md")
	if writeErr := store.WriteMarkdown(collisionPath, legacy, ""); writeErr != nil {
		t.Fatalf("write legacy channel collision: %v", writeErr)
	}
	loaded, _, loadErr := store.LoadChannel("UC_bad")
	if loadErr != nil || loaded != nil {
		t.Fatalf("conflicting canonical channel load = %+v, %v", loaded, loadErr)
	}
	replacement := new(model.Channel)
	replacement.Type = model.TypeChannel
	replacement.ID = "UC_bad"
	replacement.Name = "replacement"
	if saveErr := store.SaveChannel(replacement, ""); saveErr != nil {
		t.Fatalf("save replacement channel: %v", saveErr)
	}
	loaded, _, loadErr = store.LoadChannel("UC_bad")
	if loadErr != nil || loaded == nil || loaded.ID != "UC_bad" || loaded.Name != "replacement" {
		t.Fatalf("rebuilt channel = %+v, %v", loaded, loadErr)
	}
	quarantined := filepath.Join(root, "corrupt", "channels", "UC_bad.md")
	if _, statErr := os.Stat(quarantined); statErr != nil {
		t.Fatalf("original channel was not preserved in quarantine: %v", statErr)
	}
}
