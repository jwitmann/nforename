package direct

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveInputAcceptsNFOMediaAndBasename(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	nfoPath := writeDirectFile(t, directory, "Movie.nfo", `<movie/>`)
	mediaPath := writeDirectFile(t, directory, "Movie.MKV", "media")
	for _, input := range []string{nfoPath, mediaPath, filepath.Join(directory, "Movie")} {
		gotMedia, gotNFO, err := resolveInput(input, []string{".mkv", ".mp4"})
		if err != nil {
			t.Fatalf("resolveInput(%q): %v", input, err)
		}
		if gotMedia != mediaPath || gotNFO != nfoPath {
			t.Errorf("resolveInput(%q) = %q, %q; want %q, %q", input, gotMedia, gotNFO, mediaPath, nfoPath)
		}
	}
}

func TestResolveInputAcceptsDottedBasename(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	nfoPath := writeDirectFile(t, directory, "Show.1080p.av1.nfo", `<episodedetails/>`)
	mediaPath := writeDirectFile(t, directory, "Show.1080p.av1.mkv", "media")
	gotMedia, gotNFO, err := resolveInput(filepath.Join(directory, "Show.1080p.av1"), []string{".mkv"})
	if err != nil {
		t.Fatalf("resolveInput dotted basename: %v", err)
	}
	if gotMedia != mediaPath || gotNFO != nfoPath {
		t.Errorf("resolveInput = %q, %q; want %q, %q", gotMedia, gotNFO, mediaPath, nfoPath)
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
			_, _, err := resolveInput(filepath.Join(directory, "Movie.nfo"), []string{".mkv"})
			if err == nil {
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
	for _, input := range []string{nfoPath, mediaPath, filepath.Join(directory, "Movie")} {
		if _, _, err := resolveInput(input, []string{".mkv", ".mp4"}); err == nil {
			t.Errorf("resolveInput(%q) accepted multiple same-basename media", input)
		}
	}
}

func TestResolveInputRequiresSidecarForExactMedia(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	mediaPath := writeDirectFile(t, directory, "Movie.mkv", "media")
	_, _, err := resolveInput(mediaPath, []string{".mkv"})
	if err == nil || !strings.Contains(err.Error(), "NFO") {
		t.Fatalf("resolveInput error = %v, want missing NFO", err)
	}
}

func TestResolveInputRejectsTVShowNFOWithBatchGuidance(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := writeDirectFile(t, directory, "tvshow.nfo", `<tvshow/>`)
	for _, input := range []string{path, strings.TrimSuffix(path, ".nfo")} {
		_, _, err := resolveInput(input, []string{".mkv"})
		if err == nil || !strings.Contains(err.Error(), "--batch") {
			t.Fatalf("resolveInput(%q) error = %v, want batch guidance", input, err)
		}
	}
}

func TestResolveInputRejectsUnsupportedExtensionAndSymlinks(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	unsupported := writeDirectFile(t, directory, "Movie.txt", "text")
	if _, _, err := resolveInput(unsupported, []string{".mkv"}); err == nil {
		t.Fatal("resolveInput accepted unsupported extension")
	}
	target := writeDirectFile(t, directory, "target.nfo", `<movie/>`)
	link := filepath.Join(directory, "linked.nfo")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveInput(link, []string{".mkv"}); err == nil {
		t.Fatal("resolveInput accepted symlink NFO")
	}
}

func writeDirectFile(t *testing.T, directory, name, body string) string {
	t.Helper()
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
