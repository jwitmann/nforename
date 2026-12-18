// Package direct resolves and executes exact single-file NFO rename workflows.
package direct

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rename-tool/internal/fsstate"
)

func resolveInput(input string, extensions []string) (mediaPath, nfoPath string, returnErr error) {
	if input == "" {
		return "", "", fmt.Errorf("direct input path must not be empty")
	}
	absolute, err := filepath.Abs(input)
	if err != nil {
		return "", "", fmt.Errorf("resolve direct input %s: %w", input, err)
	}
	absolute = filepath.Clean(absolute)
	extension := filepath.Ext(absolute)
	switch {
	case strings.EqualFold(extension, ".nfo"):
		nfoPath = absolute
		if filepath.Base(nfoPath) == "tvshow.nfo" {
			return "", "", fmt.Errorf("direct tvshow.nfo has no media file; use --batch on the show root")
		}
		if _, err := fsstate.RegularFile(nfoPath); err != nil {
			return "", "", fmt.Errorf("resolve direct NFO: %w", err)
		}
		mediaPath, err = findSameBasenameMedia(nfoPath, extensions)
		if err != nil {
			return "", "", err
		}
		return mediaPath, nfoPath, nil
	case IsMediaExtension(extension, extensions):
		mediaPath = absolute
		if _, err := fsstate.RegularFile(mediaPath); err != nil {
			return "", "", fmt.Errorf("resolve direct media: %w", err)
		}
		nfoPath = SameBasenameNFO(mediaPath)
		if _, err := fsstate.RegularFile(nfoPath); err != nil {
			return "", "", fmt.Errorf("direct media requires same-basename NFO %s: %w", nfoPath, err)
		}
		matchedMedia, err := findSameBasenameMedia(nfoPath, extensions)
		if err != nil {
			return "", "", err
		}
		if matchedMedia != mediaPath {
			return "", "", fmt.Errorf("direct media %s does not match resolved media %s", mediaPath, matchedMedia)
		}
		return mediaPath, nfoPath, nil
	case extension == "":
		return resolveBasename(absolute, extensions)
	default:
		if _, err := fsstate.RegularFile(absolute + ".nfo"); err == nil {
			return resolveBasename(absolute, extensions)
		}
		return "", "", fmt.Errorf("direct input %s has unsupported extension %q", absolute, extension)
	}
}

func resolveBasename(absolute string, extensions []string) (string, string, error) {
	nfoPath := absolute + ".nfo"
	if filepath.Base(nfoPath) == "tvshow.nfo" {
		return "", "", fmt.Errorf("direct tvshow.nfo has no media file; use --batch on the show root")
	}
	if _, err := fsstate.RegularFile(nfoPath); err != nil {
		return "", "", fmt.Errorf("resolve direct basename NFO: %w", err)
	}
	mediaPath, err := findSameBasenameMedia(nfoPath, extensions)
	if err != nil {
		return "", "", err
	}
	return mediaPath, nfoPath, nil
}

func findSameBasenameMedia(path string, extensions []string) (string, error) {
	directory := filepath.Dir(path)
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", fmt.Errorf("scan direct media directory %s: %w", directory, err)
	}
	var matches []string
	for _, entry := range entries {
		extension := filepath.Ext(entry.Name())
		if !IsMediaExtension(extension, extensions) || strings.TrimSuffix(entry.Name(), extension) != stem {
			continue
		}
		candidate := filepath.Join(directory, entry.Name())
		if _, err := fsstate.RegularFile(candidate); err == nil {
			matches = append(matches, candidate)
		}
	}
	if len(matches) != 1 {
		return "", fmt.Errorf("direct NFO %s has %d same-basename media matches; want exactly one", path, len(matches))
	}
	return matches[0], nil
}

// SameBasenameNFO returns the exact lowercase-NFO sidecar for a media path.
func SameBasenameNFO(mediaPath string) string {
	extension := filepath.Ext(mediaPath)
	return strings.TrimSuffix(mediaPath, extension) + ".nfo"
}

// IsMediaExtension matches configured extensions case-insensitively.
func IsMediaExtension(extension string, extensions []string) bool {
	for _, configured := range extensions {
		if strings.EqualFold(extension, configured) {
			return true
		}
	}
	return false
}
