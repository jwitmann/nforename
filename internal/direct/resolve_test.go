package direct

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rename-tool/internal/config"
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
