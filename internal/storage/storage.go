// Package storage reads and writes the markdown files with YAML frontmatter
// that hold all persistent detube state (channels, videos, run status), and
// measures data-directory, media and per-channel file sizes.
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

	"github.com/exiguus/detube/internal/model"
)

const (
	dirPerm          = 0o755
	filePerm         = 0o644
	frontmatterDelim = "---"
	// corruptDirName is the subdirectory below the data root into which
	// unparseable markdown files are moved (quarantined).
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

// FormatError is returned for malformed markdown documents.
type FormatError struct {
	Path string
}

func (e *FormatError) Error() string {
	return "invalid markdown frontmatter in " + e.Path
}

// CorruptError reports a markdown file whose frontmatter could not be
// parsed. The store has moved the file below the corrupt directory
// (quarantine) and recorded the incident; callers may treat the file like
// a missing one.
type CorruptError struct {
	Path string
	Err  error
}

func (e *CorruptError) Error() string {
	return "corrupt markdown file " + e.Path + ": " + e.Err.Error()
}

// Unwrap returns the underlying parse error.
func (e *CorruptError) Unwrap() error {
	return e.Err
}

// CorruptFile records one markdown file that failed to parse during this
// process run.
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

// New returns a Store rooted at the given data directory.
func New(root string) *Store {
	return &Store{root: root, mu: sync.Mutex{}, quarantined: nil}
}

// Root returns the data directory of the store.
func (s *Store) Root() string {
	return s.root
}

// StatusPath returns the path of the last-run status file.
func (s *Store) StatusPath() string {
	return filepath.Join(s.root, statusFileName)
}

// ArchiveStatusPath returns the path of the last archive run status file.
func (s *Store) ArchiveStatusPath() string {
	return filepath.Join(s.root, archiveStatusName)
}

// SiteDir returns the directory the static website is generated into.
func (s *Store) SiteDir() string {
	return filepath.Join(s.root, siteDirName)
}

// MediaDir returns the directory holding the downloaded media files
// (videos, thumbnails, subtitles, info.json files).
func (s *Store) MediaDir() string {
	return filepath.Join(s.root, mediaDirName)
}

// ArchivePath returns the path of the yt-dlp download archive file
// (--download-archive), which records the IDs of downloaded videos.
func (s *Store) ArchivePath() string {
	return filepath.Join(s.root, archiveFileName)
}

// ConfPath returns the path of the yt-dlp configuration file that the
// archiver passes to yt-dlp via --config-locations, together with
// --ignore-config so no other config files are loaded.
func (s *Store) ConfPath() string {
	return filepath.Join(s.root, confFileName)
}

// NotifyStatePath returns the path of the notification state file.
func (s *Store) NotifyStatePath() string {
	return filepath.Join(s.root, notifyStateFileName)
}

// ChannelsDir returns the directory holding channel profile files.
func (s *Store) ChannelsDir() string {
	return filepath.Join(s.root, channelsDirName)
}

// VideosDir returns the directory holding video profile files.
func (s *Store) VideosDir() string {
	return filepath.Join(s.root, videosDirName)
}

// SanitizeName makes a string safe for use as a file name.
func SanitizeName(name string) string {
	var buf strings.Builder
	for _, run := range name {
		switch {
		case run >= 'a' && run <= 'z', run >= 'A' && run <= 'Z', run >= '0' && run <= '9',
			run == '.', run == '@', run == '-', run == '_':
			buf.WriteRune(run)
		default:
			buf.WriteRune('_')
		}
	}
	out := buf.String()
	if out == "" || out == "." || out == ".." {
		return "_"
	}
	return out
}

// ChannelPath returns the file path for a channel ID.
func (s *Store) ChannelPath(id string) string {
	return filepath.Join(s.ChannelsDir(), SanitizeName(id)+".md")
}

// VideoPath returns the file path for a video ID.
func (s *Store) VideoPath(id string) string {
	return filepath.Join(s.VideosDir(), SanitizeName(id)+".md")
}

// SplitMarkdown splits a markdown document into frontmatter YAML and body.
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

// ReadMarkdown reads a markdown file and unmarshals its frontmatter into fm.
// It returns the markdown body. os.ErrNotExist is wrapped and can be checked
// with errors.Is. A file whose frontmatter does not parse is quarantined
// (moved below the corrupt directory) and reported as *CorruptError.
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

// quarantine moves an unparseable markdown file below the corrupt directory
// (preserving its path relative to the data root), records the incident and
// returns a *CorruptError. The move is best effort: when it fails the file
// stays in place and is detected again on the next read, while the
// CorruptError still keeps the current run going.
func (s *Store) quarantine(path string, parseErr error) error {
	// SplitMarkdown reports in-memory documents with the placeholder
	// <memory> path; for a file on disk the real path is the useful one.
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

// CorruptFiles returns the markdown files that failed to parse during this
// process run and were quarantined below the corrupt directory.
func (s *Store) CorruptFiles() []CorruptFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]CorruptFile, len(s.quarantined))
	copy(out, s.quarantined)
	return out
}

// isCorrupt reports whether err is a *CorruptError.
func isCorrupt(err error) bool {
	var corrupt *CorruptError
	return errors.As(err, &corrupt)
}

// isAbsent reports whether err means the file does not exist or was
// quarantined as corrupt — both are treated as "no profile yet".
func isAbsent(err error) bool {
	return errors.Is(err, os.ErrNotExist) || isCorrupt(err)
}

