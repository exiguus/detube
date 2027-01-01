// Package storage reads and writes the markdown files with YAML frontmatter
// that hold all persistent detube state.
package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/exiguus/detube/internal/atomicfile"
	"github.com/exiguus/detube/internal/model"
)

const (
	dirPerm          = 0o755
	filePerm         = 0o644
	frontmatterDelim = "---"
	// corruptDirName is the quarantine subdirectory for unparseable markdown
	// files.
	corruptDirName = "corrupt"

	// Directory and file names inside the data directory.
	channelsDirName     = "channels"
	videosDirName       = "videos"
	mediaDirName        = "media"
	siteDirName         = "site"
	statusFileName      = "status.md"
	archiveStatusName   = "archive-status.md"
	archiveFileName     = "archive.txt"
	confFileName        = "yt-dlp.conf"
	notifyStateFileName = "notify-state.md"
)

type FormatError struct {
	Path string
}

func (e *FormatError) Error() string {
	return "invalid markdown frontmatter in " + e.Path
}

// CorruptError reports a markdown file whose frontmatter could not be parsed;
// the file was quarantined below the corrupt directory and callers may treat
// it as missing.
type CorruptError struct {
	Path string
	Err  error
}

func (e *CorruptError) Error() string {
	return "corrupt markdown file " + e.Path + ": " + e.Err.Error()
}

func (e *CorruptError) Unwrap() error {
	return e.Err
}

type CorruptFile struct {
	Path string
	Err  error
}

// Store provides access to the markdown data files below a root directory.
type Store struct {
	root string

	mu          sync.Mutex
	quarantined []CorruptFile
}

func New(root string) *Store {
	return &Store{root: root, mu: sync.Mutex{}, quarantined: nil}
}

func (s *Store) Root() string {
	return s.root
}

func (s *Store) StatusPath() string {
	return filepath.Join(s.root, statusFileName)
}

func (s *Store) ArchiveStatusPath() string {
	return filepath.Join(s.root, archiveStatusName)
}

func (s *Store) SiteDir() string {
	return filepath.Join(s.root, siteDirName)
}

func (s *Store) MediaDir() string {
	return filepath.Join(s.root, mediaDirName)
}

// ArchivePath returns the yt-dlp download archive (--download-archive), which
// records the IDs of downloaded videos.
func (s *Store) ArchivePath() string {
	return filepath.Join(s.root, archiveFileName)
}

// ConfPath returns the yt-dlp configuration file passed via
// --config-locations together with --ignore-config so no other config files
// are loaded.
func (s *Store) ConfPath() string {
	return filepath.Join(s.root, confFileName)
}

func (s *Store) NotifyStatePath() string {
	return filepath.Join(s.root, notifyStateFileName)
}

func (s *Store) ChannelsDir() string {
	return filepath.Join(s.root, channelsDirName)
}

func (s *Store) VideosDir() string {
	return filepath.Join(s.root, videosDirName)
}

func (s *Store) ChannelPath(id string) string {
	return filepath.Join(s.ChannelsDir(), SanitizeName(id)+".md")
}

func (s *Store) VideoPath(id string) string {
	return filepath.Join(s.VideosDir(), SanitizeName(id)+".md")
}

func SplitMarkdown(data []byte) ([]byte, string, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(text, frontmatterDelim+"\n") {
		return nil, "", &FormatError{Path: "<memory>"}
	}
	rest := text[len(frontmatterDelim)+1:]
	idx := strings.Index(rest, "\n"+frontmatterDelim+"\n")
	if idx < 0 {
		return nil, "", &FormatError{Path: "<memory>"}
	}
	fm := []byte(rest[:idx])
	body := rest[idx+len("\n"+frontmatterDelim+"\n"):]
	return fm, strings.TrimPrefix(body, "\n"), nil
}

// ReadMarkdown reads a markdown file, unmarshals its frontmatter into target
// and returns the markdown body. os.ErrNotExist is wrapped for errors.Is; a
// file whose frontmatter does not parse is quarantined and reported as
// *CorruptError.
func (s *Store) ReadMarkdown(path string, target any) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	raw, body, err := SplitMarkdown(data)
	if err != nil {
		return "", s.quarantine(path, err)
	}
	if len(raw) > 0 {
		if uerr := yaml.Unmarshal(raw, target); uerr != nil {
			return "", s.quarantine(path, uerr)
		}
	}
	return body, nil
}

// quarantine moves an unparseable markdown file below the corrupt directory,
// records the incident and returns a *CorruptError. The move is best effort:
// when it fails the file stays in place and is detected again on the next
// read.
func (s *Store) quarantine(path string, parseErr error) error {
	// SplitMarkdown reports in-memory documents with the placeholder <memory>
	// path; for a file on disk the real path is the useful one.
	var ferr *FormatError
	if errors.As(parseErr, &ferr) {
		ferr.Path = path
	}
	rel, relerr := filepath.Rel(s.root, path)
	if relerr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		dest := filepath.Join(s.root, corruptDirName, rel)
		if mderr := os.MkdirAll(filepath.Dir(dest), dirPerm); mderr == nil {
			_ = os.Rename(path, dest)
		}
	}
	s.mu.Lock()
	s.quarantined = append(s.quarantined, CorruptFile{Path: path, Err: parseErr})
	s.mu.Unlock()
	return &CorruptError{Path: path, Err: parseErr}
}

