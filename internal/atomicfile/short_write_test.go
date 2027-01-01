package atomicfile_test

import (
	"errors"
	"io"
	"testing"

	"github.com/exiguus/detube/internal/atomicfile"
)

type shortWriteFile struct {
	*fakeFile
}

func (f *shortWriteFile) Write(p []byte) (int, error) {
	return len(p) - 1, nil
}

func TestWriteFileRejectsShortWrite(t *testing.T) {
	t.Parallel()
	fixture := newFixture()
	fixture.operations.CreateTemp = func(_, _ string) (atomicfile.File, error) {
		return &shortWriteFile{fakeFile: fixture.file}, nil
	}
	err := atomicfile.WriteFileWithOperations("target", []byte("content"), 0o644, fixture.operations)
	if !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("error = %v, want io.ErrShortWrite", err)
	}
	if fixture.renameCalled {
		t.Fatal("rename called after a short write")
	}
}
