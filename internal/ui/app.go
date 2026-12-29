package ui

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/gcpadua/BitTrim/internal/ffmpeg"
	"github.com/gcpadua/BitTrim/internal/mpv"
)

type dragTarget int

const (
	dragNone dragTarget = iota
	dragStart
	dragEnd
	dragSeek
)

// App holds all state for the native Dear ImGui + libmpv BitTrim application.
type App struct {
	mu sync.Mutex

	// Fonts
	fontRegular *imgui.Font
	fontTitle   *imgui.Font

	// FFmpeg backend
	bins    ffmpeg.Binaries
	binsErr error
	caps    ffmpeg.Capabilities

	// libmpv player
	player    *mpv.Player
	playerErr error
	glReady   bool

	// Loaded video state
	hasVideo     bool
	videoInfo    ffmpeg.VideoInfo
	duration     float64
	currentTime  float64
	trimStart    float64
	trimEnd      float64
	loopTrim     bool
	volume       float32
	pendingDrop  string
	pendingSave  string
	dialogActive bool
	statusToast  string

	// Timeline drag & seek throttle state
	dragging     dragTarget
	lastSeekTime time.Time

	// Encoding controls
	codec          ffmpeg.Codec
	useHW          bool
	lockMode       string // "size" | "bitrate"
	selectedPreset int    // 0..4 = presets, 5 = custom
	targetSizeMB   float64
	customSizeMB   float64
	lockedBitrate  int32
	maxSourceKbps  int32
	audioIdx       int32
	resIdx         int32

	// Export state
	exporting      bool
	exportModal    bool
	exportCancel   context.CancelFunc
	exportProgress ffmpeg.ProgressUpdate
	exportDone     *ffmpeg.ExportResult
	exportErr      string
}

var (
	audioOptions = []struct {
		label string
		kbps  int
	}{
		{"192 kbps (High)", 192},
		{"128 kbps (Standard)", 128},
		{"96 kbps (Compact)", 96},
		{"64 kbps (Voice)", 64},
		{"No Audio (Mute)", 0},
	}

	resOptions = []struct {
		label  string
		height int
	}{
		{"Original", 0},
		{"1080p (max)", 1080},
		{"720p (max)", 720},
		{"480p (max)", 480},
	}
)

// NewApp initializes FFmpeg detection and the libmpv player.
func NewApp() *App {
	a := &App{
		loopTrim:       true,
		volume:         100,
		codec:          ffmpeg.CodecH264,
		useHW:          true,
		lockMode:       "size",
		selectedPreset: 0, // Discord Free (10 MB)
		targetSizeMB:   10,
		customSizeMB:   25,
		lockedBitrate:  3000,
		maxSourceKbps:  25000,
		audioIdx:       1, // 128 kbps
		resIdx:         0, // Original
	}

	bins, err := ffmpeg.Locate()
	if err != nil {
		a.binsErr = err
	} else {
		a.bins = bins
		a.caps = ffmpeg.DetectCapabilities(context.Background(), bins)
	}

	p, err := mpv.NewPlayer()
	if err != nil {
		a.playerErr = err
	} else {
		a.player = p
	}

	return a
}

// ApplyTheme configures bundled Roboto + Font Awesome 6 fonts and a dark studio theme.
func (a *App) ApplyTheme() {
	a.loadFonts()

	style := imgui.CurrentStyle()
	style.SetWindowRounding(0)
	style.SetChildRounding(10)
	style.SetFrameRounding(7)
	style.SetPopupRounding(10)
	style.SetScrollbarRounding(8)
	style.SetGrabRounding(6)
	style.SetTabRounding(7)
	style.SetWindowBorderSize(0)
	style.SetChildBorderSize(1)
	style.SetFrameBorderSize(0)
	style.SetWindowPadding(imgui.NewVec2(14, 12))
	style.SetFramePadding(imgui.NewVec2(10, 6))
	style.SetItemSpacing(imgui.NewVec2(8, 8))

	colors := style.Colors()
	colors[imgui.ColText] = imgui.NewVec4(0.93, 0.95, 0.97, 1.0)
	colors[imgui.ColTextDisabled] = imgui.NewVec4(0.58, 0.63, 0.72, 1.0)
	colors[imgui.ColWindowBg] = imgui.NewVec4(0.06, 0.07, 0.09, 1.0)
	colors[imgui.ColChildBg] = imgui.NewVec4(0.09, 0.10, 0.14, 1.0)
	colors[imgui.ColPopupBg] = imgui.NewVec4(0.10, 0.11, 0.16, 0.98)
	colors[imgui.ColBorder] = imgui.NewVec4(0.17, 0.20, 0.28, 1.0)
	colors[imgui.ColFrameBg] = imgui.NewVec4(0.12, 0.14, 0.20, 1.0)
	colors[imgui.ColFrameBgHovered] = imgui.NewVec4(0.16, 0.19, 0.27, 1.0)
	colors[imgui.ColFrameBgActive] = imgui.NewVec4(0.20, 0.24, 0.34, 1.0)
	colors[imgui.ColButton] = imgui.NewVec4(0.15, 0.18, 0.25, 1.0)
	colors[imgui.ColButtonHovered] = imgui.NewVec4(0.22, 0.26, 0.36, 1.0)
	colors[imgui.ColButtonActive] = imgui.NewVec4(0.36, 0.55, 1.0, 1.0)
	colors[imgui.ColHeader] = imgui.NewVec4(0.20, 0.30, 0.52, 0.75)
	colors[imgui.ColHeaderHovered] = imgui.NewVec4(0.28, 0.42, 0.72, 0.85)
	colors[imgui.ColHeaderActive] = imgui.NewVec4(0.36, 0.55, 1.0, 1.0)
	colors[imgui.ColSliderGrab] = imgui.NewVec4(0.36, 0.55, 1.0, 1.0)
	colors[imgui.ColSliderGrabActive] = imgui.NewVec4(0.48, 0.65, 1.0, 1.0)
	colors[imgui.ColCheckMark] = imgui.NewVec4(0.36, 0.55, 1.0, 1.0)
	colors[imgui.ColPlotHistogram] = imgui.NewVec4(0.36, 0.55, 1.0, 1.0)
	style.SetColors(&colors)
}

