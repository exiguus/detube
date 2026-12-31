// Package sitegen generates the static website from markdown metadata and a
// pre-rebuild filesystem metrics snapshot: a landing page with 6 newest
// channel-mixed videos, channels and other videos, one page per channel and per video with
// top-of-content Prev/Next navigation, and a statistics page. Video files are not copied
// into the site; pages link to the /media/ paths the HTTP server serves from
// the data directory. Thumbnails and avatars are converted to WebP.
package sitegen

import (
	"bytes"
	"fmt"
	"html/template"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/exiguus/detube/internal/humanize"
	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
	"github.com/exiguus/detube/internal/version"
)

const (
	dirPerm  = 0o755
	filePerm = 0o644

	styleFileName  = "style.css"
	robotsFileName = "robots.txt"
	indexFileName  = "index.html"

	channelsDirName = "channels"
	videosDirName   = "videos"
	statsDirName    = "stats"
	thumbsDirName   = "thumbs"
	avatarsDirName  = "avatars"

	// landingNewestLimit is the number of channel-mixed videos shown on the
	// landing page.
	landingNewestLimit = 6

	generatedLayout = "2006-01-02 15:04 MST"
)

// Generator builds the static website from the markdown data files.
type Generator struct {
	store   *storage.Store
	logger  *slog.Logger
	now     func() time.Time
	baseURL string
	limits  Limits
}

// NewGenerator returns a Generator using the current time. baseURL is the
// public URL of the site, used for absolute OpenGraph URLs. limits are shown
// on the statistics page.
func NewGenerator(
	store *storage.Store,
	logger *slog.Logger,
	baseURL string,
	limits Limits,
) *Generator {
	return NewGeneratorWithClock(store, logger, time.Now, baseURL, limits)
}

// NewGeneratorWithClock returns a Generator with a custom clock (used in
// tests).
func NewGeneratorWithClock(
	store *storage.Store,
	logger *slog.Logger,
	now func() time.Time,
	baseURL string,
	limits Limits,
) *Generator {
	if now == nil {
		now = time.Now
	}
	return &Generator{
		store: store, logger: logger, now: now, baseURL: baseURL, limits: limits,
	}
}

// Generate rebuilds the whole static website from the current markdown data.
// The site directory is rebuilt from scratch so stale pages disappear.
func (g *Generator) Generate() error {
	channels, err := g.store.ListChannels()
	if err != nil {
		return fmt.Errorf("list channels: %w", err)
	}
	docs, err := g.store.ListVideoDocs()
	if err != nil {
		return fmt.Errorf("list videos: %w", err)
	}
	metrics, merr := g.loadMetrics()
	if merr != nil {
		return fmt.Errorf("load site metrics: %w", merr)
	}
	if rerr := os.RemoveAll(g.store.SiteDir()); rerr != nil {
		return fmt.Errorf("clean site directory: %w", rerr)
	}
	if dirErr := os.MkdirAll(g.store.SiteDir(), dirPerm); dirErr != nil {
		return fmt.Errorf("create site directory: %w", dirErr)
	}
	tmpl, err := parseTemplates()
	if err != nil {
		return fmt.Errorf("parse templates: %w", err)
	}
	data := newSiteData(channels, docs, g.now().UTC().Format(generatedLayout), metrics)
	thumbs, err := g.writeThumbs(data.videos)
	if err != nil {
		return err
	}
	data.thumbs = thumbs
	data.media = g.loadMediaMetadata(data.videos, thumbs)
	avatars, err := g.writeAvatars(channels)
	if err != nil {
		return err
	}
	for index := range data.channels {
		data.channels[index].Avatar = avatars[data.channels[index].ID]
	}
	if werr := g.writeAll(tmpl, data); werr != nil {
		return werr
	}
	if g.logger != nil {
		g.logger.Info("generated static site",
			slog.String("dir", g.store.SiteDir()),
			slog.Int("channels", len(data.channels)),
			slog.Int("videos", len(data.videos)))
	}
	return nil
}

// loadMetrics snapshots the last archive report and filesystem sizes. Generate
// calls it before removing the old site directory, so the data-directory size
// includes the previous build and never depends on the page being written.
func (g *Generator) loadMetrics() (siteMetrics, error) {
	metrics := siteMetrics{
		archiveStatus:     nil,
		dataBytes:         0,
		mediaBytes:        0,
		channelMediaBytes: nil,
		limits:            g.limits,
	}
	status, _, err := g.store.LoadArchiveStatus()
	if err != nil {
		return metrics, fmt.Errorf("load archive status: %w", err)
	}
	metrics.archiveStatus = status
	dataBytes, derr := g.store.DataSizeBytes()
	if derr != nil {
		return metrics, fmt.Errorf("measure data size: %w", derr)
	}
	metrics.dataBytes = dataBytes
	mediaBytes, merr := g.store.MediaSizeBytes()
	if merr != nil {
		return metrics, fmt.Errorf("measure media size: %w", merr)
	}
	metrics.mediaBytes = mediaBytes
	channelBytes, cerr := g.store.ChannelMediaSizes()
	if cerr != nil {
		return metrics, fmt.Errorf("measure channel sizes: %w", cerr)
	}
	metrics.channelMediaBytes = channelBytes
	return metrics, nil
}

