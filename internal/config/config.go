// Package config loads and validates nforename's JSON configuration.
// A missing file produces neutral, no-library defaults and writes nothing.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const DefaultPath = "config/config.json"

const (
	RefreshMissing = "missing"
	RefreshAlways  = "always"
	RefreshNever   = "never"
)

// Kind determines discovery and NFO association semantics. Episodic content
// (TV and anime alike) uses KindTV; KindShow is accepted as a legacy alias.
type Kind string

const (
	KindMovie      Kind = "movie"
	KindTV         Kind = "tv"
	KindShow       Kind = "show" // legacy spelling for KindTV
	KindMusicVideo Kind = "musicvideo"
	KindAudio      Kind = "audio"
)

// Episodic reports whether kind represents episodic shows (TV and anime alike).
func (k Kind) Episodic() bool {
	return k == KindTV || k == KindShow
}

// Supported reports whether kind has an implemented workflow. Audio is legacy
// and inert; only the NFO roots movie, episodedetails, and musicvideo select it.
func (k Kind) Supported() bool {
	return k == KindMovie || k.Episodic() || k == KindMusicVideo
}

// canonicalKind folds the legacy show spelling into tv for uniqueness checks.
func canonicalKind(k Kind) Kind {
	if k == KindShow {
		return KindTV
	}
	return k
}

// Batch selects operations used by --batch when no operation flags are given.
type Batch struct {
	Folder bool `json:"folder"`
	Season bool `json:"season"`
	File   bool `json:"file"`
}

// Probe configures the external ffprobe-compatible JSON command. Command is an
// argv array and is executed directly, never through a shell.
type Probe struct {
	Command        []string `json:"command"`
	Refresh        string   `json:"refresh"`
	TimeoutSeconds int64    `json:"timeout_seconds"`
	Workers        int64    `json:"workers"`
}

// Templates contains basename/path-component templates. Blank means disabled.
type Templates struct {
	Folder string `json:"folder"`
	Season string `json:"season"`
	File   string `json:"file"`
}

// Replacement is the JSON form of $replace(pattern, replacement). Pattern uses
// Go's RE2-compatible regexp syntax; With supports $1, $2, ${name}, and $$.
type Replacement struct {
	Pattern string `json:"pattern"`
	With    string `json:"with"`
}

// CleanupRules are applied in order: RE2 replacements, space replacement,
// colon replacement, then best-effort ASCII folding.
type CleanupRules struct {
	Replace          []Replacement `json:"replace"`
	SpaceReplacement string        `json:"space_replacement"`
	ColonReplacement string        `json:"colon_replacement"`
	ASCIIFolding     bool          `json:"ascii_folding"`
}

// Cleanup separates cleanup behavior for each path component.
type Cleanup struct {
	Folder CleanupRules `json:"folder"`
	Season CleanupRules `json:"season"`
	File   CleanupRules `json:"file"`
}

// Category binds roots and their allowed media extensions to one discovery kind
// and its templates. Empty roots or extensions make discovery inert.
type Category struct {
	Name            string    `json:"name"`
	Kind            Kind      `json:"kind"`
	Roots           []string  `json:"roots"`
	MediaExtensions []string  `json:"media_extensions"`
	Templates       Templates `json:"templates"`
	Cleanup         Cleanup   `json:"cleanup"`
}

// MaxCores bounds the configured read-only planning worker count.
const MaxCores = 4096

// Config mirrors config/config.json.example. Persisted numeric settings use
// explicit int64 types.
type Config struct {
	CompanionSuffixes []string   `json:"companion_suffixes"`
	Cores             int64      `json:"cores"`
	Batch             Batch      `json:"batch"`
	Probe             Probe      `json:"probe"`
	Categories        []Category `json:"categories"`
}

// DefaultConfig returns no roots, extensions, or templates. Batch defaults to
// folder+season+file, and probing defaults to missing streamdetails only.
func DefaultConfig() *Config {
	return &Config{
		Cores: int64(runtime.GOMAXPROCS(0)),
		Batch: Batch{Folder: true, Season: true, File: true},
		Probe: Probe{
			Command:        []string{"ffprobe", "-v", "error", "-show_streams", "-show_format", "-of", "json"},
			Refresh:        RefreshMissing,
			TimeoutSeconds: 60,
			Workers:        2,
		},
	}
}