// QueueDroppedFile is called from GLFW's file-drop callback or async file dialog.
func (a *App) QueueDroppedFile(path string) {
	a.mu.Lock()
	a.pendingDrop = path
	a.mu.Unlock()
}

// Destroy releases libmpv and cancels any active export.
func (a *App) Destroy() {
	a.cancelExport()
	if a.player != nil {
		a.player.Destroy()
		a.player = nil
	}
}

func (a *App) ensureGL() {
	if a.glReady || a.player == nil {
		return
	}
	if err := a.player.InitGL(); err != nil {
		a.playerErr = err
	} else {
		a.glReady = true
		a.player.SetVolume(float64(a.volume))
	}
}

// Render is called every frame by the GLFW backend loop.
func (a *App) Render() {
	a.ensureGL()

	// Process async file open / drop / save results on main UI thread
	a.mu.Lock()
	dropped := a.pendingDrop
	a.pendingDrop = ""
	savePath := a.pendingSave
	a.pendingSave = ""
	a.mu.Unlock()

	if dropped != "" {
		a.loadVideo(dropped)
	}
	if savePath != "" {
		a.beginExport(savePath)
	}

	// Poll mpv events & update cached playback time without blocking the UI thread
	if a.player != nil {
		a.player.PollEvents()
		if a.hasVideo {
			if a.dragging == dragNone {
				pos := a.player.Position()
				if pos >= 0 {
					a.currentTime = pos
				}
			}
			if a.duration <= 0 {
				if d := a.player.Duration(); d > 0 {
					a.duration = d
					a.trimEnd = d
				}
			}
			if a.loopTrim && !a.player.IsPaused() && a.trimEnd > a.trimStart && a.dragging == dragNone {
				if a.currentTime >= a.trimEnd {
					a.player.Seek(a.trimStart)
				}
			}
		}
	}

	// Full-viewport borderless host window
	vp := imgui.MainViewport()
	imgui.SetNextWindowPos(vp.Pos())
	imgui.SetNextWindowSize(vp.Size())
	flags := imgui.WindowFlagsNoDecoration |
		imgui.WindowFlagsNoMove |
		imgui.WindowFlagsNoResize |
		imgui.WindowFlagsNoSavedSettings |
		imgui.WindowFlagsNoBringToFrontOnFocus |
		imgui.WindowFlagsNoScrollbar |
		imgui.WindowFlagsNoScrollWithMouse

	imgui.BeginV("##BitTrimMain", nil, flags)
	if !a.hasVideo {
		a.renderDropScreen()
	} else {
		a.handleHotkeys()
		a.renderEditorScreen()
	}

	if a.exportModal {
		a.renderExportModal()
	}
	imgui.End()
}

func (a *App) renderDropScreen() {
	avail := imgui.ContentRegionAvail()
	cardW := float32(math.Min(600, float64(avail.X-40)))
	cardH := float32(390)
	if cardH > avail.Y-24 {
		cardH = avail.Y - 24
	}
	startX := (avail.X - cardW) * 0.5
	startY := (avail.Y - cardH) * 0.5
	if startX < 10 {
		startX = 10
	}
	if startY < 10 {
		startY = 10
	}

	imgui.SetCursorPos(imgui.NewVec2(startX, startY))
	cardFlags := imgui.WindowFlagsNoScrollbar | imgui.WindowFlagsNoScrollWithMouse
	imgui.BeginChildStrV("##DropCard", imgui.NewVec2(cardW, cardH), imgui.ChildFlagsBorders, cardFlags)

	centerText := func(text string, muted bool) {
		tw := imgui.CalcTextSize(text).X
		x := (cardW - tw) * 0.5
		if x < 12 {
			x = 12
		}
		imgui.SetCursorPosX(x)
		if muted {
			imgui.TextDisabled(text)
		} else {
			imgui.TextUnformatted(text)
		}
	}

	imgui.Dummy(imgui.NewVec2(0, 26))
	if a.fontTitle != nil {
		imgui.PushFont(a.fontTitle, 28.0)
	}
	imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.36, 0.55, 1.0, 1.0))
	centerText(IconFilm+"  BitTrim", false)
	imgui.PopStyleColor()
	if a.fontTitle != nil {
		imgui.PopFont()
	}

	imgui.Dummy(imgui.NewVec2(0, 20))
	centerText(IconUpload+"  Drag & drop your video here", false)
	imgui.Dummy(imgui.NewVec2(0, 4))
	centerText("or click below to select a file from your computer", true)

	imgui.Dummy(imgui.NewVec2(0, 22))
	btnW := float32(230)
	imgui.SetCursorPosX((cardW - btnW) * 0.5)
	a.pushAccentButton()
	if imgui.ButtonV(IconFolder+"  Select Video", imgui.NewVec2(btnW, 44)) {
		a.openFileDialogAsync()
	}
	a.popAccentButton()

	imgui.Dummy(imgui.NewVec2(0, 22))
	centerText("MP4  ·  MKV  ·  MOV  ·  WEBM  ·  AVI  ·  H.264  ·  H.265  ·  AV1", true)

	imgui.Dummy(imgui.NewVec2(0, 16))
	statusLine := a.systemStatusText()
	if a.binsErr != nil || a.playerErr != nil {
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.97, 0.44, 0.44, 1.0))
		centerText(IconWarning+"  "+statusLine, false)
		imgui.PopStyleColor()
	} else {
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.20, 0.83, 0.60, 1.0))
		centerText(IconCheck+"  "+statusLine, false)
		imgui.PopStyleColor()
	}

	a.mu.Lock()
	toast := a.statusToast
	a.mu.Unlock()
	if toast != "" {
		imgui.Dummy(imgui.NewVec2(0, 8))
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.98, 0.75, 0.14, 1.0))
		centerText(IconWarning+"  "+toast, false)
		imgui.PopStyleColor()
	}

	imgui.EndChild()
}

