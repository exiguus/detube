package urls

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/exiguus/detube/internal/atomicfile"
)

const (
	urlFilePerm           = 0o644
	estimatedURLLineBytes = 64
)

type AppendResult struct {
	Added int
	// Deferred is the number of unique new URLs left for a later import
	// because the per-import limit was reached.
	Deferred int
	// Skipped is the number of distinct candidate URLs that were invalid or
	// not YouTube URLs.
	Skipped int
}

// AppendYouTube adds up to limit previously unlisted YouTube URLs to path.
// Candidates are deduplicated against the existing file and the current batch
// before the limit is applied; the file is replaced atomically only when at
// least one URL is added.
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
