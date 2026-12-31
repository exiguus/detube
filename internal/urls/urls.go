// Package urls reads the URL list file (urls.txt) and classifies each entry:
// channel URLs are archived as channels (newest videos window), every other
// URL (single videos, playlists, shorts, non-YouTube links) is downloaded
// into the "other" section of the archive.
package urls

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// Entry kinds produced by Classify.
const (
	KindChannel = "channel"
	KindOther   = "other"
)

// namedRootSegments is the number of path segments that form the channel
// root of "/channel/<id>", "/c/<name>" and "/user/<name>" URLs.
const namedRootSegments = 2

// videosTab is the channel tab that lists the newest uploads first. Channel
// URLs without an explicit tab are normalized to this tab for archiving.
const videosTab = "videos"

// Entry is one usable line of the URL file.
type Entry struct {
	// URL is the normalized URL as given in the file (scheme ensured).
	URL string
	// ArchiveURL is the URL passed to yt-dlp: the channel's videos tab for
	// channel entries, the URL itself for other entries.
	ArchiveURL string
	// Kind is KindChannel or KindOther.
	Kind string
	// Line is the 1-based line number in the file, used in log messages.
	Line int
}

// LineError reports one unusable line of the URL file. Bad lines are
// skipped with a warning; they never abort the whole run.
type LineError struct {
	Line int
	Raw  string
	Err  error
}

func (e *LineError) Error() string {
	return fmt.Sprintf("line %d: %q: %v", e.Line, e.Raw, e.Err)
}

// Unwrap returns the underlying parse error.
func (e *LineError) Unwrap() error {
	return e.Err
}

// Load reads and parses the URL file at path. It returns the usable entries
// and the per-line errors of skipped lines. A missing or unreadable file is
// returned as the error return value.
func Load(path string) ([]Entry, []LineError, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read url file %s: %w", path, err)
	}
	entries, lineErrors := Parse(string(data))
	return entries, lineErrors, nil
}

// Parse parses the content of a URL file: one URL per line, blank lines and
// lines starting with # are ignored. It returns the usable entries and the
// per-line errors of skipped lines.
func Parse(content string) ([]Entry, []LineError) {
	entries := make([]Entry, 0)
	lineErrors := make([]LineError, 0)
	for idx, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		entry, err := Classify(line)
		if err != nil {
			lineErrors = append(lineErrors, LineError{Line: idx + 1, Raw: line, Err: err})
			continue
		}
		entry.Line = idx + 1
		entries = append(entries, entry)
	}
	return entries, lineErrors
}

// Classify normalizes one URL and decides its entry kind. Channel URLs
// (youtube.com/@handle, /channel/<id>, /c/<name>, /user/<name>, with or
// without an explicit tab) become KindChannel entries whose ArchiveURL
// points at the channel's videos tab; every other URL becomes a KindOther
// entry. A missing URL scheme is defaulted to https.
func Classify(raw string) (Entry, error) {
	candidate := strings.TrimSpace(raw)
	if candidate == "" {
		return Entry{URL: "", ArchiveURL: "", Kind: "", Line: 0}, errors.New("empty url")
	}
	if !strings.Contains(candidate, "://") {
		candidate = "https://" + candidate
	}
	parsed, err := url.Parse(candidate)
	if err != nil {
		return Entry{URL: "", ArchiveURL: "", Kind: "", Line: 0}, fmt.Errorf("parse url: %w", err)
	}
	if parsed.Host == "" {
		return Entry{URL: "", ArchiveURL: "", Kind: "", Line: 0}, errors.New("url has no host")
	}
	entry := Entry{URL: parsed.String(), ArchiveURL: parsed.String(), Kind: KindOther, Line: 0}
	rootLen, isChannel := channelRootLen(parsed)
	if !isChannel {
		return entry, nil
	}
	entry.Kind = KindChannel
	entry.ArchiveURL = withVideosTab(parsed, rootLen)
	return entry, nil
}

// channelRootLen returns the number of path segments forming the channel
// root and whether the URL is a channel URL at all. Hosts other than
// youtube.com (including youtu.be) are never channel URLs.
func channelRootLen(parsed *url.URL) (int, bool) {
	host := strings.ToLower(parsed.Hostname())
	if host != "youtube.com" && !strings.HasSuffix(host, ".youtube.com") {
		return 0, false
	}
	segments := pathSegments(parsed.Path)
	if len(segments) == 0 {
		return 0, false
	}
	if strings.HasPrefix(segments[0], "@") {
		return 1, true
	}
	// "/channel/<id>", "/c/<name>" and "/user/<name>" have two root segments.
	switch segments[0] {
	case "channel", "c", "user":
		if len(segments) >= namedRootSegments {
			return namedRootSegments, true
		}
		return 0, false
	default:
		return 0, false
	}
}

// withVideosTab returns the URL with the channel's videos tab: URLs that
// already name an explicit tab (a path segment beyond the channel root) are
// returned unchanged, all others get "/videos" appended.
func withVideosTab(parsed *url.URL, rootLen int) string {
	segments := pathSegments(parsed.Path)
	if len(segments) > rootLen {
		return parsed.String()
	}
	clone := *parsed
	clone.Path = strings.TrimSuffix(parsed.Path, "/") + "/" + videosTab
	return clone.String()
}

// pathSegments splits a URL path into its non-empty segments.
func pathSegments(path string) []string {
	parts := strings.Split(path, "/")
	segments := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			segments = append(segments, part)
		}
	}
	return segments
}