func (a *App) renderEditorScreen() {
	// ---- 1. TOP BAR ABOVE PLAYER: Back to Home + File Info + Codec Selector ----
	imgui.BeginChildStrV("##TopBar", imgui.NewVec2(0, 50), imgui.ChildFlagsBorders, imgui.WindowFlagsNoScrollbar)
	style := imgui.CurrentStyle()
	padX := style.FramePadding().X
	spX := style.ItemSpacing().X

	// Compute exact width of right-aligned codec controls so nothing clips off-screen
	codecLbl := IconSliders + " Codec:"
	btnH264 := a.codecLabel(ffmpeg.CodecH264, "H.264")
	btnH265 := a.codecLabel(ffmpeg.CodecH265, "H.265")
	btnAV1 := a.codecLabel(ffmpeg.CodecAV1, "AV1")
	gpuLbl := IconBolt + " GPU"

	rightGroupW := imgui.CalcTextSize(codecLbl).X + spX +
		(imgui.CalcTextSize(btnH264).X + padX*2) + spX +
		(imgui.CalcTextSize(btnH265).X + padX*2) + spX +
		(imgui.CalcTextSize(btnAV1).X + padX*2) + spX +
		(imgui.FrameHeight() + style.ItemInnerSpacing().X + imgui.CalcTextSize(gpuLbl).X) + 4

	topTotalW := imgui.ContentRegionAvail().X
	rightStartX := imgui.CursorPosX() + topTotalW - rightGroupW

	if imgui.Button(IconArrowLeft + "  Change Video") {
		a.returnToHome()
		imgui.EndChild()
		return
	}
	imgui.SameLine()

	// Clip filename gracefully if space between left and right groups is tight
	infoText := fmt.Sprintf("%s  (%dx%d · %s · %.1f MB)",
		a.videoInfo.FileName, a.videoInfo.Width, a.videoInfo.Height,
		strings.ToUpper(a.videoInfo.VideoCodec), a.videoInfo.FileSizeMB)
	maxInfoW := rightStartX - imgui.CursorPosX() - 16
	if maxInfoW > 60 {
		infoText = fitText(infoText, maxInfoW)
		imgui.TextDisabled(infoText)
	}

	if rightStartX > imgui.CursorPosX()+8 {
		imgui.SameLine()
		imgui.SetCursorPosX(rightStartX)
	} else {
		imgui.SameLine()
	}

	imgui.TextUnformatted(codecLbl)
	imgui.SameLine()
	a.renderCodecButton(ffmpeg.CodecH264, btnH264)
	imgui.SameLine()
	a.renderCodecButton(ffmpeg.CodecH265, btnH265)
	imgui.SameLine()
	a.renderCodecButton(ffmpeg.CodecAV1, btnAV1)
	imgui.SameLine()
	imgui.Checkbox(gpuLbl, &a.useHW)
	imgui.EndChild()

	// ---- 2. VIDEO PLAYER + TIMELINE ----
	deckHeight := float32(220)
	avail := imgui.ContentRegionAvail()
	playerAreaH := avail.Y - deckHeight - 10
	if playerAreaH < 220 {
		playerAreaH = 220
	}

	imgui.BeginChildStrV("##PlayerStage", imgui.NewVec2(0, playerAreaH), imgui.ChildFlagsBorders, imgui.WindowFlagsNoScrollbar)
	stageAvail := imgui.ContentRegionAvail()
	transportAndTimelineH := float32(130)
	vidBoxH := stageAvail.Y - transportAndTimelineH
	if vidBoxH < 120 {
		vidBoxH = 120
	}

	// Calculate aspect-ratio-fitted display rect inside the player box
	vidW := stageAvail.X
	vidH := vidBoxH
	if a.videoInfo.Width > 0 && a.videoInfo.Height > 0 {
		aspect := float32(a.videoInfo.Width) / float32(a.videoInfo.Height)
		if vidW/vidH > aspect {
			vidW = vidH * aspect
		} else {
			vidH = vidW / aspect
		}
	}

	// Keep the OpenGL FBO at a fixed resolution matching the video (max 1920x1080)
	// so window resizing never reallocates textures or stalls mpv.
	fboW, fboH := a.videoInfo.Width, a.videoInfo.Height
	if fboW <= 0 || fboH <= 0 {
		fboW, fboH = 1280, 720
	}
	if fboW > 1920 {
		fboH = int(math.Round(float64(fboH) * 1920.0 / float64(fboW)))
		fboW = 1920
	}
	if fboH > 1080 {
		fboW = int(math.Round(float64(fboW) * 1080.0 / float64(fboH)))
		fboH = 1080
	}

	offsetX := (stageAvail.X - vidW) * 0.5
	offsetY := (vidBoxH - vidH) * 0.5
	cursorBefore := imgui.CursorPos()

	if a.player != nil && a.glReady {
		texID := a.player.RenderFrame(fboW, fboH)
		if texID != 0 {
			imgui.SetCursorPos(imgui.NewVec2(cursorBefore.X+offsetX, cursorBefore.Y+offsetY))
			imgui.Image(*imgui.NewTextureRefTextureID(imgui.TextureID(texID)), imgui.NewVec2(vidW, vidH))
			if imgui.IsItemClicked() {
				a.togglePlay()
			}
		}
	} else {
		imgui.SetCursorPos(imgui.NewVec2(cursorBefore.X+20, cursorBefore.Y+vidBoxH*0.45))
		imgui.TextDisabled("libmpv preview unavailable (you can still trim and export normally)")
	}

	imgui.SetCursorPos(imgui.NewVec2(cursorBefore.X, cursorBefore.Y+vidBoxH+6))

	// Transport bar
	playLabel := IconPlay + "  Play"
	if a.player != nil && !a.player.IsPaused() {
		playLabel = IconPause + "  Pause"
	}
	a.pushAccentButton()
	if imgui.ButtonV(playLabel, imgui.NewVec2(88, 0)) {
		a.togglePlay()
	}
	a.popAccentButton()

	imgui.SameLine()
	if imgui.Button(IconStepBack) && a.player != nil {
		a.player.SetPaused(true)
		a.player.FrameStep(false)
	}
	imgui.SameLine()
	if imgui.Button(IconStepFwd) && a.player != nil {
		a.player.SetPaused(true)
		a.player.FrameStep(true)
	}
	imgui.SameLine()
	if imgui.Button(IconScissors + " Set In") {
		if a.currentTime < a.trimEnd-0.1 {
			a.trimStart = a.currentTime
		}
	}
	imgui.SameLine()
	if imgui.Button("Set Out " + IconScissors) {
		if a.currentTime > a.trimStart+0.1 {
			a.trimEnd = a.currentTime
		}
	}
	imgui.SameLine()
	imgui.Checkbox(IconRepeat+" Loop", &a.loopTrim)

	imgui.SameLine()
	clipDur := math.Max(0, a.trimEnd-a.trimStart)
	imgui.TextUnformatted(fmt.Sprintf("   %s / %s   ·   Clip: %s",
		formatTime(a.currentTime), formatTime(a.duration), formatTime(clipDur)))

	imgui.SameLine()
	imgui.TextDisabled(IconVolume)
	imgui.SameLine()
	imgui.SetNextItemWidth(90)
	if imgui.SliderFloatV("##Vol", &a.volume, 0, 100, "%.0f%%", 0) && a.player != nil {
		a.player.SetVolume(float64(a.volume))
	}

	// Custom Dual-Handle Trim Timeline
	imgui.Dummy(imgui.NewVec2(0, 4))
	a.renderTimeline()

	imgui.EndChild()

	// ---- 3. BOTTOM CONTROL DECK: Lock Mode + Presets + Export ----
	imgui.BeginChildStrV("##ControlDeck", imgui.NewVec2(0, 0), 0, imgui.WindowFlagsNoScrollbar)
	deckAvail := imgui.ContentRegionAvail()
	leftW := deckAvail.X * 0.60

	// Left card: Lock Target Size vs Lock Bitrate
	imgui.BeginChildStrV("##LockCard", imgui.NewVec2(leftW, 0), imgui.ChildFlagsBorders, 0)
	imgui.TextUnformatted("Control Mode:")
	imgui.SameLine()
	if a.modeButton(IconLock+"  Lock Size", a.lockMode == "size") {
		a.lockMode = "size"
	}
	imgui.SameLine()
	if a.modeButton(IconGauge+"  Lock Bitrate", a.lockMode == "bitrate") {
		a.lockMode = "bitrate"
	}

	imgui.Separator()

	effAudio := a.effectiveAudioKbps()
	if a.lockMode == "size" {
		presets := ffmpeg.DefaultPresets()
		effTargetMB, maxClipMB, wasCapped := a.effectiveTargetSizeMB(clipDur)

		for i, p := range presets {
			if i > 0 {
				nextW := imgui.CalcTextSize(p.Label).X + padX*2 + spX
				if imgui.ContentRegionAvail().X > nextW {
					imgui.SameLine()
				}
			}
			disabled := maxClipMB > 0 && p.SizeMB > maxClipMB
			active := a.selectedPreset == i && !disabled
			imgui.BeginDisabledV(disabled)
			if active {
				a.pushAccentButton()
			}
			if imgui.Button(p.Label) {
				a.selectedPreset = i
				a.targetSizeMB = p.SizeMB
			}
			if active {
				a.popAccentButton()
			}
			imgui.EndDisabled()
		}
		customW := imgui.CalcTextSize("Custom").X + padX*2 + spX
		if imgui.ContentRegionAvail().X > customW {
			imgui.SameLine()
		}
		customActive := a.selectedPreset == len(presets) || wasCapped
		if customActive {
			a.pushAccentButton()
		}
		if imgui.Button("Custom") {
			a.selectedPreset = len(presets)
			if maxClipMB > 0 && a.customSizeMB > maxClipMB {
				a.customSizeMB = maxClipMB
			}
			a.targetSizeMB = a.customSizeMB
		}
		if customActive {
			a.popAccentButton()
		}

		if a.selectedPreset == len(presets) {
			if maxClipMB > 0 && a.customSizeMB > maxClipMB {
				a.customSizeMB = maxClipMB
				a.targetSizeMB = maxClipMB
			}
			imgui.SetNextItemWidth(130)
			customLbl := fmt.Sprintf("Target Size (MB)  ·  Max for clip: %.2f MB", maxClipMB)
			if imgui.InputDouble(customLbl, &a.customSizeMB) {
				if a.customSizeMB < 0.1 {
					a.customSizeMB = 0.1
				}
				if maxClipMB > 0 && a.customSizeMB > maxClipMB {
					a.customSizeMB = maxClipMB
				}
				a.targetSizeMB = a.customSizeMB
			}
		}

		effTargetMB, maxClipMB, wasCapped = a.effectiveTargetSizeMB(clipDur)
		res := ffmpeg.CalculateVideoBitrate(effTargetMB, clipDur, effAudio)
		imgui.Dummy(imgui.NewVec2(0, 8))
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.36, 0.55, 1.0, 1.0))
		capNote := ""
		if wasCapped {
			capNote = " (capped to clip max)"
		} else if maxClipMB > 0 {
			capNote = fmt.Sprintf(" (max %.2f MB)", maxClipMB)
		}
		imgui.TextWrapped(fmt.Sprintf("%s  Locked Size: %.2f MB%s   -->   Video Bitrate (auto): %s",
			IconLock, effTargetMB, capNote, formatBitrate(res.VideoBitrateKbps)))
		imgui.PopStyleColor()

		if res.LowQualityWarn || res.ImpossibleTarget {
			imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.98, 0.75, 0.14, 1.0))
			imgui.TextWrapped(IconWarning + "  Bitrate is very low for this duration. Shorten the clip or lower the resolution.")
			imgui.PopStyleColor()
		}
	} else {
		maxBr := a.maxSourceKbps
		if maxBr < 100 {
			maxBr = 100
		}
		minBr := int32(100)
		if minBr > maxBr {
			minBr = maxBr
		}
		if a.lockedBitrate > maxBr {
			a.lockedBitrate = maxBr
		}
		if a.lockedBitrate < minBr {
			a.lockedBitrate = minBr
		}

		innerW := imgui.ContentRegionAvail().X
		inputW := float32(130)
		sliderW := innerW - inputW - spX
		if sliderW < 120 {
			sliderW = 120
		}

		imgui.TextDisabled(fmt.Sprintf("Video Bitrate (kbps)  ·  Source max: %s", formatBitrate(int(maxBr))))
		imgui.SetNextItemWidth(sliderW)
		imgui.SliderIntV("##BitrateSlider", &a.lockedBitrate, minBr, maxBr, "%d kbps", 0)
		imgui.SameLine()
		imgui.SetNextItemWidth(inputW)
		if imgui.InputInt("##ExactBitrate", &a.lockedBitrate) {
			if a.lockedBitrate < minBr {
				a.lockedBitrate = minBr
			}
			if a.lockedBitrate > maxBr {
				a.lockedBitrate = maxBr
			}
		}

		estMB := ffmpeg.EstimateFileSizeMB(int(a.lockedBitrate), effAudio, clipDur)
		imgui.Dummy(imgui.NewVec2(0, 10))
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.36, 0.55, 1.0, 1.0))
		imgui.TextWrapped(fmt.Sprintf("%s  Locked Bitrate: %s   -->   Estimated Size: %.2f MB",
			IconGauge, formatBitrate(int(a.lockedBitrate)), estMB))
		imgui.PopStyleColor()
	}

	a.mu.Lock()
	toast := a.statusToast
	a.mu.Unlock()
	if toast != "" {
		imgui.Dummy(imgui.NewVec2(0, 4))
		imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.98, 0.75, 0.14, 1.0))
		imgui.TextWrapped(IconWarning + "  " + toast)
		imgui.PopStyleColor()
	}
	imgui.EndChild()

	// Right card: Audio & Resolution in a pixel-aligned 2-column table, Encoder Summary, Export Button
	imgui.SameLine()
	imgui.BeginChildStrV("##ExportCard", imgui.NewVec2(0, 0), imgui.ChildFlagsBorders, 0)

	if imgui.BeginTableV("##ExportOpts", 2, imgui.TableFlagsSizingStretchSame, imgui.NewVec2(0, 0), 0) {
		// Row 1: Labels only (identical Y coordinate and baseline)
		imgui.TableNextRow()
		imgui.TableSetColumnIndex(0)
		imgui.TextDisabled("Audio (AAC)")
		imgui.TableSetColumnIndex(1)
		imgui.TextDisabled("Resolution")

		// Row 2: Combos only (identical Y coordinate and height)
		imgui.TableNextRow()
		imgui.TableSetColumnIndex(0)
		imgui.SetNextItemWidth(-1)
		if imgui.BeginCombo("##Audio", audioOptions[a.audioIdx].label) {
			for i, opt := range audioOptions {
				sel := int32(i) == a.audioIdx
				if imgui.SelectableBoolV(opt.label, sel, 0, imgui.NewVec2(0, 0)) {
					a.audioIdx = int32(i)
				}
			}
			imgui.EndCombo()
		}

		imgui.TableSetColumnIndex(1)
		imgui.SetNextItemWidth(-1)
		if imgui.BeginCombo("##Resolution", resOptions[a.resIdx].label) {
			for i, opt := range resOptions {
				sel := int32(i) == a.resIdx
				if imgui.SelectableBoolV(opt.label, sel, 0, imgui.NewVec2(0, 0)) {
					a.resIdx = int32(i)
				}
			}
			imgui.EndCombo()
		}

		imgui.EndTable()
	}

	imgui.Dummy(imgui.NewVec2(0, 4))
	hwMode := ffmpeg.HWSoftware
	if a.useHW {
		hwMode = ffmpeg.HWAuto
	}
	encName, _, isHW := ffmpeg.ResolveEncoder(a.caps, a.codec, hwMode)
	encIcon := IconMicrochip
	modeLabel := "CPU"
	if isHW {
		encIcon = IconBolt
		modeLabel = "GPU " + a.caps.Codecs[a.codec].HWLabel
	} else if a.lockMode == "size" && (encName == "libx264" || encName == "libx265") {
		modeLabel = "CPU 2-Pass"
	}
	imgui.TextDisabled(fmt.Sprintf("%s  Encoder: %s (%s)", encIcon, encName, modeLabel))

	imgui.Dummy(imgui.NewVec2(0, 8))
	a.pushAccentButton()
	if imgui.ButtonV(IconDownload+"  Export Video", imgui.NewVec2(-1, 42)) {
		a.openSaveDialogAsync()
	}
	a.popAccentButton()

	imgui.EndChild()
	imgui.EndChild()
}

