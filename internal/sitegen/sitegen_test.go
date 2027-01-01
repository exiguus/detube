package sitegen_test

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/sitegen"
	"github.com/exiguus/detube/internal/storage"
)

func TestFormatDuration(t *testing.T) {
	t.Parallel()
	tests := []struct {
		seconds int
		want    string
	}{
		{seconds: 0, want: ""},
		{seconds: -5, want: ""},
		{seconds: 5, want: "0:05"},
		{seconds: 61, want: "1:01"},
		{seconds: 600, want: "10:00"},
		{seconds: 3661, want: "1:01:01"},
		{seconds: 36000, want: "10:00:00"},
	}
	for _, test := range tests {
		if got := sitegen.FormatDuration(test.seconds); got != test.want {
			t.Errorf("FormatDuration(%d) = %q, want %q", test.seconds, got, test.want)
		}
	}
}

func TestShortDate(t *testing.T) {
	t.Parallel()
	if got := sitegen.ShortDate("2026-12-31T12:00:00Z"); got != "2026-12-31" {
		t.Errorf("ShortDate = %q", got)
	}
	if got := sitegen.ShortDate(""); got != "" {
		t.Errorf("ShortDate empty = %q", got)
	}
	if got := sitegen.ShortDate("abc"); got != "abc" {
		t.Errorf("ShortDate short = %q", got)
	}
}

func testVideo(id, uploadDate, downloadedAt string) *model.Video {
	return &model.Video{
		Type:          model.TypeVideo,
		ID:            id,
		Title:         id,
		Section:       model.SectionChannel,
		ChannelID:     "UCfake",
		Channel:       "Fake Channel",
		UploadDate:    uploadDate,
		Duration:      0,
		WebpageURL:    "",
		MediaFile:     "",
		ThumbnailFile: "",
		DownloadedAt:  downloadedAt,
	}
}

func TestSortNewest(t *testing.T) {
	t.Parallel()
	videos := []*model.Video{
		testVideo("b", "2026-12-19", "2026-12-31T09:00:00Z"),
		testVideo("a", "2026-12-20", "2026-12-31T08:00:00Z"),
		testVideo("c", "", "2026-12-31T10:00:00Z"),
		testVideo("d", "2026-12-20", "2026-12-31T11:00:00Z"),
	}
	sitegen.SortNewest(videos)
	want := []string{"d", "a", "b", "c"}
	for idx, video := range videos {
		if video.ID != want[idx] {
			t.Errorf("position %d = %q, want %q", idx, video.ID, want[idx])
		}
	}
}

func TestSortDownloaded(t *testing.T) {
	t.Parallel()
	videos := []*model.Video{
		testVideo("a", "2026-12-20", "2026-12-31T08:00:00Z"),
		testVideo("b", "2026-12-19", "2026-12-31T11:00:00Z"),
		testVideo("c", "2026-12-21", "2026-12-31T11:00:00Z"),
	}
	sitegen.SortDownloaded(videos)
	want := []string{"c", "b", "a"}
	for idx, video := range videos {
		if video.ID != want[idx] {
			t.Errorf("position %d = %q, want %q", idx, video.ID, want[idx])
		}
	}
}

// tinyPNG is a valid 1x1 pixel PNG.
const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func TestProcessImage(t *testing.T) {
	t.Parallel()
	png, err := base64.StdEncoding.DecodeString(tinyPNG)
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	converted, wasConverted, conversionErr := sitegen.ProcessImage(png)
	if conversionErr != nil {
		t.Fatalf("convert png: %v", conversionErr)
	}
	if !wasConverted {
		t.Fatal("png was not converted")
	}
	// WebP files start with RIFF....WEBP.
	if len(converted) < 16 || !bytes.Equal(converted[:4], []byte("RIFF")) ||
		!bytes.Equal(converted[8:12], []byte("WEBP")) {
		t.Errorf("converted data is not webp: %x", converted[:16])
	}

	garbage := []byte("not an image")
	unchanged, convertedOK, garbageErr := sitegen.ProcessImage(garbage)
	if garbageErr != nil {
		t.Fatalf("process garbage: %v", garbageErr)
	}
	if convertedOK {
		t.Error("garbage was reported as converted")
	}
	if !bytes.Equal(unchanged, garbage) {
		t.Error("garbage was modified")
	}
}

func TestGenerateSkipsMissingAvatar(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	store := storage.New(root)
	channel := new(model.Channel)
	channel.Type = model.TypeChannel
	channel.ID = "UCmissing"
	channel.Name = "Missing Avatar"
	channel.AvatarFile = "media/channels/UCmissing/missing.png"
	if err := store.SaveChannel(channel, "# Missing Avatar\n"); err != nil {
		t.Fatalf("save channel: %v", err)
	}
	generator := sitegen.NewGenerator(store, nil, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    0,
		MaxKeepPerChannel: 0,
	})
	if err := generator.Generate(); err != nil {
		t.Fatalf("generate site: %v", err)
	}
	avatar := filepath.Join(root, "site", "avatars", "UCmissing.webp")
	if _, err := os.Stat(avatar); !os.IsNotExist(err) {
		t.Errorf("missing source produced an avatar: %v", err)
	}
	page, err := os.ReadFile(filepath.Join(root, "site", "channels", "UCmissing.html"))
	if err != nil {
		t.Fatalf("read channel page: %v", err)
	}
	if bytes.Contains(page, []byte("/avatars/")) {
		t.Error("channel page links a missing avatar")
	}
}
