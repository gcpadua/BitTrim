package ffmpeg

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ExportRequest specifies all parameters for trimming and re-encoding a video.
type ExportRequest struct {
	InputPath        string      `json:"inputPath"`
	OutputPath       string      `json:"outputPath"`
	StartSec         float64     `json:"startSec"`
	EndSec           float64     `json:"endSec"`
	Codec            Codec       `json:"codec"`            // "h264", "h265", "av1"
	HWAccel          HWAccelMode `json:"hwAccel"`          // "auto", "software"
	LockMode         string      `json:"lockMode"`         // "size", "bitrate"
	TargetSizeMB     float64     `json:"targetSizeMB"`     // used if lockMode == "size"
	VideoBitrateKbps int         `json:"videoBitrateKbps"` // used if lockMode == "bitrate"
	AudioBitrateKbps int         `json:"audioBitrateKbps"` // 0 means mute / no audio
	MaxHeight        int         `json:"maxHeight"`        // 0 = original, else 1080, 720, 480
	HasAudio         bool        `json:"hasAudio"`
}

// ProgressUpdate is emitted during encoding.
type ProgressUpdate struct {
	Percent   float64 `json:"percent"`
	Speed     string  `json:"speed"`
	Pass      int     `json:"pass"`
	TotalPass int     `json:"totalPass"`
	Stage     string  `json:"stage"`
	Encoder   string  `json:"encoder"`
}

// ExportResult summarizes a completed export.
type ExportResult struct {
	OutputPath    string  `json:"outputPath"`
	OutputSizeMB  float64 `json:"outputSizeMB"`
	EncoderUsed   string  `json:"encoderUsed"`
	ElapsedSec    float64 `json:"elapsedSec"`
	TargetBitrate int     `json:"targetBitrateKbps"`
}

// ResolveEncoder picks the concrete ffmpeg encoder name and whether it uses VAAPI.
func ResolveEncoder(caps Capabilities, codec Codec, hwMode HWAccelMode) (encoder string, isVAAPI bool, isHW bool) {
	cs, ok := caps.Codecs[codec]
	if !ok {
		return "libx264", false, false
	}
	if hwMode != HWSoftware && cs.HWVerified && cs.HWEncoder != "" {
		return cs.HWEncoder, strings.HasSuffix(cs.HWEncoder, "_vaapi"), true
	}
	if cs.SWEncoder != "" {
		return cs.SWEncoder, false, false
	}
	return "libx264", false, false
}

