package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rename-tool/internal/config"
	"rename-tool/renamer"
)

func TestRunDirectDryRunPrintsPlanWithoutWrites(t *testing.T) {
	t.Parallel()

	root, configPath, mediaPath, nfoPath := directCLIFixture(t)
	before := readCLIFile(t, nfoPath)
	var stdout, stderr bytes.Buffer
	code := run([]string{"--config", configPath, "--dry-run", "--file", mediaPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "would rename") || !strings.Contains(stdout.String(), "New.mkv") {
		t.Errorf("dry-run stdout = %q", stdout.String())
	}
	if got := readCLIFile(t, nfoPath); got != before {
		t.Error("dry-run changed NFO")
	}
	if _, err := os.Stat(filepath.Join(root, "New.mkv")); !os.IsNotExist(err) {
		t.Error("dry-run renamed media")
	}
}

func TestRunDirectApplyRenamesMediaAndSidecar(t *testing.T) {
	t.Parallel()

	root, configPath, mediaPath, _ := directCLIFixture(t)
	var stdout, stderr bytes.Buffer
	code := run([]string{"--dry-run=false", "--config", configPath, "--file", mediaPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run code = %d, stderr = %q", code, stderr.String())
	}
	for _, name := range []string{"New.mkv", "New.nfo"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
	if _, err := os.Stat(mediaPath); !os.IsNotExist(err) {
		t.Error("old media remains after rename")
	}
	if !strings.Contains(stdout.String(), "renamed") {
		t.Errorf("apply stdout = %q", stdout.String())
	}
}

func TestRunDirectItemFailureExitsOne(t *testing.T) {
	t.Parallel()

	root, configPath, mediaPath, nfoPath := directCLIFixture(t)
	if err := os.Remove(nfoPath); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--config", configPath, "--file", mediaPath}, &stdout, &stderr); code != 1 {
		t.Fatalf("run code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "NFO") || !strings.Contains(stderr.String(), root) {
		t.Errorf("stderr = %q, want path diagnostic", stderr.String())
	}
}

func TestRunRejectsInvalidConfiguration(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"unknown":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"--config", path, "--file", "input"}, &stdout, &stderr); code != 2 {
		t.Fatalf("invalid config code = %d, want 2", code)
	}
}

func TestWriteOperationsReportsNFOUpdates(t *testing.T) {
	t.Parallel()

	operations := []renamer.Operation{{Kind: renamer.OperationNFOUpdate, OldPath: "old.nfo", NewPath: "old.nfo"}}
	for _, test := range []struct {
		dryRun bool
		want   string
	}{
		{dryRun: true, want: "would update NFO old.nfo"},
		{dryRun: false, want: "updated NFO old.nfo"},
	} {
		var output bytes.Buffer
		if err := writeOperations(&output, operations, test.dryRun); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), test.want) {
			t.Errorf("output = %q, want %q", output.String(), test.want)
		}
	}
}

func TestRunDirectApplyFailureExitsOne(t *testing.T) {
	t.Parallel()

	_, configPath, mediaPath, nfoPath := directCLIFixture(t)
	document := map[string]any{
		"companion_suffixes": []string{},
		"probe": map[string]any{
			"refresh": config.RefreshAlways,
			"command": []string{os.Args[0], "-test.run=^TestCLIProbeHelper$", "--", "mutate-nfo"},
		},
		"categories": []any{map[string]any{
			"name": "movies", "kind": config.KindMovie, "roots": []string{filepath.Dir(mediaPath)}, "media_extensions": []string{".mkv"},
			"templates": map[string]any{"folder": "", "season": "", "file": "${movie.title}"},
		}},
	}
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--config", configPath, "--file", mediaPath}, &stdout, &stderr); code != 1 {
		t.Fatalf("apply failure code = %d, want 1; stderr = %q", code, stderr.String())
	}
	external := `<movie><title>External</title></movie>`
	if got := readCLIFile(t, nfoPath); got != external {
		t.Errorf("failed apply overwrote external NFO edit: %q", got)
	}
}

func TestCLIProbeHelper(t *testing.T) {
	separator := -1
	for i, argument := range os.Args {
		if argument == "--" {
			separator = i
			break
		}
	}
	if separator < 0 || separator+1 >= len(os.Args) || os.Args[separator+1] != "mutate-nfo" {
		return
	}
	mediaPath := os.Args[len(os.Args)-1]
	nfoPath := strings.TrimSuffix(mediaPath, filepath.Ext(mediaPath)) + ".nfo"
	if err := os.WriteFile(nfoPath, []byte(`<movie><title>External</title></movie>`), 0o600); err != nil {
		os.Exit(8)
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"streams": []any{}}); err != nil {
		os.Exit(8)
	}
	os.Exit(0)
}

