package probe

import (
	"testing"

	"rename-tool/internal/nfo"
	"rename-tool/renamer"
)

func TestStreamDetailsXMLMapsKodiFieldsAndStreamOrder(t *testing.T) {
	t.Parallel()

	result := renamer.ProbeResult{Streams: []renamer.ProbeStream{
		{CodecType: "video", CodecName: "h264", Width: 100, Height: 100, Disposition: renamer.ProbeDisposition{AttachedPic: 1}},
		{
			CodecType: "video", CodecName: "hevc", Width: 1920, Height: 1080,
			DisplayAspectRatio: "16:9", SampleAspectRatio: "1:1", Duration: "123.56",
		},
		{CodecType: "video", CodecName: "av1", Width: 999, Height: 999},
		{CodecType: "audio", CodecName: "aac", Channels: 2, Tags: map[string]string{"language": "eng"}},
		{CodecType: "audio", CodecName: "flac", Channels: 6, Tags: map[string]string{"language": "jpn"}},
		{CodecType: "subtitle", Tags: map[string]string{"language": "eng"}},
		{CodecType: "subtitle", Tags: map[string]string{"language": "deu"}},
	}}
	existing := mustNFO(t, `<streamdetails><video><stereomode>side_by_side</stereomode><codec>OLD</codec></video></streamdetails>`).Root()
	data, err := StreamDetailsXML(result, existing)
	if err != nil {
		t.Fatalf("StreamDetailsXML: %v", err)
	}
	doc := mustNFO(t, string(data))
	videos := doc.Root().ChildrenNamed("video")
	if len(videos) != 1 {
		t.Fatalf("video elements = %d, want only the primary non-attached-picture stream", len(videos))
	}
	assertElementValue(t, videos[0], "codec", "HEVC")
	assertElementValue(t, videos[0], "aspect", "1.78")
	assertElementValue(t, videos[0], "width", "1920")
	assertElementValue(t, videos[0], "height", "1080")
	assertElementValue(t, videos[0], "durationinseconds", "124")
	assertElementValue(t, videos[0], "stereomode", "side_by_side")

	audio := doc.Root().ChildrenNamed("audio")
	if len(audio) != 2 {
		t.Fatalf("audio elements = %d, want 2", len(audio))
	}
	assertElementValue(t, audio[0], "codec", "AAC")
	assertElementValue(t, audio[0], "language", "eng")
	assertElementValue(t, audio[0], "channels", "2")
	assertElementValue(t, audio[1], "codec", "FLAC")
	assertElementValue(t, audio[1], "language", "jpn")
	assertElementValue(t, audio[1], "channels", "6")

	subtitles := doc.Root().ChildrenNamed("subtitle")
	if len(subtitles) != 2 {
		t.Fatalf("subtitle elements = %d, want 2", len(subtitles))
	}
	assertElementValue(t, subtitles[0], "language", "eng")
	assertElementValue(t, subtitles[1], "language", "deu")
}

func TestStreamDetailsXMLDurationFallbackAndRounding(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name           string
		streamDuration string
		formatDuration string
		want           string
	}{
		{name: "stream duration takes precedence", streamDuration: "101.5", formatDuration: "98.5", want: "102"},
		{name: "format fallback rounds half up", formatDuration: "98.5", want: "99"},
		{name: "invalid stream uses format", streamDuration: "N/A", formatDuration: "12.49", want: "12"},
		{name: "zero remains known", streamDuration: "0.1", want: "0"},
		{name: "unavailable stays empty", streamDuration: "N/A", formatDuration: "unknown", want: ""},
		{name: "negative stays unavailable", streamDuration: "-2", want: ""},
		{name: "non finite stays unavailable", streamDuration: "NaN", want: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := renamer.ProbeResult{
				Streams: []renamer.ProbeStream{{CodecType: "video", Duration: test.streamDuration}},
				Format:  renamer.ProbeFormat{Duration: test.formatDuration},
			}
			doc := mapSingleVideo(t, result)
			assertElementValue(t, doc.Root().ChildrenNamed("video")[0], "durationinseconds", test.want)
		})
	}
}

