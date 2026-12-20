package direct

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"nforename/internal/config"
	"nforename/internal/probe"
	"nforename/renamer"
)

type directProberFunc func(context.Context, string) (renamer.ProbeResult, error)

func (f directProberFunc) Probe(ctx context.Context, path string) (renamer.ProbeResult, error) {
	return f(ctx, path)
}

func TestMoviePlanApplyRenamesMediaSidecarAndConfiguredCompanions(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	nfoBody := `<movie><title>Example</title><year>2024</year><fileinfo><streamdetails><video><height>1080</height><codec>HEVC</codec></video></streamdetails></fileinfo></movie>`
	writeDirectFile(t, root, "Old.nfo", nfoBody)
	writeDirectFile(t, root, "Old.mkv", "media")
	writeDirectFile(t, root, "Old.en.srt", "subtitle")
	writeDirectFile(t, root, "Old-poster.jpg", "poster")
	writeDirectFile(t, root, "Oldish.en.srt", "unrelated")
	cfg := directConfig(root, config.KindMovie, `${movie.title}.${movie.year}`, `${folder}.${video.height}.${video.codec}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), filepath.Join(root, "Old"))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Core.Operations) != 4 {
		t.Fatalf("operations = %d, want media/NFO/two companions", len(plan.Core.Operations))
	}
	result, err := plan.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(result.Completed) != 4 {
		t.Errorf("completed = %d, want 4", len(result.Completed))
	}
	for _, name := range []string{"Example.2024.1080.HEVC.mkv", "Example.2024.1080.HEVC.nfo", "Example.2024.1080.HEVC.en.srt", "Example.2024.1080.HEVC-poster.jpg"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("expected companion/media %s: %v", name, err)
		}
	}
	if got := readDirectFile(t, filepath.Join(root, "Oldish.en.srt")); got != "unrelated" {
		t.Error("prefix lookalike changed")
	}
}

func TestFolderAliasUsesCleanedFinalFolderName(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeDirectFile(t, root, "Old.nfo", `<movie><title>Example</title><year>2025</year><fileinfo><streamdetails><video><height>1080</height></video></streamdetails></fileinfo></movie>`)
	writeDirectFile(t, root, "Old.mkv", "media")
	cfg := directConfig(root, config.KindMovie, `${movie.title}.(${movie.year})`, `${ folder }.${video.height}`)
	cfg.Categories[0].Cleanup.Folder.Replace = []config.Replacement{{Pattern: `\.(\(\d{4}\))`, With: ""}}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), filepath.Join(root, "Old"))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "Example.1080.mkv")); err != nil {
		t.Errorf("folder alias did not use cleaned final folder name: %v", err)
	}
}

func TestEpisodePlanUsesShowAndEpisodeContextsWithoutWritingShowNFO(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	season := filepath.Join(root, "Season 1")
	if err := os.Mkdir(season, 0o700); err != nil {
		t.Fatal(err)
	}
	showPath := writeDirectFile(t, root, "tvshow.nfo", `<tvshow><title>Show</title><year>2020</year></tvshow>`)
	writeDirectFile(t, season, "Old.nfo", `<episodedetails><season>1</season><episode>2</episode><fileinfo><streamdetails><video><codec>HEVC</codec></video></streamdetails></fileinfo></episodedetails>`)
	writeDirectFile(t, season, "Old.mkv", "episode")
	cfg := directConfig(root, config.KindTV, `${tvshow.title}.${tvshow.year}`, `${folder}.S${season, "%02d"}.E${episode, "%02d"}.${video.codec}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), filepath.Join(season, "Old.mkv"))
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, extension := range []string{".mkv", ".nfo"} {
		if _, err := os.Stat(filepath.Join(season, "Show.2020.S01.E02.HEVC"+extension)); err != nil {
			t.Errorf("renamed episode%s: %v", extension, err)
		}
	}
	if got := readDirectFile(t, showPath); got != `<tvshow><title>Show</title><year>2020</year></tvshow>` {
		t.Error("show NFO changed during episode rename")
	}
}

