package batch

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rename-tool/internal/config"
	"rename-tool/internal/probe"
	"rename-tool/renamer"
)

func TestMusicVideoBatchRejectsWrongNFORoot(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<movie><title>Wrong</title></movie>`)
	writeBatchFile(t, library, "Old.mkv", "media")
	cfg := batchConfig(library, config.KindMusicVideo, "", "", `${musicvideo.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 1 || len(plan.UnitPlan.Core.Operations) != 0 {
		t.Errorf("diagnostics/operations = %+v/%+v, want wrong-root isolation", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
}

func TestMusicVideoBatchAllowsMultipleFilesInOneFolder(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	for _, item := range []struct{ stem, title string }{{"OldA", "First"}, {"OldB", "Second"}} {
		writeBatchFile(t, library, item.stem+".nfo", `<musicvideo><title>`+item.title+`</title></musicvideo>`)
		writeBatchFile(t, library, item.stem+".mkv", item.title)
	}
	cfg := batchConfig(library, config.KindMusicVideo, "", "", `${musicvideo.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Diagnostics) != 0 || len(plan.UnitPlan.Core.Operations) != 4 {
		t.Fatalf("diagnostics/operations = %+v/%+v, want two MV pairs", plan.Diagnostics, plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ stem, output string }{{"OldA", "First"}, {"OldB", "Second"}} {
		if got := readBatchFile(t, filepath.Join(library, item.output+".mkv")); got != item.output {
			t.Errorf("%s.mkv content = %q, want %q", item.output, got, item.output)
		}
	}
	for _, name := range []string{"First.nfo", "Second.nfo"} {
		if _, err := os.Stat(filepath.Join(library, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
}

func TestMusicVideoBatchUsesExactSidecarsAndCategoryExtensions(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	nested := filepath.Join(library, "release")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, library, "A.nfo", `<musicvideo><artist>Artist A</artist><title>First</title><year>1990</year></musicvideo>`)
	writeBatchFile(t, library, "A.flv", "A")
	writeBatchFile(t, nested, "B.nfo", `<musicvideo><artist>Artist B</artist><title>Second</title><year>2000</year></musicvideo>`)
	writeBatchFile(t, nested, "B.mkv", "B")
	writeBatchFile(t, nested, "B.en.srt", "B subtitle")
	fallback := filepath.Join(library, "Fallback")
	if err := os.Mkdir(fallback, 0o700); err != nil {
		t.Fatal(err)
	}
	writeBatchFile(t, fallback, "movie.nfo", `<musicvideo><artist>Fallback</artist><title>Ignored</title><year>2002</year></musicvideo>`)
	writeBatchFile(t, fallback, "Fallback.nfo", `<musicvideo><artist>Fallback</artist><title>Ignored</title><year>2002</year></musicvideo>`)
	fallbackMedia := writeBatchFile(t, fallback, "Song.mkv", "fallback ignored")
	writeBatchFile(t, nested, "C.nfo", `<musicvideo><artist>Ignored</artist><title>Ignored</title><year>2001</year></musicvideo>`)
	ignored := writeBatchFile(t, nested, "C.mp4", "ignored")
	writeBatchFile(t, library, "Missing.mkv", "missing")
	cfg := batchConfig(library, config.KindMusicVideo, "", "", `${musicvideo.artist[0]}.${musicvideo.title}.${musicvideo.year}`)
	cfg.Categories[0].MediaExtensions = []string{".flv", ".mkv"}
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), "", Selection{Folder: true, Season: true, File: true})
	if err != nil {
		t.Fatalf("Plan music videos: %v", err)
	}
	if len(plan.Diagnostics) != 2 {
		t.Errorf("diagnostics = %+v, want missing-NFO and no-container-fallback skips", plan.Diagnostics)
	}
	if len(plan.UnitPlan.Core.Operations) != 5 {
		t.Errorf("operations = %+v, want two media/NFO pairs, one companion, and no folders", plan.UnitPlan.Core.Operations)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(library, "Artist A.First.1990.flv"),
		filepath.Join(library, "Artist A.First.1990.nfo"),
		filepath.Join(nested, "Artist B.Second.2000.mkv"),
		filepath.Join(nested, "Artist B.Second.2000.nfo"),
		filepath.Join(nested, "Artist B.Second.2000.en.srt"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected %s: %v", path, err)
		}
	}
	if got := readBatchFile(t, ignored); got != "ignored" {
		t.Error("category-disallowed MV was processed")
	}
	if got := readBatchFile(t, fallbackMedia); got != "fallback ignored" {
		t.Error("MV media used a container/folder NFO fallback")
	}
}

type batchProberFunc func(context.Context, string) (renamer.ProbeResult, error)

func (f batchProberFunc) Probe(ctx context.Context, mediaPath string) (renamer.ProbeResult, error) {
	return f(ctx, mediaPath)
}

func TestMusicVideoBatchProbeAndCompanionRoundTrip(t *testing.T) {
	t.Parallel()

	library := t.TempDir()
	writeBatchFile(t, library, "Old.nfo", `<musicvideo><!-- keep --><title>Song</title></musicvideo>`)
	writeBatchFile(t, library, "Old.mkv", "media")
	writeBatchFile(t, library, "Old.en.srt", "subtitle")
	cfg := batchConfig(library, config.KindMusicVideo, "", "", `${musicvideo.title}.${video.height}`)
	cfg.Probe.Refresh = config.RefreshMissing
	cache := &probe.Cache{Prober: batchProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 720}}}, nil
	})}
	planner := Planner{Config: cfg, Cache: cache}
	plan, err := planner.Plan(context.Background(), "", Selection{File: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.UnitPlan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Song.720.mkv", "Song.720.nfo", "Song.720.en.srt"} {
		if _, err := os.Stat(filepath.Join(library, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
	data := readBatchFile(t, filepath.Join(library, "Song.720.nfo"))
	for _, want := range []string{"<musicvideo>", "<!-- keep -->", "<title>Song</title>", "<height>720</height>"} {
		if !strings.Contains(data, want) {
			t.Errorf("updated batch musicvideo NFO lacks %q", want)
		}
	}
}