// writeAll writes every page of the website.
func (g *Generator) writeAll(tmpl *template.Template, data *siteData) error {
	steps := []struct {
		name string
		run  func() error
	}{
		{name: "style", run: g.writeStyle},
		{name: "robots", run: g.writeRobots},
		{name: "icons", run: g.writeIcons},
		{name: "index", run: func() error { return g.writeIndex(tmpl, data) }},
		{name: "channels", run: func() error { return g.writeChannels(tmpl, data) }},
		{name: "videos", run: func() error { return g.writeVideos(tmpl, data) }},
		{name: "stats", run: func() error { return g.writeStats(tmpl, data) }},
	}
	for _, step := range steps {
		if err := step.run(); err != nil {
			return fmt.Errorf("write %s: %w", step.name, err)
		}
	}
	return nil
}

// writePage renders one template into a file below the site directory.
func (g *Generator) writePage(tmpl *template.Template, name, relPath string, data any) error {
	path := filepath.Join(g.store.SiteDir(), relPath)
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return fmt.Errorf("create directory for %s: %w", path, err)
	}
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	if terr := tmpl.ExecuteTemplate(file, name, data); terr != nil {
		return fmt.Errorf("render template %s into %s: %w", name, path, terr)
	}
	return nil
}

// writeStyle writes the shared stylesheet.
func (g *Generator) writeStyle() error {
	path := filepath.Join(g.store.SiteDir(), styleFileName)
	if err := os.WriteFile(path, []byte(styleCSS), filePerm); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// writeRobots writes the robots.txt that forbids all crawlers.
func (g *Generator) writeRobots() error {
	path := filepath.Join(g.store.SiteDir(), robotsFileName)
	if err := os.WriteFile(path, []byte(robotsTXT), filePerm); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// writeIndex writes the landing page: channel-mixed newest videos, all
// channels and the other-section preview and download list.
func (g *Generator) writeIndex(tmpl *template.Template, data *siteData) error {
	rows := make([]videoRow, 0, landingNewestLimit)
	for _, video := range mixedNewestVideos(data.videos, data.channels, landingNewestLimit) {
		rows = append(rows, buildVideoRow(video, data, video.UploadDate))
	}
	otherRows := downloadedRows(videosOfSection(data.videos, model.SectionOther), data)
	page := indexPage{
		pageBase: pageBase{
			Title:     "Archive",
			Generated: data.generated,
			Generator: version.Generator,
			OGTitle:   "",
			OGImage:   "",
			OGURL:     "",
		},
		Channels:    data.channels,
		Newest:      rows,
		VideoCount:  len(data.videos),
		OtherLast:   nil,
		OtherVideos: nil,
		OtherCount:  len(otherRows),
	}
	if len(otherRows) > 0 {
		page.OtherLast = &otherRows[0]
		page.OtherVideos = otherRows[1:]
	}
	if err := g.writePage(tmpl, "index", indexFileName, page); err != nil {
		return fmt.Errorf("write index page: %w", err)
	}
	return nil
}

// downloadedRows builds video rows in last-downloaded-first order.
func downloadedRows(videos []*model.Video, data *siteData) []videoRow {
	sortDownloaded(videos)
	rows := make([]videoRow, 0, len(videos))
	for _, video := range videos {
		rows = append(rows, buildVideoRow(video, data, shortDate(video.DownloadedAt)))
	}
	return rows
}

// writeChannels writes one page per channel: the newest video with an inline
// preview player, all other videos listed and linked.
func (g *Generator) writeChannels(tmpl *template.Template, data *siteData) error {
	for _, channel := range data.channels {
		videos := videosOfChannel(data.videos, channel.ID)
		sortNewest(videos)
		rows := make([]videoRow, 0, len(videos))
		for _, video := range videos {
			rows = append(rows, buildVideoRow(video, data, video.UploadDate))
		}
		page := channelPage{
			pageBase: pageBase{
				Title:     channel.Name,
				Generated: data.generated,
				Generator: version.Generator,
				OGTitle:   "",
				OGImage:   "",
				OGURL:     "",
			},
			Channel:     channel,
			Description: renderMarkdown(channel.Description),
			Newest:      nil,
			Videos:      nil,
		}
		if len(rows) > 0 {
			first := rows[0]
			page.Newest = &first
			page.Videos = rows[1:]
		}
		relPath := channelsDirName + "/" + storage.SanitizeName(channel.ID) + ".html"
		if err := g.writePage(tmpl, "channel", relPath, page); err != nil {
			return fmt.Errorf("write channel page %s: %w", channel.ID, err)
		}
	}
	return nil
}

// writeVideos writes one page per video with the player, metadata and
// top-of-content Prev/Next navigation within the same channel.
func (g *Generator) writeVideos(tmpl *template.Template, data *siteData) error {
	neighbors := channelVideoNeighbors(data.videos)
	for _, video := range data.videos {
		row := buildVideoRow(video, data, video.UploadDate)
		row.Preload = preloadMetadata
		pair := neighbors[video.ID]
		page := videoPage{
			pageBase: pageBase{
				Title:     video.Title,
				Generated: data.generated,
				Generator: version.Generator,
				OGTitle:   video.Title,
				OGImage:   g.absoluteURL(row.Thumb),
				OGURL:     g.absoluteURL(row.File),
			},
			Video:       row,
			Description: renderMarkdown(data.bodies[video.ID]),
			Newer:       videoRowPointer(pair.newer, data),
			Older:       videoRowPointer(pair.older, data),
		}
		relPath := videosDirName + "/" + storage.SanitizeName(video.ID) + ".html"
		if err := g.writePage(tmpl, "video", relPath, page); err != nil {
			return fmt.Errorf("write video page %s: %w", video.ID, err)
		}
	}
	return nil
}

// videoNeighbors holds the adjacent videos in newest-first channel order.
type videoNeighbors struct {
	newer *model.Video
	older *model.Video
}

// channelVideoNeighbors groups channel-section videos by channel, sorts each
// group newest first and records each video's adjacent neighbors.
func channelVideoNeighbors(videos []*model.Video) map[string]videoNeighbors {
	byChannel := make(map[string][]*model.Video)
	for _, video := range videos {
		if video.Section != model.SectionChannel || video.ChannelID == "" {
			continue
		}
		byChannel[video.ChannelID] = append(byChannel[video.ChannelID], video)
	}
	neighbors := make(map[string]videoNeighbors)
	for _, channelVideos := range byChannel {
		sortNewest(channelVideos)
		for index, video := range channelVideos {
			pair := videoNeighbors{newer: nil, older: nil}
			if index > 0 {
				pair.newer = channelVideos[index-1]
			}
			if index+1 < len(channelVideos) {
				pair.older = channelVideos[index+1]
			}
			neighbors[video.ID] = pair
		}
	}
	return neighbors
}

// videoRowPointer builds a row pointer for an optional neighboring video.
func videoRowPointer(video *model.Video, data *siteData) *videoRow {
	if video == nil {
		return nil
	}
	row := buildVideoRow(video, data, video.UploadDate)
	return &row
}

// writeStats writes the statistics page: current usage and limits at the top,
// the last archive run, current totals and per-channel media/video counts.
func (g *Generator) writeStats(tmpl *template.Template, data *siteData) error {
	channelVideos, otherVideos := sectionCounts(data.videos)
	status := data.metrics.archiveStatus
	page := statsPage{
		pageBase: pageBase{
			Title:     "Statistics",
			Generated: data.generated,
			Generator: version.Generator,
			OGTitle:   "",
			OGImage:   "",
			OGURL:     "",
		},
		Archive:           status,
		RunDuration:       runDuration(status),
		DataSize:          humanize.Bytes(float64(data.metrics.dataBytes)),
		MediaSize:         humanize.Bytes(float64(data.metrics.mediaBytes)),
		MediaLimit:        formatGiB(data.metrics.limits.MaxTotalSizeGB),
		KeepLimit:         keepLimitText(data.metrics.limits.MaxKeepPerChannel),
		VideoCount:        len(data.videos),
		ChannelVideoCount: channelVideos,
		OtherVideoCount:   otherVideos,
		Channels:          data.channels,
	}
	relPath := statsDirName + "/" + indexFileName
	if err := g.writePage(tmpl, "stats", relPath, page); err != nil {
		return fmt.Errorf("write stats page: %w", err)
	}
	return nil
}

// sectionCounts returns the number of channel-section and other-section
// videos. Unknown sections are not counted in either group.
func sectionCounts(videos []*model.Video) (int, int) {
	channelVideos := 0
	otherVideos := 0
	for _, video := range videos {
		switch video.Section {
		case model.SectionChannel:
			channelVideos++
		case model.SectionOther:
			otherVideos++
		}
	}
	return channelVideos, otherVideos
}

// absoluteURL prefixes a site-absolute path with the configured public base
// URL so link previews can fetch it. It returns an empty string when no base
// URL is configured or the path is empty.
func (g *Generator) absoluteURL(path string) string {
	if g.baseURL == "" || path == "" {
		return ""
	}
	return strings.TrimSuffix(g.baseURL, "/") + path
}

// renderMarkdown converts markdown to HTML. Raw HTML in the source is
// omitted by goldmark's default (safe) renderer, so video descriptions
// cannot inject markup into the generated pages.
func renderMarkdown(source string) template.HTML {
	//nolint:gosec // goldmark's default renderer omits raw HTML, so the output is sanitized.
	return template.HTML(renderMarkdownString(source))
}

// renderMarkdownString is renderMarkdown returning a plain string. GFM
// extensions (tables, strikethrough, linkify) are enabled; raw HTML stays
// omitted.
func renderMarkdownString(source string) string {
	if strings.TrimSpace(source) == "" {
		return ""
	}
	var buf bytes.Buffer
	md := goldmark.New(goldmark.WithExtensions(extension.GFM))
	if err := md.Convert([]byte(source), &buf); err != nil {
		return ""
	}
	return buf.String()
}
