package ytdlp_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/ytdlp"
)

func TestLimitBufferBoundsAndReportsOverflow(t *testing.T) {
	t.Parallel()
	buffer := ytdlp.NewLimitBuffer(5)
	if count, err := buffer.Write([]byte("abc")); count != 3 || err != nil {
		t.Fatalf("first write = %d, %v", count, err)
	}
	if count, err := buffer.Write([]byte("defgh")); count != 5 || err != nil {
		t.Fatalf("second write = %d, %v", count, err)
	}
	if string(buffer.Bytes()) != "abcde" || !buffer.Overflow() {
		t.Fatalf("buffer = %q, overflow = %t", buffer.Bytes(), buffer.Overflow())
	}
}

func TestLimitBufferExactFitDoesNotOverflow(t *testing.T) {
	t.Parallel()
	buffer := ytdlp.NewLimitBuffer(3)
	_, _ = buffer.Write([]byte("abc"))
	if buffer.Overflow() {
		t.Fatal("exact-fit write marked as overflow")
	}
}

func TestTailBufferKeepsNewestBytes(t *testing.T) {
	t.Parallel()
	buffer := ytdlp.NewTailBuffer(5)
	_, _ = buffer.Write([]byte("abc"))
	_, _ = buffer.Write([]byte("defgh"))
	if buffer.String() != "defgh" {
		t.Fatalf("tail = %q, want defgh", buffer.String())
	}
	_, _ = buffer.Write([]byte("XY"))
	if buffer.String() != "fghXY" {
		t.Fatalf("tail after second write = %q, want fghXY", buffer.String())
	}
	_, _ = buffer.Write([]byte("0123456789"))
	if buffer.String() != "56789" {
		t.Fatalf("tail after large write = %q, want 56789", buffer.String())
	}
}

func writeRunnerScript(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "yt-dlp")
	file, openErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if openErr != nil {
		t.Fatalf("open script: %v", openErr)
	}
	if _, err := file.WriteString(content); err != nil {
		_ = file.Close()
		t.Fatalf("write script: %v", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		t.Fatalf("sync script: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close script: %v", err)
	}
	return path
}

func TestRunnerRejectsOversizedStdout(t *testing.T) {
	t.Parallel()
	bin := writeRunnerScript(t, fmt.Sprintf("#!/bin/sh\nhead -c %d /dev/zero\n", ytdlp.MaxStdoutBytes+1))
	workDir := t.TempDir()
	runner := ytdlp.NewRunner(bin, "conf", "archive", workDir, 0, nil)
	err := runWithExecRetry(func() error {
		_, listErr := runner.ListChannel(context.Background(), "https://www.youtube.com/@fake/videos", 1)
		return listErr
	})
	if err == nil || !strings.Contains(err.Error(), "stdout exceeds") {
		t.Fatalf("oversized stdout error = %v", err)
	}
}

func TestRunnerTruncatesLongStderr(t *testing.T) {
	t.Parallel()
	bin := writeRunnerScript(t, "#!/bin/sh\nprintf '%05000d' 0 >&2\nexit 1\n")
	runner := ytdlp.NewRunner(bin, "conf", "archive", t.TempDir(), 0, nil)
	err := runWithExecRetry(func() error {
		return runner.DownloadOther(context.Background(), "https://youtu.be/abc", 1)
	})
	if err == nil || !strings.Contains(err.Error(), "...") {
		t.Fatalf("long stderr was not truncated: %v", err)
	}
	if len(err.Error()) > ytdlp.MaxStderrTail+512 {
		t.Fatalf("error contains too much stderr: %d bytes", len(err.Error()))
	}
}

func TestRunnerDebugLogDoesNotContainURLs(t *testing.T) {
	t.Parallel()
	bin := writeFakeBinary(t)
	workDir := t.TempDir()
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{
		AddSource: false, Level: slog.LevelDebug, ReplaceAttr: nil,
	}))
	runner := ytdlp.NewRunner(bin, "conf", "archive", workDir, 0, logger)
	privateURL := "https://youtu.be/private-video-id"
	if err := runWithExecRetry(func() error {
		return runner.DownloadOther(context.Background(), privateURL, 1)
	}); err != nil {
		t.Fatalf("download: %v", err)
	}
	if strings.Contains(logs.String(), privateURL) {
		t.Fatal("debug log contains the full URL")
	}
	if !strings.Contains(logs.String(), "argument_count") {
		t.Fatalf("debug log lacks argument count: %s", logs.String())
	}
}
