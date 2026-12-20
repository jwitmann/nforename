package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMultiMovieFixture(t *testing.T) (root, configPath, firstMedia, secondMedia string) {
	t.Helper()
	root = t.TempDir()
	firstDir := filepath.Join(root, "First")
	secondDir := filepath.Join(root, "Second")
	for _, directory := range []string{firstDir, secondDir} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeCLIFile(t, filepath.Join(firstDir, "Old.nfo"), `<movie><title>Alpha</title></movie>`)
	firstMedia = writeCLIFile(t, filepath.Join(firstDir, "Old.mkv"), "alpha")
	writeCLIFile(t, filepath.Join(secondDir, "Old.nfo"), `<movie><title>Beta</title></movie>`)
	secondMedia = writeCLIFile(t, filepath.Join(secondDir, "Old.mkv"), "beta")
	configPath = writeModeConfig(t, map[string]any{
		"name": "movies", "kind": "movie", "roots": []string{root},
		"media_extensions": []string{".mkv"},
		"templates":        map[string]any{"folder": "", "season": "", "file": "${movie.title}"},
	})
	return root, configPath, firstMedia, secondMedia
}

func TestRunMultiTargetDryRunAndApply(t *testing.T) {
	t.Parallel()

	t.Run("dry run writes nothing and prints first-seen order", func(t *testing.T) {
		root, configPath, firstMedia, secondMedia := writeMultiMovieFixture(t)
		firstNFO := filepath.Join(filepath.Dir(firstMedia), "Old.nfo")
		secondNFO := filepath.Join(filepath.Dir(secondMedia), "Old.nfo")
		beforeNFO := readCLIFile(t, firstNFO)
		beforeSecondNFO := readCLIFile(t, secondNFO)
		firstEntries, err := os.ReadDir(filepath.Dir(firstMedia))
		if err != nil {
			t.Fatal(err)
		}
		secondEntries, err := os.ReadDir(filepath.Dir(secondMedia))
		if err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		code := run([]string{"--config", configPath, "--dry-run", "--file", secondMedia, firstMedia}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("dry-run code = %d, stderr = %q", code, stderr.String())
		}
		output := stdout.String()
		if !strings.Contains(output, "would rename") || !strings.Contains(output, "Beta.mkv") || !strings.Contains(output, "Alpha.mkv") {
			t.Fatalf("dry-run output = %q, want both targets with preview wording", output)
		}
		if strings.Index(output, "Beta.mkv") > strings.Index(output, "Alpha.mkv") {
			t.Errorf("dry-run output order does not follow first-seen inputs: %q", output)
		}
		if got := readCLIFile(t, firstNFO); got != beforeNFO {
			t.Error("dry-run changed first NFO")
		}
		if got := readCLIFile(t, secondNFO); got != beforeSecondNFO {
			t.Error("dry-run changed second NFO")
		}
		for _, path := range []string{
			firstMedia,
			secondMedia,
			filepath.Join(root, "First", "Alpha.mkv"),
			filepath.Join(root, "Second", "Beta.mkv"),
		} {
			if path == firstMedia || path == secondMedia {
				if _, err := os.Stat(path); err != nil {
					t.Errorf("dry-run removed %s: %v", path, err)
				}
				continue
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("dry-run created rename target %s", path)
			}
		}
		for name, after := range map[string][]os.DirEntry{
			filepath.Dir(firstMedia):  firstEntries,
			filepath.Dir(secondMedia): secondEntries,
		} {
			got, err := os.ReadDir(name)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(after) {
				t.Errorf("dry-run changed directory entries in %s: %v -> %v", name, after, got)
			}
		}
	})

	t.Run("apply renames both targets", func(t *testing.T) {
		root, configPath, firstMedia, secondMedia := writeMultiMovieFixture(t)
		var stdout, stderr bytes.Buffer
		code := run([]string{"--config", configPath, "--file", firstMedia, secondMedia}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("apply code = %d, stderr = %q", code, stderr.String())
		}
		for _, path := range []string{
			filepath.Join(root, "First", "Alpha.mkv"),
			filepath.Join(root, "First", "Alpha.nfo"),
			filepath.Join(root, "Second", "Beta.mkv"),
			filepath.Join(root, "Second", "Beta.nfo"),
		} {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("expected %s: %v", path, err)
			}
		}
	})
}

