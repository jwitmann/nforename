package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rename-tool/internal/config"
)

func TestRunBatchNoActionWithEmptyConfig(t *testing.T) {
	t.Parallel()

	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--batch", "--config", configPath, t.TempDir()}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "no actions") {
		t.Fatalf("batch code = %d, stdout = %q, stderr = %q", code, stdout.String(), stderr.String())
	}
}

func TestRunRejectsMissingConfig(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(t.TempDir(), "missing.json")
	for _, args := range [][]string{
		{"--config", missing, "--file", "input"},
		{"--batch", "--config", missing, t.TempDir()},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("run(%v) code = %d, want 2; stderr = %q", args, code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "config") {
			t.Errorf("run(%v) stderr = %q, want config diagnostic", args, stderr.String())
		}
	}
}

func TestRunBatchFileSelectionAppliesConfiguredRoot(t *testing.T) {
	t.Parallel()

	root, configPath, _, _ := directCLIFixture(t)
	var stdout, stderr bytes.Buffer
	code := run([]string{"--batch", "--config", configPath, "--file", root}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("batch code = %d, stderr = %q", code, stderr.String())
	}
	for _, name := range []string{"New.mkv", "New.nfo"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
}

func TestRunBatchDryRunAndOperationOverrideWriteNothing(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name string
		args func(configPath, root string) []string
	}{
		{
			name: "dry run file",
			args: func(configPath, root string) []string {
				return []string{"--batch", "--dry-run", "--config", configPath, "--file", root}
			},
		},
		{
			name: "blank folder override",
			args: func(configPath, root string) []string {
				return []string{"--batch", "--config", configPath, "--folder", root}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			root, configPath, mediaPath, nfoPath := directCLIFixture(t)
			beforeNFO := readCLIFile(t, nfoPath)
			beforeMedia := readCLIFile(t, mediaPath)
			var stdout, stderr bytes.Buffer
			if code := run(test.args(configPath, root), &stdout, &stderr); code != 0 {
				t.Fatalf("batch code = %d, stderr = %q", code, stderr.String())
			}
			if got := readCLIFile(t, nfoPath); got != beforeNFO {
				t.Error("NFO changed")
			}
			if got := readCLIFile(t, mediaPath); got != beforeMedia {
				t.Error("media changed")
			}
			if _, err := os.Stat(filepath.Join(root, "New.mkv")); !os.IsNotExist(err) {
				t.Error("media was renamed")
			}
			if test.name == "dry run file" && !strings.Contains(stdout.String(), "would rename") {
				t.Errorf("dry-run output = %q", stdout.String())
			}
		})
	}
}

