// Package sitegen generates the static website from markdown metadata.
package sitegen

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

	landingNewestLimit = 6

	generatedLayout = "2006-01-02 15:04 MST"
)

// Generator builds the static website. Builds are serialized per instance;
// host scripts serialize separate processes.
type Generator struct {
	store    *storage.Store
	logger   *slog.Logger
	now      func() time.Time
	baseURL  string
	limits   Limits
	mu       sync.Mutex
	buildDir string
	rename   func(oldPath, newPath string) error
}

// NewGenerator uses the current time. baseURL is the public site URL for
// absolute OpenGraph URLs; limits are shown on the statistics page.
func NewGenerator(
	store *storage.Store,
	logger *slog.Logger,
	baseURL string,
	limits Limits,
) *Generator {
	return NewGeneratorWithClock(store, logger, time.Now, baseURL, limits)
}

// NewGeneratorWithClock returns a Generator with a custom clock.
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
		mu: sync.Mutex{}, buildDir: "", rename: os.Rename,
	}
}

// Generate rebuilds the site in a sibling directory and activates it only
// after every page and image succeeds. The previous site remains available
// during the build and is restored if activation fails.
func (g *Generator) Generate() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	root := g.store.Root()
	if err := os.MkdirAll(root, dirPerm); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	defer g.pruneImageCache()
	tempDir, err := os.MkdirTemp(root, ".site-new-*")
	if err != nil {
		return fmt.Errorf("create temporary site directory: %w", err)
	}
	g.buildDir = tempDir
	defer func() {
		g.buildDir = ""
		if tempDir != "" {
			_ = os.RemoveAll(tempDir)
		}
	}()
	if chmodErr := os.Chmod(tempDir, dirPerm); chmodErr != nil {
		return fmt.Errorf("set temporary site directory permissions: %w", chmodErr)
	}
	channelCount, videoCount, err := g.generateBuild()
	if err != nil {
		return err
	}
	if swapErr := g.swapSite(tempDir); swapErr != nil {
		return swapErr
	}
	tempDir = ""
	if g.logger != nil {
		g.logger.Info("generated static site",
			slog.String("dir", g.store.SiteDir()),
			slog.Int("channels", channelCount),
			slog.Int("videos", videoCount))
	}
	return nil
}

func (g *Generator) generateBuild() (int, int, error) {
	channels, err := g.store.ListChannels()
	if err != nil {
		return 0, 0, fmt.Errorf("list channels: %w", err)
	}
	docs, err := g.store.ListVideoDocs()
	if err != nil {
		return 0, 0, fmt.Errorf("list videos: %w", err)
	}
	metrics, merr := g.loadMetrics()
	if merr != nil {
		return 0, 0, fmt.Errorf("load site metrics: %w", merr)
	}
	tmpl, err := parseTemplates()
	if err != nil {
		return 0, 0, fmt.Errorf("parse templates: %w", err)
	}
	data := newSiteData(channels, docs, g.now().UTC().Format(generatedLayout), metrics)
	thumbs, err := g.writeThumbs(data.videos)
	if err != nil {
		return 0, 0, err
	}
	data.thumbs = thumbs
	data.media = g.loadMediaMetadata(data.videos, thumbs)
	avatars, err := g.writeAvatars(channels)
	if err != nil {
		return 0, 0, err
	}
	for index := range data.channels {
		data.channels[index].Avatar = avatars[data.channels[index].ID]
	}
	if werr := g.writeAll(tmpl, data); werr != nil {
		return 0, 0, werr
	}
	return len(data.channels), len(data.videos), nil
}

func reserveOldDir(root string) (string, error) {
	path, err := os.MkdirTemp(root, ".site-old-*")
	if err != nil {
		return "", fmt.Errorf("reserve previous site directory: %w", err)
	}
	if removeErr := os.RemoveAll(path); removeErr != nil {
		return "", fmt.Errorf("prepare previous site directory: %w", removeErr)
	}
	return path, nil
}

// swapSite activates tempDir and removes the previous site only after the
// new directory is in place. Two renames avoid exposing partial files; the
// rollback path restores the old directory when activation fails.
func (g *Generator) swapSite(tempDir string) error {
	root := g.store.Root()
	siteDir := g.store.SiteDir()
	oldDir := ""
	if _, statErr := os.Stat(siteDir); statErr == nil {
		reserved, reserveErr := reserveOldDir(root)
		if reserveErr != nil {
			return reserveErr
		}
		oldDir = reserved
		if rerr := g.rename(siteDir, oldDir); rerr != nil {
			return fmt.Errorf("set aside previous site: %w", rerr)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("stat current site: %w", statErr)
	}
	if rerr := g.rename(tempDir, siteDir); rerr != nil {
		activationErr := fmt.Errorf("activate new site: %w", rerr)
		if oldDir != "" {
			if rollbackErr := g.rename(oldDir, siteDir); rollbackErr != nil {
				return errors.Join(
					activationErr,
					fmt.Errorf("restore previous site from %s: %w", oldDir, rollbackErr),
				)
			}
		}
		return activationErr
	}
	if oldDir != "" {
		if rerr := os.RemoveAll(oldDir); rerr != nil && g.logger != nil {
			g.logger.Warn("remove previous site backup", slog.Any("err", rerr))
		}
	}
	return nil
}

// siteDir returns the candidate directory during a build and the live site
// directory otherwise.
func (g *Generator) siteDir() string {
	if g.buildDir != "" {
		return g.buildDir
	}
	return g.store.SiteDir()
}

// loadMetrics snapshots the last archive report and filesystem sizes. Generate
// calls it before swapping the old site directory, so the data-directory size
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

func (g *Generator) writePage(tmpl *template.Template, name, relPath string, data any) error {
	path := filepath.Join(g.siteDir(), relPath)
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return fmt.Errorf("create directory for %s: %w", path, err)
	}
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	if terr := tmpl.ExecuteTemplate(file, name, data); terr != nil {
		_ = file.Close()
		return fmt.Errorf("render template %s into %s: %w", name, path, terr)
	}
	if cerr := file.Close(); cerr != nil {
		return fmt.Errorf("close %s: %w", path, cerr)
	}
	return nil
}

func (g *Generator) writeStyle() error {
	path := filepath.Join(g.siteDir(), styleFileName)
	if err := os.WriteFile(path, []byte(styleCSS), filePerm); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func (g *Generator) writeRobots() error {
	path := filepath.Join(g.siteDir(), robotsFileName)
	if err := os.WriteFile(path, []byte(robotsTXT), filePerm); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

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

func videoRowPointer(video *model.Video, data *siteData) *videoRow {
	if video == nil {
		return nil
	}
	row := buildVideoRow(video, data, video.UploadDate)
	return &row
}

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

// sectionCounts returns channel-section and other-section video counts;
// unknown sections count in neither.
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
// extensions are enabled; raw HTML stays omitted.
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
