package direct

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"nforename/internal/config"
	"nforename/internal/nfo"
)

func TestResolveInputAcceptsNFOMediaAndBasename(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	nfoPath := writeDirectFile(t, directory, "Movie.nfo", `<movie/>`)
	mediaPath := writeDirectFile(t, directory, "Movie.MKV", "media")
	cfg := resolveTestConfig([]string{".mkv", ".mp4"})
	for _, input := range []string{nfoPath, mediaPath, filepath.Join(directory, "Movie")} {
		got, err := resolveInput(cfg, input)
		if err != nil {
			t.Fatalf("resolveInput(%q): %v", input, err)
		}
		if got.mediaPath != mediaPath || got.nfoPath != nfoPath {
			t.Errorf("resolveInput(%q) = %q, %q; want %q, %q", input, got.mediaPath, got.nfoPath, mediaPath, nfoPath)
		}
	}
}

func TestResolveInputAcceptsDottedBasename(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	nfoPath := writeDirectFile(t, directory, "Show.1080p.av1.nfo", `<episodedetails/>`)
	mediaPath := writeDirectFile(t, directory, "Show.1080p.av1.mkv", "media")
	got, err := resolveInput(resolveTestConfig([]string{".mkv"}), filepath.Join(directory, "Show.1080p.av1"))
	if err != nil {
		t.Fatalf("resolveInput dotted basename: %v", err)
	}
	if got.mediaPath != mediaPath || got.nfoPath != nfoPath {
		t.Errorf("resolveInput = %q, %q; want %q, %q", got.mediaPath, got.nfoPath, mediaPath, nfoPath)
	}
}

func TestResolveInputRejectsMissingOrMultipleMedia(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		files []string
	}{
		{name: "zero", files: []string{"Movie.nfo"}},
		{name: "multiple", files: []string{"Movie.nfo", "Movie.mkv", "Movie.MKV"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			for _, name := range test.files {
				writeDirectFile(t, directory, name, "synthetic")
			}
			if _, err := resolveInput(resolveTestConfig([]string{".mkv"}), filepath.Join(directory, "Movie.nfo")); err == nil {
				t.Fatal("resolveInput succeeded, want media-count error")
			}
		})
	}
}

func TestResolveInputRejectsAmbiguousMediaForEveryInputForm(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	nfoPath := writeDirectFile(t, directory, "Movie.nfo", `<movie/>`)
	mediaPath := writeDirectFile(t, directory, "Movie.mkv", "mkv")
	writeDirectFile(t, directory, "Movie.mp4", "mp4")
	cfg := resolveTestConfig([]string{".mkv", ".mp4"})
	for _, input := range []string{nfoPath, mediaPath, filepath.Join(directory, "Movie")} {
		if _, err := resolveInput(cfg, input); err == nil {
			t.Errorf("resolveInput(%q) accepted multiple same-basename media", input)
		}
	}
}

func TestResolveInputRequiresSidecarForExactMedia(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	mediaPath := writeDirectFile(t, directory, "Movie.mkv", "media")
	_, err := resolveInput(resolveTestConfig([]string{".mkv"}), mediaPath)
	if err == nil || !strings.Contains(err.Error(), "NFO") {
		t.Fatalf("resolveInput error = %v, want missing NFO", err)
	}
}

func TestResolveInputRejectsTVShowNFOWithBatchGuidance(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := writeDirectFile(t, directory, "tvshow.nfo", `<tvshow/>`)
	cfg := resolveTestConfig([]string{".mkv"})
	for _, input := range []string{path, strings.TrimSuffix(path, ".nfo")} {
		_, err := resolveInput(cfg, input)
		if err == nil || !strings.Contains(err.Error(), "--batch") {
			t.Fatalf("resolveInput(%q) error = %v, want batch guidance", input, err)
		}
	}
}

