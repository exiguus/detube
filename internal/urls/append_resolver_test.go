package urls_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/urls"
)

func TestAppendResolverConvertsVerifiedPlaylist(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "urls.txt")
	var gotURL string
	resolver := func(_ context.Context, entry urls.Entry) (urls.Entry, bool, error) {
		gotURL = entry.URL
		replacement, err := urls.Classify("https://www.youtube.com/channel/UCone")
		return replacement, true, err
	}
	result, err := urls.AppendYouTubeWithResolver(
		context.Background(), path,
		[]string{"https://youtube.com/playlist?list=PL1&utm_source=share"}, 10, resolver,
	)
	if err != nil {
		t.Fatalf("append resolved playlist: %v", err)
	}
	if result.Added != 1 || result.Resolved != 1 || result.Unresolved != 0 {
		t.Fatalf("result = %+v", result)
	}
	if gotURL != "https://www.youtube.com/playlist?list=PL1" {
		t.Errorf("resolver URL = %q", gotURL)
	}
	if content := readAppendFile(t, path); string(content) != "https://www.youtube.com/channel/UCone\n" {
		t.Errorf("content = %q", content)
	}
}

func TestAppendResolverKeepsUnresolvedPlaylist(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		resolver urls.EntryResolver
	}{
		{
			name: "ambiguous metadata",
			resolver: func(_ context.Context, entry urls.Entry) (urls.Entry, bool, error) {
				return entry, false, nil
			},
		},
		{
			name: "lookup failure",
			resolver: func(_ context.Context, entry urls.Entry) (urls.Entry, bool, error) {
				return entry, false, errors.New("metadata unavailable")
			},
		},
		{
			name: "invalid replacement",
			resolver: func(_ context.Context, entry urls.Entry) (urls.Entry, bool, error) {
				replacement, err := urls.Classify("https://example.com/not-youtube")
				return replacement, true, err
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "urls.txt")
			result, err := urls.AppendYouTubeWithResolver(
				context.Background(), path, []string{"https://www.youtube.com/playlist?list=PL1"}, 10, test.resolver,
			)
			if err != nil {
				t.Fatalf("append unresolved playlist: %v", err)
			}
			if result.Added != 1 || result.Resolved != 0 || result.Unresolved != 1 {
				t.Fatalf("result = %+v", result)
			}
			if content := readAppendFile(t, path); string(content) != "https://www.youtube.com/playlist?list=PL1\n" {
				t.Errorf("content = %q", content)
			}
		})
	}
}

func TestAppendResolverDeduplicatesSourceAndChannel(t *testing.T) {
	t.Parallel()
	t.Run("existing source skips lookup", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "urls.txt")
		original := "https://www.youtube.com/playlist?list=PL1\n"
		if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
			t.Fatalf("write fixture: %v", err)
		}
		calls := 0
		resolver := func(_ context.Context, entry urls.Entry) (urls.Entry, bool, error) {
			calls++
			return entry, false, nil
		}
		result, err := urls.AppendYouTubeWithResolver(
			context.Background(), path, []string{"https://www.youtube.com/playlist?list=PL1"}, 10, resolver,
		)
		if err != nil {
			t.Fatalf("append duplicate: %v", err)
		}
		if calls != 0 || result.Added != 0 || result.Resolved != 0 {
			t.Errorf("calls = %d, result = %+v", calls, result)
		}
		if content := readAppendFile(t, path); string(content) != original {
			t.Errorf("duplicate rewrote file: %q", content)
		}
	})

	t.Run("resolved channel deduplicates batch", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "urls.txt")
		resolver := func(_ context.Context, entry urls.Entry) (urls.Entry, bool, error) {
			replacement, err := urls.Classify("https://www.youtube.com/channel/UCone")
			return replacement, true, err
		}
		result, err := urls.AppendYouTubeWithResolver(
			context.Background(), path,
			[]string{
				"https://www.youtube.com/playlist?list=PL1",
				"https://www.youtube.com/playlist?list=PL2",
			}, 10, resolver,
		)
		if err != nil {
			t.Fatalf("append resolved duplicates: %v", err)
		}
		if result.Added != 1 || result.Resolved != 1 {
			t.Fatalf("result = %+v", result)
		}
		content := readAppendFile(t, path)
		if strings.Count(string(content), "https://www.youtube.com/channel/UCone") != 1 {
			t.Errorf("content = %q", content)
		}
	})
}