func (s *Store) CorruptFiles() []CorruptFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CorruptFile, len(s.quarantined))
	copy(out, s.quarantined)
	return out
}

func isCorrupt(err error) bool {
	var corrupt *CorruptError
	return errors.As(err, &corrupt)
}

// isAbsent reports whether err means the file does not exist or was
// quarantined as corrupt; both are treated as "no profile yet".
func isAbsent(err error) bool {
	return errors.Is(err, os.ErrNotExist) || isCorrupt(err)
}

func (s *Store) WriteMarkdown(path string, target any, body string) error {
	raw, err := yaml.Marshal(target)
	if err != nil {
		return fmt.Errorf("marshal frontmatter %s: %w", path, err)
	}
	var buf strings.Builder
	buf.WriteString(frontmatterDelim + "\n")
	buf.Write(raw)
	buf.WriteString(frontmatterDelim + "\n\n")
	buf.WriteString(strings.TrimSpace(body))
	buf.WriteString("\n")
	if werr := atomicfile.WriteFile(path, []byte(buf.String()), filePerm); werr != nil {
		return fmt.Errorf("write markdown %s: %w", path, werr)
	}
	return nil
}

// LoadRunStatus loads the last-run status file; it returns nil without error
// when the file does not exist yet or was quarantined as corrupt.
func (s *Store) LoadRunStatus() (*model.RunStatus, string, error) {
	var status model.RunStatus
	body, err := s.ReadMarkdown(s.StatusPath(), &status)
	if err != nil {
		if isAbsent(err) {
			return nil, "", nil
		}
		return nil, "", err
	}
	return &status, body, nil
}

func (s *Store) SaveRunStatus(status *model.RunStatus, body string) error {
	return s.WriteMarkdown(s.StatusPath(), status, body)
}

// LoadArchiveStatus loads the last archive run status file; it returns nil
// without error when the file does not exist yet or was quarantined as
// corrupt.
func (s *Store) LoadArchiveStatus() (*model.RunStatus, string, error) {
	var status model.RunStatus
	body, err := s.ReadMarkdown(s.ArchiveStatusPath(), &status)
	if err != nil {
		if isAbsent(err) {
			return nil, "", nil
		}
		return nil, "", err
	}
	return &status, body, nil
}

func (s *Store) SaveArchiveStatus(status *model.RunStatus, body string) error {
	return s.WriteMarkdown(s.ArchiveStatusPath(), status, body)
}

// LoadNotifyState loads the notification state file; it returns nil without
// error when the file does not exist yet or was quarantined as corrupt.
func (s *Store) LoadNotifyState() (*model.NotifyState, string, error) {
	var state model.NotifyState
	body, err := s.ReadMarkdown(s.NotifyStatePath(), &state)
	if err != nil {
		if isAbsent(err) {
			return nil, "", nil
		}
		return nil, "", err
	}
	return &state, body, nil
}

func (s *Store) SaveNotifyState(state *model.NotifyState) error {
	return s.WriteMarkdown(s.NotifyStatePath(), state, "# detube notification state\n")
}

// LoadChannel loads a channel profile by channel ID; it returns nil without
// error when the file does not exist yet or was quarantined as corrupt, so a
// fresh profile can be rebuilt. The original replacement-based file name is a
// read-only fallback; a file containing another ID is quarantined and treated
// as missing.
func (s *Store) LoadChannel(channelID string) (*model.Channel, string, error) {
	paths := s.channelPaths(channelID)
	channel, body, err := s.readChannelDocument(paths[0])
	if err != nil {
		return nil, "", err
	}
	if channel != nil {
		if channel.ID == channelID {
			return channel, body, nil
		}
		_ = s.quarantine(paths[0], fmt.Errorf(
			"channel metadata %s contains ID %q, expected %q", paths[0], channel.ID, channelID,
		))
	}
	if len(paths) == 1 {
		return nil, "", nil
	}
	channel, body, err = s.readChannelDocument(paths[1])
	if err != nil {
		return nil, "", err
	}
	if channel == nil || channel.ID != channelID {
		return nil, "", nil
	}
	return channel, body, nil
}

func (s *Store) SaveChannel(channel *model.Channel, body string) error {
	return s.WriteMarkdown(s.ChannelPath(channel.ID), channel, body)
}

