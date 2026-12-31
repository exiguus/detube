package ytdlp_test

import (
	"testing"
	"time"

	"github.com/exiguus/detube/internal/ytdlp"
)

// playlistFixture mirrors the real yt-dlp flat-playlist output of a channel
// videos tab (captured from yt-dlp 2026.12.12).
const playlistFixture = `{
	"id": "UCBR8-60-B28hp2BmDPdntcQ",
	"title": "YouTube - Videos",
	"channel": "YouTube",
	"channel_id": "UCBR8-60-B28hp2BmDPdntcQ",
	"channel_url": "https://www.youtube.com/channel/UCBR8-60-B28hp2BmDPdntcQ",
	"uploader": "YouTube",
	"uploader_id": "@YouTube",
	"webpage_url": "https://www.youtube.com/@YouTube/videos",
	"original_url": "https://www.youtube.com/@YouTube/videos",
	"description": "The official YouTube channel.",
	"thumbnails": [
		{"url": "https://img.example/banner.jpg", "id": "banner_uncropped", "width": 2120, "height": 351, "preference": -5},
		{"url": "https://img.example/avatar-900.jpg", "id": "7", "width": 900, "height": 900, "preference": 0},
		{"url": "https://img.example/avatar-original.jpg", "id": "avatar_uncropped", "preference": 1}
	],
	"_type": "playlist",
	"entries": [
		{"id": "89N5SRdfMGA", "title": "We asked Lilly", "url": "https://www.youtube.com/watch?v=89N5SRdfMGA", "duration": 1116, "live_status": "not_live", "availability": "public"},
		{"id": "YSLgx38227U", "title": "GTAVI Livestream", "url": "https://www.youtube.com/watch?v=YSLgx38227U", "duration": 73, "live_status": "not_live", "availability": "public"}
	]
}`

// infoFixture mirrors the real yt-dlp info.json output of a single video.
const infoFixture = `{
	"id": "89N5SRdfMGA",
	"title": "We asked Lilly",
	"channel": "YouTube",
	"channel_id": "UCBR8-60-B28hp2BmDPdntcQ",
	"channel_url": "https://www.youtube.com/channel/UCBR8-60-B28hp2BmDPdntcQ",
	"uploader": "YouTube",
	"uploader_id": "@YouTube",
	"upload_date": "20261217",
	"timestamp": 1797526806,
	"duration": 1116,
	"width": 1920,
	"height": 1080,
	"webpage_url": "https://www.youtube.com/watch?v=89N5SRdfMGA",
	"original_url": "https://www.youtube.com/watch?v=89N5SRdfMGA",
	"ext": "webm",
	"description": "A description.",
	"availability": "public",
	"live_status": "not_live",
	"_type": "video"
}`

func TestParsePlaylistJSON(t *testing.T) {
	t.Parallel()
	listing, err := ytdlp.ParsePlaylistJSON([]byte(playlistFixture))
	if err != nil {
		t.Fatalf("parse playlist: %v", err)
	}
	if listing.ChannelIDOr() != "UCBR8-60-B28hp2BmDPdntcQ" {
		t.Errorf("channel id = %q", listing.ChannelIDOr())
	}
	if listing.ChannelName() != "YouTube" {
		t.Errorf("channel name = %q", listing.ChannelName())
	}
	if listing.Description != "The official YouTube channel." {
		t.Errorf("description = %q", listing.Description)
	}
	if got := listing.AvatarURL(); got != "https://img.example/avatar-900.jpg" {
		t.Errorf("avatar URL = %q", got)
	}
	if len(listing.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(listing.Entries))
	}
	first := listing.Entries[0]
	if first.ID != "89N5SRdfMGA" || first.Duration != 1116 {
		t.Errorf("first entry = %+v", first)
	}
}

func TestPlaylistFallbacks(t *testing.T) {
	t.Parallel()
	listing, err := ytdlp.ParsePlaylistJSON([]byte(`{"id": "UCx", "uploader": "Some Uploader", "entries": []}`))
	if err != nil {
		t.Fatalf("parse playlist: %v", err)
	}
	if listing.ChannelName() != "Some Uploader" {
		t.Errorf("channel name fallback = %q", listing.ChannelName())
	}
	if listing.ChannelIDOr() != "UCx" {
		t.Errorf("channel id fallback = %q", listing.ChannelIDOr())
	}
}

