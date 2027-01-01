package storage_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

func notifyState(sentIDs []string, lastDigestAt, lastSizeWarningAt string) *model.NotifyState {
	return &model.NotifyState{
		Type:              model.TypeNotifyState,
		SentIDs:           sentIDs,
		LastDigestAt:      lastDigestAt,
		LastSizeWarningAt: lastSizeWarningAt,
	}
}

// requireState compares every notify state field, treating nil and empty
// sent-ID lists as equal (the YAML round trip does not distinguish them).
func requireState(t *testing.T, loaded, want *model.NotifyState) {
	t.Helper()
	if loaded == nil {
		t.Fatal("notify state is nil")
	}
	if loaded.Type != want.Type {
		t.Errorf("type = %q, want %q", loaded.Type, want.Type)
	}
	if !slices.Equal(loaded.SentIDs, want.SentIDs) {
		t.Errorf("sent ids = %v, want %v", loaded.SentIDs, want.SentIDs)
	}
	if loaded.LastDigestAt != want.LastDigestAt {
		t.Errorf("last digest at = %q, want %q", loaded.LastDigestAt, want.LastDigestAt)
	}
	if loaded.LastSizeWarningAt != want.LastSizeWarningAt {
		t.Errorf("last size warning at = %q, want %q", loaded.LastSizeWarningAt, want.LastSizeWarningAt)
	}
}

func TestNotifyStateRoundTrip(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	missing, _, err := store.LoadNotifyState()
	if err != nil || missing != nil {
		t.Fatalf("missing notify state = %+v, %v; want nil, nil", missing, err)
	}
	want := notifyState([]string{"vid1", "vid2"}, "2026-12-31T18:00:00Z", "2026-12-30T12:00:00Z")
	if serr := store.SaveNotifyState(want); serr != nil {
		t.Fatalf("save notify state: %v", serr)
	}
	loaded, body, lerr := store.LoadNotifyState()
	if lerr != nil {
		t.Fatalf("load notify state: %v", lerr)
	}
	requireState(t, loaded, want)
	if body != "# detube notification state\n" {
		t.Errorf("body = %q", body)
	}
	if _, statErr := os.Stat(store.NotifyStatePath()); statErr != nil {
		t.Errorf("notify state file missing: %v", statErr)
	}
}

func TestNotifyStateEmptyRoundTrip(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	want := notifyState(nil, "", "")
	if serr := store.SaveNotifyState(want); serr != nil {
		t.Fatalf("save empty notify state: %v", serr)
	}
	loaded, _, lerr := store.LoadNotifyState()
	if lerr != nil {
		t.Fatalf("load empty notify state: %v", lerr)
	}
	requireState(t, loaded, want)
}

func TestNotifyStateUpdateRoundTrip(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	first := notifyState([]string{"vid1"}, "2026-12-31T18:00:00Z", "")
	if serr := store.SaveNotifyState(first); serr != nil {
		t.Fatalf("save first notify state: %v", serr)
	}
	second := notifyState([]string{"vid1", "vid2", "vid3"}, "2027-01-01T18:00:00Z", "2027-01-01T12:00:00Z")
	if serr := store.SaveNotifyState(second); serr != nil {
		t.Fatalf("save updated notify state: %v", serr)
	}
	loaded, _, lerr := store.LoadNotifyState()
	if lerr != nil {
		t.Fatalf("load updated notify state: %v", lerr)
	}
	requireState(t, loaded, second)
}

func TestNotifyStateCorruptQuarantine(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	store := storage.New(root)
	if werr := os.WriteFile(store.NotifyStatePath(), []byte("no frontmatter here\n"), 0o644); werr != nil {
		t.Fatalf("write corrupt notify state: %v", werr)
	}
	loaded, _, err := store.LoadNotifyState()
	if err != nil || loaded != nil {
		t.Errorf("load corrupt notify state = %+v, %v; want nil, nil", loaded, err)
	}
	if _, serr := os.Stat(store.NotifyStatePath()); !errors.Is(serr, os.ErrNotExist) {
		t.Errorf("corrupt notify state still at original path: %v", serr)
	}
	quarantined := filepath.Join(root, "corrupt", "notify-state.md")
	if _, qerr := os.Stat(quarantined); qerr != nil {
		t.Errorf("corrupt notify state not quarantined: %v", qerr)
	}
	if corrupt := store.CorruptFiles(); len(corrupt) != 1 {
		t.Errorf("corrupt files = %d, want 1", len(corrupt))
	}
	rebuilt := notifyState([]string{"vid9"}, "2027-01-02T18:00:00Z", "")
	if serr := store.SaveNotifyState(rebuilt); serr != nil {
		t.Fatalf("save notify state after quarantine: %v", serr)
	}
	reloaded, _, rerr := store.LoadNotifyState()
	if rerr != nil {
		t.Fatalf("load rebuilt notify state: %v", rerr)
	}
	requireState(t, reloaded, rebuilt)
}