func (a *App) renderTimeline() {
	availW := imgui.ContentRegionAvail().X
	trackH := float32(44)
	handleW := float32(14)
	// Pad both sides inside the InvisibleButton so Start (0%) and End (100%) handles are always 100% inside the hit area.
	padX := handleW + 4
	trackW := availW - padX*2
	if trackW < 40 {
		trackW = 40
	}

	pos := imgui.CursorScreenPos()
	trackLeft := pos.X + padX
	trackRight := trackLeft + trackW

	imgui.InvisibleButton("##TimelineTrack", imgui.NewVec2(availW, trackH))
	isHovered := imgui.IsItemHovered()
	isActive := imgui.IsItemActive()
	mouseX := imgui.MousePos().X

	dur := a.duration
	if dur <= 0 {
		dur = 1
	}

	startX := trackLeft + float32(a.trimStart/dur)*trackW
	endX := trackLeft + float32(a.trimEnd/dur)*trackW
	playX := trackLeft + float32(math.Min(1, math.Max(0, a.currentTime/dur)))*trackW

	overStart := isHovered && mouseX >= startX-handleW-4 && mouseX <= startX+6
	overEnd := isHovered && mouseX >= endX-6 && mouseX <= endX+handleW+4

	if overStart || overEnd || a.dragging == dragStart || a.dragging == dragEnd {
		imgui.SetMouseCursor(imgui.MouseCursorResizeEW)
	}

	if isHovered && imgui.IsMouseClickedBool(0) {
		if overStart && overEnd {
			if math.Abs(float64(mouseX-(startX-handleW*0.5))) <= math.Abs(float64(mouseX-(endX+handleW*0.5))) {
				a.dragging = dragStart
			} else {
				a.dragging = dragEnd
			}
		} else if overStart {
			a.dragging = dragStart
		} else if overEnd {
			a.dragging = dragEnd
		} else {
			a.dragging = dragSeek
		}
	}

	if a.dragging != dragNone && (isActive || imgui.IsMouseDown(0)) {
		ratio := float64(mouseX-trackLeft) / float64(trackW)
		if ratio < 0 {
			ratio = 0
		}
		if ratio > 1 {
			ratio = 1
		}
		t := ratio * dur
		minGap := math.Min(0.2, dur*0.01)

		var targetSeek float64
		switch a.dragging {
		case dragStart:
			a.trimStart = math.Max(0, math.Min(t, a.trimEnd-minGap))
			a.currentTime = a.trimStart
			targetSeek = a.trimStart
		case dragEnd:
			a.trimEnd = math.Min(dur, math.Max(t, a.trimStart+minGap))
			a.currentTime = a.trimEnd
			targetSeek = a.trimEnd
		case dragSeek:
			a.currentTime = t
			targetSeek = t
		}

		// Throttle fast keyframe seeks while dragging so UI stays smooth
		if a.player != nil && time.Since(a.lastSeekTime) >= 35*time.Millisecond {
			a.player.SeekFast(targetSeek)
			a.lastSeekTime = time.Now()
		}

		startX = trackLeft + float32(a.trimStart/dur)*trackW
		endX = trackLeft + float32(a.trimEnd/dur)*trackW
		playX = trackLeft + float32(math.Min(1, math.Max(0, a.currentTime/dur)))*trackW
	} else if a.dragging != dragNone {
		// Mouse released: perform one final exact frame seek
		if a.player != nil {
			a.player.Seek(a.currentTime)
		}
		a.dragging = dragNone
	}

	dl := imgui.WindowDrawList()
	colBg := colU32(0.05, 0.06, 0.09, 1.0)
	colDim := colU32(0.02, 0.02, 0.04, 0.72)
	colSelFill := colU32(0.36, 0.55, 1.0, 0.16)
	colAccent := colU32(0.36, 0.55, 1.0, 1.0)
	colAccentHi := colU32(0.55, 0.72, 1.0, 1.0)
	colTick := colU32(0.30, 0.35, 0.46, 0.55)
	colWhite := colU32(1.0, 1.0, 1.0, 0.95)

	// Track background
	dl.AddRectFilled(imgui.NewVec2(trackLeft, pos.Y), imgui.NewVec2(trackRight, pos.Y+trackH), colBg)

	// Ruler tick marks
	ticks := 20
	for i := 1; i < ticks; i++ {
		tx := trackLeft + (trackW/float32(ticks))*float32(i)
		h := float32(8)
		if i%5 == 0 {
			h = 15
		}
		dl.AddLine(imgui.NewVec2(tx, pos.Y+trackH-h), imgui.NewVec2(tx, pos.Y+trackH), colTick)
	}

	// Dimmed excluded regions
	dl.AddRectFilled(imgui.NewVec2(trackLeft, pos.Y), imgui.NewVec2(startX, pos.Y+trackH), colDim)
	dl.AddRectFilled(imgui.NewVec2(endX, pos.Y), imgui.NewVec2(trackRight, pos.Y+trackH), colDim)

	// Active trim selection band
	dl.AddRectFilled(imgui.NewVec2(startX, pos.Y), imgui.NewVec2(endX, pos.Y+trackH), colSelFill)
	dl.AddRectFilled(imgui.NewVec2(startX, pos.Y), imgui.NewVec2(endX, pos.Y+3), colAccent)
	dl.AddRectFilled(imgui.NewVec2(startX, pos.Y+trackH-3), imgui.NewVec2(endX, pos.Y+trackH), colAccent)

	// Start Handle Bar
	cStart := colAccent
	if overStart || a.dragging == dragStart {
		cStart = colAccentHi
	}
	dl.AddRectFilled(imgui.NewVec2(startX-handleW, pos.Y-2), imgui.NewVec2(startX, pos.Y+trackH+2), cStart)
	dl.AddLine(imgui.NewVec2(startX-handleW*0.5, pos.Y+12), imgui.NewVec2(startX-handleW*0.5, pos.Y+trackH-12), colWhite)

	// End Handle Bar
	cEnd := colAccent
	if overEnd || a.dragging == dragEnd {
		cEnd = colAccentHi
	}
	dl.AddRectFilled(imgui.NewVec2(endX, pos.Y-2), imgui.NewVec2(endX+handleW, pos.Y+trackH+2), cEnd)
	dl.AddLine(imgui.NewVec2(endX+handleW*0.5, pos.Y+12), imgui.NewVec2(endX+handleW*0.5, pos.Y+trackH-12), colWhite)

	// Playhead line
	dl.AddLine(imgui.NewVec2(playX, pos.Y-3), imgui.NewVec2(playX, pos.Y+trackH+3), colWhite)

	// Trim range labels below timeline
	imgui.TextDisabled(fmt.Sprintf("%s  Start: %s   ·   End: %s   (Drag the blue handles on the edges to adjust trim)",
		IconScissors, formatTime(a.trimStart), formatTime(a.trimEnd)))
}

