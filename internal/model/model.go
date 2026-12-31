// Package model defines the data types stored as markdown files with YAML
// frontmatter. All persistent state of detube lives in these structures.
package model

// Document types stored in the data directory.
const (
	TypeChannel       = "channel"
	TypeVideo         = "video"
	TypeRunStatus     = "run_status"
	TypeArchiveStatus = "archive_status"
	TypeNotifyState   = "notify_state"
)

// Video sections: which part of the archive a video belongs to. SectionChannel
// videos are archived as part of a channel, SectionOther videos were posted
// as single video or playlist URLs.
const (
	SectionChannel = "channel"
	SectionOther   = "other"
)

// Channel is an archived video channel, stored in channels/<channel_id>.md.
// The channel page of the generated website is built from this file plus the
// video files that reference the channel ID.
type Channel struct {
	Type           string `json:"type"             yaml:"type"`
	ID             string `json:"id"               yaml:"id"`
	Name           string `json:"name"             yaml:"name"`
	Description    string `json:"description"      yaml:"description"`
	URL            string `json:"url"              yaml:"url"`
	WebpageURL     string `json:"webpage_url"      yaml:"webpage_url"`
	VideosTabURL   string `json:"videos_tab_url"   yaml:"videos_tab_url"`
	AvatarURL      string `json:"avatar_url"       yaml:"avatar_url"`
	AvatarFile     string `json:"avatar_file"      yaml:"avatar_file"`
	VideoCount     int    `json:"video_count"      yaml:"video_count"`
	FirstSeen      string `json:"first_seen"       yaml:"first_seen"`
	LastArchivedAt string `json:"last_archived_at" yaml:"last_archived_at"`
}

// Video is one archived video, stored in videos/<video_id>.md. The markdown
// body holds the video description as plain text. MediaFile and
// ThumbnailFile are paths relative to the data directory.
type Video struct {
	Type          string `json:"type"           yaml:"type"`
	ID            string `json:"id"             yaml:"id"`
	Title         string `json:"title"          yaml:"title"`
	Section       string `json:"section"        yaml:"section"`
	ChannelID     string `json:"channel_id"     yaml:"channel_id"`
	Channel       string `json:"channel"        yaml:"channel"`
	UploadDate    string `json:"upload_date"    yaml:"upload_date"`
	Duration      int    `json:"duration"       yaml:"duration"`
	WebpageURL    string `json:"webpage_url"    yaml:"webpage_url"`
	MediaFile     string `json:"media_file"     yaml:"media_file"`
	ThumbnailFile string `json:"thumbnail_file" yaml:"thumbnail_file"`
	DownloadedAt  string `json:"downloaded_at"  yaml:"downloaded_at"`
}

// RunStatus records the outcome of the last executed command (status.md) or
// the last archive run (archive-status.md). Archive statuses additionally
// carry the run counters; the omitempty fields stay absent from ordinary
// command statuses.
type RunStatus struct {
	Type             string `json:"type"                        yaml:"type"`
	Command          string `json:"command"                     yaml:"command"`
	Started          string `json:"started"                     yaml:"started"`
	Finished         string `json:"finished"                    yaml:"finished"`
	OK               bool   `json:"ok"                          yaml:"ok"`
	Error            string `json:"error"                       yaml:"error"`
	Channels         int    `json:"channels,omitempty"          yaml:"channels,omitempty"`
	ChannelsDeferred int    `json:"channels_deferred,omitempty" yaml:"channels_deferred,omitempty"`
	OtherURLs        int    `json:"other_urls,omitempty"        yaml:"other_urls,omitempty"`
	VideosBefore     int    `json:"videos_before,omitempty"     yaml:"videos_before,omitempty"`
	VideosAfter      int    `json:"videos_after,omitempty"      yaml:"videos_after,omitempty"`
	VideosNew        int    `json:"videos_new,omitempty"        yaml:"videos_new,omitempty"`
	VideosPruned     int    `json:"videos_pruned,omitempty"     yaml:"videos_pruned,omitempty"`
	FailedURLs       int    `json:"failed_urls,omitempty"       yaml:"failed_urls,omitempty"`
	SkippedLines     int    `json:"skipped_lines,omitempty"     yaml:"skipped_lines,omitempty"`
}

// NotifyState records what the Telegram notifier has already sent
// (notify-state.md in the data directory): daily digests only contain videos
// that were not notified yet, and the size warning is repeated at most once
// per 24 hours.
type NotifyState struct {
	Type              string   `json:"type"                 yaml:"type"`
	SentIDs           []string `json:"sent_ids"             yaml:"sent_ids"`
	LastDigestAt      string   `json:"last_digest_at"       yaml:"last_digest_at"`
	LastSizeWarningAt string   `json:"last_size_warning_at" yaml:"last_size_warning_at"`
}
