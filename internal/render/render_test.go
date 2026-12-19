package render

import (
	"strings"
	"testing"

	"rename-tool/internal/nfo"
)

func TestRenderGenericPathsIndexesAndAttributes(t *testing.T) {
	t.Parallel()

	values := Values{Documents: map[string]*nfo.Document{
		"movie": mustDocument(t, `<movie>
  <title>Example &amp; Test</title>
  <ratings><rating name="first"><value>8.1</value></rating><rating name="second"><value>9.2</value></rating></ratings>
  <uniqueid type="imdb" default="true">tt123</uniqueid>
  <uniqueid type="tmdb">456</uniqueid>
</movie>`),
	}}
	got, err := Render(`${movie.title}|${movie.ratings.rating[1].value}|${movie.uniqueid[0].@type}|${movie.uniqueid[1]}`, "", values)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	want := `Example & Test|9.2|imdb|456`
	if got != want {
		t.Errorf("Render = %q, want %q", got, want)
	}
}

func TestRenderSupportsMusicVideoRoot(t *testing.T) {
	t.Parallel()

	media := mustDocument(t, `<musicvideo><title>Synthetic video</title></musicvideo>`)
	got, err := Render(`${musicvideo.title}`, "", Values{Media: media})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if got != "Synthetic video" {
		t.Errorf("Render = %q", got)
	}
}

func TestRenderStreamShortcutsSelectFirstOrIndexedStream(t *testing.T) {
	t.Parallel()

	media := mustDocument(t, `<episodedetails><fileinfo><streamdetails>
  <video><codec>HEVC</codec><height>1080</height></video>
  <audio><codec>AAC</codec><language>eng</language></audio>
  <audio><codec>FLAC</codec><language>jpn</language></audio>
  <subtitle><language>eng</language></subtitle>
  <subtitle><language>deu</language></subtitle>
</streamdetails></fileinfo></episodedetails>`)
	got, err := Render(`${video.codec}.${audio.codec}.${audio[1].language}.${subtitle.language}.${subtitle[1].language}`, "", Values{Media: media})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	want := `HEVC.AAC.jpn.eng.deu`
	if got != want {
		t.Errorf("Render = %q, want %q", got, want)
	}
}

func TestComputedFolderAndYearDoNotDuplicateComponents(t *testing.T) {
	t.Parallel()

	values := Values{
		Documents: map[string]*nfo.Document{
			"movie": mustDocument(t, `<movie><title>Example</title><year>2024</year></movie>`),
		},
		ExistingFolder: "Existing folder",
	}
	folderTemplate := `${movie.title}.${year}`
	folder, err := RenderFolder(folderTemplate, values)
	if err != nil {
		t.Fatalf("RenderFolder: %v", err)
	}
	if folder != "Example.2024" {
		t.Errorf("folder = %q", folder)
	}
	file, err := Render(`${folder}.1080`, folderTemplate, values)
	if err != nil {
		t.Fatalf("Render file: %v", err)
	}
	if file != "Example.2024.1080" {
		t.Errorf("file = %q, want one computed title/year folder component", file)
	}
	withoutDuplicate, err := Render(`${folder}`, folderTemplate, values)
	if err != nil {
		t.Fatal(err)
	}
	if withoutDuplicate != folder {
		t.Errorf("folder alias = %q, want exactly rendered folder %q", withoutDuplicate, folder)
	}
}

func TestBlankFolderTemplateUsesExistingBasenameForAlias(t *testing.T) {
	t.Parallel()

	values := Values{ExistingFolder: "Already named"}
	got, err := Render(`${folder}.1080`, "", values)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if got != "Already named.1080" {
		t.Errorf("Render = %q", got)
	}
	folder, err := RenderFolder("", values)
	if err != nil {
		t.Fatalf("RenderFolder blank: %v", err)
	}
	if folder != "Already named" {
		t.Errorf("RenderFolder blank = %q", folder)
	}
}