func (a *App) renderExportModal() {
	imgui.OpenPopupStr("Export##Modal")
	vp := imgui.MainViewport()
	imgui.SetNextWindowPosV(
		imgui.NewVec2(vp.Pos().X+vp.Size().X*0.5, vp.Pos().Y+vp.Size().Y*0.5),
		imgui.CondAlways,
		imgui.NewVec2(0.5, 0.5),
	)
	imgui.SetNextWindowSize(imgui.NewVec2(480, 200))

	if imgui.BeginPopupModalV("Export##Modal", nil, imgui.WindowFlagsNoResize|imgui.WindowFlagsNoMove) {
		a.mu.Lock()
		exporting := a.exporting
		prog := a.exportProgress
		done := a.exportDone
		errMsg := a.exportErr
		a.mu.Unlock()

		if exporting {
			imgui.TextUnformatted(fmt.Sprintf("%s  %s  (Encoder: %s)", IconBolt, prog.Stage, prog.Encoder))
			imgui.Dummy(imgui.NewVec2(0, 8))
			imgui.ProgressBarV(float32(prog.Percent/100.0), imgui.NewVec2(-1, 22), fmt.Sprintf("%.1f%%", prog.Percent))
			if prog.Speed != "" {
				imgui.TextDisabled("Speed: " + prog.Speed)
			}
			imgui.Dummy(imgui.NewVec2(0, 14))
			if imgui.ButtonV(IconXmark+"  Cancel", imgui.NewVec2(125, 34)) {
				a.cancelExport()
			}
		} else if done != nil {
			imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.20, 0.83, 0.60, 1.0))
			imgui.TextUnformatted(IconCheck + "  Export Complete!")
			imgui.PopStyleColor()
			imgui.Dummy(imgui.NewVec2(0, 6))
			imgui.TextUnformatted(fmt.Sprintf("Final size: %.2f MB  ·  Elapsed: %.1fs  ·  Encoder: %s",
				done.OutputSizeMB, done.ElapsedSec, done.EncoderUsed))
			imgui.TextDisabled(done.OutputPath)
			imgui.Dummy(imgui.NewVec2(0, 14))
			a.pushAccentButton()
			if imgui.ButtonV(IconFolder+"  Open Folder", imgui.NewVec2(140, 34)) {
				openInFileManager(done.OutputPath)
			}
			a.popAccentButton()
			imgui.SameLine()
			if imgui.ButtonV("Close", imgui.NewVec2(100, 34)) {
				a.exportModal = false
				imgui.CloseCurrentPopup()
			}
		} else if errMsg != "" {
			imgui.PushStyleColorVec4(imgui.ColText, imgui.NewVec4(0.97, 0.44, 0.44, 1.0))
			imgui.TextUnformatted(IconWarning + "  Export Interrupted")
			imgui.PopStyleColor()
			imgui.TextWrapped(errMsg)
			imgui.Dummy(imgui.NewVec2(0, 14))
			if imgui.ButtonV("Close", imgui.NewVec2(100, 34)) {
				a.exportModal = false
				imgui.CloseCurrentPopup()
			}
		}
		imgui.EndPopup()
	}
}

