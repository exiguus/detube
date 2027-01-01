package urls

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/exiguus/detube/internal/atomicfile"
)

const (
	urlFilePerm           = 0o644
	estimatedURLLineBytes = 64
)

// ErrResolutionDeferred asks the append loop to leave a playlist for a later import.
var ErrResolutionDeferred = errors.New("playlist resolution deferred")

// EntryResolver attempts to replace a playlist entry with its sole channel.
// The boolean reports whether a replacement was verified.
type EntryResolver func(context.Context, Entry) (Entry, bool, error)

type AppendResult struct {
	Added int
	// Deferred is the number of unique new URLs left for a later import
	// because the URL or playlist-lookup limit was reached.
	Deferred int
	// Skipped is the number of distinct candidate URLs that were invalid or
	// not YouTube URLs.
	Skipped int
	// Resolved counts converted playlists actually added as channels.
	Resolved int
	// Unresolved counts playlists kept after ambiguous or failed lookups.
	Unresolved int
}

type importAppendState struct {
	seen      map[string]struct{}
	skipped   map[string]struct{}
	additions []string
	limit     int
	resolver  EntryResolver
	result    AppendResult
}

// AppendYouTube adds up to limit previously unlisted YouTube URLs to path.
// Candidates are deduplicated against the existing file and the current batch
// before the limit is applied; the file is replaced atomically only when at
// least one URL is added.
func AppendYouTube(path string, candidates []string, limit int) (AppendResult, error) {
	return AppendYouTubeWithResolver(context.Background(), path, candidates, limit, nil)
}

// AppendYouTubeWithResolver resolves new playlist candidates before applying
// the same deduplication, limit and atomic-write rules as AppendYouTube.
func AppendYouTubeWithResolver(
	ctx context.Context,
	path string,
	candidates []string,
	limit int,
	resolver EntryResolver,
) (AppendResult, error) {
	result := AppendResult{Added: 0, Deferred: 0, Skipped: 0, Resolved: 0, Unresolved: 0}
	if limit <= 0 {
		return result, errors.New("url import limit must be positive")
	}
	if err := ctx.Err(); err != nil {
		return result, fmt.Errorf("append URLs: %w", err)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return result, fmt.Errorf("read url file %s: %w", path, readErr)
	}
	mode, modeErr := importFileMode(path)
	if modeErr != nil {
		return result, modeErr
	}
	entries, _ := Parse(string(data))
	seen := make(map[string]struct{}, len(entries)+len(candidates))
	for _, entry := range entries {
		seen[entryKey(entry)] = struct{}{}
	}
	state := importAppendState{
		seen:      seen,
		skipped:   make(map[string]struct{}),
		additions: make([]string, 0, min(limit, len(candidates))),
		limit:     limit,
		resolver:  resolver,
		result:    result,
	}
	for _, rawURL := range candidates {
		if err := addImportCandidate(ctx, &state, rawURL); err != nil {
			return state.result, err
		}
	}
	if err := ctx.Err(); err != nil {
		return state.result, fmt.Errorf("append URLs: %w", err)
	}
	if len(state.additions) == 0 {
		return state.result, nil
	}
	if writeErr := appendLinesAtomic(path, data, state.additions, mode); writeErr != nil {
		return state.result, writeErr
	}
	state.result.Added = len(state.additions)
	return state.result, nil
}