func TestFindShowDocumentCacheReusesParsedShowNFO(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeDirectFile(t, root, "tvshow.nfo", `<tvshow><title>Show</title></tvshow>`)
	cache := NewDocumentCache()
	firstDir, first, err := FindShowDocumentWithCache(root, root, nil, cache)
	if err != nil {
		t.Fatal(err)
	}
	secondDir, second, err := FindShowDocumentWithCache(root, root, nil, cache)
	if err != nil {
		t.Fatal(err)
	}
	if firstDir != secondDir || first != second {
		t.Fatalf("cached show lookup = %s/%p and %s/%p, want same parsed document", firstDir, first, secondDir, second)
	}
}

func TestPlanBuildsNFOUpdateBeforeRenamesAndWritesOnlyOnApply(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	nfoPath := writeDirectFile(t, root, "Old.nfo", `<movie><!-- keep --><title>New</title></movie>`)
	mediaPath := writeDirectFile(t, root, "Old.mkv", "media")
	cfg := directConfig(root, config.KindMovie, "", `${movie.title}.${video.height}`)
	cfg.Probe.Refresh = config.RefreshMissing
	probes := 0
	cache := &probe.Cache{Prober: directProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		probes++
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 2160}}}, nil
	})}
	planner := Planner{Config: cfg, Cache: cache}
	plan, err := planner.Plan(context.Background(), mediaPath)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if probes != 1 {
		t.Errorf("probes = %d, want 1", probes)
	}
	if len(plan.Core.Operations) != 3 || plan.Core.Operations[0].Kind != renamer.OperationNFOUpdate {
		t.Fatalf("operations = %+v, want NFO update then media/NFO renames", plan.Core.Operations)
	}
	if got := readDirectFile(t, nfoPath); strings.Contains(got, "streamdetails") {
		t.Fatal("planning wrote NFO before Apply")
	}
	if _, err := os.Stat(filepath.Join(root, "New.2160.mkv")); !os.IsNotExist(err) {
		t.Fatal("planning renamed media before Apply")
	}
	result, err := plan.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(result.Completed) != 3 {
		t.Errorf("completed = %d", len(result.Completed))
	}
	finalNFO := filepath.Join(root, "New.2160.nfo")
	data := readDirectFile(t, finalNFO)
	for _, want := range []string{"<!-- keep -->", "<height>2160</height>"} {
		if !strings.Contains(data, want) {
			t.Errorf("final NFO lacks %q", want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "New.2160.mkv")); err != nil {
		t.Error(err)
	}
}

func TestPlanCollisionDoesNotWriteProbedNFO(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	nfoPath := writeDirectFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	writeDirectFile(t, root, "Old.mkv", "old")
	writeDirectFile(t, root, "New.2160.mkv", "unrelated")
	cfg := directConfig(root, config.KindMovie, "", `${movie.title}.${video.height}`)
	cfg.Probe.Refresh = config.RefreshAlways
	cache := &probe.Cache{Prober: directProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 2160}}}, nil
	})}
	planner := Planner{Config: cfg, Cache: cache}
	before := readDirectFile(t, nfoPath)
	if _, err := planner.Plan(context.Background(), filepath.Join(root, "Old.mkv")); err == nil {
		t.Fatal("Plan accepted existing unrelated media target")
	}
	if got := readDirectFile(t, nfoPath); got != before {
		t.Error("collision planning wrote NFO")
	}
	if got := readDirectFile(t, filepath.Join(root, "New.2160.mkv")); got != "unrelated" {
		t.Error("collision planning changed target")
	}
}

func TestApplyReportsCompletedNFOUpdateBeforeLateTargetFailure(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	nfoPath := writeDirectFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	writeDirectFile(t, root, "Old.mkv", "media")
	cfg := directConfig(root, config.KindMovie, "", `${movie.title}.${video.height}`)
	cfg.Probe.Refresh = config.RefreshMissing
	cache := &probe.Cache{Prober: directProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 2160}}}, nil
	})}
	planner := Planner{Config: cfg, Cache: cache}
	plan, err := planner.Plan(context.Background(), filepath.Join(root, "Old"))
	if err != nil {
		t.Fatal(err)
	}
	target := writeDirectFile(t, root, "New.2160.mkv", "unrelated")
	result, err := plan.Apply()
	if err == nil {
		t.Fatal("Apply overwrote late target")
	}
	if len(result.Completed) != 1 || result.Completed[0].Kind != renamer.OperationNFOUpdate {
		t.Errorf("completed = %+v, want only NFO update", result.Completed)
	}
	if got := readDirectFile(t, target); got != "unrelated" {
		t.Error("late target changed")
	}
	if got := readDirectFile(t, nfoPath); !strings.Contains(got, "<height>2160</height>") {
		t.Error("completed NFO update was not retained")
	}
	if got := readDirectFile(t, filepath.Join(root, "Old.mkv")); got != "media" {
		t.Error("media changed despite failed rename")
	}
}