func TestFolderAliasIsRejectedInsideFolderTemplate(t *testing.T) {
	t.Parallel()

	_, err := RenderFolder(`${folder}.${movie.title}`, Values{
		Documents: map[string]*nfo.Document{"movie": mustDocument(t, `<movie><title>Example</title></movie>`)},
	})
	if err == nil || !strings.Contains(err.Error(), "recursive") {
		t.Fatalf("RenderFolder error = %v, want recursive folder error", err)
	}
}

func TestShowYearAndEpisodeAliases(t *testing.T) {
	t.Parallel()

	values := Values{Documents: map[string]*nfo.Document{
		"tvshow":         mustDocument(t, `<tvshow><title>Show</title><year>2020</year></tvshow>`),
		"episodedetails": mustDocument(t, `<episodedetails><season>3</season><episode>7</episode></episodedetails>`),
	}}
	got, err := Render(`${tvshow.title}.${year}.S${season, "%02d"}.E${episode, "%02d"}`, "", values)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if got != "Show.2020.S03.E07" {
		t.Errorf("Render = %q", got)
	}
}

func TestFormattingNumericFloatAndStringValues(t *testing.T) {
	t.Parallel()

	values := Values{Documents: map[string]*nfo.Document{
		"movie": mustDocument(t, `<movie><title>abcdef</title><literal>100%!</literal><year>2024</year><rating>7.25</rating></movie>`),
	}}
	tests := []struct {
		template string
		want     string
	}{
		{template: `${movie.year, "%04d"}`, want: `2024`},
		{template: `${movie.year, "%6d"}`, want: `  2024`},
		{template: `${movie.title, "%5s"}`, want: `abcdef`},
		{template: `${movie.title, "%.5s"}`, want: `abcde`},
		{template: `${movie.literal, "%s"}`, want: `100%!`},
		{template: `${movie.rating, "%.2f"}`, want: `7.25`},
		{template: `${movie.year, "%.1f"}`, want: `2024.0`},
		{template: `${movie.year, "%d%%"}`, want: `2024%`},
		{template: `${movie.year, "year=%d"}`, want: `year=2024`},
	}
	for _, test := range tests {
		t.Run(test.template, func(t *testing.T) {
			got, err := Render(test.template, "", values)
			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if got != test.want {
				t.Errorf("Render = %q, want %q", got, test.want)
			}
		})
	}
}

func TestRenderRejectsMissingEmptyAndAmbiguousValues(t *testing.T) {
	t.Parallel()

	values := Values{Documents: map[string]*nfo.Document{
		"movie":          mustDocument(t, `<movie><title>Example</title><empty> </empty><tag>a</tag><tag>b</tag><ratings><rating><value>1</value></rating></ratings></movie>`),
		"episodedetails": mustDocument(t, `<episodedetails><season>not-a-number</season></episodedetails>`),
	}}
	tests := []string{
		`${movie.missing}`,
		`${movie.empty}`,
		`${movie.tag}`,
		`${movie.tag[2]}`,
		`${movie.ratings.rating[1].value}`,
		`${movie.uniqueid[0].@type}`,
		`${video.height}`,
		`${season}`,
		`${year}`,
		`${movie}`,
	}
	for _, template := range tests {
		t.Run(template, func(t *testing.T) {
			if _, err := Render(template, "", values); err == nil {
				t.Fatalf("Render(%q) succeeded, want error", template)
			}
		})
	}
}

func TestRenderRejectsMalformedPathsAndExpressions(t *testing.T) {
	t.Parallel()

	values := Values{Documents: map[string]*nfo.Document{
		"movie": mustDocument(t, `<movie><title>Example</title></movie>`),
	}}
	for _, template := range []string{
		`${}`,
		`${movie.title`,
		`${movie..title}`,
		`${movie.title[-1]}`,
		`${movie.title[0`,
		`${movie.title[0]tail}`,
		`${movie.title[999999999999999999999999]}`,
		`${movie.@type}`,
		`${movie.title, %s}`,
		`${movie.title, ""}`,
	} {
		t.Run(template, func(t *testing.T) {
			if _, err := Render(template, "", values); err == nil {
				t.Fatalf("Render(%q) succeeded, want error", template)
			}
		})
	}
}

