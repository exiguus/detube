package sitegen

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/exiguus/detube/internal/humanize"
	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

// Limits are the archive limits displayed on the statistics page.
type Limits struct {
	MaxTotalSizeGB    float64
	MaxKeepPerChannel int
}

// siteMetrics is the filesystem and last-run snapshot for one site build.
type siteMetrics struct {
	archiveStatus     *model.RunStatus
	dataBytes         int64
	mediaBytes        int64
	channelMediaBytes map[string]int64
	limits            Limits
}

// siteData holds everything loaded from the markdown files and the metrics
// snapshot for one build.
type siteData struct {
	channels     []channelRow
	videos       []*model.Video
	bodies       map[string]string
	thumbs       map[string]string
	media        map[string]mediaMetadata
	channelFiles map[string]string
	generated    string
	metrics      siteMetrics
}

// channelRow is one channel as shown on the landing and channel pages.
type channelRow struct {
	ID             string
	Name           string
	Description    string
	Avatar         string
	File           string
	URL            string
	WebpageURL     string
	VideoCount     int
	MediaBytes     int64
	MediaSize      string
	LastArchivedAt string
}

// videoRow is one video as shown in lists, cards and players. File, Thumb
// and MediaURL are site-absolute paths ("/videos/...", "/thumbs/...",
// "/media/..."); When is the display date, which depends on the page
// context (upload date on channel pages, download date on the other page).
type videoRow struct {
	ID           string
	Title        string
	Channel      string
	ChannelFile  string
	When         string
	Duration     string
	File         string
	Thumb        string
	ThumbWidth   int
	ThumbHeight  int
	MediaURL     string
	Width        int
	Height       int
	Preload      string
	WebpageURL   string
	UploadDate   string
	DownloadedAt string
}

const (
	preloadNone     = "none"
	preloadMetadata = "metadata"
)

