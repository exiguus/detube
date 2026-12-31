package urls

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	urlDirPerm            = 0o755
	urlFilePerm           = 0o644
	estimatedURLLineBytes = 64
)

// AppendResult describes one bounded URL-file import.
type AppendResult struct {
	// Added is the number of URLs appended to the file.
	Added int
	// Deferred is the number of unique new URLs left for a later import because
	// the per-import limit was reached.
	Deferred int
	// Skipped is the number of distinct candidate URLs that were invalid or not
	// YouTube URLs.
	Skipped int
}

// AppendYouTube adds up to limit previously unlisted YouTube URLs to path.
// Existing comments, blank lines and invalid lines are preserved. Candidates
// are deduplicated against both the existing file and the current batch before
// the limit is applied. The file is replaced atomically only when at least one
// URL is added; a missing file is created in that case.
func AppendYouTube(path string, candidates []string, limit int) (AppendResult, error) {
	result := AppendResult{Added: 0, Deferred: 0, Skipped: 0}
	if limit <= 0 {
		return result, errors.New("url import limit must be positive")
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
	skippedCandidates := make(map[string]struct{})
	additions := make([]string, 0, min(limit, len(candidates)))
	for _, rawURL := range candidates {
		entry, classifyErr := Classify(rawURL)
		if classifyErr != nil || !IsYouTube(entry.URL) {
			candidateKey := strings.TrimSpace(rawURL)
			if _, exists := skippedCandidates[candidateKey]; !exists {
				result.Skipped++
				skippedCandidates[candidateKey] = struct{}{}
			}
			continue
		}
		entry = cleanImportedEntry(entry)
		key := entryKey(entry)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		if len(additions) >= limit {
			result.Deferred++
			continue
		}
		additions = append(additions, entry.URL)
	}
	if len(additions) == 0 {
		return result, nil
	}
	if writeErr := appendLinesAtomic(path, data, additions, mode); writeErr != nil {
		return result, writeErr
	}
	result.Added = len(additions)
	return result, nil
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

// appendLinesAtomic appends lines to the original content and atomically
// replaces path, preserving the existing file mode.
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
	return writeFileAtomic(path, []byte(updated.String()), mode)
}

// writeFileAtomic writes data beside path and renames it over path.
func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, urlDirPerm); err != nil {
		return fmt.Errorf("create url file directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".detube-urls-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary url file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, writeErr := tmp.Write(data); writeErr != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temporary url file %s: %w", tmpName, writeErr)
	}
	if chmodErr := tmp.Chmod(mode); chmodErr != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temporary url file %s: %w", tmpName, chmodErr)
	}
	if closeErr := tmp.Close(); closeErr != nil {
		return fmt.Errorf("close temporary url file %s: %w", tmpName, closeErr)
	}
	if renameErr := os.Rename(tmpName, path); renameErr != nil {
		return fmt.Errorf("replace url file %s: %w", path, renameErr)
	}
	return nil
}
