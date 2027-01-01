package archiver_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/archiver"
)

func TestArchiveCancellationWithoutDelayReturnsError(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, goodURLs)
	cfg.ChannelDelaySeconds = 0
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	report, err := runner.Run(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("archive error = %v, want context cancellation", err)
	}
	if report != nil {
		t.Fatalf("canceled archive returned a successful report: %+v", report)
	}
	videos, listErr := store.ListVideos()
	if listErr != nil {
		t.Fatalf("list videos: %v", listErr)
	}
	if len(videos) != 0 {
		t.Fatalf("canceled archive processed videos: %+v", videos)
	}
}

func TestArchiveCancellationAfterPauseIsNotSwallowed(t *testing.T) {
	t.Parallel()
	cfg, store, _ := setup(t, goodURLs)
	cfg.ChannelDelaySeconds = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner := archiver.NewWithClock(cfg, store, nil, fixedNow)
	runner.SetSleep(func(_ context.Context, _ time.Duration) error {
		cancel()
		return nil
	})
	if _, err := runner.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("archive error = %v, want context cancellation", err)
	}
	other, _, err := store.LoadVideo("vid3")
	if err != nil {
		t.Fatalf("load other video: %v", err)
	}
	if other != nil {
		t.Fatal("entry after canceled pause was processed")
	}
}