func (a *App) handleHotkeys() {
	if imgui.CurrentIO().WantTextInput() || a.exportModal {
		return
	}
	if imgui.IsKeyPressedBool(imgui.KeySpace) {
		a.togglePlay()
	} else if imgui.IsKeyPressedBool(imgui.KeyLeftBracket) {
		if a.currentTime < a.trimEnd-0.1 {
			a.trimStart = a.currentTime
		}
	} else if imgui.IsKeyPressedBool(imgui.KeyRightBracket) {
		if a.currentTime > a.trimStart+0.1 {
			a.trimEnd = a.currentTime
		}
	} else if imgui.IsKeyPressedBool(imgui.KeyLeftArrow) && a.player != nil {
		a.player.Seek(math.Max(0, a.currentTime-1))
	} else if imgui.IsKeyPressedBool(imgui.KeyRightArrow) && a.player != nil {
		a.player.Seek(math.Min(a.duration, a.currentTime+1))
	}
}

func (a *App) togglePlay() {
	if a.player == nil {
		return
	}
	if a.player.IsPaused() {
		if a.currentTime < a.trimStart || a.currentTime >= a.trimEnd {
			a.player.Seek(a.trimStart)
		}
		a.player.SetPaused(false)
	} else {
		a.player.SetPaused(true)
	}
}