func TestAppendResolverCapSkipsDeferredLookup(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "urls.txt")
	calls := 0
	resolver := func(_ context.Context, entry urls.Entry) (urls.Entry, bool, error) {
		calls++
		return entry, false, nil
	}
	result, err := urls.AppendYouTubeWithResolver(
		context.Background(), path,
		[]string{"https://www.youtube.com/@first", "https://www.youtube.com/playlist?list=PL1"}, 1, resolver,
	)
	if err != nil {
		t.Fatalf("append capped candidates: %v", err)
	}
	if calls != 0 || result.Added != 1 || result.Deferred != 1 {
		t.Errorf("calls = %d, result = %+v", calls, result)
	}
}

func TestAppendResolverIgnoresVideoPlaylistContext(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "urls.txt")
	calls := 0
	resolver := func(_ context.Context, entry urls.Entry) (urls.Entry, bool, error) {
		calls++
		return entry, false, nil
	}
	result, err := urls.AppendYouTubeWithResolver(
		context.Background(), path,
		[]string{"https://www.youtube.com/watch?v=abc&list=PL1"}, 10, resolver,
	)
	if err != nil {
		t.Fatalf("append video with playlist context: %v", err)
	}
	if calls != 0 || result.Added != 1 || result.Unresolved != 0 {
		t.Errorf("calls = %d, result = %+v", calls, result)
	}
	want := "https://www.youtube.com/watch?list=PL1&v=abc\n"
	if content := readAppendFile(t, path); string(content) != want {
		t.Errorf("content = %q, want %q", content, want)
	}
}

func TestAppendResolverDefersPlaylist(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "urls.txt")
	resolver := func(_ context.Context, entry urls.Entry) (urls.Entry, bool, error) {
		return entry, false, urls.ErrResolutionDeferred
	}
	result, err := urls.AppendYouTubeWithResolver(
		context.Background(), path, []string{"https://www.youtube.com/playlist?list=PL1"}, 10, resolver,
	)
	if err != nil {
		t.Fatalf("defer playlist resolution: %v", err)
	}
	if result.Added != 0 || result.Deferred != 1 || result.Unresolved != 0 {
		t.Errorf("result = %+v", result)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("deferred append created URL file: %v", statErr)
	}
}

func TestAppendResolverPreCanceledNonPlaylist(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "urls.txt")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := urls.AppendYouTubeWithResolver(
		ctx, path, []string{"https://www.youtube.com/@channel"}, 10, nil,
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error = %v", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("canceled append created URL file: %v", statErr)
	}
}

func TestAppendResolverCancellationAfterSuccessfulLookup(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "urls.txt")
	ctx, cancel := context.WithCancel(context.Background())
	resolver := func(_ context.Context, _ urls.Entry) (urls.Entry, bool, error) {
		replacement, err := urls.Classify("https://www.youtube.com/channel/UCone")
		cancel()
		return replacement, true, err
	}
	_, err := urls.AppendYouTubeWithResolver(
		ctx, path, []string{"https://www.youtube.com/playlist?list=PL1"}, 10, resolver,
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error = %v", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("canceled append created URL file: %v", statErr)
	}
}

func TestAppendResolverCancellation(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "urls.txt")
	ctx, cancel := context.WithCancel(context.Background())
	resolver := func(_ context.Context, entry urls.Entry) (urls.Entry, bool, error) {
		cancel()
		return entry, false, context.Canceled
	}
	_, err := urls.AppendYouTubeWithResolver(
		ctx, path, []string{"https://www.youtube.com/playlist?list=PL1"}, 10, resolver,
	)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error = %v", err)
	}
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("canceled append created URL file: %v", statErr)
	}
}
