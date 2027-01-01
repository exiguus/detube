package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// maxEncodedNameBytes leaves room for metadata and image suffixes below
	// the common 255-byte filename limit.
	maxEncodedNameBytes = 200
	hashedNamePrefix    = "~~"
	upperHexDigits      = "0123456789ABCDEF"
)

// SanitizeName maps an arbitrary ID to a flat, portable file name. Safe ASCII
// names within maxEncodedNameBytes are unchanged; every other byte is escaped
// as ~XX, which is reversible and prevents distinct IDs such as "a/b" and
// "a?b" from colliding. Longer results use a full SHA-256 under the reserved
// ~~ prefix; legacy paths remain available through the read fallback.
func SanitizeName(name string) string {
	switch name {
	case "":
		return "~"
	case ".":
		return "~2E"
	case "..":
		return "~2E~2E"
	default:
	}
	var buf strings.Builder
	buf.Grow(len(name))
	for index := range len(name) {
		char := name[index]
		if isSafeNameByte(char) {
			buf.WriteByte(char)
			continue
		}
		buf.WriteByte('~')
		buf.WriteByte(upperHexDigits[char>>4])
		buf.WriteByte(upperHexDigits[char&0x0f])
	}
	out := buf.String()
	if len(out) > maxEncodedNameBytes {
		sum := sha256.Sum256([]byte(name))
		return hashedNamePrefix + hex.EncodeToString(sum[:])
	}
	return out
}

// isSafeNameByte reports whether char can appear literally in a portable name;
// the escape character ~ is excluded so escaped names cannot collide with
// unchanged safe names.
func isSafeNameByte(char byte) bool {
	switch {
	case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z', char >= '0' && char <= '9':
		return true
	case char == '.', char == '@', char == '-', char == '_':
		return true
	default:
		return false
	}
}

// legacySanitizeName preserves the original replacement-based mapping for
// read-only fallback. New writes must use SanitizeName; existing archives
// depend on this function's exact output.
func legacySanitizeName(name string) string {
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

// channelPaths returns the canonical path and, when different, the legacy
// fallback path for one channel ID.
func (s *Store) channelPaths(id string) []string {
	canonical := s.ChannelPath(id)
	legacy := filepath.Join(s.ChannelsDir(), legacySanitizeName(id)+".md")
	if legacy == canonical {
		return []string{canonical}
	}
	return []string{canonical, legacy}
}

// videoPaths returns the canonical path and, when different, the legacy
// fallback path for one video ID.
func (s *Store) videoPaths(id string) []string {
	canonical := s.VideoPath(id)
	legacy := filepath.Join(s.VideosDir(), legacySanitizeName(id)+".md")
	if legacy == canonical {
		return []string{canonical}
	}
	return []string{canonical, legacy}
}

// ChannelMediaDirs returns the canonical and legacy channel media paths,
// omitting the duplicate when both mappings are identical.
func (s *Store) ChannelMediaDirs(channelID string) []string {
	root := filepath.Join(s.MediaDir(), "channels")
	canonical := filepath.Join(root, SanitizeName(channelID))
	legacy := filepath.Join(root, legacySanitizeName(channelID))
	if legacy == canonical {
		return []string{canonical}
	}
	return []string{canonical, legacy}
}

// ChannelMediaDir returns the canonical channel media directory, or the legacy
// directory when only that older directory exists. Stat failures other than
// nonexistence abort rather than silently selecting the wrong tree.
func (s *Store) ChannelMediaDir(channelID string) (string, error) {
	paths := s.ChannelMediaDirs(channelID)
	canonical := paths[0]
	if len(paths) == 1 {
		return canonical, nil
	}
	legacy := paths[1]
	if _, err := os.Stat(canonical); err == nil {
		return canonical, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("stat canonical channel media directory %s: %w", canonical, err)
	}
	if _, err := os.Stat(legacy); err == nil {
		return legacy, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("stat legacy channel media directory %s: %w", legacy, err)
	}
	return canonical, nil
}

// LookupChannelMediaSize combines canonical and legacy directory metrics for
// one channel without double-counting safe IDs whose paths are identical.
func LookupChannelMediaSize(sizes map[string]int64, channelID string) int64 {
	canonical := SanitizeName(channelID)
	legacy := legacySanitizeName(channelID)
	total := sizes[canonical]
	if legacy != canonical {
		total += sizes[legacy]
	}
	return total
}