// ListChannels loads all channel profiles from the channels directory. Files
// that fail to parse are quarantined and skipped; other read errors abort the
// list. When legacy and canonical files for one ID coexist, only the canonical
// document is returned.
func (s *Store) ListChannels() ([]*model.Channel, error) {
	entries, err := os.ReadDir(s.ChannelsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read channels dir: %w", err)
	}
	channels := make([]*model.Channel, 0, len(entries))
	indices := make(map[string]int, len(entries))
	canonical := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		path := filepath.Join(s.ChannelsDir(), entry.Name())
		var channel model.Channel
		if _, lerr := s.ReadMarkdown(path, &channel); lerr != nil {
			if isCorrupt(lerr) {
				continue
			}
			return nil, lerr
		}
		index, exists := indices[channel.ID]
		isCanonical := filepath.Clean(path) == filepath.Clean(s.ChannelPath(channel.ID))
		if !exists {
			indices[channel.ID] = len(channels)
			canonical[channel.ID] = isCanonical
			channels = append(channels, &channel)
			continue
		}
		if isCanonical && !canonical[channel.ID] {
			channels[index] = &channel
			canonical[channel.ID] = true
		}
	}
	sort.Slice(channels, func(i, j int) bool { return channels[i].ID < channels[j].ID })
	return channels, nil
}

// LoadVideo loads a video profile by video ID; it returns nil without error
// when the file does not exist yet or was quarantined as corrupt. Legacy
// fallback and ID checks match LoadChannel.
func (s *Store) LoadVideo(videoID string) (*model.Video, string, error) {
	paths := s.videoPaths(videoID)
	video, body, err := s.readVideoDocument(paths[0])
	if err != nil {
		return nil, "", err
	}
	if video != nil {
		if video.ID == videoID {
			return video, body, nil
		}
		_ = s.quarantine(paths[0], fmt.Errorf(
			"video metadata %s contains ID %q, expected %q", paths[0], video.ID, videoID,
		))
	}
	if len(paths) == 1 {
		return nil, "", nil
	}
	video, body, err = s.readVideoDocument(paths[1])
	if err != nil {
		return nil, "", err
	}
	if video == nil || video.ID != videoID {
		return nil, "", nil
	}
	return video, body, nil
}

func (s *Store) SaveVideo(video *model.Video, body string) error {
	return s.WriteMarkdown(s.VideoPath(video.ID), video, body)
}

// RemoveVideo removes both canonical and legacy metadata paths for id;
// missing files are not an error.
func (s *Store) RemoveVideo(id string) error {
	for _, path := range s.videoPaths(id) {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove video metadata %s: %w", path, err)
		}
	}
	return nil
}

// VideoDoc is a video profile together with its markdown body (the video
// description).
type VideoDoc struct {
	Video *model.Video
	Body  string
}

// ListVideoDocs loads all video profiles with their markdown bodies from the
// videos directory. Files that fail to parse are quarantined and skipped;
// other read errors abort the list. Canonical documents replace legacy
// duplicates with the same ID.
func (s *Store) ListVideoDocs() ([]VideoDoc, error) {
	entries, err := os.ReadDir(s.VideosDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read videos dir: %w", err)
	}
	docs := make([]VideoDoc, 0, len(entries))
	indices := make(map[string]int, len(entries))
	canonical := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		path := filepath.Join(s.VideosDir(), entry.Name())
		var video model.Video
		body, lerr := s.ReadMarkdown(path, &video)
		if lerr != nil {
			if isCorrupt(lerr) {
				continue
			}
			return nil, lerr
		}
		index, exists := indices[video.ID]
		isCanonical := filepath.Clean(path) == filepath.Clean(s.VideoPath(video.ID))
		document := VideoDoc{Video: &video, Body: body}
		if !exists {
			indices[video.ID] = len(docs)
			canonical[video.ID] = isCanonical
			docs = append(docs, document)
			continue
		}
		if isCanonical && !canonical[video.ID] {
			docs[index] = document
			canonical[video.ID] = true
		}
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].Video.ID < docs[j].Video.ID })
	return docs, nil
}

// ListVideos loads all video profiles from the videos directory; unparseable
// files are quarantined and skipped, other read errors abort the list.
func (s *Store) ListVideos() ([]*model.Video, error) {
	docs, err := s.ListVideoDocs()
	if err != nil {
		return nil, err
	}
	videos := make([]*model.Video, 0, len(docs))
	for _, doc := range docs {
		videos = append(videos, doc.Video)
	}
	return videos, nil
}

func (s *Store) readChannelDocument(path string) (*model.Channel, string, error) {
	var channel model.Channel
	body, err := s.ReadMarkdown(path, &channel)
	if err != nil {
		if isAbsent(err) {
			return nil, "", nil
		}
		return nil, "", err
	}
	return &channel, body, nil
}

func (s *Store) readVideoDocument(path string) (*model.Video, string, error) {
	var video model.Video
	body, err := s.ReadMarkdown(path, &video)
	if err != nil {
		if isAbsent(err) {
			return nil, "", nil
		}
		return nil, "", err
	}
	return &video, body, nil
}
