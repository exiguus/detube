package urls

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	schemeHTTP      = "http"
	schemeHTTPS     = "https"
	youtubeRootHost = "youtube.com"
	youtubeHost     = "www.youtube.com"
	youtuBeHost     = "youtu.be"
)

// IsYouTube reports whether raw is an HTTP(S) YouTube or youtu.be URL. A
// missing scheme is treated as HTTPS, matching Classify.
func IsYouTube(raw string) bool {
	parsed, err := parseAbsoluteURL(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return false
	}
	if parsed.Scheme != schemeHTTP && parsed.Scheme != schemeHTTPS {
		return false
	}
	return isYouTubeHostname(parsed.Hostname())
}

func parseAbsoluteURL(raw string) (*url.URL, error) {
	candidate := strings.TrimSpace(raw)
	if candidate == "" {
		return nil, errors.New("empty url")
	}
	if !strings.Contains(candidate, "://") {
		candidate = schemeHTTPS + "://" + candidate
	}
	parsed, err := url.Parse(candidate)
	if err != nil {
		return nil, fmt.Errorf("parse url: %w", err)
	}
	return parsed, nil
}

func isYouTubeHostname(host string) bool {
	switch canonicalImportHostname(host) {
	case youtubeHost, youtuBeHost:
		return true
	default:
		return false
	}
}

// canonicalImportHostname maps YouTube host variants to one comparison and
// import host. Other host names are only lowercased.
func canonicalImportHostname(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	switch {
	case host == youtuBeHost || strings.HasSuffix(host, "."+youtuBeHost):
		return youtuBeHost
	case host == youtubeRootHost || strings.HasSuffix(host, "."+youtubeRootHost):
		return youtubeHost
	default:
		return host
	}
}

// entryKey returns a canonical comparison key: channel roots and their
// videos tab share a key, distinct tabs remain distinct, and common YouTube
// video URL forms share a video-ID key.
func entryKey(entry Entry) string {
	parsed, err := url.Parse(entry.ArchiveURL)
	if err != nil {
		return entry.ArchiveURL
	}
	parsed.Fragment = ""
	if !isYouTubeHostname(parsed.Hostname()) {
		parsed.Scheme = strings.ToLower(parsed.Scheme)
		parsed.Host = strings.ToLower(parsed.Host)
		parsed.RawQuery = parsed.Query().Encode()
		return parsed.String()
	}
	parsed.Scheme = schemeHTTPS
	parsed.Host = canonicalImportHostname(parsed.Hostname())
	parsed.Path = canonicalImportPath(parsed.Path, entry.Kind)
	if entry.Kind == KindOther {
		if key, ok := canonicalVideoKey(parsed); ok {
			return key
		}
	}
	parsed.RawQuery = canonicalImportQuery(parsed, entry.Kind)
	return parsed.String()
}

// canonicalImportPath normalizes trailing slashes and YouTube handle case.
// Channel IDs, user names and video IDs remain case-sensitive.
func canonicalImportPath(path, kind string) string {
	trimmed := strings.TrimRight(path, "/")
	if kind != KindChannel {
		return trimmed
	}
	segments := pathSegments(trimmed)
	if len(segments) == 0 {
		return trimmed
	}
	if strings.HasPrefix(segments[0], "@") {
		segments[0] = "@" + strings.ToLower(strings.TrimPrefix(segments[0], "@"))
	}
	return "/" + strings.Join(segments, "/")
}

// canonicalImportQuery removes tracking from comparison keys; video IDs are
// already handled by canonicalVideoKey and channel queries are irrelevant.
func canonicalImportQuery(parsed *url.URL, kind string) string {
	if kind == KindChannel {
		return ""
	}
	query := parsed.Query()
	stripTrackingParameters(query)
	if isPlaylistPage(parsed) {
		// A start time has no meaning for a playlist subscription itself.
		query.Del("t")
	}
	return query.Encode()
}

// isPlaylistPage reports whether parsed identifies a playlist subscription,
// rather than a video that merely carries a playlist context.
func isPlaylistPage(parsed *url.URL) bool {
	return strings.TrimRight(parsed.Path, "/") == "/playlist" && parsed.Query().Get("list") != ""
}

// canonicalVideoKey maps watch, youtu.be, shorts, embed and live URLs with
// the same video ID to one key; a playlist ID is retained so distinct
// playlist contexts are never collapsed.
func canonicalVideoKey(parsed *url.URL) (string, bool) {
	id := youtubeVideoID(parsed)
	if id == "" {
		return "", false
	}
	query := url.Values{"v": []string{id}}
	if list := parsed.Query().Get("list"); list != "" {
		query.Set("list", list)
	}
	return schemeHTTPS + "://" + youtubeHost + "/watch?" + query.Encode(), true
}

// youtubeVideoID extracts an ID only from URL forms that identify one video.
func youtubeVideoID(parsed *url.URL) string {
	path := strings.TrimRight(parsed.Path, "/")
	if canonicalImportHostname(parsed.Hostname()) == youtuBeHost {
		segments := pathSegments(path)
		if len(segments) > 0 {
			return segments[0]
		}
		return ""
	}
	segments := pathSegments(path)
	if len(segments) == 0 {
		return ""
	}
	switch segments[0] {
	case "watch":
		return parsed.Query().Get("v")
	case "shorts", "embed", "live":
		if len(segments) > 1 {
			return segments[1]
		}
	}
	return ""
}

// cleanImportedEntry canonicalizes newly written YouTube URLs and removes
// fragments and known tracking parameters, while preserving meaningful query
// values such as playlist IDs and video start times.
func cleanImportedEntry(entry Entry) Entry {
	parsed, err := url.Parse(entry.URL)
	if err != nil || !isYouTubeHostname(parsed.Hostname()) {
		return entry
	}
	parsed.Scheme = schemeHTTPS
	parsed.Host = canonicalImportHostname(parsed.Hostname())
	parsed.Fragment = ""
	parsed.Path = canonicalImportPath(parsed.Path, entry.Kind)
	parsed.RawQuery = canonicalImportQuery(parsed, entry.Kind)
	cleaned, classifyErr := Classify(parsed.String())
	if classifyErr != nil {
		return entry
	}
	return cleaned
}

// ChannelIDFromPlaylistID extracts a channel ID from deterministic YouTube
// playlist ID patterns (UU, UULF, UUSH, UULV, UUMO). Longer prefixes are
// checked first so UULF matches before UU. Returns empty for unrecognized
// patterns; the caller must validate the result.
func ChannelIDFromPlaylistID(playlistID string) string {
	for _, prefix := range []string{"UULF", "UUSH", "UULV", "UUMO", "UU"} {
		if strings.HasPrefix(playlistID, prefix) {
			return "UC" + playlistID[len(prefix):]
		}
	}
	return ""
}

// stripTrackingParameters removes common share/analytics parameters without
// removing video, playlist or start-time parameters.
func stripTrackingParameters(query url.Values) {
	for key := range query {
		normalized := strings.ToLower(key)
		if normalized == "feature" || normalized == "si" || normalized == "app" ||
			normalized == "ab_channel" || normalized == "gclid" || normalized == "fbclid" ||
			strings.HasPrefix(normalized, "utm_") {
			query.Del(key)
		}
	}
}