// returnToHome stops playback and navigates back to the initial drag-and-drop / select screen.
func (a *App) returnToHome() {
	if a.player != nil {
		a.player.Stop()
	}
	a.hasVideo = false
	a.duration = 0
	a.currentTime = 0
	a.trimStart = 0
	a.trimEnd = 0
	a.dragging = dragNone
	a.mu.Lock()
	a.statusToast = ""
	a.mu.Unlock()
}

// openFileDialogAsync launches the native OS file picker without freezing the OpenGL UI loop.
func (a *App) openFileDialogAsync() {
	a.mu.Lock()
	if a.dialogActive {
		a.mu.Unlock()
		return
	}
	a.dialogActive = true
	a.statusToast = ""
	a.mu.Unlock()

	go func() {
		path, err := pickVideoFile()
		a.mu.Lock()
		a.dialogActive = false
		if err != nil {
			a.statusToast = "File picker error: " + err.Error()
		} else if path != "" {
			a.pendingDrop = path
		}
		a.mu.Unlock()
	}()
}

// openSaveDialogAsync launches the native OS save picker without freezing the OpenGL UI loop.
func (a *App) openSaveDialogAsync() {
	if !a.hasVideo || a.binsErr != nil {
		return
	}
	a.mu.Lock()
	if a.dialogActive {
		a.mu.Unlock()
		return
	}
	a.dialogActive = true
	a.statusToast = ""
	a.mu.Unlock()

	dir := filepath.Dir(a.videoInfo.Path)
	base := strings.TrimSuffix(filepath.Base(a.videoInfo.Path), filepath.Ext(a.videoInfo.Path))
	defaultPath := filepath.Join(dir, fmt.Sprintf("%s_trimmed_%s.mp4", base, a.codec))

	go func() {
		outPath, err := pickSaveFile(defaultPath)
		a.mu.Lock()
		a.dialogActive = false
		if err != nil {
			a.statusToast = "Save dialog error: " + err.Error()
		} else if outPath != "" {
			a.pendingSave = outPath
		}
		a.mu.Unlock()
	}()
}

func (a *App) loadVideo(path string) {
	if a.binsErr != nil {
		a.mu.Lock()
		a.statusToast = "FFmpeg not found: " + a.binsErr.Error()
		a.mu.Unlock()
		return
	}
	info, err := ffmpeg.ProbeVideo(context.Background(), a.bins, path)
	if err != nil {
		a.mu.Lock()
		a.statusToast = "Failed to open video: " + err.Error()
		a.mu.Unlock()
		return
	}

	a.videoInfo = info
	a.duration = info.Duration
	a.trimStart = 0
	a.trimEnd = info.Duration
	a.currentTime = 0
	a.hasVideo = true
	a.mu.Lock()
	a.statusToast = ""
	a.mu.Unlock()

	if !info.HasAudio {
		a.audioIdx = 4 // Mute
	} else if a.audioIdx == 4 {
		a.audioIdx = 1 // 128k
	}

	// Cap Lock Bitrate maximum to the source video's original bitrate (exceeding source adds no quality)
	if info.BitrateKbps > 100 {
		a.maxSourceKbps = int32(info.BitrateKbps)
		a.lockedBitrate = int32(info.BitrateKbps)
	} else {
		a.maxSourceKbps = 25000
		a.lockedBitrate = 3000
	}

	// Ensure initial Lock Size target never exceeds the source file size
	if info.FileSizeMB > 0 && a.targetSizeMB > info.FileSizeMB {
		maxMB := ffmpeg.MaxProportionalSizeMB(info.FileSizeMB, info.Duration, info.Duration)
		a.selectedPreset = len(ffmpeg.DefaultPresets()) // Custom
		a.customSizeMB = maxMB
		a.targetSizeMB = maxMB
	}

	if a.player != nil {
		_ = a.player.LoadFile(path)
	}
}

