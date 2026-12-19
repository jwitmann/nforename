// Package cleanup applies configured component replacements and validates that
// their result is one safe file or directory name.
package cleanup

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"rename-tool/internal/config"
)

type compiledReplacement struct {
	pattern *regexp.Regexp
	with    string
}

// Cleaner is an immutable, reusable set of ordered cleanup rules.
type Cleaner struct {
	replacements     []compiledReplacement
	spaceReplacement string
	colonReplacement string
	asciiFolding     bool
}

var cleanerCache sync.Map // map[string]*Cleaner or error

// New compiles cleanup rules, reusing immutable cleaners for identical rule
// sets. JSON loading normally performs the same RE2 validation; repeating it
// here keeps the primitive safe for library callers.
func New(rules config.CleanupRules) (*Cleaner, error) {
	key := cleanerKey(rules)
	if cached, ok := cleanerCache.Load(key); ok {
		if err, failed := cached.(error); failed {
			return nil, err
		}
		return cached.(*Cleaner), nil
	}
	cleaner, err := compileCleaner(rules)
	if err != nil {
		cleanerCache.Store(key, err)
		return nil, err
	}
	cleanerCache.Store(key, cleaner)
	return cleaner, nil
}

func cleanerKey(rules config.CleanupRules) string {
	var key strings.Builder
	write := func(value string) {
		key.WriteString(strconv.Itoa(len(value)))
		key.WriteByte(':')
		key.WriteString(value)
	}
	write(rules.SpaceReplacement)
	write(rules.ColonReplacement)
	if rules.ASCIIFolding {
		key.WriteByte('1')
	} else {
		key.WriteByte('0')
	}
	for _, replacement := range rules.Replace {
		write(replacement.Pattern)
		write(replacement.With)
	}
	return key.String()
}

func compileCleaner(rules config.CleanupRules) (*Cleaner, error) {
	cleaner := &Cleaner{
		replacements:     make([]compiledReplacement, 0, len(rules.Replace)),
		spaceReplacement: rules.SpaceReplacement,
		colonReplacement: rules.ColonReplacement,
		asciiFolding:     rules.ASCIIFolding,
	}
	for i, replacement := range rules.Replace {
		if replacement.Pattern == "" {
			return nil, fmt.Errorf("cleanup replacement %d has an empty pattern", i)
		}
		pattern, err := regexp.Compile(replacement.Pattern)
		if err != nil {
			return nil, fmt.Errorf("compile cleanup replacement %d: %w", i, err)
		}
		cleaner.replacements = append(cleaner.replacements, compiledReplacement{
			pattern: pattern,
			with:    replacement.With,
		})
	}
	return cleaner, nil
}

// Clean applies RE2 replacements, space replacement, colon replacement, and
// optional ASCII folding in that order, then validates the final component.
func (c *Cleaner) Clean(value string) (string, error) {
	for _, replacement := range c.replacements {
		value = replacement.pattern.ReplaceAllString(value, replacement.with)
	}
	if c.spaceReplacement != "" {
		value = strings.ReplaceAll(value, " ", c.spaceReplacement)
	}
	if c.colonReplacement != "" {
		value = strings.ReplaceAll(value, ":", c.colonReplacement)
	}
	if c.asciiFolding {
		value = foldLatin(value)
	}
	if err := ValidateComponent(value); err != nil {
		return "", err
	}
	return value, nil
}

const MaxComponentBytes = 255

// ValidateComponent rejects traversal, separators, control characters, and
// Windows-unsafe names regardless of the host operating system.
func ValidateComponent(value string) error {
	invalid := func(reason string) error {
		return fmt.Errorf("unsafe path component %q: %s", value, reason)
	}
	if !utf8.ValidString(value) {
		return invalid("invalid UTF-8")
	}
	if value == "" {
		return invalid("empty name")
	}
	if len(value) > MaxComponentBytes {
		return invalid("longer than 255 bytes")
	}
	if value == "." || value == ".." {
		return invalid("relative path component")
	}
	if strings.ContainsAny(value, `/\\`) {
		return invalid("path separator")
	}
	if strings.HasSuffix(value, " ") || strings.HasSuffix(value, ".") {
		return invalid("trailing Windows space or dot")
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return invalid("control character")
		}
	}
	if isWindowsDeviceName(value) {
		return invalid("reserved device name")
	}
	return nil
}

