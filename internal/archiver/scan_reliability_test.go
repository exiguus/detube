package archiver_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/archiver"
	"github.com/exiguus/detube/internal/model"
)

func scanVideo(id, section, channelID, mediaFile string) *model.Video {
	return &model.Video{
		Type: model.TypeVideo, ID: id, Title: id, Section: section,
		ChannelID: channelID, Channel: "Channel", UploadDate: "2026-12-20", Duration: 61,
		WebpageURL: "", MediaFile: mediaFile, ThumbnailFile: "", DownloadedAt: "2026-12-31T12:00:00Z",
	}
}

func writeScanFixture(t *testing.T, dir, videoID, channelID string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create scan directory: %v", err)
	}
	info := fmt.Sprintf(`{"id":%q,"title":%q,"channel":"Channel","channel_id":%q,`+
		`"upload_date":"20261220","duration":61,"description":"Description","_type":"video"}`,
		videoID, videoID, channelID)
	if err := os.WriteFile(filepath.Join(dir, videoID+".info.json"), []byte(info), 0o644); err != nil {
		t.Fatalf("write info.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, videoID+".mp4"), []byte("media"), 0o644); err != nil {
		t.Fatalf("write media: %v", err)
	}
}

func writeMediaFixture(t *testing.T, files map[string][]string) {
	t.Helper()
	for dir, names := range files {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("create media directory: %v", err)
		}
		for _, name := range names {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
				t.Fatalf("write %s: %v", name, err)
			}
		}
	}
}

func TestScanDirPreservesFirstArchiveSection(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, "")
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	otherDir := filepath.Join(dataDir, "media", "other")
	channelDir := filepath.Join(dataDir, "media", "channels", "UCfake")
	writeScanFixture(t, otherDir, "shared", "UCfake")
	writeScanFixture(t, channelDir, "shared", "UCfake")
	if err := runner.ScanDir(context.Background(), otherDir, model.SectionOther); err != nil {
		t.Fatalf("scan other section: %v", err)
	}
	first, _, err := store.LoadVideo("shared")
	if err != nil {
		t.Fatalf("load first video: %v", err)
	}
	if scanErr := runner.ScanDir(context.Background(), channelDir, model.SectionChannel); scanErr != nil {
		t.Fatalf("scan channel section: %v", scanErr)
	}
	second, _, err := store.LoadVideo("shared")
	if err != nil {
		t.Fatalf("load second video: %v", err)
	}
	if first == nil || second == nil {
		t.Fatal("shared video metadata missing")
	}
	if second.Section != model.SectionOther {
		t.Fatalf("section changed to %q, want first section %q", second.Section, model.SectionOther)
	}
	if second.DownloadedAt != first.DownloadedAt {
		t.Fatalf("download timestamp changed from %q to %q", first.DownloadedAt, second.DownloadedAt)
	}
}

func TestScanDirSupportsDottedIDsAndSkipsSidecars(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, "")
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	dir := filepath.Join(dataDir, "media", "other")
	const videoID = "vid.with.dot"
	writeScanFixture(t, dir, videoID, "UCfake")
	for _, suffix := range []string{".en.vtt", ".description"} {
		if err := os.WriteFile(filepath.Join(dir, videoID+suffix), []byte("sidecar"), 0o644); err != nil {
			t.Fatalf("write sidecar: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.info.json"), []byte("{"), 0o644); err != nil {
		t.Fatalf("write corrupt info.json: %v", err)
	}
	if err := runner.ScanDir(context.Background(), dir, model.SectionOther); err != nil {
		t.Fatalf("scan directory: %v", err)
	}
	video, _, err := store.LoadVideo(videoID)
	if err != nil {
		t.Fatalf("load dotted video: %v", err)
	}
	if video == nil || video.MediaFile != "media/other/vid.with.dot.mp4" {
		t.Fatalf("dotted video metadata = %+v", video)
	}
	videos, err := store.ListVideos()
	if err != nil {
		t.Fatalf("list videos: %v", err)
	}
	if len(videos) != 1 {
		t.Fatalf("sidecars or corrupt info.json created metadata: %d videos", len(videos))
	}
}

