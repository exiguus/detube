package urls_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/urls"
)

func TestAppendYouTubeCapDeduplicateAndRepeat(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "urls.txt")
	original := "# keep this comment\n\nhttps://www.youtube.com/@existing\nnot a url\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	candidates := []string{"https://www.youtube.com/@existing/videos"}
	for index := 1; index <= 12; index++ {
		candidates = append(candidates, fmt.Sprintf("https://www.youtube.com/@new%02d", index))
	}
	candidates = append(candidates,
		"https://www.youtube.com/@new01",
		"https://vimeo.com/123",
		"not a url",
	)
	result, err := urls.AppendYouTube(path, candidates, 10)
	if err != nil {
		t.Fatalf("first append: %v", err)
	}
	assertAppendResult(t, result, 10, 2, 2)
	firstContent := readAppendFile(t, path)
	if !strings.HasPrefix(string(firstContent), original) {
		t.Error("existing comments, lines and invalid input were not preserved")
	}
	assertURLRange(t, firstContent, 1, 10, true)
	assertURLRange(t, firstContent, 11, 12, false)
	info, statErr := os.Stat(path)
	if statErr != nil {
		t.Fatalf("stat appended file: %v", statErr)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %o, want preserved 600", info.Mode().Perm())
	}

	second, err := urls.AppendYouTube(path, candidates, 10)
	if err != nil {
		t.Fatalf("second append: %v", err)
	}
	assertAppendResult(t, second, 2, 0, 2)
	secondContent := readAppendFile(t, path)
	assertURLRange(t, secondContent, 11, 12, true)
	third, err := urls.AppendYouTube(path, candidates, 10)
	if err != nil {
		t.Fatalf("third append: %v", err)
	}
	if third.Added != 0 || third.Deferred != 0 {
		t.Fatalf("third result = %+v, want no additions", third)
	}
	if thirdContent := readAppendFile(t, path); !bytes.Equal(secondContent, thirdContent) {
		t.Error("a no-op import rewrote the URL file")
	}
}

func TestAppendYouTubeCreatesMissingFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "nested", "urls.txt")
	result, err := urls.AppendYouTube(path, []string{
		"youtube.com/@newchannel",
		"https://example.com/not-youtube",
	}, 10)
	if err != nil {
		t.Fatalf("append to missing file: %v", err)
	}
	if result.Added != 1 || result.Skipped != 1 {
		t.Fatalf("result = %+v, want added=1 skipped=1", result)
	}
	content := readAppendFile(t, path)
	if string(content) != "https://www.youtube.com/@newchannel\n" {
		t.Errorf("created content = %q", content)
	}
}

func TestAppendYouTubeCanonicalizesDuplicates(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		existing  string
		candidate string
	}{
		{
			name:      "host scheme and handle case",
			existing:  "https://youtube.com/@Foo",
			candidate: "http://m.youtube.com/@foo/videos?feature=shared",
		},
		{
			name:      "watch tracking",
			existing:  "https://www.youtube.com/watch?v=abc",
			candidate: "https://www.youtube.com/watch?v=abc&feature=shared",
		},
		{
			name:      "short link and watch",
			existing:  "https://youtu.be/abc?si=tracker",
			candidate: "https://www.youtube.com/watch?v=abc&utm_source=share",
		},
		{
			name:      "shorts and short link",
			existing:  "https://www.youtube.com/shorts/abc?feature=shared",
			candidate: "https://youtu.be/abc?si=tracker",
		},
		{
			name:      "playlist tracking",
			existing:  "https://www.youtube.com/playlist?list=PL1",
			candidate: "https://youtube.com/playlist?list=PL1&utm_source=share",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "urls.txt")
			original := test.existing + "\n"
			if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
				t.Fatalf("write fixture: %v", err)
			}
			result, err := urls.AppendYouTube(path, []string{test.candidate}, 10)
			if err != nil {
				t.Fatalf("append duplicate: %v", err)
			}
			if result.Added != 0 || result.Deferred != 0 {
				t.Fatalf("duplicate result = %+v, want no addition", result)
			}
			if content := readAppendFile(t, path); string(content) != original {
				t.Errorf("duplicate rewrote file: %q", content)
			}
		})
	}
}

func TestAppendYouTubeCleansNewURLs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "channel",
			raw:  "http://m.youtube.com/@Foo?feature=shared#about",
			want: "https://www.youtube.com/@foo\n",
		},
		{
			name: "short link keeps start time",
			raw:  "https://youtu.be/abc?si=tracker&t=10",
			want: "https://youtu.be/abc?t=10\n",
		},
		{
			name: "watch keeps playlist and start time",
			raw:  "https://www.youtube.com/watch?v=abc&feature=shared&list=PL1&t=10",
			want: "https://www.youtube.com/watch?list=PL1&t=10&v=abc\n",
		},
		{
			name: "playlist drops meaningless start time",
			raw:  "https://www.youtube.com/playlist?list=PL1&t=10&utm_source=share",
			want: "https://www.youtube.com/playlist?list=PL1\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "urls.txt")
			result, err := urls.AppendYouTube(path, []string{test.raw}, 10)
			if err != nil {
				t.Fatalf("append clean URL: %v", err)
			}
			if result.Added != 1 {
				t.Fatalf("result = %+v, want one addition", result)
			}
			if content := readAppendFile(t, path); string(content) != test.want {
				t.Errorf("content = %q, want %q", content, test.want)
			}
		})
	}
}

