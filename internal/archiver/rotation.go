package archiver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/exiguus/detube/internal/atomicfile"
	"github.com/exiguus/detube/internal/urls"
)

const (
	channelCursorFileName  = "channel-cursor"
	channelCursorLineCount = 2
)

// channelCursor identifies one channel entry, including its zero-based
// occurrence among duplicate URLs so a duplicate cannot pin the rotation.
type channelCursor struct {
	url        string
	occurrence int
}

// channelSelection describes the channel entries selected for one run; the
// next run resumes after the anchor (the last attempted entry), wrapping at
// the end.
type channelSelection struct {
	selected       map[int]bool
	anchor         channelCursor
	previousAnchor channelCursor
	enabled        bool
}

func (a *Archiver) selectChannels(ctx context.Context, entries []urls.Entry) (channelSelection, error) {
	selection := channelSelection{
		selected:       nil,
		anchor:         channelCursor{url: "", occurrence: 0},
		previousAnchor: channelCursor{url: "", occurrence: 0},
		enabled:        false,
	}
	if a.cfg.MaxChannelsPerRun <= 0 {
		return selection, nil
	}
	indexes := make([]int, 0, len(entries))
	for index, entry := range entries {
		if entry.Kind == urls.KindChannel {
			indexes = append(indexes, index)
		}
	}
	if len(indexes) == 0 {
		return selection, nil
	}
	previousAnchor, err := a.readChannelCursor(ctx)
	if err != nil {
		return selection, err
	}
	start := nextChannelPosition(entries, indexes, previousAnchor)
	count := min(a.cfg.MaxChannelsPerRun, len(indexes))
	selected := make(map[int]bool, count)
	for offset := range count {
		selected[indexes[(start+offset)%len(indexes)]] = true
	}
	anchorPosition := (start + count - 1) % len(indexes)
	anchor := channelCursor{
		url:        entries[indexes[anchorPosition]].URL,
		occurrence: channelOccurrence(entries, indexes, anchorPosition),
	}
	return channelSelection{
		selected:       selected,
		anchor:         anchor,
		previousAnchor: previousAnchor,
		enabled:        true,
	}, nil
}

func nextChannelPosition(entries []urls.Entry, indexes []int, anchor channelCursor) int {
	occurrence := 0
	for position, index := range indexes {
		if entries[index].URL != anchor.url {
			continue
		}
		if occurrence == anchor.occurrence {
			return (position + 1) % len(indexes)
		}
		occurrence++
	}
	return 0
}

func channelOccurrence(entries []urls.Entry, indexes []int, target int) int {
	anchorURL := entries[indexes[target]].URL
	occurrence := 0
	for position, index := range indexes {
		if entries[index].URL != anchorURL {
			continue
		}
		if position == target {
			return occurrence
		}
		occurrence++
	}
	return 0
}

// A missing or invalid cursor restarts at the first channel; the legacy
// one-line URL format remains valid as occurrence zero.
func (a *Archiver) readChannelCursor(ctx context.Context) (channelCursor, error) {
	path := a.channelCursorPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return channelCursor{url: "", occurrence: 0}, nil
		}
		return channelCursor{url: "", occurrence: 0}, fmt.Errorf("read channel rotation cursor: %w", err)
	}
	anchor, ok := parseChannelCursor(string(data))
	if !ok {
		a.logWarn(ctx, "invalid channel rotation cursor; restarting at first channel",
			slog.String("path", path))
		return channelCursor{url: "", occurrence: 0}, nil
	}
	return anchor, nil
}

func parseChannelCursor(content string) (channelCursor, bool) {
	lines := strings.Split(strings.TrimSpace(content), "\n")
	if len(lines) > channelCursorLineCount {
		return channelCursor{url: "", occurrence: 0}, false
	}
	anchor := channelCursor{url: lines[0], occurrence: 0}
	if anchor.url == "" || strings.IndexFunc(anchor.url, unicode.IsSpace) >= 0 {
		return channelCursor{url: "", occurrence: 0}, false
	}
	if len(lines) == channelCursorLineCount {
		occurrence, err := strconv.Atoi(lines[1])
		if err != nil || occurrence < 0 {
			return channelCursor{url: "", occurrence: 0}, false
		}
		anchor.occurrence = occurrence
	}
	return anchor, true
}

// An unchanged anchor is not rewritten, preserving no-op run idempotency.
func (a *Archiver) saveChannelSelection(selection channelSelection) error {
	if !selection.enabled || selection.anchor == selection.previousAnchor {
		return nil
	}
	path := a.channelCursorPath()
	content := []byte(selection.anchor.url + "\n" + strconv.Itoa(selection.anchor.occurrence) + "\n")
	if err := atomicfile.WriteFile(path, content, filePerm); err != nil {
		return fmt.Errorf("write channel rotation cursor: %w", err)
	}
	return nil
}

func (a *Archiver) channelCursorPath() string {
	return filepath.Join(a.store.Root(), channelCursorFileName)
}
