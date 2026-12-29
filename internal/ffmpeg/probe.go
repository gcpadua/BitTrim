package ffmpeg

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// VideoInfo holds metadata extracted via ffprobe.
type VideoInfo struct {
	Path              string  `json:"path"`
	FileName          string  `json:"fileName"`
	Duration          float64 `json:"duration"`
	Width             int     `json:"width"`
	Height            int     `json:"height"`
	FPS               float64 `json:"fps"`
	VideoCodec        string  `json:"videoCodec"`
	AudioCodec        string  `json:"audioCodec"`
	HasAudio          bool    `json:"hasAudio"`
	BitrateKbps       int     `json:"bitrateKbps"`
	FileSizeBytes     int64   `json:"fileSizeBytes"`
	FileSizeMB        float64 `json:"fileSizeMB"`
	NeedsPreviewProxy bool    `json:"needsPreviewProxy"`
}

type ffprobeOutput struct {
	Streams []struct {
		CodecType    string `json:"codec_type"`
		CodecName    string `json:"codec_name"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		AvgFrameRate string `json:"avg_frame_rate"`
		RFrameRate   string `json:"r_frame_rate"`
		BitRate      string `json:"bit_rate"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
		Size     string `json:"size"`
		BitRate  string `json:"bit_rate"`
	} `json:"format"`
}

// ProbeVideo runs ffprobe on videoPath and returns structured metadata.
func ProbeVideo(ctx context.Context, bins Binaries, videoPath string) (VideoInfo, error) {
	if _, err := os.Stat(videoPath); err != nil {
		return VideoInfo{}, fmt.Errorf("file not found: %w", err)
	}

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(tctx, bins.FFprobePath,
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		videoPath,
	)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return VideoInfo{}, fmt.Errorf("ffprobe failed: %w", err)
	}

	var parsed ffprobeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return VideoInfo{}, fmt.Errorf("parse ffprobe output: %w", err)
	}

	info := VideoInfo{
		Path:     videoPath,
		FileName: filepath.Base(videoPath),
	}

	if d, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil {
		info.Duration = d
	}
	if s, err := strconv.ParseInt(parsed.Format.Size, 10, 64); err == nil {
		info.FileSizeBytes = s
		info.FileSizeMB = float64(s) / (1024.0 * 1024.0)
	} else if st, err := os.Stat(videoPath); err == nil {
		info.FileSizeBytes = st.Size()
		info.FileSizeMB = float64(st.Size()) / (1024.0 * 1024.0)
	}
	if b, err := strconv.ParseInt(parsed.Format.BitRate, 10, 64); err == nil && b > 0 {
		info.BitrateKbps = int(b / 1000)
	} else if info.FileSizeBytes > 0 && info.Duration > 0 {
		info.BitrateKbps = int((float64(info.FileSizeBytes) * 8.0 / info.Duration) / 1000.0)
	}

	foundVideo := false
	for _, st := range parsed.Streams {
		if st.CodecType == "video" && !foundVideo {
			foundVideo = true
			info.VideoCodec = st.CodecName
			info.Width = st.Width
			info.Height = st.Height
			info.FPS = parseFrameRate(st.AvgFrameRate)
			if info.FPS <= 0 {
				info.FPS = parseFrameRate(st.RFrameRate)
			}
		} else if st.CodecType == "audio" && !info.HasAudio {
			info.HasAudio = true
			info.AudioCodec = st.CodecName
		}
	}

	if !foundVideo {
		return VideoInfo{}, fmt.Errorf("no video stream found in %s", filepath.Base(videoPath))
	}

	info.NeedsPreviewProxy = shouldUsePreviewProxy(videoPath, info.VideoCodec)
	return info, nil
}

func parseFrameRate(rate string) float64 {
	if rate == "" || rate == "0/0" {
		return 0
	}
	parts := strings.Split(rate, "/")
	if len(parts) == 2 {
		num, err1 := strconv.ParseFloat(parts[0], 64)
		den, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 == nil && err2 == nil && den > 0 {
			return num / den
		}
	}
	v, _ := strconv.ParseFloat(rate, 64)
	return v
}

func shouldUsePreviewProxy(path, codec string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".avi", ".flv", ".wmv", ".ts", ".m2ts", ".mpg", ".mpeg":
		return true
	case ".mkv":
		// WebKitGTK on Linux often cannot play MKV natively
		if runtime.GOOS == "linux" {
			return true
		}
	}
	// WebKitGTK sometimes struggles with HEVC/AV1 depending on gstreamer plugins
	c := strings.ToLower(codec)
	if runtime.GOOS == "linux" && (c == "hevc" || c == "h265" || c == "av1") {
		return true
	}
	return false
}
