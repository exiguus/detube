package storage_test

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/exiguus/detube/internal/storage"
)

func TestSizeMetrics(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	store := storage.New(root)
	files := []struct {
		name string
		size int
	}{
		{name: "media/channels/UCone/vid1.mp4", size: 100},
		{name: "media/channels/UCone/vid1.info.json", size: 50},
		{name: "media/channels/UCtwo/vid2.m4a", size: 60},
		{name: "media/channels/UCtwo/vid2.png", size: 70},
		{name: "media/other/vid3.webm", size: 40},
		{name: "videos/vid1.md", size: 30},
	}
	wantDataBytes := int64(0)
	for _, file := range files {
		writeSizeFixture(t, root, file.name, file.size)
		wantDataBytes += int64(file.size)
	}

	mediaBytes, err := store.MediaSizeBytes()
	if err != nil {
		t.Fatalf("media size: %v", err)
	}
	if mediaBytes != 200 {
		t.Errorf("media bytes = %d, want 200", mediaBytes)
	}
	dataBytes, derr := store.DataSizeBytes()
	if derr != nil {
		t.Fatalf("data size: %v", derr)
	}
	if dataBytes != wantDataBytes {
		t.Errorf("data bytes = %d, want %d", dataBytes, wantDataBytes)
	}
	channelSizes, cerr := store.ChannelMediaSizes()
	if cerr != nil {
		t.Fatalf("channel sizes: %v", cerr)
	}
	wantChannels := map[string]int64{"UCone": 100, "UCtwo": 60}
	if !reflect.DeepEqual(channelSizes, wantChannels) {
		t.Errorf("channel sizes = %v, want %v", channelSizes, wantChannels)
	}
}

func TestSizeMetricsMissingDirectories(t *testing.T) {
	t.Parallel()
	store := storage.New(t.TempDir())
	mediaBytes, err := store.MediaSizeBytes()
	if err != nil || mediaBytes != 0 {
		t.Errorf("missing media size = %d, %v; want 0, nil", mediaBytes, err)
	}
	dataBytes, derr := store.DataSizeBytes()
	if derr != nil || dataBytes != 0 {
		t.Errorf("empty data size = %d, %v; want 0, nil", dataBytes, derr)
	}
	channelSizes, cerr := store.ChannelMediaSizes()
	if cerr != nil || len(channelSizes) != 0 {
		t.Errorf("missing channel sizes = %v, %v; want empty, nil", channelSizes, cerr)
	}
}

func TestIsVideoAudioExt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		ext  string
		want bool
	}{
		{ext: "mp4", want: true},
		{ext: ".MP4", want: true},
		{ext: "m4a", want: true},
		{ext: "webm", want: true},
		{ext: "json", want: false},
		{ext: "png", want: false},
		{ext: "", want: false},
	}
	for _, test := range tests {
		if got := storage.IsVideoAudioExt(test.ext); got != test.want {
			t.Errorf("IsVideoAudioExt(%q) = %t, want %t", test.ext, got, test.want)
		}
	}
}

func writeSizeFixture(t *testing.T, root, name string, size int) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", name, err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}