func TestRunBatchItemErrorReturnsOneButAppliesValidUnits(t *testing.T) {
	t.Parallel()

	root, configPath, _, _ := directCLIFixture(t)
	ambiguous := filepath.Join(root, "Ambiguous")
	if err := os.Mkdir(ambiguous, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"movie.nfo": `<movie><title>Ambiguous</title></movie>`, "a.mkv": "a", "b.mkv": "b"} {
		if err := os.WriteFile(filepath.Join(ambiguous, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--batch", "--config", configPath, "--file", root}, &stdout, &stderr); code != 1 {
		t.Fatalf("batch code = %d, want 1; stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "error") {
		t.Errorf("stderr = %q, want item error", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(root, "New.mkv")); err != nil {
		t.Errorf("independent valid unit did not apply: %v", err)
	}
}

func TestRunBatchDryRunMatchesCompleteApplyPlanWithoutMutations(t *testing.T) {
	t.Parallel()

	dryRoot, dryConfig := complexBatchCLIFixture(t)
	applyRoot, applyConfig := complexBatchCLIFixture(t)
	dryPaths := []string{
		filepath.Join(dryRoot, "OldShow", "tvshow.nfo"),
		filepath.Join(dryRoot, "OldShow", "Season 1", "Old.nfo"),
		filepath.Join(dryRoot, "OldShow", "Season 1", "Old.mkv"),
		filepath.Join(dryRoot, "OldShow", "Season 1", "Old.en.srt"),
	}
	before := make(map[string]string, len(dryPaths))
	for _, path := range dryPaths {
		before[path] = readCLIFile(t, path)
	}
	var dryOut, dryErr bytes.Buffer
	if code := run([]string{"--batch", "--dry-run", "--config", dryConfig, dryRoot}, &dryOut, &dryErr); code != 0 {
		t.Fatalf("dry-run code = %d, stderr = %q", code, dryErr.String())
	}
	var applyOut, applyErr bytes.Buffer
	if code := run([]string{"--batch", "--config", applyConfig, applyRoot}, &applyOut, &applyErr); code != 0 {
		t.Fatalf("apply code = %d, stderr = %q", code, applyErr.String())
	}
	dryOperations := normalizedOperations(dryOut.String(), dryRoot)
	applyOperations := normalizedOperations(applyOut.String(), applyRoot)
	if len(dryOperations) != 6 || strings.Join(dryOperations, "\n") != strings.Join(applyOperations, "\n") {
		t.Fatalf("dry/apply operations differ\ndry: %q\napply: %q", dryOperations, applyOperations)
	}
	if !strings.Contains(dryOperations[0], "NFO") || !strings.Contains(dryOperations[4], "Season 1") || !strings.Contains(dryOperations[5], "OldShow") {
		t.Errorf("dry-run omitted update/season/title operations: %q", dryOperations)
	}
	for path, want := range before {
		if got := readCLIFile(t, path); got != want {
			t.Errorf("dry-run changed %s", path)
		}
	}
	for _, path := range []string{filepath.Join(dryRoot, "Show.2020"), filepath.Join(dryRoot, "OldShow", "S01")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("dry-run created rename target %s", path)
		}
	}
	entries, err := os.ReadDir(dryRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "OldShow" {
		t.Errorf("dry-run root entries changed: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(applyRoot, "Show.2020", "S01", "Show.2020.S01.E02.2160.mkv")); err != nil {
		t.Errorf("equivalent apply did not produce expected media: %v", err)
	}
}

func normalizedOperations(output, root string) []string {
	var operations []string
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, prefix := range []string{"would update NFO", "updated NFO"} {
			line = strings.TrimPrefix(line, prefix)
			if line != strings.TrimSpace(line) {
				line = "NFO " + strings.TrimSpace(line)
				break
			}
		}
		for _, prefix := range []string{"would rename", "renamed"} {
			if strings.HasPrefix(line, prefix) {
				line = "RENAME" + strings.TrimPrefix(line, prefix)
				break
			}
		}
		line = strings.ReplaceAll(line, root, "$ROOT")
		operations = append(operations, line)
	}
	return operations
}

func complexBatchCLIFixture(t *testing.T) (root, configPath string) {
	t.Helper()
	root = t.TempDir()
	season := filepath.Join(root, "OldShow", "Season 1")
	if err := os.MkdirAll(season, 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(root, "OldShow", "tvshow.nfo"): `<tvshow><title>Show</title><year>2020</year></tvshow>`,
		filepath.Join(season, "Old.nfo"):             `<episodedetails><season>1</season><episode>2</episode></episodedetails>`,
		filepath.Join(season, "Old.mkv"):             "media",
		filepath.Join(season, "Old.en.srt"):          "subtitle",
	}
	for path, body := range files {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	document := map[string]any{
		"companion_suffixes": []string{".srt"},
		"probe": map[string]any{
			"refresh": config.RefreshMissing,
			"command": []string{os.Args[0], "-test.run=^TestBatchProbeHelper$", "--", "batch-probe"},
		},
		"categories": []any{map[string]any{
			"name": "shows", "kind": config.KindShow, "roots": []string{root}, "media_extensions": []string{".mkv"},
			"templates": map[string]any{
				"folder": "${tvshow.title}.${tvshow.year}", "season": "S${season, \"%02d\"}",
				"file": "${folder}.S${season, \"%02d\"}.E${episode, \"%02d\"}.${video.height}",
			},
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
	return root, configPath
}

func TestBatchProbeHelper(t *testing.T) {
	for i, argument := range os.Args {
		if argument == "--" && i+1 < len(os.Args) && os.Args[i+1] == "batch-probe" {
			if err := json.NewEncoder(os.Stdout).Encode(map[string]any{
				"streams": []any{map[string]any{"codec_type": "video", "height": 2160}},
			}); err != nil {
				os.Exit(8)
			}
			os.Exit(0)
		}
	}
}

func TestRunBatchExplicitFalseOperationsDoNotUseDefaults(t *testing.T) {
	t.Parallel()

	root, configPath, mediaPath, nfoPath := directCLIFixture(t)
	beforeMedia := readCLIFile(t, mediaPath)
	beforeNFO := readCLIFile(t, nfoPath)
	var stdout, stderr bytes.Buffer
	code := run([]string{"--batch", "--config", configPath, "--folder=false", "--season=false", "--file=false", root}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("batch code = %d, stderr = %q", code, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "no actions" {
		t.Errorf("stdout = %q, want no actions for explicit false operations", stdout.String())
	}
	if got := readCLIFile(t, mediaPath); got != beforeMedia {
		t.Error("explicit false operations renamed media via config defaults")
	}
	if got := readCLIFile(t, nfoPath); got != beforeNFO {
		t.Error("explicit false operations updated NFO via config defaults")
	}
}

func TestRunBatchPlanFailureExitsOneLikeDirect(t *testing.T) {
	t.Parallel()

	_, configPath, _, _ := directCLIFixture(t)
	var stdout, stderr bytes.Buffer
	missing := filepath.Join(t.TempDir(), "missing")
	if code := run([]string{"--batch", "--config", configPath, missing}, &stdout, &stderr); code != 1 {
		t.Fatalf("missing batch root code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "batch root") {
		t.Errorf("stderr = %q, want batch root diagnostic", stderr.String())
	}
}

func TestRunHelpWorksWithOtherFlags(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"--help"},
		{"-h"},
		{"--dry-run", "--help"},
		{"--batch", "--help"},
		{"--batch", "--folder", "--help"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Errorf("run(%v) code = %d, want 0; stderr = %q", args, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "--batch") || !strings.Contains(stdout.String(), "--file") || !strings.Contains(stdout.String(), "<path>") {
			t.Errorf("run(%v) stdout = %q, want help text", args, stdout.String())
		}
		if stderr.Len() != 0 {
			t.Errorf("run(%v) stderr = %q, want empty", args, stderr.String())
		}
	}
}
