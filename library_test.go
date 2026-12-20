package nforename

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nforename/renamer"
)

func TestPlannerDirectPlanThenApply(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeLibraryFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	mediaPath := writeLibraryFile(t, root, "Old.mkv", "media")
	configPath := writeLibraryConfig(t, root)

	planner, err := NewPlanner(configPath, nil)
	if err != nil {
		t.Fatalf("NewPlanner: %v", err)
	}
	plan, err := planner.PlanDirect(context.Background(), mediaPath)
	if err != nil {
		t.Fatalf("PlanDirect: %v", err)
	}
	if len(plan.Operations()) != 2 {
		t.Fatalf("operations = %+v, want media and NFO renames", plan.Operations())
	}
	if _, err := os.Stat(filepath.Join(root, "New.mkv")); !os.IsNotExist(err) {
		t.Fatal("planning renamed media before Apply")
	}
	result, err := plan.Apply()
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(result.Completed) != 2 {
		t.Errorf("completed = %d, want 2", len(result.Completed))
	}
	for _, name := range []string{"New.mkv", "New.nfo"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("expected %s after Apply: %v", name, err)
		}
	}
}

func TestPlannerOperationsSnapshotIsImmutable(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeLibraryFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	mediaPath := writeLibraryFile(t, root, "Old.mkv", "media")
	planner, err := NewPlanner(writeLibraryConfig(t, root), nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := planner.PlanDirect(context.Background(), mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	original := plan.Operations()
	snapshot := plan.Operations()
	snapshot[0].NewPath = filepath.Join(root, "tampered.mkv")
	if got := plan.Operations()[0]; got != original[0] {
		t.Fatalf("operations snapshot mutation leaked: %+v, want %+v", got, original[0])
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "New.mkv")); err != nil {
		t.Errorf("Apply used mutated snapshot instead of immutable plan: %v", err)
	}
}

func TestPlannerBatchPlanThenApply(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeLibraryFile(t, root, "movie.nfo", `<movie><title>New</title></movie>`)
	writeLibraryFile(t, root, "clip.mkv", "media")
	configPath := writeLibraryConfig(t, root)

	planner, err := NewPlanner(configPath, nil)
	if err != nil {
		t.Fatalf("NewPlanner: %v", err)
	}
	plan, diagnostics, err := planner.PlanBatch(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatalf("PlanBatch: %v", err)
	}
	if len(diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v, want none", diagnostics)
	}
	if len(plan.Operations()) != 1 {
		t.Fatalf("operations = %+v, want media rename only (movie.nfo stays fixed)", plan.Operations())
	}
	if _, err := os.Stat(filepath.Join(root, "New.mkv")); !os.IsNotExist(err) {
		t.Fatal("planning renamed media before Apply")
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "New.mkv")); err != nil {
		t.Errorf("expected renamed batch media: %v", err)
	}
}

type libraryProberFunc func(context.Context, string) (renamer.ProbeResult, error)

func (f libraryProberFunc) Probe(ctx context.Context, mediaPath string) (renamer.ProbeResult, error) {
	return f(ctx, mediaPath)
}

type nilableProber struct{}

func (*nilableProber) Probe(context.Context, string) (renamer.ProbeResult, error) {
	return renamer.ProbeResult{}, nil
}

func TestPlannerCustomProberMissingRefresh(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeLibraryFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	mediaPath := writeLibraryFile(t, root, "Old.mkv", "media")
	configPath := writeLibraryConfigWith(t, root, "missing", []string{"ffprobe"}, `${movie.title}.${video.height}`)
	calls := 0
	prober := libraryProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		calls++
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 720}}}, nil
	})
	planner, err := NewPlanner(configPath, prober)
	if err != nil {
		t.Fatalf("NewPlanner: %v", err)
	}
	plan, err := planner.PlanDirect(context.Background(), mediaPath)
	if err != nil {
		t.Fatalf("PlanDirect: %v", err)
	}
	if calls != 1 {
		t.Fatalf("custom prober calls = %d, want 1", calls)
	}
	if len(plan.Operations()) != 3 || plan.Operations()[0].Kind != renamer.OperationNFOUpdate {
		t.Fatalf("operations = %+v, want NFO update then renames", plan.Operations())
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "New.720.mkv")); err != nil {
		t.Errorf("expected probed rename: %v", err)
	}
}

