package probe

import (
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"

	"rename-tool/internal/nfo"
	"rename-tool/renamer"
)

type streamDetails struct {
	XMLName   xml.Name         `xml:"streamdetails"`
	Videos    []videoDetails   `xml:"video"`
	Audio     []audioDetails   `xml:"audio"`
	Subtitles []subtitleDetail `xml:"subtitle"`
}

type videoDetails struct {
	Codec             string `xml:"codec"`
	Aspect            string `xml:"aspect"`
	Width             string `xml:"width"`
	Height            string `xml:"height"`
	DurationInSeconds string `xml:"durationinseconds"`
	StereoMode        string `xml:"stereomode"`
}

type audioDetails struct {
	Codec    string `xml:"codec"`
	Language string `xml:"language"`
	Channels string `xml:"channels"`
}

type subtitleDetail struct {
	Language string `xml:"language"`
}

// StreamDetailsXML maps ffprobe-compatible information to one Kodi
// streamdetails collection. Existing is used only to preserve the primary
// video's stereomode; all other stream values come from the current probe.
func StreamDetailsXML(result renamer.ProbeResult, existing *nfo.Element) ([]byte, error) {
	details := streamDetails{}
	for _, stream := range result.Streams {
		switch stream.CodecType {
		case "video":
			if stream.Disposition.AttachedPic != 0 || len(details.Videos) != 0 {
				continue
			}
			stereoMode, err := existingStereoMode(existing)
			if err != nil {
				return nil, err
			}
			details.Videos = append(details.Videos, videoDetails{
				Codec:             strings.ToUpper(stream.CodecName),
				Aspect:            videoAspect(stream),
				Width:             positiveInteger(stream.Width),
				Height:            positiveInteger(stream.Height),
				DurationInSeconds: roundedDuration(stream.Duration, result.Format.Duration),
				StereoMode:        stereoMode,
			})
		case "audio":
			details.Audio = append(details.Audio, audioDetails{
				Codec:    strings.ToUpper(stream.CodecName),
				Language: stream.Tags["language"],
				Channels: positiveInteger(stream.Channels),
			})
		case "subtitle":
			details.Subtitles = append(details.Subtitles, subtitleDetail{Language: stream.Tags["language"]})
		}
	}
	encoded, err := xml.Marshal(details)
	if err != nil {
		return nil, fmt.Errorf("encode Kodi streamdetails: %w", err)
	}
	return encoded, nil
}

func existingStereoMode(existing *nfo.Element) (string, error) {
	if existing == nil {
		return "", nil
	}
	videos := existing.ChildrenNamed("video")
	if len(videos) == 0 {
		return "", nil
	}
	modes := videos[0].ChildrenNamed("stereomode")
	if len(modes) == 0 {
		return "", nil
	}
	if len(modes) != 1 {
		return "", fmt.Errorf("existing primary video has %d stereomode values", len(modes))
	}
	mode, err := modes[0].ScalarText()
	if err != nil {
		return "", fmt.Errorf("read existing video stereomode: %w", err)
	}
	return mode, nil
}

func positiveInteger(value int64) string {
	if value <= 0 {
		return ""
	}
	return strconv.FormatInt(value, 10)
}

func roundedDuration(streamDuration, formatDuration string) string {
	if seconds, ok := parseDuration(streamDuration); ok {
		return seconds
	}
	seconds, _ := parseDuration(formatDuration)
	return seconds
}

func parseDuration(value string) (string, bool) {
	if strings.TrimSpace(value) == "" {
		return "", false
	}
	seconds, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return "", false
	}
	rounded := math.Round(seconds)
	if rounded < 0 || rounded >= float64(math.MaxInt64) {
		return "", false
	}
	return strconv.FormatInt(int64(rounded), 10), true
}

func videoAspect(stream renamer.ProbeStream) string {
	if aspect, ok := parseRatio(stream.DisplayAspectRatio); ok {
		return formatAspect(aspect)
	}
	if stream.Width <= 0 || stream.Height <= 0 {
		return ""
	}
	sampleAspect := 1.0
	if strings.TrimSpace(stream.SampleAspectRatio) != "" {
		parsed, ok := parseRatio(stream.SampleAspectRatio)
		if !ok {
			return ""
		}
		sampleAspect = parsed
	}
	return formatAspect(float64(stream.Width) / float64(stream.Height) * sampleAspect)
}

func parseRatio(value string) (float64, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	if strings.Contains(value, ":") {
		parts := strings.Split(value, ":")
		if len(parts) != 2 {
			return 0, false
		}
		numerator, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		if err != nil {
			return 0, false
		}
		denominator, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err != nil || denominator <= 0 {
			return 0, false
		}
		return positiveRatio(numerator / denominator)
	}
	ratio, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, false
	}
	return positiveRatio(ratio)
}

func positiveRatio(value float64) (float64, bool) {
	if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}

func formatAspect(value float64) string {
	if _, ok := positiveRatio(value); !ok {
		return ""
	}
	scaled := value * 100
	if math.IsNaN(scaled) || math.IsInf(scaled, 0) {
		return ""
	}
	rounded := math.Round(scaled) / 100
	if _, ok := positiveRatio(rounded); !ok {
		return ""
	}
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}