func TestAvatarURLSelection(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		listing string
		want    string
	}{
		{
			name: "small square uses uncropped avatar",
			listing: `{"thumbnails": [
				{"url": "https://img.example/small.jpg", "width": 128, "height": 128},
				{"url": "https://img.example/original.jpg", "id": "avatar_uncropped"}
			]}`,
			want: "https://img.example/original.jpg",
		},
		{
			name: "smallest sufficient square wins",
			listing: `{"thumbnails": [
				{"url": "https://img.example/large.jpg", "width": 1024, "height": 1024},
				{"url": "https://img.example/small.jpg", "width": 128, "height": 128},
				{"url": "https://img.example/medium.jpg", "width": 512, "height": 512}
			]}`,
			want: "https://img.example/medium.jpg",
		},
		{
			name: "banners are never avatars",
			listing: `{"thumbnails": [
				{"url": "https://img.example/banner.jpg", "width": 2120, "height": 351},
				{"url": "https://img.example/banner-original.jpg", "id": "banner_uncropped"}
			]}`,
			want: "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			listing, err := ytdlp.ParsePlaylistJSON([]byte(test.listing))
			if err != nil {
				t.Fatalf("parse playlist: %v", err)
			}
			if got := listing.AvatarURL(); got != test.want {
				t.Errorf("AvatarURL() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestParseInfoJSON(t *testing.T) {
	t.Parallel()
	info, err := ytdlp.ParseInfoJSON([]byte(infoFixture))
	if err != nil {
		t.Fatalf("parse info: %v", err)
	}
	if info.ID != "89N5SRdfMGA" {
		t.Errorf("id = %q", info.ID)
	}
	if info.Name() != "YouTube" {
		t.Errorf("name = %q", info.Name())
	}
	if got := info.Date(); got != "2026-12-17" {
		t.Errorf("date = %q, want 2026-12-17", got)
	}
	if info.Ext != "webm" {
		t.Errorf("ext = %q", info.Ext)
	}
	if info.Width != 1920 || info.Height != 1080 {
		t.Errorf("dimensions = %dx%d, want 1920x1080", info.Width, info.Height)
	}
}

func TestInfoJSONDateFallback(t *testing.T) {
	t.Parallel()
	// Without upload_date the unix timestamp is used.
	info, err := ytdlp.ParseInfoJSON([]byte(`{"id": "x", "timestamp": 1797526806}`))
	if err != nil {
		t.Fatalf("parse info: %v", err)
	}
	want := time.Unix(1797526806, 0).UTC().Format("2006-01-02")
	if got := info.Date(); got != want {
		t.Errorf("date = %q, want %q", got, want)
	}
	// Without both, the date is empty.
	empty, err := ytdlp.ParseInfoJSON([]byte(`{"id": "x"}`))
	if err != nil {
		t.Fatalf("parse info: %v", err)
	}
	if got := empty.Date(); got != "" {
		t.Errorf("date = %q, want empty", got)
	}
	// Name falls back to the uploader.
	if empty.Name() != "" {
		t.Errorf("name = %q, want empty", empty.Name())
	}
	uploader, err := ytdlp.ParseInfoJSON([]byte(`{"id": "x", "uploader": "Some Uploader"}`))
	if err != nil {
		t.Fatalf("parse info: %v", err)
	}
	if uploader.Name() != "Some Uploader" {
		t.Errorf("name fallback = %q", uploader.Name())
	}
}

func TestNormalizeUploadDate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		raw  string
		want string
	}{
		{raw: "20261217", want: "2026-12-17"},
		{raw: "", want: ""},
		{raw: "garbage", want: ""},
		{raw: "2026121", want: ""},
		{raw: "20261301", want: ""},
	}
	for _, test := range tests {
		if got := ytdlp.NormalizeUploadDate(test.raw); got != test.want {
			t.Errorf("NormalizeUploadDate(%q) = %q, want %q", test.raw, got, test.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	t.Parallel()
	if _, err := ytdlp.ParsePlaylistJSON([]byte("{invalid")); err == nil {
		t.Error("expected playlist parse error")
	}
	if _, err := ytdlp.ParseInfoJSON([]byte("{invalid")); err == nil {
		t.Error("expected info parse error")
	}
}

func FuzzParseInfoJSON(f *testing.F) {
	f.Add([]byte(infoFixture))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"id": "x", "duration": 1.5, "upload_date": "20260101"}`))
	f.Add([]byte("not json"))
	f.Fuzz(func(t *testing.T, data []byte) {
		// Must never panic; parse errors are fine.
		_, _ = ytdlp.ParseInfoJSON(data)
		_, _ = ytdlp.ParsePlaylistJSON(data)
	})
}
