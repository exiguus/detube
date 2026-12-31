package sitegen

import (
	"fmt"
	"html/template"

	"github.com/exiguus/detube/internal/model"
)

// pageBase carries the data every page shares.
type pageBase struct {
	Title     string
	Generated string
	Generator string
	OGTitle   string
	OGImage   string
	OGURL     string
}

// indexPage is the landing page: newest videos, channels and other videos.
type indexPage struct {
	pageBase
	Channels    []channelRow
	Newest      []videoRow
	VideoCount  int
	OtherLast   *videoRow
	OtherVideos []videoRow
	OtherCount  int
}

// channelPage is one channel page: the newest video with an inline preview,
// all other videos listed and linked.
type channelPage struct {
	pageBase
	Channel     channelRow
	Description template.HTML
	Newest      *videoRow
	Videos      []videoRow
}

// videoPage is one video page with the player, metadata and channel
// navigation.
type videoPage struct {
	pageBase
	Video       videoRow
	Description template.HTML
	Newer       *videoRow
	Older       *videoRow
}

// statsPage is the statistics page: current usage and limits, the last
// archive run, archive totals and per-channel statistics.
type statsPage struct {
	pageBase
	Archive           *model.RunStatus
	RunDuration       string
	DataSize          string
	MediaSize         string
	MediaLimit        string
	KeepLimit         string
	VideoCount        int
	ChannelVideoCount int
	OtherVideoCount   int
	Channels          []channelRow
}

// parseTemplates parses the page templates.
func parseTemplates() (*template.Template, error) {
	functions := template.FuncMap{"plural": plural}
	tmpl, err := template.New("detube").Funcs(functions).Parse(templateSource)
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	return tmpl, nil
}

