package batch

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rename-tool/internal/config"
	"rename-tool/internal/probe"
	"rename-tool/renamer"
)

func TestShowBatchAppliesFilesSeasonThenTitleFolder(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	show := filepath.Join(library, "OldShow")
	season := filepath.Join(show, "Season 1")
	if err := os.MkdirAll(season, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, show, "tvshow.nfo", `<tvshow><title>Show</title><year>2020</year></tvshow>`)
	for _, episode := range []int{1, 2} {
		stem := "Old" + string(rune('A'+episode-1))
		writeBatchFile(t, season, stem+".nfo", `<episodedetails><season>1</season><episode>`+string(rune('0'+episode))+`</episode><fileinfo><streamdetails><video><codec>HEVC</codec></video></streamdetails></fileinfo></episodedetails>`)
		writeBatchFile(t, season, stem+".mkv", "episode")
	}
	cfg := batchConfig(library, config.KindTV, `${tvshow.title}.${tvshow.year}`, `S${season, "%02d"}`, `${folder}.S${season, "%02d"}.E${episode, "%02d"}.${video.codec}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true, Season: true, File: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", plan.Diagnostics)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, episode := range []string{"01", "02"} {
		for _, extension := range []string{".mkv", ".nfo"} {
			path := filepath.Join(library, "Show.2020", "S01", "Show.2020.S01.E"+episode+".HEVC"+extension)
			if _, err := os.Stat(path); err != nil {
				t.Errorf("expected %s: %v", path, err)
			}
			if extension == ".mkv" {
				if got := readBatchFile(t, path); got != "episode" {
					t.Errorf("%s content = %q, want episode", path, got)
				}
			}
		}
	}
	if _, err := os.Stat(show); !os.IsNotExist(err) {
		t.Error("old show folder remains")
	}
}

func TestBatchDoesNotRenameConfiguredRootAsTitleFolder(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>Loose</title></movie>`)
	writeBatchFile(t, library, "Old.mkv", "loose")
	child := filepath.Join(library, "Child")
	if err := os.Mkdir(child, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, child, "movie.nfo", `<movie><title>NewChild</title></movie>`)
	writeBatchFile(t, child, "movie.mkv", "child")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true, File: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, operation := range plan.UnitPlan.Core.Operations {
		if operation.OldPath == library {
			t.Fatalf("configured root %s is planned as a title rename", library)
		}
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "Loose.mkv")); err != nil {
		t.Errorf("loose root movie file operation did not proceed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(library, "NewChild", "NewChild.mkv")); err != nil {
		t.Errorf("valid child title folder did not rename: %v", err)
	}
	if _, err := os.Stat(child); !os.IsNotExist(err) {
		t.Errorf("old child title folder remains after valid rename")
	}
	if _, err := os.Stat(library); err != nil {
		t.Fatalf("configured root missing after apply: %v", err)
	}
}

func TestBatchDoesNotRenameShowRootAsTitleFolder(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "tvshow.nfo", `<tvshow><title>Renamed</title></tvshow>`)
	writeBatchFile(t, library, "Old.nfo", `<episodedetails><season>1</season><episode>1</episode></episodedetails>`)
	writeBatchFile(t, library, "Old.mkv", "episode")
	cfg := batchConfig(library, config.KindShow, `${tvshow.title}`, "", "")
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.UnitPlan.Core.Operations) != 0 {
		t.Errorf("show root produced title operations: %+v", plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "tvshow.nfo")); err != nil {
		t.Errorf("show root was moved: %v", err)
	}
}

func TestBatchRootLooseFilesDoNotShareTitleGroup(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "A.nfo", `<movie><title>One</title></movie>`)
	writeBatchFile(t, library, "A.mkv", "A")
	writeBatchFile(t, library, "B.nfo", `<movie><title>Two</title></movie>`)
	writeBatchFile(t, library, "B.mkv", "B")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${folder}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true, File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 4 {
		t.Errorf("loose root diagnostics/operations = %+v/%+v, want independent file pairs", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"One.mkv", "One.nfo", "Two.mkv", "Two.nfo"} {
		if _, err := os.Stat(filepath.Join(library, name)); err != nil {
			t.Errorf("loose root file %s did not rename independently: %v", name, err)
		}
	}
}

func TestBatchRootFolderNamedNFODoesNotRenameAtExplicitRoot(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	folderNFO := filepath.Base(library) + ".nfo"
	writeBatchFile(t, library, folderNFO, `<movie><title>Renamed</title></movie>`)
	writeBatchFile(t, library, "Clip.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), library, Selection{Folder: true, File: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "Renamed.mkv")); err != nil {
		t.Errorf("root media file operation did not proceed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(library, folderNFO)); err != nil {
		t.Errorf("root folder-named NFO was renamed without a title-folder operation: %v", err)
	}
	if _, err := os.Stat(filepath.Join(library, "Renamed.nfo")); !os.IsNotExist(err) {
		t.Error("root folder-named NFO acquired the phantom folder basename")
	}
}

func TestMovieBatchKeepsMovieNFOTitleFixed(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	folder := filepath.Join(library, "Old")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, folder, "movie.nfo", `<movie><title>New</title><fileinfo><streamdetails><video><height>1080</height></video></streamdetails></fileinfo></movie>`)
	writeBatchFile(t, folder, "clip.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${folder}.${video.height}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true, File: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"New.1080.mkv", "movie.nfo"} {
		path := filepath.Join(library, "New", name)
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected New/%s: %v", name, err)
		}
		if name == "New.1080.mkv" {
			if got := readBatchFile(t, path); got != "media" {
				t.Errorf("renamed media content = %q, want media", got)
			}
		}
	}
}

