package sitegen_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/sitegen"
	"github.com/exiguus/detube/internal/storage"
)

const (
	testAvatarSize = 32
	testCacheMode  = 0o644
	testDirMode    = 0o755
)

func encodeTestPNG(tb testing.TB, width, height int) []byte {
	tb.Helper()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	if err := png.Encode(&buf, img); err != nil {
		tb.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// pngHeaderOnly returns a valid IHDR with no pixel chunks. DecodeConfig can
// read it, while a full Decode fails instead of allocating the declared size.
func pngHeaderOnly(tb testing.TB, width, height int) []byte {
	tb.Helper()
	data := encodeTestPNG(tb, 1, 1)
	binary.BigEndian.PutUint32(data[16:20], uint32(width))
	binary.BigEndian.PutUint32(data[20:24], uint32(height))
	binary.BigEndian.PutUint32(data[29:33], crc32.ChecksumIEEE(data[12:29]))
	return bytes.Clone(data[:33])
}

func writeTestFile(tb testing.TB, path string, data []byte) {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(path), testDirMode); err != nil {
		tb.Fatalf("create parent for %s: %v", path, err)
	}
	if err := os.WriteFile(path, data, testCacheMode); err != nil {
		tb.Fatalf("write %s: %v", path, err)
	}
}

func newAvatarCacheFixture(tb testing.TB, logger *slog.Logger) (string, *sitegen.Generator) {
	tb.Helper()
	root := tb.TempDir()
	store := storage.New(root)
	channel := new(model.Channel)
	channel.Type = model.TypeChannel
	channel.ID = "UCcache"
	channel.Name = "Cache Channel"
	channel.AvatarFile = "media/channels/UCcache/avatar.png"
	if err := store.SaveChannel(channel, ""); err != nil {
		tb.Fatalf("save channel: %v", err)
	}
	source := filepath.Join(root, filepath.FromSlash(channel.AvatarFile))
	writeTestFile(tb, source, encodeTestPNG(tb, testAvatarSize, testAvatarSize))
	generator := sitegen.NewGenerator(store, logger, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    100,
		MaxKeepPerChannel: 0,
	})
	return root, generator
}

func cacheFiles(tb testing.TB, root string) []string {
	tb.Helper()
	matches, err := filepath.Glob(filepath.Join(sitegen.ImageCacheDir(root), "*.webp"))
	if err != nil {
		tb.Fatalf("glob image cache: %v", err)
	}
	return matches
}

func TestProcessImageRejectsOversizedDimensionsBeforeDecode(t *testing.T) {
	t.Parallel()
	side := int(math.Sqrt(float64(sitegen.MaxImagePixels))) + 1
	tests := []struct {
		name   string
		width  int
		height int
	}{
		{name: "width", width: sitegen.MaxImageDimension + 1, height: 1},
		{name: "height", width: 1, height: sitegen.MaxImageDimension + 1},
		{name: "pixels", width: side, height: side},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			data := pngHeaderOnly(t, test.width, test.height)
			processed, converted, err := sitegen.ProcessImage(data)
			if !sitegen.IsImageTooLarge(err) {
				t.Fatalf("error = %v, want image-too-large", err)
			}
			if converted || processed != nil {
				t.Fatalf("oversized image returned converted=%t, %d bytes", converted, len(processed))
			}
		})
	}
}

func TestGenerateSkipsOversizedAvatarAndLogsWarning(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	store := storage.New(root)
	channel := new(model.Channel)
	channel.Type = model.TypeChannel
	channel.ID = "UCbig"
	channel.Name = "Oversized Avatar"
	channel.AvatarFile = "media/channels/UCbig/avatar.png"
	if err := store.SaveChannel(channel, ""); err != nil {
		t.Fatalf("save channel: %v", err)
	}
	source := filepath.Join(root, filepath.FromSlash(channel.AvatarFile))
	writeTestFile(t, source, pngHeaderOnly(t, sitegen.MaxImageDimension+1, 1))
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	generator := sitegen.NewGenerator(store, logger, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    100,
		MaxKeepPerChannel: 0,
	})
	if err := generator.Generate(); err != nil {
		t.Fatalf("generate site: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "site", "avatars", "UCbig.webp")); !os.IsNotExist(err) {
		t.Fatalf("oversized avatar was generated: %v", err)
	}
	page, err := os.ReadFile(filepath.Join(root, "site", "channels", "UCbig.html"))
	if err != nil {
		t.Fatalf("read channel page: %v", err)
	}
	if bytes.Contains(page, []byte("/avatars/")) {
		t.Fatal("channel page links an oversized avatar")
	}
	if !bytes.Contains(logs.Bytes(), []byte("skip oversized image")) {
		t.Fatalf("oversized skip was not logged: %s", logs.Bytes())
	}
}

