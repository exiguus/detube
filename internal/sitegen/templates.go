package sitegen

import (
	"fmt"
	"html/template"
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

// indexPage is the landing page: all channels and the newest videos.
type indexPage struct {
	pageBase
	Channels   []channelRow
	Newest     []videoRow
	VideoCount int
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

// videoPage is one video page with the player and the metadata.
type videoPage struct {
	pageBase
	Video       videoRow
	Description template.HTML
}

// otherPage is the other section page: the last downloaded video with an
// inline preview, all previously downloaded videos listed.
type otherPage struct {
	pageBase
	Last   *videoRow
	Videos []videoRow
}

// parseTemplates parses the page templates.
func parseTemplates() (*template.Template, error) {
	tmpl, err := template.New("detube").Parse(templateSource)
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
<header><nav><a class="brand" href="/index.html">detube</a><a href="/other/index.html">Other</a></nav></header>
<main>
{{ end }}
{{ define "foot" }}</main>
<footer>Generated {{ .Generated }} · {{ .Generator }}</footer>
</body>
</html>
{{ end }}
{{ define "player" }}<figure class="player">
{{ if .MediaURL }}<video controls preload="metadata"{{ if .Thumb }} poster="{{ .Thumb }}"{{ end }}>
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
<p class="muted">{{ .VideoCount }} videos · {{ len .Channels }} channels</p>
<h2>Channels</h2>
{{ if .Channels }}<ul class="channels">
{{ range .Channels }}<li>
{{ if .Avatar }}<img class="channel-avatar" src="{{ .Avatar }}" alt="" width="48" height="48" loading="lazy">{{ end }}
<span class="channel-summary"><a href="{{ .File }}">{{ .Name }}</a><br><span class="muted">{{ .VideoCount }} videos{{ if .LastArchivedAt }} · archived {{ .LastArchivedAt }}{{ end }}</span></span>
{{ if .WebpageURL }}<a class="ext" href="{{ .WebpageURL }}" rel="noopener">original</a>{{ end }}</li>
{{ end }}</ul>{{ else }}<p>No channels yet. Add channel URLs to <code>urls.txt</code> and run <code>detube run</code>.</p>{{ end }}
<h2>Newest videos</h2>
{{ if .Newest }}<div class="grid">
{{ range .Newest }}<figure class="card">
{{ if .Thumb }}<a href="{{ .File }}"><img src="{{ .Thumb }}" alt="" loading="lazy"></a>{{ end }}
<figcaption><a href="{{ .File }}">{{ .Title }}</a><br><span class="muted">{{ .Channel }} · {{ .UploadDate }} · {{ .Duration }}</span></figcaption>
</figure>
{{ end }}</div>{{ else }}<p class="muted">No videos archived yet.</p>{{ end }}
{{ template "foot" . }}{{ end }}
{{ define "channel" }}{{ template "head" . }}
<div class="channel-header">
{{ if .Channel.Avatar }}<img class="channel-avatar channel-avatar-large" src="{{ .Channel.Avatar }}" alt="" width="128" height="128">{{ end }}
<div><h1>{{ .Channel.Name }}</h1>
<p class="muted">{{ .Channel.VideoCount }} videos{{ if .Channel.LastArchivedAt }} · last archived {{ .Channel.LastArchivedAt }}{{ end }}{{ if .Channel.WebpageURL }} · <a href="{{ .Channel.WebpageURL }}" rel="noopener">original channel</a>{{ end }}</p></div>
</div>
{{ if .Description }}<h2>About</h2>
<div class="description">{{ .Description }}</div>{{ end }}
{{ if .Newest }}<h2>Latest video</h2>
{{ template "player" .Newest }}
<h2>All videos</h2>
{{ template "videolist" .Videos }}{{ else }}<p class="muted">No videos archived yet.</p>{{ end }}
{{ template "foot" . }}{{ end }}
{{ define "video" }}{{ template "head" . }}
<h1>{{ .Video.Title }}</h1>
{{ template "player" .Video }}
<table class="meta">
{{ if .Video.Channel }}<tr><th>Channel</th><td>{{ if .Video.ChannelFile }}<a href="{{ .Video.ChannelFile }}">{{ .Video.Channel }}</a>{{ else }}{{ .Video.Channel }}{{ end }}</td></tr>{{ end }}
{{ if .Video.UploadDate }}<tr><th>Uploaded</th><td>{{ .Video.UploadDate }}</td></tr>{{ end }}
{{ if .Video.Duration }}<tr><th>Duration</th><td>{{ .Video.Duration }}</td></tr>{{ end }}
{{ if .Video.DownloadedAt }}<tr><th>Archived</th><td>{{ .Video.DownloadedAt }}</td></tr>{{ end }}
{{ if .Video.WebpageURL }}<tr><th>Original</th><td><a href="{{ .Video.WebpageURL }}" rel="noopener">{{ .Video.WebpageURL }}</a></td></tr>{{ end }}
</table>
{{ if .Description }}<h2>Description</h2>
<div class="description">{{ .Description }}</div>{{ end }}
{{ template "foot" . }}{{ end }}
{{ define "other" }}{{ template "head" . }}
<h1>Other videos</h1>
<p class="muted">Single videos and playlists from <code>urls.txt</code>.</p>
{{ if .Last }}<h2>Last downloaded</h2>
{{ template "player" .Last }}{{ end }}
<h2>Previously downloaded</h2>
{{ template "videolist" .Videos }}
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
* { box-sizing: border-box; }
body {
  margin: 0;
  background: var(--bg);
  color: var(--fg);
  font: 16px/1.5 system-ui, -apple-system, "Segoe UI", sans-serif;
}
main { max-width: 64rem; margin: 0 auto; padding: 1rem 1.25rem 3rem; }
header { border-bottom: 1px solid var(--border); }
nav {
  max-width: 64rem; margin: 0 auto; padding: 0.75rem 1.25rem;
  display: flex; gap: 1.25rem; align-items: baseline;
}
nav a { color: var(--fg); text-decoration: none; }
nav a:hover { color: var(--accent); }
nav .brand { font-weight: 700; font-size: 1.15rem; }
a { color: var(--accent); }
h1 { font-size: 1.6rem; margin: 1.5rem 0 0.5rem; }
h2 {
  font-size: 1.2rem; margin: 2rem 0 0.75rem;
  border-bottom: 1px solid var(--border); padding-bottom: 0.25rem;
}
.muted { color: var(--muted); font-size: 0.875rem; }
ul.channels, ul.videos { list-style: none; padding: 0; margin: 0; }
ul.channels li, ul.videos li { padding: 0.4rem 0; border-bottom: 1px solid var(--border); }
ul.channels li { display: flex; align-items: center; gap: 0.75rem; }
.channel-summary { flex: 1; min-width: 0; }
.channel-avatar {
  width: 3rem; height: 3rem; flex: none; object-fit: cover;
  border-radius: 50%; background: var(--card); border: 1px solid var(--border);
}
.channel-header { display: flex; align-items: center; gap: 1rem; margin: 1.5rem 0 0.5rem; }
.channel-header h1 { margin: 0 0 0.25rem; }
.channel-avatar-large { width: 8rem; height: 8rem; }
ul.videos li .when { display: inline-block; min-width: 6.5rem; }
.grid {
  display: grid; gap: 1rem;
  grid-template-columns: repeat(auto-fill, minmax(15rem, 1fr));
}
.card {
  margin: 0; background: var(--card);
  border: 1px solid var(--border); border-radius: 0.5rem; overflow: hidden;
}
.card img { width: 100%; display: block; aspect-ratio: 16 / 9; object-fit: cover; }
.card figcaption { padding: 0.5rem 0.75rem; font-size: 0.9rem; }
.player { margin: 1rem 0; }
.player video { width: 100%; max-height: 70vh; background: #000; border-radius: 0.5rem; }
.player figcaption { margin-top: 0.5rem; }
table.meta { border-collapse: collapse; margin: 1rem 0; }
table.meta th {
  text-align: left; color: var(--muted); font-weight: 500;
  padding: 0.2rem 1rem 0.2rem 0; vertical-align: top;
}
table.meta td { padding: 0.2rem 0; word-break: break-all; }
.description { max-width: 45rem; }
code { background: var(--card); padding: 0.1rem 0.3rem; border-radius: 0.25rem; }
footer {
  max-width: 64rem; margin: 0 auto; padding: 1rem 1.25rem 2rem;
  color: var(--muted); font-size: 0.8rem; border-top: 1px solid var(--border);
}
.ext::after { content: " ↗"; }
`
