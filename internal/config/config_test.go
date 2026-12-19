package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExampleConfigLoads(t *testing.T) {
	cfg, err := Load("../../config/config.json.example")
	if err != nil {
		t.Fatalf("Load example: %v", err)
	}
	if cfg.Cores != 4 {
		t.Errorf("example cores = %d, want 4", cfg.Cores)
	}
	if !cfg.Batch.Folder || !cfg.Batch.Season || !cfg.Batch.File {
		t.Errorf("example batch = %+v, want all operations", cfg.Batch)
	}
	if len(cfg.Categories) != 3 {
		t.Fatalf("example categories = %d, want 3", len(cfg.Categories))
	}
	for i, category := range cfg.Categories {
		if len(category.MediaExtensions) == 0 {
			t.Errorf("example category %d has no media allowlist", i)
		}
	}
	if cfg.Categories[0].Kind != KindMovie || cfg.Categories[1].Kind != KindTV || cfg.Categories[2].Kind != KindMusicVideo {
		t.Errorf("example kinds = %q, %q, %q", cfg.Categories[0].Kind, cfg.Categories[1].Kind, cfg.Categories[2].Kind)
	}
	if roots := cfg.Categories[1].Roots; len(roots) != 4 || roots[0] != "/mnt/e/tvrip" || roots[2] != "/mnt/e/anime" {
		t.Errorf("example tv roots = %v, want merged TV and anime roots", roots)
	}
	if cfg.Categories[0].Templates.File != "${folder}.${video.height}.${video.codec}.${audio.codec}" {
		t.Errorf("movie file naming pattern = %q, want folder alias without a duplicated year", cfg.Categories[0].Templates.File)
	}
	movieRules := cfg.Categories[0].Cleanup.File.Replace
	if len(movieRules) != 2 || movieRules[0].Pattern != `\.\(\d{4}\)` || movieRules[0].With != "" {
		t.Errorf("movie RE2 rules = %+v, want year removal then separator replacement", movieRules)
	}
	if cfg.Probe.Refresh != RefreshMissing || cfg.Probe.TimeoutSeconds != 60 || cfg.Probe.Workers != 2 {
		t.Errorf("example probe = %+v", cfg.Probe)
	}
}

func TestExampleMusicVideoCategory(t *testing.T) {
	t.Parallel()

	cfg, err := Load("../../config/config.json.example")
	if err != nil {
		t.Fatalf("Load example: %v", err)
	}
	var mv *Category
	for i := range cfg.Categories {
		if cfg.Categories[i].Name == "mv" {
			mv = &cfg.Categories[i]
		}
	}
	if mv == nil {
		t.Fatal("example has no mv category")
	}
	wantExtensions := []string{".avi", ".mpg", ".mpeg", ".mkv", ".flv", ".m2v", ".mov", ".wmv", ".rmv", ".mp4", ".vob", ".asf", ".m4v"}
	if mv.Kind != KindMusicVideo || len(mv.Roots) != 1 || mv.Roots[0] != "/mnt/f/download/mv" {
		t.Errorf("example mv identity/roots = %+v", mv)
	}
	if len(mv.MediaExtensions) != len(wantExtensions) {
		t.Fatalf("example mv extensions = %v, want %v", mv.MediaExtensions, wantExtensions)
	}
	for i, extension := range wantExtensions {
		if mv.MediaExtensions[i] != extension {
			t.Errorf("example mv extension %d = %q, want %q", i, mv.MediaExtensions[i], extension)
		}
	}
	if mv.Templates.Folder != "" || mv.Templates.Season != "" {
		t.Errorf("example mv folder/season templates = %q/%q, want blank", mv.Templates.Folder, mv.Templates.Season)
	}
	wantFile := "${musicvideo.artist[0]}.${musicvideo.title}.${musicvideo.year}.${video.height}.${video.codec}.${audio.codec}"
	if mv.Templates.File != wantFile {
		t.Errorf("example mv file template = %q, want %q", mv.Templates.File, wantFile)
	}
}

