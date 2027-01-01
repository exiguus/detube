package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

func testVideoDocument(id, title string) *model.Video {
	video := new(model.Video)
	video.Type = model.TypeVideo
	video.ID = id
	video.Title = title
	video.Section = model.SectionOther
	return video
}

func writeLegacyVideo(t *testing.T, store *storage.Store) (*model.Video, string) {
	t.Helper()
	first := testVideoDocument("a/b", "legacy first")
	legacyPath := filepath.Join(store.VideosDir(), "a_b.md")
	if err := store.WriteMarkdown(legacyPath, first, "legacy body"); err != nil {
		t.Fatalf("write legacy video: %v", err)
	}
	return first, legacyPath
}

func TestSanitizeNameHashesOverlongNames(t *testing.T) {
	t.Parallel()
	inputs := []string{
		strings.Repeat("a/", 100),
		strings.Repeat("a?", 100),
		strings.Repeat("a", 250),
	}
	seen := make(map[string]string, len(inputs))
	for _, input := range inputs {
		got := storage.SanitizeName(input)
		if !strings.HasPrefix(got, "~~") || len(got) != 66 {
			t.Errorf("hashed name = %q, want ~~ plus 64 hex characters", got)
		}
		if previous, exists := seen[got]; exists {
			t.Errorf("distinct overlong names %q and %q produced the same hash", previous, input)
		}
		seen[got] = input
	}
}

func TestLongSafeNameLegacyFallback(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	videoID := strings.Repeat("a", 220)
	video := testVideoDocument(videoID, "long legacy")
	legacyPath := filepath.Join(store.VideosDir(), videoID+".md")
	if err := store.WriteMarkdown(legacyPath, video, ""); err != nil {
		t.Fatalf("write long legacy video: %v", err)
	}
	if store.VideoPath(videoID) == legacyPath {
		t.Fatal("overlong safe ID did not receive a hashed canonical path")
	}
	loaded, _, err := store.LoadVideo(videoID)
	if err != nil || loaded == nil || loaded.Title != "long legacy" {
		t.Fatalf("long legacy load = %+v, %v", loaded, err)
	}
}

func TestVideoLegacyFallbackRejectsCollidingID(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	first, _ := writeLegacyVideo(t, store)
	loaded, body, err := store.LoadVideo(first.ID)
	if err != nil {
		t.Fatalf("load legacy video: %v", err)
	}
	if loaded == nil || loaded.Title != "legacy first" || body != "legacy body\n" {
		t.Fatalf("legacy load = %+v, body %q", loaded, body)
	}
	colliding, _, err := store.LoadVideo("a?b")
	if err != nil {
		t.Fatalf("load colliding ID: %v", err)
	}
	if colliding != nil {
		t.Fatalf("legacy file returned for the wrong ID: %+v", colliding)
	}
}

func TestVideoCanonicalPreferenceAndRemoval(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	first, legacyPath := writeLegacyVideo(t, store)
	second := testVideoDocument("a?b", "second")
	if err := store.SaveVideo(second, "second body"); err != nil {
		t.Fatalf("save second video: %v", err)
	}
	firstCanonical := testVideoDocument(first.ID, "canonical first")
	if err := store.SaveVideo(firstCanonical, "canonical body"); err != nil {
		t.Fatalf("save canonical first video: %v", err)
	}
	docs, listErr := store.ListVideoDocs()
	if listErr != nil {
		t.Fatalf("list videos: %v", listErr)
	}
	if len(docs) != 2 {
		t.Fatalf("video documents = %d, want 2: %+v", len(docs), docs)
	}
	byID := make(map[string]storage.VideoDoc, len(docs))
	for _, doc := range docs {
		byID[doc.Video.ID] = doc
	}
	if byID[first.ID].Video.Title != "canonical first" || byID[first.ID].Body != "canonical body\n" {
		t.Fatalf("canonical document did not replace legacy duplicate: %+v", byID[first.ID])
	}
	if byID[second.ID].Video.Title != "second" {
		t.Fatalf("second colliding ID was lost: %+v", byID[second.ID])
	}
	if err := store.RemoveVideo(first.ID); err != nil {
		t.Fatalf("remove video: %v", err)
	}
	for _, path := range []string{legacyPath, store.VideoPath(first.ID)} {
		if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("metadata path %s remains: %v", path, statErr)
		}
	}
	docs, listErr = store.ListVideoDocs()
	if listErr != nil {
		t.Fatalf("list after removal: %v", listErr)
	}
	if len(docs) != 1 || docs[0].Video.ID != second.ID {
		t.Fatalf("documents after removal = %+v", docs)
	}
}

