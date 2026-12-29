package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/gcpadua/BitTrim/internal/ffmpeg"
	"github.com/gcpadua/BitTrim/internal/server"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// SystemInfo is returned to the frontend on startup.
type SystemInfo struct {
	Ready        bool                `json:"ready"`
	Error        string              `json:"error,omitempty"`
	Capabilities ffmpeg.Capabilities `json:"capabilities"`
	Presets      []ffmpeg.SizePreset `json:"presets"`
}

// LoadedVideo is returned when a video file is opened or dropped.
type LoadedVideo struct {
	Info       ffmpeg.VideoInfo `json:"info"`
	StreamURL  string           `json:"streamUrl"`
	PreviewURL string           `json:"previewUrl,omitempty"`
}

// App is the main Wails application controller.
type App struct {
	ctx        context.Context
	bins       ffmpeg.Binaries
	binsErr    error
	caps       ffmpeg.Capabilities
	mediaSrv   *server.MediaServer
	tmpDir     string
	exportMu   sync.Mutex
	exportStop context.CancelFunc
}

// NewApp creates a new App instance.
func NewApp() *App {
	return &App{}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	if tmp, err := os.MkdirTemp("", "bittrim-session-*"); err == nil {
		a.tmpDir = tmp
	}

	if srv, err := server.Start(); err == nil {
		a.mediaSrv = srv
	}

	bins, err := ffmpeg.Locate()
	if err != nil {
		a.binsErr = err
	} else {
		a.bins = bins
		a.caps = ffmpeg.DetectCapabilities(ctx, bins)
	}

	// Listen for native OS file drops onto the window
	wailsRuntime.OnFileDrop(ctx, func(x, y int, paths []string) {
		if len(paths) == 0 {
			return
		}
		wailsRuntime.EventsEmit(ctx, "video:dropped", paths[0])
	})
}

func (a *App) shutdown(ctx context.Context) {
	a.CancelExport()
	if a.mediaSrv != nil {
		a.mediaSrv.Close()
	}
	if a.tmpDir != "" {
		_ = os.RemoveAll(a.tmpDir)
	}
}

// GetSystemInfo returns FFmpeg capabilities, hardware encoder availability, and size presets.
func (a *App) GetSystemInfo() SystemInfo {
	if a.binsErr != nil {
		return SystemInfo{
			Ready:   false,
			Error:   a.binsErr.Error(),
			Presets: ffmpeg.DefaultPresets(),
		}
	}
	return SystemInfo{
		Ready:        true,
		Capabilities: a.caps,
		Presets:      ffmpeg.DefaultPresets(),
	}
}

// OpenVideoDialog opens a native OS file picker for video files.
func (a *App) OpenVideoDialog() (*LoadedVideo, error) {
	path, err := wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "Selecionar Vídeo",
		Filters: []wailsRuntime.FileFilter{
			{
				DisplayName: "Vídeos (*.mp4, *.mkv, *.mov, *.webm, *.avi, *.m4v, *.ts, *.flv, *.wmv)",
				Pattern:     "*.mp4;*.mkv;*.mov;*.webm;*.avi;*.m4v;*.ts;*.flv;*.wmv;*.MP4;*.MKV;*.MOV;*.WEBM",
			},
			{
				DisplayName: "Todos os arquivos (*.*)",
				Pattern:     "*.*",
			},
		},
	})
	if err != nil {
		return nil, err
	}
	if path == "" {
		return nil, nil // user cancelled
	}
	return a.LoadVideoPath(path)
}

// LoadVideoPath probes a video file and registers it with the local HTTP streaming server.
func (a *App) LoadVideoPath(path string) (*LoadedVideo, error) {
	if a.binsErr != nil {
		return nil, a.binsErr
	}
	if a.mediaSrv == nil {
		return nil, fmt.Errorf("media server not initialized")
	}

	info, err := ffmpeg.ProbeVideo(a.ctx, a.bins, path)
	if err != nil {
		return nil, err
	}

	streamURL := a.mediaSrv.Register(path)
	return &LoadedVideo{
		Info:      info,
		StreamURL: streamURL,
	}, nil
}

