package archiver_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/archiver"
	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

// fakeScript is a fake yt-dlp binary for archiver tests. Listing mode
// (--dump-single-json) emits a channel playlist; download mode creates media
// files, info.json metadata and a thumbnail per video, honoring the download
// archive file. URLs containing "badchannel" or "badvideo" fail. vid2 gets a
// newer upload date than vid1 so pruning order is testable.
const fakeScript = `#!/bin/sh
archive=""
output=""
dump=0
for last; do :; done
url="$last"
while [ $# -gt 0 ]; do
  case "$1" in
    --download-archive) archive="$2"; shift 2;;
    --output) output="$2"; shift 2;;
    --dump-single-json) dump=1; shift;;
    --config-locations|--playlist-end|--match-filter) shift 2;;
    *) shift;;
  esac
done

case "$url" in
  *badchannel*|*badvideo*) echo "fake error for $url" >&2; exit 1;;
esac

if [ "$dump" = "1" ]; then
  cat <<'JSON'
{"id": "UCfake", "channel": "Fake Channel", "channel_id": "UCfake", "channel_url": "https://www.youtube.com/channel/UCfake", "uploader": "Fake Channel", "uploader_id": "@fake", "webpage_url": "https://www.youtube.com/@fake/videos",
"description": "Fake channel description.",
"thumbnails": [
  {"url": "https://img.example/banner.jpg", "id": "banner_uncropped", "width": 2120, "height": 351, "preference": -5},
  {"url": "__AVATAR_URL__", "id": "7", "width": 900, "height": 900, "preference": 0}
],
"_type": "playlist", "entries": [{"id": "vid1", "title": "Video 1", "url": "https://www.youtube.com/watch?v=vid1", "duration": 61}, {"id": "vid2", "title": "Video 2", "url": "https://www.youtube.com/watch?v=vid2", "duration": 122}]}
JSON
  exit 0
fi

case "$output" in
  *channel_id*) dir="media/channels/UCfake"; ids="vid1 vid2"; playlist=1;;
  *) dir="media/other"; ids="vid3"; playlist=0;;
esac
mkdir -p "$dir"
PNG_B64="iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
for id in $ids; do
  if [ -n "$archive" ] && [ -f "$archive" ] && grep -q " $id\$" "$archive"; then
    continue
  fi
  case "$id" in
    vid2) ud=20261221;;
    *) ud=20261220;;
  esac
  echo "fake video $id" > "$dir/$id.mp4"
  cat > "$dir/$id.info.json" <<JSON
{"id": "$id", "title": "Fake video $id", "channel": "Fake Channel", "channel_id": "UCfake", "channel_url": "https://www.youtube.com/channel/UCfake", "uploader": "Fake Channel", "uploader_id": "@fake", "upload_date": "$ud", "timestamp": 1797000000, "duration": 61, "webpage_url": "https://www.youtube.com/watch?v=$id", "original_url": "https://www.youtube.com/watch?v=$id", "ext": "mp4", "description": "Description of $id.", "availability": "public", "live_status": "not_live", "_type": "video"}
JSON
  echo "$PNG_B64" | base64 -d > "$dir/$id.png"
  echo "youtube $id" >> "$archive"
done
# Mimic real yt-dlp: playlist-level metafiles next to the videos (the
# scanner must not mistake them for a video).
if [ "$playlist" = "1" ]; then
  cat > "$dir/UCfake.info.json" <<JSON
{"id": "UCfake", "title": "Fake Channel - Videos", "channel": "Fake Channel", "channel_id": "UCfake", "webpage_url": "https://www.youtube.com/@fake/videos", "_type": "playlist", "entries": []}
JSON
  echo "$PNG_B64" | base64 -d > "$dir/UCfake.jpg"
fi
exit 0
`

// fixedNow is the clock used in all archiver tests.
func fixedNow() time.Time {
	return time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
}