func TestRunMultiTargetIsolatesErrorAndAppliesValid(t *testing.T) {
	t.Parallel()

	root, configPath, validMedia, _ := writeMultiMovieFixture(t)
	missing := filepath.Join(root, "First", "Missing.mkv")
	var stdout, stderr bytes.Buffer
	code := run([]string{"--config", configPath, "--file", missing, validMedia}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("mixed validity code = %d, want 1; stderr = %q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "error") || !strings.Contains(stderr.String(), missing) {
		t.Errorf("stderr = %q, want missing-target error diagnostic", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(root, "First", "Alpha.mkv")); err != nil {
		t.Errorf("valid target did not apply: %v", err)
	}
}

func TestRunMultiRootBatchAndMixedInputRejection(t *testing.T) {
	t.Parallel()

	t.Run("multiple directories infer batch", func(t *testing.T) {
		root, configPath, _, _ := writeMultiMovieFixture(t)
		firstDir := filepath.Join(root, "First")
		secondDir := filepath.Join(root, "Second")
		var stdout, stderr bytes.Buffer
		code := run([]string{"--config", configPath, "--file", firstDir, secondDir}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("multi-root batch code = %d, stderr = %q", code, stderr.String())
		}
		for _, path := range []string{
			filepath.Join(firstDir, "Alpha.mkv"),
			filepath.Join(secondDir, "Beta.mkv"),
		} {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("expected %s: %v", path, err)
			}
		}
	})

	t.Run("explicit batch with multiple dirs works", func(t *testing.T) {
		root, configPath, _, _ := writeMultiMovieFixture(t)
		firstDir := filepath.Join(root, "First")
		secondDir := filepath.Join(root, "Second")
		var stdout, stderr bytes.Buffer
		code := run([]string{"--batch", "--config", configPath, "--file", firstDir, secondDir}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("explicit batch code = %d, stderr = %q", code, stderr.String())
		}
		for _, path := range []string{
			filepath.Join(firstDir, "Alpha.mkv"),
			filepath.Join(secondDir, "Beta.mkv"),
		} {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("expected %s after explicit multi-root batch: %v", path, err)
			}
		}
	})

	t.Run("no operation flags use batch defaults for target list", func(t *testing.T) {
		root, configPath, firstMedia, secondMedia := writeMultiMovieFixture(t)
		var stdout, stderr bytes.Buffer
		code := run([]string{"--config", configPath, firstMedia, secondMedia}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("default multi-target code = %d, stderr = %q", code, stderr.String())
		}
		for _, path := range []string{
			filepath.Join(root, "First", "Alpha.mkv"),
			filepath.Join(root, "Second", "Beta.mkv"),
		} {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("expected %s via configured batch defaults: %v", path, err)
			}
		}
	})

	t.Run("mixed directory and file is usage error", func(t *testing.T) {
		root, configPath, mediaPath, _ := writeMultiMovieFixture(t)
		var stdout, stderr bytes.Buffer
		code := run([]string{"--config", configPath, "--file", filepath.Join(root, "First"), mediaPath}, &stdout, &stderr)
		if code != 2 {
			t.Fatalf("mixed input code = %d, want 2; stderr = %q", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "mix") {
			t.Errorf("stderr = %q, want mixed-path explanation", stderr.String())
		}
	})

	t.Run("explicit batch with a file fails validation", func(t *testing.T) {
		root, configPath, mediaPath, _ := writeMultiMovieFixture(t)
		var stdout, stderr bytes.Buffer
		code := run([]string{"--batch", "--config", configPath, "--file", filepath.Join(root, "First"), mediaPath}, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("batch with file code = %d, want 1; stderr = %q", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "batch root") {
			t.Errorf("stderr = %q, want batch root diagnostic", stderr.String())
		}
	})
}