// Load decodes one strict JSON document over defaults. Unknown keys and
// trailing JSON values are errors so configuration typos cannot silently alter
// rename behavior. A missing file is not an error and is never created.
func Load(path string) (*Config, error) {
	if path == "" {
		path = DefaultPath
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DefaultConfig(), nil
		}
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	if err := validateJSONSchema(data, reflect.TypeOf(Config{}), "config"); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	cfg := DefaultConfig()
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return cfg, nil
}

// validateJSONSchema supplies the strictness encoding/json deliberately does
// not: exact key spelling, duplicate rejection, object/array structure, and
// non-null values. The ordinary decoder remains responsible for primitives.
func validateJSONSchema(data []byte, typ reflect.Type, path string) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := validateJSONValue(decoder, typ, path); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("config contains multiple JSON values")
		}
		return fmt.Errorf("invalid trailing JSON data: %w", err)
	}
	return nil
}

func validateJSONValue(decoder *json.Decoder, typ reflect.Type, path string) error {
	token, err := decoder.Token()
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if token == nil {
		return fmt.Errorf("%s must not be null", path)
	}
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	switch typ.Kind() {
	case reflect.Struct:
		return validateJSONObject(decoder, token, typ, path)
	case reflect.Slice:
		return validateJSONArray(decoder, token, typ.Elem(), path)
	default:
		if _, compound := token.(json.Delim); compound {
			return fmt.Errorf("%s must be a JSON scalar", path)
		}
		return nil
	}
}

func validateJSONObject(decoder *json.Decoder, token json.Token, typ reflect.Type, path string) error {
	if delimiter, ok := token.(json.Delim); !ok || delimiter != '{' {
		return fmt.Errorf("%s must be a JSON object", path)
	}
	fields := make(map[string]reflect.Type, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name == "-" {
			continue
		}
		if name == "" {
			name = field.Name
		}
		fields[name] = field.Type
	}

	seen := make(map[string]struct{})
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return fmt.Errorf("read key in %s: %w", path, err)
		}
		name, ok := keyToken.(string)
		if !ok {
			return fmt.Errorf("%s contains a non-string object key", path)
		}
		if _, duplicate := seen[name]; duplicate {
			return fmt.Errorf("%s contains duplicate key %q", path, name)
		}
		seen[name] = struct{}{}
		fieldType, exists := fields[name]
		if !exists {
			return fmt.Errorf("%s contains unknown key %q", path, name)
		}
		if err := validateJSONValue(decoder, fieldType, path+"."+name); err != nil {
			return err
		}
	}
	_, err := decoder.Token()
	return err
}

func validateJSONArray(decoder *json.Decoder, token json.Token, elementType reflect.Type, path string) error {
	if delimiter, ok := token.(json.Delim); !ok || delimiter != '[' {
		return fmt.Errorf("%s must be a JSON array", path)
	}
	for i := 0; decoder.More(); i++ {
		if err := validateJSONValue(decoder, elementType, fmt.Sprintf("%s[%d]", path, i)); err != nil {
			return err
		}
	}
	_, err := decoder.Token()
	return err
}

// Validate checks structural safety and compiles cleanup RE2 patterns.
// Template parsing is performed by the planning phase before any write.
func (c *Config) Validate() error {
	if err := validateStrings("companion_suffixes", c.CompanionSuffixes, false); err != nil {
		return err
	}
	if c.Cores <= 0 {
		return fmt.Errorf("cores must be positive")
	}
	if c.Cores > MaxCores {
		return fmt.Errorf("cores must not exceed %d", MaxCores)
	}
	if c.Probe.TimeoutSeconds <= 0 {
		return fmt.Errorf("probe.timeout_seconds must be positive")
	}
	const maxDuration = time.Duration(1<<63 - 1)
	if c.Probe.TimeoutSeconds > int64(maxDuration/time.Second) {
		return fmt.Errorf("probe.timeout_seconds is too large")
	}
	if c.Probe.Workers <= 0 {
		return fmt.Errorf("probe.workers must be positive")
	}
	switch c.Probe.Refresh {
	case RefreshMissing, RefreshAlways, RefreshNever:
	default:
		return fmt.Errorf("probe.refresh must be %q, %q, or %q", RefreshMissing, RefreshAlways, RefreshNever)
	}
	if c.Probe.Refresh != RefreshNever && len(c.Probe.Command) == 0 {
		return fmt.Errorf("probe.command must not be empty unless probe.refresh is %q", RefreshNever)
	}
	for _, arg := range c.Probe.Command {
		if arg == "" {
			return fmt.Errorf("probe.command must not contain empty arguments")
		}
	}

	return validateCategories(c.Categories)
}