func TestResolveInputRejectsUnsupportedExtensionAndSymlinks(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	unsupported := writeDirectFile(t, directory, "Movie.txt", "text")
	cfg := resolveTestConfig([]string{".mkv"})
	if _, err := resolveInput(cfg, unsupported); err == nil {
		t.Fatal("resolveInput accepted unsupported extension")
	}
	target := writeDirectFile(t, directory, "target.nfo", `<movie/>`)
	link := filepath.Join(directory, "linked.nfo")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := resolveInput(cfg, link); err == nil {
		t.Fatal("resolveInput accepted symlink NFO")
	}
}

func TestTargetResolverReusesDirectoryAndShowDocumentCaches(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	show := filepath.Join(root, "OldShow")
	season := filepath.Join(show, "Season 1")
	if err := os.MkdirAll(season, 0o700); err != nil {
		t.Fatal(err)
	}
	writeDirectFile(t, show, "tvshow.nfo", `<tvshow><title>Show</title></tvshow>`)
	var media []string
	for _, stem := range []string{"One", "Two"} {
		writeDirectFile(t, season, stem+".nfo", `<episodedetails><season>1</season><episode>1</episode></episodedetails>`)
		media = append(media, writeDirectFile(t, season, stem+".mkv", "media"))
	}
	cfg := resolveTestConfig([]string{".mkv"})
	directories := NewDirectoryCache()
	seasonReads := 0
	directories.readDir = func(path string) ([]os.DirEntry, error) {
		if path == season {
			seasonReads++
		}
		return os.ReadDir(path)
	}
	resolver := NewTargetResolver(cfg, directories)
	originalLoad := resolver.documents.load
	showReads := 0
	resolver.documents.load = func(path string) (*nfo.Document, error) {
		if filepath.Base(path) == "tvshow.nfo" {
			showReads++
		}
		return originalLoad(path)
	}

	for _, path := range media {
		target, err := resolver.Resolve(path)
		if err != nil {
			t.Fatalf("Resolve(%s): %v", path, err)
		}
		if target.TitlePath != show {
			t.Errorf("Resolve(%s) title path = %q, want %q", path, target.TitlePath, show)
		}
	}
	if seasonReads != 1 {
		t.Errorf("season directory reads = %d, want 1 cached listing", seasonReads)
	}
	if showReads != 1 {
		t.Errorf("tvshow.nfo reads = %d, want 1 coalesced parse", showReads)
	}
}

func TestDocumentCacheCoalescesConcurrentLoads(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := writeDirectFile(t, directory, "Movie.nfo", `<movie/>`)
	cache := NewDocumentCache()
	originalLoad := cache.load
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	calls := 0
	cache.load = func(path string) (*nfo.Document, error) {
		calls++
		once.Do(func() { close(entered) })
		<-release
		return originalLoad(path)
	}

	var wait sync.WaitGroup
	const readers = 8
	errorsSeen := make(chan error, readers)
	for i := 0; i < readers; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, err := cache.Load(path)
			errorsSeen <- err
		}()
	}
	<-entered
	for i := 0; i < 100; i++ {
		runtime.Gosched()
	}
	close(release)
	wait.Wait()
	close(errorsSeen)
	for err := range errorsSeen {
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
	}
	if calls != 1 {
		t.Errorf("document loader calls = %d, want 1", calls)
	}
}

func resolveInput(cfg *config.Config, input string) (resolvedInput, error) {
	return NewTargetResolver(cfg, nil).resolveRawInput(input)
}

func resolveTestConfig(extensions []string) *config.Config {
	cfg := config.DefaultConfig()
	cfg.Categories = []config.Category{
		{Name: "movies", Kind: config.KindMovie, MediaExtensions: extensions},
		{Name: "tv", Kind: config.KindTV, MediaExtensions: extensions},
		{Name: "mv", Kind: config.KindMusicVideo, MediaExtensions: extensions},
	}
	return cfg
}

func writeDirectFile(t *testing.T, directory, name, body string) string {
	t.Helper()
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
