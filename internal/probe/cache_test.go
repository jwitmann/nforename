package probe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rename-tool/internal/config"
	"rename-tool/internal/nfo"
	"rename-tool/renamer"
)

type proberFunc func(context.Context, string) (renamer.ProbeResult, error)

func (f proberFunc) Probe(ctx context.Context, mediaPath string) (renamer.ProbeResult, error) {
	return f(ctx, mediaPath)
}

func TestCacheMissingTrustsExistingPartialStreamDetails(t *testing.T) {
	t.Parallel()

	path, mediaPath, _ := writeProbeFixture(t, `<movie><fileinfo><streamdetails><video><height>1</height></video></streamdetails></fileinfo></movie>`)
	doc, err := nfo.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	cache := Cache{Prober: proberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		calls++
		return renamer.ProbeResult{}, errors.New("must not probe")
	})}
	before := readFixture(t, path)
	result, err := cache.Update(context.Background(), doc, mediaPath, config.RefreshMissing)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if calls != 0 || result != (RefreshResult{}) {
		t.Errorf("calls = %d, result = %+v, want trusted no-op", calls, result)
	}
	if got := readFixture(t, path); got != before {
		t.Error("trusted existing NFO changed")
	}
}

func TestCacheMissingProbesPlansPendingUpdateWithoutWriting(t *testing.T) {
	t.Parallel()

	path, mediaPath, _ := writeProbeFixture(t, `<?xml version="1.0"?><movie><!-- keep --><title>Example</title><fileinfo><custom attr="keep">value</custom></fileinfo><uniqueid type="synthetic">7</uniqueid></movie>`)
	doc, err := nfo.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cache := Cache{Prober: proberFunc(func(_ context.Context, gotPath string) (renamer.ProbeResult, error) {
		if gotPath != mediaPath {
			t.Errorf("media path = %q, want %q", gotPath, mediaPath)
		}
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", CodecName: "hevc", Height: 1080}}}, nil
	})}
	before := readFixture(t, path)
	result, err := cache.Update(context.Background(), doc, mediaPath, config.RefreshMissing)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if result != (RefreshResult{Probed: true, Changed: true, Pending: true}) {
		t.Errorf("result = %+v", result)
	}
	if got := readFixture(t, path); got != before {
		t.Error("planning wrote NFO bytes")
	}
	updated := string(doc.Bytes())
	for _, want := range []string{"<!-- keep -->", `<custom attr="keep">value</custom>`, `<uniqueid type="synthetic">7</uniqueid>`, `<codec>HEVC</codec>`, `<height>1080</height>`} {
		if !strings.Contains(updated, want) {
			t.Errorf("pending synthetic NFO does not contain %q", want)
		}
	}
}

func TestCacheAlwaysReplacesStreamsAndPreservesStereoMode(t *testing.T) {
	t.Parallel()

	path, mediaPath, _ := writeProbeFixture(t, `<episodedetails><fileinfo><streamdetails><video><codec>OLD</codec><stereomode>mono</stereomode></video><audio><codec>OLD</codec></audio></streamdetails></fileinfo></episodedetails>`)
	doc, err := nfo.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cache := Cache{Prober: proberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{
			{CodecType: "video", CodecName: "av1"},
			{CodecType: "audio", CodecName: "opus", Channels: 2},
		}}, nil
	})}
	before := readFixture(t, path)
	result, err := cache.Update(context.Background(), doc, mediaPath, config.RefreshAlways)
	if err != nil {
		t.Fatal(err)
	}
	if result != (RefreshResult{Probed: true, Changed: true, Pending: true}) {
		t.Errorf("result = %+v", result)
	}
	if got := readFixture(t, path); got != before {
		t.Error("planning wrote NFO bytes")
	}
	updated := string(doc.Bytes())
	for _, want := range []string{`<codec>AV1</codec>`, `<stereomode>mono</stereomode>`, `<codec>OPUS</codec>`} {
		if !strings.Contains(updated, want) {
			t.Errorf("pending synthetic NFO does not contain %q", want)
		}
	}
	if strings.Contains(updated, ">OLD<") {
		t.Error("always refresh retained replaced stream values")
	}
}

func TestCacheNeverDoesNotProbeOrWrite(t *testing.T) {
	t.Parallel()

	path, mediaPath, _ := writeProbeFixture(t, `<movie><title>Example</title></movie>`)
	doc, err := nfo.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cache := Cache{Prober: proberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		t.Fatal("never policy executed prober")
		return renamer.ProbeResult{}, nil
	})}
	before := readFixture(t, path)
	result, err := cache.Update(context.Background(), doc, mediaPath, config.RefreshNever)
	if err != nil {
		t.Fatal(err)
	}
	if result != (RefreshResult{}) {
		t.Errorf("result = %+v, want no-op", result)
	}
	if got := readFixture(t, path); got != before {
		t.Error("never policy changed NFO")
	}
}