func TestPlanRejectsChangedMediaDuringApply(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeDirectFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	mediaPath := writeDirectFile(t, root, "Old.mkv", "before")
	cfg := directConfig(root, config.KindMovie, "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mediaPath, []byte("external-change"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := plan.Apply(); err == nil {
		t.Fatal("Apply accepted changed media")
	}
	if got := readDirectFile(t, mediaPath); got != "external-change" {
		t.Error("failed apply changed media")
	}
}

func TestPlanRejectsRepeatedEpisodeNumbering(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeDirectFile(t, root, "tvshow.nfo", `<tvshow><title>Show</title></tvshow>`)
	writeDirectFile(t, root, "Old.nfo", `<episodedetails><season>1</season><season>2</season><episode>2</episode></episodedetails>`)
	writeDirectFile(t, root, "Old.mkv", "media")
	cfg := directConfig(root, config.KindShow, `${tvshow.title}`, `${season}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	if _, err := planner.Plan(context.Background(), filepath.Join(root, "Old")); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("Plan error = %v, want unsupported multi-episode numbering", err)
	}
}

func TestPlanDirectUsesSelectedKindCategoryAllowlist(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	other := t.TempDir()
	writeDirectFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	writeDirectFile(t, root, "Old.mkv", "media")
	otherMedia := writeDirectFile(t, root, "Old.mp4", "other-category-extension")
	cfg := config.DefaultConfig()
	cfg.Probe.Refresh = config.RefreshNever
	cfg.Categories = []config.Category{
		{Name: "movies", Kind: config.KindMovie, Roots: []string{root}, MediaExtensions: []string{".mkv"}, Templates: config.Templates{File: `${movie.title}.movie`}},
		{Name: "mv", Kind: config.KindMusicVideo, Roots: []string{other}, MediaExtensions: []string{".mp4"}, Templates: config.Templates{File: `${musicvideo.title}`}},
	}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	if _, err := planner.Plan(context.Background(), otherMedia); err == nil {
		t.Fatal("direct movie NFO accepted an extension only allowed by another kind")
	}
	plan, err := planner.Plan(context.Background(), filepath.Join(root, "Old.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "New.movie.mkv")); err != nil {
		t.Errorf("selected kind category was not used: %v", err)
	}
	if got := readDirectFile(t, otherMedia); got != "other-category-extension" {
		t.Error("non-selected-kind extension file changed")
	}
}

func TestDirectUsesNFOKindNotConfiguredAudioRoot(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeDirectFile(t, root, "Old.nfo", `<movie><title>Ignored</title></movie>`)
	media := writeDirectFile(t, root, "Old.mkv", "media")
	cfg := directConfig(root, config.KindAudio, "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	if _, err := planner.Plan(context.Background(), media); err == nil || !strings.Contains(err.Error(), "no configured category") {
		t.Fatalf("Plan error = %v, want missing movie category from NFO kind", err)
	}
}

func TestPlanBlankTemplateIsNoOpWithoutProber(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeDirectFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	writeDirectFile(t, root, "Old.mkv", "media")
	cfg := directConfig(root, config.KindMovie, "", "")
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), filepath.Join(root, "Old"))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Core.Operations) != 0 {
		t.Errorf("operations = %+v, want no-op", plan.Core.Operations)
	}
}

func TestPlanDirectAcceptsInputOutsideConfiguredRootsByNFOKind(t *testing.T) {
	t.Parallel()

	configuredRoot := t.TempDir()
	other := t.TempDir()
	writeDirectFile(t, other, "Old.nfo", `<movie><title>New</title></movie>`)
	mediaPath := writeDirectFile(t, other, "Old.mkv", "media")
	cfg := directConfig(configuredRoot, config.KindMovie, "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), mediaPath)
	if err != nil {
		t.Fatalf("Plan outside configured roots: %v", err)
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(other, "New.mkv")); err != nil {
		t.Errorf("movie outside configured roots did not rename by NFO kind: %v", err)
	}
}

func TestPlanDirectEpisodeOutsideConfiguredRootsFindsShowNFO(t *testing.T) {
	t.Parallel()

	configuredRoot := t.TempDir()
	showRoot := t.TempDir()
	season := filepath.Join(showRoot, "Season 1")
	if err := os.Mkdir(season, 0o700); err != nil {
		t.Fatal(err)
	}
	writeDirectFile(t, showRoot, "tvshow.nfo", `<tvshow><title>Show</title><year>2020</year></tvshow>`)
	writeDirectFile(t, season, "Old.nfo", `<episodedetails><season>1</season><episode>2</episode></episodedetails>`)
	mediaPath := writeDirectFile(t, season, "Old.mkv", "episode")
	cfg := directConfig(configuredRoot, config.KindTV, `${tvshow.title}.${tvshow.year}`, `${folder}.S${season, "%02d"}.E${episode, "%02d"}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), mediaPath)
	if err != nil {
		t.Fatalf("Plan episode outside configured roots: %v", err)
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".mkv", ".nfo"} {
		if _, err := os.Stat(filepath.Join(season, "Show.2020.S01.E02"+suffix)); err != nil {
			t.Errorf("episode outside configured roots did not rename%s: %v", suffix, err)
		}
	}
}