// writeSynced writes content to path (mode 0o755), syncing and closing the
// file before returning: some filesystems otherwise return ETXTBSY ("text
// file busy") when a just-written script is exec'ed immediately.
func writeSynced(path, content string) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, werr := file.WriteString(content); werr != nil {
		_ = file.Close()
		return werr
	}
	if serr := file.Sync(); serr != nil {
		_ = file.Close()
		return serr
	}
	if cerr := file.Close(); cerr != nil {
		return cerr
	}
	return waitForExecutable(path)
}

const (
	execAttempts   = 50
	execRetryDelay = 10 * time.Millisecond
)

// waitForExecutable works around transient ETXTBSY errors on filesystems
// that briefly keep a just-written script busy. The warm-up listing exits
// before creating media, and retries only the specific execution error.
func waitForExecutable(path string) error {
	var err error
	for range execAttempts {
		cmd := exec.Command(path, "--dump-single-json", "https://www.youtube.com/@fake")
		cmd.Dir = filepath.Dir(path)
		err = cmd.Run()
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.ETXTBSY) {
			return err
		}
		time.Sleep(execRetryDelay)
	}
	return err
}

// setup creates a temp data directory with the given URLs file content and
// a fake yt-dlp binary, and returns the archive config and store. Delays and
// pruning are disabled by default; tests enable them explicitly.
func setup(t *testing.T, urlsContent string) (config.ArchiveConfig, *storage.Store, string) {
	t.Helper()
	return setupWithAvatar(t, urlsContent, "")
}

// setupWithAvatar is setup with an avatar URL injected into the fake listing.
func setupWithAvatar(
	t *testing.T,
	urlsContent string,
	avatarURL string,
) (config.ArchiveConfig, *storage.Store, string) {
	t.Helper()
	dataDir := t.TempDir()
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "yt-dlp")
	script := strings.ReplaceAll(fakeScript, "__AVATAR_URL__", avatarURL)
	if err := writeSynced(bin, script); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	urlsFile := filepath.Join(dataDir, "urls.txt")
	if err := os.WriteFile(urlsFile, []byte(urlsContent), 0o644); err != nil {
		t.Fatalf("write urls file: %v", err)
	}
	cfg := config.ArchiveConfig{
		URLFile:             urlsFile,
		MaxVideos:           10,
		YtdlpBin:            bin,
		MinDurationSeconds:  600,
		MaxKeepPerChannel:   0,
		MaxChannelsPerRun:   0,
		ChannelDelaySeconds: 0,
		MaxTotalSizeGB:      100,
	}
	return cfg, storage.New(dataDir), dataDir
}

const goodURLs = "# comment\n" +
	"https://www.youtube.com/@fake\n" +
	"\n" +
	"https://www.youtube.com/watch?v=vid3\n"

// runGoodArchive executes one archive run over the good URLs and returns
// the report, store and data directory.
func runGoodArchive(t *testing.T) (*archiver.Report, *storage.Store, string) {
	t.Helper()
	cfg, store, dataDir := setup(t, goodURLs)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("archive run: %v", err)
	}
	return report, store, dataDir
}