func TestLoadCategoryMediaExtensionsAndRejectLegacyGlobalList(t *testing.T) {
	t.Parallel()

	cfg, err := Load(writeConfig(t, `{"categories":[{"name":"mv","kind":"musicvideo","roots":[],"media_extensions":[".flv",".mkv"],"templates":{"folder":"","season":"","file":""}}]}`))
	if err != nil {
		t.Fatalf("Load category extensions: %v", err)
	}
	if len(cfg.Categories) != 1 || len(cfg.Categories[0].MediaExtensions) != 2 || cfg.Categories[0].MediaExtensions[0] != ".flv" {
		t.Errorf("category extensions = %+v", cfg.Categories)
	}
	if _, err := Load(writeConfig(t, `{"media_extensions":[".mkv"]}`)); err == nil {
		t.Fatal("Load accepted legacy top-level media_extensions")
	}
}

func TestLoadMissingFileUsesNeutralDefaultsWithoutWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load missing: %v", err)
	}
	if len(cfg.Categories) != 0 {
		t.Errorf("missing config has active library settings: %+v", cfg)
	}
	if !cfg.Batch.Folder || !cfg.Batch.Season || !cfg.Batch.File {
		t.Errorf("default batch = %+v, want all operations", cfg.Batch)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("Load created a missing config; stat error = %v", err)
	}
}

func TestLoadRejectsInvalidJSONDocuments(t *testing.T) {
	tests := map[string]string{
		"malformed":             `{not json`,
		"unknown":               `{"unknown": true}`,
		"trailing":              `{}` + `{}`,
		"null":                  `null`,
		"case variant":          `{"PROBE":{"REFRESH":"never","COMMAND":[]}}`,
		"nested null":           `{"probe":{"timeout_seconds":null}}`,
		"duplicate case bypass": `{"batch":{"FOLDER":false},"batch":{}}`,
		"duplicate null bypass": `{"probe":{"timeout_seconds":null,"timeout_seconds":60}}`,
		"exact duplicate":       `{"batch":{"folder":false,"folder":true}}`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			path := writeConfig(t, body)
			if _, err := Load(path); err == nil {
				t.Fatalf("Load(%s) succeeded, want error", body)
			}
		})
	}
}

