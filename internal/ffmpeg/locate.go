package ffmpeg

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Binaries holds the resolved paths to ffmpeg and ffprobe executables.
type Binaries struct {
	FFmpegPath  string `json:"ffmpegPath"`
	FFprobePath string `json:"ffprobePath"`
	Source      string `json:"source"` // "embedded", "appimage", "bundled", "system"
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Locate finds ffmpeg and ffprobe in priority order:
// 1. AppImage bundled usr/bin ($APPDIR/usr/bin)
// 2. Adjacent to executable (<exeDir> or <exeDir>/bin)
// 3. Embedded binaries (Windows single-file .exe build with -tags embed_ffmpeg)
// 4. System PATH
func Locate() (Binaries, error) {
	ffName := exeName("ffmpeg")
	fpName := exeName("ffprobe")

	// 1. AppImage ($APPDIR/usr/bin)
	if appDir := os.Getenv("APPDIR"); appDir != "" {
		ff := filepath.Join(appDir, "usr", "bin", ffName)
		fp := filepath.Join(appDir, "usr", "bin", fpName)
		if fileExists(ff) && fileExists(fp) {
			return Binaries{FFmpegPath: ff, FFprobePath: fp, Source: "appimage"}, nil
		}
	}

	// 2. Next to the executable or in ./bin
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates := []string{
			exeDir,
			filepath.Join(exeDir, "bin"),
		}
		for _, dir := range candidates {
			ff := filepath.Join(dir, ffName)
			fp := filepath.Join(dir, fpName)
			if fileExists(ff) && fileExists(fp) {
				return Binaries{FFmpegPath: ff, FFprobePath: fp, Source: "bundled"}, nil
			}
		}
	}

	// 3. Embedded binaries (if compiled with -tags embed_ffmpeg)
	if ff, fp, ok, err := extractEmbeddedBinaries(); err != nil {
		return Binaries{}, fmt.Errorf("failed to extract bundled ffmpeg: %w", err)
	} else if ok {
		return Binaries{FFmpegPath: ff, FFprobePath: fp, Source: "embedded"}, nil
	}

	// 4. System PATH fallback
	ff, errFF := exec.LookPath(ffName)
	fp, errFP := exec.LookPath(fpName)
	if errFF == nil && errFP == nil {
		return Binaries{FFmpegPath: ff, FFprobePath: fp, Source: "system"}, nil
	}

	return Binaries{}, fmt.Errorf("ffmpeg/ffprobe not found (bundled or in PATH)")
}
