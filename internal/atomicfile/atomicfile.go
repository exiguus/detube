// Package atomicfile writes persistent files without exposing partial content.
package atomicfile

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const dirPerm = 0o755

type file interface {
	Name() string
	Write(p []byte) (int, error)
	Chmod(mode os.FileMode) error
	Sync() error
	Close() error
}

type dirFile interface {
	Sync() error
	Close() error
}

// operations contains the filesystem operations used by writeFile; tests can
// inject failures.
type operations struct {
	MkdirAll   func(path string, perm os.FileMode) error
	CreateTemp func(dir, pattern string) (file, error)
	Remove     func(path string) error
	Rename     func(oldPath, newPath string) error
	OpenDir    func(path string) (dirFile, error)
}

func defaultOperations() operations {
	return operations{
		MkdirAll: os.MkdirAll,
		CreateTemp: func(dir, pattern string) (file, error) {
			return os.CreateTemp(dir, pattern)
		},
		Remove: os.Remove,
		Rename: os.Rename,
		OpenDir: func(path string) (dirFile, error) {
			return os.Open(path)
		},
	}
}

// WriteFile writes data to path atomically via a synced temporary file and
// rename. An error after the rename reports uncertain durability; the complete
// new file is already visible at path.
func WriteFile(path string, data []byte, perm os.FileMode) error {
	return writeFile(path, data, perm, defaultOperations())
}

func writeFile(path string, data []byte, perm os.FileMode, ops operations) error {
	dir := filepath.Dir(path)
	if err := ops.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("create parent directory for %s: %w", path, err)
	}
	tmp, err := ops.CreateTemp(dir, ".detube-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary file for %s: %w", path, err)
	}
	tmpName := tmp.Name()
	defer func() { _ = ops.Remove(tmpName) }()
	written, werr := tmp.Write(data)
	if werr != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temporary file %s: %w", tmpName, werr)
	}
	if written != len(data) {
		_ = tmp.Close()
		return fmt.Errorf("write temporary file %s: wrote %d of %d bytes: %w",
			tmpName, written, len(data), io.ErrShortWrite)
	}
	if cerr := tmp.Chmod(perm); cerr != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temporary file %s: %w", tmpName, cerr)
	}
	if serr := tmp.Sync(); serr != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temporary file %s: %w", tmpName, serr)
	}
	if cerr := tmp.Close(); cerr != nil {
		return fmt.Errorf("close temporary file %s: %w", tmpName, cerr)
	}
	if rerr := ops.Rename(tmpName, path); rerr != nil {
		return fmt.Errorf("replace %s: %w", path, rerr)
	}
	if derr := syncDirectory(dir, ops); derr != nil {
		return derr
	}
	return nil
}

func syncDirectory(dir string, ops operations) error {
	handle, err := ops.OpenDir(dir)
	if err != nil {
		return fmt.Errorf("open parent directory %s: %w", dir, err)
	}
	if serr := handle.Sync(); serr != nil {
		_ = handle.Close()
		return fmt.Errorf("sync parent directory %s: %w", dir, serr)
	}
	if cerr := handle.Close(); cerr != nil {
		return fmt.Errorf("close parent directory %s: %w", dir, cerr)
	}
	return nil
}
