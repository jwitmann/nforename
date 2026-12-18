package direct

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

func TestMusicVideoDirectPlanApplyRenamesMediaSidecarAndCompanion(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeDirectFile(t, root, "Old.nfo", `<musicvideo><artist>Artist</artist><title>Song</title><year>1999</year><fileinfo><streamdetails><video><height>1080</height><codec>HEVC</codec></video><audio><codec>AAC</codec></audio></streamdetails></fileinfo></musicvideo>`)
	writeDirectFile(t, root, "Old.mkv", "media")
	writeDirectFile(t, root, "Old.en.srt", "subtitle")
	cfg := directConfig(root, config.KindMusicVideo, "", `${musicvideo.artist[0]}.${musicvideo.title}.${musicvideo.year}.${video.height}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	plan, err := planner.Plan(context.Background(), filepath.Join(root, "Old"))
	if err != nil {
		t.Fatalf("Plan music video: %v", err)
	}
	if len(plan.Core.Operations) != 3 {
		t.Errorf("operations = %+v, want media/NFO/companion", plan.Core.Operations)
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Artist.Song.1999.1080.mkv", "Artist.Song.1999.1080.nfo", "Artist.Song.1999.1080.en.srt"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
}

func TestMusicVideoDirectRejectsWrongNFORoot(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeDirectFile(t, root, "Old.nfo", `<movie><title>Wrong</title></movie>`)
	writeDirectFile(t, root, "Old.mkv", "media")
	cfg := directConfig(root, config.KindMusicVideo, "", `${musicvideo.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	if _, err := planner.Plan(context.Background(), filepath.Join(root, "Old")); err == nil {
		t.Fatal("direct music-video planner accepted a movie NFO root")
	}
}

func TestMusicVideoDirectRejectsContainerFallback(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	fallback := filepath.Join(root, "Fallback")
	if err := os.Mkdir(fallback, 0o700); err != nil {
		t.Fatal(err)
	}
	writeDirectFile(t, fallback, "movie.nfo", `<musicvideo><title>Ignored</title></musicvideo>`)
	writeDirectFile(t, fallback, "Fallback.nfo", `<musicvideo><title>Ignored</title></musicvideo>`)
	media := writeDirectFile(t, fallback, "Song.mkv", "media")
	cfg := directConfig(root, config.KindMusicVideo, "", `${musicvideo.title}`)
	planner := Planner{Config: cfg, Cache: &probe.Cache{}}
	if _, err := planner.Plan(context.Background(), media); err == nil {
		t.Fatal("direct music-video planner used a container/folder NFO fallback")
	}
}

func TestMusicVideoProbeUpdatePreservesRootAndMetadata(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeDirectFile(t, root, "Old.nfo", `<musicvideo><!-- keep --><artist>Artist</artist><title>Song</title><year>1999</year></musicvideo>`)
	writeDirectFile(t, root, "Old.mkv", "media")
	cfg := directConfig(root, config.KindMusicVideo, "", `${musicvideo.title}.${video.height}`)
	cfg.Probe.Refresh = config.RefreshMissing
	cache := &probe.Cache{Prober: directProberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Height: 2160}}}, nil
	})}
	planner := Planner{Config: cfg, Cache: cache}
	plan, err := planner.Plan(context.Background(), filepath.Join(root, "Old"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	data := readDirectFile(t, filepath.Join(root, "Song.2160.nfo"))
	for _, want := range []string{"<musicvideo>", "<!-- keep -->", "<title>Song</title>", "<height>2160</height>"} {
		if !strings.Contains(data, want) {
			t.Errorf("updated musicvideo NFO lacks %q", want)
		}
	}
}
