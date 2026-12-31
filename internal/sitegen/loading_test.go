package sitegen_test

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/exiguus/detube/internal/sitegen"
	"github.com/exiguus/detube/internal/storage"
)

const (
	loadingThumbWidth  = 32
	loadingThumbHeight = 18
	loadingVideoWidth  = 1920
	loadingVideoHeight = 1080
)

func TestPlayerPreloadContexts(t *testing.T) {
	t.Parallel()
	root := generateStatsFixture(t)
	index := readGeneratedPage(t, root, "index.html")
	channel := readGeneratedPage(t, root, "channels/UCfake.html")
	video := readGeneratedPage(t, root, "videos/vid05.html")
	requirePageContains(t, index, `preload="none"`)
	requirePageContains(t, channel, `preload="none"`)
	requirePageContains(t, video, `preload="metadata"`)
}

func TestLoadingDimensionsAndPoster(t *testing.T) {
	t.Parallel()
	root := generateLoadingFixture(t)
	index := readGeneratedPage(t, root, "index.html")
	requirePageContains(t, index, `width="32" height="18"`)
	requirePageContains(t, index, `loading="lazy" decoding="async"`)

	video := readGeneratedPage(t, root, "videos/vid1.html")
	requirePageContains(t, video, `preload="metadata"`)
	requirePageContains(t, video, `width="1920" height="1080"`)
	requirePageContains(t, video, `poster="/thumbs/vid1.webp"`)
}

func generateLoadingFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	copyDir(t, "testdata/data", root)
	writeLoadingPNG(t, filepath.Join(root, "media", "channels", "UCfake", "vid1.png"))
	info := []byte(fmt.Sprintf(
		`{"id":"vid1","_type":"video","width":%d,"height":%d}`,
		loadingVideoWidth,
		loadingVideoHeight,
	))
	infoPath := filepath.Join(root, "media", "channels", "UCfake", "vid1.info.json")
	if err := os.WriteFile(infoPath, info, 0o644); err != nil {
		t.Fatalf("write info json: %v", err)
	}
	store := storage.New(root)
	generator := sitegen.NewGeneratorWithClock(store, nil, goldenClock, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    100,
		MaxKeepPerChannel: 25,
	})
	if err := generator.Generate(); err != nil {
		t.Fatalf("generate site: %v", err)
	}
	return root
}

func writeLoadingPNG(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, loadingThumbWidth, loadingThumbHeight))
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write png: %v", err)
	}
}
