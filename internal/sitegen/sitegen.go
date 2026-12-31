// Package sitegen generates the static website from the markdown metadata:
// a landing page with all channels and the newest videos, one page per
// channel and per video, and the "other" section page. Video files are not
// copied into the site; pages link to the /media/ paths the HTTP server
// serves from the data directory. Thumbnails are converted to WebP and
// copied into the site.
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
	otherDirName    = "other"
	thumbsDirName   = "thumbs"
	avatarsDirName  = "avatars"

	// landingNewestLimit is the number of newest videos shown on the
	// landing page.
	landingNewestLimit = 5

	generatedLayout = "2006-01-02 15:04 MST"
)

// Generator builds the static website from the markdown data files.
type Generator struct {
	store   *storage.Store
	logger  *slog.Logger
	now     func() time.Time
	baseURL string
}

// NewGenerator returns a Generator using the current time. baseURL is the
// public URL of the site, used for absolute OpenGraph URLs.
func NewGenerator(store *storage.Store, logger *slog.Logger, baseURL string) *Generator {
	return NewGeneratorWithClock(store, logger, time.Now, baseURL)
}

// NewGeneratorWithClock returns a Generator with a custom clock (used in
// tests).
func NewGeneratorWithClock(
	store *storage.Store,
	logger *slog.Logger,
	now func() time.Time,
	baseURL string,
) *Generator {
	if now == nil {
		now = time.Now
	}
	return &Generator{store: store, logger: logger, now: now, baseURL: baseURL}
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
	if rerr := os.RemoveAll(g.store.SiteDir()); rerr != nil {
		return fmt.Errorf("clean site directory: %w", rerr)
	}
	if merr := os.MkdirAll(g.store.SiteDir(), dirPerm); merr != nil {
		return fmt.Errorf("create site directory: %w", merr)
	}
	tmpl, err := parseTemplates()
	if err != nil {
		return fmt.Errorf("parse templates: %w", err)
	}
	data := newSiteData(channels, docs, g.now().UTC().Format(generatedLayout))
	thumbs, err := g.writeThumbs(data.videos)
	if err != nil {
		return err
	}
	data.thumbs = thumbs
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
		{name: "other", run: func() error { return g.writeOther(tmpl, data) }},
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

// writeIndex writes the landing page: all channels and the newest videos.
func (g *Generator) writeIndex(tmpl *template.Template, data *siteData) error {
	rows := make([]videoRow, 0, landingNewestLimit)
	for _, video := range newestVideos(data.videos, landingNewestLimit) {
		rows = append(rows, buildVideoRow(video, data, video.UploadDate))
	}
	page := indexPage{
		pageBase: pageBase{
			Title:     "Archive",
			Generated: data.generated,
			Generator: version.Generator,
			OGTitle:   "",
			OGImage:   "",
			OGURL:     "",
		},
		Channels:   data.channels,
		Newest:     rows,
		VideoCount: len(data.videos),
	}
	if err := g.writePage(tmpl, "index", indexFileName, page); err != nil {
		return fmt.Errorf("write index page: %w", err)
	}
	return nil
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

// writeVideos writes one page per video with the player and the metadata.
func (g *Generator) writeVideos(tmpl *template.Template, data *siteData) error {
	for _, video := range data.videos {
		row := buildVideoRow(video, data, video.UploadDate)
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
		}
		relPath := videosDirName + "/" + storage.SanitizeName(video.ID) + ".html"
		if err := g.writePage(tmpl, "video", relPath, page); err != nil {
			return fmt.Errorf("write video page %s: %w", video.ID, err)
		}
	}
	return nil
}

// writeOther writes the other section page: the last downloaded video with
// an inline preview player, all previously downloaded videos listed.
func (g *Generator) writeOther(tmpl *template.Template, data *siteData) error {
	videos := videosOfSection(data.videos, model.SectionOther)
	sortDownloaded(videos)
	rows := make([]videoRow, 0, len(videos))
	for _, video := range videos {
		rows = append(rows, buildVideoRow(video, data, shortDate(video.DownloadedAt)))
	}
	page := otherPage{
		pageBase: pageBase{
			Title:     "Other videos",
			Generated: data.generated,
			Generator: version.Generator,
			OGTitle:   "",
			OGImage:   "",
			OGURL:     "",
		},
		Last:   nil,
		Videos: nil,
	}
	if len(rows) > 0 {
		first := rows[0]
		page.Last = &first
		page.Videos = rows[1:]
	}
	relPath := otherDirName + "/" + indexFileName
	if err := g.writePage(tmpl, "other", relPath, page); err != nil {
		return fmt.Errorf("write other page: %w", err)
	}
	return nil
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
