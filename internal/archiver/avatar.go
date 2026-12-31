package archiver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/exiguus/detube/internal/model"
	"github.com/exiguus/detube/internal/storage"
)

const (
	avatarHTTPTimeout = 30 * time.Second
	maxAvatarBytes    = 8 * 1024 * 1024
	avatarFileBase    = "avatar"
)

// archiveAvatar downloads rawURL into the channel's media directory and
// returns the new file relative to the data root. An unchanged avatar whose
// file still exists is not downloaded again. The previous file is removed
// only when it is a sibling of the new avatar in the same channel directory.
func (a *Archiver) archiveAvatar(
	ctx context.Context,
	channelID string,
	rawURL string,
	existing *model.Channel,
) (string, error) {
	if existing != nil && existing.AvatarURL == rawURL && existing.AvatarFile != "" {
		path := filepath.Join(a.store.Root(), filepath.FromSlash(existing.AvatarFile))
		if _, err := os.Stat(path); err == nil {
			return existing.AvatarFile, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("stat existing channel avatar: %w", err)
		}
	}
	data, ext, err := downloadAvatar(ctx, rawURL)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(a.store.MediaDir(), "channels", storage.SanitizeName(channelID))
	destination := filepath.Join(dir, avatarFileBase+ext)
	if werr := writeFileAtomic(destination, data); werr != nil {
		return "", fmt.Errorf("write channel avatar: %w", werr)
	}
	if existing != nil && existing.AvatarFile != "" {
		oldPath := filepath.Join(a.store.Root(), filepath.FromSlash(existing.AvatarFile))
		if oldPath != destination && filepath.Dir(oldPath) == dir &&
			strings.HasPrefix(filepath.Base(oldPath), avatarFileBase+".") {
			if rerr := os.Remove(oldPath); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
				a.logWarn(ctx, "remove replaced channel avatar", slog.Any("err", rerr))
			}
		}
	}
	return relativeToRoot(a.store.Root(), destination), nil
}

// downloadAvatar fetches one avatar image with a timeout and a hard size
// cap. Only successful responses with a supported image content type are
// accepted; HTML error pages must never become archived avatars.
func downloadAvatar(ctx context.Context, rawURL string) ([]byte, string, error) {
	req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if rerr != nil {
		return nil, "", fmt.Errorf("build channel avatar request: %w", rerr)
	}
	client := &http.Client{
		Transport:     nil,
		CheckRedirect: nil,
		Jar:           nil,
		Timeout:       avatarHTTPTimeout,
	}
	resp, derr := client.Do(req)
	if derr != nil {
		return nil, "", fmt.Errorf("download channel avatar: %w", derr)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("download channel avatar: status %s", resp.Status)
	}
	data, rerr := io.ReadAll(io.LimitReader(resp.Body, maxAvatarBytes+1))
	if rerr != nil {
		return nil, "", fmt.Errorf("read channel avatar: %w", rerr)
	}
	if len(data) > maxAvatarBytes {
		return nil, "", fmt.Errorf("channel avatar exceeds %d bytes", maxAvatarBytes)
	}
	contentType := http.DetectContentType(data)
	ext := avatarExtension(contentType)
	if ext == "" {
		return nil, "", fmt.Errorf("unsupported channel avatar content type %q", contentType)
	}
	return data, ext, nil
}

// avatarExtension returns a filename extension for a detected image content
// type. Unsupported formats return an empty string.
func avatarExtension(contentType string) string {
	switch strings.ToLower(contentType) {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ""
	}
}
