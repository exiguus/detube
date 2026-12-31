package storage_test

import (
	"errors"
	"os"
	"testing"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

func TestArchiveStatusRoundTrip(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	missing, _, err := store.LoadArchiveStatus()
	if err != nil || missing != nil {
		t.Fatalf("missing archive status = %+v, %v; want nil, nil", missing, err)
	}
	status := &model.RunStatus{
		Type:             model.TypeArchiveStatus,
		Command:          "archive",
		Started:          "2026-12-31T12:00:00Z",
		Finished:         "2026-12-31T12:01:01Z",
		OK:               true,
		Error:            "",
		Channels:         2,
		ChannelsDeferred: 1,
		OtherURLs:        3,
		VideosBefore:     10,
		VideosAfter:      13,
		VideosNew:        4,
		VideosPruned:     1,
		FailedURLs:       2,
		SkippedLines:     1,
	}
	if saveErr := store.SaveArchiveStatus(status, "# archive status\n"); saveErr != nil {
		t.Fatalf("save archive status: %v", saveErr)
	}
	loaded, body, lerr := store.LoadArchiveStatus()
	if lerr != nil {
		t.Fatalf("load archive status: %v", lerr)
	}
	if loaded == nil || *loaded != *status {
		t.Errorf("loaded = %+v, want %+v", loaded, status)
	}
	if body != "# archive status\n" {
		t.Errorf("body = %q", body)
	}
	if _, serr := os.Stat(store.StatusPath()); !errors.Is(serr, os.ErrNotExist) {
		t.Errorf("archive status also wrote ordinary status.md: %v", serr)
	}
}