func TestArchiveReport(t *testing.T) {
	t.Parallel()
	report, store, _ := runGoodArchive(t)
	if report.Channels != 1 || report.OtherURLs != 1 {
		t.Errorf("channels=%d other=%d, want 1/1", report.Channels, report.OtherURLs)
	}
	if report.VideosNew != 3 || report.VideosAfter != 3 || report.VideosBefore != 0 {
		t.Errorf("videos new/after/before = %d/%d/%d, want 3/3/0",
			report.VideosNew, report.VideosAfter, report.VideosBefore)
	}
	if report.FailedURLs != 0 || report.SkippedLines != 0 {
		t.Errorf("failed=%d skipped=%d, want 0/0", report.FailedURLs, report.SkippedLines)
	}
	if report.ChannelsDeferred != 0 || report.VideosPruned != 0 {
		t.Errorf("deferred=%d pruned=%d, want 0/0", report.ChannelsDeferred, report.VideosPruned)
	}

	// The default yt-dlp.conf must have been written.
	if _, serr := os.Stat(store.ConfPath()); serr != nil {
		t.Errorf("default yt-dlp.conf missing: %v", serr)
	}

	// Download archive file.
	data, err := os.ReadFile(store.ArchivePath())
	if err != nil {
		t.Fatalf("read archive file: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Errorf("archive lines = %d, want 3: %q", len(lines), data)
	}
}

func TestArchiveChannelMetadata(t *testing.T) {
	t.Parallel()
	_, store, _ := runGoodArchive(t)
	channel, _, err := store.LoadChannel("UCfake")
	if err != nil {
		t.Fatalf("load channel: %v", err)
	}
	if channel == nil {
		t.Fatal("channel metadata missing")
	}
	if channel.Name != "Fake Channel" {
		t.Errorf("channel name = %q", channel.Name)
	}
	if channel.Description != "Fake channel description." {
		t.Errorf("channel description = %q", channel.Description)
	}
	if channel.URL != "https://www.youtube.com/@fake" {
		t.Errorf("channel url = %q", channel.URL)
	}
	if channel.VideosTabURL != "https://www.youtube.com/@fake/videos" {
		t.Errorf("videos tab url = %q", channel.VideosTabURL)
	}
	if channel.VideoCount != 2 {
		t.Errorf("video count = %d, want 2 (other section excluded)", channel.VideoCount)
	}
	if channel.FirstSeen != "2026-12-31T12:00:00Z" {
		t.Errorf("first seen = %q", channel.FirstSeen)
	}
}

const tinyAvatarPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func TestArchiveChannelAvatar(t *testing.T) {
	t.Parallel()
	png, err := base64.StdEncoding.DecodeString(tinyAvatarPNG)
	if err != nil {
		t.Fatalf("decode avatar: %v", err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		writer.Header().Set("Content-Type", "image/png")
		_, _ = writer.Write(png)
	}))
	defer server.Close()
	avatarURL := server.URL + "/avatar.png"
	cfg, store, dataDir := setupWithAvatar(t, goodURLs, avatarURL)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("archive run: %v", err)
	}
	if report.FailedURLs != 0 {
		t.Fatalf("failed URLs = %d, want 0", report.FailedURLs)
	}
	channel, _, err := store.LoadChannel("UCfake")
	if err != nil {
		t.Fatalf("load channel: %v", err)
	}
	if channel == nil || channel.AvatarURL != avatarURL {
		t.Fatalf("channel avatar URL = %+v, want %q", channel, avatarURL)
	}
	const wantFile = "media/channels/UCfake/avatar.png"
	if channel.AvatarFile != wantFile {
		t.Errorf("avatar file = %q, want %q", channel.AvatarFile, wantFile)
	}
	data, err := os.ReadFile(filepath.Join(dataDir, filepath.FromSlash(wantFile)))
	if err != nil {
		t.Fatalf("read avatar: %v", err)
	}
	if !bytes.Equal(data, png) {
		t.Error("archived avatar differs from served image")
	}
	if _, rerr := runner.Run(context.Background()); rerr != nil {
		t.Fatalf("second archive run: %v", rerr)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("avatar requests after two runs = %d, want 1", got)
	}
}

