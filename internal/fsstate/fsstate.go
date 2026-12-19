// Package fsstate defines shared regular-file and changed-since-read checks.
package fsstate

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// CleanAbsolute converts path to a cleaned absolute path.
func CleanAbsolute(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(absolute), nil
}

// RegularFile inspects path without following a final symlink and requires a
// regular file. Callers retain responsibility for directory-walk symlink policy.
func RegularFile(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	return regularFileInfo(path, info)
}

func regularFileInfo(path string, info os.FileInfo) (os.FileInfo, error) {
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
	return directoryInfo(path, info)
}

func directoryInfo(path string, info os.FileInfo) (os.FileInfo, error) {
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s is a symlink", path)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", path)
	}
	return info, nil
}

type cachedState struct {
	info os.FileInfo
	err  error
}

// Cache reuses read-only stat results during intermediate planning lookups.
// It must not be shared across writes or consulted by apply-time validation;
// final plan construction must use a fresh cache so source baselines and
// target checks are captured at finalization.
type Cache struct {
	mu      sync.Mutex
	entries map[string]cachedState
}

// NewCache creates an empty planning-only stat cache.
func NewCache() *Cache {
	return &Cache{entries: make(map[string]cachedState)}
}

// Lstat returns cached Lstat information or inspects path once.
func (c *Cache) Lstat(path string) (os.FileInfo, error) {
	if c == nil {
		return os.Lstat(path)
	}
	c.mu.Lock()
	if cached, ok := c.entries[path]; ok {
		c.mu.Unlock()
		return cached.info, cached.err
	}
	c.mu.Unlock()
	info, err := os.Lstat(path)
	c.mu.Lock()
	if existing, ok := c.entries[path]; ok {
		c.mu.Unlock()
		return existing.info, existing.err
	}
	c.entries[path] = cachedState{info: info, err: err}
	c.mu.Unlock()
	return info, err
}

// RegularFile is the cached form of RegularFile.
func (c *Cache) RegularFile(path string) (os.FileInfo, error) {
	info, err := c.Lstat(path)
	if err != nil {
		return nil, err
	}
	return regularFileInfo(path, info)
}

// Directory is the cached form of Directory.
func (c *Cache) Directory(path string) (os.FileInfo, error) {
	info, err := c.Lstat(path)
	if err != nil {
		return nil, err
	}
	return directoryInfo(path, info)
}

// Same reports whether two file states represent the same unchanged file.
// Content-byte checks remain the responsibility of callers that retain bytes.
func Same(first, second os.FileInfo) bool {
	return os.SameFile(first, second) &&
		first.Mode() == second.Mode() &&
		first.Size() == second.Size() &&
		first.ModTime().Equal(second.ModTime())
}
