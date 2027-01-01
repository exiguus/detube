package archiver_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/exiguus/detube/internal/archiver"
)

func TestRunLogsProgressWithoutURLContents(t *testing.T) {
	cfg, store, _ := setup(t, goodURLs)
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{
		AddSource: false, Level: slog.LevelInfo, ReplaceAttr: nil,
	}))
	runner := archiver.NewWithClock(cfg, store, logger, fixedNow)

	if _, err := runner.Run(context.Background()); err != nil {
		t.Fatalf("archive run: %v", err)
	}
	output := logs.String()
	for _, want := range []string{
		`msg="archive run started"`,
		`msg="archive url entries loaded"`,
		`msg="archive entry started"`,
		"line=2",
		"line=4",
		"kind=channel",
		"kind=other",
		`msg="channel listing started"`,
		`msg="channel listing finished"`,
		`msg="channel download started"`,
		`msg="channel download finished"`,
		`msg="other download started"`,
		`msg="other download finished"`,
		`msg="archive entry finished"`,
		"ok=true",
		"channel_id=UCfake",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("logs missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "https://") {
		t.Errorf("successful progress logs expose URL contents:\n%s", output)
	}
}

func TestRunLogsFailedEntryOutcome(t *testing.T) {
	cfg, store, _ := setup(t, "https://www.youtube.com/watch?v=badvideo\n")
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{
		AddSource: false, Level: slog.LevelInfo, ReplaceAttr: nil,
	}))
	runner := archiver.NewWithClock(cfg, store, logger, fixedNow)

	report, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("archive run: %v", err)
	}
	if report.FailedURLs != 1 {
		t.Fatalf("failed URLs = %d, want 1", report.FailedURLs)
	}
	output := logs.String()
	for _, want := range []string{
		`msg="other download started"`,
		`msg="other download finished"`,
		`msg="archive entry finished"`,
		"ok=false",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("logs missing %q:\n%s", want, output)
		}
	}
}
