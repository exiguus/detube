package ytdlp_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/ytdlp"
)

func TestSinglePlaylistChannel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		listing string
		wantID  string
		wantOK  bool
	}{
		{
			name:    "owner and entries agree",
			listing: `{"playlist_count":2,"channel_id":"UCone","entries":[{"channel_id":"UCone"},{"channel_id":"UCone"}]}`,
			wantID:  "UCone",
			wantOK:  true,
		},
		{
			name:    "entries agree without top-level owner",
			listing: `{"playlist_count":2,"entries":[{"channel_id":"UCone"},{"channel_id":"UCone"}]}`,
			wantID:  "UCone",
			wantOK:  true,
		},
		{
			name:    "mixed channels",
			listing: `{"playlist_count":2,"entries":[{"channel_id":"UCone"},{"channel_id":"UCtwo"}]}`,
			wantID:  "",
			wantOK:  false,
		},
		{
			name:    "missing entry channel",
			listing: `{"playlist_count":2,"channel_id":"UCone","entries":[{"channel_id":"UCone"},{}]}`,
			wantID:  "",
			wantOK:  false,
		},
		{
			name:    "content channel differs from playlist owner",
			listing: `{"playlist_count":1,"channel_id":"UCtwo","entries":[{"channel_id":"UCone"}]}`,
			wantID:  "UCone",
			wantOK:  true,
		},
		{
			name:    "count mismatch",
			listing: `{"playlist_count":2,"entries":[{"channel_id":"UCone"}]}`,
			wantID:  "",
			wantOK:  false,
		},
		{
			name:    "unknown count",
			listing: `{"entries":[{"channel_id":"UCone"}]}`,
			wantID:  "",
			wantOK:  false,
		},
		{
			name:    "empty playlist",
			listing: `{"playlist_count":0,"entries":[]}`,
			wantID:  "",
			wantOK:  false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			listing, err := ytdlp.ParsePlaylistJSON([]byte(test.listing))
			if err != nil {
				t.Fatalf("parse listing: %v", err)
			}
			gotID, gotOK := ytdlp.SinglePlaylistChannel(listing)
			if gotID != test.wantID || gotOK != test.wantOK {
				t.Errorf("resolution = %q, %t; want %q, %t", gotID, gotOK, test.wantID, test.wantOK)
			}
		})
	}
}

func TestSinglePlaylistChannelRejectsOversizedAndNil(t *testing.T) {
	t.Parallel()
	entries := make([]string, ytdlp.MaxPlaylistOwnerEntries+1)
	for index := range entries {
		entries[index] = `{"channel_id":"UCone"}`
	}
	raw := fmt.Sprintf(`{"playlist_count":%d,"entries":[%s]}`, len(entries), strings.Join(entries, ","))
	listing, err := ytdlp.ParsePlaylistJSON([]byte(raw))
	if err != nil {
		t.Fatalf("parse listing: %v", err)
	}
	if id, ok := ytdlp.SinglePlaylistChannel(listing); ok || id != "" {
		t.Errorf("oversized resolution = %q, %t", id, ok)
	}
	if id, ok := ytdlp.SinglePlaylistChannel(nil); ok || id != "" {
		t.Errorf("nil resolution = %q, %t", id, ok)
	}
}

func TestPlaylistChannelIDSimulateOnly(t *testing.T) {
	t.Parallel()
	bin := writeRunnerScript(t, `#!/bin/sh
echo "$@" > args.txt
cat <<'JSON'
{"playlist_count":1,"channel_id":"UCfake","entries":[{"channel_id":"UCfake"}]}
JSON
`)
	workDir := t.TempDir()
	confFile := filepath.Join(workDir, "yt-dlp.conf")
	archiveFile := filepath.Join(workDir, "archive.txt")
	runner := ytdlp.NewRunner(bin, confFile, archiveFile, workDir, 0, nil)
	rawURL := "https://www.youtube.com/playlist?list=PLfake"
	var channelID string
	var resolved bool
	err := runWithExecRetry(func() error {
		var resolveErr error
		channelID, resolved, resolveErr = runner.PlaylistChannelID(context.Background(), rawURL)
		return resolveErr
	})
	if err != nil {
		t.Fatalf("resolve playlist: %v", err)
	}
	if !resolved || channelID != "UCfake" {
		t.Fatalf("resolution = %q, %t", channelID, resolved)
	}
	args := readArgs(t, workDir)
	for _, want := range []string{
		"--simulate",
		"--no-download-archive",
		"--no-write-info-json",
		"--no-write-thumbnail",
		"--no-write-playlist-metafiles",
		"--no-mark-watched",
		"--flat-playlist",
		"--dump-single-json",
		"--playlist-end 101",
		"--config-locations " + confFile,
		rawURL,
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args missing %q in: %s", want, args)
		}
	}
	for _, unwanted := range []string{"--download-archive ", "--force-write-archive", "--output", "--match-filter"} {
		if strings.Contains(args, unwanted) {
			t.Errorf("args contain %q: %s", unwanted, args)
		}
	}
	for _, path := range []string{confFile, archiveFile} {
		if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("resolution created %s", path)
		}
	}
}

func TestPlaylistChannelIDCancellation(t *testing.T) {
	t.Parallel()
	bin := writeRunnerScript(t, "#!/bin/sh\nsleep 5\n")
	runner := ytdlp.NewRunner(bin, "conf", "archive", t.TempDir(), 0, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := runner.PlaylistChannelID(ctx, "https://www.youtube.com/playlist?list=PLfake")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error = %v", err)
	}
}