func TestAppendYouTubePreservesPlaylistContexts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		existing  string
		candidate string
		addition  string
		wantAdded int
	}{
		{
			name:      "standalone video and playlist context differ",
			existing:  "https://www.youtube.com/watch?v=abc",
			candidate: "https://www.youtube.com/watch?v=abc&list=PL1",
			addition:  "https://www.youtube.com/watch?list=PL1&v=abc\n",
			wantAdded: 1,
		},
		{
			name:      "different playlist IDs differ",
			existing:  "https://www.youtube.com/watch?v=abc&list=PL1",
			candidate: "https://www.youtube.com/watch?v=abc&list=PL2",
			addition:  "https://www.youtube.com/watch?list=PL2&v=abc\n",
			wantAdded: 1,
		},
		{
			name:      "same video and playlist deduplicates across forms",
			existing:  "https://youtu.be/abc?list=PL1",
			candidate: "https://www.youtube.com/watch?v=abc&list=PL1&feature=shared",
			addition:  "",
			wantAdded: 0,
		},
		{
			name:      "playlist page start time is ignored",
			existing:  "https://www.youtube.com/playlist?list=PL1",
			candidate: "https://www.youtube.com/playlist?list=PL1&t=10",
			addition:  "",
			wantAdded: 0,
		},
		{
			name:      "playlist page and video context remain distinct",
			existing:  "https://www.youtube.com/playlist?list=PL1",
			candidate: "https://www.youtube.com/watch?v=abc&list=PL1",
			addition:  "https://www.youtube.com/watch?list=PL1&v=abc\n",
			wantAdded: 1,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "urls.txt")
			original := test.existing + "\n"
			if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
				t.Fatalf("write fixture: %v", err)
			}
			result, err := urls.AppendYouTube(path, []string{test.candidate}, 10)
			if err != nil {
				t.Fatalf("append playlist context: %v", err)
			}
			assertAppendResult(t, result, test.wantAdded, 0, 0)
			wantContent := original + test.addition
			if content := readAppendFile(t, path); string(content) != wantContent {
				t.Errorf("content = %q, want %q", content, wantContent)
			}
		})
	}
}

func TestAppendYouTubeCountsDistinctSkippedCandidates(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "urls.txt")
	result, err := urls.AppendYouTube(path, []string{
		"not a url",
		" not a url ",
		"https://vimeo.com/1",
		"https://vimeo.com/1",
	}, 10)
	if err != nil {
		t.Fatalf("append invalid candidates: %v", err)
	}
	assertAppendResult(t, result, 0, 0, 2)
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("invalid candidates created a file: %v", statErr)
	}
}

func TestAppendYouTubeRejectsNonPositiveLimit(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "urls.txt")
	if _, err := urls.AppendYouTube(path, nil, 0); err == nil {
		t.Fatal("zero import limit accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("invalid limit created a file: %v", err)
	}
}

func TestIsYouTube(t *testing.T) {
	t.Parallel()
	tests := []struct {
		raw  string
		want bool
	}{
		{raw: "https://www.youtube.com/@fake", want: true},
		{raw: "youtube.com/@fake", want: true},
		{raw: "https://youtu.be/abc", want: true},
		{raw: "https://m.youtube.com/watch?v=abc", want: true},
		{raw: "https://youtube.com.evil.example/@fake", want: false},
		{raw: "https://evil-youtube.com/@fake", want: false},
		{raw: "ftp://www.youtube.com/@fake", want: false},
		{raw: "https://user:secret@www.youtube.com/@fake", want: false},
		{raw: "https://example.com/@fake", want: false},
	}
	for _, test := range tests {
		if got := urls.IsYouTube(test.raw); got != test.want {
			t.Errorf("IsYouTube(%q) = %t, want %t", test.raw, got, test.want)
		}
	}
}

func assertAppendResult(t *testing.T, result urls.AppendResult, added, deferred, skipped int) {
	t.Helper()
	if result.Added != added || result.Deferred != deferred || result.Skipped != skipped {
		t.Fatalf("result = %+v, want added=%d deferred=%d skipped=%d", result, added, deferred, skipped)
	}
}

func assertURLRange(t *testing.T, content []byte, first, last int, wantPresent bool) {
	t.Helper()
	for index := first; index <= last; index++ {
		present := strings.Contains(string(content), fmt.Sprintf("@new%02d", index))
		if present != wantPresent {
			t.Errorf("URL %d presence = %t, want %t", index, present, wantPresent)
		}
	}
}

func readAppendFile(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read URL file: %v", err)
	}
	return content
}
