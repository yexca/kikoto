package localfs

import (
	"io/fs"
	"path/filepath"
	"sync"
)

// readFaults holds the absolute directories whose read an injected fault
// fails. It is empty outside tests.
var readFaults sync.Map

// FailDirectoryReadsForTest makes the discovery walks treat each directory as
// one whose read is denied, exactly as the walk sees a folder it lacks
// permission to open, without relying on file permissions, which Windows and
// root do not enforce. Paths are absolute and match the walk's own spelling.
// The returned function removes the faults. Production code never calls it.
func FailDirectoryReadsForTest(directories ...string) (restore func()) {
	cleaned := make([]string, 0, len(directories))
	for _, directory := range directories {
		cleaned = append(cleaned, filepath.Clean(directory))
		readFaults.Store(cleaned[len(cleaned)-1], true)
	}
	return func() {
		for _, directory := range cleaned {
			readFaults.Delete(directory)
		}
	}
}

// walkDir is filepath.WalkDir with the injected read faults applied. A faulted
// directory is entered like any other, so the visitor first sees it
// readable; when the visitor descends into it, the read fails and the visitor
// sees the error, the order filepath.WalkDir reports a real failed read in.
func walkDir(root string, visit fs.WalkDirFunc) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry == nil || !entry.IsDir() {
			return visit(path, entry, err)
		}
		if _, faulted := readFaults.Load(filepath.Clean(path)); !faulted {
			return visit(path, entry, err)
		}
		if err := visit(path, entry, nil); err != nil {
			return err
		}
		return visit(path, entry, &fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission})
	})
}