func TestMovieBatchFolderNamedNFOFollowsFolderName(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	folder := filepath.Join(library, "Old")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, folder, "Old.nfo", `<movie><title>New</title><fileinfo><streamdetails><video><height>1080</height></video></streamdetails></fileinfo></movie>`)
	writeBatchFile(t, folder, "clip.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${folder}.${video.height}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true, File: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"New.1080.mkv", "New.nfo"} {
		if _, err := os.Stat(filepath.Join(library, "New", name)); err != nil {
			t.Errorf("expected New/%s: %v", name, err)
		}
	}
}

func TestMovieFolderOnlyRenameUpdatesFolderNamedNFO(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name         string
		fileTemplate string
	}{
		{name: "blank file template"},
		{name: "unselected nonblank file template", fileTemplate: `${movie.title}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			library := t.TempDir()
			folder := filepath.Join(library, "Old")
			if err := os.Mkdir(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			writeBatchFile(t, folder, "Old.nfo", `<movie><title>New</title></movie>`)
			writeBatchFile(t, folder, "clip.mkv", "media")
			cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", test.fileTemplate)
			planner := Planner{Config: cfg, Cache: &probe.Cache{}}
			plan, err := planner.Plan(context.Background(), "", Selection{Folder: true})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := plan.UnitPlan.Apply(); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"clip.mkv", "New.nfo"} {
				if _, err := os.Stat(filepath.Join(library, "New", name)); err != nil {
					t.Errorf("expected New/%s: %v", name, err)
				}
			}
		})
	}
}

func TestBatchProbesBeforeFolderRenderingOnce(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	folder := filepath.Join(library, "Old")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, folder, "movie.nfo", `<movie><title>Example</title></movie>`)
	writeBatchFile(t, folder, "clip.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}.${video.height}`, "", `${folder}`)
	cfg.Probe.Refresh = config.RefreshMissing
	calls := 0
	cache := &probe.Cache{Prober: batchProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		calls++
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 1080}}}, nil
	})}
	planner := Planner{Config: cfg, Cache: cache}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true, File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v, want probing to supply folder stream values", plan.Diagnostics)
	}
	if calls != 1 {
		t.Errorf("probe calls = %d, want 1 (no second probe in unit planning)", calls)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "Example.1080", "Example.1080.mkv")); err != nil {
		t.Errorf("folder/file names did not use probed values: %v", err)
	}
}

func TestBatchProbesRespectWorkerCapConcurrently(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	for _, stem := range []string{"A", "B", "C"} {
		writeBatchFile(t, library, stem+".nfo", `<movie><title>`+stem+`</title></movie>`)
		writeBatchFile(t, library, stem+".mkv", "media")
	}
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}.${video.height}`)
	cfg.Probe.Refresh = config.RefreshMissing
	cfg.Probe.Workers = 2
	started := make(chan struct{}, 3)
	release := make(chan struct{})
	cache := &probe.Cache{Prober: batchProberFunc(func(ctx context.Context, _ string) (renamer.ProbeResult, error) {
		started <- struct{}{}
		select {
		case <-release:
			return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 720}}}, nil
		case <-ctx.Done():
			return renamer.ProbeResult{}, ctx.Err()
		}
	})}
	planner := Planner{Config: cfg, Cache: cache}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	type planResult struct {
		plan *Plan
		err  error
	}
	done := make(chan planResult, 1)
	go func() {
		plan, err := planner.Plan(ctx, "", Selection{File: true})
		done <- planResult{plan: plan, err: err}
	}()
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("planners did not start two probes concurrently")
		}
	}
	select {
	case <-started:
		t.Fatal("more than configured workers started probing")
	default:
	}
	close(release)
	result := <-done
	if result.err != nil {
		t.Fatal(result.err)
	}
	if len(result.plan.Diagnostics) != 0 || len(result.plan.UnitPlan.Core.Operations) != 9 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want three probed units", result.plan.Diagnostics, result.plan.UnitPlan.Core.Operations)
	}
}

func TestBatchFileOnlyFolderAliasIsCleaned(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>Title</title><year>2025</year><fileinfo><streamdetails><video><height>1080</height></video></streamdetails></fileinfo></movie>`)
	writeBatchFile(t, library, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}.(${movie.year})`, "", `${folder}.${video.height}`)
	cfg.Categories[0].Cleanup.Folder.Replace = []config.Replacement{{Pattern: `\.\(\d{4}\)`, With: ""}}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "Title.1080.mkv")); err != nil {
		t.Errorf("file-only folder alias did not use the cleaned final folder name: %v", err)
	}
}

func TestBatchFolderAliasMatchesProbedFolderUnderRefreshAlways(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	folder := filepath.Join(library, "Old")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, folder, "movie.nfo", `<movie><title>Example</title><fileinfo><streamdetails><video><height>720</height></video></streamdetails></fileinfo></movie>`)
	writeBatchFile(t, folder, "clip.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}.${video.height}`, "", `${folder}`)
	cfg.Probe.Refresh = config.RefreshAlways
	cache := &probe.Cache{Prober: batchProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 1080}}}, nil
	})}
	planner := Planner{Config: cfg, Cache: cache}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true, File: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "Example.1080", "Example.1080.mkv")); err != nil {
		t.Errorf("folder and file alias did not use probed values: %v", err)
	}
}

