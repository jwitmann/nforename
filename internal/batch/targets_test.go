package batch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"nforename/internal/config"
	"nforename/internal/probe"
	"nforename/renamer"
)

func TestPlanTargetsCombinesIndependentMoviesAndDedupesForms(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	firstDir := filepath.Join(library, "First")
	secondDir := filepath.Join(library, "Second")
	for _, directory := range []string{firstDir, secondDir} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	firstNFO := writeBatchFile(t, firstDir, "Old.nfo", `<movie><title>Alpha</title></movie>`)
	firstMedia := writeBatchFile(t, firstDir, "Old.mkv", "alpha")
	writeBatchFile(t, secondDir, "Old.nfo", `<movie><title>Beta</title></movie>`)
	secondMedia := writeBatchFile(t, secondDir, "Old.mkv", "beta")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	inputs := []string{firstMedia, firstNFO, secondMedia, filepath.Join(secondDir, "Old")}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), inputs, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 0 || len(plan.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v / %+v, want none", diagnostics, plan.Diagnostics)
	}
	operations := plan.UnitPlan.Core.Operations
	if len(operations) != 4 {
		t.Fatalf("operations = %+v, want two media/NFO pairs without duplicate forms", operations)
	}
	if operations[0].OldPath != firstMedia || operations[2].OldPath != secondMedia {
		t.Errorf("operation order = %+v, want first-seen target order", operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, path := range []string{
		filepath.Join(firstDir, "Alpha.mkv"),
		filepath.Join(firstDir, "Alpha.nfo"),
		filepath.Join(secondDir, "Beta.mkv"),
		filepath.Join(secondDir, "Beta.nfo"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected %s: %v", path, err)
		}
	}
}

func TestPlanTargetsGroupsEpisodesIntoOneShowAndSeasonPlan(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	show := filepath.Join(library, "OldShow")
	season := filepath.Join(show, "Season 1")
	if err := os.MkdirAll(season, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, show, "tvshow.nfo", `<tvshow><title>Show</title><year>2020</year></tvshow>`)
	var inputs []string
	for index, episode := range []string{"A", "B"} {
		writeBatchFile(t, season, "Old"+episode+".nfo", `<episodedetails><season>1</season><episode>`+string(rune('1'+index))+`</episode><fileinfo><streamdetails><video><codec>HEVC</codec></video></streamdetails></fileinfo></episodedetails>`)
		media := writeBatchFile(t, season, "Old"+episode+".mkv", "episode")
		nfo := filepath.Join(season, "Old"+episode+".nfo")
		inputs = append(inputs, media, nfo)
	}
	cfg := batchConfig(library, config.KindTV, `${tvshow.title}.${tvshow.year}`, `S${season, "%02d"}`, `${folder}.S${season, "%02d"}.E${episode, "%02d"}.${video.codec}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), inputs, Selection{Folder: true, Season: true, File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v, want none", diagnostics)
	}
	operations := plan.UnitPlan.Core.Operations
	if len(operations) != 6 {
		t.Fatalf("operations = %+v, want four file renames plus one season and one title folder", operations)
	}
	showRenames := 0
	seasonRenames := 0
	for _, operation := range operations {
		if operation.OldPath == show {
			showRenames++
		}
		if operation.OldPath == season {
			seasonRenames++
		}
	}
	if showRenames != 1 || seasonRenames != 1 {
		t.Errorf("show/season renames = %d/%d, want 1/1 across combined targets", showRenames, seasonRenames)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, name := range []string{
		filepath.Join(library, "Show.2020", "S01", "Show.2020.S01.E01.HEVC.mkv"),
		filepath.Join(library, "Show.2020", "S01", "Show.2020.S01.E01.HEVC.nfo"),
		filepath.Join(library, "Show.2020", "S01", "Show.2020.S01.E02.HEVC.mkv"),
		filepath.Join(library, "Show.2020", "S01", "Show.2020.S01.E02.HEVC.nfo"),
		filepath.Join(library, "Show.2020", "tvshow.nfo"),
	} {
		if _, err := os.Stat(name); err != nil {
			t.Errorf("expected %s after combined apply: %v", name, err)
		}
	}
	if _, err := os.Stat(show); !os.IsNotExist(err) {
		t.Error("old show directory remains after combined apply")
	}
}

func TestPlanTargetsIsolatesBadTargetAndKeepsValidTarget(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	validMedia := writeBatchFile(t, library, "Old.mkv", "media")
	missing := filepath.Join(library, "Missing.mkv")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), []string{missing, validMedia}, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 1 || diagnostics[0].Kind != renamer.DiagnosticError || diagnostics[0].Path != missing {
		t.Fatalf("diagnostics = %+v, want one error for %s", diagnostics, missing)
	}
	if len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("operations = %+v, want valid target media/NFO pair", plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, err := os.Stat(filepath.Join(library, "New.mkv")); err != nil {
		t.Errorf("valid target was not applied after bad target diagnostic: %v", err)
	}
}

func TestPlanTargetsDetectsCrossTargetSwapCollision(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "A.nfo", `<movie><title>B</title></movie>`)
	writeBatchFile(t, library, "A.mkv", "A")
	writeBatchFile(t, library, "B.nfo", `<movie><title>A</title></movie>`)
	writeBatchFile(t, library, "B.mkv", "B")
	writeBatchFile(t, library, "C.nfo", `<movie><title>Gamma</title></movie>`)
	validMedia := writeBatchFile(t, library, "C.mkv", "C")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	inputs := []string{
		filepath.Join(library, "A.mkv"),
		filepath.Join(library, "B.mkv"),
		validMedia,
	}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), inputs, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 2 {
		t.Fatalf("diagnostics = %+v, want both swap participants excluded", diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("operations = %+v, want unrelated valid target only", plan.UnitPlan.Core.Operations)
	}
	for _, operation := range plan.UnitPlan.Core.Operations {
		if operation.OldPath == filepath.Join(library, "A.mkv") || operation.OldPath == filepath.Join(library, "B.mkv") {
			t.Errorf("colliding target included in plan: %+v", operation)
		}
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, err := os.Stat(filepath.Join(library, "Gamma.mkv")); err != nil {
		t.Errorf("unrelated target did not apply: %v", err)
	}
}

func TestPlanTargetsApplyOrderMatchesOperations(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "A.nfo", `<movie><title>Alpha</title></movie>`)
	firstMedia := writeBatchFile(t, library, "A.mkv", "alpha")
	writeBatchFile(t, library, "B.nfo", `<movie><title>Beta</title></movie>`)
	secondMedia := writeBatchFile(t, library, "B.mkv", "beta")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	cfg.Probe.Refresh = config.RefreshMissing
	planner := Planner{Config: cfg, Cache: &probe.Cache{Prober: batchProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 1080}}}, nil
	})}}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), []string{firstMedia, secondMedia}, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", diagnostics)
	}
	operations := plan.UnitPlan.Core.Operations
	if len(operations) != 6 || operations[0].Kind != renamer.OperationNFOUpdate || operations[1].Kind != renamer.OperationNFOUpdate {
		t.Fatalf("operations = %+v, want all NFO updates before file renames", operations)
	}
	result, err := plan.UnitPlan.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !reflect.DeepEqual(result.Completed, operations) {
		t.Errorf("completed order = %+v, want plan operation order %+v", result.Completed, operations)
	}
}

func TestPlanTargetsDiagnosticsFollowFirstSeenInputOrder(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "A.nfo", `<movie><title>Alpha</title></movie>`)
	media := writeBatchFile(t, library, "A.mkv", "alpha")
	missing := filepath.Join(library, "Missing.mkv")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	cfg.Probe.Refresh = config.RefreshMissing
	planner := Planner{Config: cfg, Cache: &probe.Cache{Prober: batchProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{}, errors.New("probe failed")
	})}}
	_, diagnostics, err := planner.PlanTargets(context.Background(), []string{media, missing}, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 2 || diagnostics[0].Path != media || diagnostics[1].Path != missing {
		t.Fatalf("diagnostics = %+v, want first-seen input order [%s, %s]", diagnostics, media, missing)
	}
}

func TestPlanTargetsDedupesRelativeAndAbsoluteInput(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	media := writeBatchFile(t, library, "Old.mkv", "media")
	workingDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(workingDir, media)
	if err != nil {
		t.Fatal(err)
	}
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), []string{media, relative}, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want one target pair", diagnostics, plan.UnitPlan.Core.Operations)
	}
}

func TestPlanTargetsDetectsSameNewTargetCollision(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "A.nfo", `<movie><title>Same</title></movie>`)
	writeBatchFile(t, library, "A.mkv", "A")
	writeBatchFile(t, library, "B.nfo", `<movie><title>Same</title></movie>`)
	writeBatchFile(t, library, "B.mkv", "B")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	inputs := []string{filepath.Join(library, "A.mkv"), filepath.Join(library, "B.mkv")}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), inputs, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 2 || len(plan.UnitPlan.Core.Operations) != 0 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want same-new-target collision exclusion", diagnostics, plan.UnitPlan.Core.Operations)
	}
}

func TestPlanTargetsCancelsDuringProbePrepass(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	media := writeBatchFile(t, library, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	cfg.Probe.Refresh = config.RefreshMissing
	ctx, cancel := context.WithCancel(context.Background())
	planner := Planner{Config: cfg, Cache: &probe.Cache{Prober: batchProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		cancel()
		return renamer.ProbeResult{}, nil
	})}}
	_, _, err := planner.PlanTargets(ctx, []string{media}, Selection{File: true})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("PlanTargets error = %v, want context.Canceled between phases", err)
	}
}

func TestPlanTargetsDedupesHardlinkedMedia(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	oldMedia := writeBatchFile(t, library, "Old.mkv", "media")
	if err := os.Link(oldMedia, filepath.Join(library, "Copy.mkv")); err != nil {
		t.Skipf("hardlinks unavailable: %v", err)
	}
	writeBatchFile(t, library, "Copy.nfo", `<movie><title>New</title></movie>`)
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), []string{oldMedia, filepath.Join(library, "Copy.mkv")}, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("operations = %+v, want one hardlinked unit only", plan.UnitPlan.Core.Operations)
	}
}

func TestPlanTargetsMultipleMusicVideosInOneFolder(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	for _, item := range []struct{ stem, title string }{{"OldA", "First"}, {"OldB", "Second"}} {
		writeBatchFile(t, library, item.stem+".nfo", `<musicvideo><title>`+item.title+`</title></musicvideo>`)
		writeBatchFile(t, library, item.stem+".mkv", item.title)
	}
	cfg := batchConfig(library, config.KindMusicVideo, "", "", `${musicvideo.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	inputs := []string{filepath.Join(library, "OldA.mkv"), filepath.Join(library, "OldB.mkv")}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), inputs, Selection{Folder: true, Season: true, File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 4 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want two independent MV pairs", diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, name := range []string{"First.mkv", "First.nfo", "Second.mkv", "Second.nfo"} {
		if _, err := os.Stat(filepath.Join(library, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
}

func TestPlanTargetsDetectsCrossTargetCaseOnlyCollision(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "A.nfo", `<movie><title>a</title></movie>`)
	writeBatchFile(t, library, "A.mkv", "A")
	writeBatchFile(t, library, "a.nfo", `<movie><title>A</title></movie>`)
	writeBatchFile(t, library, "a.mkv", "a")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, diagnostics, err := planner.PlanTargets(
		context.Background(),
		[]string{filepath.Join(library, "A.mkv"), filepath.Join(library, "a.mkv")},
		Selection{File: true},
	)
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 2 || len(plan.UnitPlan.Core.Operations) != 0 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want both case-colliding targets excluded", diagnostics, plan.UnitPlan.Core.Operations)
	}
}

func TestPlanTargetsMixedCategoryFolderEligibilityIsolation(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	titleDir := filepath.Join(library, "Title")
	if err := os.Mkdir(titleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, titleDir, "A.nfo", `<movie><title>MovieTitle</title></movie>`)
	movieMedia := writeBatchFile(t, titleDir, "A.mkv", "movie")
	writeBatchFile(t, titleDir, "B.nfo", `<musicvideo><title>Song</title></musicvideo>`)
	mvMedia := writeBatchFile(t, titleDir, "B.mkv", "video")
	cfg := config.DefaultConfig()
	cfg.CompanionSuffixes = []string{}
	cfg.Probe.Refresh = config.RefreshNever
	cfg.Categories = []config.Category{
		{
			Name: "movies", Kind: config.KindMovie, Roots: []string{library}, MediaExtensions: []string{".mkv"},
			Templates: config.Templates{Folder: "${movie.title}", File: "${movie.title}"},
		},
		{
			Name: "musicvideos", Kind: config.KindMusicVideo, MediaExtensions: []string{".mkv"},
			Templates: config.Templates{File: "${musicvideo.title}"},
		},
	}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), []string{movieMedia, mvMedia}, Selection{Folder: true, File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v, want none for independent movie/MV templates", diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 5 {
		t.Fatalf("operations = %+v, want movie file pair, MV file pair, and movie folder rename", plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, name := range []string{"MovieTitle.mkv", "MovieTitle.nfo", "Song.mkv", "Song.nfo"} {
		if _, err := os.Stat(filepath.Join(library, "MovieTitle", name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
}

func TestPlanTargetsRejectsTVShowNFOTarget(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	showNFO := writeBatchFile(t, library, "tvshow.nfo", `<tvshow><title>Show</title></tvshow>`)
	writeBatchFile(t, library, "Old.nfo", `<episodedetails><season>1</season><episode>1</episode></episodedetails>`)
	media := writeBatchFile(t, library, "Old.mkv", "episode")
	cfg := batchConfig(library, config.KindTV, `${tvshow.title}`, "", `${tvshow.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, diagnostics, err := planner.PlanTargets(context.Background(), []string{showNFO, media}, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 1 || !strings.Contains(diagnostics[0].Message, "--batch") {
		t.Fatalf("diagnostics = %+v, want tvshow.nfo direct-target rejection", diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("operations = %+v, want episode still planned", plan.UnitPlan.Core.Operations)
	}
}

func TestPlanTargetsCanceledContext(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, library, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := planner.PlanTargets(ctx, []string{filepath.Join(library, "Old.mkv")}, Selection{File: true}); err == nil {
		t.Fatal("PlanTargets accepted canceled context")
	}
}

func TestPlanRootsScansMultipleRoots(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	firstDir := filepath.Join(library, "First")
	secondDir := filepath.Join(library, "Second")
	for _, directory := range []string{firstDir, secondDir} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeBatchFile(t, firstDir, "Old.nfo", `<movie><title>Alpha</title></movie>`)
	writeBatchFile(t, firstDir, "Old.mkv", "alpha")
	writeBatchFile(t, secondDir, "Old.nfo", `<movie><title>Beta</title></movie>`)
	writeBatchFile(t, secondDir, "Old.mkv", "beta")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.PlanRoots(context.Background(), []string{firstDir, secondDir}, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanRoots: %v", err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 4 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want both roots planned", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, path := range []string{
		filepath.Join(firstDir, "Alpha.mkv"),
		filepath.Join(secondDir, "Beta.mkv"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected %s: %v", path, err)
		}
	}
}

func TestPlanRootsDedupesOverlappingRoots(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	nested := filepath.Join(library, "Nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, nested, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, nested, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.PlanRoots(context.Background(), []string{library, nested}, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanRoots: %v", err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want overlapping root processed once", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
}

func TestPlanRootsOverlappingRootsKeepDeepestBoundaryRegardlessOfOrder(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name  string
		roots func(library, nested string) []string
	}{
		{name: "outer first", roots: func(library, nested string) []string { return []string{library, nested} }},
		{name: "nested first", roots: func(library, nested string) []string { return []string{nested, library} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			library := t.TempDir()
			nested := filepath.Join(library, "OldTitle")
			if err := os.Mkdir(nested, 0o700); err != nil {
				t.Fatal(err)
			}
			writeBatchFile(t, nested, "movie.nfo", `<movie><title>NewTitle</title></movie>`)
			writeBatchFile(t, nested, "clip.mkv", "media")
			cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${movie.title}`)
			planner := Planner{Config: cfg, Cache: &probe.Cache{}}
			plan, err := planner.PlanRoots(context.Background(), test.roots(library, nested), Selection{Folder: true, File: true})
			if err != nil {
				t.Fatalf("PlanRoots: %v", err)
			}
			for _, operation := range plan.UnitPlan.Core.Operations {
				if operation.OldPath == nested {
					t.Fatalf("explicit nested root %s planned as title-folder rename: %+v", nested, plan.UnitPlan.Core.Operations)
				}
			}
			if _, err := plan.UnitPlan.Apply(); err != nil {
				t.Fatalf("Apply: %v", err)
			}
			if _, err := os.Stat(filepath.Join(nested, "NewTitle.mkv")); err != nil {
				t.Errorf("expected file rename inside explicit nested root: %v", err)
			}
		})
	}
}

func TestPlanRootsProbeFailureDoesNotInvalidateSharedFolder(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	show := filepath.Join(library, "OldShow")
	if err := os.Mkdir(show, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, show, "tvshow.nfo", `<tvshow><title>Show</title><year>2020</year></tvshow>`)
	for _, name := range []string{"One", "Two"} {
		writeBatchFile(t, show, name+".nfo", `<episodedetails><season>1</season><episode>1</episode><fileinfo><streamdetails><video><height>1080</height></video></streamdetails></fileinfo></episodedetails>`)
		writeBatchFile(t, show, name+".mkv", "episode")
	}
	cfg := batchConfig(library, config.KindTV, `${tvshow.title}.${video.height}`, "", "")
	cfg.Probe.Refresh = config.RefreshAlways
	planner := Planner{Config: cfg, Cache: &probe.Cache{Prober: batchProberFunc(func(_ context.Context, mediaPath string) (renamer.ProbeResult, error) {
		if strings.HasSuffix(mediaPath, "One.mkv") {
			return renamer.ProbeResult{}, errors.New("probe failed")
		}
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 2160}}}, nil
	})}}
	plan, err := planner.PlanRoots(context.Background(), []string{library}, Selection{Folder: true})
	if err != nil {
		t.Fatalf("PlanRoots: %v", err)
	}
	if len(plan.Diagnostics) != 1 || !strings.Contains(plan.Diagnostics[0].Message, "probe failed") {
		t.Fatalf("diagnostics = %+v, want only the probe failure", plan.Diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 2 ||
		plan.UnitPlan.Core.Operations[1].Kind != renamer.OperationRename ||
		plan.UnitPlan.Core.Operations[1].OldPath != show {
		t.Fatalf("operations = %+v, want valid episode NFO update and folder rename despite peer probe failure", plan.UnitPlan.Core.Operations)
	}
}

func TestPlanRootsPreservesEachExplicitRootBoundary(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	firstDir := filepath.Join(library, "FirstTitle")
	secondDir := filepath.Join(library, "SecondTitle")
	for _, directory := range []string{firstDir, secondDir} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeBatchFile(t, firstDir, "movie.nfo", `<movie><title>NewFirst</title></movie>`)
	writeBatchFile(t, firstDir, "clip.mkv", "first")
	writeBatchFile(t, secondDir, "movie.nfo", `<movie><title>NewSecond</title></movie>`)
	writeBatchFile(t, secondDir, "clip.mkv", "second")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.PlanRoots(context.Background(), []string{firstDir, secondDir}, Selection{Folder: true, File: true})
	if err != nil {
		t.Fatalf("PlanRoots: %v", err)
	}
	for _, operation := range plan.UnitPlan.Core.Operations {
		if operation.OldPath == firstDir || operation.OldPath == secondDir {
			t.Fatalf("explicit root planned as title-folder rename: %+v", plan.UnitPlan.Core.Operations)
		}
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, path := range []string{
		filepath.Join(firstDir, "NewFirst.mkv"),
		filepath.Join(secondDir, "NewSecond.mkv"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected %s: %v", path, err)
		}
	}
}

func TestPlanRootsDedupesCrossRootHardlinks(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	firstDir := filepath.Join(library, "First")
	secondDir := filepath.Join(library, "Second")
	for _, directory := range []string{firstDir, secondDir} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeBatchFile(t, firstDir, "Old.nfo", `<movie><title>New</title></movie>`)
	firstMedia := writeBatchFile(t, firstDir, "Old.mkv", "media")
	if err := os.Link(firstMedia, filepath.Join(secondDir, "Copy.mkv")); err != nil {
		t.Skipf("hardlinks unavailable: %v", err)
	}
	writeBatchFile(t, secondDir, "Copy.nfo", `<movie><title>New</title></movie>`)
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.PlanRoots(context.Background(), []string{firstDir, secondDir}, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanRoots: %v", err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want cross-root hardlink processed once", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
}

func TestPlanRootsRejectsInvalidRoot(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, library, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	missing := filepath.Join(library, "missing")
	if _, err := planner.PlanRoots(context.Background(), []string{library, missing}, Selection{File: true}); err == nil || !strings.Contains(err.Error(), "batch root") {
		t.Fatalf("PlanRoots error = %v, want batch root error", err)
	}
	if _, err := os.Stat(filepath.Join(library, "Old.mkv")); err != nil {
		t.Fatalf("planning changed media: %v", err)
	}
}

func TestPlanRootsPreservesExplicitRootBoundary(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	titleDir := filepath.Join(library, "OldTitle")
	if err := os.Mkdir(titleDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, titleDir, "movie.nfo", `<movie><title>NewTitle</title></movie>`)
	writeBatchFile(t, titleDir, "clip.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, `${movie.title}`, "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.PlanRoots(context.Background(), []string{titleDir}, Selection{Folder: true, File: true})
	if err != nil {
		t.Fatalf("PlanRoots: %v", err)
	}
	for _, operation := range plan.UnitPlan.Core.Operations {
		if operation.OldPath == titleDir {
			t.Fatalf("explicit root %s planned as a title-folder rename: %+v", titleDir, plan.UnitPlan.Core.Operations)
		}
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, err := os.Stat(filepath.Join(titleDir, "NewTitle.mkv")); err != nil {
		t.Errorf("root media file did not rename inside explicit root: %v", err)
	}
	if _, err := os.Stat(titleDir); err != nil {
		t.Errorf("explicit root directory was moved: %v", err)
	}
}

func TestPlanRootsEmptyUsesConfiguredRoots(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>New</title></movie>`)
	writeBatchFile(t, library, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMovie, "", "", `${movie.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.PlanRoots(context.Background(), nil, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanRoots: %v", err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 2 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want configured root scanned", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
}
