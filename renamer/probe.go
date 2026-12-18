package renamer

import "context"

// Prober supplies media stream information for one media path. Implementations
// must honor context cancellation and must not modify the media or its NFO.
type Prober interface {
	Probe(ctx context.Context, mediaPath string) (ProbeResult, error)
}

// ProbeResult is the ffprobe-compatible information needed for Kodi
// streamdetails. Persisted numeric values use explicit int64 types.
type ProbeResult struct {
	Streams []ProbeStream `json:"streams"`
	Format  ProbeFormat   `json:"format"`
}

// ProbeFormat contains container-level fallback information.
type ProbeFormat struct {
	Duration string `json:"duration"`
}

// ProbeStream contains the supported ffprobe stream fields. Unknown ffprobe
// fields are intentionally ignored by the JSON adapter.
type ProbeStream struct {
	CodecName          string            `json:"codec_name"`
	CodecType          string            `json:"codec_type"`
	Width              int64             `json:"width"`
	Height             int64             `json:"height"`
	SampleAspectRatio  string            `json:"sample_aspect_ratio"`
	DisplayAspectRatio string            `json:"display_aspect_ratio"`
	Duration           string            `json:"duration"`
	Channels           int64             `json:"channels"`
	Tags               map[string]string `json:"tags"`
	Disposition        ProbeDisposition  `json:"disposition"`
}

// ProbeDisposition identifies video streams that are attached pictures rather
// than primary video content.
type ProbeDisposition struct {
	AttachedPic int64 `json:"attached_pic"`
}