// newSiteData builds the site data from the stored channels, video docs and
// metrics snapshot. Channels that have videos but no metadata file (e.g.
// deleted by hand) get a synthesized minimal entry so they still receive a
// page. Video counts are computed from the videos, not trusted from the
// metadata files.
func newSiteData(
	channels []*model.Channel,
	docs []storage.VideoDoc,
	generated string,
	metrics siteMetrics,
) *siteData {
	videos := make([]*model.Video, 0, len(docs))
	bodies := make(map[string]string, len(docs))
	for _, doc := range docs {
		videos = append(videos, doc.Video)
		bodies[doc.Video.ID] = doc.Body
	}
	byID := make(map[string]*model.Channel, len(channels))
	for _, channel := range channels {
		byID[channel.ID] = channel
	}
	counts := make(map[string]int)
	for _, video := range videos {
		// Only channel-section videos count toward a channel and
		// synthesize missing channel entries: a video posted via the
		// other section belongs to that section alone.
		if video.ChannelID == "" || video.Section != model.SectionChannel {
			continue
		}
		counts[video.ChannelID]++
		if _, ok := byID[video.ChannelID]; !ok {
			byID[video.ChannelID] = &model.Channel{
				Type:           model.TypeChannel,
				ID:             video.ChannelID,
				Name:           video.Channel,
				Description:    "",
				URL:            "",
				WebpageURL:     "",
				VideosTabURL:   "",
				AvatarURL:      "",
				AvatarFile:     "",
				VideoCount:     0,
				FirstSeen:      "",
				LastArchivedAt: "",
			}
		}
	}
	rows := make([]channelRow, 0, len(byID))
	channelFiles := make(map[string]string, len(byID))
	for _, channel := range byID {
		name := channel.Name
		if name == "" {
			name = channel.ID
		}
		file := "/" + channelsDirName + "/" + storage.SanitizeName(channel.ID) + ".html"
		channelFiles[channel.ID] = file
		mediaBytes := metrics.channelMediaBytes[storage.SanitizeName(channel.ID)]
		rows = append(rows, channelRow{
			ID:             channel.ID,
			Name:           name,
			Description:    channel.Description,
			Avatar:         "",
			File:           file,
			URL:            channel.URL,
			WebpageURL:     channel.WebpageURL,
			VideoCount:     counts[channel.ID],
			MediaBytes:     mediaBytes,
			MediaSize:      humanize.Bytes(float64(mediaBytes)),
			LastArchivedAt: shortDate(channel.LastArchivedAt),
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		left := strings.ToLower(rows[i].Name)
		right := strings.ToLower(rows[j].Name)
		if left == right {
			return rows[i].ID < rows[j].ID
		}
		return left < right
	})
	return &siteData{
		channels:     rows,
		videos:       videos,
		bodies:       bodies,
		thumbs:       map[string]string{},
		media:        map[string]mediaMetadata{},
		channelFiles: channelFiles,
		generated:    generated,
		metrics:      metrics,
	}
}

// buildVideoRow builds the display row of one video. when is the display
// date chosen by the calling page.
func buildVideoRow(video *model.Video, data *siteData, when string) videoRow {
	mediaURL := ""
	if video.MediaFile != "" {
		mediaURL = "/" + video.MediaFile
	}
	metadata := data.media[video.ID]
	return videoRow{
		ID:           video.ID,
		Title:        video.Title,
		Channel:      video.Channel,
		ChannelFile:  data.channelFiles[video.ChannelID],
		When:         when,
		Duration:     formatDuration(video.Duration),
		File:         "/" + videosDirName + "/" + storage.SanitizeName(video.ID) + ".html",
		Thumb:        data.thumbs[video.ID],
		ThumbWidth:   metadata.thumbnail.width,
		ThumbHeight:  metadata.thumbnail.height,
		MediaURL:     mediaURL,
		Width:        metadata.video.width,
		Height:       metadata.video.height,
		Preload:      preloadNone,
		WebpageURL:   video.WebpageURL,
		UploadDate:   video.UploadDate,
		DownloadedAt: shortDate(video.DownloadedAt),
	}
}

// videosOfChannel returns the channel-section videos of one channel
// (unsorted). Videos of the other section never appear on channel pages.
func videosOfChannel(videos []*model.Video, channelID string) []*model.Video {
	out := make([]*model.Video, 0)
	for _, video := range videos {
		if video.ChannelID == channelID && video.Section == model.SectionChannel {
			out = append(out, video)
		}
	}
	return out
}

// videosOfSection returns the videos of one archive section (unsorted).
func videosOfSection(videos []*model.Video, section string) []*model.Video {
	out := make([]*model.Video, 0)
	for _, video := range videos {
		if video.Section == section {
			out = append(out, video)
		}
	}
	return out
}

// mixedNewestVideos returns up to limit channel-section videos, interleaving
// channels in the supplied display order. Each round takes the next newest
// video from every channel; exhausted channels are skipped. Other-section
// videos are excluded even when their metadata names a channel.
func mixedNewestVideos(videos []*model.Video, channels []channelRow, limit int) []*model.Video {
	if limit <= 0 {
		return nil
	}
	byChannel := make(map[string][]*model.Video)
	for _, video := range videos {
		if video.Section != model.SectionChannel || video.ChannelID == "" {
			continue
		}
		byChannel[video.ChannelID] = append(byChannel[video.ChannelID], video)
	}
	for channelID := range byChannel {
		sortNewest(byChannel[channelID])
	}
	out := make([]*model.Video, 0, limit)
	for index := 0; len(out) < limit; index++ {
		added := false
		for _, channel := range channels {
			group := byChannel[channel.ID]
			if index >= len(group) {
				continue
			}
			out = append(out, group[index])
			added = true
			if len(out) == limit {
				break
			}
		}
		if !added {
			break
		}
	}
	return out
}

// sortNewest sorts videos by upload date descending, then download date
// descending, then ID ascending. Videos without an upload date sort last.
func sortNewest(videos []*model.Video) {
	sort.Slice(videos, func(i, j int) bool {
		left, right := videos[i], videos[j]
		if left.UploadDate != right.UploadDate {
			return left.UploadDate > right.UploadDate
		}
		if left.DownloadedAt != right.DownloadedAt {
			return left.DownloadedAt > right.DownloadedAt
		}
		return left.ID < right.ID
	})
}

// sortDownloaded sorts videos by download date descending, then upload date
// descending, then ID ascending.
func sortDownloaded(videos []*model.Video) {
	sort.Slice(videos, func(i, j int) bool {
		left, right := videos[i], videos[j]
		if left.DownloadedAt != right.DownloadedAt {
			return left.DownloadedAt > right.DownloadedAt
		}
		if left.UploadDate != right.UploadDate {
			return left.UploadDate > right.UploadDate
		}
		return left.ID < right.ID
	})
}

const (
	secondsPerMinute = 60
	secondsPerHour   = 3600
)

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

// shortDate shortens an RFC3339 timestamp to its date part (YYYY-MM-DD).
func shortDate(timestamp string) string {
	const dateLen = 10
	if len(timestamp) >= dateLen {
		return timestamp[:dateLen]
	}
	return timestamp
}

// formatGiB formats a configured GiB limit without exponent notation. Values
// up to zero mean the limit is disabled.
func formatGiB(value float64) string {
	if value <= 0 {
		return "off"
	}
	return strconv.FormatFloat(value, 'f', -1, 64) + " GiB"
}

// plural returns word unchanged for a count of one and with an s otherwise.
func plural(count int, word string) string {
	if count == 1 {
		return word
	}
	return word + "s"
}

// keepLimitText formats the per-channel video keep limit for display.
func keepLimitText(limit int) string {
	if limit <= 0 {
		return "off"
	}
	return strconv.Itoa(limit) + " " + plural(limit, "video")
}

// runDuration returns the elapsed whole seconds of an archive run as m:ss or
// h:mm:ss. Missing, invalid or negative timestamps yield an empty string.
func runDuration(status *model.RunStatus) string {
	if status == nil {
		return ""
	}
	started, startErr := time.Parse(time.RFC3339, status.Started)
	finished, finishErr := time.Parse(time.RFC3339, status.Finished)
	if startErr != nil || finishErr != nil || finished.Before(started) {
		return ""
	}
	seconds := int64(finished.Sub(started) / time.Second)
	if seconds == 0 {
		return "0:00"
	}
	return formatDuration(int(seconds))
}
