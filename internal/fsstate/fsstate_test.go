package fsstate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDirectoryAndRegularFileRejectWrongKinds(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	file := filepath.Join(directory, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Directory(file); err == nil {
		t.Error("Directory accepted a regular file")
	}
	if _, err := RegularFile(directory); err == nil {
		t.Error("RegularFile accepted a directory")
	}
	link := filepath.Join(directory, "link")
	if err := os.Symlink(directory, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := Directory(link); err == nil {
		t.Error("Directory accepted a symlink")
	}
	if _, err := RegularFile(link); err == nil {
		t.Error("RegularFile accepted a symlink")
	}
}

func TestIdentityMatchesHardlinks(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	first := filepath.Join(directory, "first")
	second := filepath.Join(directory, "second")
	if err := os.WriteFile(first, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(first, second); err != nil {
		t.Skipf("hardlinks unsupported: %v", err)
	}
	firstInfo, err := RegularFile(first)
	if err != nil {
		t.Fatal(err)
	}
	secondInfo, err := RegularFile(second)
	if err != nil {
		t.Fatal(err)
	}
	firstID, ok := Identity(firstInfo)
	if !ok {
		t.Skip("platform does not expose file identities")
	}
	secondID, ok := Identity(secondInfo)
	if !ok || firstID != secondID {
		t.Fatalf("hardlink identities = %q/%t and %q/%t, want equal", firstID, ok, secondID, ok)
	}
}

func TestCleanAbsolute(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	got, err := CleanAbsolute(filepath.Join(directory, "sub", "..", "file"))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(directory, "file"); got != want {
		t.Fatalf("CleanAbsolute = %q, want %q", got, want)
	}
}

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
