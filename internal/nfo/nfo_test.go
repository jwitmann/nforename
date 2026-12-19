package nfo

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplaceStreamDetailsPreservesUnknownXML(t *testing.T) {
	t.Parallel()

	original := `<?xml version="1.0" encoding="UTF-8"?>
<?archive-generator synthetic?>
<!-- before -->
<movie custom="keep" xmlns:ext="urn:example">
  <title>Example &amp; Test</title>
  <!-- inside fileinfo -->
  <fileinfo last-modified="yesterday">
    <customfield attr="untouched">value</customfield>
    <streamdetails><video><codec>OLD</codec></video></streamdetails>
  </fileinfo>
  <ext:custom ext:flag="yes"><![CDATA[<keep-this>]]></ext:custom>
  <!-- after -->
</movie>
<!-- trailing -->
`
	doc, err := Parse([]byte(original))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	replacement := `<streamdetails><video><codec>HEVC</codec><height>1080</height></video><audio><codec>AAC</codec></audio></streamdetails>`
	if err := doc.ReplaceStreamDetails([]byte(replacement)); err != nil {
		t.Fatalf("ReplaceStreamDetails: %v", err)
	}

	want := strings.Replace(original,
		`<streamdetails><video><codec>OLD</codec></video></streamdetails>`,
		replacement,
		1,
	)
	if got := string(doc.Bytes()); got != want {
		t.Fatalf("updated XML changed bytes outside streamdetails\ngot:  %q\nwant: %q", got, want)
	}
}

func TestReplaceStreamDetailsInsertsOnlyMissingCollection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		original string
		want     string
	}{
		{
			name:     "existing fileinfo",
			original: `<movie><title>Example</title><fileinfo><custom>keep</custom></fileinfo></movie>`,
			want:     `<movie><title>Example</title><fileinfo><custom>keep</custom><streamdetails/></fileinfo></movie>`,
		},
		{
			name:     "self closing fileinfo with attribute",
			original: `<movie><fileinfo custom="keep"/></movie>`,
			want:     `<movie><fileinfo custom="keep"><streamdetails/></fileinfo></movie>`,
		},
		{
			name:     "missing fileinfo",
			original: `<movie><!-- keep --><title>Example</title></movie>`,
			want:     `<movie><!-- keep --><title>Example</title><fileinfo><streamdetails/></fileinfo></movie>`,
		},
		{
			name:     "self closing root with attribute",
			original: `<movie custom="keep"/>`,
			want:     `<movie custom="keep"><fileinfo><streamdetails/></fileinfo></movie>`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			doc, err := Parse([]byte(test.original))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if err := doc.ReplaceStreamDetails([]byte(`<streamdetails/>`)); err != nil {
				t.Fatalf("ReplaceStreamDetails: %v", err)
			}
			if got := string(doc.Bytes()); got != test.want {
				t.Fatalf("Bytes = %q, want %q", got, test.want)
			}
		})
	}
}

func TestReplaceStreamDetailsCanReplaceAgain(t *testing.T) {
	t.Parallel()

	doc, err := Parse([]byte(`<movie><fileinfo><streamdetails><video/></streamdetails></fileinfo></movie>`))
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.ReplaceStreamDetails([]byte(`<streamdetails><audio/></streamdetails>`)); err != nil {
		t.Fatal(err)
	}
	if err := doc.ReplaceStreamDetails([]byte(`<streamdetails><subtitle/></streamdetails>`)); err != nil {
		t.Fatal(err)
	}
	want := `<movie><fileinfo><streamdetails><subtitle/></streamdetails></fileinfo></movie>`
	if got := string(doc.Bytes()); got != want {
		t.Fatalf("Bytes = %q, want %q", got, want)
	}
}

func TestReplaceStreamDetailsRejectsInvalidOrAmbiguousInput(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		original    string
		replacement string
	}{
		{name: "wrong fragment root", original: `<movie/>`, replacement: `<video/>`},
		{name: "two fragment roots", original: `<movie/>`, replacement: `<streamdetails/><streamdetails/>`},
		{name: "malformed fragment", original: `<movie/>`, replacement: `<streamdetails>`},
		{name: "duplicate fileinfo", original: `<movie><fileinfo/><fileinfo/></movie>`, replacement: `<streamdetails/>`},
		{name: "duplicate streamdetails", original: `<movie><fileinfo><streamdetails/><streamdetails/></fileinfo></movie>`, replacement: `<streamdetails/>`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			doc, err := Parse([]byte(test.original))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			before := string(doc.Bytes())
			if err := doc.ReplaceStreamDetails([]byte(test.replacement)); err == nil {
				t.Fatal("ReplaceStreamDetails succeeded, want error")
			}
			if got := string(doc.Bytes()); got != before {
				t.Fatalf("failed replacement mutated document: %q", got)
			}
		})
	}
}

func TestParseRejectsMalformedDocuments(t *testing.T) {
	t.Parallel()

	for _, input := range []string{
		``,
		`<movie>`,
		`<movie/><movie/>`,
		`outside<movie/>`,
		`<movie></show>`,
	} {
		t.Run(input, func(t *testing.T) {
			if _, err := Parse([]byte(input)); err == nil {
				t.Fatalf("Parse(%q) succeeded, want error", input)
			}
		})
	}
}