func TestDirectoryCacheReusesListingAndErrors(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	writeDirectFile(t, directory, "first.srt", "1")
	cache := NewDirectoryCache()
	first, err := cache.ReadDir(directory)
	if err != nil || len(first) != 1 {
		t.Fatalf("first ReadDir = %v, %v", first, err)
	}
	writeDirectFile(t, directory, "second.srt", "2")
	cached, err := cache.ReadDir(directory)
	if err != nil || len(cached) != 1 {
		t.Fatalf("cached ReadDir = %v, %v, want original cached listing", cached, err)
	}
	if _, found, err := cache.Lookup(directory, "first.srt"); err != nil || !found {
		t.Fatalf("cached Lookup(first.srt) = %t, %v, want found", found, err)
	}
	if _, found, err := cache.Lookup(directory, "second.srt"); err != nil || found {
		t.Fatalf("cached Lookup(second.srt) = %t, %v, want original cached absence", found, err)
	}
	missing := filepath.Join(directory, "missing")
	if _, err := cache.ReadDir(missing); err == nil {
		t.Fatal("ReadDir accepted missing directory")
	}
	if _, err := cache.ReadDir(missing); err == nil {
		t.Fatal("cached ReadDir lost directory error")
	}
}

func TestDirectoryCacheCoalescesConcurrentReads(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	writeDirectFile(t, directory, "file.srt", "1")
	cache := NewDirectoryCache()
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var calls atomic.Int32
	cache.readDir = func(path string) ([]os.DirEntry, error) {
		calls.Add(1)
		once.Do(func() { close(entered) })
		<-release
		return os.ReadDir(path)
	}
	const readers = 16
	var wait sync.WaitGroup
	errorsSeen := make(chan error, readers)
	for i := 0; i < readers; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			entries, err := cache.ReadDir(directory)
			if err == nil && len(entries) != 1 {
				err = os.ErrInvalid
			}
			errorsSeen <- err
		}()
	}
	<-entered
	for i := 0; i < 100; i++ {
		runtime.Gosched()
	}
	close(release)
	wait.Wait()
	close(errorsSeen)
	for err := range errorsSeen {
		if err != nil {
			t.Fatalf("ReadDir: %v", err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("directory reads = %d, want 1 coalesced read", got)
	}
}

func directConfig(root string, kind config.Kind, folder, file string) *config.Config {
	cfg := config.DefaultConfig()
	cfg.CompanionSuffixes = []string{".srt", "-poster.jpg"}
	cfg.Probe.Refresh = config.RefreshNever
	cfg.Categories = []config.Category{{
		Name: "test", Kind: kind, Roots: []string{root}, MediaExtensions: []string{".mkv", ".mp4"},
		Templates: config.Templates{Folder: folder, File: file},
	}}
	return cfg
}
