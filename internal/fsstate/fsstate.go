// Package fsstate defines shared regular-file and changed-since-read checks.
package fsstate

import (
	"fmt"
	"os"
)

// RegularFile inspects path without following a final symlink and requires a
// regular file. Callers retain responsibility for directory-walk symlink policy.
func RegularFile(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s is a symlink", path)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return info, nil
}

// Directory inspects path without following a final symlink and requires a directory.
func Directory(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s is a symlink", path)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", path)
	}
	return info, nil
}

// Same reports whether two file states represent the same unchanged file.
// Content-byte checks remain the responsibility of callers that retain bytes.
func Same(first, second os.FileInfo) bool {
	return os.SameFile(first, second) &&
		first.Mode() == second.Mode() &&
		first.Size() == second.Size() &&
		first.ModTime().Equal(second.ModTime())
}