// BuildEncodeArgs constructs ffmpeg arguments for a single pass (pass=0) or 2-pass (pass=1 or 2).
func BuildEncodeArgs(req ExportRequest, caps Capabilities, videoBitrateKbps int, pass int, passLogFile string) ([]string, string) {
	encoder, isVAAPI, _ := ResolveEncoder(caps, req.Codec, req.HWAccel)
	duration := req.EndSec - req.StartSec
	if duration < 0.05 {
		duration = 0.05
	}

	args := []string{"-y", "-hide_banner", "-v", "error", "-progress", "pipe:1", "-nostats"}

	if isVAAPI && caps.VAAPIDevice != "" {
		args = append(args, "-vaapi_device", caps.VAAPIDevice)
	}

	// Fast input seek + accurate clip duration
	if req.StartSec > 0 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", req.StartSec))
	}
	args = append(args, "-i", req.InputPath)
	args = append(args, "-t", fmt.Sprintf("%.3f", duration))

	// Video filters (scaling & VAAPI hwupload)
	var vfilters []string
	if isVAAPI {
		if req.MaxHeight > 0 {
			vfilters = append(vfilters, fmt.Sprintf("scale=-2:'min(%d,ih)'", req.MaxHeight))
		}
		vfilters = append(vfilters, "format=nv12,hwupload")
	} else {
		if req.MaxHeight > 0 {
			vfilters = append(vfilters, fmt.Sprintf("scale=-2:'min(%d,ih)'", req.MaxHeight))
		}
		vfilters = append(vfilters, "format=yuv420p")
	}
	if len(vfilters) > 0 {
		args = append(args, "-vf", strings.Join(vfilters, ","))
	}

	// Codec & rate control
	args = append(args, "-c:v", encoder)
	br := fmt.Sprintf("%dk", videoBitrateKbps)
	maxRate := fmt.Sprintf("%dk", int(math.Ceil(float64(videoBitrateKbps)*1.05)))
	bufSize := fmt.Sprintf("%dk", int(math.Ceil(float64(videoBitrateKbps)*1.5)))

	args = append(args, "-b:v", br)

	switch {
	case isVAAPI:
		args = append(args, "-rc_mode", "VBR", "-maxrate", maxRate, "-bufsize", bufSize)
	case encoder == "libx264":
		args = append(args, "-preset", "medium")
		if pass == 0 {
			args = append(args, "-maxrate", maxRate, "-bufsize", bufSize)
		}
	case encoder == "libx265":
		args = append(args, "-preset", "medium", "-tag:v", "hvc1")
		if pass == 0 {
			args = append(args, "-maxrate", maxRate, "-bufsize", bufSize)
		}
	case encoder == "libsvtav1":
		args = append(args, "-preset", "6", "-maxrate", maxRate, "-bufsize", bufSize)
	case encoder == "libaom-av1":
		args = append(args, "-cpu-used", "6", "-maxrate", maxRate, "-bufsize", bufSize)
	default:
		// NVENC / QSV / AMF
		args = append(args, "-maxrate", maxRate, "-bufsize", bufSize)
		if req.Codec == CodecH265 {
			args = append(args, "-tag:v", "hvc1")
		}
	}

	// 2-pass flags for libx264 / libx265
	if pass == 1 {
		args = append(args, "-pass", "1", "-passlogfile", passLogFile, "-an", "-f", "null", nullDevice())
		return args, encoder
	}
	if pass == 2 {
		args = append(args, "-pass", "2", "-passlogfile", passLogFile)
	}

	// Audio
	if req.HasAudio && req.AudioBitrateKbps > 0 {
		args = append(args, "-c:a", "aac", "-b:a", fmt.Sprintf("%dk", req.AudioBitrateKbps), "-ac", "2")
	} else {
		args = append(args, "-an")
	}

	// Faststart for MP4 web/Discord playback
	if strings.EqualFold(filepath.Ext(req.OutputPath), ".mp4") {
		args = append(args, "-movflags", "+faststart")
	}

	args = append(args, req.OutputPath)
	return args, encoder
}

// Export trims and re-encodes the video, invoking onProgress with real-time progress updates.
func Export(ctx context.Context, bins Binaries, caps Capabilities, req ExportRequest, onProgress func(ProgressUpdate)) (ExportResult, error) {
	startTime := time.Now()
	duration := req.EndSec - req.StartSec
	if duration <= 0.05 {
		return ExportResult{}, fmt.Errorf("invalid trim range: duration must be > 0")
	}

	audioKbps := req.AudioBitrateKbps
	if !req.HasAudio {
		audioKbps = 0
	}

	videoKbps := req.VideoBitrateKbps
	if req.LockMode == "size" {
		res := CalculateVideoBitrate(req.TargetSizeMB, duration, audioKbps)
		videoKbps = res.VideoBitrateKbps
	}
	if videoKbps < MinVideoBitrateKbps {
		videoKbps = MinVideoBitrateKbps
	}

	encoder, _, isHW := ResolveEncoder(caps, req.Codec, req.HWAccel)
	// Use 2-pass for libx264 and libx265 when targeting a specific file size
	useTwoPass := req.LockMode == "size" && !isHW && (encoder == "libx264" || encoder == "libx265")

	if useTwoPass {
		tmpDir, err := os.MkdirTemp("", "bittrim-2pass-*")
		if err != nil {
			return ExportResult{}, err
		}
		defer os.RemoveAll(tmpDir)
		passLog := filepath.Join(tmpDir, "ffmpeg2pass")

		args1, enc := BuildEncodeArgs(req, caps, videoKbps, 1, passLog)
		if err := runFFmpegWithProgress(ctx, bins.FFmpegPath, args1, duration, 1, 2, enc, onProgress); err != nil {
			return ExportResult{}, fmt.Errorf("pass 1 failed: %w", err)
		}

		args2, _ := BuildEncodeArgs(req, caps, videoKbps, 2, passLog)
		if err := runFFmpegWithProgress(ctx, bins.FFmpegPath, args2, duration, 2, 2, enc, onProgress); err != nil {
			return ExportResult{}, fmt.Errorf("pass 2 failed: %w", err)
		}
	} else {
		args, enc := BuildEncodeArgs(req, caps, videoKbps, 0, "")
		if err := runFFmpegWithProgress(ctx, bins.FFmpegPath, args, duration, 1, 1, enc, onProgress); err != nil {
			return ExportResult{}, err
		}
	}

	var sizeMB float64
	if st, err := os.Stat(req.OutputPath); err == nil {
		sizeMB = math.Round((float64(st.Size())/(1024.0*1024.0))*100) / 100
	}

	return ExportResult{
		OutputPath:    req.OutputPath,
		OutputSizeMB:  sizeMB,
		EncoderUsed:   encoder,
		ElapsedSec:    math.Round(time.Since(startTime).Seconds()*10) / 10,
		TargetBitrate: videoKbps,
	}, nil
}