func TestRenderRejectsIndexOverflowWithoutPanic(t *testing.T) {
	t.Parallel()

	media := mustDocument(t, `<movie><uniqueid type="a">1</uniqueid><uniqueid type="b">2</uniqueid></movie>`)
	values := Values{Media: media, Documents: map[string]*nfo.Document{"movie": media}}
	for _, template := range []string{
		`${movie.uniqueid[9223372036854775807].@type}`,
		`${movie.uniqueid[9223372036854775808].@type}`,
		`${movie.uniqueid[18446744073709551615].@type}`,
		`${movie.uniqueid[18446744073709551616].@type}`,
		`${movie.title[9223372036854775808]}`,
	} {
		t.Run(template, func(t *testing.T) {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("Render panicked instead of failing closed: %v", recovered)
				}
			}()
			got, err := Render(template, "", values)
			if err == nil {
				t.Fatalf("Render(%q) succeeded, want error", template)
			}
			if got != "" {
				t.Errorf("Render(%q) output = %q on error", template, got)
			}
			if !strings.Contains(template, "9223372036854775807") && !strings.Contains(err.Error(), "invalid index") {
				t.Errorf("error = %q, want parse-layer invalid-index error", err)
			}
		})
	}
}

func TestSelectOneRejectsNegativeIndex(t *testing.T) {
	t.Parallel()

	elements := []*nfo.Element{{Text: "value"}}
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("selectOne panicked on negative index: %v", recovered)
		}
	}()
	if _, err := selectOne(elements, pathSegment{name: "tag", index: -1, indexed: true}, false); err == nil {
		t.Fatal("selectOne accepted a negative index")
	}
}

func TestRenderRejectsInvalidFormattersAndValues(t *testing.T) {
	t.Parallel()

	values := Values{Documents: map[string]*nfo.Document{
		"movie": mustDocument(t, `<movie><title>abc</title><year>2024</year><huge>9223372036854775808</huge></movie>`),
	}}
	for _, template := range []string{
		`${movie.title, "%d"}`,
		`${movie.title, "%f"}`,
		`${movie.year, "%d %d"}`,
		`${movie.year, "%v"}`,
		`${movie.year, "%"}`,
		`${movie.year, "%*d"}`,
		`${movie.year, "%999999999999999999999999d"}`,
		`${movie.year, "%1025d"}`,
		`${movie.title, "%.1025s"}`,
		`${movie.huge, "%d"}`,
		`${movie.title, "%s %s"}`,
	} {
		t.Run(template, func(t *testing.T) {
			if _, err := Render(template, "", values); err == nil {
				t.Fatalf("Render(%q) succeeded, want error", template)
			}
		})
	}
}

func TestFmtErrorMarkerRecognition(t *testing.T) {
	t.Parallel()

	tests := []struct {
		value string
		want  bool
	}{
		{value: `100%!`, want: false},
		{value: `literal %!s text`, want: false},
		{value: `%!d(BADWIDTH)`, want: true},
		{value: `prefix %!s(string=value)`, want: true},
		{value: `%!(EXTRA string=value)`, want: true},
	}
	for _, test := range tests {
		t.Run(test.value, func(t *testing.T) {
			if got := hasFmtErrorMarker(test.value); got != test.want {
				t.Errorf("hasFmtErrorMarker(%q) = %t, want %t", test.value, got, test.want)
			}
		})
	}
}

func TestParseTemplateCachedReusesParsedParts(t *testing.T) {
	t.Parallel()

	first, err := parseTemplateCached("${movie.title}")
	if err != nil {
		t.Fatal(err)
	}
	second, err := parseTemplateCached("${movie.title}")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) == 0 || len(second) == 0 || &first[0] != &second[0] {
		t.Fatal("parseTemplateCached did not reuse parsed template")
	}
}

func mustDocument(t *testing.T, input string) *nfo.Document {
	t.Helper()
	doc, err := nfo.Parse([]byte(input))
	if err != nil {
		t.Fatalf("Parse synthetic NFO: %v", err)
	}
	return doc
}