// WriteMarkdown writes a markdown file with frontmatter atomically
// (temporary file + rename).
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
	if mkdirErr := os.MkdirAll(filepath.Dir(path), dirPerm); mkdirErr != nil {
		return fmt.Errorf("mkdir for %s: %w", path, mkdirErr)
	}
	// Unique temp file per write: concurrent writers to the same path cannot
	// collide; the atomic rename keeps readers on complete files only.
	tmp, terr := os.CreateTemp(filepath.Dir(path), ".detube-*.tmp")
	if terr != nil {
		return fmt.Errorf("create temp for %s: %w", path, terr)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, werr := tmp.WriteString(buf.String()); werr != nil {
		_ = tmp.Close()
		return fmt.Errorf("write %s: %w", tmpName, werr)
	}
	if cerr := tmp.Chmod(filePerm); cerr != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod %s: %w", tmpName, cerr)
	}
	if cerr := tmp.Close(); cerr != nil {
		return fmt.Errorf("close %s: %w", tmpName, cerr)
	}
	if rerr := os.Rename(tmpName, path); rerr != nil {
		return fmt.Errorf("rename %s: %w", tmpName, rerr)
	}
	return nil
}

// LoadRunStatus loads the last-run status file. It returns nil (without
// error) when the file does not exist yet or was quarantined as corrupt.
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

// SaveRunStatus writes the last-run status file.
func (s *Store) SaveRunStatus(status *model.RunStatus, body string) error {
	return s.WriteMarkdown(s.StatusPath(), status, body)
}

// LoadArchiveStatus loads the last archive run status file. It returns nil
// (without error) when the file does not exist yet or was quarantined as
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

// SaveArchiveStatus writes the last archive run status file.
func (s *Store) SaveArchiveStatus(status *model.RunStatus, body string) error {
	return s.WriteMarkdown(s.ArchiveStatusPath(), status, body)
}

// LoadNotifyState loads the notification state file. It returns nil (without
// error) when the file does not exist yet or was quarantined as corrupt.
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

// SaveNotifyState writes the notification state file.
func (s *Store) SaveNotifyState(state *model.NotifyState) error {
	return s.WriteMarkdown(s.NotifyStatePath(), state, "# detube notification state\n")
}

// LoadChannel loads a channel profile by channel ID. It returns nil (without
// error) when the file does not exist yet or was quarantined as corrupt, so
// a fresh profile can be rebuilt.
func (s *Store) LoadChannel(id string) (*model.Channel, string, error) {
	var channel model.Channel
	body, err := s.ReadMarkdown(s.ChannelPath(id), &channel)
	if err != nil {
		if isAbsent(err) {
			return nil, "", nil
		}
		return nil, "", err
	}
	return &channel, body, nil
}

// SaveChannel writes a channel profile.
func (s *Store) SaveChannel(channel *model.Channel, body string) error {
	return s.WriteMarkdown(s.ChannelPath(channel.ID), channel, body)
}

// ListChannels loads all channel profiles from the channels directory.
// Files that fail to parse are quarantined and skipped (see CorruptFiles);
// other read errors abort the list.
func (s *Store) ListChannels() ([]*model.Channel, error) {
	entries, err := os.ReadDir(s.ChannelsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read channels dir: %w", err)
	}
	channels := make([]*model.Channel, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		var channel model.Channel
		if _, lerr := s.ReadMarkdown(filepath.Join(s.ChannelsDir(), entry.Name()), &channel); lerr != nil {
			if isCorrupt(lerr) {
				continue
			}
			return nil, lerr
		}
		channels = append(channels, &channel)
	}
	sort.Slice(channels, func(i, j int) bool { return channels[i].ID < channels[j].ID })
	return channels, nil
}

// LoadVideo loads a video profile by video ID. It returns nil (without error)
// when the file does not exist yet or was quarantined as corrupt, so a fresh
// profile can be rebuilt.
func (s *Store) LoadVideo(id string) (*model.Video, string, error) {
	var video model.Video
	body, err := s.ReadMarkdown(s.VideoPath(id), &video)
	if err != nil {
		if isAbsent(err) {
			return nil, "", nil
		}
		return nil, "", err
	}
	return &video, body, nil
}

// SaveVideo writes a video profile.
func (s *Store) SaveVideo(video *model.Video, body string) error {
	return s.WriteMarkdown(s.VideoPath(video.ID), video, body)
}

// VideoDoc is a video profile together with its markdown body (the video
// description).
type VideoDoc struct {
	Video *model.Video
	Body  string
}

// ListVideoDocs loads all video profiles with their markdown bodies from the
// videos directory. Files that fail to parse are quarantined and skipped
// (see CorruptFiles); other read errors abort the list.
func (s *Store) ListVideoDocs() ([]VideoDoc, error) {
	entries, err := os.ReadDir(s.VideosDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read videos dir: %w", err)
	}
	docs := make([]VideoDoc, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		var video model.Video
		body, lerr := s.ReadMarkdown(filepath.Join(s.VideosDir(), entry.Name()), &video)
		if lerr != nil {
			if isCorrupt(lerr) {
				continue
			}
			return nil, lerr
		}
		docs = append(docs, VideoDoc{Video: &video, Body: body})
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].Video.ID < docs[j].Video.ID })
	return docs, nil
}

// ListVideos loads all video profiles from the videos directory. Files that
// fail to parse are quarantined and skipped (see CorruptFiles); other read
// errors abort the list.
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
