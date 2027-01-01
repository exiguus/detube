// Package miniflux imports YouTube URLs from Miniflux feed subscriptions.
package miniflux

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/exiguus/detube/internal/urls"
)

const (
	MaxImportURLs = 10

	feedsPath           = "/v1/feeds"
	authHeader          = "X-Auth-Token"
	acceptHeader        = "Accept"
	jsonContentType     = "application/json"
	requestTimeout      = 15 * time.Second
	maxFeedsResponseLen = 4 * 1024 * 1024
	youtubeFeedPath     = "/feeds/videos.xml"
)

// Feed is the subset of a Miniflux feed needed to find its YouTube URL.
type Feed struct {
	FeedURL string `json:"feed_url"`
	SiteURL string `json:"site_url"`
}

// ImportResult describes one Miniflux import; Skipped counts feeds without a
// usable YouTube URL plus candidates rejected by the URL-file append.
type ImportResult struct {
	Added      int
	Deferred   int
	Skipped    int
	Resolved   int
	Unresolved int
}

// PlaylistResolver returns the sole channel ID represented by a playlist.
type PlaylistResolver func(ctx context.Context, playlistURL string) (channelID string, ok bool, err error)

// Client reads feed subscriptions from one Miniflux instance.
type Client struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

// NewClient returns a Miniflux API client; the API key is sent only in the
// X-Auth-Token header, never in logs or request URLs.
func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		apiKey:  apiKey,
		client: &http.Client{
			Transport:     nil,
			CheckRedirect: noRedirect,
			Jar:           nil,
			Timeout:       requestTimeout,
		},
	}
}

func (c *Client) Feeds(ctx context.Context) ([]Feed, error) {
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+feedsPath, nil)
	if reqErr != nil {
		return nil, fmt.Errorf("build miniflux feeds request: %w", requestCause(reqErr))
	}
	req.Header.Set(acceptHeader, jsonContentType)
	req.Header.Set(authHeader, c.apiKey)
	resp, doErr := c.client.Do(req)
	if doErr != nil {
		return nil, fmt.Errorf("fetch miniflux feeds: %w", requestCause(doErr))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch miniflux feeds: unexpected HTTP status %s", resp.Status)
	}
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxFeedsResponseLen+1))
	if readErr != nil {
		return nil, fmt.Errorf("read miniflux feeds response: %w", readErr)
	}
	if len(data) > maxFeedsResponseLen {
		return nil, fmt.Errorf("miniflux feeds response exceeds %d bytes", maxFeedsResponseLen)
	}
	var feeds []Feed
	if decodeErr := json.Unmarshal(data, &feeds); decodeErr != nil {
		return nil, fmt.Errorf("decode miniflux feeds response: %w", decodeErr)
	}
	return feeds, nil
}

// Import appends at most limit new YouTube URLs from the feeds to urlFile; it
// does not start an archive run.
func Import(ctx context.Context, client *Client, urlFile string, limit int) (ImportResult, error) {
	return ImportWithResolver(ctx, client, urlFile, limit, nil)
}

// ImportWithResolver additionally converts playlists with one verified channel.
func ImportWithResolver(
	ctx context.Context,
	client *Client,
	urlFile string,
	limit int,
	resolver PlaylistResolver,
) (ImportResult, error) {
	result := ImportResult{Added: 0, Deferred: 0, Skipped: 0, Resolved: 0, Unresolved: 0}
	if client == nil {
		return result, errors.New("miniflux client is nil")
	}
	if limit <= 0 {
		return result, errors.New("miniflux import limit must be positive")
	}
	feeds, err := client.Feeds(ctx)
	if err != nil {
		return result, err
	}
	candidates := ExtractYouTubeURLs(feeds)
	var entryResolver urls.EntryResolver
	if resolver != nil {
		entryResolver = func(ctx context.Context, entry urls.Entry) (urls.Entry, bool, error) {
			channelID, resolved, resolveErr := resolver(ctx, entry.URL)
			if resolveErr != nil || !resolved {
				return entry, false, resolveErr
			}
			if !ValidChannelID(channelID) {
				return entry, false, nil
			}
			channelEntry, classifyErr := urls.Classify("https://www.youtube.com/channel/" + channelID)
			if classifyErr != nil {
				return entry, false, fmt.Errorf("classify resolved channel: %w", classifyErr)
			}
			return channelEntry, true, nil
		}
	}
	appended, appendErr := urls.AppendYouTubeWithResolver(ctx, urlFile, candidates, limit, entryResolver)
	result = ImportResult{
		Added:      appended.Added,
		Deferred:   appended.Deferred,
		Skipped:    appended.Skipped + len(feeds) - len(candidates),
		Resolved:   appended.Resolved,
		Unresolved: appended.Unresolved,
	}
	if appendErr != nil {
		return result, fmt.Errorf("append imported urls: %w", appendErr)
	}
	return result, nil
}

