package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Codec represents the user-selectable video codec.
type Codec string

const (
	CodecH264 Codec = "h264"
	CodecH265 Codec = "h265"
	CodecAV1  Codec = "av1"
)

// HWAccelMode represents the hardware acceleration preference.
type HWAccelMode string

const (
	HWAuto     HWAccelMode = "auto"
	HWSoftware HWAccelMode = "software"
)

// CodecSupport describes available encoders for a given codec.
type CodecSupport struct {
	Codec      Codec  `json:"codec"`
	HWEncoder  string `json:"hwEncoder"`  // e.g. "h264_vaapi", "h264_nvenc", "" if none
	HWLabel    string `json:"hwLabel"`    // e.g. "VAAPI", "NVENC", "QSV", "AMF", ""
	SWEncoder  string `json:"swEncoder"`  // e.g. "libx264", "libx265", "libsvtav1"
	HWVerified bool   `json:"hwVerified"` // true if test encode succeeded
}

// Capabilities summarizes FFmpeg version and hardware encoding support.
type Capabilities struct {
	FFmpegVersion string                 `json:"ffmpegVersion"`
	FFmpegSource  string                 `json:"ffmpegSource"`
	OS            string                 `json:"os"`
	VAAPIDevice   string                 `json:"vaapiDevice"`
	VAAPICompiled bool                   `json:"vaapiCompiled"`
	Codecs        map[Codec]CodecSupport `json:"codecs"`
}

// DetectCapabilities inspects the resolved ffmpeg binary and tests hardware encoders.
func DetectCapabilities(ctx context.Context, bins Binaries) Capabilities {
	caps := Capabilities{
		FFmpegSource: bins.Source,
		OS:           runtime.GOOS,
		Codecs: map[Codec]CodecSupport{
			CodecH264: {Codec: CodecH264, SWEncoder: "libx264"},
			CodecH265: {Codec: CodecH265, SWEncoder: "libx265"},
			CodecAV1:  {Codec: CodecAV1, SWEncoder: "libsvtav1"},
		},
	}

	// Get FFmpeg version first line
	if out, err := runQuick(ctx, bins.FFmpegPath, "-version"); err == nil {
		if idx := strings.IndexByte(out, '\n'); idx > 0 {
			caps.FFmpegVersion = strings.TrimSpace(out[:idx])
		} else {
			caps.FFmpegVersion = strings.TrimSpace(out)
		}
	}

	// Query compiled encoders
	encOut, _ := runQuick(ctx, bins.FFmpegPath, "-hide_banner", "-encoders")
	hasEncoder := func(name string) bool {
		return strings.Contains(encOut, " "+name+" ") || strings.Contains(encOut, " "+name+"\n")
	}

	// Fallback if libsvtav1 is missing but libaom-av1 exists
	if !hasEncoder("libsvtav1") && hasEncoder("libaom-av1") {
		c := caps.Codecs[CodecAV1]
		c.SWEncoder = "libaom-av1"
		caps.Codecs[CodecAV1] = c
	}

	if runtime.GOOS == "linux" {
		caps.VAAPICompiled = hasEncoder("h264_vaapi") || hasEncoder("hevc_vaapi") || hasEncoder("av1_vaapi")
		caps.VAAPIDevice = findVAAPIDevice()
		if caps.VAAPIDevice != "" && caps.VAAPICompiled {
			vaapiMap := map[Codec]string{
				CodecH264: "h264_vaapi",
				CodecH265: "hevc_vaapi",
				CodecAV1:  "av1_vaapi",
			}
			for codec, enc := range vaapiMap {
				if hasEncoder(enc) && testVAAPIEncoder(ctx, bins.FFmpegPath, caps.VAAPIDevice, enc) {
					cs := caps.Codecs[codec]
					cs.HWEncoder = enc
					cs.HWLabel = "VAAPI"
					cs.HWVerified = true
					caps.Codecs[codec] = cs
				}
			}
		}
	} else if runtime.GOOS == "windows" {
		type hwCandidate struct {
			enc   string
			label string
		}
		candidates := map[Codec][]hwCandidate{
			CodecH264: {
				{"h264_nvenc", "NVENC"},
				{"h264_qsv", "QSV"},
				{"h264_amf", "AMF"},
			},
			CodecH265: {
				{"hevc_nvenc", "NVENC"},
				{"hevc_qsv", "QSV"},
				{"hevc_amf", "AMF"},
			},
			CodecAV1: {
				{"av1_nvenc", "NVENC"},
				{"av1_qsv", "QSV"},
				{"av1_amf", "AMF"},
			},
		}
		for codec, list := range candidates {
			for _, cand := range list {
				if hasEncoder(cand.enc) && testGenericHWEncoder(ctx, bins.FFmpegPath, cand.enc) {
					cs := caps.Codecs[codec]
					cs.HWEncoder = cand.enc
					cs.HWLabel = cand.label
					cs.HWVerified = true
					caps.Codecs[codec] = cs
					break
				}
			}
		}
	}

	return caps
}

func findVAAPIDevice() string {
	if dev := os.Getenv("BITTRIM_VAAPI_DEVICE"); dev != "" {
		if _, err := os.Stat(dev); err == nil {
			return dev
		}
	}
	matches, err := filepath.Glob("/dev/dri/renderD*")
	if err != nil || len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	return matches[0]
}

func testVAAPIEncoder(ctx context.Context, ffmpegPath, device, encoder string) bool {
	tctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, ffmpegPath,
		"-hide_banner", "-v", "error",
		"-vaapi_device", device,
		"-f", "lavfi", "-i", "color=c=black:s=256x256:d=0.1",
		"-vf", "format=nv12,hwupload",
		"-c:v", encoder,
		"-frames:v", "1",
		"-f", "null", nullDevice(),
	)
	hideWindow(cmd)
	return cmd.Run() == nil
}

func testGenericHWEncoder(ctx context.Context, ffmpegPath, encoder string) bool {
	tctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, ffmpegPath,
		"-hide_banner", "-v", "error",
		"-f", "lavfi", "-i", "color=c=black:s=256x256:d=0.1",
		"-pix_fmt", "yuv420p",
		"-c:v", encoder,
		"-frames:v", "1",
		"-f", "null", nullDevice(),
	)
	hideWindow(cmd)
	return cmd.Run() == nil
}

func runQuick(ctx context.Context, name string, args ...string) (string, error) {
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, name, args...)
	hideWindow(cmd)
	out, err := cmd.Output()
	return string(out), err
}
