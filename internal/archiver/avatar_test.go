package archiver_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/exiguus/detube/internal/archiver"
	"github.com/exiguus/detube/internal/model"
)

func TestArchiveAvatarReplacementAndSelfHeal(t *testing.T) {
	t.Parallel()
	png, err := base64.StdEncoding.DecodeString(tinyAvatarPNG)
	if err != nil {
		t.Fatalf("decode avatar: %v", err)
	}
	gif := []byte("GIF89a")
	var pngRequests atomic.Int32
	var gifRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		writer.Header().Set("Content-Type", "application/octet-stream")
		switch req.URL.Path {
		case "/one.png":
			pngRequests.Add(1)
			_, _ = writer.Write(png)
		case "/two.gif":
			gifRequests.Add(1)
			_, _ = writer.Write(gif)
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	cfg, store, dataDir := setup(t, goodURLs)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	pngURL := server.URL + "/one.png"
	first, err := runner.ArchiveAvatar(context.Background(), "UCfake", pngURL, nil)
	if err != nil {
		t.Fatalf("archive first avatar: %v", err)
	}
	if first != "media/channels/UCfake/avatar.png" {
		t.Fatalf("first avatar file = %q", first)
	}
	existing := new(model.Channel)
	existing.AvatarURL = pngURL
	existing.AvatarFile = first
	firstPath := filepath.Join(dataDir, filepath.FromSlash(first))
	if rerr := os.Remove(firstPath); rerr != nil {
		t.Fatalf("remove avatar for self-heal: %v", rerr)
	}
	second, err := runner.ArchiveAvatar(context.Background(), "UCfake", pngURL, existing)
	if err != nil {
		t.Fatalf("re-archive missing avatar: %v", err)
	}
	if second != first {
		t.Errorf("self-healed avatar file = %q, want %q", second, first)
	}
	if got := pngRequests.Load(); got != 2 {
		t.Errorf("PNG requests after initial download and self-heal = %d, want 2", got)
	}
	replaced, err := runner.ArchiveAvatar(context.Background(), "UCfake", server.URL+"/two.gif", existing)
	if err != nil {
		t.Fatalf("replace avatar: %v", err)
	}
	if replaced != "media/channels/UCfake/avatar.gif" {
		t.Errorf("replacement avatar file = %q", replaced)
	}
	if _, rerr := os.Stat(firstPath); !errors.Is(rerr, os.ErrNotExist) {
		t.Errorf("old avatar still exists after replacement: %v", rerr)
	}
	if _, rerr := os.Stat(filepath.Join(dataDir, filepath.FromSlash(replaced))); rerr != nil {
		t.Errorf("replacement avatar missing: %v", rerr)
	}
	if got := gifRequests.Load(); got != 1 {
		t.Errorf("GIF requests = %d, want 1", got)
	}
}

func TestArchiveAvatarDoesNotDeleteNonAvatarSibling(t *testing.T) {
	t.Parallel()
	png, err := base64.StdEncoding.DecodeString(tinyAvatarPNG)
	if err != nil {
		t.Fatalf("decode avatar: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(png)
	}))
	defer server.Close()
	cfg, store, dataDir := setup(t, goodURLs)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	dir := filepath.Join(dataDir, "media", "channels", "UCfake")
	if merr := os.MkdirAll(dir, 0o755); merr != nil {
		t.Fatalf("create channel dir: %v", merr)
	}
	decoy := filepath.Join(dir, "vid1.png")
	if werr := os.WriteFile(decoy, []byte("video thumbnail"), 0o644); werr != nil {
		t.Fatalf("write decoy thumbnail: %v", werr)
	}
	existing := new(model.Channel)
	existing.AvatarURL = "https://img.example/old.png"
	existing.AvatarFile = "media/channels/UCfake/vid1.png"
	if _, aerr := runner.ArchiveAvatar(context.Background(), "UCfake", server.URL+"/avatar", existing); aerr != nil {
		t.Fatalf("archive avatar: %v", aerr)
	}
	data, err := os.ReadFile(decoy)
	if err != nil {
		t.Fatalf("non-avatar sibling was deleted: %v", err)
	}
	if string(data) != "video thumbnail" {
		t.Errorf("non-avatar sibling was modified: %q", data)
	}
}

func TestArchiveAvatarSizeCap(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write(bytes.Repeat([]byte("x"), archiver.MaxAvatarBytes+1))
	}))
	defer server.Close()
	cfg, store, _ := setup(t, goodURLs)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	_, err := runner.ArchiveAvatar(context.Background(), "UCfake", server.URL+"/huge", nil)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversized avatar error = %v", err)
	}
}
