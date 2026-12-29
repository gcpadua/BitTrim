package ffmpeg

import (
	"math"
	"testing"
)

func TestCalculateVideoBitrate_DiscordFree(t *testing.T) {
	// 10 MB target, 30s clip, 128 kbps audio
	res := CalculateVideoBitrate(10.0, 30.0, 128)
	if res.VideoBitrateKbps <= 2000 || res.VideoBitrateKbps >= 2800 {
		t.Fatalf("unexpected video bitrate for 10MB/30s: got %d kbps", res.VideoBitrateKbps)
	}
	if res.EstimatedSizeMB > 10.0 || res.EstimatedSizeMB < 8.8 {
		t.Fatalf("expected estimated size safely under 10MB, got %.2f MB", res.EstimatedSizeMB)
	}
	if res.LowQualityWarn || res.ImpossibleTarget {
		t.Fatalf("should not warn on 10MB/30s: %+v", res)
	}

	// Doubling clip duration should roughly halve video bitrate (Lock Size behavior)
	resLong := CalculateVideoBitrate(10.0, 60.0, 128)
	if resLong.VideoBitrateKbps >= res.VideoBitrateKbps {
		t.Fatalf("longer clip must yield lower bitrate: 30s=%d, 60s=%d", res.VideoBitrateKbps, resLong.VideoBitrateKbps)
	}
}

func TestEstimateFileSizeMB_LockBitrate(t *testing.T) {
	// 4000 kbps video + 128 kbps audio for 10s vs 20s
	s10 := EstimateFileSizeMB(4000, 128, 10.0)
	s20 := EstimateFileSizeMB(4000, 128, 20.0)

	if s10 <= 4.5 || s10 >= 6.0 {
		t.Fatalf("unexpected 10s size: %.2f MB", s10)
	}
	if math.Abs(s20-2*s10) > 0.05 {
		t.Fatalf("doubling duration should double estimated size: 10s=%.2f, 20s=%.2f", s10, s20)
	}
}

func TestCalculateVideoBitrate_LowBitrateWarning(t *testing.T) {
	// 1 MB target for 120s clip -> very low bitrate
	res := CalculateVideoBitrate(1.0, 120.0, 128)
	if !res.LowQualityWarn || !res.ImpossibleTarget {
		t.Fatalf("expected low quality and impossible target warnings, got %+v", res)
	}
	if res.VideoBitrateKbps != MinVideoBitrateKbps {
		t.Fatalf("expected floor %d, got %d", MinVideoBitrateKbps, res.VideoBitrateKbps)
	}
}

func TestMaxProportionalSizeMB(t *testing.T) {
	// Full clip (90s of 90s, 90 MB source) -> 90 MB
	if got := MaxProportionalSizeMB(90.0, 90.0, 90.0); got != 90.0 {
		t.Fatalf("full clip: expected 90.0, got %.2f", got)
	}
	// Half clip (45s of 90s, 90 MB source) -> 45 MB
	if got := MaxProportionalSizeMB(90.0, 90.0, 45.0); got != 45.0 {
		t.Fatalf("half clip: expected 45.0, got %.2f", got)
	}
	// One-third clip (30s of 90s, 90 MB source) -> 30 MB
	if got := MaxProportionalSizeMB(90.0, 90.0, 30.0); got != 30.0 {
		t.Fatalf("one-third clip: expected 30.0, got %.2f", got)
	}
	// Clip duration > total duration must never exceed source size
	if got := MaxProportionalSizeMB(90.0, 90.0, 120.0); got != 90.0 {
		t.Fatalf("clamped full clip: expected 90.0, got %.2f", got)
	}
}