func TestImageCacheReusesConvertedAvatar(t *testing.T) {
	t.Parallel()
	root, generator := newAvatarCacheFixture(t, nil)
	if err := generator.Generate(); err != nil {
		t.Fatalf("first generate: %v", err)
	}
	files := cacheFiles(t, root)
	if len(files) != 1 {
		t.Fatalf("cache entries = %d, want 1", len(files))
	}
	original, readErr := os.ReadFile(files[0])
	if readErr != nil {
		t.Fatalf("read cache: %v", readErr)
	}
	stamp := time.Unix(123456789, 0)
	if err := os.Chtimes(files[0], stamp, stamp); err != nil {
		t.Fatalf("set cache time: %v", err)
	}
	if err := generator.Generate(); err != nil {
		t.Fatalf("second generate: %v", err)
	}
	info, err := os.Stat(files[0])
	if err != nil {
		t.Fatalf("stat cache: %v", err)
	}
	if !info.ModTime().Equal(stamp) {
		t.Fatalf("cache entry was rewritten: modtime = %s", info.ModTime())
	}
	reused, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatalf("read reused cache: %v", err)
	}
	if !bytes.Equal(reused, original) {
		t.Fatal("cache content changed on a hit")
	}
}

func TestImageCacheRepairsCorruptEntry(t *testing.T) {
	t.Parallel()
	root, generator := newAvatarCacheFixture(t, nil)
	if err := generator.Generate(); err != nil {
		t.Fatalf("first generate: %v", err)
	}
	files := cacheFiles(t, root)
	if len(files) != 1 {
		t.Fatalf("cache entries = %d, want 1", len(files))
	}
	original, readErr := os.ReadFile(files[0])
	if readErr != nil {
		t.Fatalf("read cache: %v", readErr)
	}
	writeTestFile(t, files[0], []byte("corrupt cache"))
	if err := generator.Generate(); err != nil {
		t.Fatalf("second generate: %v", err)
	}
	repaired, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatalf("read repaired cache: %v", err)
	}
	if !bytes.Equal(repaired, original) {
		t.Fatal("corrupt cache entry was not rebuilt deterministically")
	}
}

func TestImageCacheFailureDoesNotBlockGeneration(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	root, generator := newAvatarCacheFixture(t, logger)
	writeTestFile(t, filepath.Join(root, ".cache"), []byte("not a directory"))
	if err := generator.Generate(); err != nil {
		t.Fatalf("generate with unavailable cache: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "site", "avatars", "UCcache.webp")); err != nil {
		t.Fatalf("avatar missing after cache failure: %v", err)
	}
	if !bytes.Contains(logs.Bytes(), []byte("write image cache")) {
		t.Fatalf("cache failure was not logged: %s", logs.Bytes())
	}
}

func TestImageCacheEvictsOldestEntries(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	generator := sitegen.NewGenerator(storage.New(root), nil, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    100,
		MaxKeepPerChannel: 0,
	})
	dir := sitegen.ImageCacheDir(root)
	if err := os.MkdirAll(dir, testDirMode); err != nil {
		t.Fatalf("create cache: %v", err)
	}
	total := sitegen.ImageCacheMaxEntries + 2
	for index := range total {
		path := filepath.Join(dir, fmt.Sprintf("%03d.webp", index))
		writeTestFile(t, path, []byte("cached"))
		stamp := time.Unix(int64(index+1), 0)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatalf("set cache time: %v", err)
		}
	}
	generator.PruneImageCache()
	files := cacheFiles(t, root)
	if len(files) != sitegen.ImageCacheMaxEntries {
		t.Fatalf("cache entries = %d, want %d", len(files), sitegen.ImageCacheMaxEntries)
	}
	for _, name := range []string{"000.webp", "001.webp"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("oldest entry %s remains: %v", name, err)
		}
	}
}

func BenchmarkProcessImage(b *testing.B) {
	data := encodeTestPNG(b, 1280, 720)
	converted, ok, err := sitegen.ProcessImage(data)
	if err != nil || !ok || len(converted) == 0 {
		b.Fatalf("warm-up conversion failed: converted=%t, err=%v", ok, err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_, _, _ = sitegen.ProcessImage(data)
	}
}

func BenchmarkImageCacheHit(b *testing.B) {
	root := b.TempDir()
	store := storage.New(root)
	const sourceFile = "media/channels/UCbench/avatar.png"
	writeTestFile(b, filepath.Join(root, filepath.FromSlash(sourceFile)), encodeTestPNG(b, 128, 128))
	generator := sitegen.NewGenerator(store, nil, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    100,
		MaxKeepPerChannel: 0,
	})
	buildDir := filepath.Join(root, "candidate")
	if err := os.MkdirAll(buildDir, testDirMode); err != nil {
		b.Fatalf("create candidate: %v", err)
	}
	if _, err := sitegen.WriteImage(generator, buildDir, sourceFile, "avatars", "UCbench", 256); err != nil {
		b.Fatalf("warm cache: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := sitegen.WriteImage(generator, buildDir, sourceFile, "avatars", "UCbench", 256); err != nil {
			b.Fatalf("cache hit: %v", err)
		}
	}
}