// GeneratePreview creates a lightweight H.264 MP4 preview proxy if native playback fails.
func (a *App) GeneratePreview(videoPath string) (string, error) {
	if a.binsErr != nil {
		return "", a.binsErr
	}
	if a.tmpDir == "" || a.mediaSrv == nil {
		return "", fmt.Errorf("preview directory unavailable")
	}
	outPath := filepath.Join(a.tmpDir, fmt.Sprintf("preview_%d.mp4", os.Getpid()))
	if err := ffmpeg.GeneratePreviewProxy(a.ctx, a.bins, videoPath, outPath); err != nil {
		return "", err
	}
	return a.mediaSrv.Register(outPath), nil
}

// GetThumbnails generates timeline preview thumbnails and returns their HTTP URLs.
func (a *App) GetThumbnails(videoPath string, duration float64, count int) ([]string, error) {
	if a.binsErr != nil || a.tmpDir == "" || a.mediaSrv == nil {
		return nil, nil
	}
	thumbDir, err := os.MkdirTemp(a.tmpDir, "thumbs-*")
	if err != nil {
		return nil, err
	}
	files, err := ffmpeg.GenerateThumbnails(a.ctx, a.bins, videoPath, duration, count, thumbDir)
	if err != nil {
		return nil, err
	}
	urls := make([]string, 0, len(files))
	for _, f := range files {
		urls = append(urls, a.mediaSrv.Register(f))
	}
	return urls, nil
}

// CalculateBitrate computes the required video bitrate for Lock Size mode.
func (a *App) CalculateBitrate(targetSizeMB, durationSec float64, audioBitrateKbps int) ffmpeg.BitrateResult {
	return ffmpeg.CalculateVideoBitrate(targetSizeMB, durationSec, audioBitrateKbps)
}

// EstimateSize computes the estimated output file size in MB for Lock Bitrate mode.
func (a *App) EstimateSize(videoBitrateKbps, audioBitrateKbps int, durationSec float64) float64 {
	return ffmpeg.EstimateFileSizeMB(videoBitrateKbps, audioBitrateKbps, durationSec)
}

// ChooseExportPath opens a native Save File dialog for the output MP4.
func (a *App) ChooseExportPath(inputPath, codec string) (string, error) {
	dir := filepath.Dir(inputPath)
	base := strings.TrimSuffix(filepath.Base(inputPath), filepath.Ext(inputPath))
	defaultName := fmt.Sprintf("%s_trimmed_%s.mp4", base, codec)

	return wailsRuntime.SaveFileDialog(a.ctx, wailsRuntime.SaveDialogOptions{
		Title:            "Salvar Vídeo Exportado",
		DefaultDirectory: dir,
		DefaultFilename:  defaultName,
		Filters: []wailsRuntime.FileFilter{
			{DisplayName: "MP4 Video (*.mp4)", Pattern: "*.mp4"},
			{DisplayName: "Matroska Video (*.mkv)", Pattern: "*.mkv"},
		},
	})
}

// StartExport launches the FFmpeg trim & re-encode job asynchronously, emitting progress events.
func (a *App) StartExport(req ffmpeg.ExportRequest) error {
	if a.binsErr != nil {
		return a.binsErr
	}

	a.exportMu.Lock()
	if a.exportStop != nil {
		a.exportMu.Unlock()
		return fmt.Errorf("an export is already running")
	}
	exportCtx, cancel := context.WithCancel(a.ctx)
	a.exportStop = cancel
	a.exportMu.Unlock()

	go func() {
		defer func() {
			a.exportMu.Lock()
			if a.exportStop != nil {
				a.exportStop()
				a.exportStop = nil
			}
			a.exportMu.Unlock()
		}()

		res, err := ffmpeg.Export(exportCtx, a.bins, a.caps, req, func(p ffmpeg.ProgressUpdate) {
			wailsRuntime.EventsEmit(a.ctx, "export:progress", p)
		})
		if err != nil {
			wailsRuntime.EventsEmit(a.ctx, "export:error", err.Error())
			return
		}
		wailsRuntime.EventsEmit(a.ctx, "export:done", res)
	}()

	return nil
}

// CancelExport cancels the currently running export job.
func (a *App) CancelExport() {
	a.exportMu.Lock()
	defer a.exportMu.Unlock()
	if a.exportStop != nil {
		a.exportStop()
		a.exportStop = nil
	}
}

// OpenInFileManager opens the folder containing the exported file.
func (a *App) OpenInFileManager(filePath string) error {
	dir := filepath.Dir(filePath)
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer", "/select,", filePath).Start()
	case "darwin":
		return exec.Command("open", "-R", filePath).Start()
	default:
		return exec.Command("xdg-open", dir).Start()
	}
}