// templateSource holds all page templates. All links are site-absolute
// paths: the HTTP server serves the site at / and the media files at
// /media/, so pages only work when served from the server root.
const templateSource = `{{ define "head" }}<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow, noarchive">
<meta name="generator" content="{{ .Generator }}">
<meta name="date" content="{{ .Generated }}">
<title>{{ .Title }} · detube</title>
{{ if .OGTitle }}<meta property="og:title" content="{{ .OGTitle }}">
{{ end }}{{ if .OGImage }}<meta property="og:image" content="{{ .OGImage }}">
{{ end }}{{ if .OGURL }}<meta property="og:url" content="{{ .OGURL }}">
{{ end }}<link rel="icon" href="/favicon.ico" sizes="any">
<link rel="icon" href="/favicon.png" type="image/png">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<link rel="stylesheet" href="/style.css">
</head>
<body>
<a class="skip-link" href="#content">Skip to content</a>
<header><nav aria-label="Primary"><a class="brand" href="/">detube</a><a href="/stats/">Stats</a></nav></header>
<main id="content" tabindex="-1">
{{ end }}
{{ define "foot" }}</main>
<footer>Generated {{ .Generated }} · {{ .Generator }}</footer>
</body>
</html>
{{ end }}
{{ define "player" }}<figure class="player">
{{ if .MediaURL }}<video controls preload="{{ .Preload }}" aria-label="{{ .Title }}"{{ if and .Width .Height }} width="{{ .Width }}" height="{{ .Height }}"{{ end }}{{ if .Thumb }} poster="{{ .Thumb }}"{{ end }}>
<source src="{{ .MediaURL }}">
</video>{{ else }}<p class="muted">Media file missing.</p>{{ end }}
<figcaption><a href="{{ .File }}">{{ .Title }}</a>{{ if .When }} <span class="muted">{{ .When }} · {{ .Duration }}</span>{{ end }}</figcaption>
</figure>
{{ end }}
{{ define "videolist" }}{{ if . }}<ul class="videos">
{{ range . }}<li><span class="muted when">{{ .When }}</span> <a href="{{ .File }}">{{ .Title }}</a>{{ if .Duration }} <span class="muted">{{ .Duration }}</span>{{ end }}{{ if .Channel }} <span class="muted">· {{ .Channel }}</span>{{ end }}</li>
{{ end }}</ul>{{ else }}<p class="muted">No videos.</p>{{ end }}
{{ end }}
{{ define "index" }}{{ template "head" . }}
<h1>Your video archive</h1>
<p class="muted">{{ .VideoCount }} {{ plural .VideoCount "video" }} · {{ len .Channels }} {{ plural (len .Channels) "channel" }}</p>
<h2>Newest videos</h2>
{{ if .Newest }}<div class="grid">
{{ range .Newest }}<figure class="card">
{{ if .Thumb }}<a href="{{ .File }}"><img src="{{ .Thumb }}" alt="{{ .Title }}"{{ if and .ThumbWidth .ThumbHeight }} width="{{ .ThumbWidth }}" height="{{ .ThumbHeight }}"{{ end }} loading="lazy" decoding="async"></a>{{ end }}
<figcaption><a href="{{ .File }}">{{ .Title }}</a><br><span class="muted">{{ .Channel }} · {{ .UploadDate }} · {{ .Duration }}</span></figcaption>
</figure>
{{ end }}</div>{{ else }}<p class="muted">No videos archived yet.</p>{{ end }}
<h2>Channels</h2>
{{ if .Channels }}<ul class="channels">
{{ range .Channels }}<li>
{{ if .Avatar }}<img class="channel-avatar" src="{{ .Avatar }}" alt="" width="48" height="48" loading="lazy" decoding="async">{{ end }}
<span class="channel-summary"><a href="{{ .File }}">{{ .Name }}</a><br><span class="muted">{{ .VideoCount }} {{ plural .VideoCount "video" }} · {{ .MediaSize }}{{ if .LastArchivedAt }} · archived {{ .LastArchivedAt }}{{ end }}</span></span>
{{ if .WebpageURL }}<a class="ext" href="{{ .WebpageURL }}" rel="noopener" aria-label="Original channel: {{ .Name }}">original</a>{{ end }}</li>
{{ end }}</ul>{{ else }}<p>No channels yet. Add channel URLs to <code>urls.txt</code> and run <code>detube run</code>.</p>{{ end }}
<h2>Other videos{{ if .OtherCount }} ({{ .OtherCount }}){{ end }}</h2>
<p class="muted">Single videos and playlists from <code>urls.txt</code>.</p>
{{ if .OtherLast }}<h3>Last downloaded</h3>
{{ template "player" .OtherLast }}
{{ if .OtherVideos }}<h3>Previously downloaded</h3>
{{ template "videolist" .OtherVideos }}{{ end }}
{{ else }}<p class="muted">No other videos archived yet.</p>{{ end }}
{{ template "foot" . }}{{ end }}
{{ define "channel" }}{{ template "head" . }}
<div class="channel-header">
{{ if .Channel.Avatar }}<img class="channel-avatar channel-avatar-large" src="{{ .Channel.Avatar }}" alt="" width="128" height="128" loading="eager" decoding="async">{{ end }}
<div><h1>{{ .Channel.Name }}</h1>
<p class="muted">{{ .Channel.VideoCount }} {{ plural .Channel.VideoCount "video" }}{{ if .Channel.LastArchivedAt }} · last archived {{ .Channel.LastArchivedAt }}{{ end }}{{ if .Channel.WebpageURL }} · <a href="{{ .Channel.WebpageURL }}" rel="noopener" aria-label="Original channel: {{ .Channel.Name }}">original channel</a>{{ end }}</p></div>
</div>
{{ if .Newest }}<h2>Latest video</h2>
{{ template "player" .Newest }}
<h2>All videos</h2>
{{ template "videolist" .Videos }}{{ else }}<p class="muted">No videos archived yet.</p>{{ end }}
{{ if .Description }}<h2>About</h2>
<div class="description">{{ .Description }}</div>{{ end }}
{{ template "foot" . }}{{ end }}
{{ define "video" }}{{ template "head" . }}
{{ if or .Newer .Older }}<nav class="video-nav" aria-label="Channel video navigation">
{{ if .Newer }}<a class="prev" rel="prev" href="{{ .Newer.File }}" title="{{ .Newer.Title }}"><span class="video-nav-label">Prev:</span><span class="video-nav-title">{{ .Newer.Title }}</span></a>{{ end }}
{{ if .Older }}<a class="next" rel="next" href="{{ .Older.File }}" title="{{ .Older.Title }}"><span class="video-nav-label">Next:</span><span class="video-nav-title">{{ .Older.Title }}</span></a>{{ end }}
</nav>{{ end }}
<h1>{{ .Video.Title }}</h1>
{{ template "player" .Video }}
<table class="meta">
<tbody>
{{ if .Video.Channel }}<tr><th scope="row">Channel</th><td>{{ if .Video.ChannelFile }}<a href="{{ .Video.ChannelFile }}">{{ .Video.Channel }}</a>{{ else }}{{ .Video.Channel }}{{ end }}</td></tr>{{ end }}
{{ if .Video.UploadDate }}<tr><th scope="row">Uploaded</th><td>{{ .Video.UploadDate }}</td></tr>{{ end }}
{{ if .Video.Duration }}<tr><th scope="row">Duration</th><td>{{ .Video.Duration }}</td></tr>{{ end }}
{{ if .Video.DownloadedAt }}<tr><th scope="row">Archived</th><td>{{ .Video.DownloadedAt }}</td></tr>{{ end }}
{{ if .Video.WebpageURL }}<tr><th scope="row">Original</th><td><a href="{{ .Video.WebpageURL }}" rel="noopener">{{ .Video.WebpageURL }}</a></td></tr>{{ end }}
</tbody>
</table>
{{ if .Description }}<h2>Description</h2>
<div class="description">{{ .Description }}</div>{{ end }}
{{ template "foot" . }}{{ end }}
{{ define "stats" }}{{ template "head" . }}
<h1>Statistics</h1>
<section class="usage" aria-labelledby="usage-heading">
<h2 id="usage-heading">Current usage and limits</h2>
<table class="meta usage-table"><tbody>
<tr><th scope="row">Data directory</th><td>{{ .DataSize }} <span class="muted">(file sizes before this rebuild)</span></td></tr>
<tr><th scope="row">Downloaded media</th><td>{{ .MediaSize }} / {{ .MediaLimit }} <span class="muted">(video/audio files; DETUBE_MAX_TOTAL_SIZE_GB)</span></td></tr>
<tr><th scope="row">Archive totals</th><td>{{ .VideoCount }} {{ plural .VideoCount "video" }} ({{ .ChannelVideoCount }} {{ plural .ChannelVideoCount "channel video" }}, {{ .OtherVideoCount }} {{ plural .OtherVideoCount "other video" }}) · {{ len .Channels }} {{ plural (len .Channels) "channel" }}</td></tr>
<tr><th scope="row">Per-channel keep limit</th><td>{{ .KeepLimit }} <span class="muted">(DETUBE_MAX_KEEP_PER_CHANNEL)</span></td></tr>
</tbody></table>
</section>
<h2>Last archive run</h2>
{{ if .Archive }}<table class="meta"><tbody>
<tr><th scope="row">Result</th><td>{{ if .Archive.OK }}ok{{ else }}failed{{ end }}</td></tr>
<tr><th scope="row">Started</th><td>{{ .Archive.Started }}</td></tr>
<tr><th scope="row">Finished</th><td>{{ .Archive.Finished }}</td></tr>
{{ if .RunDuration }}<tr><th scope="row">Duration</th><td>{{ .RunDuration }}</td></tr>{{ end }}
<tr><th scope="row">Channels processed</th><td>{{ .Archive.Channels }}</td></tr>
<tr><th scope="row">Channels deferred</th><td>{{ .Archive.ChannelsDeferred }}</td></tr>
<tr><th scope="row">Other URLs</th><td>{{ .Archive.OtherURLs }}</td></tr>
<tr><th scope="row">Videos before / after</th><td>{{ .Archive.VideosBefore }} / {{ .Archive.VideosAfter }}</td></tr>
<tr><th scope="row">New videos</th><td>{{ .Archive.VideosNew }}</td></tr>
<tr><th scope="row">Pruned videos</th><td>{{ .Archive.VideosPruned }}</td></tr>
<tr><th scope="row">Failed URLs</th><td>{{ .Archive.FailedURLs }}</td></tr>
<tr><th scope="row">Skipped lines</th><td>{{ .Archive.SkippedLines }}</td></tr>
{{ if .Archive.Error }}<tr><th scope="row">Error</th><td>{{ .Archive.Error }}</td></tr>{{ end }}
</tbody></table>{{ else }}<p class="muted">No archive run recorded yet. Run <code>detube archive</code> or <code>detube run</code>.</p>{{ end }}
<h2>Channels ({{ len .Channels }})</h2>
{{ if .Channels }}<div class="table-scroll"><table class="stats-table">
<thead><tr><th scope="col">Channel</th><th scope="col">Media</th><th scope="col">Videos</th><th scope="col">Keep limit</th></tr></thead>
<tbody>{{ range .Channels }}<tr>
<td>{{ if .Avatar }}<img class="channel-avatar stats-avatar" src="{{ .Avatar }}" alt="" width="40" height="40" loading="lazy" decoding="async">{{ end }}<a href="{{ .File }}">{{ .Name }}</a></td>
<td>{{ .MediaSize }}</td><td>{{ .VideoCount }}</td><td>{{ $.KeepLimit }}</td>
</tr>{{ end }}</tbody>
</table></div>{{ else }}<p class="muted">No channels archived yet.</p>{{ end }}
{{ template "foot" . }}{{ end }}
`

