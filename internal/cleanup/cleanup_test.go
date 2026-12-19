package cleanup

import (
	"strings"
	"testing"

	"rename-tool/internal/config"
)

func TestCleanAppliesOrderedRE2AndGenericRules(t *testing.T) {
	t.Parallel()

	cleaner, err := New(config.CleanupRules{
		Replace: []config.Replacement{
			{Pattern: `(?P<quality>1080p|2160p)\.(HEVC|AVC)`, With: `$1-${quality}-$2-$$`},
			{Pattern: `-`, With: `.`},
		},
		SpaceReplacement: "_",
		ColonReplacement: "-",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	got, err := cleaner.Clean(`1080p.HEVC Movie: Example`)
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	want := `1080p.1080p.HEVC.$_Movie-_Example`
	if got != want {
		t.Errorf("Clean = %q, want %q", got, want)
	}
}

func TestCleanFoldsLatinWithoutDeletingOtherScripts(t *testing.T) {
	t.Parallel()

	cleaner, err := New(config.CleanupRules{ASCIIFolding: true})
	if err != nil {
		t.Fatal(err)
	}
	got, err := cleaner.Clean(`ÀÇÉ Ö Ä Ü ß Æ œ ø 日本`)
	if err != nil {
		t.Fatal(err)
	}
	want := `ACE Oe Ae Ue ss AE oe o 日本`
	if got != want {
		t.Errorf("Clean = %q, want %q", got, want)
	}
}

func TestNewRejectsInvalidReplacementPattern(t *testing.T) {
	t.Parallel()

	_, err := New(config.CleanupRules{Replace: []config.Replacement{{Pattern: `(`}}})
	if err == nil {
		t.Fatal("New accepted an invalid RE2 pattern")
	}
}

func TestCleanRejectsUnsafeComponents(t *testing.T) {
	t.Parallel()

	cleaner, err := New(config.CleanupRules{})
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{
		"",
		".",
		"..",
		`folder/name`,
		`folder\name`,
		"NUL\x00name",
		"line\nbreak",
		"name ",
		"name.",
		"con",
		"Con.txt",
		"COM1",
		"lpt9.backup",
		"NUL:stream",
		"CONIN$:stream",
		"COM1:stream",
	} {
		t.Run(value, func(t *testing.T) {
			if _, err := cleaner.Clean(value); err == nil {
				t.Fatalf("Clean(%q) succeeded, want unsafe component error", value)
			}
		})
	}
}

func TestValidateComponentAcceptsPortableNames(t *testing.T) {
	t.Parallel()

	for _, value := range []string{
		"Example.2024",
		"communications",
		"COM10",
		"日本語",
		"name: with colon",
		"..hidden",
	} {
		t.Run(value, func(t *testing.T) {
			if err := ValidateComponent(value); err != nil {
				t.Fatalf("ValidateComponent(%q): %v", value, err)
			}
		})
	}
}

func TestValidateComponentRejectsOverlongValue(t *testing.T) {
	t.Parallel()

	value := strings.Repeat("a", MaxComponentBytes+1)
	err := ValidateComponent(value)
	if err == nil || !strings.Contains(err.Error(), "255") {
		t.Fatalf("ValidateComponent(overlong) error = %v, want length error", err)
	}
}

func TestNewReusesIdenticalCleaner(t *testing.T) {
	t.Parallel()

	rules := config.CleanupRules{
		Replace:      []config.Replacement{{Pattern: `\s+`, With: "."}},
		ASCIIFolding: true,
	}
	first, err := New(rules)
	if err != nil {
		t.Fatal(err)
	}
	second, err := New(rules)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("New recompiled an identical immutable cleaner")
	}
	invalid := config.CleanupRules{Replace: []config.Replacement{{Pattern: "("}}}
	if _, err := New(invalid); err == nil {
		t.Fatal("New accepted invalid pattern")
	}
	if _, err := New(invalid); err == nil {
		t.Fatal("cached invalid cleanup rules lost their error")
	}
}

func TestCleanupCanMakeAnUnsafeResult(t *testing.T) {
	t.Parallel()

	cleaner, err := New(config.CleanupRules{Replace: []config.Replacement{{Pattern: `.*`, With: `..`}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = cleaner.Clean("safe")
	if err == nil || !strings.Contains(err.Error(), "unsafe") {
		t.Fatalf("Clean error = %v, want unsafe component error", err)
	}
}