func TestRunInfersModeFromExistingPositionalPath(t *testing.T) {
	t.Parallel()

	t.Run("directory infers batch", func(t *testing.T) {
		root, configPath, _, _ := directCLIFixture(t)
		var stdout, stderr bytes.Buffer
		if code := run([]string{"--config", configPath, root}, &stdout, &stderr); code != 0 {
			t.Fatalf("inferred batch code = %d, stderr = %q", code, stderr.String())
		}
		if _, err := os.Stat(filepath.Join(root, "New.mkv")); err != nil {
			t.Errorf("inferred batch did not rename media: %v", err)
		}
	})
	t.Run("file infers direct", func(t *testing.T) {
		root, configPath, mediaPath, _ := directCLIFixture(t)
		var stdout, stderr bytes.Buffer
		if code := run([]string{"--config", configPath, mediaPath}, &stdout, &stderr); code != 0 {
			t.Fatalf("inferred direct code = %d, stderr = %q", code, stderr.String())
		}
		if _, err := os.Stat(filepath.Join(root, "New.mkv")); err != nil {
			t.Errorf("inferred direct did not rename media: %v", err)
		}
	})
	t.Run("basename infers direct", func(t *testing.T) {
		root, configPath, _, _ := directCLIFixture(t)
		var stdout, stderr bytes.Buffer
		input := filepath.Join(root, "Old")
		if code := run([]string{"--config", configPath, input}, &stdout, &stderr); code != 0 {
			t.Fatalf("inferred basename code = %d, stderr = %q", code, stderr.String())
		}
		if _, err := os.Stat(filepath.Join(root, "New.mkv")); err != nil {
			t.Errorf("inferred basename did not rename media: %v", err)
		}
	})
	t.Run("missing path targets single unit", func(t *testing.T) {
		root, configPath, _, _ := directCLIFixture(t)
		var stdout, stderr bytes.Buffer
		missing := filepath.Join(root, "Missing")
		if code := run([]string{"--config", configPath, missing}, &stdout, &stderr); code != 1 {
			t.Fatalf("missing path code = %d, want 1; stderr = %q", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), missing) {
			t.Errorf("stderr = %q, want path error", stderr.String())
		}
	})
}

func TestRunSingleTargetFolderOperationRenamesContainingFolderOnly(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	folder := filepath.Join(root, "OldFolder")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	writeCLIFile(t, filepath.Join(folder, "Clip.nfo"), `<movie><title>NewFolder</title></movie>`)
	mediaPath := writeCLIFile(t, filepath.Join(folder, "Clip.mkv"), "media")
	configPath := writeModeConfig(t, map[string]any{
		"name": "movies", "kind": "movie", "roots": []string{root},
		"media_extensions": []string{".mkv"},
		"templates":        map[string]any{"folder": "${movie.title}", "season": "", "file": "${movie.title}"},
	})
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--config", configPath, "--folder", mediaPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("folder-only code = %d, stderr = %q", code, stderr.String())
	}
	renamed := filepath.Join(root, "NewFolder")
	for _, name := range []string{"Clip.mkv", "Clip.nfo"} {
		if _, err := os.Stat(filepath.Join(renamed, name)); err != nil {
			t.Errorf("expected %s inside renamed folder: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(renamed, "NewFolder.mkv")); !os.IsNotExist(err) {
		t.Error("folder-only operation renamed the media file")
	}
}

func TestRunSingleTargetSeasonOperationRenamesSeasonFolderOnly(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	season := filepath.Join(root, "Season 1")
	if err := os.Mkdir(season, 0o700); err != nil {
		t.Fatal(err)
	}
	writeCLIFile(t, filepath.Join(root, "tvshow.nfo"), `<tvshow><title>Show</title><year>2020</year></tvshow>`)
	writeCLIFile(t, filepath.Join(season, "Old.nfo"), `<episodedetails><season>1</season><episode>2</episode></episodedetails>`)
	mediaPath := writeCLIFile(t, filepath.Join(season, "Old.mkv"), "episode")
	configPath := writeModeConfig(t, map[string]any{
		"name": "tv", "kind": "tv", "roots": []string{root},
		"media_extensions": []string{".mkv"},
		"templates":        map[string]any{"folder": "${tvshow.title}.${tvshow.year}", "season": `S${season, "%02d"}`, "file": "${tvshow.title}"},
	})
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--config", configPath, "--season", mediaPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("season-only code = %d, stderr = %q", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(root, "S01", "Old.mkv")); err != nil {
		t.Errorf("season folder was not renamed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Show.2020")); !os.IsNotExist(err) {
		t.Error("season-only operation renamed the title folder")
	}
}

func writeModeConfig(t *testing.T, category map[string]any) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"probe":      map[string]any{"refresh": config.RefreshNever, "command": []string{}, "workers": 1},
		"categories": []any{category},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeCLIFile(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func directCLIFixture(t *testing.T) (root, configPath, mediaPath, nfoPath string) {
	t.Helper()
	root = t.TempDir()
	nfoPath = filepath.Join(root, "Old.nfo")
	mediaPath = filepath.Join(root, "Old.mkv")
	if err := os.WriteFile(nfoPath, []byte(`<movie><title>New</title></movie>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mediaPath, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	document := map[string]any{
		"companion_suffixes": []string{},
		"probe":              map[string]any{"refresh": config.RefreshNever, "command": []string{}},
		"categories": []any{map[string]any{
			"name": "movies", "kind": config.KindMovie, "roots": []string{root}, "media_extensions": []string{".mkv"},
			"templates": map[string]any{"folder": "", "season": "", "file": "${movie.title}"},
		}},
	}
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	configPath = filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return root, configPath, mediaPath, nfoPath
}

func readCLIFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
