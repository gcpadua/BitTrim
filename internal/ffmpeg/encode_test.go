package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestBuildEncodeArgs_VAAPI(t *testing.T) {
	caps := Capabilities{
		OS:          "linux",
		VAAPIDevice: "/dev/dri/renderD128",
		Codecs: map[Codec]CodecSupport{
			CodecH264: {Codec: CodecH264, HWEncoder: "h264_vaapi", HWLabel: "VAAPI", SWEncoder: "libx264", HWVerified: true},
			CodecH265: {Codec: CodecH265, HWEncoder: "hevc_vaapi", HWLabel: "VAAPI", SWEncoder: "libx265", HWVerified: true},
			CodecAV1:  {Codec: CodecAV1, HWEncoder: "av1_vaapi", HWLabel: "VAAPI", SWEncoder: "libsvtav1", HWVerified: true},
		},
	}

	req := ExportRequest{
		InputPath:        "/tmp/in.mp4",
		OutputPath:       "/tmp/out.mp4",
		StartSec:         2.5,
		EndSec:           12.5,
		Codec:            CodecH265,
		HWAccel:          HWAuto,
		LockMode:         "size",
		TargetSizeMB:     10,
		AudioBitrateKbps: 128,
		MaxHeight:        720,
		HasAudio:         true,
	}

	args, enc := BuildEncodeArgs(req, caps, 2000, 0, "")
	if enc != "hevc_vaapi" {
		t.Fatalf("expected hevc_vaapi, got %s", enc)
	}
	if !slices.Contains(args, "-vaapi_device") || !slices.Contains(args, "/dev/dri/renderD128") {
		t.Fatalf("expected -vaapi_device /dev/dri/renderD128 in args: %v", args)
	}
	if !slices.Contains(args, "scale=-2:'min(720,ih)',format=nv12,hwupload") {
		t.Fatalf("expected VAAPI filter chain in args: %v", args)
	}
}

func TestEndToEnd_ProbeAndTrimExport(t *testing.T) {
	bins, err := Locate()
	if err != nil {
		t.Skipf("ffmpeg/ffprobe not installed locally: %v", err)
	}

	tmpDir := t.TempDir()
	srcVideo := filepath.Join(tmpDir, "sample.mp4")

	// Generate a 4-second synthetic test video with audio
	genCmd := exec.Command(bins.FFmpegPath,
		"-y", "-hide_banner", "-v", "error",
		"-f", "lavfi", "-i", "testsrc=duration=4:size=320x240:rate=24",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=4",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac",
		srcVideo,
	)
	if out, err := genCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed generating sample video: %v (%s)", err, string(out))
	}

	ctx := context.Background()
	info, err := ProbeVideo(ctx, bins, srcVideo)
	if err != nil {
		t.Fatalf("ProbeVideo failed: %v", err)
	}
	if info.Width != 320 || info.Height != 240 || !info.HasAudio {
		t.Fatalf("unexpected probe info: %+v", info)
	}

	caps := Capabilities{
		Codecs: map[Codec]CodecSupport{
			CodecH264: {Codec: CodecH264, SWEncoder: "libx264"},
		},
	}

	outVideo := filepath.Join(tmpDir, "trimmed.mp4")
	var progressSeen bool
	res, err := Export(ctx, bins, caps, ExportRequest{
		InputPath:        srcVideo,
		OutputPath:       outVideo,
		StartSec:         1.0,
		EndSec:           3.0,
		Codec:            CodecH264,
		HWAccel:          HWSoftware,
		LockMode:         "size",
		TargetSizeMB:     1.0,
		AudioBitrateKbps: 64,
		HasAudio:         true,
	}, func(p ProgressUpdate) {
		progressSeen = true
	})
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}
	if !progressSeen {
		t.Fatalf("expected progress callback to fire")
	}
	st, err := os.Stat(outVideo)
	if err != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty output file, err=%v", err)
	}
	if res.EncoderUsed != "libx264" {
		t.Fatalf("expected libx264, got %s", res.EncoderUsed)
	}

	outInfo, err := ProbeVideo(ctx, bins, outVideo)
	if err != nil {
		t.Fatalf("ProbeVideo on output failed: %v", err)
	}
	if outInfo.Duration < 1.7 || outInfo.Duration > 2.3 {
		t.Fatalf("expected ~2s trimmed duration, got %.2fs", outInfo.Duration)
	}
}
