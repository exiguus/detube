package ytdlp_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/ytdlp"
)

// fakeScript is a fake yt-dlp binary: it records its arguments to args.txt
// in the working directory and emits a playlist listing when called with
// --dump-single-json.
const fakeScript = `#!/bin/sh
echo "$@" > args.txt
case " $* " in
  *" --dump-single-json "*)
    cat <<'JSON'
{"id": "UCfake", "channel": "Fake Channel", "channel_id": "UCfake", "channel_url": "https://www.youtube.com/channel/UCfake", "uploader": "Fake Channel", "uploader_id": "@fake", "webpage_url": "https://www.youtube.com/@fake/videos", "_type": "playlist", "entries": [{"id": "vid1", "title": "Video 1", "url": "https://www.youtube.com/watch?v=vid1", "duration": 61}]}
JSON
    ;;
esac
exit 0
`

// writeFakeBinary writes the fake yt-dlp script into a temp bin directory
// and returns its path. The file is synced and closed before it is executed:
// some filesystems otherwise return ETXTBSY when a just-written script is
// exec'ed immediately.
func writeFakeBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "yt-dlp")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatalf("open fake binary: %v", err)
	}
	if _, werr := file.WriteString(fakeScript); werr != nil {
		_ = file.Close()
		t.Fatalf("write fake binary: %v", werr)
	}
	if serr := file.Sync(); serr != nil {
		_ = file.Close()
		t.Fatalf("sync fake binary: %v", serr)
	}
	if cerr := file.Close(); cerr != nil {
		t.Fatalf("close fake binary: %v", cerr)
	}
	return path
}

func readArgs(t *testing.T, workDir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(workDir, "args.txt"))
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	return string(data)
}

func TestCheck(t *testing.T) {
	t.Parallel()
	runner := ytdlp.NewRunner("detube-no-such-binary-xyz", "conf", "archive", t.TempDir(), 0, nil)
	if err := runner.Check(); err == nil {
		t.Error("expected error for missing binary")
	}
	okRunner := ytdlp.NewRunner("sh", "conf", "archive", t.TempDir(), 0, nil)
	if err := okRunner.Check(); err != nil {
		t.Errorf("unexpected error for sh: %v", err)
	}
}

func TestListChannel(t *testing.T) {
	t.Parallel()
	bin := writeFakeBinary(t)
	workDir := t.TempDir()
	confFile := filepath.Join(workDir, "yt-dlp.conf")
	archiveFile := filepath.Join(workDir, "archive.txt")
	runner := ytdlp.NewRunner(bin, confFile, archiveFile, workDir, 600, nil)

	var listing *ytdlp.PlaylistJSON
	err := runWithExecRetry(func() error {
		var listErr error
		listing, listErr = runner.ListChannel(context.Background(), "https://www.youtube.com/@fake/videos", 7)
		return listErr
	})
	if err != nil {
		t.Fatalf("list channel: %v", err)
	}
	if listing.ChannelIDOr() != "UCfake" {
		t.Errorf("channel id = %q", listing.ChannelIDOr())
	}
	if len(listing.Entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(listing.Entries))
	}

	// The recorded arguments must carry the structural flags, but no match
	// filter: flat playlist entries carry no reliable duration.
	args := readArgs(t, workDir)
	for _, want := range []string{
		"--flat-playlist",
		"--dump-single-json",
		"--playlist-end 7",
		"--ignore-config",
		"--config-locations " + confFile,
		"--download-archive " + archiveFile,
		"--write-info-json",
		"--write-thumbnail",
		"--no-write-playlist-metafiles",
		"https://www.youtube.com/@fake/videos",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args missing %q in: %s", want, args)
		}
	}
	if strings.Contains(args, "--match-filter") {
		t.Errorf("listing must not filter by duration: %s", args)
	}
}

func TestDownloadArgs(t *testing.T) {
	t.Parallel()
	bin := writeFakeBinary(t)
	workDir := t.TempDir()
	runner := ytdlp.NewRunner(
		bin,
		filepath.Join(workDir, "yt-dlp.conf"),
		filepath.Join(workDir, "archive.txt"),
		workDir,
		600,
		nil,
	)

	if err := runWithExecRetry(func() error {
		return runner.DownloadChannel(context.Background(), "https://www.youtube.com/@fake/videos", 10)
	}); err != nil {
		t.Fatalf("download channel: %v", err)
	}
	args := readArgs(t, workDir)
	for _, want := range []string{
		"--playlist-end 10",
		"--ignore-config",
		"--output media/channels/%(channel_id)s/%(id)s.%(ext)s",
		"--no-write-playlist-metafiles",
		"--match-filter duration > 600 & !is_live",
		"https://www.youtube.com/@fake/videos",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("channel args missing %q in: %s", want, args)
		}
	}

	if derr := runWithExecRetry(func() error {
		return runner.DownloadOther(context.Background(), "https://youtu.be/abc", 10)
	}); derr != nil {
		t.Fatalf("download other: %v", derr)
	}
	args = readArgs(t, workDir)
	for _, want := range []string{
		"--output media/other/%(id)s.%(ext)s",
		"--max-downloads 10",
		"--match-filter duration > 600 & !is_live",
		"https://youtu.be/abc",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("other args missing %q in: %s", want, args)
		}
	}
	if strings.Contains(args, "--playlist-end") {
		t.Errorf("other download must not limit the playlist: %s", args)
	}
}

func TestDownloadArgsWithoutMinDuration(t *testing.T) {
	t.Parallel()
	bin := writeFakeBinary(t)
	workDir := t.TempDir()
	runner := ytdlp.NewRunner(
		bin,
		filepath.Join(workDir, "yt-dlp.conf"),
		filepath.Join(workDir, "archive.txt"),
		workDir,
		0,
		nil,
	)
	if err := runWithExecRetry(func() error {
		return runner.DownloadOther(context.Background(), "https://youtu.be/abc", 10)
	}); err != nil {
		t.Fatalf("download other: %v", err)
	}
	args := readArgs(t, workDir)
	if !strings.Contains(args, "--match-filter !is_live") {
		t.Errorf("args missing livestream filter: %s", args)
	}
	if strings.Contains(args, "duration >") {
		t.Errorf("duration filter must be disabled with min duration 0: %s", args)
	}
}

func TestRunFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bin := writeRunnerScript(t, "#!/bin/sh\necho boom >&2\nexit 1\n")
	runner := ytdlp.NewRunner(bin, "conf", "archive", dir, 0, nil)
	err := runWithExecRetry(func() error {
		return runner.DownloadOther(context.Background(), "https://youtu.be/abc", 10)
	})
	if err == nil {
		t.Fatal("expected error for failing binary")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("error should carry stderr tail: %v", err)
	}
}
