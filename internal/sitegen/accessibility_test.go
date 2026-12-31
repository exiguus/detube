package sitegen_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/exiguus/detube/internal/sitegen"
	"github.com/exiguus/detube/internal/storage"
)

func TestGeneratedAccessibilityLandmarks(t *testing.T) {
	t.Parallel()
	root := generateAccessibilityFixture(t)
	files := listFiles(t, filepath.Join(root, "site"))
	pageCount := 0
	for name, path := range files {
		if filepath.Ext(name) != ".html" {
			continue
		}
		pageCount++
		page, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		requirePageContains(t, page, `<a class="skip-link" href="#content">Skip to content</a>`)
		requirePageContains(t, page, `<main id="content" tabindex="-1">`)
		requirePageContains(t, page, `<nav aria-label="Primary">`)
		if got := bytes.Count(page, []byte("<main")); got != 1 {
			t.Errorf("%s has %d main landmarks, want 1", name, got)
		}
	}
	if pageCount == 0 {
		t.Fatal("no generated HTML pages found")
	}
}

func TestGeneratedAccessibilityNamesAndTables(t *testing.T) {
	t.Parallel()
	root := generateAccessibilityFixture(t)
	index := readGeneratedPage(t, root, "index.html")
	requirePageContains(t, index, `alt="First Video"`)
	requirePageContains(t, index, `loading="lazy" decoding="async"`)
	requirePageContains(t, index, `aria-label="Original channel: Fake Channel"`)

	video := readGeneratedPage(t, root, "videos/vid1.html")
	requirePageContains(t, video, `aria-label="First Video"`)
	requirePageContains(t, video, `<nav class="video-nav" aria-label="Channel video navigation">`)
	requirePageContains(t, video, "<tbody>")
	requirePageContains(t, video, `<th scope="row">Channel</th>`)

	stats := readGeneratedPage(t, root, "stats/index.html")
	requirePageContains(t, stats, `<th scope="col">Channel</th>`)
}

func generateAccessibilityFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	copyDir(t, "testdata/data", root)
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