func TestArchiveAvatarFailuresAreNotFatal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		contentType string
		body        string
		status      int
	}{
		{name: "HTTP error", contentType: "text/plain", body: "no", status: http.StatusBadGateway},
		{name: "not an image", contentType: "text/plain", body: "not an image", status: http.StatusOK},
		{name: "spoofed image header", contentType: "image/png", body: "not an image", status: http.StatusOK},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.Header().Set("Content-Type", test.contentType)
				writer.WriteHeader(test.status)
				_, _ = writer.Write([]byte(test.body))
			}))
			defer server.Close()
			cfg, store, _ := setupWithAvatar(t, goodURLs, server.URL+"/avatar")
			runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
			report, err := runner.Run(context.Background())
			if err != nil {
				t.Fatalf("archive run: %v", err)
			}
			if report.FailedURLs != 0 {
				t.Errorf("failed URLs = %d, want 0", report.FailedURLs)
			}
			channel, _, err := store.LoadChannel("UCfake")
			if err != nil {
				t.Fatalf("load channel: %v", err)
			}
			if channel == nil || channel.AvatarFile != "" || channel.AvatarURL != "" {
				t.Errorf("channel with failed avatar = %+v", channel)
			}
			if channel.Description != "Fake channel description." {
				t.Errorf("description = %q", channel.Description)
			}
		})
	}
}

func TestArchiveVideoMetadata(t *testing.T) {
	t.Parallel()
	_, store, _ := runGoodArchive(t)
	video, body, err := store.LoadVideo("vid1")
	if err != nil {
		t.Fatalf("load video: %v", err)
	}
	if video == nil {
		t.Fatal("video metadata missing")
	}
	if video.Section != model.SectionChannel {
		t.Errorf("section = %q, want channel", video.Section)
	}
	if video.UploadDate != "2026-12-20" {
		t.Errorf("upload date = %q", video.UploadDate)
	}
	if video.Duration != 61 {
		t.Errorf("duration = %d", video.Duration)
	}
	if video.MediaFile != "media/channels/UCfake/vid1.mp4" {
		t.Errorf("media file = %q", video.MediaFile)
	}
	if video.ThumbnailFile != "media/channels/UCfake/vid1.png" {
		t.Errorf("thumbnail file = %q", video.ThumbnailFile)
	}
	if video.DownloadedAt != "2026-12-31T12:00:00Z" {
		t.Errorf("downloaded at = %q", video.DownloadedAt)
	}
	if strings.TrimSpace(body) != "Description of vid1." {
		t.Errorf("body = %q", body)
	}

	other, _, lerr := store.LoadVideo("vid3")
	if lerr != nil {
		t.Fatalf("load other video: %v", lerr)
	}
	if other == nil || other.Section != model.SectionOther {
		t.Errorf("other video section = %+v", other)
	}
}

func TestArchiveMediaFiles(t *testing.T) {
	t.Parallel()
	_, _, dataDir := runGoodArchive(t)
	for _, rel := range []string{
		"media/channels/UCfake/vid1.mp4",
		"media/channels/UCfake/vid2.mp4",
		"media/other/vid3.mp4",
	} {
		if _, serr := os.Stat(filepath.Join(dataDir, rel)); serr != nil {
			t.Errorf("media file %s missing: %v", rel, serr)
		}
	}
}

func TestArchiveSkipsPlaylistMetafiles(t *testing.T) {
	t.Parallel()
	_, store, _ := runGoodArchive(t)
	// The fake yt-dlp writes playlist-level metafiles (UCfake.info.json with
	// _type "playlist", UCfake.jpg) like real yt-dlp; they must not become
	// video metadata.
	pseudo, _, err := store.LoadVideo("UCfake")
	if err != nil {
		t.Fatalf("load video: %v", err)
	}
	if pseudo != nil {
		t.Errorf("playlist metafile became a video: %+v", pseudo)
	}
	videos, err := store.ListVideos()
	if err != nil {
		t.Fatalf("list videos: %v", err)
	}
	if len(videos) != 3 {
		t.Errorf("videos = %d, want 3", len(videos))
	}
}

func TestArchiveIdempotent(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, goodURLs)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("first run: %v", err)
	}
	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if report.VideosNew != 0 || report.VideosBefore != 3 || report.VideosAfter != 3 {
		t.Errorf("second run new/before/after = %d/%d/%d, want 0/3/3",
			report.VideosNew, report.VideosBefore, report.VideosAfter)
	}
}

