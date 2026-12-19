package ffmpeg

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// VideoInfo is what ffprobe says of a video (legacy: processors.VideoInfo).
type VideoInfo struct {
	Width, Height int
	Codec         string
	Format        string
	FrameRate     float64
	Duration      float64 // seconds
	Bitrate       int     // bits per second
}

// AudioInfo is what ffprobe says of an audio file.
type AudioInfo struct {
	SampleRate int
	Channels   int
	Codec      string
	Format     string
	Duration   float64 // seconds
	Bitrate    int     // bits per second
}

type probeFormat struct {
	FormatName string `json:"format_name"`
	Duration   string `json:"duration"`
	BitRate    string `json:"bit_rate"`
}

type probeStream struct {
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	CodecName  string `json:"codec_name"`
	RFrameRate string `json:"r_frame_rate"`
	SampleRate string `json:"sample_rate"`
	Channels   int    `json:"channels"`
	Duration   string `json:"duration"`
	BitRate    string `json:"bit_rate"`
}

type probeDoc struct {
	Streams []probeStream `json:"streams"`
	Format  probeFormat   `json:"format"`
}

func decodeProbe(b []byte) (probeDoc, error) {
	var d probeDoc
	if err := json.Unmarshal(b, &d); err != nil {
		return probeDoc{}, fmt.Errorf("parse ffprobe output: %w", err)
	}
	return d, nil
}

func atof(s string) (float64, bool) {
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

func atoi(s string) (int, bool) {
	i, err := strconv.Atoi(s)
	return i, err == nil
}

// ParseVideoProbe reads ffprobe's JSON of the first video stream. The stream's
// duration and bit rate win; the container's fill in what is missing or zero
// (legacy: video_helpers.go:362-428). A file with no stream is a VideoInfo of
// the container alone, not an error.
func ParseVideoProbe(b []byte) (VideoInfo, error) {
	d, err := decodeProbe(b)
	if err != nil {
		return VideoInfo{}, err
	}
	var info VideoInfo
	if len(d.Streams) > 0 {
		s := d.Streams[0]
		info.Width, info.Height, info.Codec = s.Width, s.Height, s.CodecName
		info.FrameRate = parseRate(s.RFrameRate)
		if v, ok := atof(s.Duration); ok {
			info.Duration = v
		}
		if v, ok := atoi(s.BitRate); ok {
			info.Bitrate = v
		}
	}
	info.Format = d.Format.FormatName
	if info.Duration == 0 {
		if v, ok := atof(d.Format.Duration); ok {
			info.Duration = v
		}
	}
	if info.Bitrate == 0 {
		if v, ok := atoi(d.Format.BitRate); ok {
			info.Bitrate = v
		}
	}
	return info, nil
}

// ParseAudioProbe reads ffprobe's JSON of the first audio stream, with the
// container filling in a missing bit rate and duration (audio_helpers.go:199-261).
func ParseAudioProbe(b []byte) (AudioInfo, error) {
	d, err := decodeProbe(b)
	if err != nil {
		return AudioInfo{}, err
	}
	var info AudioInfo
	if len(d.Streams) > 0 {
		s := d.Streams[0]
		if v, ok := atoi(s.SampleRate); ok {
			info.SampleRate = v
		}
		info.Channels, info.Codec = s.Channels, s.CodecName
		if v, ok := atoi(s.BitRate); ok {
			info.Bitrate = v
		}
		if s.Duration != "" {
			if v, ok := atof(s.Duration); ok {
				info.Duration = v
			}
		}
	}
	info.Format = d.Format.FormatName
	if info.Bitrate == 0 && d.Format.BitRate != "" {
		if v, ok := atoi(d.Format.BitRate); ok {
			info.Bitrate = v
		}
	}
	if info.Duration == 0 && d.Format.Duration != "" {
		if v, ok := atof(d.Format.Duration); ok {
			info.Duration = v
		}
	}
	return info, nil
}

// parseRate reads "30000/1001" or "25"; anything else, and a zero
// denominator, is 0.
func parseRate(s string) float64 {
	if parts := strings.Split(s, "/"); len(parts) == 2 {
		n, e1 := strconv.ParseFloat(parts[0], 64)
		d, e2 := strconv.ParseFloat(parts[1], 64)
		if e1 == nil && e2 == nil && d != 0 {
			return n / d
		}
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return 0
}