func TestPlannerNilProberUsesConfiguredCommand(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeLibraryFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	mediaPath := writeLibraryFile(t, root, "Old.mkv", "media")
	command := []string{os.Args[0], "-test.run=^TestLibraryProbeHelper$", "--", "json"}
	configPath := writeLibraryConfigWith(t, root, "missing", command, `${movie.title}.${video.height}`)
	planner, err := NewPlanner(configPath, nil)
	if err != nil {
		t.Fatalf("NewPlanner: %v", err)
	}
	plan, err := planner.PlanDirect(context.Background(), mediaPath)
	if err != nil {
		t.Fatalf("PlanDirect: %v", err)
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "New.2160.mkv")); err != nil {
		t.Errorf("expected configured-command probe rename: %v", err)
	}
}

func TestLibraryProbeHelper(t *testing.T) {
	for i, argument := range os.Args {
		if argument == "--" && i+1 < len(os.Args) && os.Args[i+1] == "json" {
			if err := json.NewEncoder(os.Stdout).Encode(map[string]any{
				"streams": []any{map[string]any{"codec_type": "video", "height": 2160}},
			}); err != nil {
				os.Exit(8)
			}
			os.Exit(0)
		}
	}
}

func TestPlannerRejectsTypedNilProber(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	configPath := writeLibraryConfig(t, root)
	var prober *nilableProber
	if _, err := NewPlanner(configPath, prober); err == nil {
		t.Fatal("NewPlanner accepted a typed-nil prober")
	}
}

