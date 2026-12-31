package sitegen_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/exiguus/detube/internal/sitegen"
	"github.com/exiguus/detube/internal/storage"
)

// goldenClock fixes the generation timestamp so the golden files are
// deterministic.
func goldenClock() time.Time {
	return time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
}

// TestGoldenSite compares the whole generated site byte-for-byte against
// testdata/golden. After an intentional template, CSS or fixture change,
// regenerate with:
//
//	GOLDEN_UPDATE=1 go test ./internal/sitegen/ -run TestGoldenSite
func TestGoldenSite(t *testing.T) {
	root := t.TempDir()
	copyDir(t, "testdata/data", root)
	store := storage.New(root)
	generator := sitegen.NewGeneratorWithClock(store, nil, goldenClock, "https://detube.example", sitegen.Limits{
		MaxTotalSizeGB:    100,
		MaxKeepPerChannel: 25,
	})
	if err := generator.Generate(); err != nil {
		t.Fatalf("generate site: %v", err)
	}
	generated := filepath.Join(root, "site")
	golden := "testdata/golden"
	if os.Getenv("GOLDEN_UPDATE") != "" {
		if err := os.RemoveAll(golden); err != nil {
			t.Fatalf("clean golden: %v", err)
		}
		copyDir(t, generated, golden)
		return
	}
	compareDirs(t, golden, generated)
}

// copyDir copies the content of src into dst (dst is created).
func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, path)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copy %s to %s: %v", src, dst, err)
	}
}

// compareDirs compares two directory trees byte-for-byte.
func compareDirs(t *testing.T, want, got string) {
	t.Helper()
	wantFiles := listFiles(t, want)
	gotFiles := listFiles(t, got)
	for rel, wantPath := range wantFiles {
		gotPath, ok := gotFiles[rel]
		if !ok {
			t.Errorf("generated file %s missing", rel)
			continue
		}
		compareFile(t, wantPath, gotPath, rel)
	}
	for rel := range gotFiles {
		if _, ok := wantFiles[rel]; !ok {
			t.Errorf("unexpected generated file %s", rel)
		}
	}
}

// listFiles returns the relative path to absolute path mapping of all files
// below root.
func listFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		files[rel] = path
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return files
}

// compareFile compares one generated file against its golden counterpart.
func compareFile(t *testing.T, wantPath, gotPath, rel string) {
	t.Helper()
	wantData, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatalf("read %s: %v", wantPath, err)
	}
	gotData, rerr := os.ReadFile(gotPath)
	if rerr != nil {
		t.Fatalf("read %s: %v", gotPath, rerr)
	}
	if !bytes.Equal(wantData, gotData) {
		t.Errorf("file %s differs (run with GOLDEN_UPDATE=1 to regenerate)", rel)
	}
}