func TestStreamDetailsXMLAspectRoundingAndFallback(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		display string
		sample  string
		width   int64
		height  int64
		want    string
	}{
		{name: "trailing zeros trimmed", display: "16:8", want: "2"},
		{name: "display aspect takes precedence", display: "4:3", sample: "1:1", width: 1920, height: 1080, want: "1.33"},
		{name: "extreme ratio remains unavailable", display: "1e308:1", want: ""},
		{name: "square pixel fallback", sample: "1:1", width: 1920, height: 1080, want: "1.78"},
		{name: "sample aspect arithmetic", sample: "16:15", width: 720, height: 576, want: "1.33"},
		{name: "missing sample defaults to square", width: 4, height: 3, want: "1.33"},
		{name: "unavailable sample defaults to square", sample: "N/A", width: 4, height: 3, want: "1.33"},
		{name: "invalid display uses fallback", display: "0:0", sample: "1:1", width: 4, height: 3, want: "1.33"},
		{name: "unavailable stays empty", display: "invalid", sample: "0:0", width: 0, height: 0, want: ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := renamer.ProbeResult{Streams: []renamer.ProbeStream{{
				CodecType: "video", DisplayAspectRatio: test.display, SampleAspectRatio: test.sample,
				Width: test.width, Height: test.height,
			}}}
			doc := mapSingleVideo(t, result)
			assertElementValue(t, doc.Root().ChildrenNamed("video")[0], "aspect", test.want)
		})
	}
}

func TestStreamDetailsXMLLeavesUnavailableValuesEmpty(t *testing.T) {
	t.Parallel()

	result := renamer.ProbeResult{Streams: []renamer.ProbeStream{
		{CodecType: "video", DisplayAspectRatio: "invalid", Duration: "invalid"},
		{CodecType: "audio"},
		{CodecType: "subtitle"},
	}}
	data, err := StreamDetailsXML(result, nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := mustNFO(t, string(data))
	video := doc.Root().ChildrenNamed("video")[0]
	for _, field := range []string{"codec", "aspect", "width", "height", "durationinseconds", "stereomode"} {
		assertElementValue(t, video, field, "")
	}
	audio := doc.Root().ChildrenNamed("audio")[0]
	for _, field := range []string{"codec", "language", "channels"} {
		assertElementValue(t, audio, field, "")
	}
	assertElementValue(t, doc.Root().ChildrenNamed("subtitle")[0], "language", "")
}

func TestStreamDetailsXMLOmitsVideoWhenOnlyAttachedPicturesExist(t *testing.T) {
	t.Parallel()

	result := renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video", Disposition: renamer.ProbeDisposition{AttachedPic: 1}}}}
	data, err := StreamDetailsXML(result, nil)
	if err != nil {
		t.Fatal(err)
	}
	doc := mustNFO(t, string(data))
	if got := len(doc.Root().ChildrenNamed("video")); got != 0 {
		t.Errorf("video elements = %d, want none", got)
	}
}

func TestStreamDetailsXMLRejectsAmbiguousExistingStereoMode(t *testing.T) {
	t.Parallel()

	existing := mustNFO(t, `<streamdetails><video><stereomode>a</stereomode><stereomode>b</stereomode></video></streamdetails>`).Root()
	result := renamer.ProbeResult{Streams: []renamer.ProbeStream{{CodecType: "video"}}}
	if _, err := StreamDetailsXML(result, existing); err == nil {
		t.Fatal("StreamDetailsXML accepted duplicate existing stereomode values")
	}
}

func mapSingleVideo(t *testing.T, result renamer.ProbeResult) *nfo.Document {
	t.Helper()
	data, err := StreamDetailsXML(result, nil)
	if err != nil {
		t.Fatalf("StreamDetailsXML: %v", err)
	}
	return mustNFO(t, string(data))
}

func mustNFO(t *testing.T, input string) *nfo.Document {
	t.Helper()
	doc, err := nfo.Parse([]byte(input))
	if err != nil {
		t.Fatalf("Parse synthetic XML: %v", err)
	}
	return doc
}

func assertElementValue(t *testing.T, parent *nfo.Element, name, want string) {
	t.Helper()
	children := parent.ChildrenNamed(name)
	if len(children) != 1 {
		t.Fatalf("%s elements = %d, want 1", name, len(children))
	}
	got, err := children[0].ScalarText()
	if err != nil {
		t.Fatalf("%s ScalarText: %v", name, err)
	}
	if got != want {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}
