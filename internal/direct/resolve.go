// Package direct resolves and executes exact single-file NFO rename workflows.
package direct

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rename-tool/internal/config"
	"rename-tool/internal/fsstate"
	"rename-tool/internal/nfo"
)

type resolvedInput struct {
	category  config.Category
	mediaPath string
	nfoPath   string
	document  *nfo.Document
}

func resolveInput(cfg *config.Config, input string) (resolvedInput, error) {
	if input == "" {
		return resolvedInput{}, fmt.Errorf("direct input path must not be empty")
	}
	absolute, err := filepath.Abs(input)
	if err != nil {
		return resolvedInput{}, fmt.Errorf("resolve direct input %s: %w", input, err)
	}
	absolute = filepath.Clean(absolute)
	extension := filepath.Ext(absolute)
	switch {
	case strings.EqualFold(extension, ".nfo"):
		if filepath.Base(absolute) == "tvshow.nfo" {
			return resolvedInput{}, tvshowNFOError()
		}
		if _, err := fsstate.RegularFile(absolute); err != nil {
			return resolvedInput{}, fmt.Errorf("resolve direct NFO: %w", err)
		}
		return resolveNFOWithMedia(cfg, absolute)
	case extension == "":
		return resolveBasename(cfg, absolute)
	case IsMediaExtension(extension, SupportedMediaExtensions(cfg)):
		if _, err := fsstate.RegularFile(absolute); err != nil {
			return resolvedInput{}, fmt.Errorf("resolve direct media: %w", err)
		}
		return resolveMedia(cfg, absolute, SameBasenameNFO(absolute))
	default:
		dotted := absolute + ".nfo"
		if _, err := fsstate.RegularFile(dotted); err == nil {
			return resolveNFOWithMedia(cfg, dotted)
		}
		if _, err := fsstate.RegularFile(absolute); err == nil {
			return resolveMedia(cfg, absolute, SameBasenameNFO(absolute))
		}
		return resolvedInput{}, fmt.Errorf("direct input %s has unsupported extension %q", absolute, extension)
	}
}

func resolveBasename(cfg *config.Config, absolute string) (resolvedInput, error) {
	nfoPath := absolute + ".nfo"
	if filepath.Base(nfoPath) == "tvshow.nfo" {
		return resolvedInput{}, tvshowNFOError()
	}
	if _, err := fsstate.RegularFile(nfoPath); err != nil {
		return resolvedInput{}, fmt.Errorf("resolve direct basename NFO: %w", err)
	}
	return resolveNFOWithMedia(cfg, nfoPath)
}

func resolveNFOWithMedia(cfg *config.Config, nfoPath string) (resolvedInput, error) {
	document, category, err := loadCategoryNFO(cfg, nfoPath)
	if err != nil {
		return resolvedInput{}, err
	}
	mediaPath, err := findSameBasenameMedia(nfoPath, category.MediaExtensions)
	if err != nil {
		return resolvedInput{}, err
	}
	return resolvedInput{category: category, mediaPath: mediaPath, nfoPath: nfoPath, document: document}, nil
}

func resolveMedia(cfg *config.Config, mediaPath, nfoPath string) (resolvedInput, error) {
	if _, err := fsstate.RegularFile(nfoPath); err != nil {
		return resolvedInput{}, fmt.Errorf("direct media requires same-basename NFO %s: %w", nfoPath, err)
	}
	document, category, err := loadCategoryNFO(cfg, nfoPath)
	if err != nil {
		return resolvedInput{}, err
	}
	extension := filepath.Ext(mediaPath)
	if !IsMediaExtension(extension, category.MediaExtensions) {
		return resolvedInput{}, fmt.Errorf("direct media %s extension %q is not allowed by category %q", mediaPath, extension, category.Name)
	}
	matchedMedia, err := findSameBasenameMedia(nfoPath, category.MediaExtensions)
	if err != nil {
		return resolvedInput{}, err
	}
	if matchedMedia != mediaPath {
		return resolvedInput{}, fmt.Errorf("direct media %s does not match resolved media %s", mediaPath, matchedMedia)
	}
	return resolvedInput{category: category, mediaPath: mediaPath, nfoPath: nfoPath, document: document}, nil
}

func loadCategoryNFO(cfg *config.Config, nfoPath string) (*nfo.Document, config.Category, error) {
	document, err := nfo.ReadFile(nfoPath)
	if err != nil {
		return nil, config.Category{}, err
	}
	category, err := CategoryForDocument(cfg, document)
	if err != nil {
		return nil, config.Category{}, fmt.Errorf("direct NFO %s: %w", nfoPath, err)
	}
	return document, category, nil
}

func tvshowNFOError() error {
	return fmt.Errorf("direct tvshow.nfo has no media file; use --batch on the show root")
}

// CategoryForDocument selects the configured category by the mandatory NFO root.
func CategoryForDocument(cfg *config.Config, document *nfo.Document) (config.Category, error) {
	if document == nil || document.Root() == nil {
		return config.Category{}, fmt.Errorf("missing NFO document")
	}
	var kind config.Kind
	switch document.Root().Name.Local {
	case "movie":
		kind = config.KindMovie
	case "episodedetails":
		kind = config.KindTV
	case "musicvideo":
		kind = config.KindMusicVideo
	case "tvshow":
		return config.Category{}, fmt.Errorf("tvshow.nfo supplies show metadata, not a media unit NFO")
	default:
		return config.Category{}, fmt.Errorf("unexpected NFO root %q", document.Root().Name.Local)
	}
	return CategoryForKind(cfg, kind)
}

// CategoryForKind returns the unique configured category for kind.
func CategoryForKind(cfg *config.Config, kind config.Kind) (config.Category, error) {
	if cfg == nil {
		return config.Category{}, fmt.Errorf("category lookup requires configuration")
	}
	if !kind.Supported() {
		return config.Category{}, fmt.Errorf("kind %q is out of scope", kind)
	}
	match := -1
	for i, category := range cfg.Categories {
		if category.Kind == kind || (kind.Episodic() && category.Kind.Episodic()) {
			if match >= 0 {
				return config.Category{}, fmt.Errorf("multiple categories configured for kind %q", kind)
			}
			match = i
		}
	}
	if match < 0 {
		return config.Category{}, fmt.Errorf("no configured category for NFO kind %q", kind)
	}
	return cfg.Categories[match], nil
}

// SupportedMediaExtensions returns the union of configured supported-category
// media extensions used to recognize candidate media before reading its NFO.
func SupportedMediaExtensions(cfg *config.Config) []string {
	if cfg == nil {
		return nil
	}
	var extensions []string
	for _, category := range cfg.Categories {
		if category.Kind.Supported() {
			extensions = append(extensions, category.MediaExtensions...)
		}
	}
	return extensions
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