func TestSaveAtomicPreservesModeAndReplacesContents(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "movie.nfo")
	if err := os.WriteFile(path, []byte(`<movie><fileinfo/></movie>`), 0o640); err != nil {
		t.Fatal(err)
	}
	doc, err := ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if err := doc.ReplaceStreamDetails([]byte(`<streamdetails><video/></streamdetails>`)); err != nil {
		t.Fatal(err)
	}
	if err := doc.SaveAtomic(path); err != nil {
		t.Fatalf("SaveAtomic: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("mode = %#o, want %#o", got, 0o640)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `<movie><fileinfo><streamdetails><video/></streamdetails></fileinfo></movie>`
	if got := string(data); got != want {
		t.Errorf("saved XML = %q, want %q", got, want)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Errorf("directory entries after atomic save = %v, want only destination", entries)
	}
}

func TestSaveAtomicRejectsMissingDestination(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "movie.nfo")
	if err := os.WriteFile(path, []byte(`<movie/>`), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := doc.SaveAtomic(path); err == nil {
		t.Fatal("SaveAtomic created a missing destination, want error")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("missing destination exists after failed save; stat error = %v", err)
	}
}

func TestSaveAtomicRequiresReadSource(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "movie.nfo")
	original := []byte(`<movie><title>Unchanged</title></movie>`)
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := Parse(original)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.SaveAtomic(path); err == nil {
		t.Fatal("SaveAtomic accepted a document without retained source state")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, original) {
		t.Fatalf("source changed to %q without retained source state", data)
	}
}

func TestSaveAtomicRejectsSourceChangedAfterRead(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "movie.nfo")
	original := `<movie><title>Original</title><fileinfo/></movie>`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.ReplaceStreamDetails([]byte(`<streamdetails/>`)); err != nil {
		t.Fatal(err)
	}
	interleaved := `<movie><title>External edit</title><fileinfo><custom>keep</custom></fileinfo></movie>`
	if err := os.WriteFile(path, []byte(interleaved), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := doc.SaveAtomic(path); err == nil {
		t.Fatal("SaveAtomic overwrote an interleaved edit, want error")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != interleaved {
		t.Fatalf("interleaved source changed to %q, want it preserved", got)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("failed SaveAtomic left temp files: %v", entries)
	}
}

func TestSaveAtomicRejectsSameSizeRestoredMtimeContentChange(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "movie.nfo")
	original := `<movie><title>AAAA</title></movie>`
	modified := `<movie><title>BBBB</title></movie>`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.ReplaceStreamDetails([]byte(`<streamdetails/>`)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(modified), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := doc.SaveAtomic(path); err == nil || !strings.Contains(err.Error(), "source changed") {
		t.Fatalf("SaveAtomic error = %v, want source-change error", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != modified {
		t.Fatalf("same-size edit changed to %q, want preserved %q", got, modified)
	}
}

func TestSaveAtomicSupportsMaxLengthBasename(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	name := strings.Repeat("a", 251) + ".nfo"
	path := filepath.Join(directory, name)
	original := `<movie><title>Long name</title></movie>`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Skipf("filesystem cannot create max-length NFO name: %v", err)
	}
	doc, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.SaveAtomic(path); err != nil {
		t.Fatalf("SaveAtomic long basename: %v", err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != name {
		t.Errorf("directory entries after long-name save = %v, want only destination", entries)
	}
}

func TestSaveAtomicRejectsReplacedSymlinkWithoutTouchingTarget(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := filepath.Join(directory, "movie.nfo")
	target := filepath.Join(directory, "target.nfo")
	if err := os.WriteFile(path, []byte(`<movie><fileinfo/></movie>`), 0o600); err != nil {
		t.Fatal(err)
	}
	targetXML := `<movie><title>Target stays intact</title></movie>`
	if err := os.WriteFile(target, []byte(targetXML), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.ReplaceStreamDetails([]byte(`<streamdetails/>`)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := doc.SaveAtomic(path); err == nil {
		t.Fatal("SaveAtomic accepted a symlink destination, want error")
	}
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("destination mode = %v, want preserved symlink", info.Mode())
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != targetXML {
		t.Fatalf("symlink target changed to %q", got)
	}
}

func TestReplaceStreamDetailsPreservesLeadingUTF8BOM(t *testing.T) {
	t.Parallel()

	bom := []byte{0xef, 0xbb, 0xbf}
	original := append(bom, []byte(`<?xml version="1.0"?><movie><!-- keep --><fileinfo><streamdetails/></fileinfo></movie>`)...)
	doc, err := Parse(original)
	if err != nil {
		t.Fatalf("Parse BOM-prefixed XML: %v", err)
	}
	replacement := []byte(`<streamdetails><video/></streamdetails>`)
	if err := doc.ReplaceStreamDetails(replacement); err != nil {
		t.Fatal(err)
	}
	want := append(bytes.Clone(bom), []byte(`<?xml version="1.0"?><movie><!-- keep --><fileinfo><streamdetails><video/></streamdetails></fileinfo></movie>`)...)
	if got := doc.Bytes(); !bytes.Equal(got, want) {
		t.Fatalf("BOM-prefixed update = %q, want %q", got, want)
	}
}
