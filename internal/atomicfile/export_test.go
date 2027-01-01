package atomicfile

import "os"

type Operations = operations

type File = file

type DirFile = dirFile

func WriteFileWithOperations(path string, data []byte, perm os.FileMode, ops Operations) error {
	return writeFile(path, data, perm, ops)
}
