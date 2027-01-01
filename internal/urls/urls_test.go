package urls_test

import (
	"testing"

	"github.com/exiguus/detube/internal/urls"
)

func TestClassify(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		raw      string
		wantKind string
		wantArch string
		wantErr  bool
	}{
		{
			name:     "handle",
			raw:      "https://www.youtube.com/@fake",
			wantKind: urls.KindChannel,
			wantArch: "https://www.youtube.com/@fake/videos",
			wantErr:  false,
		},
		{
			name:     "handle videos tab",
			raw:      "https://www.youtube.com/@fake/videos",
			wantKind: urls.KindChannel,
			wantArch: "https://www.youtube.com/@fake/videos",
			wantErr:  false,
		},
		{
			name:     "handle shorts tab kept",
			raw:      "https://www.youtube.com/@fake/shorts",
			wantKind: urls.KindChannel,
			wantArch: "https://www.youtube.com/@fake/shorts",
			wantErr:  false,
		},
		{
			name:     "handle trailing slash",
			raw:      "https://www.youtube.com/@fake/",
			wantKind: urls.KindChannel,
			wantArch: "https://www.youtube.com/@fake/videos",
			wantErr:  false,
		},
		{
			name:     "channel id",
			raw:      "https://www.youtube.com/channel/UCabc123",
			wantKind: urls.KindChannel,
			wantArch: "https://www.youtube.com/channel/UCabc123/videos",
			wantErr:  false,
		},
		{
			name:     "c name",
			raw:      "https://www.youtube.com/c/fake",
			wantKind: urls.KindChannel,
			wantArch: "https://www.youtube.com/c/fake/videos",
			wantErr:  false,
		},
		{
			name:     "user name",
			raw:      "https://www.youtube.com/user/fake",
			wantKind: urls.KindChannel,
			wantArch: "https://www.youtube.com/user/fake/videos",
			wantErr:  false,
		},
		{
			name:     "no scheme",
			raw:      "youtube.com/@fake",
			wantKind: urls.KindChannel,
			wantArch: "https://youtube.com/@fake/videos",
			wantErr:  false,
		},
		{
			name:     "mobile host",
			raw:      "https://m.youtube.com/@fake",
			wantKind: urls.KindChannel,
			wantArch: "https://m.youtube.com/@fake/videos",
			wantErr:  false,
		},
		{
			name:     "watch url",
			raw:      "https://www.youtube.com/watch?v=abc",
			wantKind: urls.KindOther,
			wantArch: "https://www.youtube.com/watch?v=abc",
			wantErr:  false,
		},
		{
			name:     "youtu.be",
			raw:      "https://youtu.be/abc",
			wantKind: urls.KindOther,
			wantArch: "https://youtu.be/abc",
			wantErr:  false,
		},
		{
			name:     "playlist",
			raw:      "https://www.youtube.com/playlist?list=PLabc",
			wantKind: urls.KindOther,
			wantArch: "https://www.youtube.com/playlist?list=PLabc",
			wantErr:  false,
		},
		{
			name:     "shorts video",
			raw:      "https://www.youtube.com/shorts/abc",
			wantKind: urls.KindOther,
			wantArch: "https://www.youtube.com/shorts/abc",
			wantErr:  false,
		},
		{
			name:     "channel root only",
			raw:      "https://www.youtube.com/",
			wantKind: urls.KindOther,
			wantArch: "https://www.youtube.com/",
			wantErr:  false,
		},
		{
			name:     "other host",
			raw:      "https://vimeo.com/123",
			wantKind: urls.KindOther,
			wantArch: "https://vimeo.com/123",
			wantErr:  false,
		},
		{
			name:     "encoded query whitespace",
			raw:      "https://example.com/?q=a%20b",
			wantKind: urls.KindOther,
			wantArch: "https://example.com/?q=a%20b",
			wantErr:  false,
		},
		{name: "empty", raw: "", wantKind: "", wantArch: "", wantErr: true},
		{name: "no host", raw: "https://", wantKind: "", wantArch: "", wantErr: true},
		{name: "unparseable", raw: "https://exa mple.com/", wantKind: "", wantArch: "", wantErr: true},
		{name: "unescaped query whitespace", raw: "0? #", wantKind: "", wantArch: "", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			entry, err := urls.Classify(test.raw)
			if test.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q", test.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", test.raw, err)
			}
			if entry.Kind != test.wantKind {
				t.Errorf("kind = %q, want %q", entry.Kind, test.wantKind)
			}
			if entry.ArchiveURL != test.wantArch {
				t.Errorf("archive url = %q, want %q", entry.ArchiveURL, test.wantArch)
			}
		})
	}
}