// ExtractYouTubeURLs returns at most one usable YouTube URL per feed (site
// URL preferred, feed URL as fallback); videos.xml feed URLs are converted
// to their channel, user or playlist page.
func ExtractYouTubeURLs(feeds []Feed) []string {
	extracted := make([]string, 0, len(feeds))
	for _, feed := range feeds {
		for _, rawURL := range []string{feed.SiteURL, feed.FeedURL} {
			candidate, ok := youtubeCandidate(rawURL)
			if !ok {
				continue
			}
			extracted = append(extracted, candidate)
			break
		}
	}
	return extracted
}

func youtubeCandidate(rawURL string) (string, bool) {
	parsed, err := parseFeedURL(rawURL)
	if err != nil || parsed.User != nil || !isYouTubeHost(parsed.Hostname()) {
		return "", false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", false
	}
	feedPath := strings.TrimRight(parsed.Path, "/")
	if strings.EqualFold(feedPath, youtubeFeedPath) {
		converted, ok := convertYouTubeFeed(parsed)
		if !ok {
			return "", false
		}
		parsed = converted
	}
	parsed.Fragment = ""
	entry, classifyErr := urls.Classify(parsed.String())
	if classifyErr != nil || !urls.IsYouTube(entry.URL) || !usefulYouTubeURL(entry) {
		return "", false
	}
	if entry.Kind == urls.KindChannel {
		parsed.RawQuery = ""
		entry, classifyErr = urls.Classify(parsed.String())
		if classifyErr != nil {
			return "", false
		}
	}
	return entry.URL, true
}

// parseFeedURL parses a feed field and defaults a missing scheme to HTTPS.
func parseFeedURL(rawURL string) (*url.URL, error) {
	candidate := strings.TrimSpace(rawURL)
	if candidate == "" {
		return nil, errors.New("empty feed url")
	}
	if !strings.Contains(candidate, "://") {
		candidate = "https://" + candidate
	}
	parsed, err := url.Parse(candidate)
	if err != nil {
		return nil, fmt.Errorf("parse feed url: %w", err)
	}
	if parsed.Host == "" {
		return nil, errors.New("feed url has no host")
	}
	return parsed, nil
}

func isYouTubeHost(host string) bool {
	host = strings.ToLower(host)
	return host == "youtube.com" || strings.HasSuffix(host, ".youtube.com") ||
		host == "youtu.be" || strings.HasSuffix(host, ".youtu.be")
}

// convertYouTubeFeed converts YouTube's XML feed endpoint to a page URL the
// classifier and yt-dlp runner understand.
func convertYouTubeFeed(feedURL *url.URL) (*url.URL, bool) {
	query := feedURL.Query()
	converted := &url.URL{Scheme: "https", Host: "www.youtube.com"}
	switch {
	case validFeedID(query.Get("channel_id")):
		converted.Path = "/channel/" + query.Get("channel_id")
	case validFeedID(query.Get("user")):
		converted.Path = "/user/" + query.Get("user")
	case validFeedID(query.Get("playlist_id")):
		converted.Path = "/playlist"
		converted.RawQuery = url.Values{"list": []string{query.Get("playlist_id")}}.Encode()
	default:
		return nil, false
	}
	return converted, true
}

// validFeedID restricts feed identifiers to the characters used by YouTube
// channel, user and playlist IDs, preventing path or query injection.
func validFeedID(id string) bool {
	if id == "" {
		return false
	}
	for _, char := range id {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '_' || char == '-' {
			continue
		}
		return false
	}
	return true
}

// ValidChannelID reports whether id is a safe YouTube channel identifier.
// It reuses validFeedID's character set, which covers YouTube channel IDs.
func ValidChannelID(id string) bool {
	return len(id) > 2 && strings.HasPrefix(id, "UC") && validFeedID(id)
}

// requestError hides network addresses and request details while retaining
// the original cause for errors.Is and errors.As.
type requestError struct {
	cause error
}

func (e *requestError) Error() string {
	return "request failed (network details suppressed)"
}

func (e *requestError) Unwrap() error {
	return e.cause
}

// requestCause prevents connection errors from exposing private instance
// details in logs or status.md.
func requestCause(err error) error {
	return &requestError{cause: err}
}

// noRedirect prevents the API token from being forwarded to another origin.
func noRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// usefulYouTubeURL rejects empty YouTube roots and unconverted XML endpoints;
// other classified YouTube pages remain eligible for the existing other section.
func usefulYouTubeURL(entry urls.Entry) bool {
	parsed, err := url.Parse(entry.URL)
	if err != nil {
		return false
	}
	path := strings.TrimRight(parsed.Path, "/")
	return path != "" && !strings.EqualFold(path, youtubeFeedPath)
}