func (a *App) beginExport(outPath string) {
	if !a.hasVideo || a.binsErr != nil {
		return
	}

	if a.player != nil {
		a.player.SetPaused(true)
	}

	hwMode := ffmpeg.HWSoftware
	if a.useHW {
		hwMode = ffmpeg.HWAuto
	}

	clipDur := math.Max(0.05, a.trimEnd-a.trimStart)
	effTargetMB, _, _ := a.effectiveTargetSizeMB(clipDur)

	req := ffmpeg.ExportRequest{
		InputPath:        a.videoInfo.Path,
		OutputPath:       outPath,
		StartSec:         a.trimStart,
		EndSec:           a.trimEnd,
		Codec:            a.codec,
		HWAccel:          hwMode,
		LockMode:         a.lockMode,
		TargetSizeMB:     effTargetMB,
		VideoBitrateKbps: int(a.lockedBitrate),
		AudioBitrateKbps: a.effectiveAudioKbps(),
		MaxHeight:        resOptions[a.resIdx].height,
		HasAudio:         a.videoInfo.HasAudio,
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.mu.Lock()
	a.exporting = true
	a.exportModal = true
	a.exportCancel = cancel
	a.exportDone = nil
	a.exportErr = ""
	a.exportProgress = ffmpeg.ProgressUpdate{Stage: "Starting FFmpeg..."}
	a.mu.Unlock()

	go func() {
		res, err := ffmpeg.Export(ctx, a.bins, a.caps, req, func(p ffmpeg.ProgressUpdate) {
			a.mu.Lock()
			a.exportProgress = p
			a.mu.Unlock()
		})
		a.mu.Lock()
		a.exporting = false
		a.exportCancel = nil
		if err != nil {
			a.exportErr = err.Error()
		} else {
			a.exportDone = &res
		}
		a.mu.Unlock()
	}()
}

func (a *App) cancelExport() {
	a.mu.Lock()
	cancel := a.exportCancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) effectiveAudioKbps() int {
	if a.hasVideo && !a.videoInfo.HasAudio {
		return 0
	}
	return audioOptions[a.audioIdx].kbps
}

// effectiveTargetSizeMB returns the target size capped to the proportional source max
// (sourceFileSizeMB * clipDuration / totalDuration), never exceeding the original file size.
func (a *App) effectiveTargetSizeMB(clipDur float64) (effectiveMB float64, maxMB float64, capped bool) {
	maxMB = ffmpeg.MaxProportionalSizeMB(a.videoInfo.FileSizeMB, a.duration, clipDur)
	effectiveMB = a.targetSizeMB
	if maxMB > 0 && effectiveMB > maxMB {
		effectiveMB = maxMB
		capped = true
	}
	if effectiveMB < 0.1 {
		effectiveMB = 0.1
	}
	return effectiveMB, maxMB, capped
}

func (a *App) codecLabel(c ffmpeg.Codec, name string) string {
	cs := a.caps.Codecs[c]
	icon := IconMicrochip
	tag := "CPU"
	if cs.HWVerified && cs.HWLabel != "" {
		icon = IconBolt
		tag = cs.HWLabel
	}
	return fmt.Sprintf("%s %s (%s)", icon, name, tag)
}

func (a *App) renderCodecButton(c ffmpeg.Codec, label string) {
	active := a.codec == c
	if active {
		a.pushAccentButton()
	}
	if imgui.Button(label) {
		a.codec = c
	}
	if active {
		a.popAccentButton()
	}
}

func (a *App) modeButton(label string, active bool) bool {
	if active {
		a.pushAccentButton()
	}
	clicked := imgui.Button(label)
	if active {
		a.popAccentButton()
	}
	return clicked
}

func (a *App) pushAccentButton() {
	imgui.PushStyleColorVec4(imgui.ColButton, imgui.NewVec4(0.36, 0.55, 1.0, 1.0))
	imgui.PushStyleColorVec4(imgui.ColButtonHovered, imgui.NewVec4(0.44, 0.62, 1.0, 1.0))
	imgui.PushStyleColorVec4(imgui.ColButtonActive, imgui.NewVec4(0.28, 0.47, 0.94, 1.0))
}

func (a *App) popAccentButton() {
	imgui.PopStyleColorV(3)
}

func (a *App) systemStatusText() string {
	if a.binsErr != nil {
		return "FFmpeg error: " + a.binsErr.Error()
	}
	if a.playerErr != nil {
		return "libmpv notice: " + a.playerErr.Error()
	}
	hw := []string{}
	for _, c := range []ffmpeg.Codec{ffmpeg.CodecH264, ffmpeg.CodecH265, ffmpeg.CodecAV1} {
		if cs := a.caps.Codecs[c]; cs.HWVerified && cs.HWLabel != "" {
			hw = append(hw, fmt.Sprintf("%s:%s", strings.ToUpper(string(c)), cs.HWLabel))
		}
	}
	hwText := "CPU"
	if len(hw) > 0 {
		hwText = strings.Join(hw, ", ")
	}
	return fmt.Sprintf("FFmpeg (%s) + libmpv ready  ·  GPU: %s", a.caps.FFmpegSource, hwText)
}

func fitText(s string, maxW float32) string {
	if imgui.CalcTextSize(s).X <= maxW {
		return s
	}
	runes := []rune(s)
	for len(runes) > 4 {
		runes = runes[:len(runes)-1]
		cand := string(runes) + "..."
		if imgui.CalcTextSize(cand).X <= maxW {
			return cand
		}
	}
	return "..."
}

func colU32(r, g, b, a float32) uint32 {
	return imgui.ColorConvertFloat4ToU32(imgui.NewVec4(r, g, b, a))
}

func formatTime(sec float64) string {
	if math.IsNaN(sec) || math.IsInf(sec, 0) || sec < 0 {
		sec = 0
	}
	hrs := int(sec) / 3600
	mins := (int(sec) % 3600) / 60
	rem := sec - float64(hrs*3600+mins*60)
	if hrs > 0 {
		return fmt.Sprintf("%02d:%02d:%04.1f", hrs, mins, rem)
	}
	return fmt.Sprintf("%02d:%04.1f", mins, rem)
}

func formatBitrate(kbps int) string {
	if kbps >= 1000 {
		return fmt.Sprintf("%.2f Mbps (%d kbps)", float64(kbps)/1000.0, kbps)
	}
	return fmt.Sprintf("%d kbps", kbps)
}