func TestArchiveHealsMissingMedia(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, goodURLs)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("first run: %v", err)
	}
	// Delete a media file: the next run must re-queue and restore it.
	missing := filepath.Join(dataDir, "media/channels/UCfake/vid1.mp4")
	if err := os.Remove(missing); err != nil {
		t.Fatalf("remove media file: %v", err)
	}
	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if report.VideosNew != 0 {
		t.Errorf("videos new = %d, want 0 (metadata already existed)", report.VideosNew)
	}
	if _, serr := os.Stat(missing); serr != nil {
		t.Errorf("media file was not restored: %v", serr)
	}
	data, err := os.ReadFile(store.ArchivePath())
	if err != nil {
		t.Fatalf("read archive file: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Errorf("archive lines = %d, want 3 (no duplicates): %q", len(lines), data)
	}
}

func TestArchiveSkipsBadLines(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, goodURLs+"not a url at all\n")
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("archive run: %v", err)
	}
	if report.SkippedLines != 1 {
		t.Errorf("skipped lines = %d, want 1", report.SkippedLines)
	}
	if report.VideosNew != 3 {
		t.Errorf("videos new = %d, want 3", report.VideosNew)
	}
}

func TestArchiveContinuesAfterFailures(t *testing.T) {
	t.Parallel()
	urls := goodURLs +
		"https://www.youtube.com/@badchannel\n" +
		"https://www.youtube.com/watch?v=badvideo\n"
	cfg, store, _ := setup(t, urls)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("archive run: %v", err)
	}
	if report.FailedURLs != 2 {
		t.Errorf("failed urls = %d, want 2", report.FailedURLs)
	}
	if report.Channels != 2 || report.OtherURLs != 2 {
		t.Errorf("channels=%d other=%d, want 2/2", report.Channels, report.OtherURLs)
	}
	// The good URLs were still processed.
	if report.VideosNew != 3 {
		t.Errorf("videos new = %d, want 3", report.VideosNew)
	}
}

func TestArchiveMissingURLFile(t *testing.T) {
	t.Parallel()
	dataDir := t.TempDir()
	cfg := config.ArchiveConfig{
		URLFile:             filepath.Join(dataDir, "missing.txt"),
		MaxVideos:           10,
		YtdlpBin:            "sh",
		MinDurationSeconds:  600,
		MaxKeepPerChannel:   0,
		MaxChannelsPerRun:   0,
		ChannelDelaySeconds: 0,
		MaxTotalSizeGB:      100,
	}
	runner := archiver.NewWithClock(cfg, storage.New(dataDir), nil, fixedNow)
	if _, err := runner.Run(context.Background()); err == nil {
		t.Fatal("expected error for missing url file")
	}
}