func TestParse(t *testing.T) {
	t.Parallel()
	content := "# comment\n" +
		"\n" +
		"https://www.youtube.com/@fake\n" +
		"https://youtu.be/abc\n" +
		"not a url at all\n" +
		"   \n" +
		"https://www.youtube.com/watch?v=xyz\n"
	entries, lineErrors := urls.Parse(content)
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	if len(lineErrors) != 1 {
		t.Fatalf("line errors = %d, want 1", len(lineErrors))
	}
	if lineErrors[0].Line != 5 {
		t.Errorf("line error line = %d, want 5", lineErrors[0].Line)
	}
	wantLines := []int{3, 4, 7}
	for idx, entry := range entries {
		if entry.Line != wantLines[idx] {
			t.Errorf("entry %d line = %d, want %d", idx, entry.Line, wantLines[idx])
		}
	}
	if entries[0].Kind != urls.KindChannel {
		t.Errorf("entry 0 kind = %q, want channel", entries[0].Kind)
	}
	if entries[1].Kind != urls.KindOther || entries[2].Kind != urls.KindOther {
		t.Errorf("entries 1+2 kinds = %q, %q, want other", entries[1].Kind, entries[2].Kind)
	}
}

func TestLoadMissingFile(t *testing.T) {
	t.Parallel()
	_, _, err := urls.Load(t.TempDir() + "/missing.txt")
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func FuzzClassify(f *testing.F) {
	seeds := []string{
		"https://www.youtube.com/@fake",
		"https://www.youtube.com/@fake/videos",
		"https://www.youtube.com/channel/UCabc",
		"https://www.youtube.com/c/fake",
		"https://www.youtube.com/user/fake",
		"https://www.youtube.com/watch?v=abc",
		"https://youtu.be/abc",
		"https://www.youtube.com/playlist?list=PLabc",
		"youtube.com/@fake",
		"https://vimeo.com/123",
		"",
		"https://",
		"not a url",
		"https://www.youtube.com/@fake/",
		"https://m.youtube.com/@fake/shorts",
		"0? #",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		entry, err := urls.Classify(raw)
		if err != nil {
			return
		}
		if entry.Kind != urls.KindChannel && entry.Kind != urls.KindOther {
			t.Errorf("invalid kind %q", entry.Kind)
		}
		if entry.ArchiveURL == "" {
			t.Fatal("empty archive url")
		}
		// Re-classifying the archive URL must be stable.
		again, aerr := urls.Classify(entry.ArchiveURL)
		if aerr != nil {
			t.Fatalf("archive url not re-classifiable: %v", aerr)
		}
		if again.Kind != entry.Kind {
			t.Errorf("kind changed on re-classify: %q -> %q", entry.Kind, again.Kind)
		}
		if again.ArchiveURL != entry.ArchiveURL {
			t.Errorf("archive url changed on re-classify: %q -> %q", entry.ArchiveURL, again.ArchiveURL)
		}
	})
}

func TestChannelIDFromPlaylistID(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		playlistID string
		want       string
	}{
		{name: "popular uploads", playlistID: "UULFMbiTMFu2Sm06aiKbxQ3ibg", want: "UCMbiTMFu2Sm06aiKbxQ3ibg"},
		{name: "all uploads", playlistID: "UUMbiTMFu2Sm06aiKbxQ3ibg", want: "UCMbiTMFu2Sm06aiKbxQ3ibg"},
		{name: "shorts", playlistID: "UUSHMbiTMFu2Sm06aiKbxQ3ibg", want: "UCMbiTMFu2Sm06aiKbxQ3ibg"},
		{name: "live streams", playlistID: "UULVMbiTMFu2Sm06aiKbxQ3ibg", want: "UCMbiTMFu2Sm06aiKbxQ3ibg"},
		{name: "movies", playlistID: "UUMOMbiTMFu2Sm06aiKbxQ3ibg", want: "UCMbiTMFu2Sm06aiKbxQ3ibg"},
		{name: "UULF matches before UU", playlistID: "UULF-1QyV5znTbu0PyUpmdQe2w", want: "UC-1QyV5znTbu0PyUpmdQe2w"},
		{name: "regular playlist", playlistID: "PLrEn8Typ7RwKs7LrJ5BKrGRKzJqZ8KqJq", want: ""},
		{name: "mix playlist", playlistID: "RDMbiTMFu2Sm06aiKbxQ3ibg", want: ""},
		{name: "empty", playlistID: "", want: ""},
		{name: "bare UU", playlistID: "UU", want: "UC"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := urls.ChannelIDFromPlaylistID(test.playlistID); got != test.want {
				t.Errorf("ChannelIDFromPlaylistID(%q) = %q, want %q", test.playlistID, got, test.want)
			}
		})
	}
}