func addImportCandidate(ctx context.Context, state *importAppendState, rawURL string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("append URLs: %w", err)
	}
	entry, valid := classifyImportCandidate(rawURL, state.skipped, &state.result)
	if !valid {
		return nil
	}
	originalKey := entryKey(entry)
	if hasKey(state.seen, originalKey) {
		return nil
	}
	if len(state.additions) >= state.limit {
		state.seen[originalKey] = struct{}{}
		state.result.Deferred++
		return nil
	}
	finalEntry, finalKey, resolveErr := resolvePlaylistEntry(
		ctx, entry, originalKey, state.resolver, &state.result,
	)
	if errors.Is(resolveErr, ErrResolutionDeferred) {
		state.seen[originalKey] = struct{}{}
		state.result.Deferred++
		return nil
	}
	if resolveErr != nil {
		return fmt.Errorf("resolve playlist: %w", resolveErr)
	}
	state.seen[originalKey] = struct{}{}
	if finalKey != originalKey && hasKey(state.seen, finalKey) {
		return nil
	}
	if finalKey != originalKey {
		state.result.Resolved++
	}
	state.seen[finalKey] = struct{}{}
	state.additions = append(state.additions, finalEntry.URL)
	return nil
}

func hasKey(seen map[string]struct{}, key string) bool {
	_, exists := seen[key]
	return exists
}

func classifyImportCandidate(
	rawURL string,
	skipped map[string]struct{},
	result *AppendResult,
) (Entry, bool) {
	entry, err := Classify(rawURL)
	if err == nil && IsYouTube(entry.URL) {
		return cleanImportedEntry(entry), true
	}
	candidateKey := strings.TrimSpace(rawURL)
	if _, exists := skipped[candidateKey]; !exists {
		result.Skipped++
		skipped[candidateKey] = struct{}{}
	}
	return Entry{URL: "", ArchiveURL: "", Kind: "", Line: 0}, false
}

func resolvePlaylistEntry(
	ctx context.Context,
	entry Entry,
	originalKey string,
	resolver EntryResolver,
	result *AppendResult,
) (Entry, string, error) {
	if resolver == nil || !isPlaylistEntry(entry) {
		return entry, originalKey, nil
	}
	replacement, resolved, resolveErr := resolver(ctx, entry)
	if ctx.Err() != nil {
		return entry, originalKey, fmt.Errorf("playlist resolution canceled: %w", ctx.Err())
	}
	if errors.Is(resolveErr, ErrResolutionDeferred) {
		return entry, originalKey, resolveErr
	}
	if resolveErr != nil {
		return keepUnresolvedPlaylist(entry, originalKey, result)
	}
	if !resolved {
		return keepUnresolvedPlaylist(entry, originalKey, result)
	}
	if !IsYouTube(replacement.URL) {
		return keepUnresolvedPlaylist(entry, originalKey, result)
	}
	finalEntry := cleanImportedEntry(replacement)
	return finalEntry, entryKey(finalEntry), nil
}

func keepUnresolvedPlaylist(entry Entry, originalKey string, result *AppendResult) (Entry, string, error) {
	result.Unresolved++
	return entry, originalKey, nil
}

func isPlaylistEntry(entry Entry) bool {
	if entry.Kind != KindOther {
		return false
	}
	parsed, err := url.Parse(entry.ArchiveURL)
	return err == nil && isYouTubeHostname(parsed.Hostname()) && isPlaylistPage(parsed)
}

// importFileMode preserves an existing URL file's permissions and uses the
// normal data-file mode for a new file.
func importFileMode(path string) (os.FileMode, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return urlFilePerm, nil
		}
		return 0, fmt.Errorf("stat url file %s: %w", path, err)
	}
	if info.IsDir() {
		return 0, fmt.Errorf("url file %s is a directory", path)
	}
	return info.Mode().Perm(), nil
}

func appendLinesAtomic(path string, original []byte, additions []string, mode os.FileMode) error {
	var updated strings.Builder
	updated.Grow(len(original) + len(additions)*estimatedURLLineBytes)
	updated.Write(original)
	if len(original) > 0 && original[len(original)-1] != '\n' {
		updated.WriteByte('\n')
	}
	for _, addition := range additions {
		updated.WriteString(addition)
		updated.WriteByte('\n')
	}
	if err := atomicfile.WriteFile(path, []byte(updated.String()), mode); err != nil {
		return fmt.Errorf("replace url file %s: %w", path, err)
	}
	return nil
}