func TestChannelLegacyFallbackAndCanonicalPreference(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	legacy := new(model.Channel)
	legacy.Type = model.TypeChannel
	legacy.ID = "UC/bad"
	legacy.Name = "legacy"
	legacyPath := filepath.Join(store.ChannelsDir(), "UC_bad.md")
	if err := store.WriteMarkdown(legacyPath, legacy, ""); err != nil {
		t.Fatalf("write legacy channel: %v", err)
	}
	loaded, _, loadErr := store.LoadChannel(legacy.ID)
	if loadErr != nil || loaded == nil || loaded.Name != "legacy" {
		t.Fatalf("legacy channel load = %+v, %v", loaded, loadErr)
	}
	canonical := new(model.Channel)
	canonical.Type = model.TypeChannel
	canonical.ID = legacy.ID
	canonical.Name = "canonical"
	if err := store.SaveChannel(canonical, ""); err != nil {
		t.Fatalf("save canonical channel: %v", err)
	}
	channels, listErr := store.ListChannels()
	if listErr != nil {
		t.Fatalf("list channels: %v", listErr)
	}
	if len(channels) != 1 || channels[0].Name != "canonical" {
		t.Fatalf("channels = %+v, want one canonical document", channels)
	}
}

func TestChannelMediaDirSupportsLegacyAndCanonicalDirectories(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	const channelID = "UC/bad"
	root := filepath.Join(store.MediaDir(), "channels")
	canonical := filepath.Join(root, storage.SanitizeName(channelID))
	legacy := filepath.Join(root, "UC_bad")
	selected, selectErr := store.ChannelMediaDir(channelID)
	if selectErr != nil || selected != canonical {
		t.Fatalf("missing directories selected %q, %v; want %q", selected, selectErr, canonical)
	}
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatalf("create legacy directory: %v", err)
	}
	selected, selectErr = store.ChannelMediaDir(channelID)
	if selectErr != nil || selected != legacy {
		t.Fatalf("legacy directory selected %q, %v; want %q", selected, selectErr, legacy)
	}
	if err := os.MkdirAll(canonical, 0o755); err != nil {
		t.Fatalf("create canonical directory: %v", err)
	}
	selected, selectErr = store.ChannelMediaDir(channelID)
	if selectErr != nil || selected != canonical {
		t.Fatalf("canonical directory selected %q, %v; want %q", selected, selectErr, canonical)
	}
	sizes := map[string]int64{storage.SanitizeName(channelID): 10, "UC_bad": 7, "UCsafe": 4}
	if got := storage.LookupChannelMediaSize(sizes, channelID); got != 17 {
		t.Errorf("combined channel size = %d, want 17", got)
	}
	if got := storage.LookupChannelMediaSize(sizes, "UCsafe"); got != 4 {
		t.Errorf("safe channel size = %d, want 4", got)
	}
}

func TestChannelMediaDirStatFailureDoesNotFallBack(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	store := storage.New(root)
	if err := os.MkdirAll(store.MediaDir(), 0o755); err != nil {
		t.Fatalf("create media directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(store.MediaDir(), "channels"), []byte("file"), 0o644); err != nil {
		t.Fatalf("write blocking file: %v", err)
	}
	if _, err := store.ChannelMediaDir("UC/bad"); err == nil {
		t.Fatal("expected channel media stat failure")
	}
}

func FuzzSanitizeName(f *testing.F) {
	f.Add("UCabc-123_x")
	f.Add("a/b")
	f.Add("..")
	f.Add("")
	f.Add("é")
	f.Add(string([]byte{0xff, 0x00}))
	f.Fuzz(func(t *testing.T, name string) {
		got := storage.SanitizeName(name)
		if got == "" || got == "." || got == ".." {
			t.Fatalf("unsafe empty or dot name %q for input %q", got, name)
		}
		if strings.ContainsAny(got, `/\`) {
			t.Fatalf("path separator in %q for input %q", got, name)
		}
		for index := range len(got) {
			if got[index] < ' ' || got[index] > '~' {
				t.Fatalf("non-printable ASCII in %q for input %q", got, name)
			}
		}
	})
}
