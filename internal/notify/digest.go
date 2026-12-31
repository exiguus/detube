package notify

import (
	"fmt"
	"html"
	"sort"
	"strings"
	"time"

	"github.com/exiguus/detube/internal/config"
	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

const (
	// maxRememberedIDs caps how many notified video IDs the state file
	// remembers; older entries are dropped (a video is only re-notified
	// after ~500 other videos, which cannot happen for a personal archive
	// in practice).
	maxRememberedIDs = 500

	// sizeWarningCooldown is the minimum time between two archive size
	// warnings, so a cron-driven archive run cannot spam daily.
	sizeWarningCooldown = 24 * time.Hour

	secondsPerMinute = 60
	secondsPerHour   = 3600
)

// SentSet returns the set of video IDs the state has already notified.
// A nil state yields an empty set.
func SentSet(state *model.NotifyState) map[string]bool {
	set := make(map[string]bool)
	if state == nil {
		return set
	}
	for _, id := range state.SentIDs {
		set[id] = true
	}
	return set
}

// NewestUnsent returns up to limit videos that are not in the sent set,
// newest first (download date, then upload date, then ID). limit <= 0 yields
// nothing.
func NewestUnsent(videos []*model.Video, sent map[string]bool, limit int) []*model.Video {
	if limit <= 0 {
		return nil
	}
	out := make([]*model.Video, 0, len(videos))
	for _, video := range videos {
		if !sent[video.ID] {
			out = append(out, video)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		left, right := out[i], out[j]
		if left.DownloadedAt != right.DownloadedAt {
			return left.DownloadedAt > right.DownloadedAt
		}
		if left.UploadDate != right.UploadDate {
			return left.UploadDate > right.UploadDate
		}
		return left.ID < right.ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// BuildDigest renders the daily digest message (Telegram HTML): one entry
// per video with title, channel and duration, plus the bare URL of its static
// video page on a second line (clients auto-link bare URLs, and the URL stays
// visible in plain-text copies). Titles and channel names are HTML-escaped.
// baseURL must be reachable from the devices reading the digest.
func BuildDigest(videos []*model.Video, baseURL string) string {
	var buf strings.Builder
	plural := "video"
	if len(videos) != 1 {
		plural = "videos"
	}
	fmt.Fprintf(&buf, "<b>detube: %d new %s</b>\n", len(videos), plural)
	for _, video := range videos {
		title := html.EscapeString(video.Title)
		channel := html.EscapeString(video.Channel)
		fmt.Fprintf(&buf, "• %s", title)
		if channel != "" {
			fmt.Fprintf(&buf, " — %s", channel)
		}
		if duration := formatDuration(video.Duration); duration != "" {
			fmt.Fprintf(&buf, " (%s)", duration)
		}
		buf.WriteString("\n")
		link := strings.TrimSuffix(baseURL, "/") + "/videos/" + storage.SanitizeName(video.ID) + ".html"
		fmt.Fprintf(&buf, "  %s\n", html.EscapeString(link))
	}
	return buf.String()
}

// BuildSizeWarning renders the archive size warning message (Telegram
// HTML). capGB is the configured cap in GiB; keepPerChannel <= 0 means no
// per-channel keep limit is configured. Sizes are rendered in human units.
func BuildSizeWarning(totalBytes int64, capGB float64, keepPerChannel int) string {
	var buf strings.Builder
	buf.WriteString("<b>detube archive size warning</b>\n")
	fmt.Fprintf(&buf, "The archive holds %s of downloaded videos, above the %s cap "+
		"(DETUBE_MAX_TOTAL_SIZE_GB).\n",
		humanSize(float64(totalBytes)), humanSize(capGB*float64(config.BytesPerGiB)))
	if keepPerChannel > 0 {
		fmt.Fprintf(&buf, "The oldest videos are pruned automatically beyond %d per channel "+
			"(DETUBE_MAX_KEEP_PER_CHANNEL).\n", keepPerChannel)
	} else {
		buf.WriteString("No per-channel keep limit is configured (DETUBE_MAX_KEEP_PER_CHANNEL=0).\n")
	}
	buf.WriteString("Consider raising the cap, lowering the keep limit or removing channels.\n")
	return buf.String()
}

const (
	// unitStep is the factor between two size units (1024).
	unitStep = 1024
	// sizeLargeThreshold and sizeMediumThreshold select the decimal places
	// used by humanSize.
	sizeLargeThreshold  = 100
	sizeMediumThreshold = 10
)

// humanSize formats a byte count with the largest unit where the value is at
// least 1 (B, KiB, MiB, GiB, TiB), with trailing zeros trimmed: 107 yields
// "107 B", 777564088 yields "742 MiB", 6979176953 yields "6.5 GiB".
func humanSize(bytes float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	value := bytes
	unit := 0
	for value >= unitStep && unit < len(units)-1 {
		value /= unitStep
		unit++
	}
	var text string
	switch {
	case value >= sizeLargeThreshold:
		text = fmt.Sprintf("%.0f", value)
	case value >= sizeMediumThreshold:
		text = fmt.Sprintf("%.1f", value)
	default:
		text = fmt.Sprintf("%.2f", value)
	}
	// Trim trailing zeros only behind a decimal point: "6.50" -> "6.5",
	// but "150" must stay "150".
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	return text + " " + units[unit]
}

// SizeWarningDue reports whether a size warning may be sent now: never sent
// before, or the last warning is older than the cooldown. A nil state means
// never sent.
func SizeWarningDue(state *model.NotifyState, now time.Time) bool {
	if state == nil || state.LastSizeWarningAt == "" {
		return true
	}
	last, err := time.Parse(time.RFC3339, state.LastSizeWarningAt)
	if err != nil {
		return true
	}
	return now.Sub(last) >= sizeWarningCooldown
}

// RememberSent returns a copy of the state with the given video IDs appended
// to SentIDs (capped at maxRememberedIDs, oldest dropped) and LastDigestAt
// set to now. A nil state starts fresh.
func RememberSent(state *model.NotifyState, ids []string, now time.Time) *model.NotifyState {
	next := &model.NotifyState{
		Type:              model.TypeNotifyState,
		SentIDs:           nil,
		LastDigestAt:      "",
		LastSizeWarningAt: "",
	}
	if state != nil {
		*next = *state
		next.SentIDs = append([]string{}, state.SentIDs...)
	}
	next.SentIDs = append(next.SentIDs, ids...)
	if overflow := len(next.SentIDs) - maxRememberedIDs; overflow > 0 {
		next.SentIDs = next.SentIDs[overflow:]
	}
	next.LastDigestAt = now.UTC().Format(time.RFC3339)
	return next
}

// RememberSizeWarning returns a copy of the state with LastSizeWarningAt set
// to now. A nil state starts fresh.
func RememberSizeWarning(state *model.NotifyState, now time.Time) *model.NotifyState {
	next := &model.NotifyState{
		Type:              model.TypeNotifyState,
		SentIDs:           nil,
		LastDigestAt:      "",
		LastSizeWarningAt: "",
	}
	if state != nil {
		*next = *state
		next.SentIDs = append([]string{}, state.SentIDs...)
	}
	next.LastSizeWarningAt = now.UTC().Format(time.RFC3339)
	return next
}

// formatDuration formats a duration in seconds as m:ss or h:mm:ss. Non-
// positive durations yield an empty string.
func formatDuration(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	hours := seconds / secondsPerHour
	minutes := (seconds % secondsPerHour) / secondsPerMinute
	secs := seconds % secondsPerMinute
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, secs)
	}
	return fmt.Sprintf("%d:%02d", minutes, secs)
}