// robotsTXT forbids all crawlers: the archive is private.
const robotsTXT = "User-agent: *\nDisallow: /\n"

// styleCSS is the shared stylesheet of the generated site (dark theme).
const styleCSS = `:root {
  --bg: #14161a;
  --fg: #e8e6e3;
  --muted: #9aa0a6;
  --accent: #7ab8ff;
  --card: #1d2126;
  --border: #2c3138;
}

* {
  box-sizing: border-box;
}

body {
  margin: 0;
  background: var(--bg);
  color: var(--fg);
  font:
    16px/1.5 system-ui,
    -apple-system,
    "Segoe UI",
    sans-serif;
}

main {
  max-width: 64rem;
  margin: 0 auto;
  padding: 1rem 1.25rem 3rem;
}

header {
  border-bottom: 1px solid var(--border);
}

header nav {
  max-width: 64rem;
  margin: 0 auto;
  padding: 0.75rem 1.25rem;
  display: flex;
  gap: 1.25rem;
  align-items: baseline;
}

a {
  color: var(--accent);
}

header nav a {
  color: var(--fg);
  text-decoration: none;
}

header nav a:hover {
  color: var(--accent);
}

header nav .brand {
  font-weight: 700;
  font-size: 1.15rem;
}

:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 3px;
}

.skip-link {
  position: absolute;
  top: -4rem;
  left: 1rem;
  z-index: 1;
  padding: 0.5rem 0.75rem;
  background: var(--card);
  color: var(--accent);
}

.skip-link:focus {
  top: 1rem;
}

h1 {
  font-size: 1.6rem;
  margin: 1.5rem 0 0.5rem;
}

h2 {
  font-size: 1.2rem;
  margin: 2rem 0 0.75rem;
  border-bottom: 1px solid var(--border);
  padding-bottom: 0.25rem;
}

h3 {
  font-size: 1rem;
  margin: 1.5rem 0 0.5rem;
}

.muted {
  color: var(--muted);
  font-size: 0.875rem;
}

ul.channels,
ul.videos {
  list-style: none;
  padding: 0;
  margin: 0;
}

ul.channels li,
ul.videos li {
  padding: 0.4rem 0;
  border-bottom: 1px solid var(--border);
}

ul.channels li {
  display: flex;
  align-items: center;
  gap: 0.75rem;
}

.channel-summary {
  flex: 1;
  min-width: 0;
}

.channel-avatar {
  width: 3rem;
  height: 3rem;
  flex: none;
  object-fit: cover;
  border-radius: 50%;
  background: var(--card);
  border: 1px solid var(--border);
}

.channel-header {
  display: flex;
  align-items: center;
  gap: 1rem;
  margin: 1.5rem 0 0.5rem;
}

.channel-header h1 {
  margin: 0 0 0.25rem;
}

.channel-avatar-large {
  width: 8rem;
  height: 8rem;
}

ul.videos li .when {
  display: inline-block;
  min-width: 6.5rem;
}

.grid {
  display: grid;
  gap: 1rem;
  grid-template-columns: repeat(auto-fill, minmax(15rem, 1fr));
}

.card {
  margin: 0;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 0.5rem;
  overflow: hidden;
}

.card img {
  width: 100%;
  height: auto;
  display: block;
  aspect-ratio: 16 / 9;
  object-fit: cover;
}

.card figcaption {
  padding: 0.5rem 0.75rem;
  font-size: 0.9rem;
}

.player {
  margin: 1rem 0;
}

.player video {
  width: 100%;
  height: auto;
  max-height: 70vh;
  background: #000;
  border-radius: 0.5rem;
}

.player figcaption {
  margin-top: 0.5rem;
}

.video-nav {
  display: flex;
  flex-wrap: nowrap;
  gap: 1rem;
  justify-content: space-between;
  margin: 1rem 0;
}

.video-nav a {
  display: flex;
  flex: 1 1 0;
  gap: 0.35rem;
  min-width: 0;
  max-width: 50%;
  overflow: hidden;
}

.video-nav .next {
  margin-left: auto;
  justify-content: flex-end;
  text-align: right;
}

.video-nav-label {
  flex: none;
}

.video-nav-title {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.meta {
  border-collapse: collapse;
  margin: 1rem 0;
}

.meta th {
  text-align: left;
  color: var(--muted);
  font-weight: 500;
  padding: 0.2rem 1rem 0.2rem 0;
  vertical-align: top;
}

.meta td {
  padding: 0.2rem 0;
  word-break: break-all;
}

.usage-table {
  width: 100%;
}

.table-scroll {
  overflow-x: auto;
}

.stats-table {
  border-collapse: collapse;
  width: 100%;
}

.stats-table th,
.stats-table td {
  padding: 0.5rem;
  border-bottom: 1px solid var(--border);
  text-align: left;
  vertical-align: middle;
}

.stats-table th {
  color: var(--muted);
  font-weight: 500;
}

.stats-table th:not(:first-child),
.stats-table td:not(:first-child) {
  text-align: right;
}

.stats-avatar {
  width: 2.5rem;
  height: 2.5rem;
  margin-right: 0.5rem;
  vertical-align: middle;
}

.description {
  max-width: 45rem;
}

code {
  background: var(--card);
  padding: 0.1rem 0.3rem;
  border-radius: 0.25rem;
}

footer {
  max-width: 64rem;
  margin: 0 auto;
  padding: 1rem 1.25rem 2rem;
  color: var(--muted);
  font-size: 0.8rem;
  border-top: 1px solid var(--border);
}

.ext::after {
  content: " ↗";
}
`