func TestPlannerGuardsAndSingleUseApply(t *testing.T) {
	t.Parallel()

	var planner *Planner
	if _, err := planner.PlanDirect(context.Background(), "x"); err == nil {
		t.Fatal("nil Planner.PlanDirect succeeded")
	}
	if _, _, err := planner.PlanTargets(context.Background(), []string{"x"}, Selection{File: true}); err == nil {
		t.Fatal("nil Planner.PlanTargets succeeded")
	}
	if _, _, err := planner.PlanBatchRoots(context.Background(), []string{"x"}, Selection{File: true}); err == nil {
		t.Fatal("nil Planner.PlanBatchRoots succeeded")
	}
	var plan *Plan
	if _, err := plan.Apply(); err == nil {
		t.Fatal("nil Plan.Apply succeeded")
	}
	if _, err := (&Plan{}).Apply(); err == nil {
		t.Fatal("zero Plan.Apply succeeded")
	}

	root := t.TempDir()
	writeLibraryFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	mediaPath := writeLibraryFile(t, root, "Old.mkv", "media")
	realPlanner, err := NewPlanner(writeLibraryConfig(t, root), nil)
	if err != nil {
		t.Fatal(err)
	}
	realPlan, err := realPlanner.PlanDirect(context.Background(), mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := realPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := realPlan.Apply(); err == nil || !strings.Contains(err.Error(), "already applied") {
		t.Fatalf("second Apply error = %v, want already-applied error", err)
	}
}

func TestPlannerRejectsMissingConfig(t *testing.T) {
	t.Parallel()

	if _, err := NewPlanner(filepath.Join(t.TempDir(), "missing.json"), nil); err == nil {
		t.Fatal("NewPlanner accepted a missing config file")
	}
}

func TestPlannerRejectsNilContext(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeLibraryFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	writeLibraryFile(t, root, "Old.mkv", "media")
	planner, err := NewPlanner(writeLibraryConfig(t, root), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := planner.PlanDirect(missingPlanContext(), filepath.Join(root, "Old.mkv")); err == nil || !strings.Contains(err.Error(), "context") {
		t.Fatalf("PlanDirect nil context error = %v, want context error", err)
	}
	if _, _, err := planner.PlanBatch(missingPlanContext(), "", Selection{File: true}); err == nil || !strings.Contains(err.Error(), "context") {
		t.Fatalf("PlanBatch nil context error = %v, want context error", err)
	}
	if _, _, err := planner.PlanTargets(missingPlanContext(), []string{filepath.Join(root, "Old.mkv")}, Selection{File: true}); err == nil || !strings.Contains(err.Error(), "context") {
		t.Fatalf("PlanTargets nil context error = %v, want context error", err)
	}
	if _, _, err := planner.PlanBatchRoots(missingPlanContext(), []string{root}, Selection{File: true}); err == nil || !strings.Contains(err.Error(), "context") {
		t.Fatalf("PlanBatchRoots nil context error = %v, want context error", err)
	}
}

func TestPlannerTargetsRequiresInputs(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeLibraryFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	writeLibraryFile(t, root, "Old.mkv", "media")
	planner, err := NewPlanner(writeLibraryConfig(t, root), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := planner.PlanTargets(context.Background(), nil, Selection{File: true}); err == nil {
		t.Fatal("PlanTargets accepted empty inputs")
	}
}

func missingPlanContext() context.Context {
	return nil
}

func TestPlannerHonorsCanceledContext(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeLibraryFile(t, root, "Old.nfo", `<movie><title>New</title></movie>`)
	mediaPath := writeLibraryFile(t, root, "Old.mkv", "media")
	planner, err := NewPlanner(writeLibraryConfig(t, root), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := planner.PlanDirect(ctx, mediaPath); !errors.Is(err, context.Canceled) {
		t.Fatalf("PlanDirect canceled error = %v, want context.Canceled", err)
	}
	if _, _, err := planner.PlanBatch(ctx, "", Selection{File: true}); !errors.Is(err, context.Canceled) {
		t.Fatalf("PlanBatch canceled error = %v, want context.Canceled", err)
	}
	if _, _, err := planner.PlanTargets(ctx, []string{mediaPath}, Selection{File: true}); !errors.Is(err, context.Canceled) {
		t.Fatalf("PlanTargets canceled error = %v, want context.Canceled", err)
	}
	if _, _, err := planner.PlanBatchRoots(ctx, []string{root}, Selection{File: true}); !errors.Is(err, context.Canceled) {
		t.Fatalf("PlanBatchRoots canceled error = %v, want context.Canceled", err)
	}
}

func TestPlannerPlanTargetsCombinesAndIsolatesDiagnostics(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeLibraryFile(t, root, "A.nfo", `<movie><title>Alpha</title></movie>`)
	firstMedia := writeLibraryFile(t, root, "A.mkv", "alpha")
	writeLibraryFile(t, root, "B.nfo", `<movie><title>Beta</title></movie>`)
	secondMedia := writeLibraryFile(t, root, "B.mkv", "beta")
	missing := filepath.Join(root, "missing.mkv")
	planner, err := NewPlanner(writeLibraryConfig(t, root), nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, diagnostics, err := planner.PlanTargets(
		context.Background(),
		[]string{firstMedia, missing, secondMedia},
		Selection{File: true},
	)
	if err != nil {
		t.Fatalf("PlanTargets: %v", err)
	}
	if len(diagnostics) != 1 || diagnostics[0].Path != missing {
		t.Fatalf("diagnostics = %+v, want one error for %s", diagnostics, missing)
	}
	if len(plan.Operations()) != 4 {
		t.Fatalf("operations = %+v, want two media/NFO pairs", plan.Operations())
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, name := range []string{"Alpha.mkv", "Alpha.nfo", "Beta.mkv", "Beta.nfo"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
}

func TestPlannerPlanBatchRootsCombinesRoots(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	firstDir := filepath.Join(root, "First")
	secondDir := filepath.Join(root, "Second")
	for _, directory := range []string{firstDir, secondDir} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeLibraryFile(t, firstDir, "Old.nfo", `<movie><title>Alpha</title></movie>`)
	writeLibraryFile(t, firstDir, "Old.mkv", "alpha")
	writeLibraryFile(t, secondDir, "Old.nfo", `<movie><title>Beta</title></movie>`)
	writeLibraryFile(t, secondDir, "Old.mkv", "beta")
	planner, err := NewPlanner(writeLibraryConfig(t, root), nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, diagnostics, err := planner.PlanBatchRoots(context.Background(), []string{firstDir, secondDir}, Selection{File: true})
	if err != nil {
		t.Fatalf("PlanBatchRoots: %v", err)
	}
	if len(diagnostics) != 0 || len(plan.Operations()) != 4 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want both roots planned", diagnostics, plan.Operations())
	}
	if _, err := plan.Apply(); err != nil {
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

func TestPlannerTargetFolderOperation(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	folder := filepath.Join(root, "OldFolder")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	writeLibraryFile(t, folder, "Clip.nfo", `<movie><title>NewFolder</title></movie>`)
	mediaPath := writeLibraryFile(t, folder, "Clip.mkv", "media")
	document := map[string]any{
		"probe": map[string]any{"refresh": "never", "command": []string{}, "workers": 1},
		"categories": []any{map[string]any{
			"name": "movies", "kind": "movie", "roots": []string{root},
			"media_extensions": []string{".mkv"},
			"templates":        map[string]any{"folder": "${movie.title}", "season": "", "file": "${movie.title}"},
		}},
	}
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	planner, err := NewPlanner(configPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, diagnostics, err := planner.PlanTarget(context.Background(), mediaPath, Selection{Folder: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(diagnostics) != 0 || len(plan.Operations()) != 1 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want one folder rename", diagnostics, plan.Operations())
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "NewFolder", "Clip.mkv")); err != nil {
		t.Errorf("folder-only target operation did not rename containing folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "NewFolder", "NewFolder.mkv")); !os.IsNotExist(err) {
		t.Error("folder-only target operation renamed media")
	}
}

func TestPlannerBatchDefaultsAndExplicitSelection(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeLibraryFile(t, root, "movie.nfo", `<movie><title>New</title></movie>`)
	writeLibraryFile(t, root, "clip.mkv", "media")
	planner, err := NewPlanner(writeLibraryConfig(t, root), nil)
	if err != nil {
		t.Fatal(err)
	}
	defaults := planner.BatchDefaults()
	if defaults != (Selection{Folder: true, Season: true, File: true}) {
		t.Fatalf("BatchDefaults = %+v, want configured all-true defaults", defaults)
	}
	noOps, noOpsDiagnostics, err := planner.PlanBatch(context.Background(), "", Selection{})
	if err != nil {
		t.Fatal(err)
	}
	if len(noOpsDiagnostics) != 0 || len(noOps.Operations()) != 0 {
		t.Fatalf("zero selection diagnostics/operations = %+v/%+v, want no operations", noOpsDiagnostics, noOps.Operations())
	}
	plan, diagnostics, err := planner.PlanBatch(context.Background(), "", defaults)
	if err != nil {
		t.Fatal(err)
	}
	if len(diagnostics) != 0 || len(plan.Operations()) == 0 {
		t.Fatalf("default selection diagnostics/operations = %+v/%+v, want config defaults to plan work", diagnostics, plan.Operations())
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "New.mkv")); err != nil {
		t.Error(err)
	}
}

func TestPlannerBatchDiagnosticsPassThrough(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	good := filepath.Join(root, "Good")
	bad := filepath.Join(root, "Bad")
	for _, dir := range []string{good, bad} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeLibraryFile(t, good, "movie.nfo", `<movie><title>New</title></movie>`)
	writeLibraryFile(t, good, "clip.mkv", "media")
	writeLibraryFile(t, bad, "Bad.mkv", "bad")
	planner, err := NewPlanner(writeLibraryConfig(t, root), nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, diagnostics, err := planner.PlanBatch(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %+v, want one isolated bad unit", diagnostics)
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(good, "New.mkv")); err != nil {
		t.Errorf("valid unit did not apply: %v", err)
	}
}

func writeLibraryFile(t *testing.T, directory, name, body string) string {
	t.Helper()
	path := filepath.Join(directory, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeLibraryConfig(t *testing.T, root string) string {
	t.Helper()
	return writeLibraryConfigWith(t, root, "never", []string{}, "${movie.title}")
}

func writeLibraryConfigWith(t *testing.T, root, refresh string, command []string, fileTemplate string) string {
	t.Helper()
	document := map[string]any{
		"companion_suffixes": []string{},
		"probe":              map[string]any{"refresh": refresh, "command": command},
		"categories": []any{map[string]any{
			"name": "movies", "kind": "movie", "roots": []string{root},
			"media_extensions": []string{".mkv"},
			"templates":        map[string]any{"folder": "", "season": "", "file": fileTemplate},
		}},
	}
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