func TestArchivePrunesOldestBeyondKeepLimit(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, goodURLs)
	cfg.MaxKeepPerChannel = 1
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("archive run: %v", err)
	}
	// vid2 has the newer upload date and is kept; vid1 is pruned. vid3 is
	// in the other section and never pruned.
	if report.VideosPruned != 1 {
		t.Errorf("pruned = %d, want 1", report.VideosPruned)
	}
	if report.VideosAfter != 2 {
		t.Errorf("videos after = %d, want 2 (vid2 + vid3)", report.VideosAfter)
	}
	vid1, _, lerr := store.LoadVideo("vid1")
	if lerr != nil {
		t.Fatalf("load vid1: %v", lerr)
	}
	if vid1 != nil {
		t.Error("vid1 metadata should be deleted")
	}
	for _, rel := range []string{
		"media/channels/UCfake/vid1.mp4",
		"media/channels/UCfake/vid1.info.json",
		"media/channels/UCfake/vid1.png",
	} {
		if _, serr := os.Stat(filepath.Join(dataDir, rel)); !errors.Is(serr, os.ErrNotExist) {
			t.Errorf("pruned media file %s still exists: %v", rel, serr)
		}
	}
	for _, rel := range []string{
		"media/channels/UCfake/vid2.mp4",
		"media/other/vid3.mp4",
	} {
		if _, serr := os.Stat(filepath.Join(dataDir, rel)); serr != nil {
			t.Errorf("kept media file %s missing: %v", rel, serr)
		}
	}
	// The pruned ID stays in the download archive: never downloaded again.
	data, rerr := os.ReadFile(store.ArchivePath())
	if rerr != nil {
		t.Fatalf("read archive file: %v", rerr)
	}
	if !strings.Contains(string(data), "youtube vid1") {
		t.Errorf("pruned video ID missing from download archive: %q", data)
	}
	// The channel count reflects the pruned archive.
	channel, _, cerr := store.LoadChannel("UCfake")
	if cerr != nil {
		t.Fatalf("load channel: %v", cerr)
	}
	if channel == nil || channel.VideoCount != 1 {
		t.Errorf("channel video count = %+v, want 1", channel)
	}

	// A second run must not re-download or re-prune anything.
	second, serr := runner.Run(context.Background())
	if serr != nil {
		t.Fatalf("second run: %v", serr)
	}
	if second.VideosNew != 0 || second.VideosPruned != 0 {
		t.Errorf("second run new/pruned = %d/%d, want 0/0", second.VideosNew, second.VideosPruned)
	}
	if _, statErr := os.Stat(
		filepath.Join(dataDir, "media/channels/UCfake/vid1.mp4"),
	); !errors.Is(
		statErr,
		os.ErrNotExist,
	) {
		t.Errorf("pruned video was re-downloaded: %v", statErr)
	}
}

func TestArchiveMaxChannelsPerRun(t *testing.T) {
	t.Parallel()
	urls := "https://www.youtube.com/@fake\n" +
		"https://www.youtube.com/@fake2\n" +
		"https://www.youtube.com/watch?v=vid3\n"
	cfg, store, _ := setup(t, urls)
	cfg.MaxChannelsPerRun = 1
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("archive run: %v", err)
	}
	if report.Channels != 1 || report.ChannelsDeferred != 1 {
		t.Errorf("channels/deferred = %d/%d, want 1/1", report.Channels, report.ChannelsDeferred)
	}
	if report.OtherURLs != 1 {
		t.Errorf("other urls = %d, want 1 (cap applies to channels only)", report.OtherURLs)
	}
	if report.VideosNew != 3 {
		t.Errorf("videos new = %d, want 3", report.VideosNew)
	}
}

func TestArchivePausesBetweenEntries(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, goodURLs)
	cfg.ChannelDelaySeconds = 7
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	var delays []time.Duration
	runner.SetSleep(func(_ context.Context, d time.Duration) error {
		delays = append(delays, d)
		return nil
	})
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("archive run: %v", err)
	}
	// Two URL entries: exactly one pause of 7 seconds between them.
	if len(delays) != 1 || delays[0] != 7*time.Second {
		t.Errorf("delays = %v, want exactly one 7s pause", delays)
	}
}

func TestMediaSizeBytes(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, goodURLs)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("archive run: %v", err)
	}
	total, err := runner.MediaSizeBytes()
	if err != nil {
		t.Fatalf("media size: %v", err)
	}
	// Three fake mp4 files of 16 bytes each ("fake video vidN\n"); the
	// info.json and png sidecars are not counted.
	const wantBytes = 48
	if total != wantBytes {
		t.Errorf("media size = %d, want %d", total, wantBytes)
	}
}

func TestMediaSizeBytesEmpty(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, goodURLs)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	total, err := runner.MediaSizeBytes()
	if err != nil {
		t.Fatalf("media size: %v", err)
	}
	if total != 0 {
		t.Errorf("media size = %d, want 0 for a missing media dir", total)
	}
}
