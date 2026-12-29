package ffmpeg

import "math"

// DefaultSafetyFactor reserves ~9% headroom for MP4 muxing overhead and hardware VBR overshoot
// so target-size clips (e.g. Discord Free 10 MB) never exceed the hard upload limit.
const DefaultSafetyFactor = 0.91

// ContainerOverheadFactor accounts for MP4 container overhead and typical VBR rate-control variance.
const ContainerOverheadFactor = 1.05

// MinVideoBitrateKbps is the minimum allowed video bitrate floor.
const MinVideoBitrateKbps = 50

// LowBitrateWarningKbps is the threshold below which quality warnings are shown.
const LowBitrateWarningKbps = 200

// SizePreset represents a predefined target file size option.
type SizePreset struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	SizeMB float64 `json:"sizeMB"`
}

// DefaultPresets returns the built-in size presets.
func DefaultPresets() []SizePreset {
	return []SizePreset{
		{ID: "discord_free", Label: "Discord Free (10 MB)", SizeMB: 10},
		{ID: "20mb", Label: "20 MB", SizeMB: 20},
		{ID: "50mb", Label: "50 MB", SizeMB: 50},
		{ID: "100mb", Label: "100 MB", SizeMB: 100},
		{ID: "discord_nitro", Label: "Discord Nitro (500 MB)", SizeMB: 500},
	}
}

// BitrateResult is returned when calculating target video bitrate from file size and duration.
type BitrateResult struct {
	VideoBitrateKbps int     `json:"videoBitrateKbps"`
	AudioBitrateKbps int     `json:"audioBitrateKbps"`
	TotalBitrateKbps int     `json:"totalBitrateKbps"`
	EstimatedSizeMB  float64 `json:"estimatedSizeMB"`
	LowQualityWarn   bool    `json:"lowQualityWarn"`
	ImpossibleTarget bool    `json:"impossibleTarget"`
}

// CalculateVideoBitrate computes the video bitrate (in kbps) needed to fit a clip of durationSec
// into targetSizeMB, accounting for audioBitrateKbps and container overhead.
func CalculateVideoBitrate(targetSizeMB, durationSec float64, audioBitrateKbps int) BitrateResult {
	if durationSec <= 0.05 {
		durationSec = 0.05
	}
	if targetSizeMB <= 0.1 {
		targetSizeMB = 0.1
	}
	if audioBitrateKbps < 0 {
		audioBitrateKbps = 0
	}

	// 1 MB = 1024 * 1024 bytes = 8,388,608 bits
	usableBits := targetSizeMB * 1024.0 * 1024.0 * 8.0 * DefaultSafetyFactor
	totalKbps := usableBits / durationSec / 1000.0

	// If audio alone exceeds budget, automatically scale down effective audio or flag impossible target.
	rawVideoKbps := math.Floor(totalKbps) - float64(audioBitrateKbps)
	impossible := rawVideoKbps < float64(MinVideoBitrateKbps)

	videoKbps := int(rawVideoKbps)
	if videoKbps < MinVideoBitrateKbps {
		videoKbps = MinVideoBitrateKbps
	}

	estSize := EstimateFileSizeMB(videoKbps, audioBitrateKbps, durationSec)

	return BitrateResult{
		VideoBitrateKbps: videoKbps,
		AudioBitrateKbps: audioBitrateKbps,
		TotalBitrateKbps: videoKbps + audioBitrateKbps,
		EstimatedSizeMB:  math.Round(estSize*100) / 100,
		LowQualityWarn:   videoKbps < LowBitrateWarningKbps,
		ImpossibleTarget: impossible,
	}
}

// EstimateFileSizeMB estimates the output file size in megabytes (MiB) for a given video/audio bitrate and duration.
func EstimateFileSizeMB(videoBitrateKbps, audioBitrateKbps int, durationSec float64) float64 {
	if durationSec <= 0 {
		return 0
	}
	if videoBitrateKbps < 0 {
		videoBitrateKbps = 0
	}
	if audioBitrateKbps < 0 {
		audioBitrateKbps = 0
	}
	totalBits := float64(videoBitrateKbps+audioBitrateKbps) * 1000.0 * durationSec
	bytesWithOverhead := (totalBits / 8.0) * ContainerOverheadFactor
	mb := bytesWithOverhead / (1024.0 * 1024.0)
	return math.Round(mb*100) / 100
}

// MaxProportionalSizeMB returns the maximum meaningful target file size for a trimmed clip:
// it never exceeds the original source file size, and scales proportionally with clipDuration / totalDuration.
func MaxProportionalSizeMB(sourceSizeMB, totalDurationSec, clipDurationSec float64) float64 {
	if sourceSizeMB <= 0 {
		return 0
	}
	if totalDurationSec <= 0 || clipDurationSec <= 0 {
		return math.Round(sourceSizeMB*100) / 100
	}
	ratio := clipDurationSec / totalDurationSec
	if ratio > 1.0 {
		ratio = 1.0
	}
	maxMB := sourceSizeMB * ratio
	if maxMB < 0.1 {
		maxMB = 0.1
	}
	return math.Round(maxMB*100) / 100
}