func TestLoadDefaultsSurviveOmittedFields(t *testing.T) {
	cfg, err := Load(writeConfig(t, `{"probe":{"refresh":"never","command":[]}}`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Probe.Refresh != RefreshNever || len(cfg.Probe.Command) != 0 {
		t.Errorf("probe override = %+v", cfg.Probe)
	}
	if cfg.Cores <= 0 || cfg.Cores > MaxCores {
		t.Errorf("default cores = %d, want positive bounded value", cfg.Cores)
	}
	if cfg.Probe.TimeoutSeconds != 60 || cfg.Probe.Workers != 2 {
		t.Errorf("omitted probe defaults were not retained: %+v", cfg.Probe)
	}
}

func TestValidateAllowsSameExtensionInDifferentCategories(t *testing.T) {
	t.Parallel()

	cfg := DefaultConfig()
	cfg.Categories = []Category{
		{Name: "movies", Kind: KindMovie, MediaExtensions: []string{".mkv"}},
		{Name: "tv", Kind: KindTV, MediaExtensions: []string{".mkv"}},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate cross-category extension reuse: %v", err)
	}
}

func TestValidateAcceptsTVKindAndLegacyShowAlias(t *testing.T) {
	t.Parallel()

	for _, kind := range []Kind{KindTV, KindShow} {
		cfg := DefaultConfig()
		cfg.Categories = []Category{{
			Name:            "tv",
			Kind:            kind,
			MediaExtensions: []string{".mkv"},
			Templates:       Templates{Season: `S${season, "%02d"}`},
		}}
		if err := cfg.Validate(); err != nil {
			t.Errorf("Validate kind %q: %v", kind, err)
		}
		if !kind.Episodic() || !kind.Supported() {
			t.Errorf("kind %q must be supported episodic behavior", kind)
		}
	}
}

func TestDefaultConfigReturnsIndependentSlices(t *testing.T) {
	first := DefaultConfig()
	first.Probe.Command[0] = "changed"
	second := DefaultConfig()
	if second.Probe.Command[0] != "ffprobe" {
		t.Errorf("default probe command mutated through another config: %v", second.Probe.Command)
	}
}

func TestValidateRejectsUnsafeOrAmbiguousConfiguration(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(*Config)
		wantErr string
	}{
		{name: "bad extension", mutate: func(c *Config) {
			c.Categories = []Category{{Name: "x", Kind: KindMovie, MediaExtensions: []string{"mkv"}}}
		}, wantErr: "media_extensions"},
		{name: "duplicate extension", mutate: func(c *Config) {
			c.Categories = []Category{{Name: "x", Kind: KindMovie, MediaExtensions: []string{".mkv", ".MKV"}}}
		}, wantErr: "duplicate"},
		{name: "bad cores zero", mutate: func(c *Config) { c.Cores = 0 }, wantErr: "cores"},
		{name: "bad cores negative", mutate: func(c *Config) { c.Cores = -1 }, wantErr: "cores"},
		{name: "bad cores large", mutate: func(c *Config) { c.Cores = MaxCores + 1 }, wantErr: "cores"},
		{name: "bad timeout", mutate: func(c *Config) { c.Probe.TimeoutSeconds = 0 }, wantErr: "timeout_seconds"},
		{name: "overflow timeout", mutate: func(c *Config) { c.Probe.TimeoutSeconds = 9223372037 }, wantErr: "timeout_seconds"},
		{name: "bad workers", mutate: func(c *Config) { c.Probe.Workers = 0 }, wantErr: "workers"},
		{name: "bad refresh", mutate: func(c *Config) { c.Probe.Refresh = "sometimes" }, wantErr: "probe.refresh"},
		{name: "missing prober", mutate: func(c *Config) { c.Probe.Command = nil }, wantErr: "probe.command"},
		{name: "unnamed category", mutate: func(c *Config) { c.Categories = []Category{{Kind: KindMovie}} }, wantErr: "name"},
		{name: "bad kind", mutate: func(c *Config) { c.Categories = []Category{{Name: "x", Kind: "unknown"}} }, wantErr: "unsupported kind"},
		{name: "relative root", mutate: func(c *Config) { c.Categories = []Category{{Name: "x", Kind: KindMovie, Roots: []string{"relative"}}} }, wantErr: "absolute"},
		{name: "duplicate tv kind", mutate: func(c *Config) {
			c.Categories = []Category{
				{Name: "tv", Kind: KindTV, MediaExtensions: []string{".mkv"}},
				{Name: "anime", Kind: KindTV, MediaExtensions: []string{".mkv"}},
			}
		}, wantErr: `duplicate category kind "tv"`},
		{name: "duplicate legacy show kind", mutate: func(c *Config) {
			c.Categories = []Category{
				{Name: "tv", Kind: KindTV, MediaExtensions: []string{".mkv"}},
				{Name: "anime", Kind: KindShow, MediaExtensions: []string{".mkv"}},
			}
		}, wantErr: `duplicate category kind "tv"`},
		{name: "cross-category duplicate root", mutate: func(c *Config) {
			c.Categories = []Category{
				{Name: "movies", Kind: KindMovie, Roots: []string{"/mnt/media"}},
				{Name: "tv", Kind: KindTV, Roots: []string{"/mnt/a/../media"}},
			}
		}, wantErr: "duplicate root"},
		{name: "movie season", mutate: func(c *Config) {
			c.Categories = []Category{{Name: "x", Kind: KindMovie, Templates: Templates{Season: "Season ${season}"}}}
		}, wantErr: "season template"},
		{name: "music video folder", mutate: func(c *Config) {
			c.Categories = []Category{{Name: "x", Kind: KindMusicVideo, Templates: Templates{Folder: "${musicvideo.artist[0]}"}}}
		}, wantErr: "folder template"},
		{name: "music video season", mutate: func(c *Config) {
			c.Categories = []Category{{Name: "x", Kind: KindMusicVideo, Templates: Templates{Season: "S${season}"}}}
		}, wantErr: "season template"},
		{name: "invalid RE2", mutate: func(c *Config) {
			c.Categories = []Category{{Name: "x", Kind: KindMovie, Cleanup: Cleanup{File: CleanupRules{Replace: []Replacement{{Pattern: "("}}}}}}
		}, wantErr: "replace[0]"},
		{name: "empty RE2", mutate: func(c *Config) {
			c.Categories = []Category{{Name: "x", Kind: KindMovie, Cleanup: Cleanup{Folder: CleanupRules{Replace: []Replacement{{Pattern: ""}}}}}}
		}, wantErr: "must not be empty"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := DefaultConfig()
			test.mutate(cfg)
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("Validate error = %v, want containing %q", err, test.wantErr)
			}
		})
	}
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
