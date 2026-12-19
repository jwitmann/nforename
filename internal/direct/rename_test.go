package direct

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenamePlanAppliesSwapWithTemporaryName(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	a := writeDirectFile(t, directory, "a.mkv", "A")
	b := writeDirectFile(t, directory, "b.mkv", "B")
	plan, err := planRenames([]fileRename{{source: a, target: b}, {source: b, target: a}})
	if err != nil {
		t.Fatalf("planRenames: %v", err)
	}
	if len(plan.steps) < 3 {
		t.Fatalf("swap has %d steps, want temporary cycle break", len(plan.steps))
	}
	if err := plan.apply(nil); err != nil {
		t.Fatalf("apply swap: %v", err)
	}
	if got := readDirectFile(t, a); got != "B" {
		t.Errorf("a contents = %q, want B", got)
	}
	if got := readDirectFile(t, b); got != "A" {
		t.Errorf("b contents = %q, want A", got)
	}
	assertOnlyDirectFiles(t, directory, "a.mkv", "b.mkv")
}

func TestRenamePlanDetectsCaseInsensitiveSwapAliases(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	a := writeDirectFile(t, directory, "a", "A")
	b := writeDirectFile(t, directory, "b", "B")
	plan, err := planRenames([]fileRename{
		{source: a, target: filepath.Join(directory, "B")},
		{source: b, target: filepath.Join(directory, "A")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.steps) < 3 {
		t.Fatalf("case-insensitive swap has %d steps, want temporary cycle break", len(plan.steps))
	}
	if err := plan.apply(nil); err != nil {
		t.Fatal(err)
	}
	if got := readDirectFile(t, filepath.Join(directory, "A")); got != "B" {
		t.Errorf("A = %q, want B", got)
	}
	if got := readDirectFile(t, filepath.Join(directory, "B")); got != "A" {
		t.Errorf("B = %q, want A", got)
	}
}

func TestRenamePlanAppliesCaseOnlyChangeThroughTemporaryName(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	source := writeDirectFile(t, directory, "movie.mkv", "media")
	target := filepath.Join(directory, "Movie.mkv")
	plan, err := planRenames([]fileRename{{source: source, target: target}})
	if err != nil {
		t.Fatalf("planRenames: %v", err)
	}
	if len(plan.steps) != 2 {
		t.Fatalf("case-only change has %d steps, want 2", len(plan.steps))
	}
	if err := plan.apply(nil); err != nil {
		t.Fatalf("apply case-only change: %v", err)
	}
	if got := readDirectFile(t, target); got != "media" {
		t.Errorf("target contents = %q", got)
	}
}

func TestRenamePlanOrdersChainWithoutTemporaryNames(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	a := writeDirectFile(t, directory, "a", "A")
	b := writeDirectFile(t, directory, "b", "B")
	c := filepath.Join(directory, "c")
	plan, err := planRenames([]fileRename{{source: a, target: b}, {source: b, target: c}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.steps) != 2 {
		t.Fatalf("chain steps = %d, want direct renames", len(plan.steps))
	}
	if err := plan.apply(nil); err != nil {
		t.Fatal(err)
	}
	if got := readDirectFile(t, b); got != "A" {
		t.Errorf("b = %q, want A", got)
	}
	if got := readDirectFile(t, c); got != "B" {
		t.Errorf("c = %q, want B", got)
	}
}

func TestPlanRenamesRejectsCollisions(t *testing.T) {
	t.Parallel()

	t.Run("existing unrelated target", func(t *testing.T) {
		directory := t.TempDir()
		source := writeDirectFile(t, directory, "source", "source")
		target := writeDirectFile(t, directory, "target", "target")
		if _, err := planRenames([]fileRename{{source: source, target: target}}); err == nil {
			t.Fatal("planRenames accepted unrelated target")
		}
		if got := readDirectFile(t, target); got != "target" {
			t.Error("collision changed target")
		}
	})
	t.Run("duplicate source", func(t *testing.T) {
		directory := t.TempDir()
		source := writeDirectFile(t, directory, "source", "source")
		_, err := planRenames([]fileRename{
			{source: source, target: filepath.Join(directory, "first")},
			{source: source, target: filepath.Join(directory, "second")},
		})
		if err == nil || !strings.Contains(err.Error(), "duplicate rename source") {
			t.Fatalf("planRenames error = %v, want duplicate source collision", err)
		}
	})
	t.Run("case insensitive duplicate targets", func(t *testing.T) {
		directory := t.TempDir()
		first := writeDirectFile(t, directory, "first", "1")
		second := writeDirectFile(t, directory, "second", "2")
		_, err := planRenames([]fileRename{
			{source: first, target: filepath.Join(directory, "Target")},
			{source: second, target: filepath.Join(directory, "target")},
		})
		if err == nil || !strings.Contains(err.Error(), "target") {
			t.Fatalf("planRenames error = %v, want target collision", err)
		}
	})
	t.Run("different parent", func(t *testing.T) {
		directory := t.TempDir()
		source := writeDirectFile(t, directory, "source", "source")
		if _, err := planRenames([]fileRename{{source: source, target: filepath.Join(t.TempDir(), "target")}}); err == nil {
			t.Fatal("planRenames accepted parent change")
		}
	})
}

func TestRenamePlanRejectsChangedSourceAndLateTarget(t *testing.T) {
	t.Parallel()

	t.Run("changed source", func(t *testing.T) {
		directory := t.TempDir()
		source := writeDirectFile(t, directory, "source", "before")
		target := filepath.Join(directory, "target")
		plan, err := planRenames([]fileRename{{source: source, target: target}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, []byte("after-external-edit"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := plan.apply(nil); err == nil {
			t.Fatal("apply accepted changed source")
		}
		if got := readDirectFile(t, source); got != "after-external-edit" {
			t.Error("failed apply changed source")
		}
	})
	t.Run("late target", func(t *testing.T) {
		directory := t.TempDir()
		source := writeDirectFile(t, directory, "source", "source")
		target := filepath.Join(directory, "target")
		plan, err := planRenames([]fileRename{{source: source, target: target}})
		if err != nil {
			t.Fatal(err)
		}
		writeDirectFile(t, directory, "target", "do-not-overwrite")
		if err := plan.apply(nil); err == nil {
			t.Fatal("apply overwrote late target")
		}
		if got := readDirectFile(t, target); got != "do-not-overwrite" {
			t.Error("late target changed")
		}
	})
}

func TestPlanRenamesRejectsOverlongTargetComponent(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	source := writeDirectFile(t, directory, "source.mkv", "media")
	target := filepath.Join(directory, strings.Repeat("a", 256)+".mkv")
	if _, err := planRenames([]fileRename{{source: source, target: target}}); err == nil || !strings.Contains(err.Error(), "255") {
		t.Fatalf("planRenames error = %v, want component length error", err)
	}
}

func TestCombinePlansCapturesFreshSourceBaseline(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	source := writeDirectFile(t, directory, "source.mkv", "before")
	target := filepath.Join(directory, "target.mkv")
	unit := &Plan{fileRenames: []fileRename{{source: source, target: target}}}
	if err := os.WriteFile(source, []byte("after-finalization"), 0o600); err != nil {
		t.Fatal(err)
	}
	combined, err := CombinePlans([]*Plan{unit}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := combined.Apply(); err != nil {
		t.Fatalf("Apply rejected source changed before final plan construction: %v", err)
	}
	if got := readDirectFile(t, target); got != "after-finalization" {
		t.Fatalf("renamed content = %q, want final source state", got)
	}
}

func TestFindRenameCollisionsPreservesCallerIndexes(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	first := writeDirectFile(t, directory, "first", "1")
	second := writeDirectFile(t, directory, "second", "2")
	target := filepath.Join(directory, "target")
	collisions, err := FindRenameCollisions([]RenamePath{
		{Source: first, Target: first},
		{Source: first, Target: target},
		{Source: second, Target: target},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(collisions) != 1 || len(collisions[0].Operations) != 2 || collisions[0].Operations[0] != 1 || collisions[0].Operations[1] != 2 {
		t.Fatalf("collisions = %+v, want caller indexes [1 2]", collisions)
	}
}

func readDirectFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func assertOnlyDirectFiles(t *testing.T, directory string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(names) {
		t.Fatalf("directory has %d entries, want %d", len(entries), len(names))
	}
	for i, entry := range entries {
		if entry.Name() != names[i] {
			t.Errorf("entry %d = %q, want %q", i, entry.Name(), names[i])
		}
	}
}