func validateCategories(categories []Category) error {
	seenNames := make(map[string]struct{}, len(categories))
	seenKinds := make(map[Kind]string, len(categories))
	rootOwners := make(map[string]string)
	for i, category := range categories {
		if err := validateStrings(fmt.Sprintf("categories[%d].media_extensions", i), category.MediaExtensions, true); err != nil {
			return err
		}
		if category.Name == "" {
			return fmt.Errorf("categories[%d].name must not be empty", i)
		}
		if _, exists := seenNames[category.Name]; exists {
			return fmt.Errorf("duplicate category name %q", category.Name)
		}
		seenNames[category.Name] = struct{}{}
		if category.Kind.Supported() {
			canonical := canonicalKind(category.Kind)
			if owner, exists := seenKinds[canonical]; exists {
				return fmt.Errorf("duplicate category kind %q in categories %q and %q", canonical, owner, category.Name)
			}
			seenKinds[canonical] = category.Name
		}
		switch {
		case category.Kind.Episodic():
		case category.Kind == KindMovie || category.Kind == KindMusicVideo || category.Kind == KindAudio:
			if category.Templates.Season != "" {
				return fmt.Errorf("category %q: season template requires an episodic kind such as %q", category.Name, KindTV)
			}
			if category.Kind == KindMusicVideo && category.Templates.Folder != "" {
				return fmt.Errorf("category %q: folder template is unsupported for kind %q", category.Name, KindMusicVideo)
			}
		default:
			return fmt.Errorf("category %q has unsupported kind %q", category.Name, category.Kind)
		}
		for _, root := range category.Roots {
			if root == "" || !filepath.IsAbs(root) {
				return fmt.Errorf("category %q roots must be non-empty absolute paths", category.Name)
			}
			clean := filepath.Clean(root)
			if owner, exists := rootOwners[clean]; exists {
				return fmt.Errorf("duplicate root %q in categories %q and %q", clean, owner, category.Name)
			}
			rootOwners[clean] = category.Name
		}
		if err := validateCleanup(category.Name, category.Cleanup); err != nil {
			return err
		}
	}
	return nil
}

func validateCleanup(categoryName string, cleanup Cleanup) error {
	targets := []struct {
		name  string
		rules CleanupRules
	}{
		{name: "folder", rules: cleanup.Folder},
		{name: "season", rules: cleanup.Season},
		{name: "file", rules: cleanup.File},
	}
	for _, target := range targets {
		for i, replacement := range target.rules.Replace {
			if replacement.Pattern == "" {
				return fmt.Errorf("category %q cleanup.%s.replace[%d].pattern must not be empty", categoryName, target.name, i)
			}
			if _, err := regexp.Compile(replacement.Pattern); err != nil {
				return fmt.Errorf("category %q cleanup.%s.replace[%d]: %w", categoryName, target.name, i, err)
			}
		}
	}
	return nil
}

func validateStrings(name string, values []string, requireDot bool) error {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" || strings.ContainsAny(value, `/\\`) || (requireDot && !strings.HasPrefix(value, ".")) {
			return fmt.Errorf("%s contains invalid value %q", name, value)
		}
		key := strings.ToLower(value)
		if _, exists := seen[key]; exists {
			return fmt.Errorf("%s contains duplicate value %q", name, value)
		}
		seen[key] = struct{}{}
	}
	return nil
}