func isWindowsDeviceName(value string) bool {
	base := value
	if suffix := strings.IndexAny(base, ".:"); suffix >= 0 {
		base = base[:suffix]
	}
	upper := strings.ToUpper(base)
	switch upper {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
		"COM¹", "COM²", "COM³", "LPT¹", "LPT²", "LPT³":
		return true
	default:
		return false
	}
}

func foldLatin(value string) string {
	var folded strings.Builder
	folded.Grow(len(value))
	for _, r := range value {
		if replacement, ok := latinFolding[r]; ok {
			folded.WriteString(replacement)
		} else {
			folded.WriteRune(r)
		}
	}
	return folded.String()
}

var latinFolding = map[rune]string{
	'À': "A", 'Á': "A", 'Â': "A", 'Ã': "A", 'Ä': "Ae", 'Å': "A", 'Ā': "A", 'Ă': "A", 'Ą': "A",
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "ae", 'å': "a", 'ā': "a", 'ă': "a", 'ą': "a",
	'Ç': "C", 'Ć': "C", 'Ĉ': "C", 'Ċ': "C", 'Č': "C",
	'ç': "c", 'ć': "c", 'ĉ': "c", 'ċ': "c", 'č': "c",
	'Ď': "D", 'Đ': "D", 'Ð': "D", 'ď': "d", 'đ': "d", 'ð': "d",
	'È': "E", 'É': "E", 'Ê': "E", 'Ë': "E", 'Ē': "E", 'Ĕ': "E", 'Ė': "E", 'Ę': "E", 'Ě': "E",
	'è': "e", 'é': "e", 'ê': "e", 'ë': "e", 'ē': "e", 'ĕ': "e", 'ė': "e", 'ę': "e", 'ě': "e",
	'Ĝ': "G", 'Ğ': "G", 'Ġ': "G", 'Ģ': "G", 'ĝ': "g", 'ğ': "g", 'ġ': "g", 'ģ': "g",
	'Ĥ': "H", 'Ħ': "H", 'ĥ': "h", 'ħ': "h",
	'Ì': "I", 'Í': "I", 'Î': "I", 'Ï': "I", 'Ĩ': "I", 'Ī': "I", 'Ĭ': "I", 'Į': "I", 'İ': "I",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ĩ': "i", 'ī': "i", 'ĭ': "i", 'į': "i", 'ı': "i",
	'Ĵ': "J", 'ĵ': "j", 'Ķ': "K", 'ķ': "k", 'ĸ': "k",
	'Ĺ': "L", 'Ļ': "L", 'Ľ': "L", 'Ŀ': "L", 'Ł': "L", 'ĺ': "l", 'ļ': "l", 'ľ': "l", 'ŀ': "l", 'ł': "l",
	'Ñ': "N", 'Ń': "N", 'Ņ': "N", 'Ň': "N", 'Ŋ': "N", 'ñ': "n", 'ń': "n", 'ņ': "n", 'ň': "n", 'ŋ': "n",
	'Ò': "O", 'Ó': "O", 'Ô': "O", 'Õ': "O", 'Ö': "Oe", 'Ø': "O", 'Ō': "O", 'Ŏ': "O", 'Ő': "O",
	'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "oe", 'ø': "o", 'ō': "o", 'ŏ': "o", 'ő': "o",
	'Ŕ': "R", 'Ŗ': "R", 'Ř': "R", 'ŕ': "r", 'ŗ': "r", 'ř': "r",
	'Ś': "S", 'Ŝ': "S", 'Ş': "S", 'Š': "S", 'ś': "s", 'ŝ': "s", 'ş': "s", 'š': "s", 'ſ': "s",
	'Ţ': "T", 'Ť': "T", 'Ŧ': "T", 'ţ': "t", 'ť': "t", 'ŧ': "t",
	'Ù': "U", 'Ú': "U", 'Û': "U", 'Ü': "Ue", 'Ũ': "U", 'Ū': "U", 'Ŭ': "U", 'Ů': "U", 'Ű': "U", 'Ų': "U",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "ue", 'ũ': "u", 'ū': "u", 'ŭ': "u", 'ů': "u", 'ű': "u", 'ų': "u",
	'Ŵ': "W", 'ŵ': "w", 'Ý': "Y", 'Ŷ': "Y", 'Ÿ': "Y", 'ý': "y", 'ŷ': "y", 'ÿ': "y",
	'Ź': "Z", 'Ż': "Z", 'Ž': "Z", 'ź': "z", 'ż': "z", 'ž': "z",
	'Æ': "AE", 'æ': "ae", 'Œ': "OE", 'œ': "oe", 'ß': "ss", 'ẞ': "SS", 'Þ': "TH", 'þ': "th",
}
