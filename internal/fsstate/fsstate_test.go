package fsstate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCacheReusesPlanningStats(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := filepath.Join(directory, "movie.nfo")
	if err := os.WriteFile(path, []byte("<movie/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	cache := NewCache()
	if _, err := cache.RegularFile(path); err != nil {
		t.Fatalf("RegularFile: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.RegularFile(path); err != nil {
		t.Errorf("cached RegularFile re-stat failed: %v", err)
	}
	if _, err := RegularFile(path); err == nil {
		t.Error("uncached RegularFile used stale state")
	}
	if _, err := cache.Directory(path); err == nil {
		t.Error("cached Directory accepted a missing directory")
	}
	if _, err := cache.Directory(path); err == nil {
		t.Error("cached Directory lost its error")
	}
}