func TestDeleteVideoMatchesScannerAndLongestID(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, "")
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	short := scanVideo("vid", model.SectionChannel, "UCfake", "media/channels/UCfake/vid.mp4")
	dotted := scanVideo(
		"vid.info", model.SectionChannel, "UCfake", "media/channels/UCfake/vid.info.mp4",
	)
	if err := store.SaveVideo(short, ""); err != nil {
		t.Fatalf("save short metadata: %v", err)
	}
	if err := store.SaveVideo(dotted, ""); err != nil {
		t.Fatalf("save dotted metadata: %v", err)
	}
	dir := filepath.Join(dataDir, "media", "channels", "UCfake")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create media directory: %v", err)
	}
	shortFiles := []string{"vid.mp4", "vid.info.json", "vid.en.vtt", "vid.description"}
	dottedFiles := []string{
		"vid.info.mp4", "vid.info.info.json", "vid.info.en.vtt", "vid.info.description",
	}
	for _, name := range append(shortFiles, dottedFiles...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	allIDs := []string{short.ID, dotted.ID}
	if err := runner.DeleteVideo(short, allIDs); err != nil {
		t.Fatalf("delete short video: %v", err)
	}
	for _, name := range shortFiles {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("short file %s was not deleted: %v", name, err)
		}
	}
	for _, name := range dottedFiles {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("dotted file %s was deleted with short ID: %v", name, err)
		}
	}
	if err := runner.DeleteVideo(dotted, allIDs); err != nil {
		t.Fatalf("delete dotted video: %v", err)
	}
	for _, name := range dottedFiles {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("dotted file %s was not deleted: %v", name, err)
		}
	}
}

func TestPruneIgnoresOtherSectionIDsInChannelOwnership(t *testing.T) {
	t.Parallel()
	cfg, store, dataDir := setup(t, "")
	cfg.MaxKeepPerChannel = 1
	oldest := scanVideo("vid", model.SectionChannel, "UCfake", "media/channels/UCfake/vid.mp4")
	oldest.UploadDate = "2026-12-01"
	kept := scanVideo("keep", model.SectionChannel, "UCfake", "media/channels/UCfake/keep.mp4")
	kept.UploadDate = "2026-12-31"
	other := scanVideo("vid.info", model.SectionOther, "", "media/other/vid.info.mp4")
	for _, video := range []*model.Video{oldest, kept, other} {
		if err := store.SaveVideo(video, ""); err != nil {
			t.Fatalf("save %s metadata: %v", video.ID, err)
		}
	}
	channelDir := filepath.Join(dataDir, "media", "channels", "UCfake")
	otherDir := filepath.Join(dataDir, "media", "other")
	files := map[string][]string{
		channelDir: {"vid.mp4", "vid.info.json", "vid.info.vtt", "keep.mp4", "keep.info.json"},
		otherDir:   {"vid.info.mp4", "vid.info.info.json"},
	}
	writeMediaFixture(t, files)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("archive run: %v", err)
	}
	if report.VideosPruned != 1 {
		t.Fatalf("pruned = %d, want 1", report.VideosPruned)
	}
	for _, name := range []string{"vid.mp4", "vid.info.json", "vid.info.vtt"} {
		if _, statErr := os.Stat(filepath.Join(channelDir, name)); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("pruned channel file %s remains: %v", name, statErr)
		}
	}
	for _, path := range []string{
		filepath.Join(channelDir, "keep.mp4"),
		filepath.Join(channelDir, "keep.info.json"),
		filepath.Join(otherDir, "vid.info.mp4"),
		filepath.Join(otherDir, "vid.info.info.json"),
	} {
		if _, statErr := os.Stat(path); statErr != nil {
			t.Errorf("unrelated file %s was removed: %v", path, statErr)
		}
	}
	loaded, _, loadErr := store.LoadVideo(other.ID)
	if loadErr != nil || loaded == nil || loaded.Section != model.SectionOther {
		t.Fatalf("other-section metadata = %+v, %v", loaded, loadErr)
	}
}

func TestArchiveIdempotentDoesNotRewriteUnchangedMetadata(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, goodURLs)
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("first run: %v", err)
	}
	path := store.VideoPath("vid1")
	oldTime := time.Unix(123456789, 0)
	if err := os.Chtimes(path, oldTime, oldTime); err != nil {
		t.Fatalf("set metadata time: %v", err)
	}
	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("second run: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat metadata: %v", err)
	}
	if !info.ModTime().Equal(oldTime) {
		t.Fatalf("unchanged metadata was rewritten: modtime = %s, want %s", info.ModTime(), oldTime)
	}
}

func BenchmarkVideoOwnsFileLargeArchive(b *testing.B) {
	const idCount = 10_000
	ids := make([]string, idCount)
	for index := range ids {
		ids[index] = fmt.Sprintf("video-%05d-with.dot", index)
	}
	set := archiver.NewVideoIDSet(ids)
	videoID := ids[len(ids)-1]
	name := videoID + ".en.vtt"
	b.ReportAllocs()
	for b.Loop() {
		if !archiver.VideoOwnsFile(name, videoID, set) {
			b.Fatal("longest known ID did not own its subtitle sidecar")
		}
	}
}