func TestCachePlanProbesWithoutFilesystemMutation(t *testing.T) {
	t.Parallel()

	path, mediaPath, directory := writeProbeFixture(t, `<movie><!-- keep --><fileinfo><custom>keep</custom></fileinfo></movie>`)
	doc, err := nfo.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before := readFixture(t, path)
	beforeInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	cache := Cache{Prober: proberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", CodecName: "hevc"}}}, nil
	})}
	result, err := cache.Update(context.Background(), doc, mediaPath, config.RefreshMissing)
	if err != nil {
		t.Fatalf("Update planning: %v", err)
	}
	if result != (RefreshResult{Probed: true, Changed: true, Pending: true}) {
		t.Errorf("result = %+v, want pending update", result)
	}
	if !strings.Contains(string(doc.Bytes()), `<codec>HEVC</codec>`) {
		t.Error("planning did not construct the pending in-memory update")
	}
	if got := readFixture(t, path); got != before {
		t.Error("planning changed NFO bytes")
	}
	afterInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if afterInfo.Mode() != beforeInfo.Mode() || !afterInfo.ModTime().Equal(beforeInfo.ModTime()) {
		t.Errorf("planning changed NFO metadata: before %v/%v, after %v/%v", beforeInfo.Mode(), beforeInfo.ModTime(), afterInfo.Mode(), afterInfo.ModTime())
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("planning directory has %d entries, want only synthetic NFO and media", len(entries))
	}
}

func TestCacheConcurrentUpdatesProbeInParallelAndSerializeDocumentChanges(t *testing.T) {
	t.Parallel()

	path, mediaPath, _ := writeProbeFixture(t, `<movie><fileinfo/></movie>`)
	doc, err := nfo.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	cache := Cache{Prober: proberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		started <- struct{}{}
		<-release
		return renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", CodecName: "hevc"}}}, nil
	})}
	type outcome struct {
		result RefreshResult
		err    error
	}
	outcomes := make(chan outcome, 2)
	for i := 0; i < 2; i++ {
		go func() {
			result, err := cache.Update(context.Background(), doc, mediaPath, config.RefreshMissing)
			outcomes <- outcome{result: result, err: err}
		}()
	}
	waitForProbeStart(t, started)
	waitForProbeStart(t, started)
	close(release)
	changed := 0
	for i := 0; i < 2; i++ {
		select {
		case got := <-outcomes:
			if got.err != nil {
				t.Errorf("concurrent Update: %v", got.err)
			}
			if !got.result.Probed {
				t.Error("concurrent update did not report its probe")
			}
			if got.result.Changed {
				changed++
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for concurrent cache update")
		}
	}
	if changed != 1 {
		t.Errorf("changed results = %d, want one update and one post-probe no-op", changed)
	}
	if saved := readFixture(t, path); saved != `<movie><fileinfo/></movie>` {
		t.Error("concurrent planning wrote NFO bytes")
	}
	updated := string(doc.Bytes())
	if !strings.Contains(updated, `<codec>HEVC</codec>`) || strings.Count(updated, "<streamdetails>") != 1 {
		t.Error("concurrent planning did not produce exactly one pending streamdetails collection")
	}
}

func TestCacheProbeFailureDoesNotMutateDocumentOrFile(t *testing.T) {
	t.Parallel()

	path, mediaPath, _ := writeProbeFixture(t, `<movie><fileinfo/></movie>`)
	doc, err := nfo.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	beforeFile := readFixture(t, path)
	beforeDocument := string(doc.Bytes())
	cache := Cache{Prober: proberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{}, errors.New("synthetic probe failure")
	})}
	if _, err := cache.Update(context.Background(), doc, mediaPath, config.RefreshAlways); err == nil || !strings.Contains(err.Error(), "synthetic probe failure") {
		t.Fatalf("Update error = %v", err)
	}
	if got := string(doc.Bytes()); got != beforeDocument {
		t.Error("failed probe mutated in-memory document")
	}
	if got := readFixture(t, path); got != beforeFile {
		t.Error("failed probe changed NFO file")
	}
}

func TestCacheRejectsInvalidPolicyAndUnavailableProber(t *testing.T) {
	t.Parallel()

	for _, policy := range []string{"sometimes", config.RefreshMissing, config.RefreshAlways} {
		t.Run(policy, func(t *testing.T) {
			path, mediaPath, _ := writeProbeFixture(t, `<movie/>`)
			doc, err := nfo.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			before := readFixture(t, path)
			cache := Cache{}
			if _, err := cache.Update(context.Background(), doc, mediaPath, policy); err == nil {
				t.Fatalf("Update policy %q succeeded without required valid prober", policy)
			}
			if got := readFixture(t, path); got != before {
				t.Error("rejected update changed NFO")
			}
		})
	}
}

func writeProbeFixture(t *testing.T, body string) (nfoPath, mediaPath, directory string) {
	t.Helper()
	directory = t.TempDir()
	nfoPath = filepath.Join(directory, "movie.nfo")
	mediaPath = filepath.Join(directory, "movie.mkv")
	if err := os.WriteFile(nfoPath, []byte(body), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mediaPath, []byte("synthetic media"), 0o600); err != nil {
		t.Fatal(err)
	}
	return nfoPath, mediaPath, directory
}

func readFixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