func runFFmpegWithProgress(
	ctx context.Context,
	ffmpegPath string,
	args []string,
	durationSec float64,
	pass int,
	totalPass int,
	encoder string,
	onProgress func(ProgressUpdate),
) error {
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	hideWindow(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start ffmpeg: %w", err)
	}

	stage := "Encoding"
	if totalPass == 2 && pass == 1 {
		stage = "Analyzing (Pass 1/2)"
	} else if totalPass == 2 && pass == 2 {
		stage = "Encoding (Pass 2/2)"
	}

	scanner := bufio.NewScanner(stdout)
	var currentSpeed string
	var currentOutUs int64

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch k {
		case "out_time_us":
			if us, err := strconv.ParseInt(v, 10, 64); err == nil {
				currentOutUs = us
			}
		case "speed":
			currentSpeed = strings.TrimSpace(v)
		case "progress":
			passPct := 0.0
			if durationSec > 0 && currentOutUs > 0 {
				passPct = (float64(currentOutUs) / 1e6) / durationSec * 100.0
				if passPct > 100 {
					passPct = 100
				}
			}
			if v == "end" {
				passPct = 100
			}
			overallPct := passPct
			if totalPass == 2 {
				if pass == 1 {
					overallPct = passPct * 0.4
				} else {
					overallPct = 40.0 + passPct*0.6
				}
			}
			if onProgress != nil {
				onProgress(ProgressUpdate{
					Percent:   math.Round(overallPct*10) / 10,
					Speed:     currentSpeed,
					Pass:      pass,
					TotalPass: totalPass,
					Stage:     stage,
					Encoder:   encoder,
				})
			}
		}
	}

	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("export cancelled")
		}
		errMsg := strings.TrimSpace(stderrBuf.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		return fmt.Errorf("ffmpeg error: %s", errMsg)
	}
	return nil
}

// GenerateThumbnails extracts `count` evenly spaced JPEG frames for the timeline strip.
func GenerateThumbnails(ctx context.Context, bins Binaries, videoPath string, duration float64, count int, outDir string) ([]string, error) {
	if count <= 0 || duration <= 0 {
		return nil, nil
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}

	paths := make([]string, 0, count)
	for i := 0; i < count; i++ {
		if ctx.Err() != nil {
			return paths, ctx.Err()
		}
		ts := (duration / float64(count)) * (float64(i) + 0.5)
		outFile := filepath.Join(outDir, fmt.Sprintf("thumb_%02d.jpg", i))
		cmd := exec.CommandContext(ctx, bins.FFmpegPath,
			"-y", "-hide_banner", "-v", "error",
			"-ss", fmt.Sprintf("%.3f", ts),
			"-i", videoPath,
			"-frames:v", "1",
			"-vf", "scale=160:-2",
			"-q:v", "6",
			outFile,
		)
		hideWindow(cmd)
		if err := cmd.Run(); err == nil {
			paths = append(paths, outFile)
		}
	}
	return paths, nil
}

// GeneratePreviewProxy creates a fast, lightweight H.264/AAC MP4 proxy for videos
// whose container/codec cannot be played natively by WebKitGTK or WebView2.
func GeneratePreviewProxy(ctx context.Context, bins Binaries, videoPath, outPath string) error {
	cmd := exec.CommandContext(ctx, bins.FFmpegPath,
		"-y", "-hide_banner", "-v", "error",
		"-i", videoPath,
		"-vf", "scale=-2:'min(720,ih)',format=yuv420p",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "28",
		"-c:a", "aac", "-b:a", "96k",
		"-movflags", "+faststart",
		outPath,
	)
	hideWindow(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("preview proxy failed: %s", strings.TrimSpace(stderr.String()))
	}
	return nil
}
