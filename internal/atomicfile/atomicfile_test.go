package atomicfile_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/exiguus/detube/internal/atomicfile"
)

type fakeFile struct {
	name     string
	data     bytes.Buffer
	writeErr error
	chmodErr error
	syncErr  error
	closeErr error
}

func newFakeFile() *fakeFile {
	return &fakeFile{
		name:     "temporary",
		data:     bytes.Buffer{},
		writeErr: nil,
		chmodErr: nil,
		syncErr:  nil,
		closeErr: nil,
	}
}

func (f *fakeFile) Name() string {
	return f.name
}

func (f *fakeFile) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	return f.data.Write(p)
}

func (f *fakeFile) Chmod(_ os.FileMode) error {
	return f.chmodErr
}

func (f *fakeFile) Sync() error {
	return f.syncErr
}

func (f *fakeFile) Close() error {
	return f.closeErr
}

type fakeDir struct {
	syncErr  error
	closeErr error
}

func (d *fakeDir) Sync() error {
	return d.syncErr
}

func (d *fakeDir) Close() error {
	return d.closeErr
}

type fixture struct {
	file         *fakeFile
	directory    *fakeDir
	operations   atomicfile.Operations
	renameCalled bool
	removed      []string
}

func newFixture() *fixture {
	fixture := &fixture{
		file:      newFakeFile(),
		directory: &fakeDir{syncErr: nil, closeErr: nil},
		operations: atomicfile.Operations{
			MkdirAll:   nil,
			CreateTemp: nil,
			Remove:     nil,
			Rename:     nil,
			OpenDir:    nil,
		},
		renameCalled: false,
		removed:      nil,
	}
	fixture.operations.MkdirAll = func(_ string, _ os.FileMode) error { return nil }
	fixture.operations.CreateTemp = func(_, _ string) (atomicfile.File, error) {
		return fixture.file, nil
	}
	fixture.operations.Remove = func(path string) error {
		fixture.removed = append(fixture.removed, path)
		return nil
	}
	fixture.operations.Rename = func(_, _ string) error {
		fixture.renameCalled = true
		return nil
	}
	fixture.operations.OpenDir = func(_ string) (atomicfile.DirFile, error) {
		return fixture.directory, nil
	}
	return fixture
}

type operationErrorCase struct {
	name       string
	arrange    func(*fixture, error)
	wantRename bool
}

func operationErrorCases() []operationErrorCase {
	return []operationErrorCase{
		{
			name: "mkdir",
			arrange: func(f *fixture, err error) {
				f.operations.MkdirAll = func(_ string, _ os.FileMode) error { return err }
			},
			wantRename: false,
		},
		{
			name: "create temporary",
			arrange: func(f *fixture, err error) {
				f.operations.CreateTemp = func(_, _ string) (atomicfile.File, error) { return nil, err }
			},
			wantRename: false,
		},
		{
			name:       "write",
			arrange:    func(f *fixture, err error) { f.file.writeErr = err },
			wantRename: false,
		},
		{
			name:       "chmod",
			arrange:    func(f *fixture, err error) { f.file.chmodErr = err },
			wantRename: false,
		},
		{
			name:       "file sync",
			arrange:    func(f *fixture, err error) { f.file.syncErr = err },
			wantRename: false,
		},
		{
			name:       "file close",
			arrange:    func(f *fixture, err error) { f.file.closeErr = err },
			wantRename: false,
		},
		{
			name: "rename",
			arrange: func(f *fixture, err error) {
				f.operations.Rename = func(_, _ string) error {
					f.renameCalled = true
					return err
				}
			},
			wantRename: true,
		},
		{
			name: "open directory",
			arrange: func(f *fixture, err error) {
				f.operations.OpenDir = func(_ string) (atomicfile.DirFile, error) { return nil, err }
			},
			wantRename: true,
		},
		{
			name:       "directory sync",
			arrange:    func(f *fixture, err error) { f.directory.syncErr = err },
			wantRename: true,
		},
		{
			name:       "directory close",
			arrange:    func(f *fixture, err error) { f.directory.closeErr = err },
			wantRename: true,
		},
	}
}

func TestWriteFileCreatesNestedFileAndCleansTemporaryFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "state.md")
	if err := atomicfile.WriteFile(path, []byte("content"), 0o640); err != nil {
		t.Fatalf("write file: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if string(content) != "content" {
		t.Fatalf("content = %q", content)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat file: %v", err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %o, want 640", info.Mode().Perm())
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".detube-*.tmp"))
	if err != nil {
		t.Fatalf("glob temporary files: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary files remain: %v", matches)
	}
}

func TestWriteFileOperationErrors(t *testing.T) {
	t.Parallel()
	injected := errors.New("injected")
	for _, testCase := range operationErrorCases() {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			fixture := newFixture()
			testCase.arrange(fixture, injected)
			err := atomicfile.WriteFileWithOperations("target", []byte("content"), 0o644, fixture.operations)
			if !errors.Is(err, injected) {
				t.Fatalf("error = %v, want injected error", err)
			}
			if fixture.renameCalled != testCase.wantRename {
				t.Fatalf("rename called = %t, want %t", fixture.renameCalled, testCase.wantRename)
			}
		})
	}
}

func TestWriteFileRenameFailurePreservesOriginal(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "state.md")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatalf("write original: %v", err)
	}
	injected := errors.New("rename failed")
	ops := atomicfile.Operations{
		MkdirAll: os.MkdirAll,
		CreateTemp: func(dir, pattern string) (atomicfile.File, error) {
			return os.CreateTemp(dir, pattern)
		},
		Remove: os.Remove,
		Rename: func(_, _ string) error {
			return injected
		},
		OpenDir: func(path string) (atomicfile.DirFile, error) {
			return os.Open(path)
		},
	}
	if err := atomicfile.WriteFileWithOperations(path, []byte("replacement"), 0o644, ops); !errors.Is(err, injected) {
		t.Fatalf("error = %v, want rename failure", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read original: %v", err)
	}
	if string(content) != "original" {
		t.Fatalf("original content changed to %q", content)
	}
	matches, err := filepath.Glob(filepath.Join(dir, ".detube-*.tmp"))
	if err != nil {
		t.Fatalf("glob temporary files: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary files remain: %v", matches)
	}
}