func TestBatchFolderOnlyProbeCachesStreamDetails(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	folder := filepath.Join(library, "Old")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, folder, "movie.nfo", `<movie><title>Example</title><!-- keep --></movie>`)
	writeBatchFile(t, folder, "clip.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}.${video.height}`, "", "")
	cfg.Probe.Refresh = config.RefreshMissing
	cache := &probe.Cache{Prober: batchProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 1080}}}, nil
	})}
	planner := Planner{Config: cfg, Cache: cache}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", plan.Diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 2 || plan.UnitPlan.Core.Operations[0].Kind != renamer.OperationNFOUpdate {
		t.Fatalf("operations = %+v, want pending NFO update before folder rename", plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	data := readBatchFile(t, filepath.Join(library, "Example.1080", "movie.nfo"))
	for _, want := range []string{"<height>1080</height>", "<!-- keep -->"} {
		if !strings.Contains(data, want) {
			t.Errorf("applied folder-only NFO lacks %q", want)
		}
	}
}

func TestBatchRejectsSharedContainerNFOWithoutBlockingValidUnits(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	ambiguous := filepath.Join(library, "Ambiguous")
	valid := filepath.Join(library, "Valid")
	if err := os.MkdirAll(ambiguous, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(valid, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, ambiguous, "movie.nfo", `<movie><title>Ambiguous</title></movie>`)
	writeBatchFile(t, ambiguous, "a.mkv", "a")
	writeBatchFile(t, ambiguous, "b.mkv", "b")
	writeBatchFile(t, valid, "movie.nfo", `<movie><title>Valid</title></movie>`)
	writeBatchFile(t, valid, "movie.mkv", "valid")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 2 {
		t.Fatalf("diagnostics = %+v, want two isolated ambiguous units", plan.Diagnostics)
	}
	for _, diagnostic := range plan.Diagnostics {
		if diagnostic.Kind != renamer.DiagnosticError || !strings.Contains(diagnostic.Message, "container NFO is shared") {
			t.Errorf("diagnostic = %+v, want explicit shared-container error", diagnostic)
		}
	}
	if len(plan.UnitPlan.Core.Operations) != 2 {
		t.Errorf("operations = %+v, want valid media/NFO renames", plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"movie.nfo": `<movie><title>Ambiguous</title></movie>`, "a.mkv": "a", "b.mkv": "b"} {
		if got := readBatchFile(t, filepath.Join(ambiguous, name)); got != want {
			t.Errorf("ambiguous source %s changed", name)
		}
	}
	if _, err := os.Stat(filepath.Join(valid, "Valid.mkv")); err != nil {
		t.Errorf("independent valid unit did not apply: %v", err)
	}
}

func TestBatchNestedUnsupportedCategoryRootDoesNotOverrideNFOKind(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	nested := filepath.Join(library, "audio")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, nested, "Old.nfo", `<movie><title>Ignored</title></movie>`)
	writeBatchFile(t, nested, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	cfg.Categories = append(cfg.Categories, config.Category{
		Name: "audio", Kind: config.KindAudio, Roots: []string{nested},
		MediaExtensions: []string{".mkv"}, Templates: config.Templates{File: `${movie.title}`},
	})
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want movie NFO selected across nested unsupported root", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(nested, "Ignored.mkv")); err != nil {
		t.Errorf("movie NFO under nested unsupported category root was not processed: %v", err)
	}
}

func TestBatchExplicitAudioCategoryRootIsNoOp(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeBatchFile(t, root, "Old.nfo", `<movie><title>Ignored</title></movie>`)
	writeBatchFile(t, root, "Old.mkv", "media")
	cfg := batchConfig(root, config.KindAudio, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), root, Selection{File: true})
	if err != nil {
		t.Fatalf("Plan error = %v, want audio category to be an inert no-op", err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 0 {
		t.Errorf("diagnostics/operations = %+v/%+v, want inert audio category", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
}

func TestBatchMissingConfiguredRootIsDiagnosticAndOtherRootsProceed(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	good := filepath.Join(library, "good")
	if err := os.Mkdir(good, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, good, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, good, "Old.mkv", "media")
	missing := filepath.Join(library, "missing")
	cfg := batchConfig(good, config.KindMovie, "", "", `${movie.title}`)
	cfg.Categories[0].Roots = append(cfg.Categories[0].Roots, missing)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatalf("Plan aborted for a missing configured root: %v", err)
	}
	if len(plan.Diagnostics) != 1 || plan.Diagnostics[0].Kind != renamer.DiagnosticError || plan.Diagnostics[0].Path != missing {
		t.Fatalf("diagnostics = %+v, want one error diagnostic for the missing root", plan.Diagnostics)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(good, "New.mkv")); err != nil {
		t.Errorf("valid root did not apply: %v", err)
	}
}

func TestBatchExplicitMissingRootIsPlanError(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	cfg := batchConfig(root, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	missing := filepath.Join(root, "missing")
	if _, err := planner.Plan(context.Background(), missing, Selection{File: true}); err == nil {
		t.Fatal("explicit missing batch root did not return a plan error")
	}
}

func TestBatchSymlinkSidecarNFOIsErrorNotMissingSkip(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	real := writeBatchFile(t, t.TempDir(), "real.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, library, "Old.mkv", "media")
	if err := os.Symlink(real, filepath.Join(library, "Old.nfo")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	writeBatchFile(t, library, "movie.nfo", `<movie><title>Fallback</title></movie>`)
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 1 || plan.Diagnostics[0].Kind != renamer.DiagnosticError {
		t.Fatalf("diagnostics = %+v, want one error diagnostic for symlinked sidecar", plan.Diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 0 {
		t.Errorf("operations = %+v, want no fallback past symlinked sidecar", plan.UnitPlan.Core.Operations)
	}
	if _, err := os.Stat(filepath.Join(library, "Old.mkv")); err != nil {
		t.Errorf("media changed: %v", err)
	}
}

func TestBatchSymlinkShowSidecarNFOIsErrorNotMissingSkip(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "tvshow.nfo", `<tvshow><title>Show</title></tvshow>`)
	real := writeBatchFile(t, t.TempDir(), "real.nfo", `<episodedetails><season>1</season><episode>1</episode></episodedetails>`)
	writeBatchFile(t, library, "Old.mkv", "media")
	if err := os.Symlink(real, filepath.Join(library, "Old.nfo")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	cfg := batchConfig(library, config.KindShow, "", "", `${episode}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 1 || plan.Diagnostics[0].Kind != renamer.DiagnosticError {
		t.Fatalf("diagnostics = %+v, want one error diagnostic for symlinked episode sidecar", plan.Diagnostics)
	}
}

func TestBatchDirectorySidecarNFOIsErrorNotMissingSkip(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.mkv", "media")
	if err := os.Mkdir(filepath.Join(library, "Old.nfo"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 1 || plan.Diagnostics[0].Kind != renamer.DiagnosticError {
		t.Fatalf("diagnostics = %+v, want one error diagnostic for directory sidecar", plan.Diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 0 {
		t.Errorf("operations = %+v, want no operations", plan.UnitPlan.Core.Operations)
	}
}

func TestBatchMissingNFOSkipDoesNotBlockValidMovie(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	good := filepath.Join(library, "Good")
	bad := filepath.Join(library, "Bad")
	if err := os.MkdirAll(good, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, good, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, good, "Old.mkv", "good")
	writeBatchFile(t, bad, "Bad.mkv", "bad")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 1 || plan.Diagnostics[0].Kind != renamer.DiagnosticSkip {
		t.Fatalf("diagnostics = %+v, want one skip", plan.Diagnostics)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(good, "New.mkv")); err != nil {
		t.Error(err)
	}
}

func TestBatchMissingShowNFOIsSkip(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<episodedetails><season>1</season><episode>1</episode></episodedetails>`)
	writeBatchFile(t, library, "Old.mkv", "media")
	valid := filepath.Join(library, "Valid")
	if err := os.Mkdir(valid, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, valid, "tvshow.nfo", `<tvshow><title>Valid</title></tvshow>`)
	writeBatchFile(t, valid, "Old.nfo", `<episodedetails><season>1</season><episode>1</episode></episodedetails>`)
	writeBatchFile(t, valid, "Old.mkv", "valid")
	cfg := batchConfig(library, config.KindShow, "", "", `${episode}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 1 || plan.Diagnostics[0].Kind != renamer.DiagnosticSkip {
		t.Errorf("diagnostics = %+v, want missing show NFO skip", plan.Diagnostics)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(valid, "1.mkv")); err != nil {
		t.Errorf("valid sibling did not apply: %v", err)
	}
}

func TestBatchMalformedNFODoesNotBlockValidSibling(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	bad := filepath.Join(library, "Bad")
	good := filepath.Join(library, "Good")
	for _, directory := range []string{bad, good} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeBatchFile(t, bad, "movie.nfo", `<movie><title>Broken`)
	writeBatchFile(t, bad, "movie.mkv", "bad media")
	writeBatchFile(t, good, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, good, "Old.mkv", "good media")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 1 || plan.Diagnostics[0].Kind != renamer.DiagnosticError {
		t.Fatalf("diagnostics = %+v, want one malformed-NFO error", plan.Diagnostics)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(good, "New.mkv")); err != nil {
		t.Errorf("valid sibling did not apply: %v", err)
	}
	if got := readBatchFile(t, filepath.Join(bad, "movie.mkv")); got != "bad media" {
		t.Error("malformed-NFO media changed")
	}
}

func TestBatchMalformedTVShowNFODoesNotCreatePlan(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "tvshow.nfo", `<tvshow><title>Broken`)
	writeBatchFile(t, library, "Old.nfo", `<episodedetails><season>1</season><episode>1</episode></episodedetails>`)
	writeBatchFile(t, library, "Old.mkv", "episode")
	cfg := batchConfig(library, config.KindTV, "", "", `${folder}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 1 || plan.Diagnostics[0].Kind != renamer.DiagnosticError || len(plan.UnitPlan.Core.Operations) != 0 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want malformed show error and no plans", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
}

func TestBatchWalkErrorIsIsolatedDiagnostic(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}

	library := t.TempDir()
	good := filepath.Join(library, "Good")
	if err := os.Mkdir(good, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, good, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, good, "Old.mkv", "media")
	blocked := filepath.Join(library, "Blocked")
	if err := os.Mkdir(blocked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blocked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blocked, 0o700) })
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 1 || plan.Diagnostics[0].Kind != renamer.DiagnosticError || plan.Diagnostics[0].Path != blocked {
		t.Fatalf("diagnostics = %+v, want one walk error for %s", plan.Diagnostics, blocked)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(good, "New.mkv")); err != nil {
		t.Errorf("valid sibling did not apply after walk error: %v", err)
	}
}

func TestBatchCrossUnitFolderCollisionExcludesOnlyInvolvedUnits(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	for _, test := range []struct{ folder, title string }{{"A", "Same"}, {"B", "Same"}, {"C", "Unique"}} {
		folder := filepath.Join(library, test.folder)
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		writeBatchFile(t, folder, "movie.nfo", `<movie><title>`+test.title+`</title></movie>`)
		writeBatchFile(t, folder, "movie.mkv", test.folder)
	}
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 2 {
		t.Fatalf("diagnostics = %+v, want two collision errors", plan.Diagnostics)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "Unique")); err != nil {
		t.Error(err)
	}
	for _, unchanged := range []string{"A", "B"} {
		if _, err := os.Stat(filepath.Join(library, unchanged)); err != nil {
			t.Errorf("collision unit %s changed: %v", unchanged, err)
		}
	}
}

func TestBatchSeasonTemplateUsesFinalFolderAlias(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	show := filepath.Join(library, "OldShow")
	season := filepath.Join(show, "Season 1")
	if err := os.MkdirAll(season, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, show, "tvshow.nfo", `<tvshow><title>Show</title><year>2020</year></tvshow>`)
	writeBatchFile(t, season, "Old.nfo", `<episodedetails><season>1</season><episode>1</episode></episodedetails>`)
	writeBatchFile(t, season, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindShow, `${tvshow.title}.(${tvshow.year})`, `${folder}`, "")
	cfg.Categories[0].Cleanup.Folder.Replace = []config.Replacement{{Pattern: `\.(\(\d{4}\))`, With: ""}}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Season: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(show, "Show")); err != nil {
		t.Errorf("season template did not use final cleaned folder alias: %v", err)
	}
}

func TestBatchSeasonDisagreementRejectsWholeSeasonGroup(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	season := filepath.Join(library, "Show", "Season 1")
	if err := os.MkdirAll(season, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, filepath.Join(library, "Show"), "tvshow.nfo", `<tvshow><title>Show</title></tvshow>`)
	for _, test := range []struct{ stem, season string }{{"A", "1"}, {"B", "2"}} {
		writeBatchFile(t, season, test.stem+".nfo", `<episodedetails><season>`+test.season+`</season><episode>1</episode></episodedetails>`)
		writeBatchFile(t, season, test.stem+".mkv", test.stem)
	}
	cfg := batchConfig(library, config.KindShow, "", `S${season, "%02d"}`, "")
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Season: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 2 {
		t.Errorf("diagnostics = %+v, want both season units rejected", plan.Diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 0 {
		t.Errorf("operations = %+v, want ambiguous season no-op", plan.UnitPlan.Core.Operations)
	}
}

func TestBatchNumericSeasonDisagreementRejectsDespiteSameRenderedName(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	show := filepath.Join(library, "Show")
	season := filepath.Join(show, "Season 1")
	if err := os.MkdirAll(season, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, show, "tvshow.nfo", `<tvshow><title>Show</title></tvshow>`)
	for _, test := range []struct{ stem, season string }{{"A", "1"}, {"B", "2"}} {
		writeBatchFile(t, season, test.stem+".nfo", `<episodedetails><season>`+test.season+`</season><episode>1</episode></episodedetails>`)
		writeBatchFile(t, season, test.stem+".mkv", test.stem)
	}
	cfg := batchConfig(library, config.KindShow, "", "Constant", "")
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Season: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 2 || len(plan.UnitPlan.Core.Operations) != 0 {
		t.Errorf("diagnostics/operations = %+v/%+v, want whole season group rejected for differing season numbers", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(season); err != nil {
		t.Errorf("disagreeing season folder was renamed: %v", err)
	}
}

func TestBatchOverlappingRootsProcessMediaOnce(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	folder := filepath.Join(library, "Old")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, folder, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, folder, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	cfg.Categories[0].Roots = []string{library, folder}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.UnitPlan.Core.Operations) != 2 {
		t.Errorf("operations = %+v, want media/NFO processed once", plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
}

func TestBatchSharedCompanionSourceIsolatesOwnersAndPreservesValidUnit(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Movie.nfo", `<movie><title>A</title></movie>`)
	writeBatchFile(t, library, "Movie.mkv", "A")
	writeBatchFile(t, library, "Movie.en.nfo", `<movie><title>B</title></movie>`)
	writeBatchFile(t, library, "Movie.en.mkv", "B")
	writeBatchFile(t, library, "Movie.en.srt", "shared")
	valid := filepath.Join(library, "Valid")
	if err := os.Mkdir(valid, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, valid, "Old.nfo", `<movie><title>Good</title></movie>`)
	writeBatchFile(t, valid, "Old.mkv", "good")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 2 {
		t.Fatalf("diagnostics = %+v, want shared-source owners isolated", plan.Diagnostics)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(valid, "Good.mkv")); err != nil {
		t.Errorf("independent valid unit did not apply: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(library, "Movie.en.srt")); err != nil || string(got) != "shared" {
		t.Error("shared companion changed")
	}
}

func TestBatchTitleGroupUsesIncludedUnitName(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	group := filepath.Join(library, "Group")
	if err := os.Mkdir(group, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, group, "A.nfo", `<movie><title></title></movie>`)
	writeBatchFile(t, group, "A.mkv", "bad")
	writeBatchFile(t, group, "B.nfo", `<movie><title>Good</title></movie>`)
	writeBatchFile(t, group, "B.mkv", "good")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true, File: true})
	if err != nil {
		t.Fatalf("Plan aborted because an excluded unit supplied the group name: %v", err)
	}
	if len(plan.Diagnostics) != 1 {
		t.Errorf("diagnostics = %+v, want one folder-render error without a duplicate ambiguity message", plan.Diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 3 {
		t.Errorf("operations = %+v, want valid media/NFO plus title-folder rename", plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Good.mkv", "Good.nfo"} {
		if _, err := os.Stat(filepath.Join(library, "Good", name)); err != nil {
			t.Errorf("valid title unit did not reach final folder: %v", err)
		}
	}
	if got := readBatchFile(t, filepath.Join(library, "Good", "A.mkv")); got != "bad" {
		t.Error("invalid unit contents changed when its parent folder moved")
	}
}

func TestSeasonNameIgnoresExcludedCandidates(t *testing.T) {
	t.Parallel()

	candidates := []*candidate{
		{included: false, seasonPath: "/show/season", seasonName: "Wrong"},
		{included: true, seasonPath: "/show/season", seasonName: "S01"},
	}
	if got := seasonName(candidates, "/show/season"); got != "S01" {
		t.Errorf("seasonName = %q, want included candidate name S01", got)
	}
}

func TestBatchInvalidFolderDiagnosticsAreRepeatable(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	group := filepath.Join(library, "Group")
	if err := os.Mkdir(group, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, group, "A.nfo", `<movie><title>One</title></movie>`)
	writeBatchFile(t, group, "A.mkv", "A")
	writeBatchFile(t, group, "B.nfo", `<movie><title>Two</title></movie>`)
	writeBatchFile(t, group, "B.mkv", "B")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", "")
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	first, err := planner.Plan(context.Background(), "", Selection{Folder: true})
	if err != nil {
		t.Fatal(err)
	}
	second, err := planner.Plan(context.Background(), "", Selection{Folder: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Diagnostics) != 2 || !reflect.DeepEqual(first.Diagnostics, second.Diagnostics) {
		t.Errorf("diagnostics are incomplete or nondeterministic: %+v vs %+v", first.Diagnostics, second.Diagnostics)
	}
	if len(first.UnitPlan.Core.Operations) != 0 {
		t.Errorf("invalid title group contributed operations: %+v", first.UnitPlan.Core.Operations)
	}
	if _, err := first.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"A.nfo", "A.mkv", "B.nfo", "B.mkv"} {
		if _, err := os.Stat(filepath.Join(group, name)); err != nil {
			t.Errorf("invalid title source %s changed: %v", name, err)
		}
	}
}

func TestBatchIgnoresExtensionsDisallowedBySelectedCategory(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, library, "Old.mkv", "allowed")
	writeBatchFile(t, library, "Other.nfo", `<movie><title>Ignored</title></movie>`)
	ignored := writeBatchFile(t, library, "Other.mp4", "ignored")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	cfg.Categories[0].MediaExtensions = []string{".mkv"}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 2 {
		t.Errorf("diagnostics/operations = %+v/%+v, want only allowed pair", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "New.mkv")); err != nil {
		t.Error(err)
	}
	if got := readBatchFile(t, ignored); got != "ignored" {
		t.Error("disallowed media was processed")
	}
	if _, err := os.Stat(filepath.Join(library, "Other.nfo")); err != nil {
		t.Error("disallowed media NFO was processed")
	}
}

func TestBatchSameStemOtherKindExtensionDoesNotBlockSelectedKindMedia(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	otherRoot := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, library, "Old.mkv", "movie media")
	ignored := writeBatchFile(t, library, "Old.mp4", "mv-extension media")
	cfg := config.DefaultConfig()
	cfg.Probe.Refresh = config.RefreshNever
	cfg.Categories = []config.Category{
		{Name: "movies", Kind: config.KindMovie, Roots: []string{library}, MediaExtensions: []string{".mkv"}, Templates: config.Templates{File: `${movie.title}.movie`}},
		{Name: "mv", Kind: config.KindMusicVideo, Roots: []string{otherRoot}, MediaExtensions: []string{".mp4"}, Templates: config.Templates{File: `${musicvideo.title}`}},
	}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want only selected-kind media pair", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "New.movie.mkv")); err != nil {
		t.Error(err)
	}
	if got := readBatchFile(t, ignored); got != "mv-extension media" {
		t.Error("same-stem media disallowed by selected kind category changed")
	}
}

func TestBatchEmptyCategoryAllowlistIsInert(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	media := writeBatchFile(t, library, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	cfg.Categories[0].MediaExtensions = nil
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 0 {
		t.Errorf("empty allowlist produced diagnostics/operations: %+v/%+v", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if got := readBatchFile(t, media); got != "media" {
		t.Error("empty allowlist processed media")
	}
}

func TestBatchSelectsCategoryByNFOKindAcrossConfiguredRoots(t *testing.T) {
	t.Parallel()

	movieRoot := t.TempDir()
	mvRoot := t.TempDir()
	writeBatchFile(t, mvRoot, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, mvRoot, "Old.mkv", "movie media")
	writeBatchFile(t, movieRoot, "Clip.nfo", `<musicvideo><title>Clip</title></musicvideo>`)
	writeBatchFile(t, movieRoot, "Clip.mp4", "mv media")
	cfg := config.DefaultConfig()
	cfg.Probe.Refresh = config.RefreshNever
	cfg.Categories = []config.Category{
		{Name: "movies", Kind: config.KindMovie, Roots: []string{movieRoot}, MediaExtensions: []string{".mkv"}, Templates: config.Templates{File: `${movie.title}.movie`}},
		{Name: "mv", Kind: config.KindMusicVideo, Roots: []string{mvRoot}, MediaExtensions: []string{".mp4"}, Templates: config.Templates{File: `${musicvideo.title}.mv`}},
	}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 4 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want both kinds selected by NFO across roots", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(mvRoot, "New.movie.mkv"),
		filepath.Join(mvRoot, "New.movie.nfo"),
		filepath.Join(movieRoot, "Clip.mv.mp4"),
		filepath.Join(movieRoot, "Clip.mv.nfo"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected %s: %v", path, err)
		}
	}
}

func TestBatchNestedOverlappingRootsProcessMediaOnce(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	nested := filepath.Join(library, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, nested, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, nested, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	cfg.Categories[0].Roots = []string{library, nested}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want media processed once", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
}

func TestBatchDedupesHardlinkedMediaByFileIdentity(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "A.nfo", `<movie><title>First</title></movie>`)
	media := writeBatchFile(t, library, "A.mkv", "media")
	writeBatchFile(t, library, "B.nfo", `<movie><title>Second</title></movie>`)
	if err := os.Link(media, filepath.Join(library, "B.mkv")); err != nil {
		t.Skipf("hardlinks unsupported: %v", err)
	}
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want one media/NFO pair", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "First.mkv")); err != nil {
		t.Errorf("first media rename missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(library, "B.nfo")); err != nil {
		t.Errorf("hardlink duplicate was processed: %v", err)
	}
}

func TestBatchExplicitRootOutsideConfiguredRootsUsesNFOKind(t *testing.T) {
	t.Parallel()

	configuredRoot := t.TempDir()
	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, library, "Old.mkv", "media")
	cfg := batchConfig(configuredRoot, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), library, Selection{File: true})
	if err != nil {
		t.Fatalf("Plan explicit root outside configured roots: %v", err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want movie pair by NFO kind", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "New.mkv")); err != nil {
		t.Errorf("explicit root outside configured roots did not apply: %v", err)
	}
}

func TestBatchExplicitRootShowFolderUsesTVKindAndBoundary(t *testing.T) {
	t.Parallel()

	configuredRoot := t.TempDir()
	library := t.TempDir()
	show := filepath.Join(library, "OldShow")
	season := filepath.Join(show, "Season 1")
	if err := os.MkdirAll(season, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, show, "tvshow.nfo", `<tvshow><title>Show</title><year>2020</year></tvshow>`)
	writeBatchFile(t, season, "Old.nfo", `<episodedetails><season>1</season><episode>2</episode></episodedetails>`)
	writeBatchFile(t, season, "Old.mkv", "episode")
	cfg := batchConfig(configuredRoot, config.KindTV, `${tvshow.title}.${tvshow.year}`, `S${season, "%02d"}`, `${folder}.S${season, "%02d"}.E${episode, "%02d"}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), library, Selection{Folder: true, Season: true, File: true})
	if err != nil {
		t.Fatalf("Plan explicit show root: %v", err)
	}
	if len(plan.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", plan.Diagnostics)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".mkv", ".nfo"} {
		if _, err := os.Stat(filepath.Join(library, "Show.2020", "S01", "Show.2020.S01.E02"+suffix)); err != nil {
			t.Errorf("episode rename%s: %v", suffix, err)
		}
	}
	if _, err := os.Stat(show); !os.IsNotExist(err) {
		t.Error("show title folder was not renamed inside the explicit batch root")
	}
}

func TestBatchRejectsMultiEpisodeNFOForFolderOnlySelection(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	show := filepath.Join(library, "Show")
	if err := os.Mkdir(show, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, show, "tvshow.nfo", `<tvshow><title>Show</title></tvshow>`)
	writeBatchFile(t, show, "Old.nfo", `<episodedetails><season>1</season><episode>1</episode><episode>2</episode></episodedetails>`)
	writeBatchFile(t, show, "Old.mkv", "media")
	valid := filepath.Join(library, "Valid")
	if err := os.Mkdir(valid, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, valid, "tvshow.nfo", `<tvshow><title>Renamed</title></tvshow>`)
	writeBatchFile(t, valid, "Old.nfo", `<episodedetails><season>1</season><episode>1</episode></episodedetails>`)
	writeBatchFile(t, valid, "Old.mkv", "valid")
	cfg := batchConfig(library, config.KindShow, `${tvshow.title}`, "", "")
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 1 || len(plan.UnitPlan.Core.Operations) != 1 {
		t.Errorf("diagnostics/operations = %+v/%+v, want isolated rejection plus valid sibling", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(library, "Renamed")); err != nil {
		t.Errorf("valid sibling did not apply: %v", err)
	}
	if _, err := os.Stat(show); err != nil {
		t.Errorf("invalid multi-episode source changed: %v", err)
	}
}

func TestBatchApplyRejectsChangedFileAndDirectorySources(t *testing.T) {
	t.Parallel()

	t.Run("media file", func(t *testing.T) {
		library := t.TempDir()
		old := filepath.Join(library, "Old")
		if err := os.Mkdir(old, 0o700); err != nil {
			t.Fatal(err)
		}
		writeBatchFile(t, old, "Old.nfo", `<movie><title>New</title></movie>`)
		media := writeBatchFile(t, old, "Old.mkv", "before")
		cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${movie.title}`)
		planner := Planner{Config: cfg, Cache: &probe.Cache{}}
		plan, err := planner.Plan(context.Background(), "", Selection{Folder: true, File: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(media, []byte("external-change"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := plan.UnitPlan.Apply(); err == nil {
			t.Fatal("batch apply accepted changed media")
		}
		if got := readBatchFile(t, media); got != "external-change" {
			t.Error("changed media was moved or overwritten")
		}
		if _, err := os.Stat(filepath.Join(library, "New")); !os.IsNotExist(err) {
			t.Error("failed batch apply renamed title folder")
		}
	})
	t.Run("title directory", func(t *testing.T) {
		library := t.TempDir()
		old := filepath.Join(library, "Old")
		if err := os.Mkdir(old, 0o700); err != nil {
			t.Fatal(err)
		}
		writeBatchFile(t, old, "movie.nfo", `<movie><title>New</title></movie>`)
		writeBatchFile(t, old, "clip.mkv", "original")
		cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${movie.title}`)
		planner := Planner{Config: cfg, Cache: &probe.Cache{}}
		plan, err := planner.Plan(context.Background(), "", Selection{Folder: true})
		if err != nil {
			t.Fatal(err)
		}
		external := filepath.Join(library, "External")
		if err := os.Rename(old, external); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(old, 0o700); err != nil {
			t.Fatal(err)
		}
		writeBatchFile(t, old, "movie.nfo", `<movie><title>New</title></movie>`)
		writeBatchFile(t, old, "clip.mkv", "replacement")
		if _, err := plan.UnitPlan.Apply(); err == nil {
			t.Fatal("batch apply accepted replaced title directory")
		}
		if got := readBatchFile(t, filepath.Join(external, "clip.mkv")); got != "original" {
			t.Error("validated original directory contents changed")
		}
		if _, err := os.Stat(filepath.Join(library, "New")); !os.IsNotExist(err) {
			t.Error("replaced title directory was renamed")
		}
	})
}

func TestBatchPlanningIsDryAndRepeatable(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	nfoPath := writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	mediaPath := writeBatchFile(t, library, "Old.mkv", "media")
	beforeNFO, err := os.ReadFile(nfoPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeMedia, err := os.ReadFile(mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	first, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	second, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.UnitPlan.Core.Operations, second.UnitPlan.Core.Operations) || !reflect.DeepEqual(first.Diagnostics, second.Diagnostics) {
		t.Errorf("repeated plans differ: %+v/%+v vs %+v/%+v", first.UnitPlan.Core.Operations, first.Diagnostics, second.UnitPlan.Core.Operations, second.Diagnostics)
	}
	afterNFO, err := os.ReadFile(nfoPath)
	if err != nil {
		t.Fatal(err)
	}
	afterMedia, err := os.ReadFile(mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeNFO, afterNFO) || !reflect.DeepEqual(beforeMedia, afterMedia) {
		t.Error("batch planning mutated input files")
	}
}

func batchConfig(root string, kind config.Kind, folder, season, file string) *config.Config {
	cfg := config.DefaultConfig()
	cfg.CompanionSuffixes = []string{".srt", "-poster.jpg"}
	cfg.Probe.Refresh = config.RefreshNever
	cfg.Categories = []config.Category{{
		Name: "test", Kind: kind, Roots: []string{root}, MediaExtensions: []string{".mkv", ".mp4"},
		Templates: config.Templates{Folder: folder, Season: season, File: file},
	}}
	return cfg
}

func readBatchFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeBatchFile(t *testing.T, directory, name, body string) string {
	t.Helper()
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
