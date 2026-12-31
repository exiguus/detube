// Package ytdlp invokes the yt-dlp binary and parses the JSON metadata it
// produces (--dump-single-json listings and --write-info-json files). All
// download behavior (format, subtitles, rate limits) is configured through
// the user-editable yt-dlp.conf file, see DefaultConf.
package ytdlp

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// InfoJSON is the subset of a yt-dlp info.json document (--write-info-json,
// --dump-single-json for a single video) that detube needs. Unknown fields are
// ignored.
type InfoJSON struct {
	ID           string  `json:"id"`
	Title        string  `json:"title"`
	Channel      string  `json:"channel"`
	ChannelID    string  `json:"channel_id"`
	ChannelURL   string  `json:"channel_url"`
	Uploader     string  `json:"uploader"`
	UploaderID   string  `json:"uploader_id"`
	UploadDate   string  `json:"upload_date"`
	Timestamp    int64   `json:"timestamp"`
	Duration     float64 `json:"duration"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	WebpageURL   string  `json:"webpage_url"`
	OriginalURL  string  `json:"original_url"`
	Ext          string  `json:"ext"`
	Description  string  `json:"description"`
	Availability string  `json:"availability"`
	LiveStatus   string  `json:"live_status"`
	Type         string  `json:"_type"`
}

// PlaylistJSON is the subset of a yt-dlp flat-playlist listing
// (--flat-playlist --dump-single-json) for a channel tab.
type PlaylistJSON struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Channel     string          `json:"channel"`
	ChannelID   string          `json:"channel_id"`
	ChannelURL  string          `json:"channel_url"`
	Uploader    string          `json:"uploader"`
	UploaderID  string          `json:"uploader_id"`
	WebpageURL  string          `json:"webpage_url"`
	OriginalURL string          `json:"original_url"`
	Description string          `json:"description"`
	Thumbnails  []ThumbnailJSON `json:"thumbnails"`
	Type        string          `json:"_type"`
	Entries     []PlaylistEntry `json:"entries"`
}

// ThumbnailJSON is one image in a yt-dlp listing. Channel listings mix wide
// banner images with square avatars, so all discriminating fields are kept.
type ThumbnailJSON struct {
	URL        string  `json:"url"`
	ID         string  `json:"id"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	Preference float64 `json:"preference"`
}

// PlaylistEntry is one video entry of a flat-playlist listing.
type PlaylistEntry struct {
	ID           string  `json:"id"`
	Title        string  `json:"title"`
	URL          string  `json:"url"`
	Duration     float64 `json:"duration"`
	LiveStatus   string  `json:"live_status"`
	Availability string  `json:"availability"`
}

// ParseInfoJSON parses one info.json document.
func ParseInfoJSON(data []byte) (*InfoJSON, error) {
	var info InfoJSON
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("parse info json: %w", err)
	}
	return &info, nil
}

// ParsePlaylistJSON parses one flat-playlist listing document.
func ParsePlaylistJSON(data []byte) (*PlaylistJSON, error) {
	var listing PlaylistJSON
	if err := json.Unmarshal(data, &listing); err != nil {
		return nil, fmt.Errorf("parse playlist json: %w", err)
	}
	return &listing, nil
}

// ChannelName returns the best available channel display name.
func (p *PlaylistJSON) ChannelName() string {
	if p.Channel != "" {
		return p.Channel
	}
	if p.Uploader != "" {
		return p.Uploader
	}
	return p.Title
}

// ChannelIDOr returns the channel ID, falling back to the playlist ID (for
// channel tabs yt-dlp reports both as the channel ID).
func (p *PlaylistJSON) ChannelIDOr() string {
	if p.ChannelID != "" {
		return p.ChannelID
	}
	return p.ID
}

// avatarTargetWidth is the smallest square avatar width that gives the site
// enough resolution for its largest avatar display on high-DPI screens.
// Keep it in sync with sitegen's maxAvatarDimension.
const avatarTargetWidth = 256

// AvatarURL returns the channel avatar, never a channel banner. A sized
// square image is preferred, choosing the smallest one at least 256px wide
// to avoid downloading an unnecessarily large original. The uncropped avatar
// is the fallback when no large enough square image is advertised.
func (p *PlaylistJSON) AvatarURL() string {
	uncropped := ""
	bestURL := ""
	bestWidth := 0
	for _, thumb := range p.Thumbnails {
		if thumb.URL == "" {
			continue
		}
		id := strings.ToLower(thumb.ID)
		if strings.Contains(id, "banner") {
			continue
		}
		if strings.Contains(id, "avatar") && uncropped == "" {
			uncropped = thumb.URL
		}
		if thumb.Width <= 0 || thumb.Width != thumb.Height {
			continue
		}
		if bestURL == "" || betterAvatarWidth(thumb.Width, bestWidth) {
			bestURL = thumb.URL
			bestWidth = thumb.Width
		}
	}
	if bestWidth >= avatarTargetWidth {
		return bestURL
	}
	if uncropped != "" {
		return uncropped
	}
	return bestURL
}

// betterAvatarWidth reports whether candidate is a better avatar size than
// current: sufficient sizes win, then the smallest sufficient size, then the
// largest insufficient size.
func betterAvatarWidth(candidate, current int) bool {
	if candidate >= avatarTargetWidth && current < avatarTargetWidth {
		return true
	}
	if candidate >= avatarTargetWidth {
		return candidate < current
	}
	return candidate > current
}

// Name returns the best available channel name of a video info document.
func (i *InfoJSON) Name() string {
	if i.Channel != "" {
		return i.Channel
	}
	return i.Uploader
}

// Date returns the upload date normalized to YYYY-MM-DD. It prefers the
// YYYYMMDD upload_date field and falls back to the unix timestamp.
func (i *InfoJSON) Date() string {
	if normalized := NormalizeUploadDate(i.UploadDate); normalized != "" {
		return normalized
	}
	if i.Timestamp > 0 {
		return time.Unix(i.Timestamp, 0).UTC().Format(dateLayout)
	}
	return ""
}

// dateLayout is the ISO date format used for normalized upload dates.
const dateLayout = "2006-01-02"

// yyyymmddLayout is the date format of the yt-dlp upload_date field.
const yyyymmddLayout = "20060102"

// NormalizeUploadDate converts a yt-dlp upload_date (YYYYMMDD) to YYYY-MM-DD.
// Empty or unparseable input yields an empty string.
func NormalizeUploadDate(raw string) string {
	if raw == "" {
		return ""
	}
	parsed, err := time.Parse(yyyymmddLayout, raw)
	if err != nil {
		return ""
	}
	return parsed.Format(dateLayout)
}
